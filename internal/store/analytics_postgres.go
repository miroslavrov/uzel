package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// modelExpr — модель запроса в аналитике; по этому же выражению построен индекс.
const modelExpr = `coalesce(nullif(model_used, ''), model_requested)`

// where собирает условия отбора с нумерованными параметрами.
type where struct {
	conds []string
	args  []any
}

func (w *where) add(cond string, v any) {
	w.args = append(w.args, v)
	w.conds = append(w.conds, fmt.Sprintf(cond, len(w.args)))
}

func (w *where) arg(v any) string {
	w.args = append(w.args, v)
	return "$" + strconv.Itoa(len(w.args))
}

func (w *where) sql() string {
	if len(w.conds) == 0 {
		return ""
	}
	return " where " + strings.Join(w.conds, " and ")
}

// filter переводит отбор в условия. rollup выбирает имена столбцов свёртки.
func (w *where) filter(f Filter, rollup bool) {
	timeCol, keyCol, modelCol := "time", "key_id", modelExpr
	if rollup {
		timeCol, modelCol = "hour", "model"
	}
	if !f.From.IsZero() {
		w.add(timeCol+" >= $%d", f.From)
	}
	if !f.To.IsZero() {
		w.add(timeCol+" < $%d", f.To)
	}
	for col, v := range map[string]string{"team": f.Team, "project": f.Project, keyCol: f.KeyID, modelCol: f.Model,
		"provider": f.Provider, "zone": f.Zone, "decision": f.Decision} {
		if v != "" {
			w.add(col+" = $%d", v)
		}
	}
	if rollup {
		return
	}
	if f.Session != "" {
		w.add("session = $%d", f.Session)
	}
	if f.Class != "" {
		b, _ := json.Marshal([]map[string]string{{"class": f.Class}})
		w.add("findings @> $%d::jsonb", string(b))
	}
	if lo, hi, ok := statusRange(f.Status); ok {
		w.add("status >= $%d", lo)
		w.add("status < $%d", hi)
	}
	if len(f.Tags) > 0 {
		w.add("tags @> $%d::jsonb", tagsJSON(f.Tags))
	}
	if f.Query != "" {
		// Поиск по началу идентификатора; знаки шаблона в запросе теряют особый смысл.
		esc := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(f.Query)
		w.add("id like $%d", esc+"%")
	}
}

const journalCols = `id, time, key_id, key_name, api, model_requested, model_used, zone, decision, reason, findings,
	policy_version, status, error, tokens_in, tokens_out, cost, duration_ms, stream, fallback, owner, team, project,
	session, tags, provider, ttfb_ms, upstream_ms, breaker_open`

func scanJournal(rows pgx.Rows) ([]Request, error) {
	defer rows.Close()
	out := []Request{}
	for rows.Next() {
		var r Request
		var findings, tags []byte
		if err := rows.Scan(&r.ID, &r.Time, &r.KeyID, &r.KeyName, &r.API, &r.ModelRequested, &r.ModelUsed, &r.Zone, &r.Decision, &r.Reason, &findings,
			&r.PolicyVersion, &r.Status, &r.Error, &r.TokensIn, &r.TokensOut, &r.Cost, &r.DurationMS, &r.Stream, &r.Fallback, &r.Owner, &r.Team, &r.Project,
			&r.Session, &tags, &r.Provider, &r.TTFBMS, &r.UpstreamMS, &r.BreakerOpen); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(findings, &r.Findings); err != nil {
			return nil, err
		}
		if string(tags) != "{}" {
			if err := json.Unmarshal(tags, &r.Tags); err != nil {
				return nil, err
			}
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) Journal(ctx context.Context, f Filter, after Cursor, limit int) ([]Request, error) {
	var w where
	w.filter(f, false)
	if after.ID != "" {
		w.conds = append(w.conds, fmt.Sprintf("(time, id) < (%s, %s)", w.arg(after.Time), w.arg(after.ID)))
	}
	q := `select ` + journalCols + ` from requests` + w.sql() + fmt.Sprintf(" order by time desc, id desc limit %d", pageLimit(limit, 100, 1000))
	rows, err := p.db.Query(ctx, q, w.args...)
	if err != nil {
		return nil, err
	}
	return scanJournal(rows)
}

// measure — показатель агрегата: выражение по журналу и столбец свёртки.
type measure struct {
	col string
	raw string
	// rollup — выражение по свёртке; пустое означает сумму столбца col.
	rollup string
}

func histRaw(cond, value string) string {
	bounds := make([]string, len(HistBounds))
	for i, b := range HistBounds {
		bounds[i] = strconv.Itoa(b)
	}
	bucket := fmt.Sprintf("width_bucket(%s, array[%s])", value, strings.Join(bounds, ","))
	parts := make([]string, HistSize)
	for i := range parts {
		parts[i] = fmt.Sprintf("count(*) filter (where %s and %s = %d)", cond, bucket, i)
	}
	return "array[" + strings.Join(parts, ",") + "]::bigint[]"
}

func histRollup(col string) string {
	parts := make([]string, HistSize)
	for i := range parts {
		parts[i] = fmt.Sprintf("coalesce(sum(%s[%d]),0)", col, i+1)
	}
	return "array[" + strings.Join(parts, ",") + "]::bigint[]"
}

func findingsRaw(class string) string {
	return fmt.Sprintf(`coalesce(sum(jsonb_array_length(jsonb_path_query_array(findings, '$[*] ? (@.class == "%s")'))),0)::bigint`, class)
}

func decisionRollup(d string) string {
	return fmt.Sprintf("coalesce(sum(requests) filter (where decision = '%s'),0)::bigint", d)
}

// measures перечислены в порядке полей Agg. Столбцы свёртки — те, у которых rollup пуст.
var measures = []measure{
	{col: "requests", raw: "count(*)"},
	{col: "errors", raw: "count(*) filter (where status >= 500)"},
	{col: "rejected", raw: "count(*) filter (where status >= 400 and status < 500 and decision <> 'block')"},
	{col: "tokens_in", raw: "coalesce(sum(tokens_in),0)::bigint"},
	{col: "tokens_out", raw: "coalesce(sum(tokens_out),0)::bigint"},
	{col: "cost", raw: "coalesce(sum(cost),0)::float8", rollup: "coalesce(sum(cost),0)::float8"},
	{col: "external", raw: "count(*) filter (where decision = 'external')", rollup: decisionRollup("external")},
	{col: "masked", raw: "count(*) filter (where decision = 'mask')", rollup: decisionRollup("mask")},
	{col: "local", raw: "count(*) filter (where decision = 'local')", rollup: decisionRollup("local")},
	{col: "blocked", raw: "count(*) filter (where decision = 'block')", rollup: decisionRollup("block")},
	{col: "fallbacks", raw: "count(*) filter (where fallback)"},
	{col: "breaker_open", raw: "count(*) filter (where breaker_open or error = 'circuit_open')"},
	{col: "answered", raw: "count(*) filter (where model_used <> '')"},
	{col: "streams", raw: "count(*) filter (where stream and ttfb_ms > 0)"},
	{col: "upstreamed", raw: "count(*) filter (where upstream_ms > 0)"},
	{col: "duration_sum", raw: "coalesce(sum(duration_ms) filter (where model_used <> ''),0)::bigint"},
	{col: "ttfb_sum", raw: "coalesce(sum(ttfb_ms) filter (where stream and ttfb_ms > 0),0)::bigint"},
	{col: "overhead_sum", raw: "coalesce(sum(greatest(duration_ms - upstream_ms, 0)) filter (where upstream_ms > 0),0)::bigint"},
	{col: "with_findings", raw: "count(*) filter (where findings <> '[]'::jsonb)"},
	{col: "f_secret", raw: findingsRaw("secret")},
	{col: "f_personal", raw: findingsRaw("personal")},
	{col: "f_internal", raw: findingsRaw("internal")},
	{col: "f_document", raw: findingsRaw("document")},
	{col: "duration_hist", raw: histRaw("model_used <> ''", "duration_ms"), rollup: histRollup("duration_hist")},
	{col: "ttfb_hist", raw: histRaw("stream and ttfb_ms > 0", "ttfb_ms"), rollup: histRollup("ttfb_hist")},
	{col: "overhead_hist", raw: histRaw("upstream_ms > 0", "greatest(duration_ms - upstream_ms, 0)"), rollup: histRollup("overhead_hist")},
}

func measureList(rollup bool) string {
	parts := make([]string, len(measures))
	for i, m := range measures {
		switch {
		case !rollup:
			parts[i] = m.raw
		case m.rollup != "":
			parts[i] = m.rollup
		default:
			parts[i] = fmt.Sprintf("coalesce(sum(%s),0)::bigint", m.col)
		}
	}
	return strings.Join(parts, ",\n\t")
}

func (a *Agg) scanTargets(hists *[3][]int64) []any {
	return []any{&a.Requests, &a.Errors, &a.Rejected, &a.TokensIn, &a.TokensOut, &a.Cost, &a.External, &a.Masked, &a.Local, &a.Blocked,
		&a.Fallbacks, &a.BreakerOpen, &a.Answered, &a.Streams, &a.Upstreamed, &a.DurationSum, &a.TTFBSum, &a.OverheadSum,
		&a.WithFindings, &a.Secret, &a.Personal, &a.Internal, &a.Docum, &hists[0], &hists[1], &hists[2]}
}

func (p *Postgres) Aggregate(ctx context.Context, q AggQuery) ([]AggRow, error) {
	rollup := q.UsesRollup()
	var w where
	table, timeCol := "requests", "time"
	if rollup {
		table, timeCol = "request_rollup", "hour"
	}
	bucket := "null::timestamptz"
	switch q.Step {
	case StepHour, StepDay, StepWeek:
		bucket = fmt.Sprintf("date_trunc('%s', %s, 'UTC')", q.Step, timeCol)
	case "":
	default:
		return nil, fmt.Errorf("неизвестный шаг %q", q.Step)
	}
	group, label := "''", "''"
	switch q.Group {
	case "":
	case GroupTeam, GroupProject, GroupProvider, GroupDecision, GroupZone:
		group = q.Group
	case GroupKey:
		group, label = "key_id", "max(key_name)"
	case GroupModel:
		group = modelExpr
		if rollup {
			group = "model"
		}
	default:
		k, ok := strings.CutPrefix(q.Group, GroupTag)
		if !ok {
			return nil, fmt.Errorf("неизвестный разрез %q", q.Group)
		}
		group = "coalesce(tags->>" + w.arg(k) + ", '')"
	}
	w.filter(q.Filter, rollup)
	sql := fmt.Sprintf("select %s, %s, %s,\n\t%s\nfrom %s%s group by 1, 2 order by 1, 2", bucket, group, label, measureList(rollup), table, w.sql())
	rows, err := p.db.Query(ctx, sql, w.args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AggRow{}
	for rows.Next() {
		var r AggRow
		var t *time.Time
		var hists [3][]int64
		if err := rows.Scan(append([]any{&t, &r.Group, &r.Label}, r.scanTargets(&hists)...)...); err != nil {
			return nil, err
		}
		if t != nil {
			r.Bucket = t.UTC()
		}
		for i, h := range []*Hist{&r.DurationHist, &r.TTFBHist, &r.OverheadHist} {
			copy(h[:], hists[i])
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) AgentSessions(ctx context.Context, f Filter, after Cursor, limit int) ([]AgentSession, error) {
	var w where
	w.conds = append(w.conds, "session <> ''")
	w.filter(f, false)
	having := ""
	if after.ID != "" {
		having = fmt.Sprintf(" having (max(time), session) < (%s, %s)", w.arg(after.Time), w.arg(after.ID))
	}
	sql := `select session, min(time), max(time), count(*), count(*) filter (where status >= 400),
		coalesce(sum(tokens_in),0)::bigint, coalesce(sum(tokens_out),0)::bigint, coalesce(sum(cost),0)::float8,
		coalesce(sum(duration_ms),0)::bigint, max(key_name), max(team), max(project),
		array_agg(distinct ` + modelExpr + ` order by ` + modelExpr + `),
		max(case decision when 'block' then 4 when 'local' then 3 when 'mask' then 2 when 'external' then 1 else 0 end)
		from requests` + w.sql() + ` group by session` + having +
		fmt.Sprintf(" order by max(time) desc, session desc limit %d", pageLimit(limit, 50, 200))
	rows, err := p.db.Query(ctx, sql, w.args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgentSession{}
	for rows.Next() {
		var s AgentSession
		var rank int
		if err := rows.Scan(&s.ID, &s.Started, &s.Last, &s.Steps, &s.Errors, &s.TokensIn, &s.TokensOut, &s.Cost, &s.DurationMS,
			&s.KeyName, &s.Team, &s.Project, &s.Models, &rank); err != nil {
			return nil, err
		}
		s.Decision = decisionByRank[rank]
		out = append(out, s)
	}
	return out, rows.Err()
}

func (p *Postgres) Facets(ctx context.Context, from time.Time, team string) (Facets, error) {
	f := Facets{Keys: []Facet{}}
	list := func(col string, dst *[]string) error {
		rows, err := p.db.Query(ctx, `select distinct `+col+` from request_rollup where hour >= $1 and ($2 = '' or team = $2) and `+col+` <> '' order by 1 limit 500`, from, team)
		if err != nil {
			return err
		}
		*dst, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	}
	for col, dst := range map[string]*[]string{"team": &f.Teams, "project": &f.Projects, "model": &f.Models, "provider": &f.Providers} {
		if err := list(col, dst); err != nil {
			return f, err
		}
	}
	rows, err := p.db.Query(ctx, `select key_id, max(key_name) from request_rollup where hour >= $1 and ($2 = '' or team = $2) group by 1 order by 2, 1 limit 500`, from, team)
	if err != nil {
		return f, err
	}
	defer rows.Close()
	for rows.Next() {
		var k Facet
		if err := rows.Scan(&k.Value, &k.Label); err != nil {
			return f, err
		}
		f.Keys = append(f.Keys, k)
	}
	if err := rows.Err(); err != nil {
		return f, err
	}
	tagRows, err := p.db.Query(ctx, `select distinct k from requests, jsonb_object_keys(tags) k
		where time >= $1 and tags <> '{}'::jsonb and ($2 = '' or team = $2) order by 1 limit 200`, from, team)
	if err != nil {
		return f, err
	}
	f.TagKeys, err = pgx.CollectRows(tagRows, pgx.RowTo[string])
	return f, err
}

// rollupDims — разрезы свёртки и их выражения по журналу.
var rollupDims = [][2]string{
	{"hour", "date_trunc('hour', time, 'UTC')"}, {"team", "team"}, {"project", "project"}, {"key_id", "key_id"},
	{"model", modelExpr}, {"provider", "provider"}, {"zone", "zone"}, {"decision", "decision"},
}

// RefreshRollup заменяет строки свёртки за часы [from, to) заново посчитанными
// в одной транзакции: читатель видит либо старые строки, либо новые.
func (p *Postgres) RefreshRollup(ctx context.Context, from, to time.Time) error {
	from, to = from.UTC().Truncate(time.Hour), to.UTC()
	var cols, exprs, groups []string
	for i, d := range rollupDims {
		cols, exprs, groups = append(cols, d[0]), append(exprs, d[1]), append(groups, strconv.Itoa(i+1))
	}
	cols, exprs = append(cols, "key_name"), append(exprs, "max(key_name)")
	for _, m := range measures {
		if m.rollup == "" || strings.HasSuffix(m.col, "_hist") || m.col == "cost" {
			cols, exprs = append(cols, m.col), append(exprs, m.raw)
		}
	}
	insert := fmt.Sprintf("insert into request_rollup(%s)\nselect %s\nfrom requests where time >= $1 and time < $2 group by %s",
		strings.Join(cols, ", "), strings.Join(exprs, ",\n\t"), strings.Join(groups, ", "))
	// Долгий пересчёт идёт по суткам, чтобы транзакции оставались короткими.
	for start := from; start.Before(to); start = start.Add(24 * time.Hour) {
		end := start.Add(24 * time.Hour)
		if end.After(to) {
			end = to
		}
		tx, err := p.db.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `delete from request_rollup where hour >= $1 and hour < $2`, start, end); err == nil {
			_, err = tx.Exec(ctx, insert, start, end)
		}
		if err != nil {
			tx.Rollback(ctx)
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (p *Postgres) RollupThrough(ctx context.Context) (time.Time, error) {
	var t time.Time
	err := p.db.QueryRow(ctx, `select through from rollup_state`).Scan(&t)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, nil
	}
	return t.UTC(), err
}

func (p *Postgres) SetRollupThrough(ctx context.Context, t time.Time) error {
	_, err := p.db.Exec(ctx, `insert into rollup_state(id, through) values(true, $1) on conflict (id) do update set through = excluded.through`, t)
	return err
}

func (p *Postgres) FirstRequestTime(ctx context.Context) (time.Time, error) {
	var t *time.Time
	if err := p.db.QueryRow(ctx, `select min(time) from requests`).Scan(&t); err != nil || t == nil {
		return time.Time{}, err
	}
	return t.UTC(), nil
}

// pgLead держит блокировку уровня сеанса на отдельном соединении. Если
// соединение или экземпляр пропадают, PostgreSQL снимает блокировку сам.
type pgLead struct {
	conn *pgxpool.Conn
	key  int64
}

func (l *pgLead) Alive(ctx context.Context) bool { return l.conn.Ping(ctx) == nil }

func (l *pgLead) Release() {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := l.conn.Exec(ctx, `select pg_advisory_unlock($1)`, l.key); err != nil {
		// Снять блокировку не удалось: соединение закрывается, и она снимается вместе с ним.
		l.conn.Conn().Close(ctx)
	}
	l.conn.Release()
}

func (p *Postgres) TryLead(ctx context.Context, name string) (Lead, bool, error) {
	h := fnv.New32a()
	h.Write([]byte(name))
	key := int64(migrateLock)<<32 | int64(h.Sum32())
	conn, err := p.db.Acquire(ctx)
	if err != nil {
		return nil, false, err
	}
	var ok bool
	if err := conn.QueryRow(ctx, `select pg_try_advisory_lock($1)`, key).Scan(&ok); err != nil || !ok {
		conn.Release()
		return nil, false, err
	}
	return &pgLead{conn: conn, key: key}, true, nil
}

const ruleCols = `id, name, kind, enabled, team, scope, subject, period, model, threshold, window_min, min_requests,
	cooldown_min, webhook_url, webhook_secret, created_at, created_by`

func scanRule(row pgx.Row) (AlertRule, error) {
	var r AlertRule
	err := row.Scan(&r.ID, &r.Name, &r.Kind, &r.Enabled, &r.Team, &r.Scope, &r.Subject, &r.Period, &r.Model, &r.Threshold, &r.WindowMin,
		&r.MinRequests, &r.CooldownMin, &r.WebhookURL, &r.WebhookSecret, &r.CreatedAt, &r.CreatedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

func (p *Postgres) CreateAlertRule(ctx context.Context, r AlertRule) error {
	_, err := p.db.Exec(ctx, `insert into alert_rules(`+ruleCols+`) values($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)`,
		r.ID, r.Name, r.Kind, r.Enabled, r.Team, r.Scope, r.Subject, r.Period, r.Model, r.Threshold, r.WindowMin, r.MinRequests,
		r.CooldownMin, r.WebhookURL, r.WebhookSecret, r.CreatedAt, r.CreatedBy)
	return err
}

func (p *Postgres) UpdateAlertRule(ctx context.Context, r AlertRule) error {
	tag, err := p.db.Exec(ctx, `update alert_rules set name=$2, kind=$3, enabled=$4, team=$5, scope=$6, subject=$7, period=$8, model=$9,
		threshold=$10, window_min=$11, min_requests=$12, cooldown_min=$13, webhook_url=$14, webhook_secret=$15 where id=$1`,
		r.ID, r.Name, r.Kind, r.Enabled, r.Team, r.Scope, r.Subject, r.Period, r.Model, r.Threshold, r.WindowMin, r.MinRequests,
		r.CooldownMin, r.WebhookURL, r.WebhookSecret)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (p *Postgres) DeleteAlertRule(ctx context.Context, id string) error {
	tag, err := p.db.Exec(ctx, `delete from alert_rules where id=$1`, id)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (p *Postgres) AlertRuleByID(ctx context.Context, id string) (AlertRule, error) {
	return scanRule(p.db.QueryRow(ctx, `select `+ruleCols+` from alert_rules where id=$1`, id))
}

func (p *Postgres) ListAlertRules(ctx context.Context) ([]AlertRule, error) {
	rows, err := p.db.Query(ctx, `select `+ruleCols+` from alert_rules order by created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AlertRule{}
	for rows.Next() {
		r, err := scanRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

const eventCols = `id, rule_id, rule_name, kind, team, fired_at, subject, value, threshold, message, dedup_key,
	delivery, attempts, next_attempt, last_error, delivered_at`

func scanEvents(rows pgx.Rows) ([]AlertEvent, error) {
	defer rows.Close()
	out := []AlertEvent{}
	for rows.Next() {
		var e AlertEvent
		if err := rows.Scan(&e.ID, &e.RuleID, &e.RuleName, &e.Kind, &e.Team, &e.FiredAt, &e.Subject, &e.Value, &e.Threshold, &e.Message,
			&e.DedupKey, &e.Delivery, &e.Attempts, &e.NextAttempt, &e.LastError, &e.DeliveredAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (p *Postgres) InsertAlertEvent(ctx context.Context, e AlertEvent) (bool, error) {
	tag, err := p.db.Exec(ctx, `insert into alert_events(`+eventCols+`) values($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)
		on conflict (dedup_key) do nothing`,
		e.ID, e.RuleID, e.RuleName, e.Kind, e.Team, e.FiredAt, e.Subject, e.Value, e.Threshold, e.Message, e.DedupKey,
		e.Delivery, e.Attempts, e.NextAttempt, e.LastError, e.DeliveredAt)
	return err == nil && tag.RowsAffected() == 1, err
}

func (p *Postgres) ListAlertEvents(ctx context.Context, team, ruleID string, after Cursor, limit int) ([]AlertEvent, error) {
	var w where
	if team != "" {
		w.add("team = $%d", team)
	}
	if ruleID != "" {
		w.add("rule_id = $%d", ruleID)
	}
	if after.ID != "" {
		w.conds = append(w.conds, fmt.Sprintf("(fired_at, id) < (%s, %s)", w.arg(after.Time), w.arg(after.ID)))
	}
	rows, err := p.db.Query(ctx, `select `+eventCols+` from alert_events`+w.sql()+
		fmt.Sprintf(" order by fired_at desc, id desc limit %d", pageLimit(limit, 50, 500)), w.args...)
	if err != nil {
		return nil, err
	}
	return scanEvents(rows)
}

func (p *Postgres) PendingAlertEvents(ctx context.Context, now time.Time, limit int) ([]AlertEvent, error) {
	rows, err := p.db.Query(ctx, `select `+eventCols+` from alert_events where delivery = 'pending' and (next_attempt is null or next_attempt <= $1)
		order by next_attempt nulls first limit $2`, now, limit)
	if err != nil {
		return nil, err
	}
	return scanEvents(rows)
}

func (p *Postgres) SaveDelivery(ctx context.Context, e AlertEvent) error {
	_, err := p.db.Exec(ctx, `update alert_events set delivery=$2, attempts=$3, next_attempt=$4, last_error=$5, delivered_at=$6 where id=$1`,
		e.ID, e.Delivery, e.Attempts, e.NextAttempt, e.LastError, e.DeliveredAt)
	return err
}
