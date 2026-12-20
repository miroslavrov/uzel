package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/miroslavrov/uzel/internal/catalog"
	"github.com/miroslavrov/uzel/internal/models"
	"github.com/miroslavrov/uzel/internal/store"
)

// withSettings загружает перечень из моделей, с которыми создан шлюз, как это делает запуск.
func withSettings(t *testing.T, e *env) {
	t.Helper()
	e.gw.Box = catalog.NewBox([]byte("главный секрет установки для проверок"))
	if err := e.gw.InitSettings(context.Background(), e.gw.Models.List()); err != nil {
		t.Fatal(err)
	}
}

type catalogResp struct {
	Version   int `json:"version"`
	Providers []struct {
		ID, Name, Zone string
		BaseURL        string `json:"base_url"`
		Key            string
	}
	Models []catalog.Model
}

func (e *env) catalog(t *testing.T) catalogResp {
	t.Helper()
	resp, body := e.do(t, "GET", "/admin/api/catalog", e.admin(t), "")
	if resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode, body)
	}
	var c catalogResp
	if err := json.Unmarshal([]byte(body), &c); err != nil {
		t.Fatal(err)
	}
	return c
}

// keyed — поставщик, который запоминает присланный ключ.
func keyed(t *testing.T, name string) (*httptest.Server, *atomic.Value) {
	var auth atomic.Value
	auth.Store("")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth.Store(r.Header.Get("Authorization"))
		if strings.HasSuffix(r.URL.Path, "/models") {
			if r.Header.Get("Authorization") != "Bearer sk-panel-secret" {
				http.Error(w, "нет", 401)
				return
			}
			fmt.Fprint(w, `{"data":[]}`)
			return
		}
		fmt.Fprintf(w, `{"choices":[{"message":{"role":"assistant","content":"%s"}}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`, name)
	}))
	t.Cleanup(srv.Close)
	return srv, &auth
}

func TestCatalogFromPanel(t *testing.T) {
	e := setup(t)
	withSettings(t, e)
	c := e.catalog(t)
	if c.Version != 1 || len(c.Providers) != 2 || len(c.Models) != 2 {
		t.Fatalf("начальный перечень: %+v", c)
	}
	localP, extP := c.Providers[0].ID, c.Providers[1].ID
	if c.Providers[0].Zone != "local" {
		localP, extP = extP, localP
	}
	third, sent := keyed(t, "третий")

	put := func(version int, providers, list string) (*http.Response, string) {
		return e.do(t, "PUT", "/admin/api/catalog", e.admin(t), fmt.Sprintf(`{"version":%d,"providers":[%s],"models":[%s]}`, version, providers, list))
	}
	providers := fmt.Sprintf(`{"id":%q,"zone":"local","base_url":%q},{"id":%q,"zone":"external","base_url":%q},{"id":"third","name":"Третий","zone":"external","base_url":%q,"api_key":"sk-panel-secret"}`,
		localP, e.local.srv.URL, extP, e.ext.srv.URL, third.URL)
	// Цепочка ext-1: сначала модель другого поставщика, затем локальная.
	list := fmt.Sprintf(`{"id":"local-1","provider":%q},{"id":"ext-1","provider":%q,"upstream_model":"gpt-x","price_in":100,"price_out":200,"fallback":["third-1","local-1"]},{"id":"third-1","provider":"third","price_in":5}`, localP, extP)

	// Наблюдатель перечень читает, но не меняет.
	if resp, _ := e.do(t, "PUT", "/admin/api/catalog", e.token(t, "viewer", store.RoleViewer), `{}`); resp.StatusCode != 403 {
		t.Fatalf("наблюдатель: %d", resp.StatusCode)
	}
	resp, body := put(1, providers, list)
	if resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode, body)
	}
	// Ключ не возвращается и в хранилище лежит зашифрованным.
	doc, _ := e.st.GetDoc(context.Background(), docCatalog)
	if strings.Contains(body, "sk-panel-secret") || strings.Contains(string(doc.Value), "sk-panel-secret") || !strings.Contains(string(doc.Value), `"secret":"v1:`) {
		t.Fatalf("ключ поставщика раскрыт: %s / %s", body, doc.Value)
	}
	if !strings.Contains(body, `"key":"panel"`) || !strings.Contains(body, `"version":2`) {
		t.Fatal(body)
	}

	// Новая модель доступна сразу, ключ поставщика уходит в запросе.
	if resp, body := e.chat(t, "third-1", "привет"); resp.StatusCode != 200 || !strings.Contains(body, "третий") {
		t.Fatal(resp.StatusCode, body)
	}
	if sent.Load() != "Bearer sk-panel-secret" {
		t.Fatalf("ключ поставщика: %q", sent.Load())
	}
	// Сбой основного поставщика: запрос уходит модели другого поставщика.
	e.ext.fail.Store(true)
	if resp, body := e.chat(t, "ext-1", "привет"); resp.Header.Get("X-Uzel-Model") != "third-1" || !strings.Contains(body, "третий") {
		t.Fatalf("резервная модель другого поставщика: %s %s", resp.Header.Get("X-Uzel-Model"), body)
	}
	e.ext.fail.Store(false)

	// Проверка связи идёт с сохранённым ключом.
	if _, body := e.do(t, "POST", "/admin/api/providers/third/check", e.admin(t), ""); !strings.Contains(body, `"ok":true`) {
		t.Fatal(body)
	}
	if resp, _ := e.do(t, "POST", "/admin/api/providers/нет/check", e.admin(t), ""); resp.StatusCode != 404 {
		t.Fatal(resp.StatusCode)
	}

	// Устаревшая версия отклоняется.
	if resp, _ := put(1, providers, list); resp.StatusCode != 409 {
		t.Fatalf("устаревшая версия: %d", resp.StatusCode)
	}
	// Повторная запись без ключа сохраняет прежний ключ.
	keep := strings.Replace(providers, `,"api_key":"sk-panel-secret"`, "", 1)
	if resp, body := put(2, keep, list); resp.StatusCode != 200 || !strings.Contains(body, `"key":"panel"`) {
		t.Fatal(resp.StatusCode, body)
	}

	bad := map[string][2]string{
		"локальная модель с внешней резервной":   {keep, strings.Replace(list, `{"id":"local-1","provider":"`+localP+`"}`, `{"id":"local-1","provider":"`+localP+`","fallback":["ext-1"]}`, 1)},
		"удалена локальная модель политики":      {keep, strings.Replace(strings.Replace(list, `{"id":"local-1","provider":"`+localP+`"},`, "", 1), `,"local-1"`, "", 1)},
		"отключена локальная модель политики":    {keep, strings.Replace(list, `{"id":"local-1","provider":"`+localP+`"}`, `{"id":"local-1","provider":"`+localP+`","disabled":true}`, 1)},
		"локальная модель у внешнего поставщика": {keep, strings.Replace(list, `{"id":"local-1","provider":"`+localP+`"}`, `{"id":"local-1","provider":"third"}`, 1)},
		"модель без поставщика":                  {keep, list + `,{"id":"x","provider":"нет"}`},
		"поставщик с неверным адресом":           {keep + `,{"id":"p4","zone":"external","base_url":"ftp://x"}`, list},
	}
	for name, c := range bad {
		if resp, body := put(3, c[0], c[1]); resp.StatusCode != 400 {
			t.Errorf("%s: %d %s", name, resp.StatusCode, body)
		}
	}
	if got := e.catalog(t); got.Version != 3 || len(got.Models) != 3 {
		t.Fatalf("отклонённые правки изменили перечень: %+v", got)
	}

	// Смена адреса поставщика сбрасывает сохранённый ключ: он не уйдёт на новый адрес.
	other, otherSent := keyed(t, "чужой")
	moved := strings.Replace(keep, third.URL, other.URL, 1)
	if resp, body := put(3, moved, list); resp.StatusCode != 200 || !strings.Contains(body, `"key":"none"`) {
		t.Fatal(resp.StatusCode, body)
	}
	e.chat(t, "third-1", "привет")
	if otherSent.Load() != "" {
		t.Fatalf("ключ ушёл на новый адрес: %q", otherSent.Load())
	}

	// Отключённый поставщик отключает свои модели; они пропускаются и в цепочках.
	off := strings.Replace(moved, `{"id":"third",`, `{"id":"third","disabled":true,`, 1)
	if resp, body := put(4, off, list); resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode, body)
	}
	if resp, _ := e.chat(t, "third-1", "привет"); resp.StatusCode != 404 && resp.StatusCode != 400 {
		t.Fatalf("модель отключённого поставщика: %d", resp.StatusCode)
	}
	e.ext.fail.Store(true)
	if resp, _ := e.chat(t, "ext-1", "привет"); resp.Header.Get("X-Uzel-Model") != "local-1" {
		t.Fatalf("цепочка с отключённым звеном: %s", resp.Header.Get("X-Uzel-Model"))
	}

	// Изменения записаны в перечень действий.
	if _, body := e.do(t, "GET", "/admin/api/events", e.admin(t), ""); !strings.Contains(body, `"action":"PUT /admin/api/catalog"`) || strings.Contains(body, "sk-panel") {
		t.Fatal(body)
	}
}

// Без главного секрета ключ в панели сохранить нельзя.
func TestCatalogKeyNeedsSecret(t *testing.T) {
	e := setup(t)
	withSettings(t, e)
	e.gw.Box = nil
	resp, body := e.do(t, "PUT", "/admin/api/catalog", e.admin(t), `{"version":1,"providers":[{"id":"p","zone":"external","base_url":"https://x.example/v1","api_key":"sk-1"}],"models":[]}`)
	if resp.StatusCode != 400 || !strings.Contains(body, "UZEL_JWT_SECRET") {
		t.Fatal(resp.StatusCode, body)
	}
}

// Перечень и параметры, изменённые через один экземпляр, начинают действовать на другом.
func TestSettingsSyncBetweenInstances(t *testing.T) {
	a := setup(t)
	withSettings(t, a)
	b := setup(t)
	b.gw.Store, b.secret = a.st, a.secret
	// Второй экземпляр запускается с другим файлом, но берёт перечень из общей базы.
	b.gw.Box = a.gw.Box
	if err := b.gw.InitSettings(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if resp, body := b.chat(t, "ext-1", "привет"); resp.StatusCode != 200 || a.ext.calls.Load() != 1 {
		t.Fatalf("перечень из базы: %d %s", resp.StatusCode, body)
	}

	c := a.catalog(t)
	raw, _ := json.Marshal(map[string]any{"version": c.Version, "providers": c.Providers,
		"models": append(c.Models, catalog.Model{ID: "local-2", Provider: providerOf(c, "local")})})
	// Поля поставщиков в ответе названы так же, как в запросе, кроме адреса.
	body := strings.ReplaceAll(string(raw), `"BaseURL"`, `"base_url"`)
	body = strings.NewReplacer(`"ID"`, `"id"`, `"Name"`, `"name"`, `"Zone"`, `"zone"`, `"Key"`, `"key"`).Replace(body)
	if resp, out := a.do(t, "PUT", "/admin/api/catalog", a.admin(t), body); resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode, out)
	}
	if _, ok := b.gw.Models.Get("local-2"); ok {
		t.Fatal("модель появилась до сверки")
	}
	b.gw.refreshSettings(context.Background())
	if m, ok := b.gw.Models.Get("local-2"); !ok || m.Zone != models.ZoneLocal {
		t.Fatal("второй экземпляр не применил новый перечень")
	}

	resp, out := a.do(t, "PUT", "/admin/api/resilience", a.admin(t), `{"version":1,"settings":{"retries":3,"backoff_ms":50,"breaker_failures":2,"breaker_open_s":7,"connect_timeout_ms":1000,"header_timeout_s":20,"stream_idle_s":30}}`)
	if resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode, out)
	}
	b.gw.refreshSettings(context.Background())
	for _, g := range []*Gateway{a.gw, b.gw} {
		if r := g.res(); r.Retries != 3 || r.BreakerFailures != 2 || r.BreakerOpenS != 7 || r.StreamIdleS != 30 {
			t.Fatalf("параметры не применены: %+v", r)
		}
	}
	// Новый порог предохранителя действует: модель отключается после двух сбоев.
	a.ext.fail.Store(true)
	a.chat(t, "ext-1", "привет")
	if _, body := a.do(t, "GET", "/admin/api/models", a.admin(t), ""); !strings.Contains(body, `"ext-1":"open"`) {
		t.Fatalf("предохранитель с новым порогом: %s", body)
	}

	for _, bad := range []string{
		`{"version":2,"settings":{"retries":9,"backoff_ms":50,"breaker_failures":2,"breaker_open_s":7,"connect_timeout_ms":1000,"header_timeout_s":20,"stream_idle_s":30}}`,
		`{"version":2,"settings":{"retries":1}}`,
	} {
		if resp, _ := a.do(t, "PUT", "/admin/api/resilience", a.admin(t), bad); resp.StatusCode != 400 {
			t.Fatalf("%s: %d", bad, resp.StatusCode)
		}
	}
	if resp, _ := a.do(t, "PUT", "/admin/api/resilience", a.admin(t), `{"version":1,"settings":{"retries":1,"backoff_ms":50,"breaker_failures":2,"breaker_open_s":7,"connect_timeout_ms":1000,"header_timeout_s":20,"stream_idle_s":30}}`); resp.StatusCode != 409 {
		t.Fatalf("устаревшая версия параметров: %d", resp.StatusCode)
	}
}

func providerOf(c catalogResp, zone string) string {
	for _, p := range c.Providers {
		if p.Zone == zone {
			return p.ID
		}
	}
	return ""
}
