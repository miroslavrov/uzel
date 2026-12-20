package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/miroslavrov/uzel/internal/catalog"
	"github.com/miroslavrov/uzel/internal/models"
	"github.com/miroslavrov/uzel/internal/store"
)

const (
	docCatalog    = "catalog"
	docResilience = "resilience"
)

// settingsState — версии настроек из панели, применённые этим экземпляром.
// mu упорядочивает применение: изменение из панели и фоновая сверка не
// должны применить версии в обратном порядке.
type settingsState struct {
	mu         sync.Mutex
	catalog    catalog.Catalog
	catalogVer int
	resVer     int
}

// tunable — параметры отказоустойчивости, которые меняют из панели без
// перезапуска. Паузы остановки (drain_s, shutdown_s) задаются только файлом.
type tunable struct {
	Retries          int `json:"retries"`
	BackoffMS        int `json:"backoff_ms"`
	BreakerFailures  int `json:"breaker_failures"`
	BreakerOpenS     int `json:"breaker_open_s"`
	ConnectTimeoutMS int `json:"connect_timeout_ms"`
	HeaderTimeoutS   int `json:"header_timeout_s"`
	StreamIdleS      int `json:"stream_idle_s"`
}

func tunableOf(r Resilience) tunable {
	return tunable{r.Retries, r.BackoffMS, r.BreakerFailures, r.BreakerOpenS, r.ConnectTimeoutMS, r.HeaderTimeoutS, r.StreamIdleS}
}

func (t tunable) validate() error {
	for _, c := range []struct {
		name      string
		v, lo, hi int
	}{
		{"повторов", t.Retries, 0, 5},
		{"пауза перед повтором, мс", t.BackoffMS, 10, 10000},
		{"сбоев до отключения модели", t.BreakerFailures, 1, 100},
		{"пауза до пробного запроса, с", t.BreakerOpenS, 1, 3600},
		{"предел на соединение, мс", t.ConnectTimeoutMS, 100, 60000},
		{"ожидание начала ответа, с", t.HeaderTimeoutS, 1, 3600},
		{"молчание в потоковом ответе, с", t.StreamIdleS, 1, 3600},
	} {
		if c.v < c.lo || c.v > c.hi {
			return fmt.Errorf("%s: допустимо от %d до %d", c.name, c.lo, c.hi)
		}
	}
	return nil
}

func (t tunable) apply(r Resilience) Resilience {
	r.Retries, r.BackoffMS, r.BreakerFailures, r.BreakerOpenS = t.Retries, t.BackoffMS, t.BreakerFailures, t.BreakerOpenS
	r.ConnectTimeoutMS, r.HeaderTimeoutS, r.StreamIdleS = t.ConnectTimeoutMS, t.HeaderTimeoutS, t.StreamIdleS
	return r
}

// resolve проверяет перечень и строит по нему набор моделей. Перечень, после
// которого шлюз остался бы без модели для чувствительных запросов или без
// модели детектора, отклоняется.
func (g *Gateway) resolve(c catalog.Catalog) (map[string]models.Model, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	list, err := c.Resolve(g.Box)
	if err != nil {
		return nil, err
	}
	set, err := models.Validate(list, g.Mode == "local_only")
	if err != nil {
		return nil, err
	}
	need := func(id, role string) error {
		if id == "" {
			return nil
		}
		if m, ok := set[id]; !ok || m.Disabled || m.Zone != models.ZoneLocal {
			return fmt.Errorf("модель %s — %s: она должна оставаться включённой моделью локальной зоны", id, role)
		}
		return nil
	}
	if err := need(g.Checker.Policy().LocalModel, "локальная модель политики"); err != nil {
		return nil, err
	}
	if err := need(g.DetectorModel, "модель детектора"); err != nil {
		return nil, err
	}
	return set, nil
}

// InitSettings загружает настройки из хранилища. Если их там ещё нет,
// начальными становятся значения из файла настроек.
func (g *Gateway) InitSettings(ctx context.Context, fileModels []models.Model) error {
	initial, _ := json.Marshal(catalog.FromModels(fileModels))
	doc, err := g.docOr(ctx, docCatalog, initial)
	if err != nil {
		return err
	}
	var c catalog.Catalog
	if err := json.Unmarshal(doc.Value, &c); err != nil {
		return fmt.Errorf("перечень моделей в хранилище повреждён: %w", err)
	}
	set, err := g.resolve(c)
	if err != nil {
		return fmt.Errorf("перечень моделей из хранилища: %w", err)
	}
	g.Models.Set(set)
	g.settings.catalog, g.settings.catalogVer = c, doc.Version

	initial, _ = json.Marshal(tunableOf(g.res()))
	if doc, err = g.docOr(ctx, docResilience, initial); err != nil {
		return err
	}
	var t tunable
	if err := json.Unmarshal(doc.Value, &t); err != nil || t.validate() != nil {
		return errors.New("параметры отказоустойчивости в хранилище повреждены")
	}
	g.Configure(t.apply(g.res()))
	g.settings.resVer = doc.Version
	return nil
}

// docOr читает документ настроек, а если его нет — записывает начальный.
func (g *Gateway) docOr(ctx context.Context, name string, initial []byte) (store.Doc, error) {
	doc, err := g.Store.GetDoc(ctx, name)
	if !errors.Is(err, store.ErrNotFound) {
		return doc, err
	}
	if _, err := g.Store.PutDoc(ctx, name, initial, 0); err != nil && !errors.Is(err, store.ErrConflict) {
		return doc, err
	}
	// При конфликте другой экземпляр записал документ раньше: берём его.
	return g.Store.GetDoc(ctx, name)
}

// SyncSettings следит за версиями настроек в хранилище, пока не отменён ctx.
// Настройки меняют через один экземпляр; остальные подхватывают их здесь.
func (g *Gateway) SyncSettings(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		g.refreshSettings(ctx)
	}
}

func (g *Gateway) refreshSettings(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	g.settings.mu.Lock()
	defer g.settings.mu.Unlock()
	// Хранилище недоступно: действуют последние известные настройки.
	if doc, err := g.Store.GetDoc(ctx, docCatalog); err == nil && doc.Version != g.settings.catalogVer {
		var c catalog.Catalog
		err := json.Unmarshal(doc.Value, &c)
		var set map[string]models.Model
		if err == nil {
			set, err = g.resolve(c)
		}
		if err != nil {
			g.Log.Error("новая версия перечня моделей не применена", "version", doc.Version, "err", err)
		} else {
			g.Models.Set(set)
			g.Log.Info("применена новая версия перечня моделей", "version", doc.Version)
		}
		g.settings.catalog, g.settings.catalogVer = c, doc.Version
	}
	if doc, err := g.Store.GetDoc(ctx, docResilience); err == nil && doc.Version != g.settings.resVer {
		var t tunable
		if err := json.Unmarshal(doc.Value, &t); err != nil || t.validate() != nil {
			g.Log.Error("новая версия параметров отказоустойчивости не применена", "version", doc.Version)
		} else {
			g.Configure(t.apply(g.res()))
			g.Log.Info("применена новая версия параметров отказоустойчивости", "version", doc.Version)
		}
		g.settings.resVer = doc.Version
	}
}

// providerView — поставщик в ответе панели: вместо ключа — признак, что он задан.
type providerView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Zone      string `json:"zone"`
	BaseURL   string `json:"base_url"`
	APIKeyEnv string `json:"api_key_env"`
	Disabled  bool   `json:"disabled"`
	// Key: panel — ключ введён в панели, env — взят из переменной окружения,
	// env_missing — переменная указана, но пуста, none — ключа нет.
	Key string `json:"key"`
}

func (g *Gateway) catalogView() map[string]any {
	c, ver := g.settings.catalog, g.settings.catalogVer
	providers := make([]providerView, 0, len(c.Providers))
	for _, p := range c.Providers {
		v := providerView{ID: p.ID, Name: p.Name, Zone: p.Zone, BaseURL: p.BaseURL, APIKeyEnv: p.APIKeyEnv, Disabled: p.Disabled, Key: "none"}
		switch {
		case p.Secret != "":
			v.Key = "panel"
		case p.APIKeyEnv != "" && os.Getenv(p.APIKeyEnv) != "":
			v.Key = "env"
		case p.APIKeyEnv != "":
			v.Key = "env_missing"
		}
		providers = append(providers, v)
	}
	ms := c.Models
	if ms == nil {
		ms = []catalog.Model{}
	}
	return map[string]any{
		"version": ver, "providers": providers, "models": ms,
		"mode": g.Mode, "secrets": g.Box != nil, "egress": g.egressURL != nil,
	}
}

func (g *Gateway) adminGetCatalog(w http.ResponseWriter, _ *http.Request) {
	g.settings.mu.Lock()
	defer g.settings.mu.Unlock()
	writeJSON(w, 200, g.catalogView())
}

// adminPutCatalog заменяет перечень целиком. Запись проходит, только если
// версия в запросе совпадает с действующей: два администратора не затрут
// правки друг друга.
func (g *Gateway) adminPutCatalog(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Version   int `json:"version"`
		Providers []struct {
			catalog.Provider
			// APIKey — новый ключ; пустая строка оставляет прежний.
			APIKey string `json:"api_key"`
			// ClearKey убирает ключ, введённый в панели.
			ClearKey bool `json:"clear_key"`
		} `json:"providers"`
		Models []catalog.Model `json:"models"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		writeError(w, 400, "invalid_json", "некорректное тело запроса")
		return
	}
	g.settings.mu.Lock()
	defer g.settings.mu.Unlock()
	if in.Version != g.settings.catalogVer {
		writeError(w, 409, "conflict", "перечень успели изменить; обновите страницу и повторите")
		return
	}
	// Сохранённый ключ остаётся за поставщиком, только пока не изменился его
	// адрес: иначе сменой адреса ключ можно было бы отправить на чужой узел.
	old := map[string]string{}
	for _, p := range g.settings.catalog.Providers {
		old[p.ID+"\n"+p.BaseURL] = p.Secret
	}
	next := catalog.Catalog{Providers: []catalog.Provider{}, Models: in.Models}
	for _, p := range in.Providers {
		// Зашифрованное значение клиент прислать не может: оно берётся только из хранилища.
		p.Provider.Secret = old[p.ID+"\n"+strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")]
		switch {
		case p.APIKey != "":
			if g.Box == nil {
				writeError(w, 400, "invalid_request", "ключ нельзя сохранить в панели: не задан UZEL_JWT_SECRET. Укажите имя переменной окружения с ключом")
				return
			}
			sealed, err := g.Box.Seal(p.APIKey)
			if err != nil {
				writeError(w, 500, "internal_error", "не удалось зашифровать ключ")
				return
			}
			p.Provider.Secret = sealed
		case p.ClearKey:
			p.Provider.Secret = ""
		}
		next.Providers = append(next.Providers, p.Provider)
	}
	set, err := g.resolve(next)
	if err != nil {
		writeError(w, 400, "invalid_request", err.Error())
		return
	}
	raw, _ := json.Marshal(next)
	ver, err := g.Store.PutDoc(r.Context(), docCatalog, raw, in.Version)
	if errors.Is(err, store.ErrConflict) {
		writeError(w, 409, "conflict", "перечень успели изменить; обновите страницу и повторите")
		return
	}
	if err != nil {
		g.storageError(w, err)
		return
	}
	g.Models.Set(set)
	g.settings.catalog, g.settings.catalogVer = next, ver
	writeJSON(w, 200, g.catalogView())
}

// adminCheckProvider проверяет связь с поставщиком: запрашивает у него
// список моделей тем же путём, каким шлюз отправляет запросы.
func (g *Gateway) adminCheckProvider(w http.ResponseWriter, r *http.Request) {
	g.settings.mu.Lock()
	c := g.settings.catalog
	g.settings.mu.Unlock()
	var found *catalog.Provider
	for i := range c.Providers {
		if c.Providers[i].ID == r.PathValue("id") {
			found = &c.Providers[i]
		}
	}
	if found == nil {
		writeError(w, 404, "not_found", "поставщик не найден")
		return
	}
	one := catalog.Catalog{Providers: []catalog.Provider{*found}, Models: []catalog.Model{{ID: "probe", Provider: found.ID}}}
	list, err := one.Resolve(g.Box)
	if err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	m := list[0]
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, m.BaseURL+"/models", nil)
	if m.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+m.APIKey)
	}
	start := time.Now()
	resp, err := g.clientFor(m).Do(req)
	ms := time.Since(start).Milliseconds()
	if err != nil {
		// Текст ошибки соединения не содержит ключа: он передаётся только в заголовке.
		writeJSON(w, 200, map[string]any{"ok": false, "latency_ms": ms, "error": "поставщик недоступен: " + rootCause(err)})
		return
	}
	resp.Body.Close()
	out := map[string]any{"ok": resp.StatusCode < 400, "status": resp.StatusCode, "latency_ms": ms}
	switch {
	case resp.StatusCode == 401 || resp.StatusCode == 403:
		out["error"] = "поставщик не принял ключ"
	case resp.StatusCode == 404:
		// Не у всех поставщиков есть список моделей; сам адрес при этом отвечает.
		out["ok"], out["note"] = true, "адрес отвечает, но списка моделей у поставщика нет"
	case resp.StatusCode >= 400:
		out["error"] = fmt.Sprintf("поставщик ответил кодом %d", resp.StatusCode)
	}
	writeJSON(w, 200, out)
}

func rootCause(err error) string {
	for {
		next := errors.Unwrap(err)
		if next == nil {
			return err.Error()
		}
		err = next
	}
}

func (g *Gateway) adminGetResilience(w http.ResponseWriter, _ *http.Request) {
	g.settings.mu.Lock()
	defer g.settings.mu.Unlock()
	writeJSON(w, 200, map[string]any{"version": g.settings.resVer, "settings": tunableOf(g.res())})
}

func (g *Gateway) adminPutResilience(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Version  int     `json:"version"`
		Settings tunable `json:"settings"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		writeError(w, 400, "invalid_json", "некорректное тело запроса")
		return
	}
	if err := in.Settings.validate(); err != nil {
		writeError(w, 400, "invalid_request", err.Error())
		return
	}
	g.settings.mu.Lock()
	defer g.settings.mu.Unlock()
	raw, _ := json.Marshal(in.Settings)
	ver, err := g.Store.PutDoc(r.Context(), docResilience, raw, in.Version)
	if errors.Is(err, store.ErrConflict) || (err == nil && in.Version != g.settings.resVer) {
		writeError(w, 409, "conflict", "параметры успели изменить; обновите страницу и повторите")
		return
	}
	if err != nil {
		g.storageError(w, err)
		return
	}
	g.Configure(in.Settings.apply(g.res()))
	g.settings.resVer = ver
	writeJSON(w, 200, map[string]any{"version": ver, "settings": tunableOf(g.res())})
}
