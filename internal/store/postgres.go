package store

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/miroslavrov/uzel/internal/policy"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Postgres — хранилище в PostgreSQL.
type Postgres struct {
	db *pgxpool.Pool
}

// OpenPostgres подключается к базе и применяет миграции.
func OpenPostgres(ctx context.Context, url string) (*Postgres, error) {
	db, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	// База в Compose поднимается не мгновенно: ждём до 30 секунд.
	deadline := time.Now().Add(30 * time.Second)
	for {
		if err = db.Ping(ctx); err == nil {
			break
		}
		if time.Now().After(deadline) {
			db.Close()
			return nil, fmt.Errorf("база недоступна: %w", err)
		}
		select {
		case <-ctx.Done():
			db.Close()
			return nil, ctx.Err()
		case <-time.After(time.Second):
		}
	}
	p := &Postgres{db: db}
	if err := p.migrate(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("миграции: %w", err)
	}
	return p, nil
}

// migrateLock — номер блокировки, под которой применяются миграции.
const migrateLock = 7302051

func (p *Postgres) migrate(ctx context.Context) error {
	// Несколько экземпляров шлюза могут стартовать одновременно:
	// миграции применяет один, остальные ждут.
	conn, err := p.db.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `select pg_advisory_lock($1)`, migrateLock); err != nil {
		return err
	}
	defer conn.Exec(context.WithoutCancel(ctx), `select pg_advisory_unlock($1)`, migrateLock)
	if _, err := p.db.Exec(ctx, `create table if not exists schema_migrations (name text primary key, applied_at timestamptz not null default now())`); err != nil {
		return err
	}
	entries, err := migrations.ReadDir("migrations")
	if err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	for _, name := range names {
		var done bool
		if err := p.db.QueryRow(ctx, `select exists(select 1 from schema_migrations where name=$1)`, name).Scan(&done); err != nil {
			return err
		}
		if done {
			continue
		}
		sql, err := migrations.ReadFile("migrations/" + name)
		if err != nil {
			return err
		}
		tx, err := p.db.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, string(sql)); err != nil {
			tx.Rollback(ctx)
			return fmt.Errorf("%s: %w", name, err)
		}
		if _, err := tx.Exec(ctx, `insert into schema_migrations(name) values($1)`, name); err != nil {
			tx.Rollback(ctx)
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (p *Postgres) Close() { p.db.Close() }

const keyCols = `id, name, owner, prefix, hash, models, created_at, expires_at, revoked_at, team, project, rpm`

func scanKey(row pgx.Row) (Key, error) {
	var k Key
	err := row.Scan(&k.ID, &k.Name, &k.Owner, &k.Prefix, &k.Hash, &k.Models, &k.CreatedAt, &k.ExpiresAt, &k.RevokedAt, &k.Team, &k.Project, &k.RPM)
	if errors.Is(err, pgx.ErrNoRows) {
		return k, ErrNotFound
	}
	return k, err
}

func (p *Postgres) CreateKey(ctx context.Context, k Key) error {
	if k.Models == nil {
		k.Models = []string{}
	}
	_, err := p.db.Exec(ctx, `insert into keys(`+keyCols+`) values($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		k.ID, k.Name, k.Owner, k.Prefix, k.Hash, k.Models, k.CreatedAt, k.ExpiresAt, k.RevokedAt, k.Team, k.Project, k.RPM)
	return err
}

func (p *Postgres) KeyByHash(ctx context.Context, hash string) (Key, error) {
	return scanKey(p.db.QueryRow(ctx, `select `+keyCols+` from keys where hash=$1`, hash))
}

func (p *Postgres) ListKeys(ctx context.Context) ([]Key, error) {
	rows, err := p.db.Query(ctx, `select `+keyCols+` from keys order by created_at desc`)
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

func (p *Postgres) RevokeKey(ctx context.Context, id string) error {
	tag, err := p.db.Exec(ctx, `update keys set revoked_at=coalesce(revoked_at, now()) where id=$1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

const insertRequest = `insert into requests(id, time, key_id, key_name, api, model_requested, model_used, zone,
	decision, reason, findings, policy_version, status, error, tokens_in, tokens_out, cost, duration_ms, stream, fallback, owner, team, project,
	session, tags, provider, ttfb_ms, upstream_ms, breaker_open)
	values($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::jsonb,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25::jsonb,$26,$27,$28,$29)
	on conflict (id) do nothing`

func requestArgs(r Request) ([]any, error) {
	findings := []byte("[]")
	if r.Findings != nil {
		var err error
		if findings, err = json.Marshal(r.Findings); err != nil {
			return nil, err
		}
	}
	return []any{r.ID, r.Time, r.KeyID, r.KeyName, r.API, r.ModelRequested, r.ModelUsed, r.Zone,
		r.Decision, r.Reason, string(findings), r.PolicyVersion, r.Status, r.Error, r.TokensIn, r.TokensOut, r.Cost, r.DurationMS, r.Stream, r.Fallback, r.Owner, r.Team, r.Project,
		r.Session, tagsJSON(r.Tags), r.Provider, r.TTFBMS, r.UpstreamMS, r.BreakerOpen}, nil
}

func (p *Postgres) InsertRequest(ctx context.Context, r Request) error {
	return p.InsertRequests(ctx, []Request{r})
}

// InsertRequests отправляет пачку одним обращением к базе в одной транзакции:
// либо записаны все записи, либо ни одной.
func (p *Postgres) InsertRequests(ctx context.Context, batch []Request) error {
	if len(batch) == 0 {
		return nil
	}
	b := &pgx.Batch{}
	for _, r := range batch {
		args, err := requestArgs(r)
		if err != nil {
			return err
		}
		b.Queue(insertRequest, args...)
	}
	tx, err := p.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := tx.SendBatch(ctx, b).Close(); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (p *Postgres) Ping(ctx context.Context) error { return p.db.Ping(ctx) }

func (p *Postgres) ListRequests(ctx context.Context, f RequestFilter) ([]Request, error) {
	var where []string
	var args []any
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, fmt.Sprintf(cond, len(args)))
	}
	if f.KeyID != "" {
		add("key_id=$%d", f.KeyID)
	}
	if f.Decision != "" {
		add("decision=$%d", f.Decision)
	}
	if f.Team != "" {
		add("team=$%d", f.Team)
	}
	if !f.Before.IsZero() {
		add("time<$%d", f.Before)
	}
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q := `select id, time, key_id, key_name, api, model_requested, model_used, zone, decision, reason, findings,
		policy_version, status, error, tokens_in, tokens_out, cost, duration_ms, stream, fallback, owner, team, project from requests`
	if len(where) > 0 {
		q += " where " + strings.Join(where, " and ")
	}
	q += fmt.Sprintf(" order by time desc limit %d", limit)
	rows, err := p.db.Query(ctx, q, args...)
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

func (p *Postgres) SavePolicy(ctx context.Context, pol policy.Policy, author string) (int, error) {
	tx, err := p.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `lock table policies in exclusive mode`); err != nil {
		return 0, err
	}
	var version int
	if err := tx.QueryRow(ctx, `select coalesce(max(version),0)+1 from policies`).Scan(&version); err != nil {
		return 0, err
	}
	pol.Version = version
	body, err := json.Marshal(pol)
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `insert into policies(version, body, author) values($1,$2::jsonb,$3)`, version, string(body), author); err != nil {
		return 0, err
	}
	return version, tx.Commit(ctx)
}

func scanPolicy(row pgx.Row) (PolicyVersion, error) {
	var v PolicyVersion
	var body []byte
	var version int
	err := row.Scan(&version, &body, &v.Author, &v.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, ErrNotFound
	}
	if err != nil {
		return v, err
	}
	if err := json.Unmarshal(body, &v.Policy); err != nil {
		return v, err
	}
	v.Policy.Version = version
	return v, nil
}

func (p *Postgres) LatestPolicy(ctx context.Context) (PolicyVersion, error) {
	return scanPolicy(p.db.QueryRow(ctx, `select version, body, author, created_at from policies order by version desc limit 1`))
}

func (p *Postgres) ListPolicies(ctx context.Context) ([]PolicyVersion, error) {
	rows, err := p.db.Query(ctx, `select version, body, author, created_at from policies order by version desc limit 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PolicyVersion{}
	for rows.Next() {
		v, err := scanPolicy(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (p *Postgres) CreateBudget(ctx context.Context, b Budget) error {
	_, err := p.db.Exec(ctx, `insert into budgets(id, scope, subject, period, limit_rub, created_at) values($1,$2,$3,$4,$5,$6)`,
		b.ID, b.Scope, b.Subject, b.Period, b.Limit, b.CreatedAt)
	return err
}

func (p *Postgres) ListBudgets(ctx context.Context) ([]Budget, error) {
	rows, err := p.db.Query(ctx, `select id, scope, subject, period, limit_rub, created_at from budgets order by created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Budget{}
	for rows.Next() {
		var b Budget
		if err := rows.Scan(&b.ID, &b.Scope, &b.Subject, &b.Period, &b.Limit, &b.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (p *Postgres) DeleteBudget(ctx context.Context, id string) error {
	tag, err := p.db.Exec(ctx, `delete from budgets where id=$1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// Имена столбцов берутся только из этой таблицы, в запрос не попадает ввод пользователя.
var scopeColumn = map[string]string{ScopeKey: "key_id", ScopeOwner: "owner", ScopeTeam: "team", ScopeProject: "project"}

func (p *Postgres) Spend(ctx context.Context, scope, subject string, from time.Time) (float64, error) {
	var sum float64
	if scope == ScopeGlobal {
		err := p.db.QueryRow(ctx, `select coalesce(sum(cost),0) from requests where time >= $1`, from).Scan(&sum)
		return sum, err
	}
	col, ok := scopeColumn[scope]
	if !ok {
		return 0, fmt.Errorf("неизвестная область %q", scope)
	}
	err := p.db.QueryRow(ctx, `select coalesce(sum(cost),0) from requests where time >= $1 and `+col+` = $2`, from, subject).Scan(&sum)
	return sum, err
}

func (p *Postgres) Stats(ctx context.Context, from, to time.Time, team string) (Stats, error) {
	st := Stats{Decisions: map[string]int{}, Classes: map[string]int{}, Days: []Day{}}
	const agg = `count(*), coalesce(sum(tokens_in),0), coalesce(sum(tokens_out),0), coalesce(sum(cost),0)`
	const where = ` from requests where time >= $1 and time < $2 and ($3 = '' or team = $3)`
	if err := p.db.QueryRow(ctx, `select `+agg+where, from, to, team).Scan(&st.Total.Requests, &st.Total.TokensIn, &st.Total.TokensOut, &st.Total.Cost); err != nil {
		return st, err
	}

	counts := func(q string, into map[string]int) error {
		rows, err := p.db.Query(ctx, q, from, to, team)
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
		where r.time >= $1 and r.time < $2 and ($3 = '' or r.team = $3) group by 1`, st.Classes); err != nil {
		return st, err
	}

	rows, err := p.db.Query(ctx, `select to_char(time at time zone 'UTC', 'YYYY-MM-DD') d, `+agg+`,
		count(*) filter (where decision='external'), count(*) filter (where decision='mask'),
		count(*) filter (where decision='local'), count(*) filter (where decision='block')`+where+` group by 1 order by 1`, from, to, team)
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

	group := func(col string) ([]Group, error) {
		rows, err := p.db.Query(ctx, `select `+col+`, `+agg+where+` and `+col+` <> '' group by 1 order by 5 desc, 2 desc, 1 limit 50`, from, to, team)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := []Group{}
		for rows.Next() {
			var g Group
			if err := rows.Scan(&g.Name, &g.Requests, &g.TokensIn, &g.TokensOut, &g.Cost); err != nil {
				return nil, err
			}
			out = append(out, g)
		}
		return out, rows.Err()
	}
	for col, dst := range map[string]*[]Group{"model_used": &st.Models, "key_name": &st.Keys, "owner": &st.Owners, "team": &st.Teams, "project": &st.Projects} {
		if *dst, err = group(col); err != nil {
			return st, err
		}
	}
	return st, nil
}
