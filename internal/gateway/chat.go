package gateway

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/miroslavrov/uzel/internal/anthropic"
	"github.com/miroslavrov/uzel/internal/breaker"
	"github.com/miroslavrov/uzel/internal/chat"
	"github.com/miroslavrov/uzel/internal/mask"
	"github.com/miroslavrov/uzel/internal/models"
	"github.com/miroslavrov/uzel/internal/policy"
	"github.com/miroslavrov/uzel/internal/store"
)

type usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
}

// Форматы входа шлюза.
const (
	apiOpenAI    = "openai"
	apiAnthropic = "anthropic"
)

func (g *Gateway) handleChat(w http.ResponseWriter, r *http.Request, key store.Key) {
	g.handle(w, r, key, apiOpenAI)
}

func (g *Gateway) handleMessages(w http.ResponseWriter, r *http.Request, key store.Key) {
	g.handle(w, r, key, apiAnthropic)
}

// apiError отвечает ошибкой в формате того входа, на который пришёл запрос.
func apiError(w http.ResponseWriter, api string, status int, code, msg string) {
	if api == apiAnthropic {
		writeJSON(w, status, anthropic.Error(status, msg))
		return
	}
	writeError(w, status, code, msg)
}

func (g *Gateway) handle(w http.ResponseWriter, r *http.Request, key store.Key, api string) {
	started := time.Now()
	g.Metrics.Active.Inc()
	defer g.Metrics.Active.Dec()
	rec := store.Request{ID: store.NewID(), Time: started, KeyID: key.ID, KeyName: key.Name, Owner: key.Owner, Team: key.Team, Project: key.Project, API: api}
	w.Header().Set("X-Uzel-Request-Id", rec.ID)
	annotate(&rec, r)
	// Отказ пишется в журнал так же, как и успешный запрос.
	fail := func(status int, code, msg string) {
		rec.Status, rec.Error = status, code
		rec.DurationMS = int(time.Since(started).Milliseconds())
		if rec.Decision != "" {
			w.Header().Set("X-Uzel-Decision", rec.Decision)
		}
		apiError(w, api, status, code, msg)
		g.logRequest(rec)
	}

	if ok, wait := g.Limiter.Allow(r.Context(), key.ID, key.RPM); !ok {
		g.Metrics.Rejections.WithLabelValues("rate_limit").Inc()
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		fail(429, "rate_limit_exceeded", fmt.Sprintf("превышен предел ключа: %d запросов в минуту", key.RPM))
		return
	}

	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		fail(413, "request_too_large", "тело запроса слишком большое")
		return
	}
	var original map[string]any
	if err := json.Unmarshal(raw, &original); err != nil {
		fail(400, "invalid_json", "тело запроса не является объектом JSON")
		return
	}
	rec.ModelRequested, _ = original["model"].(string)
	rec.Stream, _ = original["stream"].(bool)

	requested, ok := g.Models.Get(rec.ModelRequested)
	rec.Provider = requested.Provider
	if !ok {
		fail(404, "model_not_found", fmt.Sprintf("модель %q не подключена", rec.ModelRequested))
		return
	}
	if !key.Allows(requested.ID) {
		fail(403, "model_not_allowed", fmt.Sprintf("ключу не разрешена модель %q", requested.ID))
		return
	}
	// Модели получают запрос в формате OpenAI, каким бы ни был вход.
	body := original
	if api == apiAnthropic {
		if body, err = anthropic.ToOpenAI(original); err != nil {
			fail(400, "invalid_request", err.Error())
			return
		}
	}

	// Проверяются все сообщения запроса, включая результаты инструментов.
	checkStarted := time.Now()
	res := g.Checker.Check(r.Context(), chat.Extract(original))
	g.Metrics.Check.Observe(time.Since(checkStarted).Seconds())
	rec.Reason, rec.Findings, rec.PolicyVersion = res.Reason, res.Findings, res.PolicyVersion

	// Маскирование нужно, только если запрос действительно уходит наружу.
	action := g.guardTools(body, res.Action, &rec)
	var masker *mask.Masker
	if action == policy.Mask {
		if requested.Zone == models.ZoneLocal {
			action = policy.Local
		} else if masked, m, ok := g.Checker.Mask(body, res.Findings); ok {
			body, masker = masked, m
		} else {
			// Замаскировать не удалось: запрос остаётся в локальной зоне.
			action = policy.Local
		}
	}
	rec.Decision = string(action)

	target, code, msg := g.route(requested, action)
	if code != "" {
		fail(403, code, msg)
		return
	}
	// Бюджет ограничивает только платные внешние модели: локальные остаются доступны.
	if target.Zone == models.ZoneExternal {
		b, err := g.budgetExceeded(r.Context(), key)
		if err != nil {
			g.Log.Error("проверка бюджета", "err", err)
			fail(503, "storage_unavailable", "не удалось проверить бюджет")
			return
		}
		if b != nil {
			g.Metrics.Rejections.WithLabelValues("budget").Inc()
			fail(429, "budget_exceeded", budgetMessage(b))
			return
		}
	}
	// Запрос, направленный в локальную модель, не может уйти во внешнюю по резервной цепочке.
	localOnly := target.Zone == models.ZoneLocal
	candidates := []models.Model{target}
	for _, id := range target.Fallback {
		if m, ok := g.Models.Get(id); ok && !(localOnly && m.Zone != models.ZoneLocal) {
			candidates = append(candidates, m)
		}
	}

	w.Header().Set("X-Uzel-Decision", rec.Decision)
	out := &reply{w: w, api: api, model: rec.ModelRequested, masker: masker}
	hit, finish := g.around(out, r, key, target, body, &rec)
	if !hit && !g.send(out, r, candidates, body, &rec) {
		// Ни одна модель цепочки не приняла запрос: предохранители разомкнуты.
		w.Header().Set("Retry-After", strconv.Itoa(g.res().BreakerOpenS))
		apiError(w, api, 503, "upstream_unavailable", "модель временно недоступна, повторите запрос позже")
		rec.Status, rec.Error = 503, "circuit_open"
	}
	finish()
	rec.DurationMS = int(time.Since(started).Milliseconds())
	g.addSpend(key, rec.Cost)
	g.logRequest(rec)
}

// send проходит цепочку моделей, пока одна из них не ответит клиенту.
//
// К одной модели запрос повторяется с растущей паузой, затем шлюз переходит
// к резервной. Повтор и переход возможны, только пока клиенту ничего не
// отправлено: начатый потоковый ответ не дублируется и не подменяется.
// Модель с разомкнутым предохранителем пропускается сразу, без ожидания.
// Возвращает false, если клиенту ничего не отправлено.
func (g *Gateway) send(out *reply, r *http.Request, chain []models.Model, body map[string]any, rec *store.Request) bool {
	// Заведомо недоступные модели убираются заранее, чтобы последняя
	// рабочая модель цепочки знала, что она последняя.
	candidates := chain[:0:0]
	for _, m := range chain {
		if g.Breakers.For(m.ID).State() == breaker.Open {
			g.Metrics.Upstream.WithLabelValues(m.ID, "breaker_open").Inc()
			rec.BreakerOpen = true
			continue
		}
		candidates = append(candidates, m)
	}
	for i, m := range candidates {
		if r.Context().Err() != nil {
			// Клиент разорвал соединение: отвечать некому.
			rec.Status, rec.Error = 499, "client_closed"
			return true
		}
		br := g.Breakers.For(m.ID)
		lastModel := i == len(candidates)-1
		for attempt := 0; attempt <= g.res().Retries; attempt++ {
			if attempt > 0 && sleep(r.Context(), g.backoff(attempt)) != nil {
				break
			}
			if !br.Allow() {
				g.Metrics.Upstream.WithLabelValues(m.ID, "breaker_open").Inc()
				rec.BreakerOpen = true
				break
			}
			rec.ModelUsed, rec.Zone, rec.Fallback = m.ID, m.Zone, m.ID != chain[0].ID
			rec.Provider = m.Provider
			called := time.Now()
			res := g.forward(out, r, m, body, rec.Stream, lastModel, lastModel && attempt == g.res().Retries)
			timing(rec, called, res.first)
			switch {
			case r.Context().Err() != nil:
				// Клиент ушёл: о состоянии модели это ничего не говорит.
				br.Cancel()
			case res.failed:
				br.Failure()
				g.Metrics.Upstream.WithLabelValues(m.ID, "error").Inc()
			default:
				br.Success()
				g.Metrics.Upstream.WithLabelValues(m.ID, "ok").Inc()
			}
			if res.answered {
				rec.Status = res.status
				rec.TokensIn, rec.TokensOut = res.usage.PromptTokens, res.usage.CompletionTokens
				rec.Cost = m.Cost(res.usage.PromptTokens, res.usage.CompletionTokens)
				if res.err != nil {
					rec.Error = "upstream_error"
					g.Log.Warn("ошибка обращения к модели", "model", m.ID, "err", res.err)
				}
				return true
			}
			g.Log.Warn("модель не ответила", "model", m.ID, "status", res.status, "attempt", attempt+1, "err", res.err)
			if !res.failed {
				// Модель жива, но отказала (перегружена): повторять ей запрос незачем.
				break
			}
		}
	}
	return false
}

// route выбирает модель по решению проверки.
func (g *Gateway) route(requested models.Model, action policy.Action) (m models.Model, code, msg string) {
	switch action {
	case policy.External, policy.Mask:
		// Запрос с действием «маскирование» приходит сюда уже замаскированным.
		return requested, "", ""
	case policy.Block:
		return m, "blocked_by_policy", "запрос отклонён политикой безопасности: в нём найдены данные, которые запрещено передавать моделям"
	default:
		if requested.Zone == models.ZoneLocal {
			return requested, "", ""
		}
		if id := g.Checker.Policy().LocalModel; id != "" {
			if lm, ok := g.Models.Get(id); ok && lm.Zone == models.ZoneLocal {
				return lm, "", ""
			}
		}
		return m, "no_local_model", "запрос содержит чувствительные данные, а локальная модель не настроена"
	}
}

// result — итог одного обращения к модели.
type result struct {
	status int
	usage  usage
	err    error
	// answered: клиенту отправлен ответ (или его начало), запрос завершён.
	answered bool
	// failed: модель не работает (сбой соединения, ошибка 5xx, обрыв потока).
	failed bool
	// first — когда клиенту ушла первая часть потокового ответа.
	first time.Time
}

// forward отправляет запрос модели и передаёт ответ клиенту.
//
// Сбой модели (нет соединения, ошибка 5xx) не передаётся клиенту, пока есть
// что попробовать ещё: повтор или резервная модель. Отказ из-за перегрузки (429)
// не передаётся, пока есть резервная модель. На последней попытке (final)
// клиент получает ответ модели как есть.
func (g *Gateway) forward(out *reply, r *http.Request, m models.Model, body map[string]any, stream, lastModel, final bool) result {
	w := out.w
	send := make(map[string]any, len(body)+1)
	for k, v := range body {
		send[k] = v
	}
	send["model"] = m.Upstream()
	if stream {
		// Без этого параметра поставщик не сообщает расход токенов в потоке.
		opts, _ := send["stream_options"].(map[string]any)
		merged := map[string]any{"include_usage": true}
		for k, v := range opts {
			if k != "include_usage" {
				merged[k] = v
			}
		}
		send["stream_options"] = merged
	}
	payload, err := json.Marshal(send)
	if err != nil {
		apiError(w, out.api, 500, "internal_error", "не удалось подготовить запрос")
		return result{status: 500, err: err, answered: true}
	}
	// Отмена нужна, чтобы оборвать соединение с моделью, если она замолчала посреди потока.
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(m.BaseURL, "/")+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		apiError(w, out.api, 500, "internal_error", "некорректный адрес модели")
		return result{status: 500, err: err, answered: true}
	}
	req.Header.Set("Content-Type", "application/json")
	if m.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+m.APIKey)
	}
	started := time.Now()
	resp, err := g.clientFor(m).Do(req)
	if err != nil {
		if !final && r.Context().Err() == nil {
			return result{status: 502, err: err, failed: true}
		}
		apiError(w, out.api, 502, "upstream_unavailable", "модель недоступна")
		return result{status: 502, err: err, answered: true, failed: true}
	}
	defer resp.Body.Close()
	g.Metrics.UpstreamDuration.WithLabelValues(m.ID).Observe(time.Since(started).Seconds())
	failed := resp.StatusCode >= 500
	if (failed && !final) || (resp.StatusCode == http.StatusTooManyRequests && !lastModel) {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		return result{status: resp.StatusCode, failed: failed}
	}
	res := result{status: resp.StatusCode, answered: true, failed: failed}

	w.Header().Set("X-Uzel-Model", m.ID)
	out.external = m.Zone == models.ZoneExternal
	if v := resp.Header.Get("Retry-After"); v != "" {
		w.Header().Set("Retry-After", v)
	}
	contentType := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(contentType, "text/event-stream") {
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			apiError(w, out.api, 502, "upstream_error", "ответ модели оборван")
			res.status, res.err, res.failed = 502, err, true
			return res
		}
		var parsed struct {
			Usage *usage `json:"usage"`
		}
		if json.Unmarshal(data, &parsed) == nil && parsed.Usage != nil {
			res.usage = *parsed.Usage
		}
		out.whole(resp.StatusCode, contentType, data)
		return res
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	// Балансировщик перед шлюзом не должен накапливать поток.
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(resp.StatusCode)
	flusher, _ := w.(http.Flusher)
	reader := bufio.NewReaderSize(resp.Body, 64<<10)
	idle := time.Duration(g.res().StreamIdleS) * time.Second
	watchdog := time.AfterFunc(idle, cancel)
	defer watchdog.Stop()
	for {
		line, err := reader.ReadBytes('\n')
		watchdog.Reset(idle)
		if len(line) > 0 {
			if bytes.HasPrefix(line, []byte("data:")) && bytes.Contains(line, []byte(`"usage"`)) {
				var chunk struct {
					Usage *usage `json:"usage"`
				}
				if json.Unmarshal(bytes.TrimSpace(line[5:]), &chunk) == nil && chunk.Usage != nil {
					res.usage = *chunk.Usage
				}
			}
			if werr := out.line(line); werr != nil {
				res.err = werr
				return res
			}
			if res.first.IsZero() {
				res.first = time.Now()
			}
			if flusher != nil && (len(line) <= 2 || err != nil) {
				flusher.Flush()
			}
		}
		if err != nil {
			// Поток мог оборваться без завершающей записи: клиент всё равно
			// должен получить придержанный текст и корректное окончание.
			out.end()
			if flusher != nil {
				flusher.Flush()
			}
			if err != io.EOF {
				res.err, res.failed = err, true
			}
			return res
		}
	}
}
