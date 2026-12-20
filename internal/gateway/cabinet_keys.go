package gateway

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/miroslavrov/uzel/internal/store"
)

// Кабинет сотрудника: всё, что здесь отдаётся и меняется, отбирается по
// учётной записи из токена. Идентификаторы из адреса сверяются с перечнем
// своих объектов; чужой объект отвечает так же, как несуществующий.

// ownKeys возвращает ключи сотрудника, включая отозванные.
func (g *Gateway) ownKeys(ctx context.Context, u store.User) ([]store.Key, error) {
	return g.Store.KeysOfUser(ctx, u.ID)
}

func keyIDs(keys []store.Key) []string {
	ids := make([]string, len(keys))
	for i, k := range keys {
		ids[i] = k.ID
	}
	return ids
}

// ownKey ищет ключ среди своих.
func (g *Gateway) ownKey(w http.ResponseWriter, r *http.Request) (store.Key, bool) {
	keys, err := g.ownKeys(r.Context(), actor(r))
	if err != nil {
		g.storageError(w, err)
		return store.Key{}, false
	}
	for _, k := range keys {
		if k.ID == r.PathValue("id") {
			return k, true
		}
	}
	notFound(w, "ключ")
	return store.Key{}, false
}

// revokeUserKeys отзывает все ключи сотрудника: при отключении и удалении
// учётной записи доступ к моделям закрывается вместе с входом в панель.
func (g *Gateway) revokeUserKeys(ctx context.Context, userID string) {
	keys, err := g.Store.KeysOfUser(ctx, userID)
	if err != nil {
		g.Log.Error("ключи сотрудника не отозваны", "err", err, "user", userID)
		return
	}
	now := time.Now()
	for _, k := range keys {
		if k.Active(now) {
			if err := g.Store.RevokeKey(ctx, k.ID); err != nil {
				g.Log.Error("ключ сотрудника не отозван", "err", err, "key", k.ID)
			}
		}
	}
	if len(keys) > 0 {
		g.keys.reset()
	}
}

type modelView struct {
	ID       string  `json:"id"`
	Zone     string  `json:"zone"`
	PriceIn  float64 `json:"price_in"`
	PriceOut float64 `json:"price_out"`
	Allowed  bool    `json:"allowed"`
}

// cabinetModels возвращает подключённые модели с отметкой, разрешена ли
// каждая сотруднику. Адреса и ключи поставщиков не раскрываются.
func (g *Gateway) cabinetModels(w http.ResponseWriter, r *http.Request) {
	p, err := g.Store.Profile(r.Context(), actor(r).ID)
	if err != nil {
		g.storageError(w, err)
		return
	}
	out := []modelView{}
	for _, m := range g.Models.List() {
		if m.Disabled {
			continue
		}
		out = append(out, modelView{ID: m.ID, Zone: m.Zone, PriceIn: m.PriceIn, PriceOut: m.PriceOut, Allowed: contains(p.Models, m.ID)})
	}
	writeJSON(w, 200, map[string]any{"models": out, "max_rpm": p.MaxRPM, "max_keys": p.MaxKeys})
}

func (g *Gateway) cabinetKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := g.ownKeys(r.Context(), actor(r))
	if err != nil {
		g.storageError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"keys": keys})
}

func activeCount(keys []store.Key, now time.Time) int {
	n := 0
	for _, k := range keys {
		if k.Active(now) {
			n++
		}
	}
	return n
}

// keyParams проверяет параметры ключа сотрудника по его пределам.
func (g *Gateway) keyParams(p store.Profile, name string, list []string, rpm, days int) (string, []string, int, *time.Time, string) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 64 {
		return "", nil, 0, nil, "название ключа: от 1 до 64 знаков"
	}
	if len(list) == 0 {
		return "", nil, 0, nil, "выберите хотя бы одну модель"
	}
	seen := map[string]bool{}
	var ms []string
	for _, id := range list {
		if m, ok := g.Models.Get(id); !ok || m.Disabled {
			return "", nil, 0, nil, "модель " + id + " не подключена"
		}
		if !contains(p.Models, id) {
			return "", nil, 0, nil, "модель " + id + " вам не разрешена: подайте заявку на доступ"
		}
		if !seen[id] {
			seen[id] = true
			ms = append(ms, id)
		}
	}
	if rpm < 0 || days < 0 || days > 365 {
		return "", nil, 0, nil, "предел запросов не может быть отрицательным, срок действия — не больше 365 дней"
	}
	if p.MaxRPM > 0 {
		if rpm == 0 {
			rpm = p.MaxRPM
		}
		if rpm > p.MaxRPM {
			return "", nil, 0, nil, fmt.Sprintf("предел запросов в минуту не может быть больше %d: подайте заявку на повышение", p.MaxRPM)
		}
	}
	var exp *time.Time
	if days > 0 {
		t := time.Now().AddDate(0, 0, days)
		exp = &t
	}
	return name, ms, rpm, exp, ""
}

// issueKey создаёт ключ сотрудника. Секрет возвращается вызывающему и нигде
// не сохраняется: в хранилище остаётся только хеш.
func (g *Gateway) issueKey(ctx context.Context, u store.User, name string, list []string, rpm int, exp *time.Time) (store.Key, string, error) {
	secret, prefix := store.NewSecret()
	k := store.Key{
		ID: store.NewID(), Name: name, Owner: u.Login, Team: u.Team, Prefix: prefix, RPM: rpm,
		Hash: store.HashSecret(secret), Models: append([]string{}, list...), CreatedAt: time.Now(), ExpiresAt: exp,
	}
	if err := g.Store.CreateKey(ctx, k); err != nil {
		return k, "", err
	}
	if err := g.Store.SetKeyUser(ctx, k.ID, u.ID); err != nil {
		// Ключ без владельца сотруднику не виден: отзываем, чтобы не остался бесхозным.
		g.Store.RevokeKey(ctx, k.ID)
		return k, "", err
	}
	g.cab.owners.forget()
	return k, secret, nil
}

func (g *Gateway) cabinetIssueKey(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name   string   `json:"name"`
		Models []string `json:"models"`
		RPM    int      `json:"rpm"`
		Days   int      `json:"days"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	u := actor(r)
	p, err := g.Store.Profile(r.Context(), u.ID)
	if err != nil {
		g.storageError(w, err)
		return
	}
	name, list, rpm, exp, msg := g.keyParams(p, in.Name, in.Models, in.RPM, in.Days)
	if msg != "" {
		writeError(w, 400, "invalid_request", msg)
		return
	}
	keys, err := g.ownKeys(r.Context(), u)
	if err != nil {
		g.storageError(w, err)
		return
	}
	if activeCount(keys, time.Now()) >= p.MaxKeys {
		writeError(w, 409, "key_limit", fmt.Sprintf("самостоятельно можно иметь не больше %d действующих ключей: подайте заявку на новый ключ", p.MaxKeys))
		return
	}
	k, secret, err := g.issueKey(r.Context(), u, name, list, rpm, exp)
	if err != nil {
		g.storageError(w, err)
		return
	}
	writeJSON(w, 201, map[string]any{"key": k, "secret": secret})
}

// cabinetReissueKey выпускает новый секрет: создаётся ключ с теми же
// параметрами, прежний отзывается.
func (g *Gateway) cabinetReissueKey(w http.ResponseWriter, r *http.Request) {
	old, ok := g.ownKey(w, r)
	if !ok {
		return
	}
	if !old.Active(time.Now()) {
		writeError(w, 409, "conflict", "ключ отозван или истёк: перевыпустить его нельзя")
		return
	}
	u := actor(r)
	p, err := g.Store.Profile(r.Context(), u.ID)
	if err != nil {
		g.storageError(w, err)
		return
	}
	// Модели, доступ к которым с тех пор закрыт, в новый ключ не переходят.
	var list []string
	for _, id := range old.Models {
		if m, ok := g.Models.Get(id); ok && !m.Disabled && contains(p.Models, id) {
			list = append(list, id)
		}
	}
	if len(list) == 0 {
		writeError(w, 409, "conflict", "ни одна модель этого ключа вам больше не разрешена")
		return
	}
	rpm := old.RPM
	if p.MaxRPM > 0 && (rpm == 0 || rpm > p.MaxRPM) {
		rpm = p.MaxRPM
	}
	k, secret, err := g.issueKey(r.Context(), u, old.Name, list, rpm, old.ExpiresAt)
	if err != nil {
		g.storageError(w, err)
		return
	}
	if err := g.Store.RevokeKey(r.Context(), old.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
		g.storageError(w, err)
		return
	}
	g.keys.reset()
	writeJSON(w, 201, map[string]any{"key": k, "secret": secret, "replaced": old.ID})
}

func (g *Gateway) cabinetRevokeKey(w http.ResponseWriter, r *http.Request) {
	k, ok := g.ownKey(w, r)
	if !ok {
		return
	}
	if err := g.Store.RevokeKey(r.Context(), k.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
		g.storageError(w, err)
		return
	}
	g.keys.reset()
	w.WriteHeader(204)
}

// cabinetRequests — свои записи журнала. Отбор по ключу допускает только свой ключ.
func (g *Gateway) cabinetRequests(w http.ResponseWriter, r *http.Request) {
	keys, err := g.ownKeys(r.Context(), actor(r))
	if err != nil {
		g.storageError(w, err)
		return
	}
	ids := keyIDs(keys)
	q := r.URL.Query()
	f := store.RequestFilter{Decision: q.Get("decision"), KeyID: q.Get("key")}
	if f.KeyID != "" && !contains(ids, f.KeyID) {
		notFound(w, "ключ")
		return
	}
	f.Limit, _ = strconv.Atoi(q.Get("limit"))
	if v := q.Get("before"); v != "" {
		t, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			writeError(w, 400, "invalid_request", "before: время в формате RFC 3339")
			return
		}
		f.Before = t
	}
	list, err := g.Store.ListRequestsByKeys(r.Context(), ids, f)
	if err != nil {
		g.storageError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"requests": list})
}

type ownBudget struct {
	store.Budget
	Spent   float64 `json:"spent"`
	Left    float64 `json:"left"`
	Percent float64 `json:"percent"`
	// Title — к чему относится бюджет, словами.
	Title string `json:"title"`
}

// ownBudgets возвращает бюджеты, ограничивающие сотрудника лично: его
// собственный и бюджеты его ключей. Бюджеты команды и всей установки
// сотруднику не показываются.
func (g *Gateway) ownBudgets(ctx context.Context, u store.User, keys []store.Key) ([]ownBudget, error) {
	list, err := g.Store.ListBudgets(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	out := []ownBudget{}
	for _, b := range list {
		title := ""
		switch b.Scope {
		case store.ScopeOwner:
			if b.Subject == u.Login {
				title = "Личный бюджет"
			}
		case store.ScopeKey:
			for _, k := range keys {
				if k.ID == b.Subject {
					title = "Ключ «" + k.Name + "»"
				}
			}
		}
		if title == "" {
			continue
		}
		spent, err := g.Store.Spend(ctx, b.Scope, b.Subject, b.PeriodStart(now))
		if err != nil {
			return nil, err
		}
		v := ownBudget{Budget: b, Spent: spent, Left: b.Limit - spent, Title: title}
		if v.Left < 0 {
			v.Left = 0
		}
		if b.Limit > 0 {
			v.Percent = spent / b.Limit * 100
		}
		out = append(out, v)
	}
	return out, nil
}

type warning struct {
	Level string `json:"level"` // info, warn, danger
	Text  string `json:"text"`
	Link  string `json:"link,omitempty"`
}

// cabinetSummary — главная страница кабинета: бюджет, расход и решения шлюза
// за период, предупреждения.
func (g *Gateway) cabinetSummary(w http.ResponseWriter, r *http.Request) {
	u := actor(r)
	ctx := r.Context()
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days <= 0 || days > 366 {
		days = 30
	}
	keys, err := g.ownKeys(ctx, u)
	if err != nil {
		g.storageError(w, err)
		return
	}
	now := time.Now()
	to := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, 1)
	stats, err := g.Store.StatsByKeys(ctx, keyIDs(keys), to.AddDate(0, 0, -days), to)
	if err != nil {
		g.storageError(w, err)
		return
	}
	budgets, err := g.ownBudgets(ctx, u, keys)
	if err != nil {
		g.storageError(w, err)
		return
	}
	p, err := g.Store.Profile(ctx, u.ID)
	if err != nil {
		g.storageError(w, err)
		return
	}
	pending, err := g.Store.ListClaims(ctx, store.ClaimFilter{UserID: u.ID, Status: store.ClaimPending})
	if err != nil {
		g.storageError(w, err)
		return
	}

	warnings := []warning{}
	for _, b := range budgets {
		switch {
		case b.Percent >= 100:
			warnings = append(warnings, warning{"danger", b.Title + ": бюджет исчерпан, внешние модели недоступны до нового периода", "/cabinet/claims"})
		case b.Percent >= 80:
			warnings = append(warnings, warning{"warn", fmt.Sprintf("%s: израсходовано %.0f %% бюджета", b.Title, b.Percent), "/cabinet/claims"})
		}
	}
	active := 0
	for _, k := range keys {
		if !k.Active(now) {
			continue
		}
		active++
		if k.ExpiresAt != nil && k.ExpiresAt.Sub(now) < 7*24*time.Hour {
			warnings = append(warnings, warning{"warn", fmt.Sprintf("Ключ «%s» истекает %s", k.Name, k.ExpiresAt.Format("02.01.2006")), "/cabinet/keys"})
		}
	}
	if active == 0 {
		warnings = append(warnings, warning{"info", "У вас нет действующих ключей: выпустите ключ или подайте заявку", "/cabinet/keys"})
	}
	if n := stats.Decisions["block"]; n > 0 {
		warnings = append(warnings, warning{"warn", fmt.Sprintf("Отклонено запросов за период: %d. Причины — в разделе «Мои запросы»", n), "/cabinet/requests?decision=block"})
	}
	if !p.TOTPEnabled {
		warnings = append(warnings, warning{"info", "Второй фактор входа не включён", "/cabinet/profile"})
	}
	writeJSON(w, 200, map[string]any{
		"days": days, "stats": stats, "budgets": budgets, "warnings": warnings,
		"keys_active": active, "keys_total": len(keys), "claims_pending": len(pending),
		"limits": map[string]any{"models": p.Models, "max_rpm": p.MaxRPM, "max_keys": p.MaxKeys},
	})
}
