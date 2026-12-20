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
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Owner     string     `json:"owner"`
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
}

// RequestFilter — отбор записей журнала.
type RequestFilter struct {
	KeyID    string
	Decision string
	Limit    int
	Before   time.Time
}

// PolicyVersion — сохранённая версия политики.
type PolicyVersion struct {
	Policy    policy.Policy `json:"policy"`
	CreatedAt time.Time     `json:"created_at"`
	Author    string        `json:"author"`
}

// Store — интерфейс хранилища. Реализации: PostgreSQL и память (для тестов и стенда).
type Store interface {
	CreateKey(ctx context.Context, k Key) error
	KeyByHash(ctx context.Context, hash string) (Key, error)
	ListKeys(ctx context.Context) ([]Key, error)
	RevokeKey(ctx context.Context, id string) error

	InsertRequest(ctx context.Context, r Request) error
	ListRequests(ctx context.Context, f RequestFilter) ([]Request, error)

	SavePolicy(ctx context.Context, p policy.Policy, author string) (int, error)
	LatestPolicy(ctx context.Context) (PolicyVersion, error)
	ListPolicies(ctx context.Context) ([]PolicyVersion, error)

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
