package gateway

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/miroslavrov/uzel/internal/store"
)

func (e *env) lead(t *testing.T, login, team string) string {
	t.Helper()
	tok := e.token(t, login, store.RoleLead)
	u, _ := e.st.UserByLogin(context.Background(), login)
	u.Team = team
	if err := e.st.UpdateUser(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	return tok
}

// TestRoleMatrix проверяет каждое право каждой роли: ответ 403 означает
// отказ по роли, любой другой — запрос дошёл до обработчика.
func TestRoleMatrix(t *testing.T) {
	e := setup(t)
	tokens := map[string]string{
		store.RoleAdmin:    e.admin(t),
		store.RoleSecurity: e.token(t, "sec", store.RoleSecurity),
		store.RoleLead:     e.lead(t, "lead", "core"),
		store.RoleViewer:   e.token(t, "viewer", store.RoleViewer),
	}
	// Порядок ролей в строке: admin, security, lead, viewer.
	order := []string{store.RoleAdmin, store.RoleSecurity, store.RoleLead, store.RoleViewer}
	cases := []struct {
		method, path string
		allowed      [4]bool
	}{
		{"GET", "/admin/api/stats", [4]bool{true, true, true, true}},
		{"GET", "/admin/api/requests", [4]bool{true, true, true, true}},
		{"GET", "/admin/api/keys", [4]bool{true, true, true, true}},
		{"GET", "/admin/api/budgets", [4]bool{true, true, true, true}},
		{"GET", "/admin/api/policy", [4]bool{true, true, true, true}},
		{"GET", "/admin/api/policy/history", [4]bool{true, true, true, true}},
		{"GET", "/admin/api/models", [4]bool{true, true, true, true}},
		{"GET", "/admin/api/catalog", [4]bool{true, true, true, true}},
		{"GET", "/admin/api/resilience", [4]bool{true, true, true, true}},
		{"GET", "/admin/api/me", [4]bool{true, true, true, true}},
		{"PUT", "/admin/api/me/password", [4]bool{true, true, true, true}},
		{"POST", "/admin/api/keys", [4]bool{true, false, true, false}},
		{"DELETE", "/admin/api/keys/none", [4]bool{true, true, true, false}},
		{"POST", "/admin/api/budgets", [4]bool{true, false, true, false}},
		{"DELETE", "/admin/api/budgets/none", [4]bool{true, false, true, false}},
		{"PUT", "/admin/api/policy", [4]bool{true, true, false, false}},
		{"PUT", "/admin/api/catalog", [4]bool{true, false, false, false}},
		{"POST", "/admin/api/providers/none/check", [4]bool{true, false, false, false}},
		{"PUT", "/admin/api/resilience", [4]bool{true, false, false, false}},
		{"GET", "/admin/api/users", [4]bool{true, false, false, false}},
		{"POST", "/admin/api/users", [4]bool{true, false, false, false}},
		{"PATCH", "/admin/api/users/none", [4]bool{true, false, false, false}},
		{"DELETE", "/admin/api/users/none", [4]bool{true, false, false, false}},
		{"GET", "/admin/api/events", [4]bool{true, true, false, false}},
	}
	for _, c := range cases {
		for i, role := range order {
			// Пустое тело: разрешённый запрос отклоняется проверкой данных и ничего не меняет.
			resp, body := e.do(t, c.method, c.path, tokens[role], `{}`)
			if got := resp.StatusCode != 403; got != c.allowed[i] {
				t.Errorf("%s %s, роль %s: ответ %d (%s), разрешено должно быть %v", c.method, c.path, role, resp.StatusCode, body, c.allowed[i])
			}
		}
	}

	// Отказ по роли остаётся в перечне действий.
	_, body := e.do(t, "GET", "/admin/api/events", tokens[store.RoleSecurity], "")
	if !strings.Contains(body, `"actor":"viewer"`) || !strings.Contains(body, `"status":403`) {
		t.Fatalf("отказ наблюдателю не записан: %s", body)
	}
}

func TestPermissionsInSession(t *testing.T) {
	e := setup(t)
	_, body := e.do(t, "GET", "/admin/api/me", e.token(t, "sec", store.RoleSecurity), "")
	var out struct {
		Permissions []string `json:"permissions"`
	}
	json.Unmarshal([]byte(body), &out)
	got := strings.Join(out.Permissions, ",")
	for _, p := range []string{PermPolicyWrite, PermAudit, PermKeysRevoke} {
		if !strings.Contains(got, p) {
			t.Fatalf("нет права %s: %s", p, got)
		}
	}
	for _, p := range []string{PermUsers, PermModelsWrite, PermKeysIssue, PermBudgetsWrite} {
		if strings.Contains(got, p) {
			t.Fatalf("лишнее право %s: %s", p, got)
		}
	}
}

// TestLeadScope проверяет, что руководитель команды видит и меняет только её данные.
func TestLeadScope(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	admin, lead := e.admin(t), e.lead(t, "lead", "core")

	mk := func(tok, body string) (int, string) {
		resp, out := e.do(t, "POST", "/admin/api/keys", tok, body)
		var v struct {
			Key store.Key `json:"key"`
		}
		json.Unmarshal([]byte(out), &v)
		if resp.StatusCode == 201 && v.Key.ID == "" {
			t.Fatal(out)
		}
		return resp.StatusCode, v.Key.ID
	}
	_, foreign := mk(admin, `{"name":"чужой","team":"web"}`)
	// Команда подставляется сама, чужую указать нельзя.
	code, own := mk(lead, `{"name":"свой"}`)
	if code != 201 {
		t.Fatalf("выпуск ключа руководителем: %d", code)
	}
	if code, _ := mk(lead, `{"name":"x","team":"web"}`); code != 403 {
		t.Fatalf("ключ чужой команде: %d", code)
	}
	keys, _ := e.st.ListKeys(ctx)
	for _, k := range keys {
		if k.ID == own && k.Team != "core" {
			t.Fatalf("команда ключа: %q", k.Team)
		}
	}

	_, body := e.do(t, "GET", "/admin/api/keys", lead, "")
	if !strings.Contains(body, own) || strings.Contains(body, foreign) {
		t.Fatalf("список ключей руководителя: %s", body)
	}
	if resp, _ := e.do(t, "DELETE", "/admin/api/keys/"+foreign, lead, ""); resp.StatusCode != 404 {
		t.Fatalf("отзыв чужого ключа: %d", resp.StatusCode)
	}
	for _, k := range keys {
		if k.ID == foreign && k.RevokedAt != nil {
			t.Fatal("чужой ключ отозван")
		}
	}

	// Журнал и сводка: только своя команда.
	now := time.Now()
	for _, team := range []string{"core", "web"} {
		e.st.InsertRequest(ctx, store.Request{ID: store.NewID(), Time: now, KeyName: "k-" + team, Team: team, Decision: "external", Cost: 1})
	}
	_, body = e.do(t, "GET", "/admin/api/requests", lead, "")
	if !strings.Contains(body, "k-core") || strings.Contains(body, "k-web") {
		t.Fatalf("журнал руководителя: %s", body)
	}
	_, body = e.do(t, "GET", "/admin/api/stats", lead, "")
	if !strings.Contains(body, "k-core") || strings.Contains(body, "k-web") {
		t.Fatalf("сводка руководителя: %s", body)
	}
	_, body = e.do(t, "GET", "/admin/api/stats", admin, "")
	if !strings.Contains(body, "k-web") {
		t.Fatalf("сводка администратора: %s", body)
	}

	// Бюджеты: руководитель задаёт их только ключам своей команды.
	budget := func(tok, scope, subject string) (int, string) {
		resp, out := e.do(t, "POST", "/admin/api/budgets", tok, `{"scope":"`+scope+`","subject":"`+subject+`","period":"day","limit":10}`)
		var v struct{ ID string }
		json.Unmarshal([]byte(out), &v)
		return resp.StatusCode, v.ID
	}
	_, teamBudget := budget(admin, "team", "core")
	_, webBudget := budget(admin, "team", "web")
	_, global := budget(admin, "global", "")
	code, keyBudget := budget(lead, "key", own)
	if code != 201 {
		t.Fatalf("бюджет своего ключа: %d", code)
	}
	for _, c := range [][2]string{{"key", foreign}, {"team", "core"}, {"team", "web"}, {"global", ""}, {"owner", "ivan"}} {
		if code, _ := budget(lead, c[0], c[1]); code != 403 {
			t.Fatalf("бюджет %v руководителем: %d", c, code)
		}
	}
	_, body = e.do(t, "GET", "/admin/api/budgets", lead, "")
	if !strings.Contains(body, teamBudget) || !strings.Contains(body, keyBudget) || strings.Contains(body, webBudget) || strings.Contains(body, global) {
		t.Fatalf("бюджеты руководителя: %s", body)
	}
	if resp, _ := e.do(t, "DELETE", "/admin/api/budgets/"+teamBudget, lead, ""); resp.StatusCode != 404 {
		t.Fatalf("удаление бюджета команды руководителем: %d", resp.StatusCode)
	}
	if resp, _ := e.do(t, "DELETE", "/admin/api/budgets/"+keyBudget, lead, ""); resp.StatusCode != 204 {
		t.Fatalf("удаление своего бюджета: %d", resp.StatusCode)
	}
}

func TestUserTeam(t *testing.T) {
	e := setup(t)
	admin := e.admin(t)
	const pw = `"password":"long-enough-password"`
	if resp, _ := e.do(t, "POST", "/admin/api/users", admin, `{"login":"l1","role":"lead",`+pw+`}`); resp.StatusCode != 400 {
		t.Fatalf("руководитель без команды: %d", resp.StatusCode)
	}
	if resp, body := e.do(t, "POST", "/admin/api/users", admin, `{"login":"l1","role":"lead","team":" core ",`+pw+`}`); resp.StatusCode != 201 || !strings.Contains(body, `"team":"core"`) {
		t.Fatal(resp.StatusCode, body)
	}
	// У остальных ролей команды нет: смена роли её сбрасывает.
	u, _ := e.st.UserByLogin(context.Background(), "l1")
	if resp, body := e.do(t, "PATCH", "/admin/api/users/"+u.ID, admin, `{"role":"security"}`); resp.StatusCode != 200 || !strings.Contains(body, `"team":""`) {
		t.Fatal(resp.StatusCode, body)
	}
	if resp, _ := e.do(t, "PATCH", "/admin/api/users/"+u.ID, admin, `{"role":"owner"}`); resp.StatusCode != 400 {
		t.Fatalf("неизвестная роль: %d", resp.StatusCode)
	}
}

// TestEmptyPolicyRejected: пустое тело не должно сбрасывать политику к значениям по умолчанию.
func TestEmptyPolicyRejected(t *testing.T) {
	e := setup(t)
	tok := e.token(t, "sec", store.RoleSecurity)
	_, before := e.do(t, "GET", "/admin/api/policy", tok, "")
	if resp, body := e.do(t, "PUT", "/admin/api/policy", tok, "{}"); resp.StatusCode != 400 {
		t.Fatalf("ожидался 400, получено %d: %s", resp.StatusCode, body)
	}
	if _, after := e.do(t, "GET", "/admin/api/policy", tok, ""); after != before {
		t.Fatalf("политика изменилась:\n%s\n%s", before, after)
	}
}
