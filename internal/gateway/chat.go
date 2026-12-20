package gateway

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/miroslavrov/uzel/internal/anthropic"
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
	rec := store.Request{ID: store.NewID(), Time: started, KeyID: key.ID, KeyName: key.Name, Owner: key.Owner, Team: key.Team, Project: key.Project, API: api}
	w.Header().Set("X-Uzel-Request-Id", rec.ID)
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

	if ok, wait := g.limiter.allow(key.ID, key.RPM); !ok {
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
	res := g.Checker.Check(r.Context(), chat.Extract(original))
	rec.Reason, rec.Findings, rec.PolicyVersion = res.Reason, res.Findings, res.PolicyVersion

	// Маскирование нужно, только если запрос действительно уходит наружу.
	action := res.Action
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
	for i, m := range candidates {
		last := i == len(candidates)-1
		rec.ModelUsed, rec.Zone, rec.Fallback = m.ID, m.Zone, i > 0
		status, u, err := g.forward(out, r, m, body, rec.Stream, last)
		if errors.Is(err, errRetry) {
			g.Log.Warn("модель недоступна, переход к резервной", "model", m.ID, "status", status)
			continue
		}
		rec.Status = status
		rec.TokensIn, rec.TokensOut = u.PromptTokens, u.CompletionTokens
		rec.Cost = m.Cost(u.PromptTokens, u.CompletionTokens)
		if err != nil {
			rec.Error = "upstream_error"
			g.Log.Warn("ошибка обращения к модели", "model", m.ID, "err", err)
		}
		break
	}
	rec.DurationMS = int(time.Since(started).Milliseconds())
	g.budgets.addSpend(key, rec.Cost)
	g.logRequest(rec)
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

var errRetry = errors.New("retry")

// forward отправляет запрос модели и передаёт ответ клиенту.
// Пока клиенту ничего не отправлено, сбой модели возвращается как errRetry,
// если есть следующая модель в резервной цепочке.
func (g *Gateway) forward(out *reply, r *http.Request, m models.Model, body map[string]any, stream, last bool) (int, usage, error) {
	var u usage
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
		return 500, u, err
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, strings.TrimRight(m.BaseURL, "/")+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		apiError(w, out.api, 500, "internal_error", "некорректный адрес модели")
		return 500, u, err
	}
	req.Header.Set("Content-Type", "application/json")
	if m.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+m.APIKey)
	}
	resp, err := g.clientFor(m).Do(req)
	if err != nil {
		if !last && r.Context().Err() == nil {
			return 502, u, errRetry
		}
		apiError(w, out.api, 502, "upstream_unavailable", "модель недоступна")
		return 502, u, err
	}
	defer resp.Body.Close()
	if !last && (resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests) {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		return resp.StatusCode, u, errRetry
	}

	w.Header().Set("X-Uzel-Model", m.ID)
	if v := resp.Header.Get("Retry-After"); v != "" {
		w.Header().Set("Retry-After", v)
	}
	contentType := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(contentType, "text/event-stream") {
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			apiError(w, out.api, 502, "upstream_error", "ответ модели оборван")
			return 502, u, err
		}
		var parsed struct {
			Usage *usage `json:"usage"`
		}
		if json.Unmarshal(data, &parsed) == nil && parsed.Usage != nil {
			u = *parsed.Usage
		}
		out.whole(resp.StatusCode, contentType, data)
		return resp.StatusCode, u, nil
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(resp.StatusCode)
	flusher, _ := w.(http.Flusher)
	reader := bufio.NewReaderSize(resp.Body, 64<<10)
	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			if bytes.HasPrefix(line, []byte("data:")) && bytes.Contains(line, []byte(`"usage"`)) {
				var chunk struct {
					Usage *usage `json:"usage"`
				}
				if json.Unmarshal(bytes.TrimSpace(line[5:]), &chunk) == nil && chunk.Usage != nil {
					u = *chunk.Usage
				}
			}
			if werr := out.line(line); werr != nil {
				return resp.StatusCode, u, werr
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
			if err == io.EOF {
				return resp.StatusCode, u, nil
			}
			return resp.StatusCode, u, err
		}
	}
}
