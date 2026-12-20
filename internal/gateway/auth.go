package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/miroslavrov/uzel/internal/auth"
	"github.com/miroslavrov/uzel/internal/store"
)

const (
	refreshCookie = "uzel_refresh"
	// После loginAttempts неудачных попыток вход с этим логином закрыт на loginWindow.
	loginAttempts = 5
	loginWindow   = 10 * time.Minute
)

type userKey struct{}

// actor возвращает пользователя панели, от имени которого идёт запрос.
func actor(r *http.Request) store.User {
	u, _ := r.Context().Value(userKey{}).(store.User)
	return u
}

// loginGuard считает неудачные попытки входа по логину. Счётчик ведётся в
// памяти экземпляра: за балансировщиком предел умножается на число экземпляров.
type loginGuard struct {
	mu   sync.Mutex
	fail map[string][]time.Time
}

func (l *loginGuard) blocked(login string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	recent := l.fail[login][:0]
	for _, t := range l.fail[login] {
		if now.Sub(t) < loginWindow {
			recent = append(recent, t)
		}
	}
	if len(recent) == 0 {
		delete(l.fail, login)
	} else {
		l.fail[login] = recent
	}
	return len(recent) >= loginAttempts
}

func (l *loginGuard) failed(login string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.fail == nil {
		l.fail = map[string][]time.Time{}
	}
	if len(l.fail) > 10000 { // защита от перебора логинов, раздувающего память
		l.fail = map[string][]time.Time{}
	}
	l.fail[login] = append(l.fail[login], now)
}

func (l *loginGuard) reset(login string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.fail, login)
}

// EnsureAdmin создаёт первого администратора, если учётных записей ещё нет.
func (g *Gateway) EnsureAdmin(ctx context.Context, login, password string) error {
	users, err := g.Store.ListUsers(ctx)
	if err != nil {
		return err
	}
	if len(users) > 0 {
		return nil
	}
	if password == "" {
		return errors.New("учётных записей нет: задайте пароль первого администратора в UZEL_ADMIN_PASSWORD")
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	err = g.Store.CreateUser(ctx, store.User{
		ID: store.NewID(), Login: login, Name: "Администратор", Role: store.RoleAdmin, PasswordHash: hash, CreatedAt: time.Now(),
	})
	if errors.Is(err, store.ErrConflict) { // другой экземпляр успел раньше
		return nil
	}
	return err
}

// withUser пропускает запрос любого вошедшего пользователя.
func (g *Gateway) withUser(next http.HandlerFunc) http.HandlerFunc {
	return g.allow("", next)
}

// allow пропускает запрос пользователя, у роли которого есть право perm.
// Запросы, меняющие данные, попадают в перечень действий.
func (g *Gateway) allow(perm string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := g.Auth.Parse(bearer(r))
		if err != nil {
			writeError(w, 401, "unauthorized", "нужно войти в панель")
			return
		}
		// Роль и блокировка берутся из базы, а не из токена: изменение
		// действует сразу, а не после истечения токена.
		u, err := g.Store.UserByID(r.Context(), c.UserID)
		if errors.Is(err, store.ErrNotFound) || (err == nil && u.Disabled) {
			writeError(w, 401, "unauthorized", "учётная запись отключена")
			return
		}
		if err != nil {
			g.storageError(w, err)
			return
		}
		read := r.Method == http.MethodGet || r.Method == http.MethodHead
		// Руководитель без команды не получает доступа: иначе его выборка не была бы ограничена.
		if perm != "" && (!rolePerms[u.Role][perm] || (u.Role == store.RoleLead && u.Team == "")) {
			if !read {
				g.event(r, u.Login, 403)
			}
			forbidden(w)
			return
		}
		if g.gate(w, r, u) {
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), userKey{}, u))
		if read {
			next(w, r)
			return
		}
		sw := &statusWriter{ResponseWriter: w, status: 200}
		next(sw, r)
		g.event(r, u.Login, sw.status)
	}
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (s *statusWriter) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// event записывает действие в панели. Тело запроса не сохраняется.
func (g *Gateway) event(r *http.Request, login string, status int) {
	action := r.Method + " " + r.Pattern[strings.Index(r.Pattern, "/"):]
	target := r.PathValue("id")
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 3*time.Second)
	defer cancel()
	err := g.Store.InsertEvent(ctx, store.Event{ID: store.NewID(), Time: time.Now(), Actor: login, Action: action, Target: target, Status: status})
	if err != nil {
		g.Log.Error("действие в панели не записано", "err", err, "actor", login, "action", action)
	}
}

type userView struct {
	store.User
	Self bool `json:"self,omitempty"`
}

func (g *Gateway) startSession(w http.ResponseWriter, r *http.Request, u store.User) {
	refresh, hash := auth.NewRefresh()
	now := time.Now()
	s := store.Session{ID: store.NewID(), UserID: u.ID, Hash: hash, CreatedAt: now, ExpiresAt: now.Add(g.Auth.RefreshTTL)}
	if err := g.Store.CreateSession(r.Context(), s); err != nil {
		g.storageError(w, err)
		return
	}
	g.sessionMeta(r, s.ID)
	access, err := g.Auth.Issue(auth.Claims{UserID: u.ID, Session: s.ID, Login: u.Login, Role: u.Role})
	if err != nil {
		writeError(w, 500, "internal_error", "не удалось выпустить токен")
		return
	}
	g.setRefresh(w, r, refresh, s.ExpiresAt)
	out := sessionView(g, u)
	out["access_token"], out["token_type"], out["expires_in"] = access, "Bearer", int(g.Auth.AccessTTL.Seconds())
	writeJSON(w, 200, out)
}

func (g *Gateway) setRefresh(w http.ResponseWriter, r *http.Request, value string, expires time.Time) {
	c := &http.Cookie{
		Name: refreshCookie, Value: value, Path: "/admin/api/auth", HttpOnly: true, SameSite: http.SameSiteStrictMode,
		Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https", Expires: expires,
	}
	if value == "" {
		c.MaxAge = -1
	}
	http.SetCookie(w, c)
}

func (g *Gateway) authLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Login    string `json:"login"`
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		writeError(w, 400, "invalid_json", "некорректное тело запроса")
		return
	}
	login := strings.ToLower(strings.TrimSpace(in.Login))
	if login == "" || in.Password == "" {
		writeError(w, 400, "invalid_request", "укажите логин и пароль")
		return
	}
	now := time.Now()
	if g.logins.blocked(login, now) {
		w.Header().Set("Retry-After", "600")
		writeError(w, 429, "too_many_attempts", "слишком много неудачных попыток входа, повторите через 10 минут")
		return
	}
	u, err := g.Store.UserByLogin(r.Context(), login)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		g.storageError(w, err)
		return
	}
	ok := false
	if err == nil {
		ok = auth.CheckPassword(u.PasswordHash, in.Password) && !u.Disabled
	} else {
		auth.Burn(in.Password)
	}
	if !ok {
		g.logins.failed(login, now)
		g.Metrics.Logins.WithLabelValues("failed").Inc()
		// Ответ один и тот же для неизвестного логина, неверного пароля и
		// отключённой записи: по нему нельзя узнать, есть ли такой логин.
		writeError(w, 401, "invalid_credentials", "неверный логин или пароль")
		return
	}
	if !g.secondFactor(w, r, u, in.Code) {
		return
	}
	g.logins.reset(login)
	g.Metrics.Logins.WithLabelValues("ok").Inc()
	g.startSession(w, r, u)
}

// authRefresh меняет токен обновления на новую пару. Старый токен перестаёт
// действовать: украденный токен нельзя использовать после законного владельца.
func (g *Gateway) authRefresh(w http.ResponseWriter, r *http.Request) {
	c, err := r.Cookie(refreshCookie)
	if err != nil || c.Value == "" {
		writeError(w, 401, "unauthorized", "сеанс не найден")
		return
	}
	s, err := g.Store.SessionByHash(r.Context(), auth.HashRefresh(c.Value))
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		g.storageError(w, err)
		return
	}
	if err != nil || time.Now().After(s.ExpiresAt) {
		g.setRefresh(w, r, "", time.Unix(0, 0))
		writeError(w, 401, "unauthorized", "сеанс истёк, войдите снова")
		return
	}
	u, err := g.Store.UserByID(r.Context(), s.UserID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		g.storageError(w, err)
		return
	}
	r = g.keepSession(r, s)
	if err := g.Store.DeleteSession(r.Context(), s.ID); err != nil {
		g.storageError(w, err)
		return
	}
	if errors.Is(err, store.ErrNotFound) || u.Disabled {
		g.setRefresh(w, r, "", time.Unix(0, 0))
		writeError(w, 401, "unauthorized", "учётная запись отключена")
		return
	}
	g.startSession(w, r, u)
}

func (g *Gateway) authLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(refreshCookie); err == nil && c.Value != "" {
		if s, err := g.Store.SessionByHash(r.Context(), auth.HashRefresh(c.Value)); err == nil {
			g.Store.DeleteSession(r.Context(), s.ID)
		}
	}
	g.setRefresh(w, r, "", time.Unix(0, 0))
	w.WriteHeader(204)
}

func (g *Gateway) adminMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, sessionView(g, actor(r)))
}

// mePassword меняет собственный пароль и закрывает остальные сеансы пользователя.
func (g *Gateway) mePassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		writeError(w, 400, "invalid_json", "некорректное тело запроса")
		return
	}
	u := actor(r)
	if !auth.CheckPassword(u.PasswordHash, in.Current) {
		writeError(w, 400, "invalid_request", "текущий пароль указан неверно")
		return
	}
	hash, err := auth.HashPassword(in.New)
	if err != nil {
		writeError(w, 400, "invalid_request", err.Error())
		return
	}
	if msg := passwordRule(u.Login, in.New); msg != "" {
		writeError(w, 400, "invalid_request", msg)
		return
	}
	if in.New == in.Current {
		writeError(w, 400, "invalid_request", "новый пароль должен отличаться от текущего")
		return
	}
	u.PasswordHash = hash
	if err := g.Store.UpdateUser(r.Context(), u); err != nil {
		g.storageError(w, err)
		return
	}
	if err := g.passwordSet(r.Context(), u.ID, false); err != nil {
		g.storageError(w, err)
		return
	}
	c, _ := g.Auth.Parse(bearer(r))
	if err := g.Store.DeleteUserSessions(r.Context(), u.ID, c.Session); err != nil {
		g.storageError(w, err)
		return
	}
	w.WriteHeader(204)
}

func (g *Gateway) adminListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := g.Store.ListUsers(r.Context())
	if err != nil {
		g.storageError(w, err)
		return
	}
	out := make([]userView, len(users))
	for i, u := range users {
		out[i] = userView{User: u, Self: u.ID == actor(r).ID}
	}
	writeJSON(w, 200, map[string]any{"users": out})
}

const roleHint = "роль: admin, security, lead, viewer или developer"

// withTeam проверяет связь роли и команды: руководителю команда обязательна,
// сотруднику — по желанию, у остальных ролей её нет.
func withTeam(u *store.User) string {
	u.Team = strings.TrimSpace(u.Team)
	if u.Role != store.RoleLead && u.Role != store.RoleDeveloper {
		u.Team = ""
		return ""
	}
	if u.Team == "" && u.Role == store.RoleLead {
		return "руководителю команды нужно указать команду"
	}
	if len([]rune(u.Team)) > 64 {
		return "название команды длиннее 64 знаков"
	}
	return ""
}

func (g *Gateway) adminCreateUser(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Login    string `json:"login"`
		Name     string `json:"name"`
		Role     string `json:"role"`
		Team     string `json:"team"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		writeError(w, 400, "invalid_json", "некорректное тело запроса")
		return
	}
	login := strings.ToLower(strings.TrimSpace(in.Login))
	if !idPattern.MatchString(login) {
		writeError(w, 400, "invalid_request", "логин: от 2 до 64 знаков, латинские буквы, цифры, точка, дефис, подчёркивание")
		return
	}
	if !validRole(in.Role) {
		writeError(w, 400, "invalid_request", roleHint)
		return
	}
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		writeError(w, 400, "invalid_request", err.Error())
		return
	}
	u := store.User{ID: store.NewID(), Login: login, Name: strings.TrimSpace(in.Name), Role: in.Role, Team: in.Team, PasswordHash: hash, CreatedAt: time.Now()}
	if msg := withTeam(&u); msg != "" {
		writeError(w, 400, "invalid_request", msg)
		return
	}
	if msg := passwordRule(login, in.Password); msg != "" {
		writeError(w, 400, "invalid_request", msg)
		return
	}
	if err := g.Store.CreateUser(r.Context(), u); err != nil {
		if errors.Is(err, store.ErrConflict) {
			writeError(w, 409, "conflict", "пользователь с таким логином уже есть")
			return
		}
		g.storageError(w, err)
		return
	}
	// Пароль задал администратор: при первом входе пользователь его сменит.
	if err := g.passwordSet(r.Context(), u.ID, true); err != nil {
		g.storageError(w, err)
		return
	}
	writeJSON(w, 201, map[string]any{"user": u})
}

// lastAdmin сообщает, останется ли панель без действующего администратора,
// если учётную запись id отключить, удалить или понизить.
func (g *Gateway) lastAdmin(ctx context.Context, id string) (bool, error) {
	users, err := g.Store.ListUsers(ctx)
	if err != nil {
		return false, err
	}
	for _, u := range users {
		if u.ID != id && u.Role == store.RoleAdmin && !u.Disabled {
			return false, nil
		}
	}
	return true, nil
}

func (g *Gateway) adminUpdateUser(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     *string `json:"name"`
		Role     *string `json:"role"`
		Team     *string `json:"team"`
		Disabled *bool   `json:"disabled"`
		Password *string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		writeError(w, 400, "invalid_json", "некорректное тело запроса")
		return
	}
	u, err := g.Store.UserByID(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, 404, "not_found", "пользователь не найден")
		return
	}
	if err != nil {
		g.storageError(w, err)
		return
	}
	wasAdmin := u.Role == store.RoleAdmin && !u.Disabled
	closeSessions := false
	if in.Name != nil {
		u.Name = strings.TrimSpace(*in.Name)
	}
	if in.Role != nil {
		if !validRole(*in.Role) {
			writeError(w, 400, "invalid_request", roleHint)
			return
		}
		u.Role = *in.Role
	}
	if in.Team != nil {
		u.Team = *in.Team
	}
	if msg := withTeam(&u); msg != "" {
		writeError(w, 400, "invalid_request", msg)
		return
	}
	if in.Disabled != nil {
		u.Disabled = *in.Disabled
		closeSessions = closeSessions || u.Disabled
	}
	if in.Password != nil {
		hash, err := auth.HashPassword(*in.Password)
		if err != nil {
			writeError(w, 400, "invalid_request", err.Error())
			return
		}
		if msg := passwordRule(u.Login, *in.Password); msg != "" {
			writeError(w, 400, "invalid_request", msg)
			return
		}
		u.PasswordHash, closeSessions = hash, true
	}
	if wasAdmin && (u.Role != store.RoleAdmin || u.Disabled) {
		last, err := g.lastAdmin(r.Context(), u.ID)
		if err != nil {
			g.storageError(w, err)
			return
		}
		if last {
			writeError(w, 409, "conflict", "нельзя оставить панель без действующего администратора")
			return
		}
	}
	if err := g.Store.UpdateUser(r.Context(), u); err != nil {
		g.storageError(w, err)
		return
	}
	if in.Password != nil && u.ID != actor(r).ID {
		if err := g.passwordSet(r.Context(), u.ID, true); err != nil {
			g.storageError(w, err)
			return
		}
	}
	if u.Disabled || u.Role != store.RoleDeveloper {
		g.revokeUserKeys(r.Context(), u.ID)
	}
	if closeSessions {
		if err := g.Store.DeleteUserSessions(r.Context(), u.ID, ""); err != nil {
			g.storageError(w, err)
			return
		}
	}
	writeJSON(w, 200, map[string]any{"user": u})
}

func (g *Gateway) adminDeleteUser(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == actor(r).ID {
		writeError(w, 409, "conflict", "нельзя удалить собственную учётную запись")
		return
	}
	last, err := g.lastAdmin(r.Context(), id)
	if err != nil {
		g.storageError(w, err)
		return
	}
	if last {
		writeError(w, 409, "conflict", "нельзя оставить панель без действующего администратора")
		return
	}
	g.revokeUserKeys(r.Context(), id)
	if err := g.Store.DeleteUser(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, 404, "not_found", "пользователь не найден")
			return
		}
		g.storageError(w, err)
		return
	}
	w.WriteHeader(204)
}

func (g *Gateway) adminListEvents(w http.ResponseWriter, r *http.Request) {
	ev, err := g.Store.ListEvents(r.Context(), 200)
	if err != nil {
		g.storageError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"events": ev})
}
