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
	budgets  []Budget
	accounts *memAccounts
	// Оповещения и ведение фоновых работ (analytics_memory.go).
	rules   []AlertRule
	alerts  []AlertEvent
	leads   map[string]bool
	cabinet *memCabinet
}

// NewMemory создаёт пустое хранилище в памяти.
func NewMemory() *Memory { return &Memory{keys: map[string]Key{}} }

func (m *Memory) Close() {}

func (m *Memory) Ping(context.Context) error { return nil }

func (m *Memory) InsertRequests(_ context.Context, batch []Request) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	seen := make(map[string]bool, len(m.requests))
	for _, r := range m.requests {
		seen[r.ID] = true
	}
	for _, r := range batch {
		if !seen[r.ID] {
			seen[r.ID] = true
			m.requests = append(m.requests, r)
		}
	}
	return nil
}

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
		if f.Team != "" && r.Team != f.Team {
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

func (m *Memory) CreateBudget(_ context.Context, b Budget) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.budgets = append(m.budgets, b)
	return nil
}

func (m *Memory) ListBudgets(context.Context) ([]Budget, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Budget{}, m.budgets...), nil
}

func (m *Memory) DeleteBudget(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, b := range m.budgets {
		if b.ID == id {
			m.budgets = append(m.budgets[:i], m.budgets[i+1:]...)
			return nil
		}
	}
	return ErrNotFound
}

func scopeValue(r Request, scope string) string {
	switch scope {
	case ScopeKey:
		return r.KeyID
	case ScopeOwner:
		return r.Owner
	case ScopeTeam:
		return r.Team
	case ScopeProject:
		return r.Project
	}
	return ""
}

func (m *Memory) Spend(_ context.Context, scope, subject string, from time.Time) (float64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var sum float64
	for _, r := range m.requests {
		if r.Time.Before(from) || (scope != ScopeGlobal && scopeValue(r, scope) != subject) {
			continue
		}
		sum += r.Cost
	}
	return sum, nil
}

func (m *Memory) Stats(_ context.Context, from, to time.Time, team string) (Stats, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := Stats{Decisions: map[string]int{}, Classes: map[string]int{}}
	days := map[string]*Day{}
	groups := map[string]map[string]*Group{"model": {}, "key": {}, "owner": {}, "team": {}, "project": {}}
	add := func(t *Totals, r Request) {
		t.Requests++
		t.TokensIn += r.TokensIn
		t.TokensOut += r.TokensOut
		t.Cost += r.Cost
	}
	for _, r := range m.requests {
		if r.Time.Before(from) || !r.Time.Before(to) || (team != "" && r.Team != team) {
			continue
		}
		add(&st.Total, r)
		if r.Decision != "" {
			st.Decisions[r.Decision]++
		}
		seen := map[string]bool{}
		for _, f := range r.Findings {
			if c := string(f.Class); !seen[c] {
				seen[c] = true
				st.Classes[c]++
			}
		}
		date := r.Time.UTC().Format("2006-01-02")
		d := days[date]
		if d == nil {
			d = &Day{Date: date}
			days[date] = d
		}
		add(&d.Totals, r)
		switch r.Decision {
		case "external":
			d.External++
		case "mask":
			d.Mask++
		case "local":
			d.Local++
		case "block":
			d.Block++
		}
		for dim, name := range map[string]string{"model": r.ModelUsed, "key": r.KeyName, "owner": r.Owner, "team": r.Team, "project": r.Project} {
			if name == "" {
				continue
			}
			g := groups[dim][name]
			if g == nil {
				g = &Group{Name: name}
				groups[dim][name] = g
			}
			add(&g.Totals, r)
		}
	}
	st.Days = []Day{}
	for _, d := range days {
		st.Days = append(st.Days, *d)
	}
	sort.Slice(st.Days, func(i, j int) bool { return st.Days[i].Date < st.Days[j].Date })
	flat := func(dim string) []Group {
		out := []Group{}
		for _, g := range groups[dim] {
			out = append(out, *g)
		}
		sortGroups(out)
		return out
	}
	st.Models, st.Keys, st.Owners, st.Teams, st.Projects = flat("model"), flat("key"), flat("owner"), flat("team"), flat("project")
	return st, nil
}

// sortGroups упорядочивает разрез: сначала по расходам, затем по числу запросов.
func sortGroups(g []Group) {
	sort.Slice(g, func(i, j int) bool {
		if g[i].Cost != g[j].Cost {
			return g[i].Cost > g[j].Cost
		}
		if g[i].Requests != g[j].Requests {
			return g[i].Requests > g[j].Requests
		}
		return g[i].Name < g[j].Name
	})
}
