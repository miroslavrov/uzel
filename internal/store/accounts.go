package store

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// ErrConflict — запись с таким именем уже есть либо документ успели изменить.
var ErrConflict = errors.New("конфликт")

const (
	RoleAdmin = "admin"
	// RoleSecurity — офицер безопасности: политика, журнал, действия в панели, отзыв ключей.
	RoleSecurity = "security"
	// RoleLead — руководитель команды: ключи, расходы и журнал своей команды.
	RoleLead   = "lead"
	RoleViewer = "viewer"
)

// User — учётная запись панели.
type User struct {
	ID    string `json:"id"`
	Login string `json:"login"`
	Name  string `json:"name"`
	Role  string `json:"role"`
	// Team — команда руководителя; у остальных ролей пусто.
	Team         string    `json:"team"`
	PasswordHash string    `json:"-"`
	Disabled     bool      `json:"disabled"`
	CreatedAt    time.Time `json:"created_at"`
}

// Session — сеанс панели. Hash — хеш токена обновления.
type Session struct {
	ID        string
	UserID    string
	Hash      string
	CreatedAt time.Time
	ExpiresAt time.Time
}

// Doc — документ настроек с номером версии.
type Doc struct {
	Value   []byte
	Version int
}

// Event — действие в панели.
type Event struct {
	ID     string    `json:"id"`
	Time   time.Time `json:"time"`
	Actor  string    `json:"actor"`
	Action string    `json:"action"`
	Target string    `json:"target"`
	Status int       `json:"status"`
}

// Accounts — учётные записи, сеансы, настройки и действия администраторов.
type Accounts interface {
	CreateUser(ctx context.Context, u User) error
	UserByLogin(ctx context.Context, login string) (User, error)
	UserByID(ctx context.Context, id string) (User, error)
	ListUsers(ctx context.Context) ([]User, error)
	UpdateUser(ctx context.Context, u User) error
	DeleteUser(ctx context.Context, id string) error

	CreateSession(ctx context.Context, s Session) error
	SessionByHash(ctx context.Context, hash string) (Session, error)
	DeleteSession(ctx context.Context, id string) error
	// DeleteUserSessions удаляет сеансы пользователя, кроме сеанса except.
	DeleteUserSessions(ctx context.Context, userID, except string) error

	// GetDoc возвращает документ настроек; ErrNotFound, если его ещё нет.
	GetDoc(ctx context.Context, name string) (Doc, error)
	// PutDoc записывает документ, если его версия равна expect (0 — документа
	// ещё нет), и возвращает новую версию. Иначе ErrConflict.
	PutDoc(ctx context.Context, name string, value []byte, expect int) (int, error)

	InsertEvent(ctx context.Context, e Event) error
	ListEvents(ctx context.Context, limit int) ([]Event, error)
}

// ---- память ----

type memAccounts struct {
	users    map[string]User
	sessions map[string]Session
	docs     map[string]Doc
	events   []Event
}

func (m *Memory) acc() *memAccounts {
	if m.accounts == nil {
		m.accounts = &memAccounts{users: map[string]User{}, sessions: map[string]Session{}, docs: map[string]Doc{}}
	}
	return m.accounts
}

func (m *Memory) CreateUser(_ context.Context, u User) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.acc()
	for _, x := range a.users {
		if strings.EqualFold(x.Login, u.Login) {
			return ErrConflict
		}
	}
	a.users[u.ID] = u
	return nil
}

func (m *Memory) UserByLogin(_ context.Context, login string) (User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, x := range m.acc().users {
		if strings.EqualFold(x.Login, login) {
			return x, nil
		}
	}
	return User{}, ErrNotFound
}

func (m *Memory) UserByID(_ context.Context, id string) (User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.acc().users[id]
	if !ok {
		return u, ErrNotFound
	}
	return u, nil
}

func (m *Memory) ListUsers(context.Context) ([]User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []User{}
	for _, u := range m.acc().users {
		out = append(out, u)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

func (m *Memory) UpdateUser(_ context.Context, u User) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.acc()
	if _, ok := a.users[u.ID]; !ok {
		return ErrNotFound
	}
	a.users[u.ID] = u
	return nil
}

func (m *Memory) DeleteUser(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.acc()
	if _, ok := a.users[id]; !ok {
		return ErrNotFound
	}
	delete(a.users, id)
	m.cab().dropUser(id)
	for sid, s := range a.sessions {
		if s.UserID == id {
			delete(a.sessions, sid)
		}
	}
	return nil
}

func (m *Memory) CreateSession(_ context.Context, s Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.acc().sessions[s.ID] = s
	return nil
}

func (m *Memory) SessionByHash(_ context.Context, hash string) (Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.acc().sessions {
		if s.Hash == hash {
			return s, nil
		}
	}
	return Session{}, ErrNotFound
}

func (m *Memory) DeleteSession(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.acc().sessions, id)
	return nil
}

func (m *Memory) DeleteUserSessions(_ context.Context, userID, except string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.acc()
	for id, s := range a.sessions {
		if s.UserID == userID && id != except {
			delete(a.sessions, id)
		}
	}
	return nil
}

func (m *Memory) GetDoc(_ context.Context, name string) (Doc, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.acc().docs[name]
	if !ok {
		return d, ErrNotFound
	}
	return d, nil
}

func (m *Memory) PutDoc(_ context.Context, name string, value []byte, expect int) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.acc()
	if a.docs[name].Version != expect {
		return 0, ErrConflict
	}
	a.docs[name] = Doc{Value: append([]byte(nil), value...), Version: expect + 1}
	return expect + 1, nil
}

func (m *Memory) InsertEvent(_ context.Context, e Event) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.acc().events = append(m.acc().events, e)
	return nil
}

func (m *Memory) ListEvents(_ context.Context, limit int) ([]Event, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ev := m.acc().events
	out := []Event{}
	for i := len(ev) - 1; i >= 0 && len(out) < limit; i-- {
		out = append(out, ev[i])
	}
	return out, nil
}

// ---- PostgreSQL ----

func conflict(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return ErrConflict
	}
	return err
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

const userCols = `id, login, name, role, password_hash, disabled, created_at, team`

func scanUser(row pgx.Row) (User, error) {
	var u User
	err := row.Scan(&u.ID, &u.Login, &u.Name, &u.Role, &u.PasswordHash, &u.Disabled, &u.CreatedAt, &u.Team)
	return u, notFound(err)
}

func (p *Postgres) CreateUser(ctx context.Context, u User) error {
	_, err := p.db.Exec(ctx, `insert into users(`+userCols+`) values($1,$2,$3,$4,$5,$6,$7,$8)`,
		u.ID, u.Login, u.Name, u.Role, u.PasswordHash, u.Disabled, u.CreatedAt, u.Team)
	return conflict(err)
}

func (p *Postgres) UserByLogin(ctx context.Context, login string) (User, error) {
	return scanUser(p.db.QueryRow(ctx, `select `+userCols+` from users where lower(login) = lower($1)`, login))
}

func (p *Postgres) UserByID(ctx context.Context, id string) (User, error) {
	return scanUser(p.db.QueryRow(ctx, `select `+userCols+` from users where id = $1`, id))
}

func (p *Postgres) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := p.db.Query(ctx, `select `+userCols+` from users order by created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (p *Postgres) UpdateUser(ctx context.Context, u User) error {
	tag, err := p.db.Exec(ctx, `update users set name=$2, role=$3, password_hash=$4, disabled=$5, team=$6 where id=$1`,
		u.ID, u.Name, u.Role, u.PasswordHash, u.Disabled, u.Team)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (p *Postgres) DeleteUser(ctx context.Context, id string) error {
	tag, err := p.db.Exec(ctx, `delete from users where id=$1`, id)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (p *Postgres) CreateSession(ctx context.Context, s Session) error {
	// Заодно убираются просроченные сеансы.
	if _, err := p.db.Exec(ctx, `delete from sessions where expires_at < now()`); err != nil {
		return err
	}
	_, err := p.db.Exec(ctx, `insert into sessions(id, user_id, hash, created_at, expires_at) values($1,$2,$3,$4,$5)`,
		s.ID, s.UserID, s.Hash, s.CreatedAt, s.ExpiresAt)
	return err
}

func (p *Postgres) SessionByHash(ctx context.Context, hash string) (Session, error) {
	var s Session
	err := p.db.QueryRow(ctx, `select id, user_id, hash, created_at, expires_at from sessions where hash=$1`, hash).
		Scan(&s.ID, &s.UserID, &s.Hash, &s.CreatedAt, &s.ExpiresAt)
	return s, notFound(err)
}

func (p *Postgres) DeleteSession(ctx context.Context, id string) error {
	_, err := p.db.Exec(ctx, `delete from sessions where id=$1`, id)
	return err
}

func (p *Postgres) DeleteUserSessions(ctx context.Context, userID, except string) error {
	_, err := p.db.Exec(ctx, `delete from sessions where user_id=$1 and id <> $2`, userID, except)
	return err
}

func (p *Postgres) GetDoc(ctx context.Context, name string) (Doc, error) {
	var d Doc
	err := p.db.QueryRow(ctx, `select value, version from settings where name=$1`, name).Scan(&d.Value, &d.Version)
	return d, notFound(err)
}

func (p *Postgres) PutDoc(ctx context.Context, name string, value []byte, expect int) (int, error) {
	var tag pgconn.CommandTag
	var err error
	if expect == 0 {
		tag, err = p.db.Exec(ctx, `insert into settings(name, value, version) values($1,$2::jsonb,1) on conflict (name) do nothing`, name, string(value))
	} else {
		tag, err = p.db.Exec(ctx, `update settings set value=$2::jsonb, version=version+1, updated_at=now() where name=$1 and version=$3`, name, string(value), expect)
	}
	if err != nil {
		return 0, err
	}
	if tag.RowsAffected() == 0 {
		return 0, ErrConflict
	}
	return expect + 1, nil
}

func (p *Postgres) InsertEvent(ctx context.Context, e Event) error {
	_, err := p.db.Exec(ctx, `insert into events(id, time, actor, action, target, status) values($1,$2,$3,$4,$5,$6)`,
		e.ID, e.Time, e.Actor, e.Action, e.Target, e.Status)
	return err
}

func (p *Postgres) ListEvents(ctx context.Context, limit int) ([]Event, error) {
	rows, err := p.db.Query(ctx, `select id, time, actor, action, target, status from events order by time desc limit $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.ID, &e.Time, &e.Actor, &e.Action, &e.Target, &e.Status); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
