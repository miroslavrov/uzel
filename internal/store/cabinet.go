package store

import (
	"context"
	"time"
)

// RoleDeveloper — сотрудник: видит и меняет только свои ключи, запросы и заявки.
const RoleDeveloper = "developer"

// Profile — сведения о входе и пределы учётной записи. У записи без профиля
// все поля нулевые.
type Profile struct {
	UserID string `json:"-"`
	// MustChange: пароль временный, до его смены доступен только профиль.
	MustChange bool `json:"must_change"`
	// TOTPSecret — секрет второго фактора; наружу не отдаётся.
	TOTPSecret  string `json:"-"`
	TOTPEnabled bool   `json:"totp_enabled"`
	// TOTPStep — последний принятый шаг времени: один код не принимается дважды.
	TOTPStep int64 `json:"-"`
	// BackupCodes — хеши неиспользованных резервных кодов.
	BackupCodes []string `json:"-"`
	// Models — модели, разрешённые сотруднику. Пустой список — ни одной:
	// доступ открывает приглашающий или одобренная заявка.
	Models []string `json:"models"`
	// MaxRPM — наибольший предел запросов в минуту для ключа сотрудника; 0 — без ограничения.
	MaxRPM int `json:"max_rpm"`
	// MaxKeys — сколько действующих ключей сотрудник может выпустить сам.
	MaxKeys    int        `json:"max_keys"`
	PasswordAt *time.Time `json:"password_at,omitempty"`
}

// Allows сообщает, разрешена ли сотруднику модель.
func (p Profile) Allows(model string) bool {
	for _, m := range p.Models {
		if m == model {
			return true
		}
	}
	return false
}

// Invite — одноразовая ссылка, по которой сотрудник сам задаёт пароль.
type Invite struct {
	ID        string
	UserID    string
	Hash      string
	CreatedBy string
	CreatedAt time.Time
	ExpiresAt time.Time
	UsedAt    *time.Time
}

// SessionInfo — сеанс входа, как его видит владелец.
type SessionInfo struct {
	ID        string    `json:"id"`
	Agent     string    `json:"agent"`
	IP        string    `json:"ip"`
	StartedAt time.Time `json:"started_at"`
	SeenAt    time.Time `json:"seen_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Виды и состояния заявок.
const (
	ClaimKey    = "key"
	ClaimModel  = "model"
	ClaimRPM    = "rpm"
	ClaimBudget = "budget"

	ClaimPending   = "pending"
	ClaimApproved  = "approved"
	ClaimRejected  = "rejected"
	ClaimCancelled = "cancelled"
	ClaimExpired   = "expired"
)

// ClaimParams — что именно просит сотрудник. Заполнены поля своего вида заявки.
type ClaimParams struct {
	// Новый ключ.
	Name   string   `json:"name,omitempty"`
	Models []string `json:"models,omitempty"`
	Days   int      `json:"days,omitempty"`
	// Доступ к модели.
	Model string `json:"model,omitempty"`
	// Предел запросов в минуту (для нового ключа и для повышения предела).
	RPM int `json:"rpm,omitempty"`
	// Месячный бюджет в рублях.
	Limit float64 `json:"limit,omitempty"`
}

// Claim — заявка сотрудника.
type Claim struct {
	ID        string      `json:"id"`
	UserID    string      `json:"user_id"`
	Login     string      `json:"login"`
	Team      string      `json:"team"`
	Kind      string      `json:"kind"`
	Params    ClaimParams `json:"params"`
	Reason    string      `json:"reason"`
	Status    string      `json:"status"`
	CreatedAt time.Time   `json:"created_at"`
	ExpiresAt time.Time   `json:"expires_at"`
	DecidedBy string      `json:"decided_by,omitempty"`
	DecidedAt *time.Time  `json:"decided_at,omitempty"`
	Comment   string      `json:"comment,omitempty"`
	// Result — что изменилось при одобрении, словами.
	Result string `json:"result,omitempty"`
}

// ClaimStep — шаг заявки.
type ClaimStep struct {
	ID      string    `json:"id"`
	ClaimID string    `json:"claim_id"`
	Time    time.Time `json:"time"`
	Actor   string    `json:"actor"`
	Action  string    `json:"action"`
	Comment string    `json:"comment,omitempty"`
}

// ClaimFilter отбирает заявки: одного сотрудника, одной команды, в одном состоянии.
type ClaimFilter struct {
	UserID string
	Team   string
	Status string
	Limit  int
}

// Notice — уведомление в панели. Содержимого запросов в нём нет.
type Notice struct {
	ID     string    `json:"id"`
	UserID string    `json:"-"`
	Time   time.Time `json:"time"`
	Kind   string    `json:"kind"`
	Title  string    `json:"title"`
	Body   string    `json:"body"`
	Link   string    `json:"link,omitempty"`
	// Dedupe — признак, по которому одно и то же уведомление не создаётся дважды.
	Dedupe string     `json:"-"`
	ReadAt *time.Time `json:"read_at,omitempty"`
}

// OwnedKey — ключ вместе с учётной записью владельца.
type OwnedKey struct {
	Key
	UserID string `json:"user_id"`
}

// CacheDay — учёт кэша ответов за день по одной модели.
type CacheDay struct {
	Day    string  `json:"day"`
	Model  string  `json:"model"`
	Hits   int     `json:"hits"`
	Misses int     `json:"misses"`
	Saved  float64 `json:"saved"`
}

// Cabinet — хранилище личного кабинета: профили, приглашения, сеансы,
// владельцы ключей, заявки, уведомления и учёт кэша.
type Cabinet interface {
	// Profile возвращает профиль; у записи без профиля он пустой.
	Profile(ctx context.Context, userID string) (Profile, error)
	SaveProfile(ctx context.Context, p Profile) error

	CreateInvite(ctx context.Context, i Invite) error
	InviteByHash(ctx context.Context, hash string) (Invite, error)
	// UseInvite гасит приглашение. Уже использованное возвращает ErrNotFound.
	UseInvite(ctx context.Context, id string, at time.Time) error
	DeleteUserInvites(ctx context.Context, userID string) error

	// SetSessionMeta дописывает к сеансу сведения для списка сеансов.
	SetSessionMeta(ctx context.Context, id, agent, ip string, startedAt time.Time) error
	ListSessions(ctx context.Context, userID string) ([]SessionInfo, error)

	SetKeyUser(ctx context.Context, keyID, userID string) error
	// KeysOfUser возвращает ключи сотрудника, включая отозванные.
	KeysOfUser(ctx context.Context, userID string) ([]Key, error)
	// OwnedKeys возвращает все ключи, у которых есть владелец-сотрудник.
	OwnedKeys(ctx context.Context) ([]OwnedKey, error)
	// ListRequestsByKeys — журнал по набору ключей; пустой набор даёт пустой ответ.
	ListRequestsByKeys(ctx context.Context, keyIDs []string, f RequestFilter) ([]Request, error)
	StatsByKeys(ctx context.Context, keyIDs []string, from, to time.Time) (Stats, error)

	CreateClaim(ctx context.Context, c Claim) error
	ClaimByID(ctx context.Context, id string) (Claim, error)
	ListClaims(ctx context.Context, f ClaimFilter) ([]Claim, error)
	// DecideClaim переводит заявку из состояния pending в новое. Если заявка
	// уже не ждёт решения, возвращает ErrConflict.
	DecideClaim(ctx context.Context, c Claim) error
	// ExpireClaims помечает просроченные заявки и возвращает их.
	ExpireClaims(ctx context.Context, now time.Time) ([]Claim, error)
	AddClaimStep(ctx context.Context, s ClaimStep) error
	ClaimSteps(ctx context.Context, claimID string) ([]ClaimStep, error)

	// AddNotice создаёт уведомление. Возвращает false, если такое уже есть.
	AddNotice(ctx context.Context, n Notice) (bool, error)
	ListNotices(ctx context.Context, userID string, limit int, before time.Time) ([]Notice, error)
	UnreadNotices(ctx context.Context, userID string) (int, error)
	// ReadNotices отмечает уведомления прочитанными; пустой перечень — все.
	ReadNotices(ctx context.Context, userID string, ids []string, at time.Time) error

	AddCacheStat(ctx context.Context, day time.Time, model string, hit bool, saved float64) error
	CacheStats(ctx context.Context, from time.Time) ([]CacheDay, error)
}
