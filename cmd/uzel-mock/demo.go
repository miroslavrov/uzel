package main

import (
	"context"
	"fmt"
	"log"
	"math"
	"math/rand"
	"time"

	"github.com/miroslavrov/uzel/internal/policy"
	"github.com/miroslavrov/uzel/internal/rules"
	"github.com/miroslavrov/uzel/internal/store"
)

// Демонстрационные данные: журнал за несколько недель, чтобы графики на
// стенде были наполнены. Содержания запросов в них нет, как и в настоящем
// журнале: создаются только служебные записи.

type demoKey struct {
	id, name, owner, team, project string
	// weight — доля запросов; agent — ключ агента, запросы идут сеансами.
	weight float64
	agent  bool
}

var demoKeys = []demoKey{
	{"demo-key-01", "IDE Анны", "a.smirnova", "платформа", "биллинг", 14, false},
	{"demo-key-02", "IDE Олега", "o.kuznetsov", "платформа", "биллинг", 10, false},
	{"demo-key-03", "Агент ревью", "ci-review", "платформа", "инфраструктура", 18, true},
	{"demo-key-04", "IDE Марии", "m.volkova", "мобильная", "приложение", 11, false},
	{"demo-key-05", "Агент тестов", "ci-tests", "мобильная", "приложение", 13, true},
	{"demo-key-06", "IDE Тимура", "t.aliev", "данные", "витрины", 8, false},
	{"demo-key-07", "Скрипт отчётов", "etl-bot", "данные", "витрины", 9, true},
	{"demo-key-08", "IDE Ирины", "i.belova", "поиск", "ранжирование", 7, false},
	{"demo-key-09", "Агент миграций", "migrator", "поиск", "индексация", 6, true},
	{"demo-key-10", "IDE Павла", "p.orlov", "поиск", "ранжирование", 4, false},
}

type demoModel struct {
	id, provider, zone string
	priceIn, priceOut  float64 // рублей за миллион токенов
	latency            float64 // типичная длительность ответа, мс
	weight             float64
}

var demoExternal = []demoModel{
	{"external-demo", "model-external", "external", 150, 600, 1400, 5},
	{"gpt-4o-mini", "openai", "external", 15, 60, 900, 4},
	{"claude-sonnet", "anthropic", "external", 300, 1500, 2600, 3},
	{"yandexgpt-pro", "yandex", "external", 120, 120, 1800, 2},
}

var demoLocal = []demoModel{
	{"local-demo", "model-local", "local", 0, 0, 2200, 3},
	{"qwen-coder-local", "ollama", "local", 0, 0, 3100, 2},
}

func pick[T any](rnd *rand.Rand, list []T, weight func(T) float64) T {
	total := 0.0
	for _, x := range list {
		total += weight(x)
	}
	v := rnd.Float64() * total
	for _, x := range list {
		if v -= weight(x); v < 0 {
			return x
		}
	}
	return list[len(list)-1]
}

// hourLoad — относительная нагрузка по часам суток (UTC): рабочий день в Москве.
var hourLoad = [24]float64{0.05, 0.04, 0.04, 0.06, 0.12, 0.35, 0.75, 1, 1.05, 0.9, 0.7, 0.95, 1.1, 1, 0.8, 0.55, 0.35, 0.25, 0.18, 0.12, 0.1, 0.08, 0.06, 0.05}

var demoTasks = []string{"рефакторинг", "ревью", "тесты", "документация", "отладка", "миграция"}

// runDemo наполняет базу. Повторный запуск ничего не добавляет.
func runDemo(ctx context.Context, url string, days int, perDay int) error {
	st, err := store.OpenPostgres(ctx, url)
	if err != nil {
		return err
	}
	defer st.Close()
	keys, err := st.ListKeys(ctx)
	if err != nil {
		return err
	}
	for _, k := range keys {
		if k.ID == demoKeys[0].id {
			log.Print("демонстрационные данные уже есть, повторно не создаются")
			return nil
		}
	}
	now := time.Now().UTC()
	start := now.AddDate(0, 0, -days).Truncate(24 * time.Hour)
	rnd := rand.New(rand.NewSource(20250601))

	for _, k := range demoKeys {
		secret, prefix := store.NewSecret()
		if err := st.CreateKey(ctx, store.Key{ID: k.id, Name: k.name, Owner: k.owner, Team: k.team, Project: k.project,
			Prefix: prefix, Hash: store.HashSecret(secret), CreatedAt: start}); err != nil {
			return err
		}
	}

	// Происшествия, которые должны быть видны на графиках.
	outageDay := start.AddDate(0, 0, days-9)  // сбой внешней модели
	leakDay := start.AddDate(0, 0, days-4)    // всплеск блокировок: утечка ключа в репозитории
	spendFrom := start.AddDate(0, 0, days-16) // агент ревью начал тратить втрое больше
	outage := func(t time.Time) bool {
		return t.After(outageDay.Add(9*time.Hour)) && t.Before(outageDay.Add(12*time.Hour))
	}
	leak := func(t time.Time) bool { return t.After(leakDay.Add(7*time.Hour)) && t.Before(leakDay.Add(9*time.Hour)) }

	var batch []store.Request
	total := 0
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		err := st.InsertRequests(ctx, batch)
		total += len(batch)
		batch = batch[:0]
		return err
	}
	seq := 0
	emit := func(t time.Time, k demoKey, session string, tags map[string]string) {
		seq++
		r := store.Request{ID: fmt.Sprintf("d%07d%s", seq, store.NewID()[:12]), Time: t, KeyID: k.id, KeyName: k.name, Owner: k.owner,
			Team: k.team, Project: k.project, API: "openai", PolicyVersion: 1, Session: session, Tags: tags, Stream: rnd.Float64() < 0.6}
		if rnd.Float64() < 0.15 {
			r.API = "anthropic"
		}
		ext := pick(rnd, demoExternal, func(m demoModel) float64 { return m.weight })
		used := ext
		r.ModelRequested = ext.id

		// Решение шлюза.
		p := rnd.Float64()
		blockShare := 0.025
		if leak(t) && k.team == "мобильная" {
			blockShare = 0.6
		}
		finding := func(c rules.Class, rule string, n int) {
			for i := 0; i < n; i++ {
				r.Findings = append(r.Findings, policy.Finding{Finding: rules.Finding{Class: c, Rule: rule, Start: i * 40, End: i*40 + 20}})
			}
		}
		switch {
		case p < blockShare:
			r.Decision, r.Reason = "block", "найден секрет: передача запрещена"
			finding(rules.ClassSecret, []string{"aws_key", "private_key", "token"}[rnd.Intn(3)], 1+rnd.Intn(2))
		case p < blockShare+0.14:
			r.Decision, r.Reason = "mask", "персональные данные заменены метками"
			finding(rules.ClassPersonal, []string{"email", "phone", "passport"}[rnd.Intn(3)], 1+rnd.Intn(4))
		case p < blockShare+0.14+0.17:
			r.Decision, r.Reason = "local", "внутренние сведения: только локальная модель"
			if rnd.Float64() < 0.65 {
				finding(rules.ClassInternal, []string{"domain", "repo", "codename", "subnet"}[rnd.Intn(4)], 1+rnd.Intn(3))
			} else {
				finding(rules.ClassDocument, "detector", 1)
			}
			used = pick(rnd, demoLocal, func(m demoModel) float64 { return m.weight })
		default:
			r.Decision, r.Reason = "external", "находок нет"
		}

		overhead := 3 + rnd.Intn(18)
		if len(r.Findings) > 0 {
			overhead += 10 + rnd.Intn(60)
		}
		if r.Decision == "block" {
			r.Status, r.Error, r.DurationMS = 403, "blocked_by_policy", overhead
			batch = append(batch, r)
			return
		}
		if rnd.Float64() < 0.006 {
			r.Status, r.Error, r.DurationMS = 429, []string{"rate_limit_exceeded", "budget_exceeded"}[rnd.Intn(2)], overhead
			batch = append(batch, r)
			return
		}
		// Сбой внешней модели: переход на резервную или ошибка.
		failShare := 0.012
		if outage(t) && used.zone == "external" && (used.id == "claude-sonnet" || used.id == "external-demo") {
			failShare = 0.75
		}
		if used.zone == "external" && rnd.Float64() < failShare {
			switch q := rnd.Float64(); {
			case q < 0.55:
				used = demoLocal[0]
				r.Fallback = true
				r.BreakerOpen = failShare > 0.5 && rnd.Float64() < 0.7
			case q < 0.8 && failShare > 0.5:
				r.Status, r.Error, r.BreakerOpen, r.DurationMS = 503, "circuit_open", true, overhead
				r.Provider = used.provider
				batch = append(batch, r)
				return
			default:
				r.ModelUsed, r.Zone, r.Provider = used.id, used.zone, used.provider
				r.Status, r.Error = 502, "upstream_error"
				r.UpstreamMS = 200 + rnd.Intn(4000)
				r.DurationMS = r.UpstreamMS + overhead
				batch = append(batch, r)
				return
			}
		}
		r.ModelUsed, r.Zone, r.Provider, r.Status = used.id, used.zone, used.provider, 200
		r.TokensIn = int(math.Exp(rnd.NormFloat64()*0.9+7.2)) + 40
		r.TokensOut = int(math.Exp(rnd.NormFloat64()*0.8+5.6)) + 10
		if k.id == "demo-key-03" && t.After(spendFrom) {
			r.TokensIn *= 3
		}
		r.Cost = (float64(r.TokensIn)*used.priceIn + float64(r.TokensOut)*used.priceOut) / 1e6
		// Длительность растёт с числом выходных токенов; хвост распределения тяжёлый.
		r.UpstreamMS = int(used.latency*math.Exp(rnd.NormFloat64()*0.55)*(0.6+float64(r.TokensOut)/700)) + 80
		r.DurationMS = r.UpstreamMS + overhead
		if r.Stream {
			r.TTFBMS = overhead + int(float64(r.UpstreamMS)*(0.08+rnd.Float64()*0.15)) + 30
		}
		batch = append(batch, r)
	}

	for d := 0; d <= days; d++ {
		day := start.AddDate(0, 0, d)
		// Рост использования за период, спад в выходные, случайные колебания.
		level := (0.55 + 0.45*float64(d)/float64(days)) * (0.85 + rnd.Float64()*0.3)
		if wd := day.Weekday(); wd == time.Saturday || wd == time.Sunday {
			level *= 0.22
		}
		for h := 0; h < 24; h++ {
			hour := day.Add(time.Duration(h) * time.Hour)
			if hour.After(now) {
				break
			}
			n := int(float64(perDay) * level * hourLoad[h] / 9.6 * (0.8 + rnd.Float64()*0.4))
			if leak(hour.Add(30 * time.Minute)) {
				n += perDay / 12
			}
			for n > 0 {
				k := pick(rnd, demoKeys, func(k demoKey) float64 { return k.weight })
				if leak(hour.Add(30*time.Minute)) && rnd.Float64() < 0.5 {
					k = demoKeys[4]
				}
				t := hour.Add(time.Duration(rnd.Int63n(int64(time.Hour))))
				if !k.agent {
					if t.Before(now) {
						emit(t, k, "", nil)
					}
					n--
					continue
				}
				// Агент: сеанс из нескольких шагов подряд с общими метками.
				steps := 3 + rnd.Intn(12)
				session := fmt.Sprintf("%s-%s-%04d", k.owner, day.Format("0102"), rnd.Intn(10000))
				tags := map[string]string{"task": demoTasks[rnd.Intn(len(demoTasks))], "env": []string{"ci", "ci", "dev", "prod"}[rnd.Intn(4)]}
				if rnd.Float64() < 0.5 {
					tags["branch"] = []string{"main", "release", "feature"}[rnd.Intn(3)]
				}
				for s := 0; s < steps && t.Before(now); s++ {
					emit(t, k, session, tags)
					t = t.Add(time.Duration(2+rnd.Intn(25)) * time.Second)
				}
				n -= steps
			}
		}
		if len(batch) >= 2000 {
			if err := flush(); err != nil {
				return err
			}
		}
	}
	if err := flush(); err != nil {
		return err
	}
	// Свёртку шлюз ведёт только за последние часы, поэтому за прошлое она строится здесь.
	if err := st.RefreshRollup(ctx, start, now.Add(time.Hour)); err != nil {
		return err
	}

	for i, b := range []store.Budget{
		{Scope: store.ScopeGlobal, Period: "month", Limit: 60000},
		{Scope: store.ScopeTeam, Subject: "платформа", Period: "month", Limit: 9000},
		{Scope: store.ScopeTeam, Subject: "мобильная", Period: "month", Limit: 9000},
		{Scope: store.ScopeTeam, Subject: "данные", Period: "month", Limit: 6000},
		{Scope: store.ScopeKey, Subject: "demo-key-03", Period: "day", Limit: 400},
	} {
		b.ID, b.CreatedAt = fmt.Sprintf("demo-budget-%d", i+1), start
		if err := st.CreateBudget(ctx, b); err != nil {
			return err
		}
	}

	type fired struct {
		at      time.Time
		subject string
		value   float64
		message string
	}
	for i, x := range []struct {
		rule  store.AlertRule
		fired []fired
	}{
		{store.AlertRule{Name: "Расход за день выше 1 500 ₽", Kind: store.AlertSpend, Scope: store.ScopeGlobal, Period: "day", Threshold: 1500}, []fired{
			{spendFrom.AddDate(0, 0, 2).Add(13 * time.Hour), "global", 1512.4, "Расход всей установки за день — 1512.40 ₽ при пороге 1500.00 ₽"},
			{spendFrom.AddDate(0, 0, 7).Add(12 * time.Hour), "global", 1506.9, "Расход всей установки за день — 1506.90 ₽ при пороге 1500.00 ₽"},
		}},
		{store.AlertRule{Name: "Бюджет израсходован на 80 %", Kind: store.AlertBudget, Threshold: 80}, []fired{
			{now.Add(-50 * time.Hour), "team платформа", 81.3, "Бюджет команды платформа на месяц израсходован на 81.3 %: 7317.00 ₽ из 9000.00 ₽"},
		}},
		{store.AlertRule{Name: "Доля ошибок модели выше 10 %", Kind: store.AlertErrorRate, Threshold: 10, WindowMin: 15, MinRequests: 20, CooldownMin: 60}, []fired{
			{outageDay.Add(9*time.Hour + 20*time.Minute), "claude-sonnet", 41.7, "Модель claude-sonnet: 41.7 % ошибок за 15 мин (20 из 48 запросов) при пороге 10.0 %"},
			{outageDay.Add(9*time.Hour + 22*time.Minute), "external-demo", 38.2, "Модель external-demo: 38.2 % ошибок за 15 мин (26 из 68 запросов) при пороге 10.0 %"},
			{outageDay.Add(10*time.Hour + 25*time.Minute), "claude-sonnet", 36.4, "Модель claude-sonnet: 36.4 % ошибок за 15 мин (16 из 44 запросов) при пороге 10.0 %"},
		}},
		{store.AlertRule{Name: "Всплеск блокировок", Kind: store.AlertBlockSpike, Threshold: 30, WindowMin: 15, CooldownMin: 60}, []fired{
			{leakDay.Add(7*time.Hour + 18*time.Minute), "", 64, "Всплеск блокировок: 64 за 15 мин при пороге 30 (обычно 1.9 за такое же время)"},
			{leakDay.Add(8*time.Hour + 21*time.Minute), "", 71, "Всплеск блокировок: 71 за 15 мин при пороге 30 (обычно 4.3 за такое же время)"},
		}},
		{store.AlertRule{Name: "Мобильная: расход за месяц выше 5 000 ₽", Kind: store.AlertSpend, Team: "мобильная", Scope: store.ScopeTeam, Subject: "мобильная", Period: "month", Threshold: 5000}, nil},
	} {
		r := x.rule
		r.ID, r.Enabled, r.CreatedAt, r.CreatedBy = fmt.Sprintf("demo-rule-%d", i+1), true, start, "admin"
		if err := st.CreateAlertRule(ctx, r); err != nil {
			return err
		}
		for j, f := range x.fired {
			if f.at.After(now) || f.at.Before(start) {
				continue
			}
			ev := store.AlertEvent{ID: fmt.Sprintf("demo-event-%d-%d", i+1, j+1), RuleID: r.ID, RuleName: r.Name, Kind: r.Kind, Team: r.Team,
				FiredAt: f.at, Subject: f.subject, Value: f.value, Threshold: r.Threshold, Message: f.message,
				DedupKey: fmt.Sprintf("demo|%d|%d", i, j), Delivery: store.DeliveryNone}
			if _, err := st.InsertAlertEvent(ctx, ev); err != nil {
				return err
			}
		}
	}
	log.Printf("демонстрационные данные созданы: %d запросов за %d дней, %d ключей", total, days, len(demoKeys))
	return nil
}
