package gateway

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/miroslavrov/uzel/internal/policy"
	"github.com/miroslavrov/uzel/internal/store"
)

func (g *Gateway) adminListKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := g.teamKeys(r.Context(), actor(r))
	if err != nil {
		g.storageError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"keys": keys})
}

func (g *Gateway) adminCreateKey(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name      string     `json:"name"`
		Owner     string     `json:"owner"`
		Team      string     `json:"team"`
		Project   string     `json:"project"`
		RPM       int        `json:"rpm"`
		Models    []string   `json:"models"`
		ExpiresAt *time.Time `json:"expires_at"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		writeError(w, 400, "invalid_json", "некорректное тело запроса")
		return
	}
	in.Name, in.Team = strings.TrimSpace(in.Name), strings.TrimSpace(in.Team)
	// Руководитель выпускает ключи только своей команде.
	if team := teamOf(actor(r)); team != "" {
		if in.Team != "" && in.Team != team {
			forbidden(w)
			return
		}
		in.Team = team
	}
	if in.Name == "" {
		writeError(w, 400, "invalid_request", "укажите название ключа")
		return
	}
	if in.RPM < 0 {
		writeError(w, 400, "invalid_request", "предел запросов в минуту не может быть отрицательным")
		return
	}
	for _, id := range in.Models {
		if _, ok := g.Models.Get(id); !ok {
			writeError(w, 400, "invalid_request", "модель "+id+" не подключена")
			return
		}
	}
	secret, prefix := store.NewSecret()
	k := store.Key{
		ID: store.NewID(), Name: in.Name, Owner: strings.TrimSpace(in.Owner), Prefix: prefix,
		Team: strings.TrimSpace(in.Team), Project: strings.TrimSpace(in.Project), RPM: in.RPM,
		Hash: store.HashSecret(secret), Models: append([]string{}, in.Models...),
		CreatedAt: time.Now(), ExpiresAt: in.ExpiresAt,
	}
	if err := g.Store.CreateKey(r.Context(), k); err != nil {
		g.storageError(w, err)
		return
	}
	// Ключ показывается один раз: в хранилище остаётся только хеш.
	writeJSON(w, 201, map[string]any{"key": k, "secret": secret})
}

func (g *Gateway) adminRevokeKey(w http.ResponseWriter, r *http.Request) {
	// Чужой ключ для руководителя команды не существует: ответ тот же, что на неизвестный.
	keys, err := g.teamKeys(r.Context(), actor(r))
	if err != nil {
		g.storageError(w, err)
		return
	}
	found := false
	for _, k := range keys {
		found = found || k.ID == r.PathValue("id")
	}
	if !found {
		writeError(w, 404, "not_found", "ключ не найден")
		return
	}
	err = g.Store.RevokeKey(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, 404, "not_found", "ключ не найден")
		return
	}
	if err != nil {
		g.storageError(w, err)
		return
	}
	// На этом экземпляре отзыв действует сразу.
	g.keys.reset()
	w.WriteHeader(http.StatusNoContent)
}

func (g *Gateway) adminListRequests(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.RequestFilter{KeyID: q.Get("key_id"), Decision: q.Get("decision"), Team: teamOf(actor(r))}
	f.Limit, _ = strconv.Atoi(q.Get("limit"))
	if v := q.Get("before"); v != "" {
		t, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			writeError(w, 400, "invalid_request", "before: нужен момент времени в формате RFC 3339")
			return
		}
		f.Before = t
	}
	list, err := g.Store.ListRequests(r.Context(), f)
	if err != nil {
		g.storageError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"requests": list})
}

func (g *Gateway) adminGetPolicy(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, 200, g.Checker.Policy())
}

func (g *Gateway) adminPutPolicy(w http.ResponseWriter, r *http.Request) {
	var p policy.Policy
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		writeError(w, 400, "invalid_json", "некорректное тело запроса: "+err.Error())
		return
	}
	// Пустое тело не должно молча сбрасывать политику к значениям по умолчанию.
	if len(p.Actions) == 0 {
		writeError(w, 400, "invalid_policy", "в политике не заданы действия по классам данных")
		return
	}
	// Сначала проверка на копии, затем сохранение, затем применение:
	// некорректная политика не попадает ни в базу, ни в работу.
	probe := p
	if err := probe.Normalize(); err != nil {
		writeError(w, 400, "invalid_policy", err.Error())
		return
	}
	prev := g.Checker.Policy()
	if err := g.ApplyPolicy(probe); err != nil {
		writeError(w, 400, "invalid_policy", err.Error())
		return
	}
	version, err := g.Store.SavePolicy(r.Context(), probe, actor(r).Login)
	if err != nil {
		g.ApplyPolicy(prev)
		g.storageError(w, err)
		return
	}
	probe.Version = version
	g.ApplyPolicy(probe)
	writeJSON(w, 200, probe)
}

func (g *Gateway) adminPolicyHistory(w http.ResponseWriter, r *http.Request) {
	list, err := g.Store.ListPolicies(r.Context())
	if err != nil {
		g.storageError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"versions": list})
}

func (g *Gateway) adminListModels(w http.ResponseWriter, _ *http.Request) {
	list := g.Models.List()
	// Состояние предохранителя каждой модели на этом экземпляре шлюза.
	states := make(map[string]string, len(list))
	for _, m := range list {
		states[m.ID] = g.Breakers.For(m.ID).State().String()
	}
	writeJSON(w, 200, map[string]any{"models": list, "mode": g.Mode, "detector": g.Checker.Detector != nil, "egress": g.egressURL != nil, "states": states})
}

func (g *Gateway) storageError(w http.ResponseWriter, err error) {
	g.Log.Error("хранилище", "err", err)
	writeError(w, 503, "storage_unavailable", "хранилище недоступно")
}

func (g *Gateway) adminStats(w http.ResponseWriter, r *http.Request) {
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days <= 0 || days > 366 {
		days = 30
	}
	now := time.Now().UTC()
	from := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -(days - 1))
	st, err := g.Store.Stats(r.Context(), from, now.Add(time.Second), teamOf(actor(r)))
	if err != nil {
		g.storageError(w, err)
		return
	}
	// В ряду по дням не должно быть пропусков: график строится по сплошной оси.
	byDate := map[string]store.Day{}
	for _, d := range st.Days {
		byDate[d.Date] = d
	}
	st.Days = st.Days[:0]
	for i := 0; i < days; i++ {
		date := from.AddDate(0, 0, i).Format("2006-01-02")
		d, ok := byDate[date]
		if !ok {
			d = store.Day{Date: date}
		}
		st.Days = append(st.Days, d)
	}
	writeJSON(w, 200, st)
}

type budgetView struct {
	store.Budget
	Spent float64 `json:"spent"`
}

func (g *Gateway) adminListBudgets(w http.ResponseWriter, r *http.Request) {
	list, err := g.Store.ListBudgets(r.Context())
	if err != nil {
		g.storageError(w, err)
		return
	}
	team := teamOf(actor(r))
	keys, err := g.teamKeys(r.Context(), actor(r))
	if err != nil {
		g.storageError(w, err)
		return
	}
	out := make([]budgetView, 0, len(list))
	now := time.Now()
	for _, b := range list {
		if !budgetVisible(b, team, keys) {
			continue
		}
		spent, err := g.Store.Spend(r.Context(), b.Scope, b.Subject, b.PeriodStart(now))
		if err != nil {
			g.storageError(w, err)
			return
		}
		out = append(out, budgetView{Budget: b, Spent: spent})
	}
	writeJSON(w, 200, map[string]any{"budgets": out})
}

func (g *Gateway) adminCreateBudget(w http.ResponseWriter, r *http.Request) {
	var b store.Budget
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&b); err != nil {
		writeError(w, 400, "invalid_json", "некорректное тело запроса")
		return
	}
	b.Subject = strings.TrimSpace(b.Subject)
	switch b.Scope {
	case store.ScopeGlobal:
		b.Subject = ""
	case store.ScopeKey, store.ScopeOwner, store.ScopeTeam, store.ScopeProject:
		if b.Subject == "" {
			writeError(w, 400, "invalid_request", "укажите, к кому относится бюджет")
			return
		}
	default:
		writeError(w, 400, "invalid_request", "неизвестная область бюджета")
		return
	}
	if b.Period != "day" && b.Period != "month" {
		writeError(w, 400, "invalid_request", "период бюджета: day или month")
		return
	}
	if !(b.Limit > 0) {
		writeError(w, 400, "invalid_request", "предел бюджета должен быть больше нуля")
		return
	}
	// Бюджет команды задаёт администратор; руководитель делит его между ключами команды.
	if team := teamOf(actor(r)); team != "" {
		keys, err := g.teamKeys(r.Context(), actor(r))
		if err != nil {
			g.storageError(w, err)
			return
		}
		if b.Scope != store.ScopeKey || !budgetVisible(b, team, keys) {
			writeError(w, 403, "forbidden", "руководитель команды задаёт бюджеты только ключам своей команды")
			return
		}
	}
	b.ID, b.CreatedAt = store.NewID(), time.Now()
	if err := g.Store.CreateBudget(r.Context(), b); err != nil {
		g.storageError(w, err)
		return
	}
	g.resetBudgets(r.Context())
	writeJSON(w, 201, budgetView{Budget: b})
}

func (g *Gateway) adminDeleteBudget(w http.ResponseWriter, r *http.Request) {
	if team := teamOf(actor(r)); team != "" {
		list, err := g.Store.ListBudgets(r.Context())
		if err != nil {
			g.storageError(w, err)
			return
		}
		keys, err := g.teamKeys(r.Context(), actor(r))
		if err != nil {
			g.storageError(w, err)
			return
		}
		own := false
		for _, b := range list {
			own = own || (b.ID == r.PathValue("id") && b.Scope == store.ScopeKey && budgetVisible(b, team, keys))
		}
		if !own {
			writeError(w, 404, "not_found", "бюджет не найден")
			return
		}
	}
	err := g.Store.DeleteBudget(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, 404, "not_found", "бюджет не найден")
		return
	}
	if err != nil {
		g.storageError(w, err)
		return
	}
	g.resetBudgets(r.Context())
	w.WriteHeader(http.StatusNoContent)
}
