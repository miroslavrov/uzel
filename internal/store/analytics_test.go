package store

import (
	"context"
	"fmt"
	"math"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/miroslavrov/uzel/internal/policy"
	"github.com/miroslavrov/uzel/internal/rules"
)

func TestAnalyticsMemory(t *testing.T) { analytics(t, NewMemory()) }

func TestAnalyticsPostgres(t *testing.T) {
	url := os.Getenv("UZEL_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("UZEL_TEST_DATABASE_URL не задана")
	}
	ctx := context.Background()
	pg, err := OpenPostgres(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pg.Close()
	if _, err := pg.db.Exec(ctx, `truncate requests, request_rollup, rollup_state, alert_rules, alert_events`); err != nil {
		t.Fatal(err)
	}
	analytics(t, pg)
}

var fixtureStart = time.Date(2025, 3, 3, 0, 0, 0, 0, time.UTC) // понедельник

// fixture — три дня запросов с предсказуемым разнообразием полей.
func fixture() []Request {
	teams := []string{"core", "ml", "web"}
	modelsUsed := []string{"ext-1", "local-1", ""}
	decisions := []string{"external", "mask", "local", "block"}
	classes := []rules.Class{rules.ClassSecret, rules.ClassPersonal, rules.ClassInternal, rules.ClassDocument}
	var out []Request
	for i := 0; i < 600; i++ {
		r := Request{
			ID: fmt.Sprintf("%06x", i*7919%0xffffff), Time: fixtureStart.Add(time.Duration(i) * 7 * time.Minute),
			KeyID: fmt.Sprintf("k%d", i%4), KeyName: fmt.Sprintf("ключ %d", i%4), Team: teams[i%3], Project: fmt.Sprintf("p%d", i%2),
			API: "openai", ModelRequested: "ext-1", ModelUsed: modelsUsed[i%3], Decision: decisions[i%4], Status: 200,
			TokensIn: 100 + i%50, TokensOut: 20 + i%7, Cost: float64(i%13) * 0.25, DurationMS: 3 + (i*37)%9000,
		}
		switch r.ModelUsed {
		case "ext-1":
			r.Zone, r.Provider = "external", "openai"
		case "local-1":
			r.Zone, r.Provider, r.Fallback = "local", "ollama", i%5 == 0
		}
		if r.ModelUsed != "" {
			r.UpstreamMS = max(r.DurationMS-(i%40), 1)
			if r.Stream = i%2 == 0; r.Stream {
				r.TTFBMS = 1 + r.DurationMS/3
			}
		}
		if r.Decision == "block" {
			r.Status, r.Error, r.ModelUsed, r.Zone, r.UpstreamMS, r.TTFBMS = 403, "blocked_by_policy", "", "", 0, 0
		} else if i%17 == 0 {
			r.Status, r.Error = 502, "upstream_error"
		} else if i%19 == 0 {
			r.Status, r.Error = 429, "rate_limit_exceeded"
		} else if i%23 == 0 {
			r.Status, r.Error, r.BreakerOpen = 503, "circuit_open", true
		}
		if i%4 != 0 {
			for j := 0; j <= i%3; j++ {
				r.Findings = append(r.Findings, policy.Finding{Finding: rules.Finding{Class: classes[(i+j)%4], Rule: "r", Start: j, End: j + 1}})
			}
		}
		if i%5 < 2 {
			r.Session = fmt.Sprintf("s%d", i/20)
			r.Tags = map[string]string{"env": []string{"prod", "dev"}[i%2], "agent": "бот"}
		}
		out = append(out, r)
	}
	return out
}

func expect(list []Request, q AggQuery) map[string]Agg {
	out := map[string]Agg{}
	for _, r := range list {
		if !q.Match(r) {
			continue
		}
		g, _ := groupOf(r, q.Group)
		k := Bucket(r.Time, q.Step).Format(time.RFC3339) + "|" + g
		a := out[k]
		a.Observe(r)
		out[k] = a
	}
	return out
}

func rounded(a Agg) Agg {
	a.Cost = math.Round(a.Cost*1e6) / 1e6
	return a
}

func analytics(t *testing.T, s Store) {
	ctx := context.Background()
	list := fixture()
	if err := s.InsertRequests(ctx, list); err != nil {
		t.Fatal(err)
	}
	end := fixtureStart.Add(72 * time.Hour)
	if err := s.RefreshRollup(ctx, fixtureStart, end); err != nil {
		t.Fatal(err)
	}
	// Повторный пересчёт ничего не удваивает.
	if err := s.RefreshRollup(ctx, fixtureStart.Add(5*time.Hour), fixtureStart.Add(30*time.Hour)); err != nil {
		t.Fatal(err)
	}

	t.Run("агрегаты", func(t *testing.T) {
		period := Filter{From: fixtureStart, To: end}
		with := func(change func(*Filter)) Filter { f := period; change(&f); return f }
		queries := []AggQuery{
			{Filter: period},
			{Filter: period, Raw: true},
			{Filter: period, Step: StepHour},
			{Filter: period, Step: StepDay, Group: GroupTeam},
			{Filter: period, Step: StepWeek, Group: GroupModel},
			{Filter: period, Group: GroupKey},
			{Filter: period, Group: GroupProvider},
			{Filter: period, Group: GroupDecision},
			{Filter: period, Group: GroupZone},
			{Filter: period, Group: GroupProject, Raw: true},
			{Filter: period, Step: StepDay, Group: GroupTag + "env"},
			{Filter: with(func(f *Filter) { f.Team = "core" }), Step: StepDay, Group: GroupModel},
			{Filter: with(func(f *Filter) { f.Model = "ext-1"; f.Decision = "mask" }), Step: StepDay},
			{Filter: with(func(f *Filter) { f.KeyID = "k1"; f.Project = "p1"; f.Zone = "local"; f.Provider = "ollama" })},
			{Filter: with(func(f *Filter) { f.Class = "secret" }), Group: GroupTeam},
			{Filter: with(func(f *Filter) { f.Status = "5xx" }), Group: GroupModel},
			{Filter: with(func(f *Filter) { f.Tags = map[string]string{"env": "prod", "agent": "бот"} }), Step: StepDay},
			{Filter: Filter{From: fixtureStart.Add(90 * time.Minute), To: fixtureStart.Add(200 * time.Minute)}, Raw: true, Group: GroupDecision},
		}
		for i, q := range queries {
			want := expect(list, q)
			rows, err := s.Aggregate(ctx, q)
			if err != nil {
				t.Fatalf("запрос %d: %v", i, err)
			}
			if len(rows) != len(want) {
				t.Fatalf("запрос %d: строк %d, ожидалось %d", i, len(rows), len(want))
			}
			for _, r := range rows {
				k := r.Bucket.Format(time.RFC3339) + "|" + r.Group
				if !reflect.DeepEqual(rounded(r.Agg), rounded(want[k])) {
					t.Fatalf("запрос %d, строка %s:\nполучено  %+v\nожидалось %+v", i, k, r.Agg, want[k])
				}
				if q.Group == GroupKey && r.Label != "ключ "+r.Group[1:] {
					t.Fatalf("название ключа: %q", r.Label)
				}
			}
		}
		total, _ := s.Aggregate(ctx, AggQuery{Filter: period})
		if len(total) != 1 || total[0].Requests != 600 || total[0].Blocked != 150 || total[0].Streams == 0 || total[0].Upstreamed == 0 {
			t.Fatalf("итог: %+v", total)
		}
	})

	t.Run("журнал по курсору", func(t *testing.T) {
		filters := []Filter{
			{},
			{Team: "ml", Decision: "local"},
			{From: fixtureStart.Add(10 * time.Hour), To: fixtureStart.Add(40 * time.Hour), Model: "local-1"},
			{Class: "document", Status: "ok"},
			{Status: "error"}, {Status: "429"}, {Status: "4xx"},
			{Tags: map[string]string{"env": "dev"}},
			{Session: "s3"},
			{Query: "00"},
			{Zone: "external", Provider: "openai", Project: "p0", KeyID: "k2"},
			{Status: "мусор"},
		}
		for i, f := range filters {
			want := 0
			for _, r := range list {
				if f.Match(r) {
					want++
				}
			}
			seen := map[string]bool{}
			var cur Cursor
			var prev Request
			for {
				page, err := s.Journal(ctx, f, cur, 37)
				if err != nil {
					t.Fatalf("отбор %d: %v", i, err)
				}
				for _, r := range page {
					if seen[r.ID] {
						t.Fatalf("отбор %d: запись %s выдана дважды", i, r.ID)
					}
					seen[r.ID] = true
					if !f.Match(r) {
						t.Fatalf("отбор %d: лишняя запись %+v", i, r)
					}
					if prev.ID != "" && !before(prev.Time, prev.ID, r.Time, r.ID) {
						t.Fatalf("отбор %d: порядок нарушен", i)
					}
					prev = r
				}
				if len(page) < 37 {
					break
				}
				cur = Cursor{Time: prev.Time, ID: prev.ID}
			}
			if len(seen) != want {
				t.Fatalf("отбор %d: записей %d, ожидалось %d", i, len(seen), want)
			}
		}
		page, _ := s.Journal(ctx, Filter{Session: "s0"}, Cursor{}, 5)
		if len(page) == 0 || page[0].Tags["agent"] != "бот" || page[0].Session != "s0" || page[0].Provider == "" && page[0].ModelUsed != "" {
			t.Fatalf("поля записи потеряны: %+v", page)
		}
	})

	t.Run("записи с одним временем", func(t *testing.T) {
		at := fixtureStart.Add(-time.Hour)
		var same []Request
		for i := 0; i < 25; i++ {
			same = append(same, Request{ID: fmt.Sprintf("same%02d", i), Time: at, Team: "same", API: "openai", Status: 200})
		}
		if err := s.InsertRequests(ctx, same); err != nil {
			t.Fatal(err)
		}
		seen, cur := 0, Cursor{}
		for {
			page, err := s.Journal(ctx, Filter{Team: "same"}, cur, 10)
			if err != nil {
				t.Fatal(err)
			}
			seen += len(page)
			if len(page) < 10 {
				break
			}
			cur = Cursor{Time: page[9].Time, ID: page[9].ID}
		}
		if seen != 25 {
			t.Fatalf("записей с одним временем %d из 25", seen)
		}
	})

	t.Run("сеансы", func(t *testing.T) {
		var all []AgentSession
		var cur Cursor
		for {
			page, err := s.AgentSessions(ctx, Filter{From: fixtureStart}, cur, 7)
			if err != nil {
				t.Fatal(err)
			}
			all = append(all, page...)
			if len(page) < 7 {
				break
			}
			cur = Cursor{Time: page[6].Last, ID: page[6].ID}
		}
		if len(all) != 30 {
			t.Fatalf("сеансов %d, ожидалось 30", len(all))
		}
		for i, x := range all {
			if i > 0 && !before(all[i-1].Last, all[i-1].ID, x.Last, x.ID) {
				t.Fatal("порядок сеансов нарушен")
			}
			if x.Steps != 8 || len(x.Models) == 0 || x.Decision == "" || !x.Started.Before(x.Last) {
				t.Fatalf("сеанс: %+v", x)
			}
		}
		team, _ := s.AgentSessions(ctx, Filter{From: fixtureStart, Team: "core"}, Cursor{}, 100)
		for _, x := range team {
			if x.Team != "core" {
				t.Fatalf("сеанс чужой команды: %+v", x)
			}
		}
	})

	t.Run("значения фильтров", func(t *testing.T) {
		f, err := s.Facets(ctx, fixtureStart, "")
		if err != nil {
			t.Fatal(err)
		}
		if len(f.Teams) != 3 || len(f.Projects) != 2 || len(f.Keys) != 4 || len(f.Models) != 2 || len(f.Providers) != 2 || len(f.TagKeys) != 2 {
			t.Fatalf("значения: %+v", f)
		}
		f, _ = s.Facets(ctx, fixtureStart, "ml")
		if len(f.Teams) != 1 || f.Teams[0] != "ml" {
			t.Fatalf("значения команды: %+v", f)
		}
	})

	t.Run("ведущий экземпляр", func(t *testing.T) {
		a, ok, err := s.TryLead(ctx, "проверка")
		if err != nil || !ok {
			t.Fatalf("первый не стал ведущим: %v", err)
		}
		if _, ok, _ := s.TryLead(ctx, "проверка"); ok {
			t.Fatal("ведущих двое")
		}
		if other, ok, _ := s.TryLead(ctx, "другая работа"); !ok {
			t.Fatal("другая работа занята")
		} else {
			other.Release()
		}
		if !a.Alive(ctx) {
			t.Fatal("ведение потеряно")
		}
		a.Release()
		b, ok, _ := s.TryLead(ctx, "проверка")
		if !ok {
			t.Fatal("после освобождения ведущим стать нельзя")
		}
		b.Release()
	})

	t.Run("оповещения", func(t *testing.T) {
		now := time.Now().UTC().Truncate(time.Millisecond)
		rule := AlertRule{ID: NewID(), Name: "Расход", Kind: AlertSpend, Enabled: true, Team: "core", Scope: ScopeTeam, Subject: "core",
			Period: "day", Threshold: 100, WebhookURL: "http://hook.test/x", WebhookSecret: "ключ", CreatedAt: now, CreatedBy: "admin"}
		if err := s.CreateAlertRule(ctx, rule); err != nil {
			t.Fatal(err)
		}
		rule.Threshold, rule.Enabled = 250, false
		if err := s.UpdateAlertRule(ctx, rule); err != nil {
			t.Fatal(err)
		}
		got, err := s.AlertRuleByID(ctx, rule.ID)
		if got.CreatedAt.Equal(rule.CreatedAt) {
			got.CreatedAt = rule.CreatedAt
		}
		if err != nil || !reflect.DeepEqual(got, rule) {
			t.Fatalf("правило: %+v, %v", got, err)
		}
		if list, _ := s.ListAlertRules(ctx); len(list) != 1 {
			t.Fatalf("правил %d", len(list))
		}
		for i := 0; i < 5; i++ {
			e := AlertEvent{ID: fmt.Sprintf("e%d", i), RuleID: rule.ID, RuleName: rule.Name, Kind: rule.Kind, Team: []string{"core", "ml"}[i%2],
				FiredAt: now.Add(time.Duration(i) * time.Minute), Value: 300, Threshold: 250, Message: "м", DedupKey: fmt.Sprint("d", i), Delivery: DeliveryPending}
			if ok, err := s.InsertAlertEvent(ctx, e); err != nil || !ok {
				t.Fatal(ok, err)
			}
			e.ID = e.ID + "-повтор"
			if ok, _ := s.InsertAlertEvent(ctx, e); ok {
				t.Fatal("повторное срабатывание записано")
			}
		}
		page, _ := s.ListAlertEvents(ctx, "", "", Cursor{}, 3)
		if len(page) != 3 || page[0].ID != "e4" {
			t.Fatalf("история: %+v", page)
		}
		rest, _ := s.ListAlertEvents(ctx, "", rule.ID, Cursor{Time: page[2].FiredAt, ID: page[2].ID}, 3)
		if len(rest) != 2 || rest[1].ID != "e0" {
			t.Fatalf("вторая страница: %+v", rest)
		}
		if core, _ := s.ListAlertEvents(ctx, "core", "", Cursor{}, 10); len(core) != 3 {
			t.Fatalf("срабатываний команды %d", len(core))
		}
		pending, _ := s.PendingAlertEvents(ctx, now, 10)
		if len(pending) != 5 {
			t.Fatalf("к доставке %d", len(pending))
		}
		later := now.Add(time.Hour)
		pending[0].Attempts, pending[0].NextAttempt, pending[0].LastError = 1, &later, "сбой"
		pending[1].Delivery, pending[1].DeliveredAt = DeliveryDelivered, &now
		for _, e := range pending[:2] {
			if err := s.SaveDelivery(ctx, e); err != nil {
				t.Fatal(err)
			}
		}
		if pending, _ = s.PendingAlertEvents(ctx, now, 10); len(pending) != 3 {
			t.Fatalf("к доставке после попыток %d", len(pending))
		}
		if pending, _ = s.PendingAlertEvents(ctx, later, 10); len(pending) != 4 {
			t.Fatalf("к доставке через час %d", len(pending))
		}
		if err := s.DeleteAlertRule(ctx, rule.ID); err != nil {
			t.Fatal(err)
		}
		if err := s.DeleteAlertRule(ctx, rule.ID); err != ErrNotFound {
			t.Fatalf("повторное удаление: %v", err)
		}
	})
}

func TestQuantile(t *testing.T) {
	var h Hist
	for _, ms := range []int{1, 2, 3, 4, 120, 130, 140, 900, 5000, 200000} {
		h[HistBucket(ms)]++
	}
	if HistBucket(4) != 0 || HistBucket(5) != 1 || HistBucket(119999) != 19 || HistBucket(120000) != 20 {
		t.Fatal("границы корзин")
	}
	if p := h.Quantile(0.5); p < 100 || p > 150 {
		t.Fatalf("p50 = %v", p)
	}
	if p := h.Quantile(0.99); p < 120000 {
		t.Fatalf("p99 = %v", p)
	}
	if (Hist{}).Quantile(0.5) != 0 {
		t.Fatal("пустая гистограмма")
	}
}
