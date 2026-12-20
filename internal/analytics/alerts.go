package analytics

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/miroslavrov/uzel/internal/store"
)

// Значения правил по умолчанию.
const (
	defaultWindowMin   = 15
	defaultMinRequests = 20
	defaultCooldownMin = 60
	// spikeFactor — во сколько раз блокировок в окне должно быть больше
	// среднего за предыдущие сутки, чтобы это считалось всплеском.
	spikeFactor = 2
)

// ValidateRule проверяет правило и подставляет значения по умолчанию.
func ValidateRule(r *store.AlertRule) error {
	r.Name = strings.TrimSpace(r.Name)
	if r.Name == "" || len([]rune(r.Name)) > 80 {
		return fmt.Errorf("название: от 1 до 80 знаков")
	}
	if r.Threshold <= 0 {
		return fmt.Errorf("порог должен быть больше нуля")
	}
	switch r.Kind {
	case store.AlertSpend:
		if r.Period != "day" && r.Period != "month" {
			return fmt.Errorf("период: day или month")
		}
		switch r.Scope {
		case store.ScopeGlobal:
			r.Subject = ""
		case store.ScopeKey, store.ScopeOwner, store.ScopeTeam, store.ScopeProject:
			if r.Subject == "" {
				return fmt.Errorf("укажите, чей расход отслеживать")
			}
		default:
			return fmt.Errorf("область расхода: global, team, project, key или owner")
		}
		r.Model, r.WindowMin, r.MinRequests, r.CooldownMin = "", 0, 0, 0
	case store.AlertBudget:
		if r.Threshold > 100 {
			return fmt.Errorf("доля бюджета: от 1 до 100 процентов")
		}
		r.Scope, r.Subject, r.Period, r.Model, r.WindowMin, r.MinRequests, r.CooldownMin = "", "", "", "", 0, 0, 0
	case store.AlertErrorRate, store.AlertBlockSpike:
		if r.Kind == store.AlertErrorRate && r.Threshold > 100 {
			return fmt.Errorf("доля ошибок: от 1 до 100 процентов")
		}
		if r.Kind == store.AlertBlockSpike {
			r.Model, r.MinRequests = "", 0
		} else if r.MinRequests <= 0 {
			r.MinRequests = defaultMinRequests
		}
		if r.WindowMin <= 0 {
			r.WindowMin = defaultWindowMin
		}
		if r.CooldownMin <= 0 {
			r.CooldownMin = defaultCooldownMin
		}
		if r.WindowMin > 24*60 || r.CooldownMin > 7*24*60 {
			return fmt.Errorf("окно — не больше суток, пауза — не больше недели")
		}
		r.Scope, r.Subject, r.Period = "", "", ""
	default:
		return fmt.Errorf("неизвестный вид правила %q", r.Kind)
	}
	return nil
}

// Evaluate оценивает включённые правила и записывает срабатывания.
// Сбой одного правила не мешает остальным.
func (e *Engine) Evaluate(ctx context.Context) error {
	rules, err := e.Store.ListAlertRules(ctx)
	if err != nil {
		return err
	}
	now := e.Now().UTC()
	var first error
	for _, r := range rules {
		if !r.Enabled {
			continue
		}
		events, err := e.evaluate(ctx, r, now)
		if err != nil {
			e.Log.Error("оповещения: правило не оценено", "rule", r.ID, "err", err)
			if first == nil {
				first = err
			}
			continue
		}
		for _, ev := range events {
			if err := e.fire(ctx, r, ev, now); err != nil && first == nil {
				first = err
			}
		}
	}
	return first
}

// fire записывает срабатывание. Повтор за тот же период хранилище отбрасывает.
func (e *Engine) fire(ctx context.Context, r store.AlertRule, ev store.AlertEvent, now time.Time) error {
	ev.ID, ev.RuleID, ev.RuleName, ev.Kind, ev.Team, ev.FiredAt = store.NewID(), r.ID, r.Name, r.Kind, r.Team, now
	ev.DedupKey = r.ID + "|" + ev.DedupKey
	ev.Delivery = store.DeliveryNone
	if r.WebhookURL != "" {
		ev.Delivery = store.DeliveryPending
	}
	created, err := e.Store.InsertAlertEvent(ctx, ev)
	if err != nil {
		return err
	}
	if created {
		e.Log.Info("оповещение", "rule", r.Name, "kind", r.Kind, "subject", ev.Subject, "value", ev.Value, "threshold", ev.Threshold)
	}
	return nil
}

func periodStart(period string, now time.Time) time.Time {
	return store.Budget{Period: period}.PeriodStart(now)
}

var periodNames = map[string]string{"day": "день", "month": "месяц"}

var scopeNames = map[string]string{
	store.ScopeGlobal: "всей установки", store.ScopeKey: "ключа", store.ScopeOwner: "владельца",
	store.ScopeTeam: "команды", store.ScopeProject: "проекта",
}

func rub(v float64) string { return strconv.FormatFloat(v, 'f', 2, 64) + " ₽" }

func pct(v float64) string { return strconv.FormatFloat(v, 'f', 1, 64) + " %" }

// evaluate возвращает срабатывания правила на момент now. У каждого задан
// DedupKey периода и текст, остальное заполняет fire.
func (e *Engine) evaluate(ctx context.Context, r store.AlertRule, now time.Time) ([]store.AlertEvent, error) {
	switch r.Kind {
	case store.AlertSpend:
		start := periodStart(r.Period, now)
		spent, err := e.Store.Spend(ctx, r.Scope, r.Subject, start)
		if err != nil || spent < r.Threshold {
			return nil, err
		}
		who := scopeNames[r.Scope]
		if r.Subject != "" {
			who += " " + r.Subject
		}
		return []store.AlertEvent{{
			Subject: strings.TrimSpace(r.Scope + " " + r.Subject), Value: spent, Threshold: r.Threshold, DedupKey: start.Format("2006-01-02"),
			Message: fmt.Sprintf("Расход %s за %s — %s при пороге %s", who, periodNames[r.Period], rub(spent), rub(r.Threshold)),
		}}, nil

	case store.AlertBudget:
		budgets, err := e.Store.ListBudgets(ctx)
		if err != nil {
			return nil, err
		}
		var out []store.AlertEvent
		for _, b := range budgets {
			// Правило команды следит только за бюджетом самой команды.
			if r.Team != "" && (b.Scope != store.ScopeTeam || b.Subject != r.Team) {
				continue
			}
			if b.Limit <= 0 {
				continue
			}
			start := b.PeriodStart(now)
			spent, err := e.Store.Spend(ctx, b.Scope, b.Subject, start)
			if err != nil {
				return nil, err
			}
			used := spent / b.Limit * 100
			if used < r.Threshold {
				continue
			}
			who := scopeNames[b.Scope]
			if b.Subject != "" {
				who += " " + b.Subject
			}
			out = append(out, store.AlertEvent{
				Subject: strings.TrimSpace(b.Scope + " " + b.Subject), Value: used, Threshold: r.Threshold, DedupKey: b.ID + "|" + start.Format("2006-01-02"),
				Message: fmt.Sprintf("Бюджет %s на %s израсходован на %s: %s из %s", who, periodNames[b.Period], pct(used), rub(spent), rub(b.Limit)),
			})
		}
		return out, nil

	case store.AlertErrorRate:
		window := time.Duration(r.WindowMin) * time.Minute
		rows, err := e.Store.Aggregate(ctx, store.AggQuery{Raw: true, Group: store.GroupModel,
			Filter: store.Filter{From: now.Add(-window), To: now, Team: r.Team, Model: r.Model}})
		if err != nil {
			return nil, err
		}
		var out []store.AlertEvent
		for _, row := range rows {
			if row.Requests < int64(r.MinRequests) {
				continue
			}
			rate := float64(row.Errors) / float64(row.Requests) * 100
			if rate < r.Threshold {
				continue
			}
			out = append(out, store.AlertEvent{
				Subject: row.Group, Value: rate, Threshold: r.Threshold, DedupKey: row.Group + "|" + slot(now, r.CooldownMin),
				Message: fmt.Sprintf("Модель %s: %s ошибок за %d мин (%d из %d запросов) при пороге %s",
					row.Group, pct(rate), r.WindowMin, row.Errors, row.Requests, pct(r.Threshold)),
			})
		}
		return out, nil

	case store.AlertBlockSpike:
		window := time.Duration(r.WindowMin) * time.Minute
		blocked := func(from, to time.Time) (float64, error) {
			rows, err := e.Store.Aggregate(ctx, store.AggQuery{Raw: true, Filter: store.Filter{From: from, To: to, Team: r.Team, Decision: "block"}})
			if err != nil || len(rows) == 0 {
				return 0, err
			}
			return float64(rows[0].Blocked), nil
		}
		current, err := blocked(now.Add(-window), now)
		if err != nil || current < r.Threshold {
			return nil, err
		}
		// Обычный уровень — среднее число блокировок за такое же окно в предыдущие сутки.
		day, err := blocked(now.Add(-window-24*time.Hour), now.Add(-window))
		if err != nil {
			return nil, err
		}
		usual := day * float64(window) / float64(24*time.Hour)
		if current < usual*spikeFactor {
			return nil, nil
		}
		return []store.AlertEvent{{
			Subject: r.Team, Value: current, Threshold: r.Threshold, DedupKey: slot(now, r.CooldownMin),
			Message: fmt.Sprintf("Всплеск блокировок: %.0f за %d мин при пороге %.0f (обычно %.1f за такое же время)", current, r.WindowMin, r.Threshold, usual),
		}}, nil
	}
	return nil, fmt.Errorf("неизвестный вид правила %q", r.Kind)
}

// slot — номер отрезка паузы: за один отрезок правило срабатывает один раз.
func slot(now time.Time, cooldownMin int) string {
	if cooldownMin <= 0 {
		cooldownMin = defaultCooldownMin
	}
	return strconv.FormatInt(now.Unix()/int64(cooldownMin*60), 10)
}
