// Package auth выпускает и проверяет токены панели и хеширует пароли.
//
// Токен доступа — JWT с подписью HMAC-SHA256 и коротким сроком жизни; он
// хранится только в памяти страницы. Токен обновления — случайная строка,
// которая живёт в cookie, недоступной сценариям, а в базе лежит её хеш.
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

const (
	// MinPassword — наименьшая длина пароля.
	MinPassword = 10
	// MinSecret — наименьшая длина ключа подписи в байтах.
	MinSecret = 32

	issuer = "uzel"
)

// ErrToken — токен не прошёл проверку.
var ErrToken = errors.New("недействительный токен")

// Claims — содержимое токена доступа.
type Claims struct {
	UserID  string
	Session string
	Login   string
	Role    string
}

type claims struct {
	Session string `json:"sid"`
	Login   string `json:"login"`
	Role    string `json:"role"`
	jwt.RegisteredClaims
}

// Issuer выпускает и проверяет токены доступа.
type Issuer struct {
	secret []byte
	// AccessTTL — срок жизни токена доступа.
	AccessTTL time.Duration
	// RefreshTTL — срок жизни сеанса без обращений.
	RefreshTTL time.Duration
	now        func() time.Time
}

// NewIssuer создаёт выпускающего с ключом подписи secret.
func NewIssuer(secret []byte) (*Issuer, error) {
	if len(secret) < MinSecret {
		return nil, fmt.Errorf("ключ подписи токенов короче %d байт", MinSecret)
	}
	return &Issuer{secret: secret, AccessTTL: 10 * time.Minute, RefreshTTL: 14 * 24 * time.Hour, now: time.Now}, nil
}

// RandomSecret возвращает случайный ключ подписи.
func RandomSecret() []byte {
	b := make([]byte, MinSecret)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b
}

// Issue выпускает токен доступа.
func (i *Issuer) Issue(c Claims) (string, error) {
	now := i.now()
	t := jwt.NewWithClaims(jwt.SigningMethodHS256, claims{
		Session: c.Session, Login: c.Login, Role: c.Role,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer: issuer, Subject: c.UserID,
			IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(i.AccessTTL)),
		},
	})
	return t.SignedString(i.secret)
}

// Parse проверяет подпись, срок и издателя токена доступа.
func (i *Issuer) Parse(token string) (Claims, error) {
	var c claims
	_, err := jwt.ParseWithClaims(token, &c, func(*jwt.Token) (any, error) { return i.secret, nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer(issuer), jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(i.now))
	if err != nil || c.Subject == "" || c.Session == "" {
		return Claims{}, ErrToken
	}
	return Claims{UserID: c.Subject, Session: c.Session, Login: c.Login, Role: c.Role}, nil
}

// NewRefresh возвращает новый токен обновления и его хеш для хранения.
func NewRefresh() (token, hash string) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, HashRefresh(token)
}

// HashRefresh возвращает хеш токена обновления.
func HashRefresh(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// HashPassword возвращает хеш пароля (bcrypt).
func HashPassword(password string) (string, error) {
	if len([]rune(password)) < MinPassword {
		return "", fmt.Errorf("пароль короче %d знаков", MinPassword)
	}
	if len(password) > 72 {
		return "", errors.New("пароль длиннее 72 байт")
	}
	h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(h), err
}

// CheckPassword сверяет пароль с хешем.
func CheckPassword(hash, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// dummy нужен, чтобы вход с неизвестным логином занимал столько же времени,
// сколько вход с неверным паролем.
var dummy, _ = bcrypt.GenerateFromPassword([]byte("uzel-dummy-password"), bcrypt.DefaultCost)

// Burn тратит время одной проверки пароля.
func Burn(password string) { bcrypt.CompareHashAndPassword(dummy, []byte(password)) }
