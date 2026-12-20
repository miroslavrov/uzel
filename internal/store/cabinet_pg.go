package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

func (p *Postgres) Profile(ctx context.Context, userID string) (Profile, error) {
	pr := Profile{UserID: userID}
	err := p.db.QueryRow(ctx, `select must_change, totp_secret, totp_enabled, totp_step, backup_codes, models, max_rpm, max_keys, password_at
		from user_profiles where user_id=$1`, userID).
		Scan(&pr.MustChange, &pr.TOTPSecret, &pr.TOTPEnabled, &pr.TOTPStep, &pr.BackupCodes, &pr.Models, &pr.MaxRPM, &pr.MaxKeys, &pr.PasswordAt)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	if pr.Models == nil {
		pr.Models = []string{}
	}
	return pr, err
}

func (p *Postgres) SaveProfile(ctx context.Context, pr Profile) error {
	models, codes := pr.Models, pr.BackupCodes
	if models == nil {
		models = []string{}
	}
	if codes == nil {
		codes = []string{}
	}
	_, err := p.db.Exec(ctx, `insert into user_profiles(user_id, must_change, totp_secret, totp_enabled, totp_step, backup_codes, models, max_rpm, max_keys, password_at)
		values($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		on conflict (user_id) do update set must_change=$2, totp_secret=$3, totp_enabled=$4, totp_step=$5, backup_codes=$6,
		models=$7, max_rpm=$8, max_keys=$9, password_at=$10`,
		pr.UserID, pr.MustChange, pr.TOTPSecret, pr.TOTPEnabled, pr.TOTPStep, codes, models, pr.MaxRPM, pr.MaxKeys, pr.PasswordAt)
	return err
}

func (p *Postgres) CreateInvite(ctx context.Context, i Invite) error {
	_, err := p.db.Exec(ctx, `insert into invites(id, user_id, hash, created_by, created_at, expires_at) values($1,$2,$3,$4,$5,$6)`,
		i.ID, i.UserID, i.Hash, i.CreatedBy, i.CreatedAt, i.ExpiresAt)
	return err
}

func (p *Postgres) InviteByHash(ctx context.Context, hash string) (Invite, error) {
	var i Invite
	err := p.db.QueryRow(ctx, `select id, user_id, hash, created_by, created_at, expires_at, used_at from invites where hash=$1`, hash).
		Scan(&i.ID, &i.UserID, &i.Hash, &i.CreatedBy, &i.CreatedAt, &i.ExpiresAt, &i.UsedAt)
	return i, notFound(err)
}

func (p *Postgres) UseInvite(ctx context.Context, id string, at time.Time) error {
	tag, err := p.db.Exec(ctx, `update invites set used_at=$2 where id=$1 and used_at is null`, id, at)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (p *Postgres) DeleteUserInvites(ctx context.Context, userID string) error {
	_, err := p.db.Exec(ctx, `delete from invites where user_id=$1`, userID)
	return err
}

func (p *Postgres) SetSessionMeta(ctx context.Context, id, agent, ip string, startedAt time.Time) error {
	_, err := p.db.Exec(ctx, `update sessions set agent=$2, ip=$3, started_at=$4 where id=$1`, id, agent, ip, startedAt)
	return err
}

func (p *Postgres) ListSessions(ctx context.Context, userID string) ([]SessionInfo, error) {
	rows, err := p.db.Query(ctx, `select id, agent, ip, coalesce(started_at, created_at), created_at, expires_at
		from sessions where user_id=$1 and expires_at > now() order by created_at desc`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SessionInfo{}
	for rows.Next() {
		var s SessionInfo
		if err := rows.Scan(&s.ID, &s.Agent, &s.IP, &s.StartedAt, &s.SeenAt, &s.ExpiresAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (p *Postgres) SetKeyUser(ctx context.Context, keyID, userID string) error {
	tag, err := p.db.Exec(ctx, `update keys set user_id=$2 where id=$1`, keyID, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (p *Postgres) KeysOfUser(ctx context.Context, userID string) ([]Key, error) {
	rows, err := p.db.Query(ctx, `select `+keyCols+` from keys where user_id=$1 order by created_at desc`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Key{}
	for rows.Next() {
		k, err := scanKey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (p *Postgres) OwnedKeys(ctx context.Context) ([]OwnedKey, error) {
	rows, err := p.db.Query(ctx, `select `+keyCols+`, user_id from keys where user_id is not null order by created_at desc`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OwnedKey{}
	for rows.Next() {
		var k OwnedKey
		if err := rows.Scan(&k.ID, &k.Name, &k.Owner, &k.Prefix, &k.Hash, &k.Models, &k.CreatedAt, &k.ExpiresAt, &k.RevokedAt, &k.Team, &k.Project, &k.RPM, &k.UserID); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (p *Postgres) ListRequestsByKeys(ctx context.Context, keyIDs []string, f RequestFilter) ([]Request, error) {
	if len(keyIDs) == 0 {
		return []Request{}, nil
	}
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var before *time.Time
	if !f.Before.IsZero() {
		before = &f.Before
	}
	rows, err := p.db.Query(ctx, `select id, time, key_id, key_name, api, model_requested, model_used, zone, decision, reason, findings,
		policy_version, status, error, tokens_in, tokens_out, cost, duration_ms, stream, fallback, owner, team, project from requests
		where key_id = any($1) and ($2 = '' or key_id = $2) and ($3 = '' or decision = $3) and ($4::timestamptz is null or time < $4)
		order by time desc limit $5`, keyIDs, f.KeyID, f.Decision, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Request{}
	for rows.Next() {
		var r Request
		var findings []byte
		if err := rows.Scan(&r.ID, &r.Time, &r.KeyID, &r.KeyName, &r.API, &r.ModelRequested, &r.ModelUsed, &r.Zone, &r.Decision, &r.Reason, &findings,
			&r.PolicyVersion, &r.Status, &r.Error, &r.TokensIn, &r.TokensOut, &r.Cost, &r.DurationMS, &r.Stream, &r.Fallback, &r.Owner, &r.Team, &r.Project); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(findings, &r.Findings); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) StatsByKeys(ctx context.Context, keyIDs []string, from, to time.Time) (Stats, error) {
	st := Stats{Decisions: map[string]int{}, Classes: map[string]int{}, Days: []Day{}, Models: []Group{}, Keys: []Group{}, Owners: []Group{}, Teams: []Group{}, Projects: []Group{}}
	if len(keyIDs) == 0 {
		return st, nil
	}
	const agg = `count(*), coalesce(sum(tokens_in),0), coalesce(sum(tokens_out),0), coalesce(sum(cost),0)`
	const where = ` from requests where time >= $1 and time < $2 and key_id = any($3)`
	if err := p.db.QueryRow(ctx, `select `+agg+where, from, to, keyIDs).Scan(&st.Total.Requests, &st.Total.TokensIn, &st.Total.TokensOut, &st.Total.Cost); err != nil {
		return st, err
	}
	counts := func(q string, into map[string]int) error {
		rows, err := p.db.Query(ctx, q, from, to, keyIDs)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var name string
			var n int
			if err := rows.Scan(&name, &n); err != nil {
				return err
			}
			into[name] = n
		}
		return rows.Err()
	}
	if err := counts(`select decision, count(*)`+where+` and decision <> '' group by 1`, st.Decisions); err != nil {
		return st, err
	}
	if err := counts(`select f->>'class', count(distinct r.id) from requests r, jsonb_array_elements(r.findings) f
		where r.time >= $1 and r.time < $2 and r.key_id = any($3) group by 1`, st.Classes); err != nil {
		return st, err
	}
	rows, err := p.db.Query(ctx, `select to_char(time at time zone 'UTC', 'YYYY-MM-DD') d, `+agg+`,
		count(*) filter (where decision='external'), count(*) filter (where decision='mask'),
		count(*) filter (where decision='local'), count(*) filter (where decision='block')`+where+` group by 1 order by 1`, from, to, keyIDs)
	if err != nil {
		return st, err
	}
	for rows.Next() {
		var d Day
		if err := rows.Scan(&d.Date, &d.Requests, &d.TokensIn, &d.TokensOut, &d.Cost, &d.External, &d.Mask, &d.Local, &d.Block); err != nil {
			rows.Close()
			return st, err
		}
		st.Days = append(st.Days, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return st, err
	}
	// Имена столбцов заданы здесь же, ввод пользователя в запрос не попадает.
	for col, dst := range map[string]*[]Group{"model_used": &st.Models, "key_name": &st.Keys} {
		rows, err := p.db.Query(ctx, `select `+col+`, `+agg+where+` and `+col+` <> '' group by 1 order by 5 desc, 2 desc, 1 limit 50`, from, to, keyIDs)
		if err != nil {
			return st, err
		}
		for rows.Next() {
			var g Group
			if err := rows.Scan(&g.Name, &g.Requests, &g.TokensIn, &g.TokensOut, &g.Cost); err != nil {
				rows.Close()
				return st, err
			}
			*dst = append(*dst, g)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return st, err
		}
	}
	return st, nil
}

const claimCols = `id, user_id, login, team, kind, params, reason, status, created_at, expires_at, decided_by, decided_at, comment, result`

func scanClaim(row pgx.Row) (Claim, error) {
	var c Claim
	var params []byte
	if err := row.Scan(&c.ID, &c.UserID, &c.Login, &c.Team, &c.Kind, &params, &c.Reason, &c.Status, &c.CreatedAt, &c.ExpiresAt, &c.DecidedBy, &c.DecidedAt, &c.Comment, &c.Result); err != nil {
		return c, notFound(err)
	}
	return c, json.Unmarshal(params, &c.Params)
}

func (p *Postgres) CreateClaim(ctx context.Context, c Claim) error {
	params, err := json.Marshal(c.Params)
	if err != nil {
		return err
	}
	_, err = p.db.Exec(ctx, `insert into claims(`+claimCols+`) values($1,$2,$3,$4,$5,$6::jsonb,$7,$8,$9,$10,$11,$12,$13,$14)`,
		c.ID, c.UserID, c.Login, c.Team, c.Kind, string(params), c.Reason, c.Status, c.CreatedAt, c.ExpiresAt, c.DecidedBy, c.DecidedAt, c.Comment, c.Result)
	return err
}

func (p *Postgres) ClaimByID(ctx context.Context, id string) (Claim, error) {
	return scanClaim(p.db.QueryRow(ctx, `select `+claimCols+` from claims where id=$1`, id))
}

func (p *Postgres) claims(ctx context.Context, q string, args ...any) ([]Claim, error) {
	rows, err := p.db.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Claim{}
	for rows.Next() {
		c, err := scanClaim(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (p *Postgres) ListClaims(ctx context.Context, f ClaimFilter) ([]Claim, error) {
	return p.claims(ctx, `select `+claimCols+` from claims where ($1 = '' or user_id = $1) and ($2 = '' or team = $2) and ($3 = '' or status = $3)
		order by created_at desc limit `+fmt.Sprint(claimLimit(f.Limit)), f.UserID, f.Team, f.Status)
}

func (p *Postgres) DecideClaim(ctx context.Context, c Claim) error {
	tag, err := p.db.Exec(ctx, `update claims set status=$2, decided_by=$3, decided_at=$4, comment=$5, result=$6 where id=$1 and status='pending'`,
		c.ID, c.Status, c.DecidedBy, c.DecidedAt, c.Comment, c.Result)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		if _, err := p.ClaimByID(ctx, c.ID); err != nil {
			return err
		}
		return ErrConflict
	}
	return nil
}

func (p *Postgres) ExpireClaims(ctx context.Context, now time.Time) ([]Claim, error) {
	return p.claims(ctx, `update claims set status='expired', decided_at=$1 where status='pending' and expires_at < $1 returning `+claimCols, now)
}

func (p *Postgres) AddClaimStep(ctx context.Context, s ClaimStep) error {
	_, err := p.db.Exec(ctx, `insert into claim_steps(id, claim_id, time, actor, action, comment) values($1,$2,$3,$4,$5,$6)`,
		s.ID, s.ClaimID, s.Time, s.Actor, s.Action, s.Comment)
	return err
}

func (p *Postgres) ClaimSteps(ctx context.Context, claimID string) ([]ClaimStep, error) {
	rows, err := p.db.Query(ctx, `select id, claim_id, time, actor, action, comment from claim_steps where claim_id=$1 order by time, id`, claimID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ClaimStep{}
	for rows.Next() {
		var s ClaimStep
		if err := rows.Scan(&s.ID, &s.ClaimID, &s.Time, &s.Actor, &s.Action, &s.Comment); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (p *Postgres) AddNotice(ctx context.Context, n Notice) (bool, error) {
	var dedupe *string
	if n.Dedupe != "" {
		dedupe = &n.Dedupe
	}
	tag, err := p.db.Exec(ctx, `insert into notices(id, user_id, time, kind, title, body, link, dedupe) values($1,$2,$3,$4,$5,$6,$7,$8)
		on conflict do nothing`, n.ID, n.UserID, n.Time, n.Kind, n.Title, n.Body, n.Link, dedupe)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (p *Postgres) ListNotices(ctx context.Context, userID string, limit int, before time.Time) ([]Notice, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var b *time.Time
	if !before.IsZero() {
		b = &before
	}
	rows, err := p.db.Query(ctx, `select id, time, kind, title, body, link, read_at from notices
		where user_id=$1 and ($2::timestamptz is null or time < $2) order by time desc limit $3`, userID, b, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Notice{}
	for rows.Next() {
		n := Notice{UserID: userID}
		if err := rows.Scan(&n.ID, &n.Time, &n.Kind, &n.Title, &n.Body, &n.Link, &n.ReadAt); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (p *Postgres) UnreadNotices(ctx context.Context, userID string) (int, error) {
	var n int
	err := p.db.QueryRow(ctx, `select count(*) from notices where user_id=$1 and read_at is null`, userID).Scan(&n)
	return n, err
}

func (p *Postgres) ReadNotices(ctx context.Context, userID string, ids []string, at time.Time) error {
	if ids == nil {
		ids = []string{}
	}
	_, err := p.db.Exec(ctx, `update notices set read_at=$3 where user_id=$1 and read_at is null and (cardinality($2::text[]) = 0 or id = any($2))`, userID, ids, at)
	return err
}

func (p *Postgres) AddCacheStat(ctx context.Context, day time.Time, model string, hit bool, saved float64) error {
	hits, misses := 0, 1
	if hit {
		hits, misses = 1, 0
	} else {
		saved = 0
	}
	_, err := p.db.Exec(ctx, `insert into cache_stats(day, model, hits, misses, saved) values($1::date,$2,$3,$4,$5)
		on conflict (day, model) do update set hits=cache_stats.hits+$3, misses=cache_stats.misses+$4, saved=cache_stats.saved+$5`,
		day.UTC().Format("2006-01-02"), model, hits, misses, saved)
	return err
}

func (p *Postgres) CacheStats(ctx context.Context, from time.Time) ([]CacheDay, error) {
	rows, err := p.db.Query(ctx, `select to_char(day, 'YYYY-MM-DD'), model, hits, misses, saved from cache_stats where day >= $1::date order by 1, 2`,
		from.UTC().Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CacheDay{}
	for rows.Next() {
		var d CacheDay
		if err := rows.Scan(&d.Day, &d.Model, &d.Hits, &d.Misses, &d.Saved); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
