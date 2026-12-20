package gateway

import (
	"context"
	"net/http"
	"sort"

	"github.com/miroslavrov/uzel/internal/store"
)

// Права панели. Каждый адрес панели требует одно право; роль — это набор прав.
const (
	PermOverview     = "overview.read"
	PermJournal      = "journal.read"
	PermKeysRead     = "keys.read"
	PermKeysIssue    = "keys.issue"
	PermKeysRevoke   = "keys.revoke"
	PermBudgetsRead  = "budgets.read"
	PermBudgetsWrite = "budgets.write"
	PermPolicyRead   = "policy.read"
	PermPolicyWrite  = "policy.write"
	PermModelsRead   = "models.read"
	PermModelsWrite  = "models.write"
	PermUsers        = "users.manage"
	PermAudit        = "audit.read"
	// Аналитика и оповещения (analytics.go).
	PermAnalytics   = "analytics.read"
	PermAlertsRead  = "alerts.read"
	PermAlertsWrite = "alerts.write"
)

var readAll = []string{PermOverview, PermJournal, PermKeysRead, PermBudgetsRead, PermPolicyRead, PermModelsRead, PermAnalytics, PermAlertsRead}

// rolePerms — матрица ролей и прав. Чего в ней нет, то запрещено.
//
//   - администратор: всё;
//   - офицер безопасности: правила проверки, перечень действий в панели и
//     отзыв любого ключа, но не модели, бюджеты и пользователи;
//   - руководитель команды: ключи и бюджеты ключей, только своей команды;
//   - наблюдатель: только чтение.
var rolePerms = map[string]map[string]bool{
	store.RoleAdmin:    set(readAll, PermKeysIssue, PermKeysRevoke, PermBudgetsWrite, PermPolicyWrite, PermModelsWrite, PermUsers, PermAudit, PermAlertsWrite),
	store.RoleSecurity: set(readAll, PermKeysRevoke, PermPolicyWrite, PermAudit, PermAlertsWrite),
	store.RoleLead:     set(readAll, PermKeysIssue, PermKeysRevoke, PermBudgetsWrite, PermAlertsWrite),
	store.RoleViewer:   set(readAll),
}

func set(base []string, extra ...string) map[string]bool {
	out := map[string]bool{}
	for _, p := range append(append([]string{}, base...), extra...) {
		out[p] = true
	}
	return out
}

func validRole(role string) bool { return rolePerms[role] != nil }

// permsOf возвращает права роли по алфавиту: панель показывает по ним разделы и кнопки.
func permsOf(role string) []string {
	out := make([]string, 0, len(rolePerms[role]))
	for p := range rolePerms[role] {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// teamOf возвращает команду, данными которой ограничен пользователь.
// Пустая строка — ограничения нет.
func teamOf(u store.User) string {
	if u.Role == store.RoleLead {
		return u.Team
	}
	return ""
}

// teamKeys возвращает ключи, видимые пользователю: руководителю команды — только её ключи.
func (g *Gateway) teamKeys(ctx context.Context, u store.User) ([]store.Key, error) {
	keys, err := g.Store.ListKeys(ctx)
	if err != nil {
		return nil, err
	}
	team := teamOf(u)
	if team == "" {
		return keys, nil
	}
	out := keys[:0]
	for _, k := range keys {
		if k.Team == team {
			out = append(out, k)
		}
	}
	return out, nil
}

// budgetVisible сообщает, относится ли бюджет к команде пользователя: это
// бюджет самой команды или бюджет одного из её ключей.
func budgetVisible(b store.Budget, team string, keys []store.Key) bool {
	switch {
	case team == "":
		return true
	case b.Scope == store.ScopeTeam:
		return b.Subject == team
	case b.Scope == store.ScopeKey:
		for _, k := range keys {
			if k.ID == b.Subject {
				return true
			}
		}
	}
	return false
}

func sessionView(g *Gateway, u store.User) map[string]any {
	return map[string]any{"user": u, "role": u.Role, "permissions": permsOf(u.Role), "mode": g.Mode}
}

func forbidden(w http.ResponseWriter) {
	writeError(w, 403, "forbidden", "недостаточно прав для этого действия")
}
