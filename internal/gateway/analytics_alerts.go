package gateway

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/miroslavrov/uzel/internal/analytics"
	"github.com/miroslavrov/uzel/internal/store"
)

// ruleView — правило в ответах API: ключ подписи не возвращается, только признак.
type ruleView struct {
	store.AlertRule
	HasSecret bool `json:"has_secret"`
	// LastFired — последнее срабатывание правила.
	LastFired *time.Time `json:"last_fired,omitempty"`
}

// ruleInput — правило в запросе. Ключ подписи можно задать свой или оставить
// пустым: тогда шлюз создаст его и покажет один раз.
type ruleInput struct {
	store.AlertRule
	WebhookSecret *string `json:"webhook_secret"`
}

// ruleVisible сообщает, видит ли пользователь правило: руководитель команды —
// только правила своей команды.
func ruleVisible(r store.AlertRule, team string) bool { return team == "" || r.Team == team }

func (g *Gateway) alertRules(w http.ResponseWriter, r *http.Request) {
	rules, err := g.Store.ListAlertRules(r.Context())
	if err != nil {
		g.storageError(w, err)
		return
	}
	team := teamOf(actor(r))
	out := []ruleView{}
	for _, rule := range rules {
		if !ruleVisible(rule, team) {
			continue
		}
		v := ruleView{AlertRule: rule, HasSecret: rule.WebhookSecret != ""}
		if last, err := g.Store.ListAlertEvents(r.Context(), "", rule.ID, store.Cursor{}, 1); err == nil && len(last) == 1 {
			v.LastFired = &last[0].FiredAt
		}
		out = append(out, v)
	}
	writeJSON(w, 200, map[string]any{"rules": out, "webhooks_enabled": g.Analytics.WebhooksEnabled()})
}

// scopeRule применяет ограничение команды: правило руководителя относится
// только к его команде и не может следить за чужими расходами.
func (g *Gateway) scopeRule(r *http.Request, rule *store.AlertRule) error {
	rule.Team = strings.TrimSpace(rule.Team)
	team := teamOf(actor(r))
	if team == "" {
		return nil
	}
	rule.Team = team
	if rule.Kind != store.AlertSpend {
		return nil
	}
	keys, err := g.teamKeys(r.Context(), actor(r))
	if err != nil {
		return err
	}
	if !budgetVisible(store.Budget{Scope: rule.Scope, Subject: rule.Subject}, team, keys) {
		return errForbiddenScope
	}
	return nil
}

var errForbiddenScope = errors.New("руководитель команды следит только за расходом своей команды и её ключей")

func newWebhookSecret() string {
	b := make([]byte, 24)
	rand.Read(b)
	return "whsec_" + hex.EncodeToString(b)
}

// saveRule проверяет правило из запроса и возвращает его готовым к записи.
// old — прежнее правило при изменении. Вторым значением идёт ключ подписи,
// если он создан сейчас и его нужно показать.
func (g *Gateway) saveRule(w http.ResponseWriter, r *http.Request, old *store.AlertRule) (store.AlertRule, string, bool) {
	var in ruleInput
	if old != nil {
		in.AlertRule = *old
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		writeError(w, 400, "invalid_json", "некорректное тело запроса")
		return in.AlertRule, "", false
	}
	rule := in.AlertRule
	if old != nil {
		rule.ID, rule.CreatedAt, rule.CreatedBy, rule.WebhookSecret = old.ID, old.CreatedAt, old.CreatedBy, old.WebhookSecret
	}
	rule.Subject, rule.Model, rule.WebhookURL = strings.TrimSpace(rule.Subject), strings.TrimSpace(rule.Model), strings.TrimSpace(rule.WebhookURL)
	if err := analytics.ValidateRule(&rule); err != nil {
		writeError(w, 400, "invalid_request", err.Error())
		return rule, "", false
	}
	switch err := g.scopeRule(r, &rule); {
	case errors.Is(err, errForbiddenScope):
		writeError(w, 403, "forbidden", err.Error())
		return rule, "", false
	case err != nil:
		g.storageError(w, err)
		return rule, "", false
	}
	shown := ""
	if rule.WebhookURL == "" {
		rule.WebhookSecret = ""
	} else {
		if err := g.Analytics.CheckWebhookURL(rule.WebhookURL); err != nil {
			writeError(w, 400, "webhook_not_allowed", err.Error())
			return rule, "", false
		}
		switch {
		case in.WebhookSecret != nil && *in.WebhookSecret != "":
			if len(*in.WebhookSecret) < 16 || len(*in.WebhookSecret) > 200 {
				writeError(w, 400, "invalid_request", "ключ подписи: от 16 до 200 знаков")
				return rule, "", false
			}
			rule.WebhookSecret = *in.WebhookSecret
		case rule.WebhookSecret == "":
			rule.WebhookSecret = newWebhookSecret()
			shown = rule.WebhookSecret
		}
	}
	return rule, shown, true
}

func ruleResponse(rule store.AlertRule, shown string) map[string]any {
	out := map[string]any{"rule": ruleView{AlertRule: rule, HasSecret: rule.WebhookSecret != ""}}
	if shown != "" {
		// Ключ подписи показывается один раз, как секрет ключа доступа.
		out["webhook_secret"] = shown
	}
	return out
}

func (g *Gateway) alertCreateRule(w http.ResponseWriter, r *http.Request) {
	rule, shown, ok := g.saveRule(w, r, nil)
	if !ok {
		return
	}
	rule.ID, rule.CreatedAt, rule.CreatedBy = store.NewID(), time.Now().UTC(), actor(r).Login
	if err := g.Store.CreateAlertRule(r.Context(), rule); err != nil {
		g.storageError(w, err)
		return
	}
	g.Log.Info("правило оповещения создано", "rule", rule.ID, "kind", rule.Kind, "by", rule.CreatedBy)
	writeJSON(w, 201, ruleResponse(rule, shown))
}

// ownRule находит правило и проверяет, что пользователь вправе его менять.
func (g *Gateway) ownRule(w http.ResponseWriter, r *http.Request) (store.AlertRule, bool) {
	rule, err := g.Store.AlertRuleByID(r.Context(), r.PathValue("id"))
	// Правило чужой команды неотличимо от несуществующего.
	if errors.Is(err, store.ErrNotFound) || (err == nil && !ruleVisible(rule, teamOf(actor(r)))) {
		writeError(w, 404, "not_found", "правило не найдено")
		return rule, false
	}
	if err != nil {
		g.storageError(w, err)
		return rule, false
	}
	return rule, true
}

func (g *Gateway) alertUpdateRule(w http.ResponseWriter, r *http.Request) {
	old, ok := g.ownRule(w, r)
	if !ok {
		return
	}
	rule, shown, ok := g.saveRule(w, r, &old)
	if !ok {
		return
	}
	if err := g.Store.UpdateAlertRule(r.Context(), rule); err != nil {
		g.storageError(w, err)
		return
	}
	g.Log.Info("правило оповещения изменено", "rule", rule.ID, "by", actor(r).Login)
	writeJSON(w, 200, ruleResponse(rule, shown))
}

func (g *Gateway) alertDeleteRule(w http.ResponseWriter, r *http.Request) {
	rule, ok := g.ownRule(w, r)
	if !ok {
		return
	}
	if err := g.Store.DeleteAlertRule(r.Context(), rule.ID); err != nil {
		g.storageError(w, err)
		return
	}
	g.Log.Info("правило оповещения удалено", "rule", rule.ID, "by", actor(r).Login)
	w.WriteHeader(204)
}

// alertTestRule отправляет на веб-хук правила пробное срабатывание и сообщает итог.
// В историю оно не попадает.
func (g *Gateway) alertTestRule(w http.ResponseWriter, r *http.Request) {
	rule, ok := g.ownRule(w, r)
	if !ok {
		return
	}
	if rule.WebhookURL == "" {
		writeError(w, 400, "invalid_request", "у правила не задан веб-хук")
		return
	}
	ev := store.AlertEvent{ID: "test-" + store.NewID(), RuleID: rule.ID, RuleName: rule.Name, Kind: rule.Kind, Team: rule.Team,
		FiredAt: time.Now().UTC(), Threshold: rule.Threshold, Message: "Пробное оповещение: проверка доставки", Attempts: 1}
	if err := g.Analytics.Post(r.Context(), rule, ev); err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

// alertEvents отдаёт историю срабатываний по курсору.
func (g *Gateway) alertEvents(w http.ResponseWriter, r *http.Request) {
	cur, limit, ok := page(w, r, 50, 200)
	if !ok {
		return
	}
	items, err := g.Store.ListAlertEvents(r.Context(), teamOf(actor(r)), r.URL.Query().Get("rule_id"), cur, limit+1)
	if err != nil {
		g.storageError(w, err)
		return
	}
	next := ""
	if len(items) > limit {
		items = items[:limit]
		next = encodeCursor(items[limit-1].FiredAt, items[limit-1].ID)
	}
	writeJSON(w, 200, map[string]any{"items": items, "next_cursor": next})
}
