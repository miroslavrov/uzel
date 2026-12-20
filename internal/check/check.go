// Package check — контур проверки запроса: применяет правила ко всем сообщениям
// и возвращает решение. Любой сбой трактуется как «чувствительно».
package check

import (
	"context"
	"crypto/sha256"
	"sync"
	"sync/atomic"

	"github.com/miroslavrov/uzel/internal/chat"
	"github.com/miroslavrov/uzel/internal/policy"
	"github.com/miroslavrov/uzel/internal/rules"
)

const cacheLimit = 20000

type state struct {
	policy policy.Policy
	engine *rules.Engine
	// Кеш результатов по хешу сообщения: длинная история диалога не проверяется заново.
	mu    sync.Mutex
	cache map[[32]byte][]rules.Finding
}

// Checker хранит действующую политику и проверяет запросы.
type Checker struct {
	st atomic.Pointer[state]
}

// New создаёт контур проверки с заданной политикой.
func New(p policy.Policy) (*Checker, error) {
	c := &Checker{}
	if err := c.SetPolicy(p); err != nil {
		return nil, err
	}
	return c, nil
}

// SetPolicy заменяет политику. Кеш сбрасывается, потому что зависит от словаря.
func (c *Checker) SetPolicy(p policy.Policy) error {
	if err := p.Normalize(); err != nil {
		return err
	}
	e, err := rules.New(p.Dictionary)
	if err != nil {
		return err
	}
	c.st.Store(&state{policy: p, engine: e, cache: map[[32]byte][]rules.Finding{}})
	return nil
}

// Policy возвращает действующую политику.
func (c *Checker) Policy() policy.Policy { return c.st.Load().policy }

// Result — решение вместе с версией политики, по которой оно принято.
type Result struct {
	policy.Decision
	PolicyVersion int
}

// Check проверяет все сообщения запроса. Паника или ошибка внутри проверки
// не приводит к пропуску запроса: возвращается решение для случая сбоя.
func (c *Checker) Check(ctx context.Context, msgs []chat.Message) (res Result) {
	st := c.st.Load()
	res.PolicyVersion = st.policy.Version
	defer func() {
		if r := recover(); r != nil {
			res.Decision = st.policy.OnFailure()
			res.Reason = "check_error:panic"
		}
	}()
	var findings []policy.Finding
	for _, m := range msgs {
		if ctx.Err() != nil {
			res.Decision = st.policy.OnFailure()
			return res
		}
		for _, f := range st.scan(m.Text) {
			findings = append(findings, policy.Finding{Finding: f, Message: m.Index})
		}
	}
	res.Decision = st.policy.Decide(findings)
	return res
}

func (s *state) scan(text string) []rules.Finding {
	key := sha256.Sum256([]byte(text))
	s.mu.Lock()
	fs, ok := s.cache[key]
	s.mu.Unlock()
	if ok {
		return fs
	}
	fs = s.engine.Scan(text)
	s.mu.Lock()
	if len(s.cache) >= cacheLimit {
		s.cache = map[[32]byte][]rules.Finding{}
	}
	s.cache[key] = fs
	s.mu.Unlock()
	return fs
}
