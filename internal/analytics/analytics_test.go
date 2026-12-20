package analytics

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miroslavrov/uzel/internal/egress"
	"github.com/miroslavrov/uzel/internal/store"
)

var now = time.Date(2025, 6, 18, 12, 30, 0, 0, time.UTC)

func engine(t *testing.T, cfg Config) (*Engine, *store.Memory) {
	t.Helper()
	st := store.NewMemory()
	e := New(st, slog.New(slog.NewTextHandler(io.Discard, nil)), cfg, func() *http.Client { return http.DefaultClient })
	e.Now = func() time.Time { return now }
	return e, st
}

func add(t *testing.T, st *store.Memory, n int, at time.Time, change func(*store.Request)) {
	t.Helper()
	var list []store.Request
	for i := 0; i < n; i++ {
		r := store.Request{ID: store.NewID(), Time: at.Add(time.Duration(i) * time.Second), KeyID: "k1", Team: "core", Project: "p",
			ModelUsed: "ext-1", ModelRequested: "ext-1", Zone: "external", Decision: "external", Status: 200, Cost: 10, DurationMS: 100}
		if change != nil {
			change(&r)
		}
		list = append(list, r)
	}
	if err := st.InsertRequests(context.Background(), list); err != nil {
		t.Fatal(err)
	}
}

func rule(t *testing.T, st *store.Memory, r store.AlertRule) store.AlertRule {
	t.Helper()
	r.ID, r.Enabled, r.CreatedAt = store.NewID(), true, now
	if r.Name == "" {
		r.Name = "правило"
	}
	if err := ValidateRule(&r); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateAlertRule(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	return r
}

func events(t *testing.T, st *store.Memory) []store.AlertEvent {
	t.Helper()
	list, err := st.ListAlertEvents(context.Background(), "", "", store.Cursor{}, 100)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func TestSpendRule(t *testing.T) {
	e, st := engine(t, Config{})
	ctx := context.Background()
	rule(t, st, store.AlertRule{Kind: store.AlertSpend, Scope: store.ScopeTeam, Subject: "core", Period: "day", Threshold: 100})
	rule(t, st, store.AlertRule{Kind: store.AlertSpend, Scope: store.ScopeGlobal, Period: "month", Threshold: 1000})
	add(t, st, 9, now.Add(-time.Hour), nil)
	add(t, st, 50, now.Add(-30*time.Hour), nil) // вчера: в расход за день не входит
	if err := e.Evaluate(ctx); err != nil {
		t.Fatal(err)
	}
	if got := events(t, st); len(got) != 0 {
		t.Fatalf("срабатывание раньше порога: %+v", got)
	}
	add(t, st, 1, now.Add(-time.Minute), nil)
	for i := 0; i < 3; i++ {
		if err := e.Evaluate(ctx); err != nil {
			t.Fatal(err)
		}
	}
	got := events(t, st)
	if len(got) != 1 || got[0].Value != 100 || got[0].Delivery != store.DeliveryNone || !strings.Contains(got[0].Message, "команды core") {
		t.Fatalf("за день правило срабатывает один раз: %+v", got)
	}
	// На следующий день расход считается заново, и правило может сработать снова.
	now2 := now.Add(24 * time.Hour)
	e.Now = func() time.Time { return now2 }
	add(t, st, 12, now2.Add(-time.Hour), nil)
	e.Evaluate(ctx)
	if got := events(t, st); len(got) != 2 {
		t.Fatalf("на следующий день срабатываний %d", len(got))
	}
}

func TestBudgetRule(t *testing.T) {
	e, st := engine(t, Config{})
	ctx := context.Background()
	st.CreateBudget(ctx, store.Budget{ID: "b1", Scope: store.ScopeTeam, Subject: "core", Period: "month", Limit: 200})
	st.CreateBudget(ctx, store.Budget{ID: "b2", Scope: store.ScopeTeam, Subject: "ml", Period: "month", Limit: 100})
	rule(t, st, store.AlertRule{Kind: store.AlertBudget, Threshold: 80})
	rule(t, st, store.AlertRule{Kind: store.AlertBudget, Threshold: 80, Team: "ml"})
	add(t, st, 17, now.Add(-time.Hour), nil)
	add(t, st, 5, now.Add(-time.Hour), func(r *store.Request) { r.Team = "ml" })
	for i := 0; i < 2; i++ {
		e.Evaluate(ctx)
	}
	got := events(t, st)
	if len(got) != 1 || got[0].Value != 85 || got[0].Subject != "team core" {
		t.Fatalf("бюджет: %+v", got)
	}
	add(t, st, 4, now.Add(-time.Minute), func(r *store.Request) { r.Team = "ml" })
	e.Evaluate(ctx)
	// Бюджет ml израсходован на 90 %: срабатывают общее правило и правило команды.
	if got := events(t, st); len(got) != 3 {
		t.Fatalf("срабатываний %d: %+v", len(got), got)
	}
	if core, _ := st.ListAlertEvents(ctx, "core", "", store.Cursor{}, 10); len(core) != 0 {
		t.Fatalf("чужая команда видит срабатывание: %+v", core)
	}
}

func TestErrorRateRule(t *testing.T) {
	e, st := engine(t, Config{})
	ctx := context.Background()
	rule(t, st, store.AlertRule{Kind: store.AlertErrorRate, Threshold: 20, WindowMin: 10, MinRequests: 10, CooldownMin: 30})
	fail := func(r *store.Request) { r.Status, r.Error = 502, "upstream_error" }
	add(t, st, 40, now.Add(-5*time.Minute), nil)
	add(t, st, 5, now.Add(-5*time.Minute), fail)
	// У второй модели одни ошибки, но запросов меньше наименьшего числа.
	add(t, st, 5, now.Add(-5*time.Minute), func(r *store.Request) { fail(r); r.ModelUsed = "local-1" })
	// Старые ошибки за пределами окна.
	add(t, st, 100, now.Add(-time.Hour), fail)
	e.Evaluate(ctx)
	if got := events(t, st); len(got) != 0 {
		t.Fatalf("11 %% ошибок при пороге 20 %%: %+v", got)
	}
	add(t, st, 10, now.Add(-2*time.Minute), fail)
	e.Evaluate(ctx)
	e.Evaluate(ctx)
	got := events(t, st)
	if len(got) != 1 || got[0].Subject != "ext-1" || got[0].Value < 27 || got[0].Value > 28 {
		t.Fatalf("доля ошибок: %+v", got)
	}
	// После паузы правило срабатывает снова.
	later := now.Add(31 * time.Minute)
	e.Now = func() time.Time { return later }
	add(t, st, 12, later.Add(-time.Minute), fail)
	e.Evaluate(ctx)
	if got := events(t, st); len(got) != 2 {
		t.Fatalf("после паузы срабатываний %d", len(got))
	}
}

func TestBlockSpikeRule(t *testing.T) {
	e, st := engine(t, Config{})
	ctx := context.Background()
	block := func(r *store.Request) { r.Decision, r.Status, r.ModelUsed = "block", 403, "" }
	rule(t, st, store.AlertRule{Kind: store.AlertBlockSpike, Threshold: 10, WindowMin: 15})
	// Обычный уровень: 960 блокировок в сутки, то есть 10 за 15 минут.
	for h := 1; h <= 24; h++ {
		add(t, st, 40, now.Add(-15*time.Minute-time.Duration(h)*time.Hour+time.Minute), block)
	}
	add(t, st, 15, now.Add(-10*time.Minute), block)
	e.Evaluate(ctx)
	if got := events(t, st); len(got) != 0 {
		t.Fatalf("15 блокировок при обычных 10 — не всплеск: %+v", got)
	}
	add(t, st, 10, now.Add(-5*time.Minute), block)
	e.Evaluate(ctx)
	got := events(t, st)
	if len(got) != 1 || got[0].Value != 25 {
		t.Fatalf("всплеск: %+v", got)
	}
	e.Store.DeleteAlertRule(ctx, got[0].RuleID)
	// Правило команды не видит блокировки других команд.
	rule(t, st, store.AlertRule{Kind: store.AlertBlockSpike, Threshold: 10, WindowMin: 15, Team: "ml"})
	e.Evaluate(ctx)
	if got := events(t, st); len(got) != 1 {
		t.Fatalf("правило команды сработало на чужие блокировки: %+v", got)
	}
}

func TestValidateRule(t *testing.T) {
	bad := []store.AlertRule{
		{Kind: store.AlertSpend, Scope: store.ScopeTeam, Subject: "a", Period: "day", Threshold: 1},
		{Name: "x", Kind: "иное", Threshold: 1},
		{Name: "x", Kind: store.AlertSpend, Scope: store.ScopeTeam, Period: "day", Threshold: 1},
		{Name: "x", Kind: store.AlertSpend, Scope: store.ScopeGlobal, Period: "год", Threshold: 1},
		{Name: "x", Kind: store.AlertSpend, Scope: store.ScopeGlobal, Period: "day"},
		{Name: "x", Kind: store.AlertBudget, Threshold: 101},
		{Name: "x", Kind: store.AlertErrorRate, Threshold: 150},
		{Name: "x", Kind: store.AlertBlockSpike, Threshold: 5, WindowMin: 2000},
	}
	for i, r := range bad {
		if err := ValidateRule(&r); err == nil {
			t.Errorf("правило %d принято: %+v", i, r)
		}
	}
	r := store.AlertRule{Name: " x ", Kind: store.AlertErrorRate, Threshold: 5, Scope: "team", Subject: "лишнее"}
	if err := ValidateRule(&r); err != nil || r.Name != "x" || r.WindowMin != 15 || r.MinRequests != 20 || r.CooldownMin != 60 || r.Scope != "" || r.Subject != "" {
		t.Fatalf("значения по умолчанию: %+v, %v", r, err)
	}
}

// hook — получатель веб-хуков, проверяющий подпись.
type hook struct {
	srv    *httptest.Server
	secret string
	fail   atomic.Int32 // сколько первых запросов отклонить
	mu     sync.Mutex
	bodies []string
	badSig int
}

func newHook(t *testing.T, secret string) *hook {
	h := &hook{secret: secret}
	h.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		ts, _ := strconv.ParseInt(r.Header.Get(HeaderTimestamp), 10, 64)
		h.mu.Lock()
		defer h.mu.Unlock()
		if !Verify(h.secret, ts, body, r.Header.Get(HeaderSignature)) || r.Header.Get(HeaderEvent) == "" {
			h.badSig++
			w.WriteHeader(401)
			return
		}
		if h.fail.Add(-1) >= 0 {
			w.WriteHeader(500)
			return
		}
		h.bodies = append(h.bodies, string(body))
	}))
	t.Cleanup(h.srv.Close)
	return h
}

func (h *hook) host() string { return strings.TrimPrefix(h.srv.URL, "http://") }

func TestWebhookDeliveryWithRetries(t *testing.T) {
	h := newHook(t, "общий-ключ-подписи")
	e, st := engine(t, Config{WebhookHosts: []string{h.host()}, WebhookAttempts: 4})
	ctx := context.Background()
	clock := now
	e.Now = func() time.Time { return clock }
	rule(t, st, store.AlertRule{Kind: store.AlertSpend, Scope: store.ScopeGlobal, Period: "day", Threshold: 50,
		WebhookURL: h.srv.URL + "/hook", WebhookSecret: h.secret})
	add(t, st, 6, now.Add(-time.Hour), nil)
	h.fail.Store(2)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	ev := events(t, st)[0]
	if ev.Delivery != store.DeliveryPending || ev.Attempts != 1 || ev.NextAttempt == nil || !ev.NextAttempt.Equal(now.Add(15*time.Second)) || ev.LastError == "" {
		t.Fatalf("после первого сбоя: %+v", ev)
	}
	// Раньше назначенного времени повтора нет.
	e.Tick(ctx)
	if ev = events(t, st)[0]; ev.Attempts != 1 {
		t.Fatalf("повтор без паузы: %+v", ev)
	}
	clock = now.Add(16 * time.Second)
	e.Tick(ctx)
	if ev = events(t, st)[0]; ev.Attempts != 2 || !ev.NextAttempt.Equal(clock.Add(time.Minute)) {
		t.Fatalf("после второго сбоя: %+v", ev)
	}
	clock = clock.Add(2 * time.Minute)
	e.Tick(ctx)
	ev = events(t, st)[0]
	if ev.Delivery != store.DeliveryDelivered || ev.Attempts != 3 || ev.DeliveredAt == nil || ev.LastError != "" {
		t.Fatalf("после доставки: %+v", ev)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.bodies) != 1 || h.badSig != 0 || !strings.Contains(h.bodies[0], `"attempt":3`) || !strings.Contains(h.bodies[0], `"kind":"spend"`) {
		t.Fatalf("получено: %v, неверных подписей %d", h.bodies, h.badSig)
	}
}

func TestWebhookGivesUp(t *testing.T) {
	h := newHook(t, "ключ")
	e, st := engine(t, Config{WebhookHosts: []string{h.host()}, WebhookAttempts: 3})
	e.Backoff = func(int) time.Duration { return 0 }
	ctx := context.Background()
	rule(t, st, store.AlertRule{Kind: store.AlertSpend, Scope: store.ScopeGlobal, Period: "day", Threshold: 50,
		WebhookURL: h.srv.URL, WebhookSecret: "другой ключ"})
	add(t, st, 6, now.Add(-time.Hour), nil)
	for i := 0; i < 6; i++ {
		e.Tick(ctx)
	}
	ev := events(t, st)[0]
	if ev.Delivery != store.DeliveryFailed || ev.Attempts != 3 || !strings.Contains(ev.LastError, "401") {
		t.Fatalf("после исчерпания попыток: %+v", ev)
	}
	if h.badSig != 3 {
		t.Fatalf("запросов с чужой подписью %d", h.badSig)
	}
}

func TestWebhookAllowlist(t *testing.T) {
	h := newHook(t, "ключ")
	e, st := engine(t, Config{WebhookHosts: []string{"hooks.example.ru", "*.corp.example", "10.0.0.5:8443"}})
	for raw, ok := range map[string]bool{
		"https://hooks.example.ru/a":        true,
		"http://hooks.example.ru/a":         true,
		"https://chat.corp.example/x":       true,
		"https://10.0.0.5:8443/x":           true,
		"https://10.0.0.5/x":                false,
		"https://hooks.example.ru:8443/":    false,
		"https://evil.example/":             false,
		"https://user:pw@hooks.example.ru/": false,
		"ftp://hooks.example.ru/":           false,
		"hooks.example.ru":                  false,
		h.srv.URL:                           false,
	} {
		if err := e.CheckWebhookURL(raw); (err == nil) != ok {
			t.Errorf("%s: %v", raw, err)
		}
	}
	// Адрес убрали из перечня после создания правила: доставка не выполняется и не повторяется.
	ctx := context.Background()
	rule(t, st, store.AlertRule{Kind: store.AlertSpend, Scope: store.ScopeGlobal, Period: "day", Threshold: 50, WebhookURL: h.srv.URL, WebhookSecret: "ключ"})
	add(t, st, 6, now.Add(-time.Hour), nil)
	e.Tick(ctx)
	ev := events(t, st)[0]
	if ev.Delivery != store.DeliveryFailed || ev.Attempts != 1 || len(h.bodies) != 0 {
		t.Fatalf("доставка на неразрешённый адрес: %+v", ev)
	}
	if (&Engine{}).WebhooksEnabled() {
		t.Fatal("веб-хуки включены без перечня адресов")
	}
}

// TestWebhookThroughEgress проверяет доставку через компонент исходящих
// соединений: адрес, которого нет в его перечне, он не пропускает.
func TestWebhookThroughEgress(t *testing.T) {
	h := newHook(t, "ключ")
	other := newHook(t, "ключ")
	proxy := httptest.NewServer(&egress.Proxy{Allow: []string{h.host()}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	defer proxy.Close()
	pu, _ := url.Parse(proxy.URL)
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(pu)}}

	// В перечне шлюза оба адреса, в перечне компонента — только первый.
	e, st := engine(t, Config{WebhookHosts: []string{h.host(), other.host()}, WebhookAttempts: 1})
	e.Client = func() *http.Client { return client }
	ctx := context.Background()
	rule(t, st, store.AlertRule{Name: "разрешён", Kind: store.AlertSpend, Scope: store.ScopeGlobal, Period: "day", Threshold: 50, WebhookURL: h.srv.URL, WebhookSecret: "ключ"})
	rule(t, st, store.AlertRule{Name: "запрещён", Kind: store.AlertSpend, Scope: store.ScopeGlobal, Period: "day", Threshold: 50, WebhookURL: other.srv.URL, WebhookSecret: "ключ"})
	add(t, st, 6, now.Add(-time.Hour), nil)
	e.Tick(ctx)
	for _, ev := range events(t, st) {
		want := map[string]string{"разрешён": store.DeliveryDelivered, "запрещён": store.DeliveryFailed}[ev.RuleName]
		if ev.Delivery != want {
			t.Errorf("%s: %+v", ev.RuleName, ev)
		}
	}
	if len(h.bodies) != 1 || len(other.bodies) != 0 || other.badSig != 0 {
		t.Fatalf("получено: %d и %d", len(h.bodies), len(other.bodies))
	}
}

func TestSign(t *testing.T) {
	body := []byte(`{"id":"1"}`)
	sig := Sign("ключ", 1700000000, body)
	if !strings.HasPrefix(sig, "sha256=") || len(sig) != 71 {
		t.Fatalf("подпись: %s", sig)
	}
	if !Verify("ключ", 1700000000, body, sig) || Verify("ключ", 1700000001, body, sig) || Verify("иной", 1700000000, body, sig) || Verify("ключ", 1700000000, []byte(`{}`), sig) {
		t.Fatal("проверка подписи")
	}
	for i, want := range []time.Duration{15 * time.Second, time.Minute, 4 * time.Minute, 16 * time.Minute, time.Hour, time.Hour} {
		if got := backoff(i + 1); got != want {
			t.Errorf("пауза %d: %v", i+1, got)
		}
	}
}

func TestBuild(t *testing.T) {
	from := time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC)
	q := store.AggQuery{Filter: store.Filter{From: from, To: from.AddDate(0, 0, 3)}, Step: store.StepDay, Group: store.GroupTeam}
	var rows []store.AggRow
	for d := 0; d < 3; d++ {
		for i, team := range []string{"a", "b", "c", "d"} {
			var a store.Agg
			for n := 0; n <= i; n++ {
				a.Observe(store.Request{Status: 200, Decision: "external", ModelUsed: "m", Cost: 1, DurationMS: 50 * (i + 1), UpstreamMS: 40})
			}
			rows = append(rows, store.AggRow{Bucket: from.AddDate(0, 0, d), Group: team, Agg: a})
		}
	}
	s := Build(q, rows, 2, "cost")
	if s.Total.Requests != 30 || len(s.Buckets) != 3 || s.Source != "rollup" {
		t.Fatalf("итог: %+v", s)
	}
	keys := ""
	for _, g := range s.Groups {
		keys += fmt.Sprintf("%s:%d ", g.Key, g.Requests)
	}
	if keys != "d:12 c:9 __other__:9 " {
		t.Fatalf("группы: %s", keys)
	}
	if len(s.Points) != 9 {
		t.Fatalf("точек %d", len(s.Points))
	}
	if s.Total.OverheadAvg <= 0 || s.Total.P50 <= 0 || s.Total.P99 < s.Total.P50 {
		t.Fatalf("задержки: %+v", s.Total)
	}
	q.Tags = map[string]string{"a": "b"}
	if Build(q, nil, 2, "").Source != "journal" {
		t.Fatal("отбор по меткам считается по журналу")
	}
}
