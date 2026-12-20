package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miroslavrov/uzel/internal/check"
	"github.com/miroslavrov/uzel/internal/models"
	"github.com/miroslavrov/uzel/internal/policy"
	"github.com/miroslavrov/uzel/internal/store"
)

type upstream struct {
	srv   *httptest.Server
	calls atomic.Int32
	fail  atomic.Bool
	last  atomic.Value // последнее тело запроса
}

func newUpstream(t *testing.T, name string) *upstream {
	u := &upstream{}
	u.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u.calls.Add(1)
		b, _ := io.ReadAll(r.Body)
		u.last.Store(string(b))
		if u.fail.Load() {
			http.Error(w, "сбой", 503)
			return
		}
		var in struct {
			Stream bool `json:"stream"`
		}
		json.Unmarshal(b, &in)
		if in.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":\"%s\"}}]}\n\n", name)
			fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":7,\"completion_tokens\":3}}\n\n")
			fmt.Fprint(w, "data: [DONE]\n\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"choices":[{"message":{"role":"assistant","content":"%s"}}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`, name)
	}))
	t.Cleanup(u.srv.Close)
	return u
}

type env struct {
	gw         *Gateway
	srv        *httptest.Server
	st         *store.Memory
	local, ext *upstream
	secret     string
}

func setup(t *testing.T, opts ...func(*Gateway)) *env {
	e := &env{st: store.NewMemory(), local: newUpstream(t, "local"), ext: newUpstream(t, "ext")}
	set, err := models.Validate([]models.Model{
		{ID: "local-1", Zone: models.ZoneLocal, BaseURL: e.local.srv.URL},
		{ID: "ext-1", Zone: models.ZoneExternal, BaseURL: e.ext.srv.URL, UpstreamModel: "gpt-x", PriceIn: 100, PriceOut: 200, Fallback: []string{"local-1"}},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	reg := &models.Registry{}
	reg.Set(set)
	ch, _ := check.New(policy.Default())
	e.gw = New(e.st, ch, reg, "admin-token", "hybrid", slog.New(slog.NewTextHandler(io.Discard, nil)))
	p := policy.Default()
	p.LocalModel = "local-1"
	p.Dictionary.Codenames = []string{"Гранит"}
	if err := e.gw.ApplyPolicy(p); err != nil {
		t.Fatal(err)
	}
	for _, opt := range opts {
		opt(e.gw)
	}
	e.srv = httptest.NewServer(e.gw.Handler())
	t.Cleanup(e.srv.Close)

	var prefix string
	e.secret, prefix = store.NewSecret()
	e.st.CreateKey(context.Background(), store.Key{ID: "k1", Name: "тест", Prefix: prefix, Hash: store.HashSecret(e.secret), CreatedAt: time.Now()})
	return e
}

func (e *env) do(t *testing.T, method, path, token, body string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(method, e.srv.URL+path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func (e *env) chat(t *testing.T, model, content string) (*http.Response, string) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"model": model, "messages": []any{map[string]string{"role": "user", "content": content}}})
	return e.do(t, "POST", "/v1/chat/completions", e.secret, string(body))
}

func (e *env) lastLog(t *testing.T) store.Request {
	t.Helper()
	list, _ := e.st.ListRequests(context.Background(), store.RequestFilter{Limit: 1})
	if len(list) == 0 {
		t.Fatal("журнал пуст")
	}
	return list[0]
}

func TestCleanRequestGoesExternal(t *testing.T) {
	e := setup(t)
	resp, body := e.chat(t, "ext-1", "напиши функцию сложения")
	if resp.StatusCode != 200 || !strings.Contains(body, "ext") {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	if resp.Header.Get("X-Uzel-Decision") != "external" || resp.Header.Get("X-Uzel-Model") != "ext-1" {
		t.Errorf("заголовки: %v", resp.Header)
	}
	if !strings.Contains(e.ext.last.Load().(string), `"model":"gpt-x"`) {
		t.Errorf("модель не переименована для поставщика: %s", e.ext.last.Load())
	}
	l := e.lastLog(t)
	if l.TokensIn != 10 || l.TokensOut != 5 || l.Zone != "external" || l.Cost != 0.002 {
		t.Errorf("журнал: %+v", l)
	}
}

func TestSensitiveRequestStaysLocal(t *testing.T) {
	e := setup(t)
	for _, text := range []string{"проект Гранит задерживается", "ИНН клиента 7707083893"} {
		resp, body := e.chat(t, "ext-1", text)
		if resp.StatusCode != 200 || !strings.Contains(body, "local") {
			t.Fatalf("%q: %d %s", text, resp.StatusCode, body)
		}
		if resp.Header.Get("X-Uzel-Decision") != "local" {
			t.Errorf("%q: решение %s", text, resp.Header.Get("X-Uzel-Decision"))
		}
	}
	if n := e.ext.calls.Load(); n != 0 {
		t.Fatalf("внешняя модель получила %d запросов с чувствительными данными", n)
	}
}

func TestSecretIsBlocked(t *testing.T) {
	e := setup(t)
	secret := "ghp_" + strings.Repeat("a1B2", 9)
	body := fmt.Sprintf(`{"model":"local-1","messages":[
	 {"role":"user","content":"посмотри файл"},
	 {"role":"tool","tool_call_id":"c","content":"GITHUB_TOKEN=%s"},
	 {"role":"user","content":"что там?"}]}`, secret)
	resp, out := e.do(t, "POST", "/v1/chat/completions", e.secret, body)
	if resp.StatusCode != 403 || !strings.Contains(out, "blocked_by_policy") {
		t.Fatalf("%d %s", resp.StatusCode, out)
	}
	if e.local.calls.Load()+e.ext.calls.Load() != 0 {
		t.Fatal("заблокированный запрос дошёл до модели")
	}
	l := e.lastLog(t)
	if l.Decision != "block" || len(l.Findings) == 0 || l.Findings[0].Message != 1 {
		t.Errorf("журнал: %+v", l)
	}
	// В журнале нет ни содержимого запроса, ни найденного значения.
	raw, _ := json.Marshal(l)
	if strings.Contains(string(raw), secret) || strings.Contains(string(raw), "посмотри") {
		t.Errorf("содержимое запроса попало в журнал: %s", raw)
	}
}

func TestNoLocalModelBlocks(t *testing.T) {
	e := setup(t)
	p := policy.Default()
	if err := e.gw.ApplyPolicy(p); err != nil {
		t.Fatal(err)
	}
	resp, out := e.chat(t, "ext-1", "паспорт 4510 123456 выдан")
	if resp.StatusCode != 403 || !strings.Contains(out, "no_local_model") || e.ext.calls.Load() != 0 {
		t.Fatalf("%d %s", resp.StatusCode, out)
	}
}

func TestFallback(t *testing.T) {
	e := setup(t)
	// Внешняя модель недоступна: чистый запрос уходит в резервную локальную.
	e.ext.fail.Store(true)
	resp, body := e.chat(t, "ext-1", "привет")
	if resp.StatusCode != 200 || !strings.Contains(body, "local") {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	if l := e.lastLog(t); !l.Fallback || l.ModelUsed != "local-1" {
		t.Errorf("журнал: %+v", l)
	}
	// Локальная модель недоступна: чувствительный запрос наружу не уходит.
	e.ext.fail.Store(false)
	e.local.fail.Store(true)
	before := e.ext.calls.Load()
	resp, _ = e.chat(t, "ext-1", "проект Гранит")
	if resp.StatusCode != 503 {
		t.Fatalf("ожидался отказ 503, получено %d", resp.StatusCode)
	}
	if e.ext.calls.Load() != before {
		t.Fatal("чувствительный запрос ушёл во внешнюю модель при сбое локальной")
	}
}

func TestStreamUsage(t *testing.T) {
	e := setup(t)
	resp, body := e.do(t, "POST", "/v1/chat/completions", e.secret, `{"model":"ext-1","stream":true,"messages":[{"role":"user","content":"привет"}]}`)
	if resp.StatusCode != 200 || !strings.Contains(body, "[DONE]") {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	if !strings.Contains(e.ext.last.Load().(string), `"include_usage":true`) {
		t.Error("у поставщика не запрошен расход токенов в потоке")
	}
	if l := e.lastLog(t); l.TokensIn != 7 || l.TokensOut != 3 || !l.Stream {
		t.Errorf("журнал: %+v", l)
	}
}

func TestKeys(t *testing.T) {
	e := setup(t)
	if resp, _ := e.do(t, "POST", "/v1/chat/completions", "uz_wrong", `{}`); resp.StatusCode != 401 {
		t.Errorf("чужой ключ: %d", resp.StatusCode)
	}
	if resp, _ := e.do(t, "GET", "/admin/api/keys", e.secret, ""); resp.StatusCode != 401 {
		t.Errorf("виртуальный ключ не должен открывать служебный API: %d", resp.StatusCode)
	}
	resp, out := e.do(t, "POST", "/admin/api/keys", "admin-token", `{"name":"только локальная","models":["local-1"]}`)
	if resp.StatusCode != 201 {
		t.Fatalf("%d %s", resp.StatusCode, out)
	}
	var created struct {
		Secret string
		Key    store.Key
	}
	json.Unmarshal([]byte(out), &created)
	if strings.Contains(out, store.HashSecret(created.Secret)) {
		t.Error("хеш ключа не должен выдаваться наружу")
	}
	body := `{"model":"ext-1","messages":[{"role":"user","content":"привет"}]}`
	if resp, _ := e.do(t, "POST", "/v1/chat/completions", created.Secret, body); resp.StatusCode != 403 {
		t.Errorf("запрещённая модель: %d", resp.StatusCode)
	}
	if _, out := e.do(t, "GET", "/v1/models", created.Secret, ""); strings.Contains(out, "ext-1") || !strings.Contains(out, "local-1") {
		t.Errorf("список моделей: %s", out)
	}
	if resp, _ := e.do(t, "DELETE", "/admin/api/keys/"+created.Key.ID, "admin-token", ""); resp.StatusCode != 204 {
		t.Errorf("отзыв: %d", resp.StatusCode)
	}
	if resp, _ := e.do(t, "GET", "/v1/models", created.Secret, ""); resp.StatusCode != 401 {
		t.Errorf("отозванный ключ: %d", resp.StatusCode)
	}
}

func TestPolicyAPI(t *testing.T) {
	e := setup(t)
	resp, out := e.do(t, "PUT", "/admin/api/policy", "admin-token", `{"actions":{"secret":"block"},"on_error":"external"}`)
	if resp.StatusCode != 400 {
		t.Fatalf("политика с on_error=external должна отклоняться: %d %s", resp.StatusCode, out)
	}
	resp, out = e.do(t, "PUT", "/admin/api/policy", "admin-token", `{"local_model":"ext-1"}`)
	if resp.StatusCode != 400 {
		t.Fatalf("внешняя модель в роли локальной должна отклоняться: %d %s", resp.StatusCode, out)
	}
	resp, out = e.do(t, "PUT", "/admin/api/policy", "admin-token", `{"local_model":"local-1","actions":{"personal":"block"}}`)
	if resp.StatusCode != 200 || !strings.Contains(out, `"version":1`) {
		t.Fatalf("%d %s", resp.StatusCode, out)
	}
	if resp, _ := e.chat(t, "ext-1", "ИНН клиента 7707083893"); resp.StatusCode != 403 {
		t.Errorf("новая политика не применилась: %d", resp.StatusCode)
	}
	if l := e.lastLog(t); l.PolicyVersion != 1 {
		t.Errorf("версия политики в журнале: %d", l.PolicyVersion)
	}
}

func TestBadBody(t *testing.T) {
	e := setup(t)
	if resp, _ := e.do(t, "POST", "/v1/chat/completions", e.secret, `не json`); resp.StatusCode != 400 {
		t.Errorf("%d", resp.StatusCode)
	}
	if resp, _ := e.chat(t, "нет-такой", "привет"); resp.StatusCode != 404 {
		t.Errorf("%d", resp.StatusCode)
	}
}
