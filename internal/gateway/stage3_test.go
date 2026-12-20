package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/miroslavrov/uzel/internal/egress"
	"github.com/miroslavrov/uzel/internal/policy"
	"github.com/miroslavrov/uzel/internal/rules"
)

// echo подменяет внешнюю модель: она повторяет последнее сообщение запроса.
// При потоковой выдаче ответ режется на части по три символа, чтобы метки рвались.
func echo(e *env) {
	e.ext.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.ext.calls.Add(1)
		b, _ := io.ReadAll(r.Body)
		e.ext.last.Store(string(b))
		var in struct {
			Stream   bool `json:"stream"`
			Messages []struct {
				Content any `json:"content"`
			} `json:"messages"`
		}
		json.Unmarshal(b, &in)
		last, _ := in.Messages[len(in.Messages)-1].Content.(string)
		answer := "Получено: " + last
		if !in.Stream {
			out, _ := json.Marshal(map[string]any{"id": "chatcmpl-1",
				"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": answer}}},
				"usage":   map[string]int{"prompt_tokens": 10, "completion_tokens": 5}})
			w.Header().Set("Content-Type", "application/json")
			w.Write(out)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for runes := []rune(answer); len(runes) > 0; {
			n := min(3, len(runes))
			part, _ := json.Marshal(map[string]any{"id": "chatcmpl-1", "choices": []any{map[string]any{"index": 0, "delta": map[string]any{"content": string(runes[:n])}}}})
			fmt.Fprintf(w, "data: %s\n\n", part)
			runes = runes[n:]
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":7,\"completion_tokens\":3}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	})
}

func maskPolicy(t *testing.T, e *env) {
	t.Helper()
	p := e.gw.Checker.Policy()
	p.Actions = map[rules.Class]policy.Action{rules.ClassSecret: policy.Block, rules.ClassPersonal: policy.Mask, rules.ClassInternal: policy.Local, rules.ClassDocument: policy.Local}
	if err := e.gw.ApplyPolicy(p); err != nil {
		t.Fatal(err)
	}
}

// streamText собирает текст потокового ответа в формате OpenAI.
func streamText(t *testing.T, body string) string {
	t.Helper()
	var out strings.Builder
	for _, line := range strings.Split(body, "\n") {
		data, ok := strings.CutPrefix(line, "data: ")
		if !ok || data == "[DONE]" {
			continue
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			t.Fatalf("часть потока не разобрана: %s", data)
		}
		for _, c := range chunk.Choices {
			out.WriteString(c.Delta.Content)
		}
	}
	return out.String()
}

func TestMasking(t *testing.T) {
	e := setup(t)
	echo(e)
	maskPolicy(t, e)

	resp, body := e.chat(t, "ext-1", "Мой ИНН 7707083893, проверь договор. Ещё раз: 7707083893")
	if resp.StatusCode != 200 || resp.Header.Get("X-Uzel-Decision") != "mask" || resp.Header.Get("X-Uzel-Model") != "ext-1" {
		t.Fatalf("%d %v %s", resp.StatusCode, resp.Header, body)
	}
	sent := e.ext.last.Load().(string)
	if strings.Contains(sent, "7707083893") || strings.Count(sent, "[[ИНН_1]]") != 2 {
		t.Fatalf("внешняя модель получила исходное значение: %s", sent)
	}
	if !strings.Contains(body, "Мой ИНН 7707083893, проверь договор. Ещё раз: 7707083893") {
		t.Fatalf("значение не возвращено в ответ: %s", body)
	}
	if l := e.lastLog(t); l.Decision != "mask" || l.Zone != "external" || l.TokensIn != 10 {
		t.Fatalf("журнал: %+v", l)
	}

	// Потоковый ответ: метка приходит разорванной на части.
	req := `{"model":"ext-1","stream":true,"messages":[{"role":"user","content":"ИНН 7707083893 верный?"}]}`
	resp, body = e.do(t, "POST", "/v1/chat/completions", e.secret, req)
	if got := streamText(t, body); got != "Получено: ИНН 7707083893 верный?" {
		t.Fatalf("поток: %q\n%s", got, body)
	}
	if !strings.HasSuffix(strings.TrimSpace(body), "data: [DONE]") {
		t.Fatalf("поток не завершён: %s", body)
	}
	if l := e.lastLog(t); l.TokensIn != 7 || l.TokensOut != 3 {
		t.Fatalf("расход в потоке: %+v", l)
	}

	// Секрет рядом с персональными данными: действует самое строгое решение.
	calls := e.ext.calls.Load()
	resp, _ = e.chat(t, "ext-1", "ИНН 7707083893, token: ghp_0123456789abcdefghijklmnopqrstuvwxyzAB")
	if resp.StatusCode != 403 || e.ext.calls.Load() != calls {
		t.Fatalf("секрет должен отклоняться: %d", resp.StatusCode)
	}
	// Локальной модели маскирование не нужно.
	resp, _ = e.chat(t, "local-1", "ИНН 7707083893")
	if resp.Header.Get("X-Uzel-Decision") != "local" || !strings.Contains(e.local.last.Load().(string), "7707083893") {
		t.Fatalf("локальная модель: %v", resp.Header)
	}
}

type fakeDetector struct {
	calls atomic.Int32
	fail  atomic.Bool
}

func (d *fakeDetector) Wants(text string) bool { return len([]rune(text)) >= 30 }
func (d *fakeDetector) Internal(_ context.Context, text string) (bool, error) {
	d.calls.Add(1)
	if d.fail.Load() {
		return false, errors.New("сбой")
	}
	return strings.Contains(text, "Конфиденциально"), nil
}

func TestDetector(t *testing.T) {
	e := setup(t)
	d := &fakeDetector{}
	e.gw.Checker.Detector = d

	resp, _ := e.chat(t, "ext-1", "Конфиденциально. Протокол совещания о планах на следующий год.")
	if resp.Header.Get("X-Uzel-Model") != "local-1" {
		t.Fatalf("внутренний документ ушёл наружу: %v", resp.Header)
	}
	l := e.lastLog(t)
	if l.Decision != "local" || l.Reason != "document:detector" || len(l.Findings) != 1 || l.Findings[0].Message != 0 {
		t.Fatalf("журнал: %+v", l)
	}
	if resp, _ = e.chat(t, "ext-1", "Объясни, пожалуйста, как устроен индекс в базе данных."); resp.Header.Get("X-Uzel-Model") != "ext-1" {
		t.Fatalf("обычный текст: %v", resp.Header)
	}
	n := d.calls.Load()
	if e.chat(t, "ext-1", "привет"); d.calls.Load() != n {
		t.Fatal("короткий текст детектору не показывается")
	}
	// Если правила уже отправили запрос в локальную модель, детектор не нужен.
	if e.chat(t, "ext-1", "Проект Гранит: подробное описание архитектуры и сроков."); d.calls.Load() != n {
		t.Fatal("детектор вызван без необходимости")
	}
	// Сбой детектора — не «чисто».
	d.fail.Store(true)
	resp, _ = e.chat(t, "ext-1", "Ещё один достаточно длинный текст для проверки детектором.")
	if resp.Header.Get("X-Uzel-Model") != "local-1" || e.lastLog(t).Reason != "check_error:detector" {
		t.Fatalf("сбой детектора: %v %+v", resp.Header, e.lastLog(t))
	}
	// Документ нельзя замаскировать: при действии «маскирование» он остаётся в локальной зоне.
	d.fail.Store(false)
	p := e.gw.Checker.Policy()
	p.Actions[rules.ClassDocument] = policy.Mask
	if err := e.gw.ApplyPolicy(p); err != nil {
		t.Fatal(err)
	}
	resp, _ = e.chat(t, "ext-1", "Конфиденциально. Приказ о премировании сотрудников отдела.")
	if resp.Header.Get("X-Uzel-Model") != "local-1" || resp.Header.Get("X-Uzel-Decision") != "local" {
		t.Fatalf("документ при маскировании: %v", resp.Header)
	}
}

func (e *env) messages(t *testing.T, body string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest("POST", e.srv.URL+"/v1/messages", strings.NewReader(body))
	req.Header.Set("x-api-key", e.secret)
	req.Header.Set("anthropic-version", "2023-06-01")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func TestAnthropicAPI(t *testing.T) {
	e := setup(t)
	echo(e)
	maskPolicy(t, e)

	resp, body := e.messages(t, `{"model":"ext-1","max_tokens":64,"system":"Ты помощник.","messages":[{"role":"user","content":[{"type":"text","text":"ИНН 7707083893 верный?"}]}]}`)
	if resp.StatusCode != 200 {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	var msg struct {
		Type, Role, Model string
		StopReason        string `json:"stop_reason"`
		Content           []struct{ Type, Text string }
		Usage             struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		}
	}
	if err := json.Unmarshal([]byte(body), &msg); err != nil {
		t.Fatal(err)
	}
	if msg.Type != "message" || msg.Role != "assistant" || msg.Model != "ext-1" || msg.StopReason != "end_turn" || msg.Usage.InputTokens != 10 ||
		len(msg.Content) != 1 || msg.Content[0].Text != "Получено: ИНН 7707083893 верный?" {
		t.Fatalf("ответ: %s", body)
	}
	sent := e.ext.last.Load().(string)
	if !strings.Contains(sent, `{"content":"Ты помощник.","role":"system"}`) || strings.Contains(sent, "7707083893") || !strings.Contains(sent, `"model":"gpt-x"`) {
		t.Fatalf("модель получила: %s", sent)
	}
	if l := e.lastLog(t); l.API != "anthropic" || l.Decision != "mask" || l.Findings[0].Rule != "inn" {
		t.Fatalf("журнал: %+v", l)
	}

	resp, body = e.messages(t, `{"model":"ext-1","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"ИНН 7707083893 верный?"}]}`)
	var names []string
	var text strings.Builder
	for _, line := range strings.Split(body, "\n") {
		if name, ok := strings.CutPrefix(line, "event: "); ok {
			if len(names) == 0 || names[len(names)-1] != name {
				names = append(names, name)
			}
		}
		if data, ok := strings.CutPrefix(line, "data: "); ok {
			var ev struct {
				Delta struct{ Text string }
			}
			json.Unmarshal([]byte(data), &ev)
			text.WriteString(ev.Delta.Text)
		}
	}
	if got := strings.Join(names, " "); got != "message_start content_block_start content_block_delta content_block_stop message_delta message_stop" {
		t.Fatalf("события: %s\n%s", got, body)
	}
	if text.String() != "Получено: ИНН 7707083893 верный?" || !strings.Contains(body, `"input_tokens":7`) {
		t.Fatalf("поток: %q", text.String())
	}

	// Ошибки шлюза — тоже в формате Anthropic.
	resp, body = e.messages(t, `{"model":"нет","max_tokens":1,"messages":[{"role":"user","content":"x"}]}`)
	if resp.StatusCode != 404 || !strings.Contains(body, `"type":"not_found_error"`) {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	resp, body = e.messages(t, `{"model":"ext-1","max_tokens":1,"messages":[{"role":"user","content":"token: ghp_0123456789abcdefghijklmnopqrstuvwxyzAB"}]}`)
	if resp.StatusCode != 403 || !strings.Contains(body, `"type":"permission_error"`) {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	// Результат инструмента проверяется так же, как текст пользователя.
	resp, _ = e.messages(t, `{"model":"ext-1","max_tokens":1,"messages":[{"role":"user","content":"прочитай"},{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"read","input":{}}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"Проект Гранит"}]}]}`)
	if resp.Header.Get("X-Uzel-Model") != "local-1" {
		t.Fatalf("результат инструмента ушёл наружу: %v", resp.Header)
	}
}

func TestEgress(t *testing.T) {
	e := setup(t)
	var seen atomic.Int32
	p := &egress.Proxy{Allow: []string{strings.TrimPrefix(e.ext.srv.URL, "http://")}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.Add(1)
		p.ServeHTTP(w, r)
	}))
	defer proxy.Close()
	if err := e.gw.UseEgress(proxy.URL); err != nil {
		t.Fatal(err)
	}
	if resp, body := e.chat(t, "ext-1", "привет"); resp.StatusCode != 200 || seen.Load() != 1 {
		t.Fatalf("внешняя модель должна вызываться через прокси: %d %s, обращений %d", resp.StatusCode, body, seen.Load())
	}
	if resp, _ := e.chat(t, "local-1", "привет"); resp.StatusCode != 200 || seen.Load() != 1 {
		t.Fatalf("локальная модель вызывается напрямую: обращений к прокси %d", seen.Load())
	}
	// Адрес не из списка: прокси не пропускает запрос, модель его не получает.
	p.Allow = []string{"other:1"}
	calls := e.ext.calls.Load()
	if resp, _ := e.chat(t, "ext-1", "привет"); resp.StatusCode != 403 || e.ext.calls.Load() != calls {
		t.Fatalf("прокси пропустил запрещённый адрес: %d", resp.StatusCode)
	}
	if err := e.gw.UseEgress("не адрес"); err == nil {
		t.Fatal("некорректный адрес прокси должен быть ошибкой")
	}
}
