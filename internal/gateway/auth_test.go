package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/miroslavrov/uzel/internal/auth"
	"github.com/miroslavrov/uzel/internal/store"
	"golang.org/x/crypto/bcrypt"
)

const testPassword = "admin-test-password"

// admin возвращает токен доступа администратора, создавая учётную запись при первом вызове.
func (e *env) admin(t *testing.T) string {
	t.Helper()
	return e.token(t, "admin", store.RoleAdmin)
}

func (e *env) token(t *testing.T, login, role string) string {
	t.Helper()
	ctx := context.Background()
	u, err := e.st.UserByLogin(ctx, login)
	if err != nil {
		// Наименьшая стоимость bcrypt: проверки не должны тратить время на хеширование.
		u = store.User{ID: store.NewID(), Login: login, Role: role, PasswordHash: quickHash(t, testPassword), CreatedAt: time.Now()}
		if err := e.st.CreateUser(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	tok, err := e.gw.Auth.Issue(auth.Claims{UserID: u.ID, Session: "test", Login: u.Login, Role: u.Role})
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

type loginResp struct {
	Access string `json:"access_token"`
	User   struct {
		ID, Login, Role string
	} `json:"user"`
}

// login входит в панель и возвращает токен доступа и cookie обновления.
func (e *env) login(t *testing.T, login, password string) (int, loginResp, *http.Cookie) {
	t.Helper()
	return e.post(t, "/admin/api/auth/login", `{"login":"`+login+`","password":"`+password+`"}`, nil)
}

func (e *env) post(t *testing.T, path, body string, cookie *http.Cookie) (int, loginResp, *http.Cookie) {
	t.Helper()
	req, _ := http.NewRequest("POST", e.srv.URL+path, strings.NewReader(body))
	if cookie != nil {
		req.AddCookie(cookie)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out loginResp
	json.NewDecoder(resp.Body).Decode(&out)
	var c *http.Cookie
	for _, x := range resp.Cookies() {
		if x.Name == refreshCookie {
			c = x
		}
	}
	return resp.StatusCode, out, c
}

func TestLoginRefreshLogout(t *testing.T) {
	e := setup(t)
	if err := e.gw.EnsureAdmin(context.Background(), "admin", testPassword); err != nil {
		t.Fatal(err)
	}
	// Повторный вызов не создаёт вторую запись и не меняет пароль.
	if err := e.gw.EnsureAdmin(context.Background(), "admin", "другой-пароль-123"); err != nil {
		t.Fatal(err)
	}

	if code, _, c := e.login(t, "admin", "неверный-пароль"); code != 401 || c != nil {
		t.Fatalf("неверный пароль: %d", code)
	}
	if code, _, _ := e.login(t, "nobody", testPassword); code != 401 {
		t.Fatalf("неизвестный логин: %d", code)
	}
	code, in, cookie := e.login(t, "Admin", testPassword)
	if code != 200 || in.Access == "" || cookie == nil || in.User.Role != store.RoleAdmin {
		t.Fatalf("вход: %d %+v", code, in)
	}
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/admin/api/auth" {
		t.Fatalf("cookie обновления: %+v", cookie)
	}
	if resp, body := e.do(t, "GET", "/admin/api/me", in.Access, ""); resp.StatusCode != 200 || !strings.Contains(body, `"login":"admin"`) || strings.Contains(body, "password") {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	for _, bad := range []string{"", "мусор", e.secret} {
		if resp, _ := e.do(t, "GET", "/admin/api/keys", bad, ""); resp.StatusCode != 401 {
			t.Fatalf("токен %q принят: %d", bad, resp.StatusCode)
		}
	}

	// Обновление выдаёт новую пару; прежний токен обновления больше не действует.
	code, again, next := e.post(t, "/admin/api/auth/refresh", "", cookie)
	if code != 200 || again.Access == "" || next == nil || next.Value == cookie.Value {
		t.Fatalf("обновление: %d", code)
	}
	if code, _, _ := e.post(t, "/admin/api/auth/refresh", "", cookie); code != 401 {
		t.Fatalf("использованный токен обновления принят: %d", code)
	}
	if code, _, _ := e.post(t, "/admin/api/auth/refresh", "", nil); code != 401 {
		t.Fatalf("обновление без cookie: %d", code)
	}

	// После выхода токен обновления не действует.
	if code, _, _ := e.post(t, "/admin/api/auth/logout", "", next); code != 204 {
		t.Fatalf("выход: %d", code)
	}
	if code, _, _ := e.post(t, "/admin/api/auth/refresh", "", next); code != 401 {
		t.Fatalf("обновление после выхода: %d", code)
	}
}

func TestLoginThrottle(t *testing.T) {
	e := setup(t)
	e.gw.EnsureAdmin(context.Background(), "admin", testPassword)
	for i := 0; i < loginAttempts; i++ {
		if code, _, _ := e.login(t, "admin", "неверный-пароль"); code != 401 {
			t.Fatalf("попытка %d: %d", i, code)
		}
	}
	// Верный пароль после исчерпания попыток тоже не принимается.
	if code, _, _ := e.login(t, "admin", testPassword); code != 429 {
		t.Fatalf("ожидался отказ по числу попыток: %d", code)
	}
	if !e.gw.logins.blocked("admin", time.Now()) || e.gw.logins.blocked("admin", time.Now().Add(loginWindow+time.Second)) {
		t.Fatal("окно блокировки")
	}
}

func TestRoles(t *testing.T) {
	e := setup(t)
	admin, viewer := e.admin(t), e.token(t, "viewer", store.RoleViewer)

	// Наблюдатель читает, но не меняет.
	if resp, _ := e.do(t, "GET", "/admin/api/keys", viewer, ""); resp.StatusCode != 200 {
		t.Fatalf("чтение наблюдателем: %d", resp.StatusCode)
	}
	for _, c := range [][2]string{
		{"POST", "/admin/api/keys"}, {"DELETE", "/admin/api/keys/k1"}, {"PUT", "/admin/api/policy"},
		{"POST", "/admin/api/budgets"}, {"GET", "/admin/api/users"}, {"POST", "/admin/api/users"}, {"GET", "/admin/api/events"},
	} {
		if resp, _ := e.do(t, c[0], c[1], viewer, `{}`); resp.StatusCode != 403 {
			t.Fatalf("%s %s наблюдателем: %d", c[0], c[1], resp.StatusCode)
		}
	}
	if _, err := e.st.KeyByHash(context.Background(), store.HashSecret(e.secret)); err != nil {
		t.Fatal("наблюдатель отозвал ключ")
	}

	// Понижение роли и отключение действуют сразу, до истечения токена.
	second := e.token(t, "second", store.RoleAdmin)
	u, _ := e.st.UserByLogin(context.Background(), "second")
	if resp, body := e.do(t, "PATCH", "/admin/api/users/"+u.ID, admin, `{"role":"viewer"}`); resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode, body)
	}
	if resp, _ := e.do(t, "POST", "/admin/api/budgets", second, `{}`); resp.StatusCode != 403 {
		t.Fatalf("после понижения роли: %d", resp.StatusCode)
	}
	if resp, _ := e.do(t, "PATCH", "/admin/api/users/"+u.ID, admin, `{"disabled":true}`); resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode)
	}
	if resp, _ := e.do(t, "GET", "/admin/api/keys", second, ""); resp.StatusCode != 401 {
		t.Fatalf("отключённая запись: %d", resp.StatusCode)
	}
	if code, _, _ := e.login(t, "second", testPassword); code != 401 {
		t.Fatalf("вход отключённой записи: %d", code)
	}
}

func TestUsers(t *testing.T) {
	e := setup(t)
	admin := e.admin(t)
	me, _ := e.st.UserByLogin(context.Background(), "admin")

	for _, bad := range []string{
		`{"login":"x","role":"viewer","password":"достаточно-длинный"}`,
		`{"login":"ok.login","role":"root","password":"достаточно-длинный"}`,
		`{"login":"ok.login","role":"viewer","password":"короткий"}`,
	} {
		if resp, _ := e.do(t, "POST", "/admin/api/users", admin, bad); resp.StatusCode != 400 {
			t.Fatalf("%s: %d", bad, resp.StatusCode)
		}
	}
	resp, body := e.do(t, "POST", "/admin/api/users", admin, `{"login":"Petrov","name":"Пётр","role":"viewer","password":"пароль-петрова-1"}`)
	if resp.StatusCode != 201 || strings.Contains(body, "password") || strings.Contains(body, "$2a$") {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	if resp, _ := e.do(t, "POST", "/admin/api/users", admin, `{"login":"petrov","role":"viewer","password":"пароль-петрова-1"}`); resp.StatusCode != 409 {
		t.Fatalf("повторный логин: %d", resp.StatusCode)
	}
	code, in, cookie := e.login(t, "petrov", "пароль-петрова-1")
	if code != 200 {
		t.Fatal(code)
	}

	// Смена своего пароля доступна наблюдателю и требует текущий пароль.
	if resp, _ := e.do(t, "PUT", "/admin/api/me/password", in.Access, `{"current":"не тот","new":"новый-пароль-петрова"}`); resp.StatusCode != 400 {
		t.Fatalf("неверный текущий пароль: %d", resp.StatusCode)
	}
	if resp, _ := e.do(t, "PUT", "/admin/api/me/password", in.Access, `{"current":"пароль-петрова-1","new":"новый-пароль-петрова"}`); resp.StatusCode != 204 {
		t.Fatalf("смена пароля: %d", resp.StatusCode)
	}
	if code, _, _ := e.login(t, "petrov", "пароль-петрова-1"); code != 401 {
		t.Fatal("старый пароль действует")
	}

	// Сброс пароля администратором закрывает сеансы пользователя.
	if resp, _ := e.do(t, "PATCH", "/admin/api/users/"+in.User.ID, admin, `{"password":"сброшенный-пароль-1"}`); resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode)
	}
	if code, _, _ := e.post(t, "/admin/api/auth/refresh", "", cookie); code != 401 {
		t.Fatalf("сеанс после сброса пароля: %d", code)
	}

	// Последнего администратора нельзя удалить, отключить или понизить.
	for _, c := range [][3]string{
		{"DELETE", "", ""}, {"PATCH", "", `{"disabled":true}`}, {"PATCH", "", `{"role":"viewer"}`},
	} {
		if resp, _ := e.do(t, c[0], "/admin/api/users/"+me.ID, admin, c[2]); resp.StatusCode != 409 {
			t.Fatalf("%s %s: %d", c[0], c[2], resp.StatusCode)
		}
	}
	if resp, _ := e.do(t, "DELETE", "/admin/api/users/"+in.User.ID, admin, ""); resp.StatusCode != 204 {
		t.Fatal(resp.StatusCode)
	}
	if resp, _ := e.do(t, "DELETE", "/admin/api/users/"+in.User.ID, admin, ""); resp.StatusCode != 404 {
		t.Fatal(resp.StatusCode)
	}

	// Изменения попали в перечень действий; пароли в него не попадают.
	_, body = e.do(t, "GET", "/admin/api/events", admin, "")
	if !strings.Contains(body, `"action":"POST /admin/api/users"`) || !strings.Contains(body, `"actor":"admin"`) ||
		!strings.Contains(body, `"target":"`+in.User.ID+`"`) || strings.Contains(body, "пароль") {
		t.Fatal(body)
	}
}

func quickHash(t *testing.T, password string) string {
	t.Helper()
	h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	return string(h)
}
