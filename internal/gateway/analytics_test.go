package gateway

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/miroslavrov/uzel/internal/analytics"
	"github.com/miroslavrov/uzel/internal/policy"
	"github.com/miroslavrov/uzel/internal/rules"
	"github.com/miroslavrov/uzel/internal/store"
)

func (e *env) chatWith(t *testing.T, headers map[string]string, body string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest("POST", e.srv.URL+"/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+e.secret)
	for k, v := range headers {
		req.Header.Add(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	// Ответ дочитывается: запись журнала потокового запроса появляется после его конца.
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	return resp
}

func (e *env) get(t *testing.T, token, path string, out any) int {
	t.Helper()
	resp, body := e.do(t, "GET", path, token, "")
	if out != nil && resp.StatusCode == 200 {
		if err := json.Unmarshal([]byte(body), out); err != nil {
			t.Fatalf("%s: %v: %s", path, err, body)
		}
	}
	return resp.StatusCode
}

const cleanBody = `{"model":"ext-1","messages":[{"role":"user","content":"напиши функцию сложения"}]}`

func TestSessionAndTagsHeaders(t *testing.T) {
	e := setup(t)
	e.chatWith(t, map[string]string{HeaderSession: "agent-42/run:7", HeaderTags: "env=prod, Task = рефакторинг ,bad key=1,=x,empty=,env=stage"}, cleanBody)
	l := e.lastLog(t)
	if l.Session != "agent-42/run:7" || len(l.Tags) != 2 || l.Tags["env"] != "stage" || l.Tags["task"] != "рефакторинг" {
		t.Fatalf("сеанс и метки: %q %v", l.Session, l.Tags)
	}
	if l.Provider == "" && l.UpstreamMS <= 0 {
		t.Fatalf("поставщик и ожидание модели: %+v", l)
	}
	if l.UpstreamMS <= 0 || l.UpstreamMS > l.DurationMS+1 || l.TTFBMS != 0 {
		t.Fatalf("задержки: всего %d, модель %d, первый байт %d", l.DurationMS, l.UpstreamMS, l.TTFBMS)
	}

	// Значения сверх ограничений отбрасываются, запрос при этом выполняется.
	var many []string
	for i := 0; i < 20; i++ {
		many = append(many, fmt.Sprintf("k%02d=v", i))
	}
	resp := e.chatWith(t, map[string]string{
		HeaderSession: strings.Repeat("s", 129),
		HeaderTags:    strings.Join(many, ",") + ",long=" + strings.Repeat("я", 65) + "," + strings.Repeat("k", 33) + "=v,ctl=a\tb",
	}, cleanBody)
	l = e.lastLog(t)
	if resp.StatusCode != 200 || l.Session != "" || len(l.Tags) != maxTags || l.Tags["long"] != "" || l.Tags["ctl"] != "" {
		t.Fatalf("ограничения: %d %q %v", resp.StatusCode, l.Session, l.Tags)
	}
	for _, bad := range []string{"с пробелом", "кириллица", "-начало"} {
		e.chatWith(t, map[string]string{HeaderSession: bad}, cleanBody)
		if l = e.lastLog(t); l.Session != "" {
			t.Fatalf("принят сеанс %q", bad)
		}
	}

	// Потоковый ответ: время до первого байта измерено и не больше общего.
	e.chatWith(t, nil, `{"model":"ext-1","stream":true,"messages":[{"role":"user","content":"привет"}]}`)
	if l = e.lastLog(t); !l.Stream || l.TTFBMS <= 0 || l.TTFBMS > l.DurationMS+1 {
		t.Fatalf("поток: %+v", l)
	}
}

// TestJournalKeepsNoContent проверяет, что новые поля не принесли в журнал содержание запроса.
func TestJournalKeepsNoContent(t *testing.T) {
	e := setup(t)
	secret := "СОВЕРШЕННО-УНИКАЛЬНАЯ-ФРАЗА-7731"
	e.chatWith(t, map[string]string{HeaderSession: "s1", HeaderTags: "env=prod"},
		`{"model":"ext-1","messages":[{"role":"user","content":"`+secret+`"}]}`)
	tok := e.admin(t)
	for _, path := range []string{"/admin/api/journal", "/admin/api/journal.csv", "/admin/api/sessions", "/admin/api/sessions/s1",
		"/admin/api/analytics/series?step=hour&group=tag:env", "/admin/api/analytics/series.csv?step=day&group=model"} {
		resp, body := e.do(t, "GET", path, tok, "")
		if resp.StatusCode != 200 {
			t.Fatalf("%s: %d %s", path, resp.StatusCode, body)
		}
		if strings.Contains(body, secret) || strings.Contains(body, "ext\"") && strings.Contains(body, "content") {
			t.Fatalf("%s: в ответе содержание запроса", path)
		}
	}
}

// seed наполняет журнал двумя командами, сеансами и метками.
func seed(t *testing.T, e *env) time.Time {
	t.Helper()
	start := time.Now().UTC().Add(-48 * time.Hour).Truncate(time.Hour)
	var list []store.Request
	for i := 0; i < 240; i++ {
		r := store.Request{ID: fmt.Sprintf("%04d%s", i, store.NewID()[:8]), Time: start.Add(time.Duration(i) * 10 * time.Minute),
			KeyID: "ka", KeyName: "ключ а", Team: "альфа", Project: "сайт", API: "openai", ModelRequested: "ext-1", ModelUsed: "ext-1",
			Provider: "openai", Zone: "external", Decision: "external", Status: 200, TokensIn: 100, TokensOut: 10, Cost: 1, DurationMS: 200 + i, UpstreamMS: 190 + i}
		if i%2 == 1 {
			r.KeyID, r.KeyName, r.Team, r.Project = "kb", "ключ б", "бета", "бот"
			r.Session, r.Tags = fmt.Sprintf("run-%d", i/40), map[string]string{"env": "prod"}
		}
		switch i % 6 {
		case 0:
			r.Decision, r.Findings = "mask", []policy.Finding{{Finding: rules.Finding{Class: rules.ClassPersonal, Rule: "email"}}}
		case 3:
			r.Decision, r.Status, r.ModelUsed, r.Zone, r.UpstreamMS, r.Cost = "block", 403, "", "", 0, 0
			r.Findings = []policy.Finding{{Finding: rules.Finding{Class: rules.ClassSecret, Rule: "key"}}}
		case 5:
			r.Status, r.Error = 502, "upstream_error"
		}
		list = append(list, r)
	}
	if err := e.st.InsertRequests(context.Background(), list); err != nil {
		t.Fatal(err)
	}
	return start
}

type journalResp struct {
	Items      []store.Request `json:"items"`
	NextCursor string          `json:"next_cursor"`
}

func (e *env) journalAll(t *testing.T, tok, query string) []store.Request {
	t.Helper()
	var all []store.Request
	cursor := ""
	for {
		var page journalResp
		if code := e.get(t, tok, "/admin/api/journal?limit=50&"+query+"&cursor="+cursor, &page); code != 200 {
			t.Fatalf("журнал %s: %d", query, code)
		}
		all = append(all, page.Items...)
		if page.NextCursor == "" {
			return all
		}
		if len(page.Items) != 50 {
			t.Fatalf("неполная страница с продолжением: %d", len(page.Items))
		}
		cursor = page.NextCursor
	}
}

func TestJournalCursorAndFilters(t *testing.T) {
	e := setup(t)
	start := seed(t, e)
	tok := e.admin(t)
	all := e.journalAll(t, tok, "")
	if len(all) != 240 {
		t.Fatalf("записей %d", len(all))
	}
	seen := map[string]bool{}
	for i, r := range all {
		if seen[r.ID] || (i > 0 && all[i-1].Time.Before(r.Time)) {
			t.Fatalf("повтор или нарушение порядка на записи %d", i)
		}
		seen[r.ID] = true
	}
	ts := func(t time.Time) string { return url.QueryEscape(t.Format(time.RFC3339)) }
	for query, want := range map[string]int{
		"team=бета":                   120,
		"project=сайт":                120,
		"key_id=kb&decision=block":    40,
		"decision=mask":               40,
		"class=secret":                40,
		"class=personal&team=альфа":   40,
		"status=error":                80,
		"status=5xx":                  40,
		"status=403":                  40,
		"status=ok":                   160,
		"zone=external":               200,
		"model=ext-1&provider=openai": 240,
		"tag=env%3Dprod":              120,
		"tag=env%3Ddev":               0,
		"session=run-2":               20,
		"q=0007":                      1,
		"q=00":                        100,
		"from=" + ts(start.Add(time.Hour)) + "&to=" + ts(start.Add(2*time.Hour)): 6,
	} {
		if got := len(e.journalAll(t, tok, query)); got != want {
			t.Errorf("%s: записей %d, ожидалось %d", query, got, want)
		}
	}
	for _, bad := range []string{"cursor=мусор", "from=вчера", "status=abc", "tag=безравно",
		"from=" + ts(start.Add(time.Hour)) + "&to=" + ts(start)} {
		if code := e.get(t, tok, "/admin/api/journal?"+bad, nil); code != 400 {
			t.Errorf("%s: код %d", bad, code)
		}
	}
}

func TestSessionsAPI(t *testing.T) {
	e := setup(t)
	seed(t, e)
	tok := e.admin(t)
	var list struct {
		Items      []store.AgentSession `json:"items"`
		NextCursor string               `json:"next_cursor"`
	}
	e.get(t, tok, "/admin/api/sessions?limit=4", &list)
	if len(list.Items) != 4 || list.NextCursor == "" || list.Items[0].ID != "run-5" || list.Items[0].Steps != 20 {
		t.Fatalf("сеансы: %+v", list)
	}
	e.get(t, tok, "/admin/api/sessions?limit=4&cursor="+list.NextCursor, &list)
	if len(list.Items) != 2 || list.NextCursor != "" || list.Items[1].ID != "run-0" {
		t.Fatalf("вторая страница: %+v", list)
	}
	var s struct {
		ID     string            `json:"id"`
		WallMS int64             `json:"wall_ms"`
		Total  analytics.Metrics `json:"total"`
		Steps  []Step            `json:"steps"`
	}
	if code := e.get(t, tok, "/admin/api/sessions/run-1", &s); code != 200 {
		t.Fatal(code)
	}
	if len(s.Steps) != 20 || s.Total.Requests != 20 || s.WallMS <= 0 {
		t.Fatalf("сеанс: %d шагов, %+v", len(s.Steps), s.Total)
	}
	for i, st := range s.Steps {
		if i > 0 && (st.Time.Before(s.Steps[i-1].Time) || st.GapMS <= 0) {
			t.Fatalf("шаг %d: порядок или пауза %d", i, st.GapMS)
		}
	}
	if code := e.get(t, tok, "/admin/api/sessions/нет-такого", nil); code != 404 {
		t.Fatalf("несуществующий сеанс: %d", code)
	}
}

func TestAnalyticsSeries(t *testing.T) {
	e := setup(t)
	start := seed(t, e)
	tok := e.admin(t)
	period := "from=" + url.QueryEscape(start.Format(time.RFC3339)) + "&to=" + url.QueryEscape(start.Add(40*time.Hour).Format(time.RFC3339))
	var s analytics.Series
	if code := e.get(t, tok, "/admin/api/analytics/series?step=day&group=team&"+period, &s); code != 200 {
		t.Fatal(code)
	}
	m := s.Total
	if m.Requests != 240 || m.Blocked != 40 || m.Masked != 40 || m.Errors != 40 || m.Cost != 200 || m.TokensIn != 24000 ||
		m.Findings["secret"] != 40 || m.Findings["personal"] != 40 || m.WithFindings != 80 {
		t.Fatalf("итог: %+v", m)
	}
	if m.ErrorRate != 0.1667 || m.BlockedShare != 0.1667 || m.P50 < 250 || m.P50 > 400 || m.P99 < m.P95 || m.P95 < m.P50 || m.OverheadAvg != 10 {
		t.Fatalf("доли и задержки: %+v", m)
	}
	if len(s.Groups) != 2 || s.Groups[0].Requests != 120 || len(s.Buckets) < 2 || len(s.Points) != 2*len(s.Buckets) {
		t.Fatalf("разрез: групп %d, отрезков %d, точек %d", len(s.Groups), len(s.Buckets), len(s.Points))
	}

	// Сравнение: прошлый период той же длины.
	half := "from=" + url.QueryEscape(start.Add(20*time.Hour).Format(time.RFC3339)) + "&to=" + url.QueryEscape(start.Add(40*time.Hour).Format(time.RFC3339))
	e.get(t, tok, "/admin/api/analytics/series?step=hour&compare=1&group=decision&"+half, &s)
	if s.Previous == nil || s.Total.Requests != 120 || s.Previous.Total.Requests != 120 || len(s.Previous.Buckets) != len(s.Buckets) || len(s.Previous.Points) != 20 {
		t.Fatalf("сравнение: %+v", s.Previous)
	}
	e.get(t, tok, "/admin/api/analytics/series?group=tag:env&"+period, &s)
	if len(s.Groups) != 2 || s.Source != "journal" {
		t.Fatalf("разрез по метке: %+v", s.Groups)
	}
	e.get(t, tok, "/admin/api/analytics/series?group=key&top=1&order=cost&"+period, &s)
	if len(s.Groups) != 2 || s.Groups[1].Key != analytics.OtherGroup || s.Groups[0].Label == "" {
		t.Fatalf("первые по расходам: %+v", s.Groups)
	}
	for _, bad := range []string{"step=minute", "group=owner", "group=tag:", "from=2020-01-01T00:00:00Z&to=2025-01-01T00:00:00Z"} {
		if code := e.get(t, tok, "/admin/api/analytics/series?"+bad, nil); code != 400 {
			t.Errorf("%s: код %d", bad, code)
		}
	}
	var f store.Facets
	e.get(t, tok, "/admin/api/analytics/facets", &f)
	if len(f.Teams) != 2 || len(f.Keys) != 2 || len(f.TagKeys) != 1 {
		t.Fatalf("значения фильтров: %+v", f)
	}
}

func TestCSVExport(t *testing.T) {
	e := setup(t)
	seed(t, e)
	e.st.InsertRequests(context.Background(), []store.Request{{ID: "formula", Time: time.Now(), Team: "=cmd()", KeyName: "+1", Status: 200}})
	tok := e.admin(t)
	read := func(path string) [][]string {
		resp, body := e.do(t, "GET", path, tok, "")
		if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/csv") ||
			!strings.Contains(resp.Header.Get("Content-Disposition"), "attachment") || !strings.HasPrefix(body, "\xEF\xBB\xBF") {
			t.Fatalf("%s: %d %v", path, resp.StatusCode, resp.Header)
		}
		rows, err := csv.NewReader(strings.NewReader(body[3:])).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	rows := read("/admin/api/journal.csv")
	if len(rows) != 242 || rows[0][0] != "Время (UTC)" || rows[1][5] != "'=cmd()" || rows[1][3] != "'+1" {
		t.Fatalf("журнал: строк %d, первая %v", len(rows), rows[1])
	}
	if rows := read("/admin/api/journal.csv?team=бета&decision=block"); len(rows) != 41 || rows[1][12] != "block" || rows[1][14] != "secret" || rows[1][25] != "env=prod" {
		t.Fatalf("журнал с отбором: строк %d, %v", len(rows), rows[1])
	}
	rows = read("/admin/api/analytics/series.csv?step=day&group=team")
	if last := rows[len(rows)-1]; last[0] != "итого" || last[2] != "241" || len(rows) < 5 {
		t.Fatalf("агрегаты: %v", rows)
	}
	if rows := read("/admin/api/analytics/series.csv?group=model"); len(rows) != 4 || rows[1][0] != "весь период" {
		t.Fatalf("агрегаты без шага: %v", rows)
	}
}

// TestAnalyticsLeadScope проверяет, что руководитель команды и в новых
// разделах видит только свою команду, что бы ни передал в запросе.
func TestAnalyticsLeadScope(t *testing.T) {
	e := setup(t)
	seed(t, e)
	ctx := context.Background()
	e.st.CreateKey(ctx, store.Key{ID: "ka", Name: "ключ а", Team: "альфа", CreatedAt: time.Now()})
	e.st.CreateKey(ctx, store.Key{ID: "kb", Name: "ключ б", Team: "бета", CreatedAt: time.Now()})
	lead, admin := e.lead(t, "lead-a", "альфа"), e.admin(t)

	for _, q := range []string{"", "team=бета", "team=", "key_id=kb", "session=run-1", "tag=env%3Dprod"} {
		for _, r := range e.journalAll(t, lead, q) {
			if r.Team != "альфа" {
				t.Fatalf("журнал (%s): запись команды %s", q, r.Team)
			}
		}
	}
	if n := len(e.journalAll(t, lead, "team=бета")); n != 120 {
		t.Fatalf("своих записей %d", n)
	}
	var sessions struct{ Items []store.AgentSession }
	e.get(t, lead, "/admin/api/sessions?team=бета", &sessions)
	if len(sessions.Items) != 0 {
		t.Fatalf("видны сеансы чужой команды: %+v", sessions.Items)
	}
	if code := e.get(t, lead, "/admin/api/sessions/run-1", nil); code != 404 {
		t.Fatalf("сеанс чужой команды: %d", code)
	}
	var s analytics.Series
	for _, q := range []string{"group=team", "group=team&team=бета", "group=key", "group=tag:env", "step=day&compare=1"} {
		e.get(t, lead, "/admin/api/analytics/series?"+q, &s)
		if s.Total.Requests != 120 {
			t.Fatalf("агрегаты (%s): запросов %d", q, s.Total.Requests)
		}
		for _, g := range s.Groups {
			if g.Key == "бета" || g.Key == "kb" || g.Key == "prod" {
				t.Fatalf("агрегаты (%s): чужая группа %s", q, g.Key)
			}
		}
	}
	var f store.Facets
	e.get(t, lead, "/admin/api/analytics/facets", &f)
	if len(f.Teams) != 1 || f.Teams[0] != "альфа" || len(f.Keys) != 1 || len(f.TagKeys) != 0 {
		t.Fatalf("значения фильтров: %+v", f)
	}
	for _, path := range []string{"/admin/api/journal.csv?team=бета", "/admin/api/analytics/series.csv?group=team&team=бета", "/admin/api/analytics/series.csv?step=day&group=key"} {
		_, body := e.do(t, "GET", path, lead, "")
		if strings.Contains(body, "бета") || strings.Contains(body, "ключ б") || !strings.Contains(body, "альфа") && !strings.Contains(body, "ключ а") {
			t.Fatalf("%s: в выгрузке чужая команда", path)
		}
	}

	// Оповещения: правило руководителя привязывается к его команде.
	post := func(tok, body string) (int, string) {
		resp, out := e.do(t, "POST", "/admin/api/alerts/rules", tok, body)
		return resp.StatusCode, out
	}
	if code, body := post(lead, `{"name":"Чужой расход","kind":"spend","scope":"team","subject":"бета","period":"day","threshold":10}`); code != 403 {
		t.Fatalf("расход чужой команды: %d %s", code, body)
	}
	if code, _ := post(lead, `{"name":"Чужой ключ","kind":"spend","scope":"key","subject":"kb","period":"day","threshold":10}`); code != 403 {
		t.Fatalf("расход чужого ключа: %d", code)
	}
	if code, _ := post(lead, `{"name":"Всё","kind":"spend","scope":"global","period":"day","threshold":10}`); code != 403 {
		t.Fatalf("общий расход: %d", code)
	}
	code, body := post(lead, `{"name":"Ошибки","kind":"error_rate","threshold":5,"team":"бета"}`)
	var created struct{ Rule store.AlertRule }
	json.Unmarshal([]byte(body), &created)
	if code != 201 || created.Rule.Team != "альфа" {
		t.Fatalf("правило руководителя: %d %s", code, body)
	}
	if code, _ := post(lead, `{"name":"Свой ключ","kind":"spend","scope":"key","subject":"ka","period":"month","threshold":10}`); code != 201 {
		t.Fatalf("расход своего ключа: %d", code)
	}
	_, body = post(admin, `{"name":"Общее","kind":"block_spike","threshold":3}`)
	var common struct{ Rule store.AlertRule }
	json.Unmarshal([]byte(body), &common)
	var rulesList struct{ Rules []store.AlertRule }
	e.get(t, lead, "/admin/api/alerts/rules", &rulesList)
	if len(rulesList.Rules) != 2 {
		t.Fatalf("руководитель видит правил: %d", len(rulesList.Rules))
	}
	for _, m := range []string{"PATCH", "DELETE"} {
		if resp, _ := e.do(t, m, "/admin/api/alerts/rules/"+common.Rule.ID, lead, `{"threshold":1}`); resp.StatusCode != 404 {
			t.Fatalf("%s чужого правила: %d", m, resp.StatusCode)
		}
	}
	e.st.InsertAlertEvent(ctx, store.AlertEvent{ID: "e1", RuleID: "r", Team: "", FiredAt: time.Now(), DedupKey: "1", Message: "общее"})
	e.st.InsertAlertEvent(ctx, store.AlertEvent{ID: "e2", RuleID: "r", Team: "бета", FiredAt: time.Now(), DedupKey: "2", Message: "чужое"})
	e.st.InsertAlertEvent(ctx, store.AlertEvent{ID: "e3", RuleID: "r", Team: "альфа", FiredAt: time.Now(), DedupKey: "3", Message: "своё"})
	var hist struct{ Items []store.AlertEvent }
	e.get(t, lead, "/admin/api/alerts/events", &hist)
	if len(hist.Items) != 1 || hist.Items[0].ID != "e3" {
		t.Fatalf("история руководителя: %+v", hist.Items)
	}
	e.get(t, admin, "/admin/api/alerts/events", &hist)
	if len(hist.Items) != 3 {
		t.Fatalf("история администратора: %d", len(hist.Items))
	}
	// Наблюдатель правила читает, но не меняет.
	viewer := e.token(t, "viewer", store.RoleViewer)
	if code := e.get(t, viewer, "/admin/api/alerts/rules", nil); code != 200 {
		t.Fatalf("наблюдатель читает правила: %d", code)
	}
	if code, _ := post(viewer, `{"name":"x","kind":"block_spike","threshold":3}`); code != 403 {
		t.Fatalf("наблюдатель создаёт правило: %d", code)
	}
}

func TestAlertRulesAPI(t *testing.T) {
	hook := newUpstream(t, "hook")
	host := strings.TrimPrefix(hook.srv.URL, "http://")
	e := setup(t, func(g *Gateway) {
		g.Analytics = analytics.New(g.Store, g.Log, analytics.Config{WebhookHosts: []string{host}}, g.WebhookClient)
	})
	tok := e.admin(t)
	resp, body := e.do(t, "POST", "/admin/api/alerts/rules", tok, `{"name":"Расход","kind":"spend","scope":"global","period":"day","threshold":100,"webhook_url":"https://evil.example/x"}`)
	if resp.StatusCode != 400 || !strings.Contains(body, "webhook_not_allowed") {
		t.Fatalf("неразрешённый адрес: %d %s", resp.StatusCode, body)
	}
	resp, body = e.do(t, "POST", "/admin/api/alerts/rules", tok, `{"name":"Расход","kind":"spend","scope":"global","period":"day","threshold":100,"enabled":true,"webhook_url":"`+hook.srv.URL+`/h"}`)
	var created struct {
		Rule   ruleView `json:"rule"`
		Secret string   `json:"webhook_secret"`
	}
	json.Unmarshal([]byte(body), &created)
	if resp.StatusCode != 201 || !strings.HasPrefix(created.Secret, "whsec_") || !created.Rule.HasSecret || created.Rule.CreatedBy != "admin" {
		t.Fatalf("создание: %d %s", resp.StatusCode, body)
	}
	id := created.Rule.ID
	// Ключ подписи показывается один раз: ни список, ни изменение его не возвращают.
	_, list := e.do(t, "GET", "/admin/api/alerts/rules", tok, "")
	resp, patched := e.do(t, "PATCH", "/admin/api/alerts/rules/"+id, tok, `{"threshold":250,"enabled":false}`)
	if strings.Contains(list, created.Secret) || strings.Contains(patched, created.Secret) || !strings.Contains(list, `"webhooks_enabled":true`) {
		t.Fatalf("ключ подписи в ответе: %s %s", list, patched)
	}
	stored, _ := e.st.AlertRuleByID(context.Background(), id)
	if resp.StatusCode != 200 || stored.Threshold != 250 || stored.Enabled || stored.Name != "Расход" || stored.WebhookSecret != created.Secret || stored.CreatedBy != "admin" {
		t.Fatalf("изменение: %d %+v", resp.StatusCode, stored)
	}
	// Пробная доставка доходит до получателя.
	_, body = e.do(t, "POST", "/admin/api/alerts/rules/"+id+"/test", tok, "")
	if !strings.Contains(body, `"ok":true`) || !strings.Contains(hook.last.Load().(string), "Пробное оповещение") {
		t.Fatalf("пробная доставка: %s", body)
	}
	if resp, _ := e.do(t, "PATCH", "/admin/api/alerts/rules/"+id, tok, `{"threshold":-1}`); resp.StatusCode != 400 {
		t.Fatalf("неверный порог: %d", resp.StatusCode)
	}
	if resp, _ := e.do(t, "DELETE", "/admin/api/alerts/rules/"+id, tok, ""); resp.StatusCode != 204 {
		t.Fatalf("удаление: %d", resp.StatusCode)
	}
	if resp, _ := e.do(t, "DELETE", "/admin/api/alerts/rules/"+id, tok, ""); resp.StatusCode != 404 {
		t.Fatalf("повторное удаление: %d", resp.StatusCode)
	}
}
