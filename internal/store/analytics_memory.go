package store

import (
	"context"
	"sort"
	"time"
)

// Аналитика хранилища в памяти считается прямо по журналу: свёртка не нужна.

func (m *Memory) sorted(f Filter) []Request {
	m.mu.Lock()
	var out []Request
	for _, r := range m.requests {
		if f.Match(r) {
			out = append(out, r)
		}
	}
	m.mu.Unlock()
	sort.SliceStable(out, func(i, j int) bool { return before(out[i].Time, out[i].ID, out[j].Time, out[j].ID) })
	return out
}

// before сообщает, идёт ли пара (t1, id1) раньше в выдаче по убыванию.
func before(t1 time.Time, id1 string, t2 time.Time, id2 string) bool {
	if !t1.Equal(t2) {
		return t1.After(t2)
	}
	return id1 > id2
}

func (m *Memory) Journal(_ context.Context, f Filter, after Cursor, limit int) ([]Request, error) {
	limit = pageLimit(limit, 100, 1000)
	out := []Request{}
	for _, r := range m.sorted(f) {
		if after.ID != "" && !before(after.Time, after.ID, r.Time, r.ID) {
			continue
		}
		if out = append(out, r); len(out) == limit {
			break
		}
	}
	return out, nil
}

func (m *Memory) Aggregate(_ context.Context, q AggQuery) ([]AggRow, error) {
	type key struct {
		bucket time.Time
		group  string
	}
	rows := map[key]*AggRow{}
	m.mu.Lock()
	for _, r := range m.requests {
		if !q.Match(r) {
			continue
		}
		group, label := groupOf(r, q.Group)
		k := key{Bucket(r.Time, q.Step), group}
		row := rows[k]
		if row == nil {
			row = &AggRow{Bucket: k.bucket, Group: group}
			rows[k] = row
		}
		if label > row.Label {
			row.Label = label
		}
		row.Observe(r)
	}
	m.mu.Unlock()
	out := make([]AggRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Bucket.Equal(out[j].Bucket) {
			return out[i].Bucket.Before(out[j].Bucket)
		}
		return out[i].Group < out[j].Group
	})
	return out, nil
}

func (m *Memory) AgentSessions(_ context.Context, f Filter, after Cursor, limit int) ([]AgentSession, error) {
	limit = pageLimit(limit, 50, 200)
	byID := map[string]*AgentSession{}
	models := map[string]map[string]bool{}
	rank := map[string]int{}
	list := m.sorted(f)
	for i := len(list) - 1; i >= 0; i-- {
		r := list[i]
		if r.Session == "" {
			continue
		}
		s := byID[r.Session]
		if s == nil {
			s = &AgentSession{ID: r.Session, Started: r.Time}
			byID[r.Session] = s
			models[r.Session] = map[string]bool{}
		}
		s.Last = r.Time
		s.Steps++
		if r.Status >= 400 {
			s.Errors++
		}
		s.TokensIn += int64(r.TokensIn)
		s.TokensOut += int64(r.TokensOut)
		s.Cost += r.Cost
		s.DurationMS += int64(r.DurationMS)
		s.KeyName, s.Team, s.Project = max(s.KeyName, r.KeyName), max(s.Team, r.Team), max(s.Project, r.Project)
		models[r.Session][RequestModel(r)] = true
		rank[r.Session] = max(rank[r.Session], decisionRank[r.Decision])
	}
	out := []AgentSession{}
	for id, s := range byID {
		if after.ID != "" && !before(after.Time, after.ID, s.Last, id) {
			continue
		}
		s.Models = []string{}
		for name := range models[id] {
			s.Models = append(s.Models, name)
		}
		sort.Strings(s.Models)
		s.Decision = decisionByRank[rank[id]]
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool { return before(out[i].Last, out[i].ID, out[j].Last, out[j].ID) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *Memory) Facets(_ context.Context, from time.Time, team string) (Facets, error) {
	sets := [5]map[string]bool{{}, {}, {}, {}, {}}
	keys := map[string]string{}
	m.mu.Lock()
	for _, r := range m.requests {
		if r.Time.Before(from) || (team != "" && r.Team != team) {
			continue
		}
		for i, v := range []string{r.Team, r.Project, RequestModel(r), r.Provider} {
			if v != "" {
				sets[i][v] = true
			}
		}
		for k := range r.Tags {
			sets[4][k] = true
		}
		keys[r.KeyID] = max(keys[r.KeyID], r.KeyName)
	}
	m.mu.Unlock()
	list := func(set map[string]bool) []string {
		out := make([]string, 0, len(set))
		for v := range set {
			out = append(out, v)
		}
		sort.Strings(out)
		return out
	}
	f := Facets{Teams: list(sets[0]), Projects: list(sets[1]), Models: list(sets[2]), Providers: list(sets[3]), TagKeys: list(sets[4]), Keys: []Facet{}}
	for id, name := range keys {
		f.Keys = append(f.Keys, Facet{Value: id, Label: name})
	}
	sort.Slice(f.Keys, func(i, j int) bool { return f.Keys[i].Label+f.Keys[i].Value < f.Keys[j].Label+f.Keys[j].Value })
	return f, nil
}

func (m *Memory) RefreshRollup(context.Context, time.Time, time.Time) error { return nil }

func (m *Memory) RollupThrough(context.Context) (time.Time, error) { return time.Now().UTC(), nil }

func (m *Memory) SetRollupThrough(context.Context, time.Time) error { return nil }

func (m *Memory) FirstRequestTime(context.Context) (time.Time, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var first time.Time
	for _, r := range m.requests {
		if first.IsZero() || r.Time.Before(first) {
			first = r.Time
		}
	}
	return first, nil
}

type memLead struct {
	m    *Memory
	name string
}

func (l memLead) Alive(context.Context) bool { return true }

func (l memLead) Release() {
	l.m.mu.Lock()
	delete(l.m.leads, l.name)
	l.m.mu.Unlock()
}

func (m *Memory) TryLead(_ context.Context, name string) (Lead, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.leads[name] {
		return nil, false, nil
	}
	if m.leads == nil {
		m.leads = map[string]bool{}
	}
	m.leads[name] = true
	return memLead{m, name}, true, nil
}

func (m *Memory) CreateAlertRule(_ context.Context, r AlertRule) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rules = append(m.rules, r)
	return nil
}

func (m *Memory) UpdateAlertRule(_ context.Context, r AlertRule) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.rules {
		if m.rules[i].ID == r.ID {
			m.rules[i] = r
			return nil
		}
	}
	return ErrNotFound
}

func (m *Memory) DeleteAlertRule(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.rules {
		if m.rules[i].ID == id {
			m.rules = append(m.rules[:i], m.rules[i+1:]...)
			return nil
		}
	}
	return ErrNotFound
}

func (m *Memory) AlertRuleByID(_ context.Context, id string) (AlertRule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.rules {
		if r.ID == id {
			return r, nil
		}
	}
	return AlertRule{}, ErrNotFound
}

func (m *Memory) ListAlertRules(context.Context) ([]AlertRule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := append([]AlertRule{}, m.rules...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

func (m *Memory) InsertAlertEvent(_ context.Context, e AlertEvent) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, x := range m.alerts {
		if x.DedupKey == e.DedupKey {
			return false, nil
		}
	}
	m.alerts = append(m.alerts, e)
	return true, nil
}

func (m *Memory) ListAlertEvents(_ context.Context, team, ruleID string, after Cursor, limit int) ([]AlertEvent, error) {
	limit = pageLimit(limit, 50, 500)
	m.mu.Lock()
	all := append([]AlertEvent{}, m.alerts...)
	m.mu.Unlock()
	sort.Slice(all, func(i, j int) bool { return before(all[i].FiredAt, all[i].ID, all[j].FiredAt, all[j].ID) })
	out := []AlertEvent{}
	for _, e := range all {
		if (team != "" && e.Team != team) || (ruleID != "" && e.RuleID != ruleID) {
			continue
		}
		if after.ID != "" && !before(after.Time, after.ID, e.FiredAt, e.ID) {
			continue
		}
		if out = append(out, e); len(out) == limit {
			break
		}
	}
	return out, nil
}

func (m *Memory) PendingAlertEvents(_ context.Context, now time.Time, limit int) ([]AlertEvent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []AlertEvent
	for _, e := range m.alerts {
		if e.Delivery == DeliveryPending && (e.NextAttempt == nil || !e.NextAttempt.After(now)) && len(out) < limit {
			out = append(out, e)
		}
	}
	return out, nil
}

func (m *Memory) SaveDelivery(_ context.Context, e AlertEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.alerts {
		if m.alerts[i].ID == e.ID {
			x := &m.alerts[i]
			x.Delivery, x.Attempts, x.NextAttempt, x.LastError, x.DeliveredAt = e.Delivery, e.Attempts, e.NextAttempt, e.LastError, e.DeliveredAt
			return nil
		}
	}
	return ErrNotFound
}
