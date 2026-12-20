package gateway

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/miroslavrov/uzel/internal/auth"
	"github.com/miroslavrov/uzel/internal/store"
)

// developer создаёт сотрудника с разрешёнными моделями и возвращает его токен.
func (e *env) developer(t *testing.T, login, team string, models ...string) (string, store.User) {
	t.Helper()
	ctx := context.Background()
	tok := e.token(t, login, store.RoleDeveloper)
	u, _ := e.st.UserByLogin(ctx, login)
	u.Team = team
	if err := e.st.UpdateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	if err := e.st.SaveProfile(ctx, store.Profile{UserID: u.ID, Models: models, MaxRPM: 60, MaxKeys: 2}); err != nil {
		t.Fatal(err)
	}
	return tok, u
}

// call выполняет запрос панели и разбирает ответ в out.
func (e *env) call(t *testing.T, method, path, token, body string, out any) int {
	t.Helper()
	resp, raw := e.do(t, method, path, token, body)
	if out != nil {
		if err := json.Unmarshal([]byte(raw), out); err != nil && resp.StatusCode < 300 {
			t.Fatalf("%s %s: ответ не разобран: %s", method, path, raw)
		}
	}
	return resp.StatusCode
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("не дождались: %s", what)
}

// TestCabinetMatrix проверяет права на адреса кабинета, заявок и сотрудников
// для каждой роли: 403 — отказ по роли.
func TestCabinetMatrix(t *testing.T) {
	e := setup(t)
	dev, _ := e.developer(t, "dev", "core", "ext-1")
	tokens := []string{e.admin(t), e.token(t, "sec", store.RoleSecurity), e.lead(t, "lead", "core"), e.token(t, "viewer", store.RoleViewer), dev}
	names := []string{"admin", "security", "lead", "viewer", "developer"}
	cases := []struct {
		method, path string
		allowed      [5]bool
	}{
		{"GET", "/admin/api/cabinet/profile", [5]bool{true, true, true, true, true}},
		{"GET", "/admin/api/cabinet/sessions", [5]bool{true, true, true, true, true}},
		{"GET", "/admin/api/notices", [5]bool{true, true, true, true, true}},
		{"POST", "/admin/api/notices/read", [5]bool{true, true, true, true, true}},
		{"POST", "/admin/api/cabinet/totp/setup", [5]bool{true, true, true, true, true}},
		{"GET", "/admin/api/cabinet/summary", [5]bool{false, false, false, false, true}},
		{"GET", "/admin/api/cabinet/models", [5]bool{false, false, false, false, true}},
		{"GET", "/admin/api/cabinet/keys", [5]bool{false, false, false, false, true}},
		{"POST", "/admin/api/cabinet/keys", [5]bool{false, false, false, false, true}},
		{"POST", "/admin/api/cabinet/keys/none/reissue", [5]bool{false, false, false, false, true}},
		{"DELETE", "/admin/api/cabinet/keys/none", [5]bool{false, false, false, false, true}},
		{"GET", "/admin/api/cabinet/requests", [5]bool{false, false, false, false, true}},
		{"GET", "/admin/api/claims/mine", [5]bool{false, false, false, false, true}},
		{"POST", "/admin/api/claims", [5]bool{false, false, false, false, true}},
		{"POST", "/admin/api/claims/none/cancel", [5]bool{false, false, false, false, true}},
		{"GET", "/admin/api/claims/none", [5]bool{true, true, true, true, true}},
		{"GET", "/admin/api/claims", [5]bool{true, false, true, false, false}},
		{"POST", "/admin/api/claims/none/decide", [5]bool{true, false, true, false, false}},
		{"GET", "/admin/api/staff", [5]bool{true, false, true, false, false}},
		{"POST", "/admin/api/staff", [5]bool{true, false, true, false, false}},
		{"PATCH", "/admin/api/staff/none", [5]bool{true, false, true, false, false}},
		{"POST", "/admin/api/staff/none/invite", [5]bool{true, false, true, false, false}},
		{"GET", "/admin/api/protection", [5]bool{true, true, true, true, false}},
		{"PUT", "/admin/api/protection", [5]bool{true, true, false, false, false}},
		// Сотруднику закрыты разделы управления: он видит только своё.
		{"GET", "/admin/api/stats", [5]bool{true, true, true, true, false}},
		{"GET", "/admin/api/requests", [5]bool{true, true, true, true, false}},
		{"GET", "/admin/api/keys", [5]bool{true, true, true, true, false}},
		{"POST", "/admin/api/keys", [5]bool{true, false, true, false, false}},
		{"GET", "/admin/api/budgets", [5]bool{true, true, true, true, false}},
		{"GET", "/admin/api/policy", [5]bool{true, true, true, true, false}},
		{"GET", "/admin/api/users", [5]bool{true, false, false, false, false}},
		{"GET", "/admin/api/me", [5]bool{true, true, true, true, true}},
	}
	for _, c := range cases {
		for i, tok := range tokens {
			resp, _ := e.do(t, c.method, c.path, tok, "{}")
			if got := resp.StatusCode != 403; got != c.allowed[i] {
				t.Errorf("%s %s, роль %s: ответ %d, доступ ожидался %v", c.method, c.path, names[i], resp.StatusCode, c.allowed[i])
			}
		}
	}
	if resp, _ := e.do(t, "GET", "/admin/api/cabinet/summary", "", ""); resp.StatusCode != 401 {
		t.Errorf("кабинет без входа: %d", resp.StatusCode)
	}
}

type inviteResp struct {
	User struct {
		ID, Login, Team, Status string
	}
	Token string `json:"invite_token"`
}

func TestInvite(t *testing.T) {
	e := setup(t)
	admin, lead := e.admin(t), e.lead(t, "lead", "core")
	ctx := context.Background()

	// Руководитель приглашает только в свою команду.
	if code := e.call(t, "POST", "/admin/api/staff", lead, `{"login":"petr","team":"web"}`, nil); code != 403 {
		t.Fatalf("приглашение в чужую команду: %d", code)
	}
	var inv inviteResp
	if code := e.call(t, "POST", "/admin/api/staff", lead, `{"login":"Ivan","name":"Иван","models":["ext-1"],"max_rpm":30}`, &inv); code != 201 {
		t.Fatalf("приглашение: %d", code)
	}
	if inv.User.Login != "ivan" || inv.User.Team != "core" || inv.User.Status != "invited" || inv.Token == "" {
		t.Fatalf("приглашение: %+v", inv)
	}
	if code := e.call(t, "POST", "/admin/api/staff", admin, `{"login":"ivan"}`, nil); code != 409 {
		t.Fatalf("повтор логина: %d", code)
	}
	// В хранилище лежит только хеш токена.
	if _, err := e.st.InviteByHash(ctx, inv.Token); err == nil {
		t.Fatal("токен приглашения хранится в открытом виде")
	}
	// До установки пароля войти нельзя: ни с пустым паролем, ни с любым другим.
	for _, pw := range []string{"", "Any-Password-123"} {
		if code, _, _ := e.login(t, "ivan", pw); code == 200 {
			t.Fatalf("вход без установленного пароля (%q)", pw)
		}
	}
	var info struct{ Login string }
	if code := e.call(t, "POST", "/admin/api/auth/invite/check", "", `{"token":"`+inv.Token+`"}`, &info); code != 200 || info.Login != "ivan" {
		t.Fatalf("проверка ссылки: %d %+v", code, info)
	}
	if code := e.call(t, "POST", "/admin/api/auth/invite/check", "", `{"token":"чужой"}`, nil); code != 404 {
		t.Fatalf("неизвестная ссылка: %d", code)
	}
	// Правила сложности пароля.
	for _, pw := range []string{"short1!", "aaaaaaaaaaaa", "onlyletterspassword", "ivan-secret-2024", "1234567890"} {
		if code := e.call(t, "POST", "/admin/api/auth/invite/accept", "", `{"token":"`+inv.Token+`","password":"`+pw+`"}`, nil); code != 400 {
			t.Fatalf("слабый пароль %q принят: %d", pw, code)
		}
	}
	const pw = "Sobstvenny-parol-42"
	if code := e.call(t, "POST", "/admin/api/auth/invite/accept", "", `{"token":"`+inv.Token+`","password":"`+pw+`"}`, nil); code != 204 {
		t.Fatalf("установка пароля: %d", code)
	}
	// Ссылка одноразовая.
	if code := e.call(t, "POST", "/admin/api/auth/invite/accept", "", `{"token":"`+inv.Token+`","password":"Drugoy-parol-4242"}`, nil); code != 404 {
		t.Fatalf("повторное использование ссылки: %d", code)
	}
	code, out, _ := e.login(t, "ivan", pw)
	if code != 200 || out.User.Role != store.RoleDeveloper {
		t.Fatalf("вход сотрудника: %d %+v", code, out)
	}
	// Пароль задан самим сотрудником: менять его не требуется.
	if code := e.call(t, "GET", "/admin/api/cabinet/summary", out.Access, "", nil); code != 200 {
		t.Fatalf("кабинет после приглашения: %d", code)
	}

	// Просроченная ссылка не действует.
	var old inviteResp
	e.call(t, "POST", "/admin/api/staff", admin, `{"login":"olga","team":"web"}`, &old)
	i, err := e.st.InviteByHash(ctx, hashOf(old.Token))
	if err != nil {
		t.Fatal(err)
	}
	e.st.DeleteUserInvites(ctx, i.UserID)
	i.ExpiresAt = time.Now().Add(-time.Minute)
	e.st.CreateInvite(ctx, i)
	if code := e.call(t, "POST", "/admin/api/auth/invite/accept", "", `{"token":"`+old.Token+`","password":"`+pw+`"}`, nil); code != 404 {
		t.Fatalf("просроченная ссылка: %d", code)
	}

	// Руководитель видит и меняет только сотрудников своей команды.
	var list struct{ Staff []struct{ Login string } }
	e.call(t, "GET", "/admin/api/staff", lead, "", &list)
	if len(list.Staff) != 1 || list.Staff[0].Login != "ivan" {
		t.Fatalf("сотрудники руководителя: %+v", list)
	}
	e.call(t, "GET", "/admin/api/staff", admin, "", &list)
	if len(list.Staff) != 2 {
		t.Fatalf("сотрудники администратора: %+v", list)
	}
	if code := e.call(t, "PATCH", "/admin/api/staff/"+old.User.ID, lead, `{"max_keys":5}`, nil); code != 404 {
		t.Fatalf("правка сотрудника чужой команды: %d", code)
	}
	if code := e.call(t, "POST", "/admin/api/staff/"+old.User.ID+"/invite", lead, `{}`, nil); code != 404 {
		t.Fatalf("ссылка сотруднику чужой команды: %d", code)
	}
	// Руководитель не управляет через этот раздел учётными записями других ролей.
	adminUser, _ := e.st.UserByLogin(ctx, "admin")
	if code := e.call(t, "PATCH", "/admin/api/staff/"+adminUser.ID, lead, `{"disabled":true}`, nil); code != 404 {
		t.Fatalf("правка администратора через раздел сотрудников: %d", code)
	}

	// Новая ссылка отменяет прежний пароль и сеансы; отключение отзывает ключи.
	var again inviteResp
	if code := e.call(t, "POST", "/admin/api/staff/"+inv.User.ID+"/invite", lead, `{}`, &again); code != 201 || again.Token == "" {
		t.Fatalf("новая ссылка: %d", code)
	}
	if code, _, _ := e.login(t, "ivan", pw); code == 200 {
		t.Fatal("прежний пароль действует после новой ссылки")
	}
	e.call(t, "POST", "/admin/api/auth/invite/accept", "", `{"token":"`+again.Token+`","password":"`+pw+`"}`, nil)
	_, out, _ = e.login(t, "ivan", pw)
	var key struct{ Secret string }
	if code := e.call(t, "POST", "/admin/api/cabinet/keys", out.Access, `{"name":"мой","models":["ext-1"]}`, &key); code != 201 {
		t.Fatalf("выпуск ключа: %d", code)
	}
	if code := e.call(t, "PATCH", "/admin/api/staff/"+inv.User.ID, lead, `{"disabled":true}`, nil); code != 200 {
		t.Fatalf("отключение: %d", code)
	}
	if resp, _ := e.do(t, "POST", "/v1/chat/completions", key.Secret, `{"model":"ext-1","messages":[{"role":"user","content":"привет"}]}`); resp.StatusCode != 401 {
		t.Fatalf("ключ отключённого сотрудника работает: %d", resp.StatusCode)
	}
	if code := e.call(t, "GET", "/admin/api/cabinet/summary", out.Access, "", nil); code != 401 {
		t.Fatalf("кабинет отключённого сотрудника: %d", code)
	}
}

func TestTemporaryPassword(t *testing.T) {
	e := setup(t)
	admin := e.admin(t)
	const temp, own = "Vremenny-parol-1", "Postoyanny-parol-2"
	if code := e.call(t, "POST", "/admin/api/users", admin, `{"login":"nina","role":"viewer","password":"`+temp+`"}`, nil); code != 201 {
		t.Fatalf("создание: %d", code)
	}
	_, out, _ := e.login(t, "nina", temp)
	var errBody struct{ Error struct{ Code string } }
	if code := e.call(t, "GET", "/admin/api/stats", out.Access, "", &errBody); code != 403 {
		t.Fatalf("раздел с временным паролем: %d", code)
	}
	if code := e.call(t, "GET", "/admin/api/me", out.Access, "", nil); code != 200 {
		t.Fatalf("свои данные с временным паролем: %d", code)
	}
	if code := e.call(t, "PUT", "/admin/api/me/password", out.Access, `{"current":"`+temp+`","new":"`+temp+`"}`, nil); code != 400 {
		t.Fatalf("смена на тот же пароль: %d", code)
	}
	if code := e.call(t, "PUT", "/admin/api/me/password", out.Access, `{"current":"`+temp+`","new":"`+own+`"}`, nil); code >= 300 {
		t.Fatalf("смена пароля: %d", code)
	}
	if code := e.call(t, "GET", "/admin/api/stats", out.Access, "", nil); code != 200 {
		t.Fatalf("раздел после смены пароля: %d", code)
	}
	// Сброс пароля администратором снова делает его временным.
	u, _ := e.st.UserByLogin(context.Background(), "nina")
	e.call(t, "PATCH", "/admin/api/users/"+u.ID, admin, `{"password":"`+temp+`"}`, nil)
	_, out, _ = e.login(t, "nina", temp)
	if code := e.call(t, "GET", "/admin/api/stats", out.Access, "", nil); code != 403 {
		t.Fatalf("раздел после сброса пароля: %d", code)
	}
}

func hashOf(token string) string { return auth.HashRefresh(token) }

func TestTOTP(t *testing.T) {
	e := setup(t)
	dev, u := e.developer(t, "dev", "core")
	ctx := context.Background()

	var setupOut struct{ Secret, URI, QR string }
	if code := e.call(t, "POST", "/admin/api/cabinet/totp/setup", dev, `{}`, &setupOut); code != 200 {
		t.Fatalf("подключение: %d", code)
	}
	if setupOut.Secret == "" || !strings.HasPrefix(setupOut.URI, "otpauth://totp/") || !strings.Contains(setupOut.QR, "<svg") {
		t.Fatalf("данные подключения: %+v", setupOut)
	}
	// Секрет не лежит в хранилище открытым текстом, когда задан ключ установки.
	if p, _ := e.st.Profile(ctx, u.ID); p.TOTPEnabled {
		t.Fatal("второй фактор включён без подтверждения кодом")
	}
	if code := e.call(t, "POST", "/admin/api/cabinet/totp/enable", dev, `{"code":"000000"}`, nil); code != 400 {
		t.Fatalf("неверный код подтверждения: %d", code)
	}
	step := time.Now().Unix() / 30
	code1, _ := totpCode(setupOut.Secret, step)
	var enabled struct {
		Codes []string `json:"backup_codes"`
	}
	if code := e.call(t, "POST", "/admin/api/cabinet/totp/enable", dev, `{"code":"`+code1+`"}`, &enabled); code != 200 || len(enabled.Codes) < 8 {
		t.Fatalf("включение: %d %v", code, enabled.Codes)
	}
	p, _ := e.st.Profile(ctx, u.ID)
	for _, h := range p.BackupCodes {
		for _, c := range enabled.Codes {
			if h == c {
				t.Fatal("резервные коды хранятся в открытом виде")
			}
		}
	}

	// Вход: без кода, с неверным, с уже использованным, с верным.
	post := func(code string) (int, string) {
		resp, body := e.do(t, "POST", "/admin/api/auth/login", "", `{"login":"dev","password":"`+testPassword+`","code":"`+code+`"}`)
		return resp.StatusCode, body
	}
	if code, body := post(""); code != 401 || !strings.Contains(body, "totp_required") {
		t.Fatalf("вход без кода: %d %s", code, body)
	}
	if code, body := post("000000"); code != 401 || !strings.Contains(body, "invalid_code") {
		t.Fatalf("вход с неверным кодом: %d %s", code, body)
	}
	if code, _ := post(code1); code != 401 {
		t.Fatalf("код подтверждения принят повторно: %d", code)
	}
	next, _ := totpCode(setupOut.Secret, step+1)
	if code, body := post(next); code != 200 {
		t.Fatalf("вход с кодом: %d %s", code, body)
	}
	if code, _ := post(next); code != 401 {
		t.Fatalf("тот же код принят дважды: %d", code)
	}
	// Резервный код действует один раз.
	if code, body := post(enabled.Codes[0]); code != 200 {
		t.Fatalf("вход с резервным кодом: %d %s", code, body)
	}
	if code, _ := post(enabled.Codes[0]); code != 401 {
		t.Fatalf("резервный код принят дважды: %d", code)
	}
	// Отключение требует пароля и кода.
	if code := e.call(t, "POST", "/admin/api/cabinet/totp/disable", dev, `{"password":"неверный","code":"`+enabled.Codes[1]+`"}`, nil); code != 400 {
		t.Fatalf("отключение с неверным паролем: %d", code)
	}
	if code := e.call(t, "POST", "/admin/api/cabinet/totp/disable", dev, `{"password":"`+testPassword+`","code":"`+enabled.Codes[1]+`"}`, nil); code >= 300 {
		t.Fatalf("отключение: %d", code)
	}
	if code, _ := post(""); code != 200 {
		t.Fatalf("вход после отключения: %d", code)
	}
}

// Обязательный второй фактор: роль не попадает в разделы, пока его не включит,
// и не может его отключить.
func TestTOTPRequired(t *testing.T) {
	e := setup(t)
	admin, sec := e.admin(t), e.token(t, "sec", store.RoleSecurity)
	put := func(tok, roles string) int {
		var cur struct{ Version int }
		e.call(t, "GET", "/admin/api/protection", admin, "", &cur)
		return e.call(t, "PUT", "/admin/api/protection", tok, `{"version":`+itoa(cur.Version)+`,"protection":{"auth":{"totp_roles":`+roles+`}}}`, nil)
	}
	// Требования к входу меняет только администратор; сотрудникам они не задаются.
	if code := put(sec, `["security"]`); code != 403 {
		t.Fatalf("офицер безопасности меняет требования к входу: %d", code)
	}
	if code := put(admin, `["developer"]`); code != 400 {
		t.Fatalf("обязательность для роли сотрудника: %d", code)
	}
	if code := put(admin, `["security"]`); code != 200 {
		t.Fatalf("настройка: %d", code)
	}
	e.gw.cab.protection.Store(nil)
	if code := e.call(t, "GET", "/admin/api/policy", sec, "", nil); code != 403 {
		t.Fatalf("раздел без обязательного второго фактора: %d", code)
	}
	if code := e.call(t, "GET", "/admin/api/policy", admin, "", nil); code != 200 {
		t.Fatalf("роль без требования: %d", code)
	}
	var s struct{ Secret string }
	e.call(t, "POST", "/admin/api/cabinet/totp/setup", sec, `{}`, &s)
	code, _ := totpCode(s.Secret, time.Now().Unix()/30)
	var en struct {
		Codes []string `json:"backup_codes"`
	}
	if c := e.call(t, "POST", "/admin/api/cabinet/totp/enable", sec, `{"code":"`+code+`"}`, &en); c != 200 {
		t.Fatalf("включение: %d", c)
	}
	if code := e.call(t, "GET", "/admin/api/policy", sec, "", nil); code != 200 {
		t.Fatalf("раздел после включения: %d", code)
	}
	if c := e.call(t, "POST", "/admin/api/cabinet/totp/disable", sec, `{"password":"`+testPassword+`","code":"`+en.Codes[0]+`"}`, nil); c != 409 {
		t.Fatalf("отключение обязательного второго фактора: %d", c)
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestSessions(t *testing.T) {
	e := setup(t)
	e.developer(t, "dev", "core")
	e.developer(t, "other", "core")
	_, a, cookieA := e.login(t, "dev", testPassword)
	_, b, _ := e.login(t, "dev", testPassword)
	_, o, cookieO := e.login(t, "other", testPassword)

	type sess struct {
		ID      string
		Current bool
	}
	var list struct{ Sessions []sess }
	if code := e.call(t, "GET", "/admin/api/cabinet/sessions", b.Access, "", &list); code != 200 || len(list.Sessions) != 2 {
		t.Fatalf("сеансы: %d %+v", code, list)
	}
	var first, current string
	for _, s := range list.Sessions {
		if s.Current {
			current = s.ID
		} else {
			first = s.ID
		}
	}
	if first == "" || current == "" {
		t.Fatalf("текущий сеанс не отмечен: %+v", list)
	}
	// Чужой сеанс отвечает как несуществующий и остаётся действующим.
	var foreign struct{ Sessions []sess }
	e.call(t, "GET", "/admin/api/cabinet/sessions", o.Access, "", &foreign)
	if len(foreign.Sessions) != 1 {
		t.Fatalf("сеансы второго сотрудника: %+v", foreign)
	}
	if code := e.call(t, "DELETE", "/admin/api/cabinet/sessions/"+foreign.Sessions[0].ID, b.Access, "", nil); code != 404 {
		t.Fatalf("завершение чужого сеанса: %d", code)
	}
	if code, _, _ := e.post(t, "/admin/api/auth/refresh", "", cookieO); code != 200 {
		t.Fatalf("чужой сеанс закрыт: %d", code)
	}
	// Свой сеанс завершается: обновить по нему токен больше нельзя.
	if code := e.call(t, "DELETE", "/admin/api/cabinet/sessions/"+first, b.Access, "", nil); code != 204 {
		t.Fatalf("завершение своего сеанса: %d", code)
	}
	if code, _, _ := e.post(t, "/admin/api/auth/refresh", "", cookieA); code == 200 {
		t.Fatal("завершённый сеанс обновил токен")
	}
	_ = a
}

func TestOwnKeysAndRequests(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	dev, u := e.developer(t, "dev", "core", "ext-1")
	other, _ := e.developer(t, "other", "core", "ext-1", "local-1")

	type keyOut struct {
		Key    store.Key
		Secret string
	}
	var mine, theirs keyOut
	// Выпуск только в пределах разрешённого.
	for body, want := range map[string]int{
		`{"name":"a","models":["local-1"]}`:         400, // модель не разрешена
		`{"name":"a","models":["нет"]}`:             400,
		`{"name":"a","models":["ext-1"],"rpm":500}`: 400, // выше предела
		`{"name":"","models":["ext-1"]}`:            400,
		`{"name":"a","models":[]}`:                  400,
	} {
		if code := e.call(t, "POST", "/admin/api/cabinet/keys", dev, body, nil); code != want {
			t.Errorf("выпуск %s: %d", body, code)
		}
	}
	if code := e.call(t, "POST", "/admin/api/cabinet/keys", dev, `{"name":"мой","models":["ext-1"],"days":30}`, &mine); code != 201 {
		t.Fatalf("выпуск: %d", code)
	}
	if mine.Key.Owner != "dev" || mine.Key.Team != "core" || mine.Key.RPM != 60 || mine.Key.ExpiresAt == nil || mine.Secret == "" {
		t.Fatalf("ключ: %+v", mine.Key)
	}
	if code := e.call(t, "POST", "/admin/api/cabinet/keys", other, `{"name":"чужой","models":["ext-1"]}`, &theirs); code != 201 {
		t.Fatalf("выпуск второго: %d", code)
	}
	if owned, _ := e.st.KeysOfUser(ctx, u.ID); len(owned) != 1 || owned[0].ID != mine.Key.ID {
		t.Fatalf("владелец ключа: %+v", owned)
	}

	// Чужой ключ не виден и не меняется: ответ 404, как у несуществующего.
	var list struct{ Keys []store.Key }
	e.call(t, "GET", "/admin/api/cabinet/keys", dev, "", &list)
	if len(list.Keys) != 1 || list.Keys[0].ID != mine.Key.ID {
		t.Fatalf("свои ключи: %+v", list.Keys)
	}
	for _, id := range []string{theirs.Key.ID, "k1", "нет"} {
		if code := e.call(t, "DELETE", "/admin/api/cabinet/keys/"+id, dev, "", nil); code != 404 {
			t.Errorf("отзыв чужого ключа %s: %d", id, code)
		}
		if code := e.call(t, "POST", "/admin/api/cabinet/keys/"+id+"/reissue", dev, "{}", nil); code != 404 {
			t.Errorf("перевыпуск чужого ключа %s: %d", id, code)
		}
		if code := e.call(t, "GET", "/admin/api/cabinet/requests?key="+id, dev, "", nil); code != 404 {
			t.Errorf("журнал чужого ключа %s: %d", id, code)
		}
	}
	chat := func(secret, text string) int {
		body, _ := json.Marshal(map[string]any{"model": "ext-1", "messages": []any{map[string]string{"role": "user", "content": text}}})
		resp, _ := e.do(t, "POST", "/v1/chat/completions", secret, string(body))
		return resp.StatusCode
	}
	if code := chat(theirs.Secret, "привет"); code != 200 {
		t.Fatalf("чужой ключ пострадал: %d", code)
	}
	// Свои запросы: только свои, с решениями и находками.
	chat(mine.Secret, "привет")
	chat(mine.Secret, "пароль: Qwerty-Sup3r-Secret")
	chat(e.secret, "привет")
	var reqs struct{ Requests []store.Request }
	e.call(t, "GET", "/admin/api/cabinet/requests", dev, "", &reqs)
	if len(reqs.Requests) != 2 {
		t.Fatalf("свои запросы: %d", len(reqs.Requests))
	}
	for _, r := range reqs.Requests {
		if r.KeyID != mine.Key.ID {
			t.Fatalf("в своих запросах чужая запись: %+v", r)
		}
	}
	e.call(t, "GET", "/admin/api/cabinet/requests?decision=block", dev, "", &reqs)
	if len(reqs.Requests) != 1 || len(reqs.Requests[0].Findings) == 0 {
		t.Fatalf("свои отклонённые запросы: %+v", reqs.Requests)
	}
	// Сводка считает только своё.
	e.st.CreateBudget(ctx, store.Budget{ID: "b-own", Scope: store.ScopeOwner, Subject: "dev", Period: "month", Limit: 1000, CreatedAt: time.Now()})
	e.st.CreateBudget(ctx, store.Budget{ID: "b-other", Scope: store.ScopeOwner, Subject: "other", Period: "month", Limit: 5, CreatedAt: time.Now()})
	e.st.CreateBudget(ctx, store.Budget{ID: "b-team", Scope: store.ScopeTeam, Subject: "core", Period: "month", Limit: 7, CreatedAt: time.Now()})
	var sum struct {
		Stats   store.Stats
		Budgets []struct {
			ID    string
			Limit float64
		}
		KeysActive int `json:"keys_active"`
	}
	if code := e.call(t, "GET", "/admin/api/cabinet/summary", dev, "", &sum); code != 200 {
		t.Fatalf("сводка: %d", code)
	}
	if sum.Stats.Total.Requests != 2 || sum.KeysActive != 1 || len(sum.Budgets) != 1 || sum.Budgets[0].ID != "b-own" {
		t.Fatalf("сводка: %+v", sum)
	}

	// Перевыпуск: новый секрет работает, прежний — нет.
	var re keyOut
	if code := e.call(t, "POST", "/admin/api/cabinet/keys/"+mine.Key.ID+"/reissue", dev, "{}", &re); code != 201 || re.Secret == "" || re.Secret == mine.Secret {
		t.Fatalf("перевыпуск: %d", code)
	}
	if code := chat(mine.Secret, "привет"); code != 401 {
		t.Fatalf("прежний секрет после перевыпуска: %d", code)
	}
	if code := chat(re.Secret, "привет"); code != 200 {
		t.Fatalf("новый секрет: %d", code)
	}
	// Запросы по прежнему ключу остаются в своём журнале.
	e.call(t, "GET", "/admin/api/cabinet/requests", dev, "", &reqs)
	if len(reqs.Requests) != 3 {
		t.Fatalf("свои запросы после перевыпуска: %d", len(reqs.Requests))
	}
	// Предел числа ключей и отзыв.
	e.call(t, "POST", "/admin/api/cabinet/keys", dev, `{"name":"второй","models":["ext-1"]}`, nil)
	if code := e.call(t, "POST", "/admin/api/cabinet/keys", dev, `{"name":"третий","models":["ext-1"]}`, nil); code != 409 {
		t.Fatalf("ключ сверх предела: %d", code)
	}
	if code := e.call(t, "DELETE", "/admin/api/cabinet/keys/"+re.Key.ID, dev, "", nil); code != 204 {
		t.Fatalf("отзыв: %d", code)
	}
	if code := chat(re.Secret, "привет"); code != 401 {
		t.Fatalf("отозванный ключ работает: %d", code)
	}
	// Ключ, выпущенный до появления кабинета, остаётся рабочим.
	if code := chat(e.secret, "привет"); code != 200 {
		t.Fatalf("прежний ключ установки: %d", code)
	}
}

type claimOut struct {
	Claim store.Claim
	Steps []store.ClaimStep
}

func TestClaims(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	admin := e.admin(t)
	leadCore, leadWeb := e.lead(t, "lead-core", "core"), e.lead(t, "lead-web", "web")
	dev, u := e.developer(t, "dev", "core", "ext-1")
	web, _ := e.developer(t, "webdev", "web", "ext-1")

	create := func(tok, body string) (int, store.Claim) {
		var out claimOut
		code := e.call(t, "POST", "/admin/api/claims", tok, body, &out)
		return code, out.Claim
	}
	// Обоснование обязательно, параметры проверяются.
	for _, body := range []string{
		`{"kind":"model","params":{"model":"local-1"}}`,
		`{"kind":"model","params":{"model":"local-1"},"reason":"надо"}`,
		`{"kind":"model","params":{"model":"нет"},"reason":"нужна для работы над задачей"}`,
		`{"kind":"model","params":{"model":"ext-1"},"reason":"нужна для работы над задачей"}`,
		`{"kind":"rpm","params":{"rpm":10},"reason":"нужна для работы над задачей"}`,
		`{"kind":"budget","params":{"limit":0},"reason":"нужна для работы над задачей"}`,
		`{"kind":"прочее","reason":"нужна для работы над задачей"}`,
	} {
		if code, _ := create(dev, body); code != 400 {
			t.Errorf("заявка %s: %d", body, code)
		}
	}
	code, model := create(dev, `{"kind":"model","params":{"model":"local-1"},"reason":"нужна локальная модель для закрытого кода"}`)
	if code != 201 || model.Status != store.ClaimPending || model.Team != "core" || !model.ExpiresAt.After(time.Now()) {
		t.Fatalf("заявка: %d %+v", code, model)
	}
	_, webClaim := create(web, `{"kind":"rpm","params":{"rpm":120},"reason":"не хватает предела для агента"}`)

	// Руководитель видит заявки только своей команды.
	var queue struct{ Claims []store.Claim }
	e.call(t, "GET", "/admin/api/claims", leadCore, "", &queue)
	if len(queue.Claims) != 1 || queue.Claims[0].ID != model.ID {
		t.Fatalf("очередь руководителя: %+v", queue.Claims)
	}
	e.call(t, "GET", "/admin/api/claims", admin, "", &queue)
	if len(queue.Claims) != 2 {
		t.Fatalf("очередь администратора: %d", len(queue.Claims))
	}
	if code := e.call(t, "GET", "/admin/api/claims/"+model.ID, leadWeb, "", nil); code != 404 {
		t.Fatalf("чужая заявка у руководителя: %d", code)
	}
	if code := e.call(t, "POST", "/admin/api/claims/"+model.ID+"/decide", leadWeb, `{"approve":true}`, nil); code != 404 {
		t.Fatalf("решение по заявке чужой команды: %d", code)
	}
	// Сотрудник не видит чужую заявку и не может её отозвать.
	if code := e.call(t, "GET", "/admin/api/claims/"+webClaim.ID, dev, "", nil); code != 404 {
		t.Fatalf("чужая заявка у сотрудника: %d", code)
	}
	if code := e.call(t, "POST", "/admin/api/claims/"+webClaim.ID+"/cancel", dev, "{}", nil); code != 404 {
		t.Fatalf("отзыв чужой заявки: %d", code)
	}
	var mine struct{ Claims []store.Claim }
	e.call(t, "GET", "/admin/api/claims/mine", dev, "", &mine)
	if len(mine.Claims) != 1 {
		t.Fatalf("свои заявки: %d", len(mine.Claims))
	}
	if p, _ := e.st.Profile(ctx, u.ID); len(p.Models) != 1 {
		t.Fatal("доступ открыт до одобрения")
	}

	// Отклонение требует комментария.
	if code := e.call(t, "POST", "/admin/api/claims/"+webClaim.ID+"/decide", leadWeb, `{"approve":false}`, nil); code != 400 {
		t.Fatalf("отклонение без комментария: %d", code)
	}
	if code := e.call(t, "POST", "/admin/api/claims/"+webClaim.ID+"/decide", leadWeb, `{"approve":false,"comment":"предела достаточно"}`, nil); code != 200 {
		t.Fatalf("отклонение: %d", code)
	}

	// Одобрение применяет изменение сразу.
	var out claimOut
	if code := e.call(t, "POST", "/admin/api/claims/"+model.ID+"/decide", leadCore, `{"approve":true,"comment":"согласовано"}`, &out); code != 200 || out.Claim.Status != store.ClaimApproved {
		t.Fatalf("одобрение: %d %+v", code, out.Claim)
	}
	if p, _ := e.st.Profile(ctx, u.ID); len(p.Models) != 2 {
		t.Fatalf("доступ к модели не открыт: %v", p.Models)
	}
	if code := e.call(t, "POST", "/admin/api/cabinet/keys", dev, `{"name":"локальный","models":["local-1"]}`, nil); code != 201 {
		t.Fatalf("ключ с одобренной моделью: %d", code)
	}
	// Повторное решение и отзыв решённой заявки невозможны.
	if code := e.call(t, "POST", "/admin/api/claims/"+model.ID+"/decide", admin, `{"approve":false,"comment":"передумали"}`, nil); code != 409 {
		t.Fatalf("повторное решение: %d", code)
	}
	if code := e.call(t, "POST", "/admin/api/claims/"+model.ID+"/cancel", dev, "{}", nil); code != 409 {
		t.Fatalf("отзыв решённой заявки: %d", code)
	}
	// Все шаги — в перечне действий.
	e.call(t, "GET", "/admin/api/claims/"+model.ID, dev, "", &out)
	var actions []string
	for _, s := range out.Steps {
		actions = append(actions, s.Action)
	}
	if strings.Join(actions, ",") != "created,approved,applied" || out.Steps[1].Actor != "lead-core" || out.Steps[1].Comment != "согласовано" {
		t.Fatalf("шаги заявки: %+v", out.Steps)
	}

	// Остальные виды заявок.
	_, rpm := create(dev, `{"kind":"rpm","params":{"rpm":200},"reason":"не хватает предела для агента"}`)
	_, budget := create(dev, `{"kind":"budget","params":{"limit":5000},"reason":"большой проект в этом месяце"}`)
	_, key := create(dev, `{"kind":"key","params":{"name":"для агента","models":["ext-1"],"rpm":300,"days":10},"reason":"нужен отдельный ключ для агента"}`)
	_, cancelled := create(dev, `{"kind":"budget","params":{"limit":9000},"reason":"большой проект в этом месяце"}`)
	for _, id := range []string{rpm.ID, budget.ID, key.ID} {
		if code := e.call(t, "POST", "/admin/api/claims/"+id+"/decide", admin, `{"approve":true}`, nil); code != 200 {
			t.Fatalf("одобрение %s: %d", id, code)
		}
	}
	// Ключ по заявке — третий действующий: предел самостоятельного выпуска ему не мешает.
	p, _ := e.st.Profile(ctx, u.ID)
	if p.MaxRPM != 300 {
		t.Fatalf("предел после одобрения: %d", p.MaxRPM)
	}
	keys, _ := e.st.KeysOfUser(ctx, u.ID)
	found := false
	for _, k := range keys {
		if k.Name == "для агента" {
			found = k.RPM == 300 && k.ExpiresAt != nil && k.Owner == "dev"
		}
	}
	if !found {
		t.Fatalf("ключ по заявке не создан: %+v", keys)
	}
	budgets, _ := e.st.ListBudgets(ctx)
	if len(budgets) != 1 || budgets[0].Scope != store.ScopeOwner || budgets[0].Subject != "dev" || budgets[0].Limit != 5000 {
		t.Fatalf("бюджет по заявке: %+v", budgets)
	}
	if code := e.call(t, "POST", "/admin/api/claims/"+cancelled.ID+"/cancel", dev, "{}", &out); code != 200 || out.Claim.Status != store.ClaimCancelled {
		t.Fatalf("отзыв: %d", code)
	}
	if code := e.call(t, "POST", "/admin/api/claims/"+cancelled.ID+"/decide", admin, `{"approve":true}`, nil); code != 409 {
		t.Fatalf("одобрение отозванной заявки: %d", code)
	}

	// Срок действия: просроченную заявку нельзя одобрить, она закрывается сама.
	_, late := create(dev, `{"kind":"budget","params":{"limit":9000},"reason":"большой проект в этом месяце"}`)
	e.gw.cabinetTick(ctx, time.Now().Add(claimTTL+time.Hour))
	e.call(t, "GET", "/admin/api/claims/"+late.ID, dev, "", &out)
	if out.Claim.Status != store.ClaimExpired {
		t.Fatalf("просроченная заявка: %s", out.Claim.Status)
	}
	if code := e.call(t, "POST", "/admin/api/claims/"+late.ID+"/decide", admin, `{"approve":true}`, nil); code != 409 {
		t.Fatalf("одобрение просроченной заявки: %d", code)
	}
	if b, _ := e.st.ListBudgets(ctx); b[0].Limit != 5000 {
		t.Fatal("просроченная заявка применена")
	}
}

func TestNotices(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	lead := e.lead(t, "lead", "core")
	leadWeb := e.lead(t, "lead-web", "web")
	dev, u := e.developer(t, "dev", "core", "ext-1")
	other, _ := e.developer(t, "other", "core", "ext-1")

	type notices struct {
		Notices []store.Notice
		Unread  int
	}
	get := func(tok string) notices {
		var n notices
		if code := e.call(t, "GET", "/admin/api/notices", tok, "", &n); code != 200 {
			t.Fatalf("уведомления: %d", code)
		}
		return n
	}

	// Открытая панель получает счётчик по SSE.
	req, _ := http.NewRequest("GET", e.srv.URL+"/admin/api/notices/stream", nil)
	req.Header.Set("Authorization", "Bearer "+dev)
	sctx, stop := context.WithCancel(ctx)
	defer stop()
	resp, err := http.DefaultClient.Do(req.WithContext(sctx))
	if err != nil || resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("поток уведомлений: %v", err)
	}
	defer resp.Body.Close()
	events := make(chan string, 16)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			if strings.HasPrefix(sc.Text(), "data: ") {
				events <- strings.TrimPrefix(sc.Text(), "data: ")
			}
		}
	}()
	wait := func(want string) {
		t.Helper()
		deadline := time.After(3 * time.Second)
		for {
			select {
			case got := <-events:
				if got == want {
					return
				}
			case <-deadline:
				t.Fatalf("по SSE не пришло %s", want)
			}
		}
	}
	wait(`{"unread":0}`)

	// Заявка: уведомление получает руководитель своей команды, но не чужой.
	var c claimOut
	e.call(t, "POST", "/admin/api/claims", dev, `{"kind":"budget","params":{"limit":100},"reason":"большой проект в этом месяце"}`, &c)
	if n := get(lead); n.Unread != 1 || n.Notices[0].Kind != "claim" {
		t.Fatalf("уведомление руководителю: %+v", n)
	}
	if n := get(leadWeb); n.Unread != 0 {
		t.Fatalf("уведомление руководителю чужой команды: %+v", n)
	}
	e.call(t, "POST", "/admin/api/claims/"+c.Claim.ID+"/decide", lead, `{"approve":true}`, nil)
	wait(`{"unread":1}`)
	n := get(dev)
	if n.Unread != 1 || n.Notices[0].Title != "Заявка одобрена" {
		t.Fatalf("уведомление сотруднику: %+v", n)
	}
	if got := get(other); got.Unread != 0 || len(got.Notices) != 0 {
		t.Fatalf("чужие уведомления видны: %+v", got)
	}
	// Чужое уведомление прочитать нельзя.
	var read struct{ Unread int }
	e.call(t, "POST", "/admin/api/notices/read", other, `{"ids":["`+n.Notices[0].ID+`"]}`, &read)
	if get(dev).Unread != 1 {
		t.Fatal("уведомление отмечено прочитанным чужой учётной записью")
	}
	if code := e.call(t, "POST", "/admin/api/notices/read", dev, `{}`, nil); code != 400 {
		t.Fatalf("отметка без перечня: %d", code)
	}
	if code := e.call(t, "POST", "/admin/api/notices/read", dev, `{"ids":["`+n.Notices[0].ID+`"]}`, &read); code != 200 || read.Unread != 0 {
		t.Fatalf("отметка о прочтении: %d %+v", code, read)
	}
	wait(`{"unread":0}`)

	// Расход 80 и 100 % бюджета: по одному уведомлению на порог за период.
	var key struct {
		Key    store.Key
		Secret string
	}
	e.call(t, "POST", "/admin/api/cabinet/keys", dev, `{"name":"мой","models":["ext-1"],"days":2}`, &key)
	spend := func(cost float64) {
		e.st.InsertRequest(ctx, store.Request{ID: store.NewID(), Time: time.Now(), KeyID: key.Key.ID, Owner: "dev", Decision: "external", Zone: "external", Cost: cost})
	}
	count := func(kind string) (n int) {
		for _, x := range get(dev).Notices {
			if x.Kind == kind {
				n++
			}
		}
		return n
	}
	spend(50)
	e.gw.cabinetTick(ctx, time.Now())
	if count("budget") != 0 {
		t.Fatal("уведомление о бюджете раньше порога")
	}
	spend(35)
	e.gw.cabinetTick(ctx, time.Now())
	e.gw.cabinetTick(ctx, time.Now())
	if count("budget") != 1 {
		t.Fatalf("уведомлений о 80 %%: %d", count("budget"))
	}
	spend(20)
	e.gw.cabinetTick(ctx, time.Now())
	e.gw.cabinetTick(ctx, time.Now())
	if count("budget") != 2 {
		t.Fatalf("уведомлений о бюджете после 100 %%: %d", count("budget"))
	}
	// Истечение ключа: одно уведомление.
	if count("key") != 1 {
		t.Fatalf("уведомлений об истечении ключа: %d", count("key"))
	}

	// Блокировка своего запроса; в тексте нет содержимого запроса.
	before := count("block")
	const secret = "Qwerty-Sup3r-Secret"
	body, _ := json.Marshal(map[string]any{"model": "ext-1", "messages": []any{map[string]string{"role": "user", "content": "пароль: " + secret}}})
	for i := 0; i < 3; i++ {
		e.do(t, "POST", "/v1/chat/completions", key.Secret, string(body))
	}
	eventually(t, "уведомление о блокировке", func() bool { return count("block") == before+1 })
	time.Sleep(50 * time.Millisecond)
	if count("block") != before+1 {
		t.Fatal("уведомление о блокировке повторяется на каждый запрос")
	}
	for _, x := range get(dev).Notices {
		if strings.Contains(x.Title+x.Body, secret) {
			t.Fatal("в уведомление попало содержимое запроса")
		}
	}
	e.call(t, "POST", "/admin/api/notices/read", dev, `{"all":true}`, &read)
	if read.Unread != 0 || get(dev).Unread != 0 {
		t.Fatal("«прочитать все» не сработало")
	}
	_ = u
}
