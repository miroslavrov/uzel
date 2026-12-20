package store

import (
	"context"
	"sort"
	"time"
)

type memCabinet struct {
	profiles map[string]Profile
	invites  map[string]Invite
	meta     map[string]SessionInfo
	keyUser  map[string]string
	claims   map[string]Claim
	steps    []ClaimStep
	notices  []Notice
	cache    map[string]*CacheDay
}

func (m *Memory) cab() *memCabinet {
	if m.cabinet == nil {
		m.cabinet = &memCabinet{
			profiles: map[string]Profile{}, invites: map[string]Invite{}, meta: map[string]SessionInfo{},
			keyUser: map[string]string{}, claims: map[string]Claim{}, cache: map[string]*CacheDay{},
		}
	}
	return m.cabinet
}

func (m *Memory) Profile(_ context.Context, userID string) (Profile, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.cab().profiles[userID]
	p.UserID = userID
	p.Models = append([]string{}, p.Models...)
	p.BackupCodes = append([]string{}, p.BackupCodes...)
	return p, nil
}

func (m *Memory) SaveProfile(_ context.Context, p Profile) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.acc().users[p.UserID]; !ok {
		return ErrNotFound
	}
	p.Models = append([]string{}, p.Models...)
	p.BackupCodes = append([]string{}, p.BackupCodes...)
	m.cab().profiles[p.UserID] = p
	return nil
}

func (m *Memory) CreateInvite(_ context.Context, i Invite) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cab().invites[i.ID] = i
	return nil
}

func (m *Memory) InviteByHash(_ context.Context, hash string) (Invite, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, i := range m.cab().invites {
		if i.Hash == hash {
			if _, ok := m.acc().users[i.UserID]; !ok {
				break
			}
			return i, nil
		}
	}
	return Invite{}, ErrNotFound
}

func (m *Memory) UseInvite(_ context.Context, id string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, ok := m.cab().invites[id]
	if !ok || i.UsedAt != nil {
		return ErrNotFound
	}
	i.UsedAt = &at
	m.cab().invites[id] = i
	return nil
}

func (m *Memory) DeleteUserInvites(_ context.Context, userID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, i := range m.cab().invites {
		if i.UserID == userID {
			delete(m.cab().invites, id)
		}
	}
	return nil
}

func (m *Memory) SetSessionMeta(_ context.Context, id, agent, ip string, startedAt time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cab().meta[id] = SessionInfo{Agent: agent, IP: ip, StartedAt: startedAt}
	return nil
}

func (m *Memory) ListSessions(_ context.Context, userID string) ([]SessionInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []SessionInfo{}
	now := time.Now()
	for id, s := range m.acc().sessions {
		if s.UserID != userID || now.After(s.ExpiresAt) {
			continue
		}
		info := m.cab().meta[id]
		info.ID, info.SeenAt, info.ExpiresAt = id, s.CreatedAt, s.ExpiresAt
		if info.StartedAt.IsZero() {
			info.StartedAt = s.CreatedAt
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SeenAt.After(out[j].SeenAt) })
	return out, nil
}

func (m *Memory) SetKeyUser(_ context.Context, keyID, userID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.keys[keyID]; !ok {
		return ErrNotFound
	}
	m.cab().keyUser[keyID] = userID
	return nil
}

// owned возвращает владельца ключа, если его учётная запись ещё существует.
func (m *Memory) owned(keyID string) string {
	id := m.cab().keyUser[keyID]
	if _, ok := m.acc().users[id]; !ok {
		return ""
	}
	return id
}

func (m *Memory) KeysOfUser(_ context.Context, userID string) ([]Key, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Key{}
	for id, k := range m.keys {
		if userID != "" && m.owned(id) == userID {
			out = append(out, k)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (m *Memory) OwnedKeys(context.Context) ([]OwnedKey, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []OwnedKey{}
	for id, k := range m.keys {
		if u := m.owned(id); u != "" {
			out = append(out, OwnedKey{Key: k, UserID: u})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func idSet(ids []string) map[string]bool {
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	return set
}

func (m *Memory) ListRequestsByKeys(_ context.Context, keyIDs []string, f RequestFilter) ([]Request, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	set := idSet(keyIDs)
	out := []Request{}
	for i := len(m.requests) - 1; i >= 0 && len(out) < limit; i-- {
		r := m.requests[i]
		if !set[r.KeyID] || (f.KeyID != "" && r.KeyID != f.KeyID) || (f.Decision != "" && r.Decision != f.Decision) {
			continue
		}
		if !f.Before.IsZero() && !r.Time.Before(f.Before) {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

func (m *Memory) StatsByKeys(ctx context.Context, keyIDs []string, from, to time.Time) (Stats, error) {
	// Считается тем же кодом, что и общая сводка, на копии журнала из своих запросов.
	m.mu.Lock()
	set := idSet(keyIDs)
	own := &Memory{keys: map[string]Key{}}
	for _, r := range m.requests {
		if set[r.KeyID] {
			own.requests = append(own.requests, r)
		}
	}
	m.mu.Unlock()
	return own.Stats(ctx, from, to, "")
}

func (m *Memory) CreateClaim(_ context.Context, c Claim) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cab().claims[c.ID] = c
	return nil
}

func (m *Memory) ClaimByID(_ context.Context, id string) (Claim, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.cab().claims[id]
	if !ok {
		return c, ErrNotFound
	}
	return c, nil
}

func (m *Memory) ListClaims(_ context.Context, f ClaimFilter) ([]Claim, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Claim{}
	for _, c := range m.cab().claims {
		if (f.UserID != "" && c.UserID != f.UserID) || (f.Team != "" && c.Team != f.Team) || (f.Status != "" && c.Status != f.Status) {
			continue
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if limit := claimLimit(f.Limit); len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func claimLimit(n int) int {
	if n <= 0 || n > 500 {
		return 200
	}
	return n
}

func (m *Memory) DecideClaim(_ context.Context, c Claim) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	old, ok := m.cab().claims[c.ID]
	if !ok {
		return ErrNotFound
	}
	if old.Status != ClaimPending {
		return ErrConflict
	}
	old.Status, old.DecidedBy, old.DecidedAt, old.Comment, old.Result = c.Status, c.DecidedBy, c.DecidedAt, c.Comment, c.Result
	m.cab().claims[c.ID] = old
	return nil
}

func (m *Memory) ExpireClaims(_ context.Context, now time.Time) ([]Claim, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Claim{}
	for id, c := range m.cab().claims {
		if c.Status == ClaimPending && now.After(c.ExpiresAt) {
			c.Status, c.DecidedAt = ClaimExpired, &now
			m.cab().claims[id] = c
			out = append(out, c)
		}
	}
	return out, nil
}

func (m *Memory) AddClaimStep(_ context.Context, s ClaimStep) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cab().steps = append(m.cab().steps, s)
	return nil
}

func (m *Memory) ClaimSteps(_ context.Context, claimID string) ([]ClaimStep, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []ClaimStep{}
	for _, s := range m.cab().steps {
		if s.ClaimID == claimID {
			out = append(out, s)
		}
	}
	return out, nil
}

func (m *Memory) AddNotice(_ context.Context, n Notice) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.cab()
	if n.Dedupe != "" {
		for _, x := range c.notices {
			if x.UserID == n.UserID && x.Dedupe == n.Dedupe {
				return false, nil
			}
		}
	}
	c.notices = append(c.notices, n)
	return true, nil
}

func (m *Memory) ListNotices(_ context.Context, userID string, limit int, before time.Time) ([]Notice, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	list := append([]Notice{}, m.cab().notices...)
	sort.SliceStable(list, func(i, j int) bool { return list[i].Time.After(list[j].Time) })
	out := []Notice{}
	for _, n := range list {
		if n.UserID != userID || (!before.IsZero() && !n.Time.Before(before)) {
			continue
		}
		if out = append(out, n); len(out) == limit {
			break
		}
	}
	return out, nil
}

func (m *Memory) UnreadNotices(_ context.Context, userID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, x := range m.cab().notices {
		if x.UserID == userID && x.ReadAt == nil {
			n++
		}
	}
	return n, nil
}

func (m *Memory) ReadNotices(_ context.Context, userID string, ids []string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	set := idSet(ids)
	c := m.cab()
	for i, x := range c.notices {
		if x.UserID == userID && x.ReadAt == nil && (len(ids) == 0 || set[x.ID]) {
			c.notices[i].ReadAt = &at
		}
	}
	return nil
}

func (m *Memory) AddCacheStat(_ context.Context, day time.Time, model string, hit bool, saved float64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	date := day.UTC().Format("2006-01-02")
	d := m.cab().cache[date+"/"+model]
	if d == nil {
		d = &CacheDay{Day: date, Model: model}
		m.cab().cache[date+"/"+model] = d
	}
	if hit {
		d.Hits++
		d.Saved += saved
	} else {
		d.Misses++
	}
	return nil
}

func (m *Memory) CacheStats(_ context.Context, from time.Time) ([]CacheDay, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []CacheDay{}
	min := from.UTC().Format("2006-01-02")
	for _, d := range m.cab().cache {
		if d.Day >= min {
			out = append(out, *d)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Day != out[j].Day {
			return out[i].Day < out[j].Day
		}
		return out[i].Model < out[j].Model
	})
	return out, nil
}

// dropUser убирает всё, что принадлежало удалённому пользователю, так же,
// как это делают внешние ключи в PostgreSQL. Ключи остаются, но без владельца.
func (c *memCabinet) dropUser(id string) {
	delete(c.profiles, id)
	for k, v := range c.invites {
		if v.UserID == id {
			delete(c.invites, k)
		}
	}
	for k, v := range c.keyUser {
		if v == id {
			delete(c.keyUser, k)
		}
	}
	gone := map[string]bool{}
	for k, v := range c.claims {
		if v.UserID == id {
			gone[k] = true
			delete(c.claims, k)
		}
	}
	steps := c.steps[:0]
	for _, s := range c.steps {
		if !gone[s.ClaimID] {
			steps = append(steps, s)
		}
	}
	c.steps = steps
	notices := c.notices[:0]
	for _, n := range c.notices {
		if n.UserID != id {
			notices = append(notices, n)
		}
	}
	c.notices = notices
}
