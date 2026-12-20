package gateway

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/miroslavrov/uzel/internal/auth"
	"github.com/miroslavrov/uzel/internal/store"
)

// Приглашение сотрудников. Администратор или руководитель создаёт учётную
// запись без пароля и получает одноразовую ссылку; пароль сотрудник задаёт
// сам. В хранилище лежит только хеш токена ссылки.

// inviteTTL — срок действия ссылки-приглашения.
const inviteTTL = 72 * time.Hour

type staffView struct {
	store.User
	Models  []string `json:"models"`
	MaxRPM  int      `json:"max_rpm"`
	MaxKeys int      `json:"max_keys"`
	Keys    int      `json:"keys"`
	TOTP    bool     `json:"totp_enabled"`
	// Status: invited — ещё не задал пароль, active, disabled.
	Status string `json:"status"`
}

// staffScope сообщает, вправе ли пользователь управлять сотрудником:
// администратор — любым, руководитель — только из своей команды.
func staffScope(actor, u store.User) bool {
	if u.Role != store.RoleDeveloper {
		return false
	}
	return actor.Role == store.RoleAdmin || (actor.Role == store.RoleLead && actor.Team != "" && u.Team == actor.Team)
}

func (g *Gateway) staffView(ctx context.Context, u store.User) (staffView, error) {
	v := staffView{User: u, Status: "active"}
	p, err := g.Store.Profile(ctx, u.ID)
	if err != nil {
		return v, err
	}
	keys, err := g.Store.KeysOfUser(ctx, u.ID)
	if err != nil {
		return v, err
	}
	v.Models, v.MaxRPM, v.MaxKeys, v.TOTP, v.Keys = p.Models, p.MaxRPM, p.MaxKeys, p.TOTPEnabled, activeCount(keys, time.Now())
	if v.Models == nil {
		v.Models = []string{}
	}
	switch {
	case u.Disabled:
		v.Status = "disabled"
	case u.PasswordHash == "":
		v.Status = "invited"
	}
	return v, nil
}

func (g *Gateway) staffList(w http.ResponseWriter, r *http.Request) {
	users, err := g.Store.ListUsers(r.Context())
	if err != nil {
		g.storageError(w, err)
		return
	}
	out := []staffView{}
	teams := map[string]bool{}
	for _, u := range users {
		if u.Team != "" && (actor(r).Role == store.RoleAdmin || u.Team == actor(r).Team) {
			teams[u.Team] = true
		}
		if !staffScope(actor(r), u) {
			continue
		}
		v, err := g.staffView(r.Context(), u)
		if err != nil {
			g.storageError(w, err)
			return
		}
		out = append(out, v)
	}
	names := make([]string, 0, len(teams))
	for t := range teams {
		names = append(names, t)
	}
	sort.Strings(names)
	writeJSON(w, 200, map[string]any{"staff": out, "teams": names})
}

// limitsIn — пределы сотрудника, которые задаёт приглашающий.
type limitsIn struct {
	Models  *[]string `json:"models"`
	MaxRPM  *int      `json:"max_rpm"`
	MaxKeys *int      `json:"max_keys"`
}

func (g *Gateway) applyLimits(p *store.Profile, in limitsIn) string {
	if in.Models != nil {
		seen := map[string]bool{}
		list := []string{}
		for _, id := range *in.Models {
			if _, ok := g.Models.Get(id); !ok {
				return "модель " + id + " не подключена"
			}
			if !seen[id] {
				seen[id] = true
				list = append(list, id)
			}
		}
		p.Models = list
	}
	if in.MaxRPM != nil {
		if *in.MaxRPM < 0 || *in.MaxRPM > 100000 {
			return "предел запросов в минуту: от 0 (без ограничения) до 100000"
		}
		p.MaxRPM = *in.MaxRPM
	}
	if in.MaxKeys != nil {
		if *in.MaxKeys < 0 || *in.MaxKeys > 50 {
			return "число ключей: от 0 до 50"
		}
		p.MaxKeys = *in.MaxKeys
	}
	return ""
}

// newInvite создаёт одноразовую ссылку для сотрудника; прежние ссылки гаснут.
func (g *Gateway) newInvite(ctx context.Context, userID, by string) (token string, expires time.Time, err error) {
	if err = g.Store.DeleteUserInvites(ctx, userID); err != nil {
		return
	}
	token, hash := auth.NewRefresh()
	now := time.Now()
	expires = now.Add(inviteTTL)
	err = g.Store.CreateInvite(ctx, store.Invite{ID: store.NewID(), UserID: userID, Hash: hash, CreatedBy: by, CreatedAt: now, ExpiresAt: expires})
	return
}

func (g *Gateway) staffInvite(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Login string `json:"login"`
		Name  string `json:"name"`
		Team  string `json:"team"`
		limitsIn
	}
	if !readJSON(w, r, &in) {
		return
	}
	me := actor(r)
	login := strings.ToLower(strings.TrimSpace(in.Login))
	if !idPattern.MatchString(login) {
		writeError(w, 400, "invalid_request", "логин: от 2 до 64 знаков, латинские буквы, цифры, точка, дефис, подчёркивание")
		return
	}
	team := strings.TrimSpace(in.Team)
	// Руководитель приглашает только в свою команду.
	if me.Role == store.RoleLead {
		if team != "" && team != me.Team {
			forbidden(w)
			return
		}
		team = me.Team
	}
	if len([]rune(team)) > 64 {
		writeError(w, 400, "invalid_request", "название команды длиннее 64 знаков")
		return
	}
	p := store.Profile{MaxKeys: 2}
	if msg := g.applyLimits(&p, in.limitsIn); msg != "" {
		writeError(w, 400, "invalid_request", msg)
		return
	}
	// Пароля у записи нет: войти нельзя, пока сотрудник не задаст его по ссылке.
	u := store.User{ID: store.NewID(), Login: login, Name: strings.TrimSpace(in.Name), Role: store.RoleDeveloper, Team: team, CreatedAt: time.Now()}
	if err := g.Store.CreateUser(r.Context(), u); err != nil {
		if errors.Is(err, store.ErrConflict) {
			writeError(w, 409, "conflict", "пользователь с таким логином уже есть")
			return
		}
		g.storageError(w, err)
		return
	}
	p.UserID = u.ID
	if err := g.Store.SaveProfile(r.Context(), p); err != nil {
		g.storageError(w, err)
		return
	}
	token, expires, err := g.newInvite(r.Context(), u.ID, me.Login)
	if err != nil {
		g.storageError(w, err)
		return
	}
	v, err := g.staffView(r.Context(), u)
	if err != nil {
		g.storageError(w, err)
		return
	}
	// Токен показывается один раз, как и секрет ключа.
	writeJSON(w, 201, map[string]any{"user": v, "invite_token": token, "invite_expires_at": expires})
}

// staffTarget находит сотрудника из адреса. Сотрудник чужой команды для
// руководителя не существует.
func (g *Gateway) staffTarget(w http.ResponseWriter, r *http.Request) (store.User, bool) {
	u, err := g.Store.UserByID(r.Context(), r.PathValue("id"))
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		g.storageError(w, err)
		return u, false
	}
	if err != nil || !staffScope(actor(r), u) {
		notFound(w, "сотрудник")
		return u, false
	}
	return u, true
}

// staffReinvite выдаёт новую ссылку: и не вошедшему сотруднику, и забывшему
// пароль. Прежний пароль перестаёт действовать, сеансы закрываются.
func (g *Gateway) staffReinvite(w http.ResponseWriter, r *http.Request) {
	u, ok := g.staffTarget(w, r)
	if !ok {
		return
	}
	if u.Disabled {
		writeError(w, 409, "conflict", "учётная запись отключена")
		return
	}
	u.PasswordHash = ""
	if err := g.Store.UpdateUser(r.Context(), u); err != nil {
		g.storageError(w, err)
		return
	}
	if err := g.Store.DeleteUserSessions(r.Context(), u.ID, ""); err != nil {
		g.storageError(w, err)
		return
	}
	token, expires, err := g.newInvite(r.Context(), u.ID, actor(r).Login)
	if err != nil {
		g.storageError(w, err)
		return
	}
	writeJSON(w, 201, map[string]any{"invite_token": token, "invite_expires_at": expires})
}

func (g *Gateway) staffUpdate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name      *string `json:"name"`
		Disabled  *bool   `json:"disabled"`
		ResetTOTP bool    `json:"reset_totp"`
		limitsIn
	}
	if !readJSON(w, r, &in) {
		return
	}
	u, ok := g.staffTarget(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	p, err := g.Store.Profile(ctx, u.ID)
	if err != nil {
		g.storageError(w, err)
		return
	}
	if msg := g.applyLimits(&p, in.limitsIn); msg != "" {
		writeError(w, 400, "invalid_request", msg)
		return
	}
	if in.ResetTOTP {
		p.TOTPEnabled, p.TOTPSecret, p.TOTPStep, p.BackupCodes = false, "", 0, nil
	}
	if in.Name != nil {
		u.Name = strings.TrimSpace(*in.Name)
	}
	if in.Disabled != nil {
		u.Disabled = *in.Disabled
	}
	if err := g.Store.UpdateUser(ctx, u); err != nil {
		g.storageError(w, err)
		return
	}
	if err := g.Store.SaveProfile(ctx, p); err != nil {
		g.storageError(w, err)
		return
	}
	if u.Disabled {
		// Отключённый сотрудник теряет и вход в панель, и доступ к моделям.
		g.revokeUserKeys(ctx, u.ID)
		if err := g.Store.DeleteUserSessions(ctx, u.ID, ""); err != nil {
			g.storageError(w, err)
			return
		}
	}
	v, err := g.staffView(ctx, u)
	if err != nil {
		g.storageError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"user": v})
}

// invited находит действующее приглашение по токену. Неизвестная,
// использованная и просроченная ссылки неразличимы.
func (g *Gateway) invited(w http.ResponseWriter, r *http.Request, token string) (store.Invite, store.User, bool) {
	var none store.User
	if g.logins.blocked("invite:"+clientIP(r), time.Now()) {
		writeError(w, 429, "too_many_attempts", "слишком много попыток, повторите через 10 минут")
		return store.Invite{}, none, false
	}
	inv, err := g.Store.InviteByHash(r.Context(), auth.HashRefresh(strings.TrimSpace(token)))
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		g.storageError(w, err)
		return inv, none, false
	}
	var u store.User
	if err == nil {
		u, err = g.Store.UserByID(r.Context(), inv.UserID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			g.storageError(w, err)
			return inv, none, false
		}
	}
	if err != nil || inv.UsedAt != nil || time.Now().After(inv.ExpiresAt) || u.Disabled {
		g.logins.failed("invite:"+clientIP(r), time.Now())
		writeError(w, 404, "invite_invalid", "ссылка недействительна или уже использована: попросите новую")
		return inv, none, false
	}
	return inv, u, true
}

func (g *Gateway) inviteCheck(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token string `json:"token"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	inv, u, ok := g.invited(w, r, in.Token)
	if !ok {
		return
	}
	writeJSON(w, 200, map[string]any{"login": u.Login, "name": u.Name, "team": u.Team, "expires_at": inv.ExpiresAt, "password_rules": PasswordRules})
}

func (g *Gateway) inviteAccept(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	inv, u, ok := g.invited(w, r, in.Token)
	if !ok {
		return
	}
	hash, msg := setPassword(u.Login, in.Password)
	if msg != "" {
		writeError(w, 400, "invalid_request", msg)
		return
	}
	// Сначала гасится ссылка: вторая попытка с тем же токеном получит отказ.
	if err := g.Store.UseInvite(r.Context(), inv.ID, time.Now()); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, 404, "invite_invalid", "ссылка недействительна или уже использована: попросите новую")
			return
		}
		g.storageError(w, err)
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
	g.event(r, u.Login, 204)
	w.WriteHeader(204)
}
