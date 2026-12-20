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

func (p *Postgres) migrate(ctx context.Context) error {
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

const keyCols = `id, name, owner, prefix, hash, models, created_at, expires_at, revoked_at`

func scanKey(row pgx.Row) (Key, error) {
	var k Key
	err := row.Scan(&k.ID, &k.Name, &k.Owner, &k.Prefix, &k.Hash, &k.Models, &k.CreatedAt, &k.ExpiresAt, &k.RevokedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return k, ErrNotFound
	}
	return k, err
}

func (p *Postgres) CreateKey(ctx context.Context, k Key) error {
	if k.Models == nil {
		k.Models = []string{}
	}
	_, err := p.db.Exec(ctx, `insert into keys(`+keyCols+`) values($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		k.ID, k.Name, k.Owner, k.Prefix, k.Hash, k.Models, k.CreatedAt, k.ExpiresAt, k.RevokedAt)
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

func (p *Postgres) InsertRequest(ctx context.Context, r Request) error {
	findings, err := json.Marshal(r.Findings)
	if err != nil {
		return err
	}
	if r.Findings == nil {
		findings = []byte("[]")
	}
	_, err = p.db.Exec(ctx, `insert into requests(id, time, key_id, key_name, api, model_requested, model_used, zone,
		decision, reason, findings, policy_version, status, error, tokens_in, tokens_out, cost, duration_ms, stream, fallback)
		values($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::jsonb,$12,$13,$14,$15,$16,$17,$18,$19,$20)`,
		r.ID, r.Time, r.KeyID, r.KeyName, r.API, r.ModelRequested, r.ModelUsed, r.Zone,
		r.Decision, r.Reason, string(findings), r.PolicyVersion, r.Status, r.Error, r.TokensIn, r.TokensOut, r.Cost, r.DurationMS, r.Stream, r.Fallback)
	return err
}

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
	if !f.Before.IsZero() {
		add("time<$%d", f.Before)
	}
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q := `select id, time, key_id, key_name, api, model_requested, model_used, zone, decision, reason, findings,
		policy_version, status, error, tokens_in, tokens_out, cost, duration_ms, stream, fallback from requests`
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
			&r.PolicyVersion, &r.Status, &r.Error, &r.TokensIn, &r.TokensOut, &r.Cost, &r.DurationMS, &r.Stream, &r.Fallback); err != nil {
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
