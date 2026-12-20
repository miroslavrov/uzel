package gateway

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/miroslavrov/uzel/internal/store"
)

func TestRateLimitResponse(t *testing.T) {
	e := setup(t)
	secret, prefix := store.NewSecret()
	e.st.CreateKey(context.Background(), store.Key{ID: "k2", Name: "медленный", RPM: 1, Prefix: prefix, Hash: store.HashSecret(secret), CreatedAt: time.Now()})
	body := `{"model":"ext-1","messages":[{"role":"user","content":"привет"}]}`
	if resp, _ := e.do(t, "POST", "/v1/chat/completions", secret, body); resp.StatusCode != 200 {
		t.Fatalf("первый запрос: %d", resp.StatusCode)
	}
	resp, out := e.do(t, "POST", "/v1/chat/completions", secret, body)
	if resp.StatusCode != 429 || !strings.Contains(out, "rate_limit_exceeded") || resp.Header.Get("Retry-After") == "" {
		t.Fatalf("%d %s", resp.StatusCode, out)
	}
}

func TestBudget(t *testing.T) {
	e := setup(t)
	secret, prefix := store.NewSecret()
	e.st.CreateKey(context.Background(), store.Key{ID: "k3", Name: "команда", Team: "платформа", Prefix: prefix, Hash: store.HashSecret(secret), CreatedAt: time.Now()})

	// Один запрос к внешней модели стоит 0.002 ₽ (10 и 5 токенов по 100 и 200 ₽ за миллион).
	resp, out := e.do(t, "POST", "/admin/api/budgets", "admin-token", `{"scope":"team","subject":"платформа","period":"month","limit":0.003}`)
	if resp.StatusCode != 201 {
		t.Fatalf("%d %s", resp.StatusCode, out)
	}
	body := `{"model":"ext-1","messages":[{"role":"user","content":"привет"}]}`
	for i := 0; i < 2; i++ {
		if resp, out := e.do(t, "POST", "/v1/chat/completions", secret, body); resp.StatusCode != 200 {
			t.Fatalf("запрос %d: %d %s", i+1, resp.StatusCode, out)
		}
	}
	resp, out = e.do(t, "POST", "/v1/chat/completions", secret, body)
	if resp.StatusCode != 429 || !strings.Contains(out, "budget_exceeded") {
		t.Fatalf("после исчерпания бюджета: %d %s", resp.StatusCode, out)
	}
	// Локальная модель бесплатна и остаётся доступной.
	local := `{"model":"local-1","messages":[{"role":"user","content":"привет"}]}`
	if resp, _ := e.do(t, "POST", "/v1/chat/completions", secret, local); resp.StatusCode != 200 {
		t.Fatalf("локальная модель при исчерпанном бюджете: %d", resp.StatusCode)
	}
	// Ключ другой команды бюджет не затрагивает.
	if resp, _ := e.chat(t, "ext-1", "привет"); resp.StatusCode != 200 {
		t.Fatalf("чужой бюджет подействовал на ключ: %d", resp.StatusCode)
	}

	_, out = e.do(t, "GET", "/admin/api/budgets", "admin-token", "")
	var list struct {
		Budgets []budgetView
	}
	json.Unmarshal([]byte(out), &list)
	if len(list.Budgets) != 1 || list.Budgets[0].Spent < 0.0039 || list.Budgets[0].Spent > 0.0041 {
		t.Fatalf("расход бюджета: %s", out)
	}
	if resp, _ := e.do(t, "DELETE", "/admin/api/budgets/"+list.Budgets[0].ID, "admin-token", ""); resp.StatusCode != 204 {
		t.Fatalf("удаление: %d", resp.StatusCode)
	}
	if resp, _ := e.do(t, "POST", "/v1/chat/completions", secret, body); resp.StatusCode != 200 {
		t.Fatalf("после удаления бюджета: %d", resp.StatusCode)
	}

	for _, bad := range []string{`{"scope":"team","period":"month","limit":10}`, `{"scope":"global","period":"year","limit":10}`, `{"scope":"global","period":"day","limit":0}`} {
		if resp, _ := e.do(t, "POST", "/admin/api/budgets", "admin-token", bad); resp.StatusCode != 400 {
			t.Errorf("%s: %d", bad, resp.StatusCode)
		}
	}
}

func TestStatsAPI(t *testing.T) {
	e := setup(t)
	e.chat(t, "ext-1", "привет")
	e.chat(t, "ext-1", "проект Гранит")
	_, out := e.do(t, "GET", "/admin/api/stats?days=7", "admin-token", "")
	var st store.Stats
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		t.Fatal(err)
	}
	if st.Total.Requests != 2 || len(st.Days) != 7 || st.Days[6].Requests != 2 || st.Days[6].Local != 1 {
		t.Fatalf("%s", out)
	}
	if st.Decisions["local"] != 1 || st.Classes["internal"] != 1 || len(st.Models) != 2 {
		t.Fatalf("%s", out)
	}
}
