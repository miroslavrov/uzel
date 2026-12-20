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

	"github.com/miroslavrov/uzel/internal/chat"
	"github.com/miroslavrov/uzel/internal/models"
	"github.com/miroslavrov/uzel/internal/policy"
	"github.com/miroslavrov/uzel/internal/store"
)

type usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
}

func (g *Gateway) handleChat(w http.ResponseWriter, r *http.Request, key store.Key) {
	started := time.Now()
	rec := store.Request{ID: store.NewID(), Time: started, KeyID: key.ID, KeyName: key.Name, Owner: key.Owner, Team: key.Team, Project: key.Project, API: "openai"}
	w.Header().Set("X-Uzel-Request-Id", rec.ID)
	// Отказ пишется в журнал так же, как и успешный запрос.
	fail := func(status int, code, msg string) {
		rec.Status, rec.Error = status, code
		rec.DurationMS = int(time.Since(started).Milliseconds())
		if rec.Decision != "" {
			w.Header().Set("X-Uzel-Decision", rec.Decision)
		}
		writeError(w, status, code, msg)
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
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		fail(400, "invalid_json", "тело запроса не является объектом JSON")
		return
	}
	rec.ModelRequested, _ = body["model"].(string)
	rec.Stream, _ = body["stream"].(bool)

	requested, ok := g.Models.Get(rec.ModelRequested)
	if !ok {
		fail(404, "model_not_found", fmt.Sprintf("модель %q не подключена", rec.ModelRequested))
		return
	}
	if !key.Allows(requested.ID) {
		fail(403, "model_not_allowed", fmt.Sprintf("ключу не разрешена модель %q", requested.ID))
		return
	}

	// Проверяются все сообщения запроса, включая результаты инструментов.
	res := g.Checker.Check(r.Context(), chat.Extract(body))
	rec.Decision, rec.Reason = string(res.Action), res.Reason
	rec.Findings, rec.PolicyVersion = res.Findings, res.PolicyVersion

	target, code, msg := g.route(requested, res.Action)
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
	for i, m := range candidates {
		last := i == len(candidates)-1
		rec.ModelUsed, rec.Zone, rec.Fallback = m.ID, m.Zone, i > 0
		status, u, err := g.forward(w, r, m, body, rec.Stream, last)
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
	case policy.External:
		return requested, "", ""
	case policy.Block:
		return m, "blocked_by_policy", "запрос отклонён политикой безопасности: в нём найдены данные, которые запрещено передавать моделям"
	default:
		// Маскирование появится на третьем этапе; до тех пор применяется
		// более строгое действие — локальная модель.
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
func (g *Gateway) forward(w http.ResponseWriter, r *http.Request, m models.Model, body map[string]any, stream, last bool) (int, usage, error) {
	var u usage
	out := make(map[string]any, len(body)+1)
	for k, v := range body {
		out[k] = v
	}
	out["model"] = m.Upstream()
	if stream {
		// Без этого параметра поставщик не сообщает расход токенов в потоке.
		opts, _ := out["stream_options"].(map[string]any)
		merged := map[string]any{"include_usage": true}
		for k, v := range opts {
			if k != "include_usage" {
				merged[k] = v
			}
		}
		out["stream_options"] = merged
	}
	payload, err := json.Marshal(out)
	if err != nil {
		writeError(w, 500, "internal_error", "не удалось подготовить запрос")
		return 500, u, err
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, strings.TrimRight(m.BaseURL, "/")+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		writeError(w, 500, "internal_error", "некорректный адрес модели")
		return 500, u, err
	}
	req.Header.Set("Content-Type", "application/json")
	if m.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+m.APIKey)
	}
	resp, err := g.Client.Do(req)
	if err != nil {
		if !last && r.Context().Err() == nil {
			return 502, u, errRetry
		}
		writeError(w, 502, "upstream_unavailable", "модель недоступна")
		return 502, u, err
	}
	defer resp.Body.Close()
	if !last && (resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests) {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		return resp.StatusCode, u, errRetry
	}

	w.Header().Set("X-Uzel-Model", m.ID)
	for _, h := range []string{"Content-Type", "Retry-After"} {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	isStream := strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream")
	if !isStream {
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			writeError(w, 502, "upstream_error", "ответ модели оборван")
			return 502, u, err
		}
		var parsed struct {
			Usage *usage `json:"usage"`
		}
		if json.Unmarshal(data, &parsed) == nil && parsed.Usage != nil {
			u = *parsed.Usage
		}
		w.WriteHeader(resp.StatusCode)
		w.Write(data)
		return resp.StatusCode, u, nil
	}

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
			if _, werr := w.Write(line); werr != nil {
				return resp.StatusCode, u, werr
			}
			if flusher != nil && (len(line) <= 2 || err != nil) {
				flusher.Flush()
			}
		}
		if err == io.EOF {
			return resp.StatusCode, u, nil
		}
		if err != nil {
			return resp.StatusCode, u, err
		}
	}
}
