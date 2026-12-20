// Package check — контур проверки запроса: применяет правила ко всем сообщениям
// и возвращает решение. Любой сбой трактуется как «чувствительно».
package check

import (
	"context"
	"crypto/sha256"
	"errors"
	"sort"
	"sync"
	"sync/atomic"

	"github.com/miroslavrov/uzel/internal/chat"
	"github.com/miroslavrov/uzel/internal/mask"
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
	// Detector — необязательный детектор внутренних документов.
	// Задаётся до начала работы и после этого не меняется.
	Detector Classifier
}

// Classifier отвечает, является ли текст внутренним документом.
type Classifier interface {
	Wants(text string) bool
	Internal(ctx context.Context, text string) (bool, error)
}

// RuleDetector — имя правила, под которым срабатывания детектора попадают в журнал.
const RuleDetector = "detector"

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
	// Детектор нужен, только если его срабатывание ужесточит решение.
	if c.Detector == nil || policy.Stricter(res.Action, st.policy.Actions[rules.ClassDocument]) == res.Action {
		return res
	}
	hits, err := c.detect(ctx, msgs)
	if err != nil {
		fail := st.policy.OnFailure()
		res.Action = policy.Stricter(res.Action, fail.Action)
		res.Reason = "check_error:detector"
		return res
	}
	if len(hits) > 0 {
		res.Decision = st.policy.Decide(append(findings, hits...))
	}
	return res
}

// detect показывает детектору достаточно длинные сообщения, по нескольку сразу.
func (c *Checker) detect(ctx context.Context, msgs []chat.Message) ([]policy.Finding, error) {
	var (
		mu    sync.Mutex
		wg    sync.WaitGroup
		hits  []policy.Finding
		first error
		slots = make(chan struct{}, 4)
	)
	for _, m := range msgs {
		// Описания инструментов — это схемы, а не документы.
		if m.Index == -2 || !c.Detector.Wants(m.Text) {
			continue
		}
		wg.Add(1)
		go func(m chat.Message) {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			defer func() {
				if r := recover(); r != nil {
					mu.Lock()
					first = errors.New("сбой детектора")
					mu.Unlock()
				}
			}()
			internal, err := c.Detector.Internal(ctx, m.Text)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if first == nil {
					first = err
				}
				return
			}
			if internal {
				hits = append(hits, policy.Finding{Finding: rules.Finding{Class: rules.ClassDocument, Rule: RuleDetector, End: len(m.Text)}, Message: m.Index})
			}
		}(m)
	}
	wg.Wait()
	sort.Slice(hits, func(i, j int) bool { return hits[i].Message < hits[j].Message })
	return hits, first
}

// Mask готовит запрос к отправке во внешнюю модель: заменяет метками значения
// классов, для которых политика требует маскирования. Возвращает false, если
// после замены в запросе всё ещё есть данные, которым наружу нельзя, — тогда
// запрос должен остаться в локальной зоне.
func (c *Checker) Mask(body map[string]any, findings []policy.Finding) (masked map[string]any, m *mask.Masker, ok bool) {
	st := c.st.Load()
	defer func() {
		if r := recover(); r != nil {
			masked, m, ok = nil, nil, false
		}
	}()
	for _, f := range findings {
		// Документ целиком меткой не заменить.
		if f.Rule == RuleDetector && st.policy.Actions[f.Class] != policy.External {
			return nil, nil, false
		}
	}
	m = mask.New(st.engine, func(cl rules.Class) bool { return st.policy.Actions[cl] == policy.Mask })
	masked = chat.Map(chat.Map(body, m.Text), m.Text)
	for _, msg := range chat.Extract(masked) {
		for _, f := range st.engine.Scan(msg.Text) {
			if st.policy.Actions[f.Class] != policy.External {
				return nil, nil, false
			}
		}
	}
	return masked, m, true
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
