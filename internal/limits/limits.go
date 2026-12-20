// Package limits — общее состояние ограничений: предел запросов в минуту
// и накопленные расходы по бюджетам.
//
// Состояние хранится либо в памяти процесса (один экземпляр шлюза), либо
// в Redis (несколько экземпляров видят одни и те же счётчики).
package limits

import (
	"context"
	"math"
	"sync"
	"time"
)

// Limiter — предел запросов в минуту по ключам («ведро с жетонами»).
type Limiter interface {
	// Allow списывает один запрос. Если предел исчерпан, возвращает время до следующего.
	Allow(ctx context.Context, keyID string, rpm int) (ok bool, wait time.Duration)
}

// Spend — недолгая память о расходах по бюджетам, чтобы не считать суммы
// по журналу на каждый запрос.
type Spend interface {
	// Get возвращает запомненный расход.
	Get(ctx context.Context, id string) (value float64, ok bool)
	// Set запоминает расход, посчитанный по журналу.
	Set(ctx context.Context, id string, value float64)
	// Add прибавляет расход только что выполненного запроса к запомненному.
	// Если значение не запомнено, ничего не делает.
	Add(ctx context.Context, id string, delta float64)
	// Reset забывает всё.
	Reset(ctx context.Context)
}

// Memory — состояние в памяти процесса.
type Memory struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	spend   map[string]entry
	// TTL — сколько помнится расход.
	TTL time.Duration
	Now func() time.Time
}

type bucket struct {
	tokens float64
	last   time.Time
}

type entry struct {
	value float64
	at    time.Time
}

// NewMemory создаёт состояние в памяти.
func NewMemory(ttl time.Duration) *Memory {
	return &Memory{buckets: map[string]*bucket{}, spend: map[string]entry{}, TTL: ttl, Now: time.Now}
}

func (m *Memory) Allow(_ context.Context, keyID string, rpm int) (bool, time.Duration) {
	if rpm <= 0 {
		return true, 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.Now()
	rate := float64(rpm) / 60
	b := m.buckets[keyID]
	if b == nil {
		b = &bucket{tokens: float64(rpm), last: now}
		m.buckets[keyID] = b
	}
	b.tokens = math.Min(float64(rpm), b.tokens+now.Sub(b.last).Seconds()*rate)
	b.last = now
	if b.tokens < 1 {
		return false, time.Duration((1 - b.tokens) / rate * float64(time.Second))
	}
	b.tokens--
	return true, 0
}

func (m *Memory) Get(_ context.Context, id string) (float64, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.spend[id]
	if !ok || m.Now().Sub(e.at) >= m.TTL {
		return 0, false
	}
	return e.value, true
}

func (m *Memory) Set(_ context.Context, id string, value float64) {
	m.mu.Lock()
	m.spend[id] = entry{value: value, at: m.Now()}
	m.mu.Unlock()
}

func (m *Memory) Add(_ context.Context, id string, delta float64) {
	m.mu.Lock()
	if e, ok := m.spend[id]; ok {
		e.value += delta
		m.spend[id] = e
	}
	m.mu.Unlock()
}

func (m *Memory) Reset(context.Context) {
	m.mu.Lock()
	m.spend = map[string]entry{}
	m.mu.Unlock()
}
