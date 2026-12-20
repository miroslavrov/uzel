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
	"strings"
	"time"

	"github.com/miroslavrov/uzel/internal/check"
	"github.com/miroslavrov/uzel/internal/models"
	"github.com/miroslavrov/uzel/internal/policy"
	"github.com/miroslavrov/uzel/internal/store"
)

const maxBody = 32 << 20

// Gateway связывает проверку, реестр моделей и хранилище.
type Gateway struct {
	Store      store.Store
	Checker    *check.Checker
	Models     *models.Registry
	AdminToken string
	Mode       string
	Log        *slog.Logger
	// Client выполняет запросы к моделям.
	Client *http.Client
	// Egress выполняет запросы к внешним моделям через компонент исходящих
	// соединений. Если не задан, внешние модели вызываются напрямую.
	Egress *http.Client
	// WebDir — каталог с собранной панелью; пустая строка отключает её раздачу.
	WebDir string

	limiter *rateLimiter
	budgets *budgetCache
}

// New создаёт шлюз с настройками по умолчанию.
func New(st store.Store, ch *check.Checker, reg *models.Registry, adminToken, mode string, log *slog.Logger) *Gateway {
	return &Gateway{
		Store: st, Checker: ch, Models: reg, AdminToken: adminToken, Mode: mode, Log: log,
		limiter: newRateLimiter(), budgets: newBudgetCache(),
		Client: &http.Client{Transport: &http.Transport{
			MaxIdleConnsPerHost:   64,
			ResponseHeaderTimeout: 5 * time.Minute,
			IdleConnTimeout:       90 * time.Second,
		}},
	}
}

// Handler возвращает маршруты шлюза.
func (g *Gateway) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, map[string]string{"status": "ok"}) })

	mux.HandleFunc("POST /v1/chat/completions", g.withKey(g.handleChat))
	mux.HandleFunc("POST /v1/messages", g.withKey(g.handleMessages))
	mux.HandleFunc("GET /v1/models", g.withKey(g.handleModels))

	mux.HandleFunc("GET /admin/api/keys", g.withAdmin(g.adminListKeys))
	mux.HandleFunc("POST /admin/api/keys", g.withAdmin(g.adminCreateKey))
	mux.HandleFunc("DELETE /admin/api/keys/{id}", g.withAdmin(g.adminRevokeKey))
	mux.HandleFunc("GET /admin/api/requests", g.withAdmin(g.adminListRequests))
	mux.HandleFunc("GET /admin/api/policy", g.withAdmin(g.adminGetPolicy))
	mux.HandleFunc("PUT /admin/api/policy", g.withAdmin(g.adminPutPolicy))
	mux.HandleFunc("GET /admin/api/policy/history", g.withAdmin(g.adminPolicyHistory))
	mux.HandleFunc("GET /admin/api/models", g.withAdmin(g.adminListModels))
	mux.HandleFunc("GET /admin/api/me", g.withAdmin(g.adminMe))
	mux.HandleFunc("GET /admin/api/stats", g.withAdmin(g.adminStats))
	mux.HandleFunc("GET /admin/api/budgets", g.withAdmin(g.adminListBudgets))
	mux.HandleFunc("POST /admin/api/budgets", g.withAdmin(g.adminCreateBudget))
	mux.HandleFunc("DELETE /admin/api/budgets/{id}", g.withAdmin(g.adminDeleteBudget))
	if g.WebDir != "" {
		mux.Handle("/", g.webHandler())
	}
	return mux
}

// UseEgress направляет запросы к внешним моделям через прокси по адресу rawURL.
func (g *Gateway) UseEgress(rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return fmt.Errorf("egress_url: некорректный адрес %q", rawURL)
	}
	g.Egress = &http.Client{Transport: &http.Transport{
		Proxy:                 http.ProxyURL(u),
		MaxIdleConnsPerHost:   64,
		ResponseHeaderTimeout: 5 * time.Minute,
		IdleConnTimeout:       90 * time.Second,
	}}
	return nil
}

func (g *Gateway) clientFor(m models.Model) *http.Client {
	if m.Zone == models.ZoneExternal && g.Egress != nil {
		return g.Egress
	}
	return g.Client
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
		k, err := g.Store.KeyByHash(r.Context(), store.HashSecret(secret))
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

func (g *Gateway) withAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(bearer(r)), []byte(g.AdminToken)) != 1 {
			writeError(w, 401, "unauthorized", "нужен токен администратора")
			return
		}
		next(w, r)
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

func (g *Gateway) logRequest(r store.Request) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := g.Store.InsertRequest(ctx, r); err != nil {
		g.Log.Error("запись журнала", "err", err, "request", r.ID)
	}
}
