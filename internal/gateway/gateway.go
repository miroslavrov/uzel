// Package gateway — HTTP-слой шлюза: совместимый с OpenAI вход и служебный API.
package gateway

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/miroslavrov/uzel/internal/analytics"
	"github.com/miroslavrov/uzel/internal/auth"
	"github.com/miroslavrov/uzel/internal/breaker"
	"github.com/miroslavrov/uzel/internal/catalog"

	"github.com/miroslavrov/uzel/internal/check"
	"github.com/miroslavrov/uzel/internal/journal"
	"github.com/miroslavrov/uzel/internal/limits"
	"github.com/miroslavrov/uzel/internal/metrics"
	"github.com/miroslavrov/uzel/internal/models"
	"github.com/miroslavrov/uzel/internal/policy"
	"github.com/miroslavrov/uzel/internal/store"
)

const maxBody = 32 << 20

// Gateway связывает проверку, реестр моделей и хранилище.
type Gateway struct {
	Store   store.Store
	Checker *check.Checker
	Models  *models.Registry
	// Auth выпускает и проверяет токены панели.
	Auth *auth.Issuer
	Mode string
	Log  *slog.Logger
	// Box шифрует ключи поставщиков, введённые в панели. Без него ключ
	// поставщика можно задать только переменной окружения.
	Box *catalog.Box
	// DetectorModel — модель детектора; её нельзя убрать из перечня.
	DetectorModel string
	// WebDir — каталог с собранной панелью; пустая строка отключает её раздачу.
	WebDir string

	// Limiter считает предел запросов в минуту, Spend помнит расходы по бюджетам.
	// По умолчанию оба живут в памяти процесса; для нескольких экземпляров
	// шлюза их заменяют общими (Redis).
	Limiter limits.Limiter
	Spend   limits.Spend
	// Breakers — предохранители моделей.
	Breakers *breaker.Set
	// Metrics — показатели экземпляра.
	Metrics *metrics.Set
	// MetricsToken — токен для чтения показателей; пустая строка отключает /metrics.
	MetricsToken string
	// Journal — очередь записи журнала. Если не задана, запись идёт напрямую в хранилище.
	Journal *journal.Journal
	// Analytics — фоновая аналитика и оповещения (analytics.go).
	Analytics *analytics.Engine

	rt        atomic.Pointer[runtime]
	settings  settingsState
	egressURL *url.URL
	budgets   *budgetCache
	keys      keyCache
	checks    []Check
	draining  atomic.Bool
	logins    loginGuard

	// Cache — память ответов моделей, Bus — рассылка уведомлений между
	// экземплярами (Redis). Без них кэш выключен, а уведомления доходят
	// до открытой панели с опозданием. См. cabinet*.go и notify.go.
	Cache ReplyCache
	Bus   Bus
	cab   cabinetState
}

// New создаёт шлюз с настройками по умолчанию.
func New(st store.Store, ch *check.Checker, reg *models.Registry, mode string, log *slog.Logger) *Gateway {
	mem := limits.NewMemory(spendTTL)
	g := &Gateway{
		Store: st, Checker: ch, Models: reg, Mode: mode, Log: log,
		Limiter: mem, Spend: mem, budgets: newBudgetCache(), Metrics: metrics.New(),
	}
	// Ключ подписи по умолчанию случайный: его заменяют, когда экземпляров несколько.
	g.Auth, _ = auth.NewIssuer(auth.RandomSecret())
	g.Configure(Resilience{})
	// Сбой хранилища не снимает готовность: известные ключи экземпляр
	// обслуживает из памяти, а база общая, так что другой экземпляр не поможет.
	g.AddCheck(Check{Name: "storage", Ping: st.Ping})
	return g
}

// Handler возвращает маршруты шлюза.
func (g *Gateway) Handler() http.Handler {
	mux := http.NewServeMux()
	// /healthz отвечает, пока процесс жив; /readyz — пока экземпляр может принимать запросы.
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, map[string]string{"status": "ok"}) })
	mux.HandleFunc("GET /readyz", g.handleReady)
	if g.MetricsToken != "" {
		h := g.Metrics.Handler()
		mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, r *http.Request) {
			if subtle.ConstantTimeCompare([]byte(bearer(r)), []byte(g.MetricsToken)) != 1 {
				writeError(w, 401, "unauthorized", "нужен токен для чтения показателей")
				return
			}
			h.ServeHTTP(w, r)
		})
	}

	mux.HandleFunc("POST /v1/chat/completions", g.withKey(g.handleChat))
	mux.HandleFunc("POST /v1/messages", g.withKey(g.handleMessages))
	mux.HandleFunc("GET /v1/models", g.withKey(g.handleModels))

	// Панель: у каждого адреса одно право, роль — набор прав (roles.go).
	for route, h := range map[string]struct {
		perm string
		fn   http.HandlerFunc
	}{
		"GET /admin/api/stats":                 {PermOverview, g.adminStats},
		"GET /admin/api/requests":              {PermJournal, g.adminListRequests},
		"GET /admin/api/keys":                  {PermKeysRead, g.adminListKeys},
		"POST /admin/api/keys":                 {PermKeysIssue, g.adminCreateKey},
		"DELETE /admin/api/keys/{id}":          {PermKeysRevoke, g.adminRevokeKey},
		"GET /admin/api/budgets":               {PermBudgetsRead, g.adminListBudgets},
		"POST /admin/api/budgets":              {PermBudgetsWrite, g.adminCreateBudget},
		"DELETE /admin/api/budgets/{id}":       {PermBudgetsWrite, g.adminDeleteBudget},
		"GET /admin/api/policy":                {PermPolicyRead, g.adminGetPolicy},
		"PUT /admin/api/policy":                {PermPolicyWrite, g.adminPutPolicy},
		"GET /admin/api/policy/history":        {PermPolicyRead, g.adminPolicyHistory},
		"GET /admin/api/models":                {PermModelsRead, g.adminListModels},
		"GET /admin/api/catalog":               {PermModelsRead, g.adminGetCatalog},
		"PUT /admin/api/catalog":               {PermModelsWrite, g.adminPutCatalog},
		"POST /admin/api/providers/{id}/check": {PermModelsWrite, g.adminCheckProvider},
		"GET /admin/api/resilience":            {PermModelsRead, g.adminGetResilience},
		"PUT /admin/api/resilience":            {PermModelsWrite, g.adminPutResilience},
		"GET /admin/api/users":                 {PermUsers, g.adminListUsers},
		"POST /admin/api/users":                {PermUsers, g.adminCreateUser},
		"PATCH /admin/api/users/{id}":          {PermUsers, g.adminUpdateUser},
		"DELETE /admin/api/users/{id}":         {PermUsers, g.adminDeleteUser},
		"GET /admin/api/events":                {PermAudit, g.adminListEvents},
		"GET /admin/api/me":                    {"", g.adminMe},
		"PUT /admin/api/me/password":           {"", g.mePassword},
		"POST /admin/api/check":                {PermCheck, g.adminCheck},
	} {
		mux.HandleFunc(route, g.allow(h.perm, h.fn))
	}
	g.analyticsRoutes(mux)
	g.cabinetRoutes(mux)
	mux.HandleFunc("POST /admin/api/auth/login", g.authLogin)
	mux.HandleFunc("POST /admin/api/auth/refresh", g.authRefresh)
	mux.HandleFunc("POST /admin/api/auth/logout", g.authLogout)
	if g.WebDir != "" {
		mux.Handle("/", g.webHandler())
	}
	return g.protect(mux)
}

// UseEgress направляет запросы к внешним моделям через прокси по адресу rawURL.
func (g *Gateway) UseEgress(rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return fmt.Errorf("egress_url: некорректный адрес %q", rawURL)
	}
	g.egressURL = u
	g.Configure(g.res())
	return nil
}

// clientFor выбирает путь к модели: внешние модели вызываются через
// компонент исходящих соединений, если он задан.
func (g *Gateway) clientFor(m models.Model) *http.Client {
	rt := g.rt.Load()
	if m.Zone == models.ZoneExternal && rt.egress != nil {
		return rt.egress
	}
	return rt.client
}

// ApplyPolicy проверяет политику и делает её действующей.
func (g *Gateway) ApplyPolicy(p policy.Policy) error {
	if err := p.Normalize(); err != nil {
		return err
	}
	if p.LocalModel != "" {
		m, ok := g.Models.Get(p.LocalModel)
		if !ok {
			return fmt.Errorf("local_model: модель %s не найдена", p.LocalModel)
		}
		if m.Zone != models.ZoneLocal {
			return fmt.Errorf("local_model: модель %s находится не в локальной зоне", p.LocalModel)
		}
	}
	return g.Checker.SetPolicy(p)
}

// idPattern — допустимый вид логинов и идентификаторов, которые задают в панели.
var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,63}$`)

type ctxKey struct{}

func bearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "Bearer ") {
		return strings.TrimSpace(h[7:])
	}
	// Клиенты Anthropic передают ключ в этом заголовке.
	return r.Header.Get("x-api-key")
}

func (g *Gateway) withKey(next func(http.ResponseWriter, *http.Request, store.Key)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		secret := bearer(r)
		if secret == "" {
			writeError(w, 401, "invalid_api_key", "не передан ключ доступа")
			return
		}
		k, err := g.lookupKey(r.Context(), store.HashSecret(secret))
		if errors.Is(err, store.ErrNotFound) || (err == nil && !k.Active(time.Now())) {
			writeError(w, 401, "invalid_api_key", "ключ недействителен, отозван или просрочен")
			return
		}
		if err != nil {
			g.Log.Error("поиск ключа", "err", err)
			writeError(w, 503, "storage_unavailable", "хранилище недоступно")
			return
		}
		next(w, r, k)
	}
}

func (g *Gateway) handleModels(w http.ResponseWriter, _ *http.Request, k store.Key) {
	type item struct {
		ID      string `json:"id"`
		Object  string `json:"object"`
		OwnedBy string `json:"owned_by"`
	}
	data := []item{}
	for _, m := range g.Models.List() {
		if !m.Disabled && k.Allows(m.ID) {
			data = append(data, item{ID: m.ID, Object: "model", OwnedBy: m.Zone})
		}
	}
	writeJSON(w, 200, map[string]any{"object": "list", "data": data})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// writeError отвечает в формате ошибок OpenAI.
func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]any{"message": msg, "type": "uzel_error", "code": code}})
}

// logRequest записывает запрос в журнал и учитывает его в показателях.
func (g *Gateway) logRequest(r store.Request) {
	decision, zone := r.Decision, r.Zone
	if decision == "" {
		decision = "none"
	}
	if zone == "" {
		zone = "none"
	}
	g.Metrics.Requests.WithLabelValues(r.API, decision, zone, strconv.Itoa(r.Status/100)+"xx").Inc()
	g.Metrics.Duration.WithLabelValues(zone).Observe(float64(r.DurationMS) / 1000)
	g.noticeRequest(r)
	if g.Journal != nil {
		g.Journal.Add(r)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := g.Store.InsertRequest(ctx, r); err != nil {
		g.Log.Error("запись журнала", "err", err, "request", r.ID)
	}
}
