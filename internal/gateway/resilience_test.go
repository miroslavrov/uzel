package gateway

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"github.com/miroslavrov/uzel/internal/journal"
	"github.com/miroslavrov/uzel/internal/limits"
	"github.com/miroslavrov/uzel/internal/models"
	"github.com/miroslavrov/uzel/internal/store"
)

func resilient(c Resilience) func(*Gateway) {
	return func(g *Gateway) { g.Configure(c) }
}

// swap подменяет обработчик учебной модели.
func (u *upstream) swap(h http.HandlerFunc) { u.srv.Config.Handler = h }

func TestRetrySameModel(t *testing.T) {
	e := setup(t, resilient(Resilience{Retries: 2, BackoffMS: 1}))
	ok := e.ext.srv.Config.Handler
	var calls atomic.Int32
	e.ext.swap(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) <= 2 {
			http.Error(w, "сбой", 502)
			return
		}
		ok.ServeHTTP(w, r)
	})
	resp, body := e.chat(t, "ext-1", "привет")
	if resp.StatusCode != 200 || resp.Header.Get("X-Uzel-Model") != "ext-1" {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	if calls.Load() != 3 || e.local.calls.Load() != 0 {
		t.Fatalf("обращений к внешней %d, к локальной %d; ожидалось 3 и 0", calls.Load(), e.local.calls.Load())
	}
	if l := e.lastLog(t); l.Fallback || l.Status != 200 {
		t.Fatalf("журнал: %+v", l)
	}
}

// После исчерпания повторов запрос уходит резервной модели.
func TestRetryThenFallback(t *testing.T) {
	e := setup(t, resilient(Resilience{Retries: 1, BackoffMS: 1}))
	e.ext.fail.Store(true)
	resp, body := e.chat(t, "ext-1", "привет")
	if resp.StatusCode != 200 || resp.Header.Get("X-Uzel-Model") != "local-1" {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	if e.ext.calls.Load() != 2 {
		t.Fatalf("обращений к внешней модели %d, ожидалось 2", e.ext.calls.Load())
	}
}

// Перегруженной модели (429) запрос не повторяется, и сбоем это не считается.
func TestOverloadIsNotFailure(t *testing.T) {
	e := setup(t, resilient(Resilience{Retries: 3, BackoffMS: 1, BreakerFailures: 1}))
	var calls atomic.Int32
	e.ext.swap(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "7")
		http.Error(w, "перегрузка", 429)
	})
	resp, _ := e.chat(t, "ext-1", "привет")
	if resp.StatusCode != 200 || resp.Header.Get("X-Uzel-Model") != "local-1" || calls.Load() != 1 {
		t.Fatalf("статус %d, модель %s, обращений %d", resp.StatusCode, resp.Header.Get("X-Uzel-Model"), calls.Load())
	}
	if s := e.gw.Breakers.For("ext-1").State().String(); s != "closed" {
		t.Fatalf("предохранитель %s, ожидался closed", s)
	}
	// Без резервной модели клиент получает отказ поставщика как есть.
	set, _ := models.Validate([]models.Model{{ID: "ext-1", Zone: models.ZoneExternal, BaseURL: e.ext.srv.URL}}, false)
	e.gw.Models.Set(set)
	resp, _ = e.chat(t, "ext-1", "привет")
	if resp.StatusCode != 429 || resp.Header.Get("Retry-After") != "7" {
		t.Fatalf("статус %d, Retry-After %q", resp.StatusCode, resp.Header.Get("Retry-After"))
	}
}

func TestBreakerOpensAndRecovers(t *testing.T) {
	e := setup(t, resilient(Resilience{BreakerFailures: 3, BreakerOpenS: 1}))
	e.ext.fail.Store(true)
	for i := 0; i < 3; i++ {
		if resp, _ := e.chat(t, "ext-1", "привет"); resp.StatusCode != 200 || resp.Header.Get("X-Uzel-Model") != "local-1" {
			t.Fatalf("запрос %d: %d", i+1, resp.StatusCode)
		}
	}
	if e.ext.calls.Load() != 3 {
		t.Fatalf("обращений к внешней модели %d, ожидалось 3", e.ext.calls.Load())
	}
	// Предохранитель разомкнут: к сбойной модели шлюз больше не обращается.
	for i := 0; i < 5; i++ {
		e.chat(t, "ext-1", "привет")
	}
	if e.ext.calls.Load() != 3 {
		t.Fatalf("разомкнутый предохранитель пропустил запросы: %d", e.ext.calls.Load())
	}
	_, out := e.do(t, "GET", "/admin/api/models", "admin-token", "")
	if !strings.Contains(out, `"ext-1":"open"`) {
		t.Fatalf("состояние не показано в служебном API: %s", out)
	}

	// Модель починили. По истечении паузы проходит пробный запрос, предохранитель замыкается.
	e.ext.fail.Store(false)
	time.Sleep(1100 * time.Millisecond)
	if resp, _ := e.chat(t, "ext-1", "привет"); resp.Header.Get("X-Uzel-Model") != "ext-1" {
		t.Fatalf("после паузы запрос ушёл модели %q", resp.Header.Get("X-Uzel-Model"))
	}
	if s := e.gw.Breakers.For("ext-1").State().String(); s != "closed" {
		t.Fatalf("предохранитель %s, ожидался closed", s)
	}
}

// Если у сбойной модели нет резервной, клиент сразу получает 503, а не ждёт тайм-аута.
func TestBreakerWithoutFallback(t *testing.T) {
	e := setup(t, resilient(Resilience{BreakerFailures: 2, BreakerOpenS: 30}))
	set, _ := models.Validate([]models.Model{{ID: "ext-1", Zone: models.ZoneExternal, BaseURL: e.ext.srv.URL}}, false)
	e.gw.Models.Set(set)
	e.ext.fail.Store(true)
	for i := 0; i < 2; i++ {
		// Пока предохранитель замкнут, клиент видит ответ модели.
		if resp, _ := e.chat(t, "ext-1", "привет"); resp.StatusCode != 503 || resp.Header.Get("X-Uzel-Model") != "ext-1" {
			t.Fatalf("запрос %d: %d", i+1, resp.StatusCode)
		}
	}
	resp, body := e.chat(t, "ext-1", "привет")
	if resp.StatusCode != 503 || !strings.Contains(body, "upstream_unavailable") || resp.Header.Get("Retry-After") != "30" {
		t.Fatalf("%d %s %v", resp.StatusCode, body, resp.Header)
	}
	if e.ext.calls.Load() != 2 {
		t.Fatalf("обращений %d, ожидалось 2", e.ext.calls.Load())
	}
	if l := e.lastLog(t); l.Error != "circuit_open" {
		t.Fatalf("журнал: %+v", l)
	}
}

// Запрос с чувствительными данными при разомкнутой локальной модели не уходит наружу.
func TestBreakerKeepsZone(t *testing.T) {
	e := setup(t, resilient(Resilience{BreakerFailures: 1}))
	e.local.fail.Store(true)
	e.chat(t, "local-1", "проект Гранит")
	resp, _ := e.chat(t, "ext-1", "что нового в проекте Гранит")
	if resp.StatusCode != 503 || e.ext.calls.Load() != 0 {
		t.Fatalf("статус %d, обращений к внешней модели %d", resp.StatusCode, e.ext.calls.Load())
	}
}

// Модель, замолчавшая посреди потока, не держит соединение бесконечно.
func TestStreamIdleTimeout(t *testing.T) {
	e := setup(t, resilient(Resilience{StreamIdleS: 1}))
	release := make(chan struct{})
	defer close(release)
	e.ext.swap(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"начало\"}}]}\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	started := time.Now()
	resp, body := e.do(t, "POST", "/v1/chat/completions", e.secret, `{"model":"ext-1","stream":true,"messages":[{"role":"user","content":"привет"}]}`)
	if d := time.Since(started); d > 5*time.Second {
		t.Fatalf("поток оборван через %v", d)
	}
	if resp.StatusCode != 200 || !strings.Contains(body, "начало") {
		t.Fatalf("%d %q", resp.StatusCode, body)
	}
	// Начатый ответ не повторяется на резервной модели.
	if e.local.calls.Load() != 0 {
		t.Fatal("начатый поток продублирован резервной моделью")
	}
	if l := e.lastLog(t); l.Error != "upstream_error" {
		t.Fatalf("журнал: %+v", l)
	}
}

func TestReadiness(t *testing.T) {
	var redisDown, dbDown atomic.Bool
	ping := func(down *atomic.Bool) func(context.Context) error {
		return func(context.Context) error {
			if down.Load() {
				return errors.New("нет связи")
			}
			return nil
		}
	}
	e := setup(t, func(g *Gateway) {
		g.AddCheck(Check{Name: "redis", Ping: ping(&redisDown)})
		g.AddCheck(Check{Name: "database", Critical: true, Ping: ping(&dbDown)})
	})
	expect := func(status int, state string) {
		t.Helper()
		resp, body := e.do(t, "GET", "/readyz", "", "")
		if resp.StatusCode != status || !strings.Contains(body, `"status":"`+state+`"`) {
			t.Fatalf("%d %s; ожидалось %d %s", resp.StatusCode, body, status, state)
		}
	}
	expect(200, "ready")
	redisDown.Store(true)
	expect(200, "degraded")
	dbDown.Store(true)
	expect(503, "not_ready")
	dbDown.Store(false)
	redisDown.Store(false)
	e.gw.Drain()
	expect(503, "draining")
	// Проверка жизни от готовности не зависит.
	if resp, _ := e.do(t, "GET", "/healthz", "", ""); resp.StatusCode != 200 {
		t.Fatalf("healthz: %d", resp.StatusCode)
	}
}

func TestMetrics(t *testing.T) {
	e := setup(t, func(g *Gateway) { g.MetricsToken = "metrics-token" })
	e.chat(t, "ext-1", "привет")
	e.chat(t, "ext-1", "мой ключ sk-ant-api03-"+strings.Repeat("a1B2", 12))
	if resp, _ := e.do(t, "GET", "/metrics", "", ""); resp.StatusCode != 401 {
		t.Fatalf("без токена: %d", resp.StatusCode)
	}
	if resp, _ := e.do(t, "GET", "/metrics", e.secret, ""); resp.StatusCode != 401 {
		t.Fatalf("с ключом пользователя: %d", resp.StatusCode)
	}
	resp, body := e.do(t, "GET", "/metrics", "metrics-token", "")
	if resp.StatusCode != 200 {
		t.Fatalf("%d", resp.StatusCode)
	}
	for _, want := range []string{
		`uzel_requests_total{api="openai",decision="external",status="2xx",zone="external"} 1`,
		`uzel_requests_total{api="openai",decision="block",status="4xx",zone="none"} 1`,
		`uzel_upstream_attempts_total{model="ext-1",result="ok"} 1`,
		`uzel_check_duration_seconds_count 2`,
		`uzel_active_requests 0`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("в показателях нет строки %s", want)
		}
	}
	// Без токена в настройках показатели не раздаются вовсе.
	if resp, _ := setup(t).do(t, "GET", "/metrics", "admin-token", ""); resp.StatusCode != 404 {
		t.Fatalf("без настройки: %d", resp.StatusCode)
	}
}

func TestPanicIsContained(t *testing.T) {
	e := setup(t)
	h := e.gw.protect(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("сбой") }))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 500 || !strings.Contains(rec.Body.String(), "internal_error") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

// Остановка шлюза не обрывает потоковый ответ, который уже идёт.
func TestShutdownFinishesStream(t *testing.T) {
	e := setup(t)
	e.ext.swap(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for i := 0; i < 5; i++ {
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":\"часть%d\"}}]}\n\n", i)
			w.(http.Flusher).Flush()
			time.Sleep(100 * time.Millisecond)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: e.gw.Handler()}
	go srv.Serve(ln)

	req, _ := http.NewRequest("POST", "http://"+ln.Addr().String()+"/v1/chat/completions",
		strings.NewReader(`{"model":"ext-1","stream":true,"messages":[{"role":"user","content":"привет"}]}`))
	req.Header.Set("Authorization", "Bearer "+e.secret)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	reader := bufio.NewReader(resp.Body)
	if line, _ := reader.ReadString('\n'); !strings.Contains(line, "часть0") {
		t.Fatalf("первая запись потока: %q", line)
	}

	// Поток начат. Останавливаем шлюз так же, как это делает команда uzel.
	e.gw.Drain()
	done := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		done <- srv.Shutdown(ctx)
	}()
	rest, _ := io.ReadAll(reader)
	if !strings.Contains(string(rest), "часть4") || !strings.Contains(string(rest), "[DONE]") {
		t.Fatalf("поток оборван остановкой: %q", rest)
	}
	if err := <-done; err != nil {
		t.Fatalf("остановка: %v", err)
	}
	// Новые соединения после остановки не принимаются.
	if _, err := http.Get("http://" + ln.Addr().String() + "/healthz"); err == nil {
		t.Fatal("после остановки шлюз принял соединение")
	}
}

// С очередью журнала запись попадает в хранилище не позже остановки шлюза.
func TestJournalQueue(t *testing.T) {
	var j *journal.Journal
	e := setup(t, func(g *Gateway) {
		j = journal.New(g.Store, journal.Config{FlushMS: 10_000}, g.Log, journal.Events{})
		g.Journal = j
	})
	for i := 0; i < 5; i++ {
		e.chat(t, "ext-1", "привет")
	}
	if list, _ := e.st.ListRequests(context.Background(), store.RequestFilter{Limit: 10}); len(list) != 0 {
		t.Fatalf("записи попали в хранилище мимо очереди: %d", len(list))
	}
	if err := j.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if list, _ := e.st.ListRequests(context.Background(), store.RequestFilter{Limit: 10}); len(list) != 5 {
		t.Fatalf("в хранилище %d записей из 5", len(list))
	}
}

// Два экземпляра шлюза с общим Redis и общим хранилищем ведут себя как один:
// предел запросов и бюджет считаются на оба сразу.
func TestTwoInstancesShareLimits(t *testing.T) {
	rs := miniredis.RunT(t)
	shared := func(g *Gateway) {
		r, err := limits.OpenRedis(context.Background(), "redis://"+rs.Addr(), spendTTL, slog.New(slog.NewTextHandler(io.Discard, nil)))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { r.Close() })
		g.Limiter, g.Spend = r, r
	}
	a := setup(t, shared)
	b := setup(t, shared)
	// Второй экземпляр работает с тем же хранилищем и теми же моделями.
	b.gw.Store = a.st
	b.gw.Models = a.gw.Models
	ctx := context.Background()

	secret, prefix := store.NewSecret()
	a.st.CreateKey(ctx, store.Key{ID: "k-rpm", Name: "предел", RPM: 4, Prefix: prefix, Hash: store.HashSecret(secret), CreatedAt: time.Now()})
	body := `{"model":"local-1","messages":[{"role":"user","content":"привет"}]}`
	passed := 0
	for i := 0; i < 10; i++ {
		e := a
		if i%2 == 1 {
			e = b
		}
		if resp, _ := e.do(t, "POST", "/v1/chat/completions", secret, body); resp.StatusCode == 200 {
			passed++
		}
	}
	if passed != 4 {
		t.Fatalf("два экземпляра пропустили %d запросов при пределе 4", passed)
	}

	// Бюджет: расход, сделанный через первый экземпляр, сразу закрывает второй.
	// Цена запроса к ext-1: 10 входных и 5 выходных токенов, то есть 0,002 ₽.
	secret, prefix = store.NewSecret()
	a.st.CreateKey(ctx, store.Key{ID: "k-budget", Name: "бюджет", Team: "платформа", Prefix: prefix, Hash: store.HashSecret(secret), CreatedAt: time.Now()})
	a.st.CreateBudget(ctx, store.Budget{ID: "b1", Scope: store.ScopeTeam, Subject: "платформа", Period: "month", Limit: 0.003, CreatedAt: time.Now()})
	body = `{"model":"ext-1","messages":[{"role":"user","content":"привет"}]}`
	for i, e := range []*env{a, b} {
		if resp, out := e.do(t, "POST", "/v1/chat/completions", secret, body); resp.StatusCode != 200 {
			t.Fatalf("запрос %d: %d %s", i+1, resp.StatusCode, out)
		}
	}
	for _, e := range []*env{a, b} {
		if resp, out := e.do(t, "POST", "/v1/chat/completions", secret, body); resp.StatusCode != 429 || !strings.Contains(out, "budget_exceeded") {
			t.Fatalf("бюджет не сработал: %d %s", resp.StatusCode, out)
		}
	}

	// Redis упал: шлюз продолжает отвечать, бюджет считается по журналу.
	rs.Close()
	if resp, out := a.do(t, "POST", "/v1/chat/completions", secret, body); resp.StatusCode != 429 {
		t.Fatalf("без Redis бюджет перестал действовать: %d %s", resp.StatusCode, out)
	}
	if resp, out := a.chat(t, "local-1", "привет"); resp.StatusCode != 200 {
		t.Fatalf("без Redis шлюз не отвечает: %d %s", resp.StatusCode, out)
	}
}
