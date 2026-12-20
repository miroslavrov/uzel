package gateway

import (
	"encoding/base64"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/miroslavrov/uzel/internal/analytics"
	"github.com/miroslavrov/uzel/internal/store"
)

// Заголовки, которыми клиент описывает запрос. В журнал попадают только они:
// содержание запроса и ответа по-прежнему не хранится.
const (
	// HeaderSession объединяет запросы одного сеанса агента.
	HeaderSession = "X-Uzel-Session"
	// HeaderTags — метки запроса: «ключ=значение» через запятую.
	HeaderTags = "X-Uzel-Tags"

	maxTags     = 8
	maxTagKey   = 32
	maxTagValue = 64
	maxSession  = 128
)

var (
	sessionPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]*$`)
	tagKeyPattern  = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]*$`)
)

// annotate переносит в запись журнала сеанс и метки из заголовков клиента.
// Значение, не прошедшее ограничения, отбрасывается, а запрос выполняется:
// служебная пометка не должна ломать работу агента.
func annotate(rec *store.Request, r *http.Request) {
	if s := strings.TrimSpace(r.Header.Get(HeaderSession)); len(s) <= maxSession && sessionPattern.MatchString(s) {
		rec.Session = s
	}
	rec.Tags = parseTags(strings.Join(r.Header.Values(HeaderTags), ","))
}

// parseTags разбирает метки. Лишние (сверх maxTags), слишком длинные и
// содержащие управляющие знаки пары отбрасываются.
func parseTags(header string) map[string]string {
	var tags map[string]string
	for _, pair := range strings.Split(header, ",") {
		k, v, ok := strings.Cut(pair, "=")
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		if !ok || len(k) > maxTagKey || !tagKeyPattern.MatchString(k) || !validTagValue(v) {
			continue
		}
		if _, dup := tags[k]; !dup && len(tags) >= maxTags {
			continue
		}
		if tags == nil {
			tags = map[string]string{}
		}
		tags[k] = v
	}
	return tags
}

func validTagValue(v string) bool {
	if v == "" || !utf8.ValidString(v) || utf8.RuneCountInString(v) > maxTagValue {
		return false
	}
	for _, c := range v {
		if unicode.IsControl(c) {
			return false
		}
	}
	return true
}

// timing учитывает одно обращение к модели: время ожидания модели и, для
// потокового ответа, время до первой части, ушедшей клиенту.
func timing(rec *store.Request, called, first time.Time) {
	rec.UpstreamMS += max(int(time.Since(called).Milliseconds()), 1)
	if !first.IsZero() && rec.TTFBMS == 0 {
		rec.TTFBMS = max(int(first.Sub(rec.Time).Milliseconds()), 1)
	}
}

// WebhookClient возвращает клиента для веб-хуков оповещений: через компонент
// исходящих соединений, если он настроен, иначе напрямую.
func (g *Gateway) WebhookClient() *http.Client {
	rt := g.rt.Load()
	if rt.egress != nil {
		return rt.egress
	}
	return rt.client
}

// analyticsRoutes добавляет адреса аналитики, журнала по курсору, сеансов и оповещений.
func (g *Gateway) analyticsRoutes(mux *http.ServeMux) {
	if g.Analytics == nil {
		g.Analytics = analytics.New(g.Store, g.Log, analytics.Config{}, g.WebhookClient)
	}
	for route, h := range map[string]struct {
		perm string
		fn   http.HandlerFunc
	}{
		"GET /admin/api/journal":                 {PermJournal, g.journalPage},
		"GET /admin/api/journal.csv":             {PermJournal, g.journalCSV},
		"GET /admin/api/sessions":                {PermJournal, g.sessionsPage},
		"GET /admin/api/sessions/{id...}":        {PermJournal, g.sessionSteps},
		"GET /admin/api/analytics/series":        {PermAnalytics, g.analyticsSeries},
		"GET /admin/api/analytics/series.csv":    {PermAnalytics, g.analyticsCSV},
		"GET /admin/api/analytics/facets":        {PermAnalytics, g.analyticsFacets},
		"GET /admin/api/alerts/rules":            {PermAlertsRead, g.alertRules},
		"POST /admin/api/alerts/rules":           {PermAlertsWrite, g.alertCreateRule},
		"PATCH /admin/api/alerts/rules/{id}":     {PermAlertsWrite, g.alertUpdateRule},
		"DELETE /admin/api/alerts/rules/{id}":    {PermAlertsWrite, g.alertDeleteRule},
		"POST /admin/api/alerts/rules/{id}/test": {PermAlertsWrite, g.alertTestRule},
		"GET /admin/api/alerts/events":           {PermAlertsRead, g.alertEvents},
	} {
		mux.HandleFunc(route, g.allow(h.perm, h.fn))
	}
}

// maxPeriod — наибольший период одного запроса аналитики.
const maxPeriod = 400 * 24 * time.Hour

// parseFilter читает отбор из адреса. Руководителю команды подставляется его
// команда, что бы он ни передал в параметре team.
func parseFilter(r *http.Request) (store.Filter, error) {
	q := r.URL.Query()
	f := store.Filter{
		Team: q.Get("team"), Project: q.Get("project"), KeyID: q.Get("key_id"), Model: q.Get("model"), Provider: q.Get("provider"),
		Zone: q.Get("zone"), Decision: q.Get("decision"), Class: q.Get("class"), Status: q.Get("status"),
		Query: strings.TrimSpace(q.Get("q")), Session: q.Get("session"),
	}
	if team := teamOf(actor(r)); team != "" {
		f.Team = team
	}
	for name, dst := range map[string]*time.Time{"from": &f.From, "to": &f.To} {
		v := q.Get(name)
		if v == "" {
			continue
		}
		t, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			return f, errors.New("параметр " + name + ": нужно время в формате RFC 3339")
		}
		*dst = t.UTC()
	}
	if !f.From.IsZero() && !f.To.IsZero() && !f.From.Before(f.To) {
		return f, errors.New("начало периода должно быть раньше конца")
	}
	switch f.Status {
	case "", "ok", "error", "4xx", "5xx":
	default:
		if n, err := strconv.Atoi(f.Status); err != nil || n < 100 || n > 599 {
			return f, errors.New("параметр status: ok, error, 4xx, 5xx или код ответа")
		}
	}
	for _, pair := range q["tag"] {
		k, v, ok := strings.Cut(pair, "=")
		if !ok || k == "" {
			return f, errors.New("параметр tag: нужна пара ключ=значение")
		}
		if f.Tags == nil {
			f.Tags = map[string]string{}
		}
		f.Tags[k] = v
	}
	return f, nil
}

// Курсор отдаётся клиенту непрозрачной строкой: время в наносекундах и идентификатор.
func encodeCursor(t time.Time, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(t.UnixNano(), 10) + "|" + id))
}

func decodeCursor(s string) (store.Cursor, error) {
	if s == "" {
		return store.Cursor{}, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(s)
	ns, id, ok := strings.Cut(string(raw), "|")
	n, err2 := strconv.ParseInt(ns, 10, 64)
	if err != nil || err2 != nil || !ok || id == "" {
		return store.Cursor{}, errors.New("параметр cursor повреждён")
	}
	return store.Cursor{Time: time.Unix(0, n).UTC(), ID: id}, nil
}

// page читает курсор и размер страницы.
func page(w http.ResponseWriter, r *http.Request, def, most int) (store.Cursor, int, bool) {
	cur, err := decodeCursor(r.URL.Query().Get("cursor"))
	if err != nil {
		writeError(w, 400, "invalid_request", err.Error())
		return cur, 0, false
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > most {
		limit = def
	}
	return cur, limit, true
}

// journalPage отдаёт страницу журнала и курсор следующей.
func (g *Gateway) journalPage(w http.ResponseWriter, r *http.Request) {
	f, err := parseFilter(r)
	if err != nil {
		writeError(w, 400, "invalid_request", err.Error())
		return
	}
	cur, limit, ok := page(w, r, 100, 500)
	if !ok {
		return
	}
	// Одна запись сверх страницы показывает, есть ли продолжение.
	items, err := g.Store.Journal(r.Context(), f, cur, limit+1)
	if err != nil {
		g.storageError(w, err)
		return
	}
	next := ""
	if len(items) > limit {
		items = items[:limit]
		next = encodeCursor(items[limit-1].Time, items[limit-1].ID)
	}
	writeJSON(w, 200, map[string]any{"items": items, "next_cursor": next})
}

func (g *Gateway) sessionsPage(w http.ResponseWriter, r *http.Request) {
	f, err := parseFilter(r)
	if err != nil {
		writeError(w, 400, "invalid_request", err.Error())
		return
	}
	cur, limit, ok := page(w, r, 50, 200)
	if !ok {
		return
	}
	items, err := g.Store.AgentSessions(r.Context(), f, cur, limit+1)
	if err != nil {
		g.storageError(w, err)
		return
	}
	next := ""
	if len(items) > limit {
		items = items[:limit]
		next = encodeCursor(items[limit-1].Last, items[limit-1].ID)
	}
	writeJSON(w, 200, map[string]any{"items": items, "next_cursor": next})
}

// maxSteps — сколько шагов сеанса отдаётся за раз.
const maxSteps = 1000

// Step — шаг сеанса агента: запрос и пауза перед ним.
type Step struct {
	store.Request
	// GapMS — сколько прошло от конца предыдущего шага до начала этого.
	GapMS int64 `json:"gap_ms"`
}

// sessionSteps отдаёт сеанс как последовательность шагов в порядке выполнения.
func (g *Gateway) sessionSteps(w http.ResponseWriter, r *http.Request) {
	f := store.Filter{Session: r.PathValue("id"), Team: teamOf(actor(r))}
	list, err := g.Store.Journal(r.Context(), f, store.Cursor{}, maxSteps)
	if err != nil {
		g.storageError(w, err)
		return
	}
	if len(list) == 0 {
		// Сеанс чужой команды неотличим от несуществующего.
		writeError(w, 404, "not_found", "сеанс не найден")
		return
	}
	steps := make([]Step, len(list))
	var total store.Agg
	var prevEnd time.Time
	for i := range list {
		req := list[len(list)-1-i]
		steps[i] = Step{Request: req}
		if i > 0 {
			steps[i].GapMS = max(req.Time.Sub(prevEnd).Milliseconds(), 0)
		}
		prevEnd = req.Time.Add(time.Duration(req.DurationMS) * time.Millisecond)
		total.Observe(req)
	}
	first := steps[0].Time
	writeJSON(w, 200, map[string]any{
		"id": f.Session, "started": first, "ended": prevEnd, "wall_ms": prevEnd.Sub(first).Milliseconds(),
		"truncated": len(list) == maxSteps, "total": analytics.FromAgg(total), "steps": steps,
	})
}
