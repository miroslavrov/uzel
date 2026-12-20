package gateway

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/miroslavrov/uzel/internal/policy"
	"github.com/miroslavrov/uzel/internal/rules"
	"github.com/miroslavrov/uzel/internal/store"
)

func checkText(t *testing.T, e *env, token, text string) (int, checkResponse, string) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"text": text})
	resp, raw := e.do(t, "POST", "/admin/api/check", token, string(body))
	var out checkResponse
	json.Unmarshal([]byte(raw), &out)
	return resp.StatusCode, out, raw
}

func TestPlaygroundRoles(t *testing.T) {
	e := setup(t)
	for role, allowed := range map[string]bool{store.RoleAdmin: true, store.RoleSecurity: true, store.RoleViewer: false} {
		status, _, raw := checkText(t, e, e.token(t, "u-"+role, role), "привет")
		if (status == 200) != allowed {
			t.Errorf("роль %s: ответ %d (%s), разрешено должно быть %v", role, status, raw, allowed)
		}
	}
	if status, _, _ := checkText(t, e, e.lead(t, "lead", "core"), "привет"); status != 403 {
		t.Errorf("руководитель команды: ответ %d, ожидался отказ", status)
	}
	if status, _, _ := checkText(t, e, "", "привет"); status != 401 {
		t.Errorf("без входа: ответ %d", status)
	}
}

func TestPlaygroundDecisions(t *testing.T) {
	e := setup(t)
	admin := e.admin(t)

	_, out, _ := checkText(t, e, admin, "напиши функцию сложения")
	if out.Decision != "external" || len(out.Findings) != 0 || out.Reason != "clean" {
		t.Fatalf("чистый текст: %+v", out)
	}

	// Границы срабатывания считаются в единицах UTF-16: кириллица и эмодзи перед значением не сдвигают подсветку.
	const secret = "sk-ant-api03-AbCdEfGhIjKlMnOpQrStUvWxYz0123456789AbCdEfGh"
	text := "Привет 🙂, вот ключ: " + secret + " и всё"
	_, out, raw := checkText(t, e, admin, text)
	if out.Decision != "block" || len(out.Findings) == 0 {
		t.Fatalf("секрет: %s", raw)
	}
	if strings.Contains(raw, secret) {
		t.Fatalf("ответ содержит найденное значение: %s", raw)
	}
	units := utf16.Encode([]rune(text))
	f := out.Findings[0]
	if got := string(utf16.Decode(units[f.Start:f.End])); !strings.Contains(got, "sk-ant-api03") {
		t.Fatalf("подсветка указывает на %q", got)
	}

	// Кодовое название из словаря: политика по умолчанию направляет в локальную модель.
	_, out, raw = checkText(t, e, admin, "что нового по проекту Гранит?")
	if out.Decision != "local" || out.LocalModel != "local-1" || out.Note != "" {
		t.Fatalf("внутренние сведения: %s", raw)
	}
}

func TestPlaygroundMask(t *testing.T) {
	e := setup(t)
	p := e.gw.Checker.Policy()
	p.Actions[rules.ClassInternal] = policy.Mask
	if err := e.gw.ApplyPolicy(p); err != nil {
		t.Fatal(err)
	}
	_, out, raw := checkText(t, e, e.admin(t), "что нового по проекту Гранит?")
	if out.Decision != "mask" || strings.Contains(out.Masked, "Гранит") || !strings.Contains(out.Masked, "[[") {
		t.Fatalf("маскирование: %s", raw)
	}
}

// Проверяемый текст не должен остаться ни в журнале, ни в перечне действий.
func TestPlaygroundStoresNothing(t *testing.T) {
	e := setup(t)
	admin := e.admin(t)
	const marker = "совершенно-секретная-фраза-Гранит"
	if status, _, raw := checkText(t, e, admin, marker); status != 200 {
		t.Fatalf("%d %s", status, raw)
	}
	if list, _ := e.st.ListRequests(context.Background(), store.RequestFilter{Limit: 10}); len(list) != 0 {
		t.Fatalf("проверка попала в журнал запросов: %+v", list)
	}
	_, events := e.do(t, "GET", "/admin/api/events", admin, "")
	if !strings.Contains(events, "POST /admin/api/check") {
		t.Fatalf("факт проверки не записан: %s", events)
	}
	if strings.Contains(events, "Гранит") || strings.Contains(events, "секретная") {
		t.Fatalf("в перечне действий оказался текст: %s", events)
	}
}

func TestPlaygroundRejectsBadInput(t *testing.T) {
	e := setup(t)
	admin := e.admin(t)
	if status, _, _ := checkText(t, e, admin, "   "); status != 400 {
		t.Errorf("пустой текст: %d", status)
	}
	if status, _, _ := checkText(t, e, admin, strings.Repeat("а", maxCheckText)); status != 413 {
		t.Errorf("слишком большой текст: %d", status)
	}
}
