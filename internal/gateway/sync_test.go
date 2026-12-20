package gateway

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miroslavrov/uzel/internal/policy"
	"github.com/miroslavrov/uzel/internal/store"
)

// flaky — хранилище, которое можно «уронить».
type flaky struct {
	store.Store
	down    atomic.Bool
	lookups atomic.Int32
}

var errDown = errors.New("база недоступна")

func (f *flaky) KeyByHash(ctx context.Context, hash string) (store.Key, error) {
	f.lookups.Add(1)
	if f.down.Load() {
		return store.Key{}, errDown
	}
	return f.Store.KeyByHash(ctx, hash)
}

func (f *flaky) ListBudgets(ctx context.Context) ([]store.Budget, error) {
	if f.down.Load() {
		return nil, errDown
	}
	return f.Store.ListBudgets(ctx)
}

func (f *flaky) Spend(ctx context.Context, scope, subject string, from time.Time) (float64, error) {
	if f.down.Load() {
		return 0, errDown
	}
	return f.Store.Spend(ctx, scope, subject, from)
}

func (f *flaky) InsertRequest(ctx context.Context, r store.Request) error {
	if f.down.Load() {
		return errDown
	}
	return f.Store.InsertRequest(ctx, r)
}

func withFlaky(f **flaky) func(*Gateway) {
	return func(g *Gateway) {
		*f = &flaky{Store: g.Store}
		g.Store = *f
	}
}

// Короткий сбой базы не останавливает обслуживание уже известных ключей.
func TestKeysSurviveStorageOutage(t *testing.T) {
	var f *flaky
	e := setup(t, withFlaky(&f))
	for i := 0; i < 3; i++ {
		if resp, _ := e.chat(t, "ext-1", "привет"); resp.StatusCode != 200 {
			t.Fatalf("%d", resp.StatusCode)
		}
	}
	if f.lookups.Load() != 1 {
		t.Fatalf("обращений к базе за ключом %d, ожидалось 1", f.lookups.Load())
	}

	f.down.Store(true)
	e.gw.keys.mu.Lock()
	for h, entry := range e.gw.keys.m {
		entry.at = time.Now().Add(-time.Minute)
		e.gw.keys.m[h] = entry
	}
	e.gw.keys.mu.Unlock()
	if resp, body := e.chat(t, "ext-1", "привет"); resp.StatusCode != 200 {
		t.Fatalf("известный ключ при сбое базы: %d %s", resp.StatusCode, body)
	}
	if resp, body := e.chat(t, "local-1", "проект Гранит"); resp.StatusCode != 200 {
		t.Fatalf("локальная модель при сбое базы: %d %s", resp.StatusCode, body)
	}
	// Ключ, которого экземпляр не знает, при сбое базы не принимается.
	if resp, _ := e.do(t, "POST", "/v1/chat/completions", "uzl-неизвестный", `{}`); resp.StatusCode != 503 {
		t.Fatalf("неизвестный ключ при сбое базы: %d", resp.StatusCode)
	}
	// Слишком давно запомненный ключ тоже.
	e.gw.keys.mu.Lock()
	for h, entry := range e.gw.keys.m {
		entry.at = time.Now().Add(-keyStale - time.Second)
		e.gw.keys.m[h] = entry
	}
	e.gw.keys.mu.Unlock()
	if resp, _ := e.chat(t, "ext-1", "привет"); resp.StatusCode != 503 {
		t.Fatalf("устаревший ключ при сбое базы: %d", resp.StatusCode)
	}
}

// Если расход по бюджету проверить нельзя, платная внешняя модель недоступна.
func TestBudgetFailsClosedOnStorageOutage(t *testing.T) {
	var f *flaky
	e := setup(t, withFlaky(&f))
	e.st.CreateBudget(context.Background(), store.Budget{ID: "b1", Scope: store.ScopeGlobal, Period: "month", Limit: 100, CreatedAt: time.Now()})
	if resp, _ := e.chat(t, "ext-1", "привет"); resp.StatusCode != 200 {
		t.Fatalf("%d", resp.StatusCode)
	}
	f.down.Store(true)
	e.gw.Spend.Reset(context.Background())
	if resp, body := e.chat(t, "ext-1", "привет"); resp.StatusCode != 503 || !strings.Contains(body, "storage_unavailable") {
		t.Fatalf("внешняя модель без проверки бюджета: %d %s", resp.StatusCode, body)
	}
	if resp, _ := e.chat(t, "local-1", "привет"); resp.StatusCode != 200 {
		t.Fatalf("локальная модель: %d", resp.StatusCode)
	}
}

func TestRevokeIsImmediate(t *testing.T) {
	e := setup(t)
	if resp, _ := e.chat(t, "ext-1", "привет"); resp.StatusCode != 200 {
		t.Fatalf("%d", resp.StatusCode)
	}
	if resp, _ := e.do(t, "DELETE", "/admin/api/keys/k1", "admin-token", ""); resp.StatusCode != 204 {
		t.Fatalf("отзыв: %d", resp.StatusCode)
	}
	if resp, _ := e.chat(t, "ext-1", "привет"); resp.StatusCode != 401 {
		t.Fatalf("отозванный ключ принят: %d", resp.StatusCode)
	}
}

// Политика, изменённая через один экземпляр, начинает действовать на другом.
func TestPolicySyncBetweenInstances(t *testing.T) {
	a := setup(t)
	b := setup(t)
	b.gw.Store = a.st
	ctx := context.Background()
	p := policy.Default()
	p.LocalModel = "local-1"
	if _, err := a.st.SavePolicy(ctx, p, "config"); err != nil {
		t.Fatal(err)
	}
	a.gw.refreshPolicy(ctx)
	b.gw.refreshPolicy(ctx)

	b.secret = a.secret
	const text = "как дела у проекта Малахит"
	if resp, _ := b.chat(t, "ext-1", text); resp.Header.Get("X-Uzel-Decision") != "external" {
		t.Fatalf("до изменения политики: %s", resp.Header.Get("X-Uzel-Decision"))
	}
	resp, body := a.do(t, "PUT", "/admin/api/policy", "admin-token",
		`{"local_model":"local-1","on_error":"local","actions":{"secret":"block","personal":"local","internal":"local","document":"local"},"dictionary":{"codenames":["Малахит"]}}`)
	if resp.StatusCode != 200 {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	b.gw.refreshPolicy(ctx)
	if resp, _ := b.chat(t, "ext-1", text); resp.Header.Get("X-Uzel-Decision") != "local" {
		t.Fatalf("второй экземпляр не применил новую политику: %s", resp.Header.Get("X-Uzel-Decision"))
	}
	if a.gw.Checker.Policy().Version != b.gw.Checker.Policy().Version {
		t.Fatal("версии политики на экземплярах расходятся")
	}
}
