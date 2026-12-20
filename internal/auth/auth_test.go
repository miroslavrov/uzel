package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestTokens(t *testing.T) {
	is, err := NewIssuer(RandomSecret())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	is.now = func() time.Time { return now }
	tok, err := is.Issue(Claims{UserID: "u1", Session: "s1", Login: "admin", Role: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := is.Parse(tok)
	if err != nil || c.UserID != "u1" || c.Session != "s1" || c.Role != "admin" {
		t.Fatalf("%+v %v", c, err)
	}

	// Просроченный токен.
	now = now.Add(is.AccessTTL + time.Second)
	if _, err := is.Parse(tok); err == nil {
		t.Fatal("просроченный токен принят")
	}
	now = now.Add(-time.Hour)

	// Чужой ключ подписи.
	other, _ := NewIssuer(RandomSecret())
	if _, err := other.Parse(tok); err == nil {
		t.Fatal("принят токен с чужой подписью")
	}

	// Подмена содержимого без подписи.
	parts := strings.Split(tok, ".")
	if _, err := is.Parse(parts[0] + "." + parts[1] + "x." + parts[2]); err == nil {
		t.Fatal("принят изменённый токен")
	}

	// Токен без подписи (alg=none) и с другим алгоритмом.
	none, _ := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.MapClaims{"sub": "u1", "sid": "s1", "iss": issuer, "exp": now.Add(time.Hour).Unix()}).
		SignedString(jwt.UnsafeAllowNoneSignatureType)
	if _, err := is.Parse(none); err == nil {
		t.Fatal("принят токен без подписи")
	}
	h512, _ := jwt.NewWithClaims(jwt.SigningMethodHS512, jwt.MapClaims{"sub": "u1", "sid": "s1", "iss": issuer, "exp": now.Add(time.Hour).Unix()}).SignedString(is.secret)
	if _, err := is.Parse(h512); err == nil {
		t.Fatal("принят токен с другим алгоритмом")
	}

	// Без срока действия.
	noexp, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"sub": "u1", "sid": "s1", "iss": issuer}).SignedString(is.secret)
	if _, err := is.Parse(noexp); err == nil {
		t.Fatal("принят бессрочный токен")
	}

	if _, err := NewIssuer([]byte("коротко")); err == nil {
		t.Fatal("принят короткий ключ")
	}
}

func TestPasswords(t *testing.T) {
	if _, err := HashPassword("короткий"); err == nil {
		t.Fatal("принят короткий пароль")
	}
	if _, err := HashPassword(strings.Repeat("я", 40)); err == nil {
		t.Fatal("принят пароль длиннее 72 байт")
	}
	h, err := HashPassword("верный-пароль-1")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(h, "верный") || !CheckPassword(h, "верный-пароль-1") || CheckPassword(h, "верный-пароль-2") {
		t.Fatal("хеш пароля")
	}
	a, ha := NewRefresh()
	b, _ := NewRefresh()
	if a == b || ha != HashRefresh(a) || ha == a {
		t.Fatal("токен обновления")
	}
}
