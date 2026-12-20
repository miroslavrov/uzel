// Package breaker — предохранитель (circuit breaker) для обращений к модели.
//
// Пока модель отвечает, предохранитель замкнут и пропускает запросы. После
// нескольких сбоев подряд он размыкается: запросы к модели не отправляются,
// шлюз сразу переходит к резервной. Спустя паузу пропускается один пробный
// запрос: его успех замыкает предохранитель, сбой размыкает снова.
package breaker

import (
	"sync"
	"time"
)

// State — состояние предохранителя.
type State int

const (
	Closed State = iota
	Open
	HalfOpen
)

func (s State) String() string {
	switch s {
	case Open:
		return "open"
	case HalfOpen:
		return "half_open"
	}
	return "closed"
}

// Config — настройки предохранителя.
type Config struct {
	// Failures — число сбоев подряд, после которого предохранитель размыкается.
	Failures int
	// OpenFor — пауза до пробного запроса.
	OpenFor time.Duration
}

// Breaker — предохранитель одной модели.
type Breaker struct {
	cfg      Config
	now      func() time.Time
	onChange func(State)

	mu       sync.Mutex
	state    State
	failures int
	openedAt time.Time
	probing  bool
}

// New создаёт замкнутый предохранитель. onChange вызывается при смене состояния.
func New(cfg Config, onChange func(State)) *Breaker {
	if cfg.Failures <= 0 {
		cfg.Failures = 5
	}
	if cfg.OpenFor <= 0 {
		cfg.OpenFor = 30 * time.Second
	}
	return &Breaker{cfg: cfg, now: time.Now, onChange: onChange}
}

func (b *Breaker) set(s State) {
	if b.state == s {
		return
	}
	b.state = s
	if b.onChange != nil {
		b.onChange(s)
	}
}

// State возвращает состояние, не занимая пробный запрос.
func (b *Breaker) State() State {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.state == Open && b.now().Sub(b.openedAt) >= b.cfg.OpenFor {
		return HalfOpen
	}
	return b.state
}

// Allow сообщает, можно ли отправить запрос. Каждый разрешённый запрос
// должен завершиться вызовом Success, Failure или Cancel.
func (b *Breaker) Allow() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch b.state {
	case Closed:
		return true
	case Open:
		if b.now().Sub(b.openedAt) < b.cfg.OpenFor {
			return false
		}
		b.set(HalfOpen)
		b.probing = true
		return true
	default:
		if b.probing {
			return false
		}
		b.probing = true
		return true
	}
}

// Success отмечает успешный ответ модели.
func (b *Breaker) Success() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.failures, b.probing = 0, false
	b.set(Closed)
}

// Failure отмечает сбой модели.
func (b *Breaker) Failure() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.failures++
	if b.state == HalfOpen || b.failures >= b.cfg.Failures {
		b.openedAt, b.probing = b.now(), false
		b.set(Open)
	}
}

// Cancel отмечает запрос, по которому о модели ничего нельзя сказать
// (например, клиент разорвал соединение).
func (b *Breaker) Cancel() {
	b.mu.Lock()
	b.probing = false
	b.mu.Unlock()
}

// Set — предохранители по идентификаторам моделей.
type Set struct {
	cfg      Config
	onChange func(model string, s State)
	mu       sync.Mutex
	m        map[string]*Breaker
}

// NewSet создаёт набор предохранителей с общими настройками.
func NewSet(cfg Config, onChange func(model string, s State)) *Set {
	return &Set{cfg: cfg, onChange: onChange, m: map[string]*Breaker{}}
}

// Configure меняет настройки всех предохранителей, не сбрасывая их состояние.
func (s *Set) Configure(cfg Config) {
	if cfg.Failures <= 0 {
		cfg.Failures = 5
	}
	if cfg.OpenFor <= 0 {
		cfg.OpenFor = 30 * time.Second
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg = cfg
	for _, b := range s.m {
		b.mu.Lock()
		b.cfg = cfg
		b.mu.Unlock()
	}
}

// For возвращает предохранитель модели.
func (s *Set) For(model string) *Breaker {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.m[model]
	if b == nil {
		b = New(s.cfg, func(st State) {
			if s.onChange != nil {
				s.onChange(model, st)
			}
		})
		s.m[model] = b
	}
	return b
}
