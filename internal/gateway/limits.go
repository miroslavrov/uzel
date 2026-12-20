package gateway

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/miroslavrov/uzel/internal/store"
)

// budgetCache хранит перечень бюджетов недолго, чтобы не читать его из базы
// на каждый запрос. Расходы запоминает g.Spend.
type budgetCache struct {
	mu     sync.Mutex
	list   []store.Budget
	listAt time.Time
	ttl    time.Duration
}

// spendTTL — сколько помнится расход, посчитанный по журналу. Перечень
// бюджетов помнится столько же.
const spendTTL = 3 * time.Second

func newBudgetCache() *budgetCache { return &budgetCache{ttl: spendTTL} }

// reset заставляет перечитать перечень при следующем запросе.
func (c *budgetCache) reset() {
	c.mu.Lock()
	if !c.listAt.IsZero() {
		c.listAt = time.Unix(1, 0)
	}
	c.mu.Unlock()
}

// spendID — имя, под которым запоминается расход бюджета за текущий период.
func spendID(b store.Budget, now time.Time) string {
	return b.ID + ":" + strconv.FormatInt(b.PeriodStart(now).Unix(), 10)
}

func (g *Gateway) budgetList(ctx context.Context, now time.Time) ([]store.Budget, error) {
	c := g.budgets
	c.mu.Lock()
	fresh := now.Sub(c.listAt) < c.ttl
	known := !c.listAt.IsZero()
	list := c.list
	c.mu.Unlock()
	if fresh {
		return list, nil
	}
	fetched, err := g.Store.ListBudgets(ctx)
	if err != nil {
		if !known {
			return nil, err
		}
		// Хранилище недоступно: действует последний известный перечень.
		// Расходы при этом проверяются как обычно.
		g.Log.Warn("перечень бюджетов взят из памяти экземпляра", "err", err)
		return list, nil
	}
	list = fetched
	c.mu.Lock()
	c.list, c.listAt = list, now
	c.mu.Unlock()
	return list, nil
}

// budgetExceeded возвращает первый исчерпанный бюджет, действующий на ключ.
func (g *Gateway) budgetExceeded(ctx context.Context, k store.Key) (*store.Budget, error) {
	now := time.Now()
	list, err := g.budgetList(ctx, now)
	if err != nil {
		return nil, err
	}
	for i := range list {
		b := list[i]
		if !b.AppliesTo(k) {
			continue
		}
		id := spendID(b, now)
		v, ok := g.Spend.Get(ctx, id)
		if !ok {
			if v, err = g.Store.Spend(ctx, b.Scope, b.Subject, b.PeriodStart(now)); err != nil {
				return nil, err
			}
			g.Spend.Set(ctx, id, v)
		}
		if v >= b.Limit {
			return &b, nil
		}
	}
	return nil, nil
}

// addSpend прибавляет расход только что выполненного запроса к запомненным:
// так его сразу видят все экземпляры шлюза, не дожидаясь записи журнала в базу.
func (g *Gateway) addSpend(k store.Key, cost float64) {
	if cost == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	now := time.Now()
	g.budgets.mu.Lock()
	list := g.budgets.list
	g.budgets.mu.Unlock()
	for _, b := range list {
		if b.AppliesTo(k) {
			g.Spend.Add(ctx, spendID(b, now), cost)
		}
	}
}

// resetBudgets забывает перечень бюджетов и расходы после изменения бюджетов.
func (g *Gateway) resetBudgets(ctx context.Context) {
	g.budgets.reset()
	g.Spend.Reset(ctx)
}

var scopeNames = map[string]string{
	store.ScopeGlobal: "всей установки", store.ScopeKey: "ключа", store.ScopeOwner: "владельца",
	store.ScopeTeam: "команды", store.ScopeProject: "проекта",
}

func budgetMessage(b *store.Budget) string {
	period := "месяц"
	if b.Period == "day" {
		period = "сутки"
	}
	return fmt.Sprintf("исчерпан бюджет %s на %s (%.2f ₽); локальные модели остаются доступны", scopeNames[b.Scope], period, b.Limit)
}
