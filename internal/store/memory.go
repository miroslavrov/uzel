package store

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/miroslavrov/uzel/internal/policy"
)

// Memory — хранилище в памяти.
type Memory struct {
	mu       sync.Mutex
	keys     map[string]Key
	requests []Request
	policies []PolicyVersion
}

// NewMemory создаёт пустое хранилище в памяти.
func NewMemory() *Memory { return &Memory{keys: map[string]Key{}} }

func (m *Memory) Close() {}

func (m *Memory) CreateKey(_ context.Context, k Key) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.keys[k.ID] = k
	return nil
}

func (m *Memory) KeyByHash(_ context.Context, hash string) (Key, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, k := range m.keys {
		if k.Hash == hash {
			return k, nil
		}
	}
	return Key{}, ErrNotFound
}

func (m *Memory) ListKeys(context.Context) ([]Key, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Key, 0, len(m.keys))
	for _, k := range m.keys {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (m *Memory) RevokeKey(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	k, ok := m.keys[id]
	if !ok {
		return ErrNotFound
	}
	if k.RevokedAt == nil {
		now := time.Now()
		k.RevokedAt = &now
		m.keys[id] = k
	}
	return nil
}

func (m *Memory) InsertRequest(_ context.Context, r Request) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.requests = append(m.requests, r)
	return nil
}

func (m *Memory) ListRequests(_ context.Context, f RequestFilter) ([]Request, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var out []Request
	for i := len(m.requests) - 1; i >= 0 && len(out) < limit; i-- {
		r := m.requests[i]
		if f.KeyID != "" && r.KeyID != f.KeyID {
			continue
		}
		if f.Decision != "" && r.Decision != f.Decision {
			continue
		}
		if !f.Before.IsZero() && !r.Time.Before(f.Before) {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

func (m *Memory) SavePolicy(_ context.Context, p policy.Policy, author string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p.Version = len(m.policies) + 1
	m.policies = append(m.policies, PolicyVersion{Policy: p, CreatedAt: time.Now(), Author: author})
	return p.Version, nil
}

func (m *Memory) LatestPolicy(context.Context) (PolicyVersion, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.policies) == 0 {
		return PolicyVersion{}, ErrNotFound
	}
	return m.policies[len(m.policies)-1], nil
}

func (m *Memory) ListPolicies(context.Context) ([]PolicyVersion, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]PolicyVersion, len(m.policies))
	for i, p := range m.policies {
		out[len(out)-1-i] = p
	}
	return out, nil
}
