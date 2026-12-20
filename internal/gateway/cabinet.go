package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/miroslavrov/uzel/internal/auth"
	"github.com/miroslavrov/uzel/internal/store"
)

// Права личного кабинета, заявок и приглашений.
const (
	// PermCabinet — свои ключи, запросы, расход и заявки сотрудника.
	PermCabinet = "cabinet.use"
	// PermClaims — очередь заявок: одобрение и отклонение.
	PermClaims = "claims.decide"
	// PermStaff — приглашение сотрудников и их пределы.
	PermStaff = "staff.invite"
)

// Роль сотрудника и новые права дописываются к матрице здесь, чтобы
// не менять общий файл roles.go.
func init() {
	rolePerms[store.RoleDeveloper] = set(nil, PermCabinet)
	for _, role := range []string{store.RoleAdmin, store.RoleLead} {
		rolePerms[role][PermClaims] = true
		rolePerms[role][PermStaff] = true
	}
}

// cabinetState — состояние личного кабинета в памяти экземпляра.
type cabinetState struct {
	protection atomic.Pointer[protectionState]
	protMu     sync.Mutex
	hub        hub
	owners     ownerCache
	blockNote  sync.Map // ключ «пользователь:час» → уведомление о блокировке уже отправлено
}

// cabinetRoutes регистрирует адреса кабинета, заявок, уведомлений и защиты ответов.
func (g *Gateway) cabinetRoutes(mux *http.ServeMux) {
	for route, h := range map[string]struct {
		perm string
		fn   http.HandlerFunc
	}{
		// Профиль и безопасность: любая роль.
		"GET /admin/api/cabinet/profile":          {"", g.cabinetProfile},
		"POST /admin/api/cabinet/totp/setup":      {"", g.totpSetup},
		"POST /admin/api/cabinet/totp/enable":     {"", g.totpEnable},
		"POST /admin/api/cabinet/totp/disable":    {"", g.totpDisable},
		"POST /admin/api/cabinet/totp/backup":     {"", g.totpBackup},
		"GET /admin/api/cabinet/sessions":         {"", g.cabinetSessions},
		"DELETE /admin/api/cabinet/sessions/{id}": {"", g.cabinetEndSession},
		// Уведомления: любая роль.
		"GET /admin/api/notices":        {"", g.noticeList},
		"POST /admin/api/notices/read":  {"", g.noticeRead},
		"GET /admin/api/notices/stream": {"", g.noticeStream},
		// Кабинет сотрудника.
		"GET /admin/api/cabinet/summary":            {PermCabinet, g.cabinetSummary},
		"GET /admin/api/cabinet/models":             {PermCabinet, g.cabinetModels},
		"GET /admin/api/cabinet/keys":               {PermCabinet, g.cabinetKeys},
		"POST /admin/api/cabinet/keys":              {PermCabinet, g.cabinetIssueKey},
		"POST /admin/api/cabinet/keys/{id}/reissue": {PermCabinet, g.cabinetReissueKey},
		"DELETE /admin/api/cabinet/keys/{id}":       {PermCabinet, g.cabinetRevokeKey},
		"GET /admin/api/cabinet/requests":           {PermCabinet, g.cabinetRequests},
		// Заявки.
		"GET /admin/api/claims/mine":         {PermCabinet, g.claimMine},
		"POST /admin/api/claims":             {PermCabinet, g.claimCreate},
		"POST /admin/api/claims/{id}/cancel": {PermCabinet, g.claimCancel},
		"GET /admin/api/claims/{id}":         {"", g.claimGet},
		"GET /admin/api/claims":              {PermClaims, g.claimQueue},
		"POST /admin/api/claims/{id}/decide": {PermClaims, g.claimDecide},
		// Сотрудники и приглашения.
		"GET /admin/api/staff":              {PermStaff, g.staffList},
		"POST /admin/api/staff":             {PermStaff, g.staffInvite},
		"PATCH /admin/api/staff/{id}":       {PermStaff, g.staffUpdate},
		"POST /admin/api/staff/{id}/invite": {PermStaff, g.staffReinvite},
		// Кэш ответов и проверка ответов.
		"GET /admin/api/protection": {PermPolicyRead, g.protectionGet},
		"PUT /admin/api/protection": {PermPolicyWrite, g.protectionPut},
	} {
		mux.HandleFunc(route, g.allow(h.perm, h.fn))
	}
	mux.HandleFunc("POST /admin/api/auth/invite/check", g.inviteCheck)
	mux.HandleFunc("POST /admin/api/auth/invite/accept", g.inviteAccept)
}

// readJSON разбирает тело запроса панели.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(v); err != nil {
		writeError(w, 400, "invalid_json", "некорректное тело запроса")
		return false
	}
	return true
}

func notFound(w http.ResponseWriter, what string) {
	writeError(w, 404, "not_found", what+" не найден")
}

// Адреса, доступные до смены временного пароля и до включения обязательного
// второго фактора: только то, что нужно, чтобы эти требования выполнить.
var gateOpen = map[string]bool{
	"GET /admin/api/me":                       true,
	"PUT /admin/api/me/password":              true,
	"GET /admin/api/cabinet/profile":          true,
	"POST /admin/api/cabinet/totp/setup":      true,
	"POST /admin/api/cabinet/totp/enable":     true,
	"GET /admin/api/cabinet/sessions":         true,
	"GET /admin/api/notices/stream":           true,
	"DELETE /admin/api/cabinet/sessions/{id}": true,
}

// gate останавливает запрос, пока пользователь не сменил временный пароль
// или не включил второй фактор, обязательный для его роли. Возвращает true,
// если ответ уже отправлен. Сбой чтения профиля закрывает доступ.
func (g *Gateway) gate(w http.ResponseWriter, r *http.Request, u store.User) bool {
	p, err := g.Store.Profile(r.Context(), u.ID)
	if err != nil {
		g.storageError(w, err)
		return true
	}
	if gateOpen[r.Pattern] {
		return false
	}
	if p.MustChange {
		writeError(w, 403, "password_change_required", "пароль временный: задайте свой пароль в разделе «Профиль и безопасность»")
		return true
	}
	if !p.TOTPEnabled && g.totpRequired(u.Role) {
		writeError(w, 403, "totp_setup_required", "для вашей роли обязателен второй фактор: включите его в разделе «Профиль и безопасность»")
		return true
	}
	return false
}

// commonPasswords — пароли, которые подбирают первыми.
var commonPasswords = map[string]bool{
	"1234567890": true, "0123456789": true, "qwertyuiop": true, "password123": true, "1q2w3e4r5t": true,
	"qwerty12345": true, "1234567890-": true, "password1234": true, "йцукенгшщз": true, "administrator": true,
}

// passwordRule проверяет сложность пароля и возвращает описание нарушения.
// Длину проверяет auth.HashPassword.
func passwordRule(login, password string) string {
	var letters, digits, other bool
	same := true
	runes := []rune(password)
	for _, c := range runes {
		switch {
		case unicode.IsLetter(c):
			letters = true
		case unicode.IsDigit(c):
			digits = true
		default:
			other = true
		}
		same = same && c == runes[0]
	}
	classes := 0
	for _, ok := range []bool{letters, digits, other} {
		if ok {
			classes++
		}
	}
	low := strings.ToLower(password)
	switch {
	case len(runes) > 0 && same:
		return "пароль не может состоять из одного повторяющегося знака"
	case classes < 2:
		return "пароль должен содержать знаки хотя бы двух видов: буквы, цифры, прочие знаки"
	case commonPasswords[low]:
		return "этот пароль слишком распространён"
	case len(login) >= 3 && strings.Contains(low, strings.ToLower(login)):
		return "пароль не должен содержать логин"
	}
	return ""
}

// PasswordRules — правила пароля словами, для показа в панели.
var PasswordRules = []string{
	"не короче 10 знаков и не длиннее 72 байт",
	"знаки хотя бы двух видов: буквы, цифры, прочие знаки",
	"не содержит логин и не входит в перечень распространённых паролей",
}

// passwordSet отмечает в профиле смену пароля. temporary: пароль задал не сам
// пользователь, при первом входе его придётся сменить.
func (g *Gateway) passwordSet(ctx context.Context, userID string, temporary bool) error {
	p, err := g.Store.Profile(ctx, userID)
	if err != nil {
		return err
	}
	now := time.Now()
	p.MustChange, p.PasswordAt = temporary, &now
	return g.Store.SaveProfile(ctx, p)
}

type sessionStart struct{}

// keepSession запоминает время начала сеанса перед обновлением токена:
// обновление создаёт новую запись сеанса, а вход остаётся тем же.
func (g *Gateway) keepSession(r *http.Request, s store.Session) *http.Request {
	list, err := g.Store.ListSessions(r.Context(), s.UserID)
	if err != nil {
		return r
	}
	for _, x := range list {
		if x.ID == s.ID {
			return r.WithContext(context.WithValue(r.Context(), sessionStart{}, x.StartedAt))
		}
	}
	return r
}

// sessionMeta дописывает к новому сеансу устройство и адрес для списка сеансов.
// Сбой записи входу не мешает.
func (g *Gateway) sessionMeta(r *http.Request, id string) {
	started, ok := r.Context().Value(sessionStart{}).(time.Time)
	if !ok {
		started = time.Now()
	}
	agent := r.UserAgent()
	if len(agent) > 200 {
		agent = agent[:200]
	}
	if err := g.Store.SetSessionMeta(r.Context(), id, agent, clientIP(r), started); err != nil {
		g.Log.Warn("сведения о сеансе не записаны", "err", err)
	}
}

// clientIP возвращает адрес клиента: за балансировщиком — из его заголовка.
func clientIP(r *http.Request) string {
	if v := r.Header.Get("X-Forwarded-For"); v != "" {
		return strings.TrimSpace(strings.Split(v, ",")[0])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (g *Gateway) cabinetProfile(w http.ResponseWriter, r *http.Request) {
	u := actor(r)
	p, err := g.Store.Profile(r.Context(), u.ID)
	if err != nil {
		g.storageError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{
		"user": u, "profile": p, "backup_codes_left": len(p.BackupCodes),
		"totp_required": g.totpRequired(u.Role), "password_rules": PasswordRules,
	})
}

func (g *Gateway) cabinetSessions(w http.ResponseWriter, r *http.Request) {
	list, err := g.Store.ListSessions(r.Context(), actor(r).ID)
	if err != nil {
		g.storageError(w, err)
		return
	}
	c, _ := g.Auth.Parse(bearer(r))
	type view struct {
		store.SessionInfo
		Current bool `json:"current"`
	}
	out := make([]view, len(list))
	for i, s := range list {
		out[i] = view{SessionInfo: s, Current: s.ID == c.Session}
	}
	writeJSON(w, 200, map[string]any{"sessions": out})
}

// cabinetEndSession завершает один из своих сеансов. Чужой сеанс отвечает
// так же, как несуществующий.
func (g *Gateway) cabinetEndSession(w http.ResponseWriter, r *http.Request) {
	list, err := g.Store.ListSessions(r.Context(), actor(r).ID)
	if err != nil {
		g.storageError(w, err)
		return
	}
	for _, s := range list {
		if s.ID == r.PathValue("id") {
			if err := g.Store.DeleteSession(r.Context(), s.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
				g.storageError(w, err)
				return
			}
			w.WriteHeader(204)
			return
		}
	}
	notFound(w, "сеанс")
}

// setPassword проверяет и хеширует новый пароль.
func setPassword(login, password string) (hash, problem string) {
	hash, err := auth.HashPassword(password)
	if err != nil {
		return "", err.Error()
	}
	return hash, passwordRule(login, password)
}
