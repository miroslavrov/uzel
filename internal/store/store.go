// Package store — хранилище ключей, политики и журнала запросов.
package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/miroslavrov/uzel/internal/policy"
)

// ErrNotFound возвращается, когда запись не найдена.
var ErrNotFound = errors.New("не найдено")

// Key — виртуальный ключ. Сам ключ не хранится, только его хеш.
type Key struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Owner   string `json:"owner"`
	Team    string `json:"team"`
	Project string `json:"project"`
	// RPM — предел запросов в минуту, 0 — без ограничения.
	RPM       int        `json:"rpm"`
	Prefix    string     `json:"prefix"`
	Hash      string     `json:"-"`
	Models    []string   `json:"models"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
}

// Active сообщает, действует ли ключ в указанный момент.
func (k Key) Active(now time.Time) bool {
	return k.RevokedAt == nil && (k.ExpiresAt == nil || now.Before(*k.ExpiresAt))
}

// Allows сообщает, разрешена ли ключу модель. Пустой список разрешает все модели.
func (k Key) Allows(model string) bool {
	if len(k.Models) == 0 {
		return true
	}
	for _, m := range k.Models {
		if m == model {
			return true
		}
	}
	return false
}

// Request — запись журнала. Содержимое запроса и ответа в журнал не попадает.
type Request struct {
	ID             string           `json:"id"`
	Time           time.Time        `json:"time"`
	KeyID          string           `json:"key_id"`
	KeyName        string           `json:"key_name"`
	Owner          string           `json:"owner"`
	Team           string           `json:"team"`
	Project        string           `json:"project"`
	API            string           `json:"api"`
	ModelRequested string           `json:"model_requested"`
	ModelUsed      string           `json:"model_used"`
	Zone           string           `json:"zone"`
	Decision       string           `json:"decision"`
	Reason         string           `json:"reason"`
	Findings       []policy.Finding `json:"findings"`
	PolicyVersion  int              `json:"policy_version"`
	Status         int              `json:"status"`
	Error          string           `json:"error,omitempty"`
	TokensIn       int              `json:"tokens_in"`
	TokensOut      int              `json:"tokens_out"`
	Cost           float64          `json:"cost"`
	DurationMS     int              `json:"duration_ms"`
	Stream         bool             `json:"stream"`
	Fallback       bool             `json:"fallback"`
	// Поля аналитики (analytics.go): сеанс и метки из заголовков клиента,
	// поставщик модели и составляющие задержки.
	Session     string            `json:"session,omitempty"`
	Tags        map[string]string `json:"tags,omitempty"`
	Provider    string            `json:"provider,omitempty"`
	TTFBMS      int               `json:"ttfb_ms,omitempty"`
	UpstreamMS  int               `json:"upstream_ms,omitempty"`
	BreakerOpen bool              `json:"breaker_open,omitempty"`
}

// RequestFilter — отбор записей журнала.
type RequestFilter struct {
	KeyID    string
	Decision string
	// Team оставляет записи одной команды; пустая строка — все.
	Team   string
	Limit  int
	Before time.Time
}

// PolicyVersion — сохранённая версия политики.
type PolicyVersion struct {
	Policy    policy.Policy `json:"policy"`
	CreatedAt time.Time     `json:"created_at"`
	Author    string        `json:"author"`
}

// Области действия бюджета.
const (
	ScopeGlobal  = "global"
	ScopeKey     = "key"
	ScopeOwner   = "owner"
	ScopeTeam    = "team"
	ScopeProject = "project"
)

// Budget — предел расходов в рублях за период для области: всей установки,
// ключа, владельца, команды или проекта.
type Budget struct {
	ID        string    `json:"id"`
	Scope     string    `json:"scope"`
	Subject   string    `json:"subject"`
	Period    string    `json:"period"` // day или month
	Limit     float64   `json:"limit"`
	CreatedAt time.Time `json:"created_at"`
}

// PeriodStart возвращает начало текущего периода бюджета (по UTC).
func (b Budget) PeriodStart(now time.Time) time.Time {
	now = now.UTC()
	if b.Period == "day" {
		return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	}
	return time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// AppliesTo сообщает, относится ли бюджет к запросам ключа.
func (b Budget) AppliesTo(k Key) bool {
	switch b.Scope {
	case ScopeGlobal:
		return true
	case ScopeKey:
		return b.Subject == k.ID
	case ScopeOwner:
		return b.Subject != "" && b.Subject == k.Owner
	case ScopeTeam:
		return b.Subject != "" && b.Subject == k.Team
	case ScopeProject:
		return b.Subject != "" && b.Subject == k.Project
	}
	return false
}

// Totals — суммарные показатели.
type Totals struct {
	Requests  int     `json:"requests"`
	TokensIn  int     `json:"tokens_in"`
	TokensOut int     `json:"tokens_out"`
	Cost      float64 `json:"cost"`
}

// Group — показатели по одному значению разреза (модель, ключ, команда и так далее).
type Group struct {
	Name string `json:"name"`
	Totals
}

// Day — показатели за сутки (по UTC) с разбивкой по решениям.
type Day struct {
	Date string `json:"date"`
	Totals
	External int `json:"external"`
	Mask     int `json:"mask"`
	Local    int `json:"local"`
	Block    int `json:"block"`
}

// Stats — сводка для панели за период.
type Stats struct {
	Total     Totals         `json:"total"`
	Decisions map[string]int `json:"decisions"`
	Classes   map[string]int `json:"classes"` // число запросов со срабатыванием по классам данных
	Days      []Day          `json:"days"`
	Models    []Group        `json:"models"`
	Keys      []Group        `json:"keys"`
	Owners    []Group        `json:"owners"`
	Teams     []Group        `json:"teams"`
	Projects  []Group        `json:"projects"`
}

// Store — интерфейс хранилища. Реализации: PostgreSQL и память (для тестов и стенда).
type Store interface {
	CreateKey(ctx context.Context, k Key) error
	KeyByHash(ctx context.Context, hash string) (Key, error)
	ListKeys(ctx context.Context) ([]Key, error)
	RevokeKey(ctx context.Context, id string) error

	InsertRequest(ctx context.Context, r Request) error
	// InsertRequests вставляет пачку записей журнала одним обращением.
	// Запись с уже существующим идентификатором пропускается, поэтому
	// пачку можно безопасно вставлять повторно.
	InsertRequests(ctx context.Context, batch []Request) error
	ListRequests(ctx context.Context, f RequestFilter) ([]Request, error)

	SavePolicy(ctx context.Context, p policy.Policy, author string) (int, error)
	LatestPolicy(ctx context.Context) (PolicyVersion, error)
	ListPolicies(ctx context.Context) ([]PolicyVersion, error)

	CreateBudget(ctx context.Context, b Budget) error
	ListBudgets(ctx context.Context) ([]Budget, error)
	DeleteBudget(ctx context.Context, id string) error
	// Spend возвращает расходы области с указанного момента.
	Spend(ctx context.Context, scope, subject string, from time.Time) (float64, error)
	// Stats возвращает сводку за период [from, to). Непустая team
	// оставляет в сводке запросы одной команды.
	Stats(ctx context.Context, from, to time.Time, team string) (Stats, error)

	// Ping проверяет, что хранилище отвечает.
	Accounts
	// Analytics — журнал по курсору, агрегаты, сеансы и оповещения (analytics.go).
	Analytics
	Cabinet

	Ping(ctx context.Context) error
	Close()
}

// NewID возвращает случайный идентификатор.
func NewID() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// NewSecret создаёт виртуальный ключ и возвращает его вместе с отображаемым началом.
func NewSecret() (secret, prefix string) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	secret = "uz_" + hex.EncodeToString(b)
	return secret, secret[:9]
}

// HashSecret возвращает хеш ключа для хранения и поиска.
func HashSecret(secret string) string {
	h := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(h[:])
}
