package gateway

import (
	"context"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/miroslavrov/uzel/internal/store"
)

// rateLimiter — предел запросов в минуту по ключам («ведро с жетонами»).
// Состояние хранится в памяти процесса: шлюз рассчитан на один экземпляр.
type rateLimiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	now     func() time.Time
}

type bucket struct {
	tokens float64
	last   time.Time
}

func newRateLimiter() *rateLimiter {
	return &rateLimiter{buckets: map[string]*bucket{}, now: time.Now}
}

// allow списывает один запрос. Если предел исчерпан, возвращает время до следующего.
func (l *rateLimiter) allow(keyID string, rpm int) (bool, time.Duration) {
	if rpm <= 0 {
		return true, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	rate := float64(rpm) / 60
	b := l.buckets[keyID]
	if b == nil {
		b = &bucket{tokens: float64(rpm), last: now}
		l.buckets[keyID] = b
	}
	b.tokens = math.Min(float64(rpm), b.tokens+now.Sub(b.last).Seconds()*rate)
	b.last = now
	if b.tokens < 1 {
		return false, time.Duration((1 - b.tokens) / rate * float64(time.Second))
	}
	b.tokens--
	return true, 0
}

// budgetCache хранит перечень бюджетов и расходы недолго, чтобы не считать
// суммы по журналу на каждый запрос.
type budgetCache struct {
	mu      sync.Mutex
	list    []store.Budget
	listAt  time.Time
	spend   map[string]spendEntry
	ttl     time.Duration
	listTTL time.Duration
}

type spendEntry struct {
	value float64
	at    time.Time
}

func newBudgetCache() *budgetCache {
	return &budgetCache{spend: map[string]spendEntry{}, ttl: 3 * time.Second, listTTL: 3 * time.Second}
}

func (c *budgetCache) reset() {
	c.mu.Lock()
	c.listAt = time.Time{}
	c.spend = map[string]spendEntry{}
	c.mu.Unlock()
}

// exceeded возвращает первый исчерпанный бюджет, действующий на ключ.
func (g *Gateway) budgetExceeded(ctx context.Context, k store.Key) (*store.Budget, error) {
	c := g.budgets
	now := time.Now()
	c.mu.Lock()
	fresh := now.Sub(c.listAt) < c.listTTL
	list := c.list
	c.mu.Unlock()
	if !fresh {
		var err error
		if list, err = g.Store.ListBudgets(ctx); err != nil {
			return nil, err
		}
		c.mu.Lock()
		c.list, c.listAt = list, now
		c.mu.Unlock()
	}
	for i := range list {
		b := list[i]
		if !b.AppliesTo(k) {
			continue
		}
		c.mu.Lock()
		e, ok := c.spend[b.ID]
		c.mu.Unlock()
		if !ok || now.Sub(e.at) >= c.ttl {
			v, err := g.Store.Spend(ctx, b.Scope, b.Subject, b.PeriodStart(now))
			if err != nil {
				return nil, err
			}
			e = spendEntry{value: v, at: now}
			c.mu.Lock()
			c.spend[b.ID] = e
			c.mu.Unlock()
		}
		if e.value >= b.Limit {
			return &b, nil
		}
	}
	return nil, nil
}

// addSpend учитывает расход только что выполненного запроса в кеше.
func (c *budgetCache) addSpend(k store.Key, cost float64) {
	if cost == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, b := range c.list {
		if e, ok := c.spend[b.ID]; ok && b.AppliesTo(k) {
			e.value += cost
			c.spend[b.ID] = e
		}
	}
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
