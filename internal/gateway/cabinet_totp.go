package gateway

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"rsc.io/qr"

	"github.com/miroslavrov/uzel/internal/auth"
	"github.com/miroslavrov/uzel/internal/store"
)

// Второй фактор входа: одноразовые коды по времени (RFC 6238, шаг 30 секунд,
// 6 цифр, HMAC-SHA1 — то, что понимают все приложения-аутентификаторы).

const (
	totpStep    = 30
	backupCodes = 10
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

func newTOTPSecret() string {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b32.EncodeToString(b)
}

// totpCode возвращает код для шага времени step.
func totpCode(secret string, step int64) (string, error) {
	key, err := b32.DecodeString(strings.ToUpper(strings.TrimSpace(secret)))
	if err != nil {
		return "", err
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	mac := hmac.New(sha1.New, key)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	n := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", n%1000000), nil
}

// totpVerify проверяет код с допуском в один шаг в обе стороны. Возвращает
// шаг, которому соответствует код; шаг не новее last не принимается, чтобы
// подсмотренный код нельзя было ввести повторно.
func totpVerify(secret, code string, now time.Time, last int64) (int64, bool) {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if len(code) != 6 {
		return 0, false
	}
	cur := now.Unix() / totpStep
	for _, step := range []int64{cur, cur - 1, cur + 1} {
		want, err := totpCode(secret, step)
		if err != nil {
			return 0, false
		}
		if step > last && subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			return step, true
		}
	}
	return 0, false
}

func hashCode(code string) string {
	sum := sha256.Sum256([]byte(normalizeCode(code)))
	return hex.EncodeToString(sum[:])
}

func normalizeCode(code string) string {
	return strings.ToLower(strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(code)))
}

// newBackupCodes возвращает резервные коды и их хеши для хранения.
func newBackupCodes() (codes, hashes []string) {
	for i := 0; i < backupCodes; i++ {
		b := make([]byte, 5)
		if _, err := rand.Read(b); err != nil {
			panic(err)
		}
		s := hex.EncodeToString(b)
		code := s[:5] + "-" + s[5:]
		codes, hashes = append(codes, code), append(hashes, hashCode(code))
	}
	return codes, hashes
}

// sealSecret шифрует секрет второго фактора ключом установки, если он задан.
func (g *Gateway) sealSecret(plain string) string {
	if g.Box != nil {
		if s, err := g.Box.Seal(plain); err == nil {
			return s
		}
	}
	return "plain:" + plain
}

func (g *Gateway) openSecret(sealed string) (string, error) {
	if s, ok := strings.CutPrefix(sealed, "plain:"); ok {
		return s, nil
	}
	return g.Box.Open(sealed)
}

// totpRequired сообщает, обязателен ли второй фактор для роли.
func (g *Gateway) totpRequired(role string) bool {
	for _, r := range g.protection().Auth.TOTPRoles {
		if r == role {
			return true
		}
	}
	return false
}

// secondFactor проверяет второй фактор при входе. Возвращает false, если
// ответ уже отправлен. Сбой чтения профиля вход не открывает.
func (g *Gateway) secondFactor(w http.ResponseWriter, r *http.Request, u store.User, code string) bool {
	p, err := g.Store.Profile(r.Context(), u.ID)
	if err != nil {
		g.storageError(w, err)
		return false
	}
	if !p.TOTPEnabled {
		return true
	}
	if strings.TrimSpace(code) == "" {
		writeError(w, 401, "totp_required", "введите код из приложения-аутентификатора")
		return false
	}
	if g.checkFactor(&p, code) {
		if err := g.Store.SaveProfile(r.Context(), p); err != nil {
			g.storageError(w, err)
			return false
		}
		return true
	}
	g.logins.failed(u.Login, time.Now())
	g.Metrics.Logins.WithLabelValues("failed").Inc()
	writeError(w, 401, "invalid_code", "неверный код")
	return false
}

// checkFactor принимает код приложения или резервный код и отмечает его
// использованным в профиле.
func (g *Gateway) checkFactor(p *store.Profile, code string) bool {
	secret, err := g.openSecret(p.TOTPSecret)
	if err != nil {
		return false
	}
	if step, ok := totpVerify(secret, code, time.Now(), p.TOTPStep); ok {
		p.TOTPStep = step
		return true
	}
	h := hashCode(code)
	for i, x := range p.BackupCodes {
		if subtle.ConstantTimeCompare([]byte(x), []byte(h)) == 1 {
			p.BackupCodes = append(p.BackupCodes[:i:i], p.BackupCodes[i+1:]...)
			return true
		}
	}
	return false
}

// qrSVG рисует QR-код строки в виде SVG.
func qrSVG(text string) (string, error) {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return "", err
	}
	const quiet = 4
	size := code.Size + 2*quiet
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges"><rect width="%d" height="%d" fill="#fff"/><path fill="#000" d="`, size, size, size, size)
	for y := 0; y < code.Size; y++ {
		for x := 0; x < code.Size; x++ {
			if code.Black(x, y) {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x+quiet, y+quiet)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return b.String(), nil
}

// totpSetup создаёт новый секрет и показывает его QR-кодом. Второй фактор
// начинает действовать только после подтверждения кодом (totpEnable).
func (g *Gateway) totpSetup(w http.ResponseWriter, r *http.Request) {
	u := actor(r)
	p, err := g.Store.Profile(r.Context(), u.ID)
	if err != nil {
		g.storageError(w, err)
		return
	}
	if p.TOTPEnabled {
		writeError(w, 409, "conflict", "второй фактор уже включён")
		return
	}
	secret := newTOTPSecret()
	p.TOTPSecret, p.TOTPStep = g.sealSecret(secret), 0
	if err := g.Store.SaveProfile(r.Context(), p); err != nil {
		g.storageError(w, err)
		return
	}
	uri := "otpauth://totp/" + url.PathEscape("Узел:"+u.Login) + "?secret=" + secret + "&issuer=" + url.QueryEscape("Узел") + "&algorithm=SHA1&digits=6&period=30"
	svg, err := qrSVG(uri)
	if err != nil {
		writeError(w, 500, "internal_error", "не удалось построить QR-код")
		return
	}
	writeJSON(w, 200, map[string]any{"secret": secret, "uri": uri, "qr": svg})
}

func (g *Gateway) totpEnable(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	p, err := g.Store.Profile(r.Context(), actor(r).ID)
	if err != nil {
		g.storageError(w, err)
		return
	}
	if p.TOTPEnabled || p.TOTPSecret == "" {
		writeError(w, 409, "conflict", "сначала начните подключение второго фактора")
		return
	}
	secret, err := g.openSecret(p.TOTPSecret)
	if err != nil {
		writeError(w, 409, "conflict", "секрет не читается, начните подключение заново")
		return
	}
	step, ok := totpVerify(secret, in.Code, time.Now(), 0)
	if !ok {
		writeError(w, 400, "invalid_code", "код не подошёл: проверьте время на устройстве и введите новый код")
		return
	}
	codes, hashes := newBackupCodes()
	p.TOTPEnabled, p.TOTPStep, p.BackupCodes = true, step, hashes
	if err := g.Store.SaveProfile(r.Context(), p); err != nil {
		g.storageError(w, err)
		return
	}
	// Резервные коды показываются один раз: хранятся только их хеши.
	writeJSON(w, 200, map[string]any{"backup_codes": codes})
}

// confirm проверяет пароль и код перед отключением второго фактора или
// выпуском новых резервных кодов.
func (g *Gateway) confirm(w http.ResponseWriter, r *http.Request) (store.Profile, bool) {
	var in struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	var p store.Profile
	if !readJSON(w, r, &in) {
		return p, false
	}
	u := actor(r)
	p, err := g.Store.Profile(r.Context(), u.ID)
	if err != nil {
		g.storageError(w, err)
		return p, false
	}
	if !p.TOTPEnabled {
		writeError(w, 409, "conflict", "второй фактор не включён")
		return p, false
	}
	if g.logins.blocked(u.Login, time.Now()) {
		writeError(w, 429, "too_many_attempts", "слишком много неудачных попыток, повторите через 10 минут")
		return p, false
	}
	if !auth.CheckPassword(u.PasswordHash, in.Password) || !g.checkFactor(&p, in.Code) {
		g.logins.failed(u.Login, time.Now())
		writeError(w, 400, "invalid_code", "пароль или код указаны неверно")
		return p, false
	}
	return p, true
}

func (g *Gateway) totpDisable(w http.ResponseWriter, r *http.Request) {
	p, ok := g.confirm(w, r)
	if !ok {
		return
	}
	if g.totpRequired(actor(r).Role) {
		writeError(w, 409, "conflict", "для вашей роли второй фактор обязателен, отключить его нельзя")
		return
	}
	p.TOTPEnabled, p.TOTPSecret, p.TOTPStep, p.BackupCodes = false, "", 0, nil
	if err := g.Store.SaveProfile(r.Context(), p); err != nil {
		g.storageError(w, err)
		return
	}
	w.WriteHeader(204)
}

func (g *Gateway) totpBackup(w http.ResponseWriter, r *http.Request) {
	p, ok := g.confirm(w, r)
	if !ok {
		return
	}
	codes, hashes := newBackupCodes()
	p.BackupCodes = hashes
	if err := g.Store.SaveProfile(r.Context(), p); err != nil {
		g.storageError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"backup_codes": codes})
}
