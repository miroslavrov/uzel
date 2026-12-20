package gateway

import (
	"context"
	"errors"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"runtime/debug"
	"time"

	"github.com/miroslavrov/uzel/internal/breaker"
)

// Resilience — настройки поведения при сбоях моделей.
type Resilience struct {
	// Retries — сколько раз повторить обращение к той же модели после сбоя,
	// прежде чем перейти к резервной. Повтор возможен, только пока клиенту
	// ничего не отправлено.
	Retries int `yaml:"retries"`
	// BackoffMS — пауза перед первым повтором; перед каждым следующим удваивается.
	BackoffMS int `yaml:"backoff_ms"`
	// BreakerFailures — сбоев подряд до размыкания предохранителя модели.
	BreakerFailures int `yaml:"breaker_failures"`
	// BreakerOpenS — через сколько секунд разомкнутый предохранитель пропустит пробный запрос.
	BreakerOpenS int `yaml:"breaker_open_s"`
	// ConnectTimeoutMS — предел на установку соединения с моделью.
	ConnectTimeoutMS int `yaml:"connect_timeout_ms"`
	// HeaderTimeoutS — предел ожидания начала ответа модели.
	HeaderTimeoutS int `yaml:"header_timeout_s"`
	// StreamIdleS — предел молчания модели посреди потокового ответа.
	StreamIdleS int `yaml:"stream_idle_s"`
	// DrainS — пауза между снятием готовности и остановкой приёма соединений:
	// за это время балансировщик перестаёт направлять запросы на экземпляр.
	DrainS int `yaml:"drain_s"`
	// ShutdownS — сколько секунд при остановке ждать завершения запросов в работе.
	ShutdownS int `yaml:"shutdown_s"`
}

// Defaults подставляет значения по умолчанию вместо незаданных.
func (c *Resilience) Defaults() {
	def := func(v *int, d int) {
		if *v <= 0 {
			*v = d
		}
	}
	if c.Retries < 0 {
		c.Retries = 0
	}
	def(&c.BackoffMS, 200)
	def(&c.BreakerFailures, 5)
	def(&c.BreakerOpenS, 30)
	def(&c.ConnectTimeoutMS, 5000)
	def(&c.HeaderTimeoutS, 300)
	def(&c.StreamIdleS, 120)
	def(&c.ShutdownS, 60)
	if c.DrainS < 0 {
		c.DrainS = 0
	}
}

// runtime — настройки и соединения, которые заменяются целиком при смене
// параметров отказоустойчивости. Запрос берёт один снимок и работает с ним.
type runtime struct {
	res    Resilience
	client *http.Client
	egress *http.Client
}

// Configure применяет настройки отказоустойчивости. Безопасна во время
// работы: запросы в обработке доживают со старыми соединениями.
func (g *Gateway) Configure(c Resilience) {
	c.Defaults()
	rt := &runtime{res: c, client: &http.Client{Transport: transport(c, nil)}}
	if g.egressURL != nil {
		rt.egress = &http.Client{Transport: transport(c, g.egressURL)}
	}
	old := g.rt.Swap(rt)
	cfg := breaker.Config{Failures: c.BreakerFailures, OpenFor: time.Duration(c.BreakerOpenS) * time.Second}
	if g.Breakers == nil {
		g.Breakers = breaker.NewSet(cfg, func(model string, s breaker.State) {
			g.Metrics.Breaker.WithLabelValues(model).Set(float64(s))
			g.Log.Warn("предохранитель модели сменил состояние", "model", model, "state", s.String())
		})
	} else {
		g.Breakers.Configure(cfg)
	}
	if old != nil {
		old.client.CloseIdleConnections()
		if old.egress != nil {
			old.egress.CloseIdleConnections()
		}
	}
}

// res возвращает действующие настройки отказоустойчивости.
func (g *Gateway) res() Resilience { return g.rt.Load().res }

// Client возвращает клиент для прямых обращений к моделям.
func (g *Gateway) Client() *http.Client { return g.rt.Load().client }

func transport(c Resilience, proxy *url.URL) *http.Transport {
	t := &http.Transport{
		DialContext:           (&net.Dialer{Timeout: time.Duration(c.ConnectTimeoutMS) * time.Millisecond, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		MaxIdleConnsPerHost:   64,
		ResponseHeaderTimeout: time.Duration(c.HeaderTimeoutS) * time.Second,
		IdleConnTimeout:       90 * time.Second,
	}
	if proxy != nil {
		t.Proxy = http.ProxyURL(proxy)
	}
	return t
}

// backoff возвращает паузу перед повтором с номером attempt (с единицы).
// Случайная составляющая не даёт экземплярам шлюза повторять запросы одновременно.
func (g *Gateway) backoff(attempt int) time.Duration {
	d := time.Duration(g.res().BackoffMS) * time.Millisecond << (attempt - 1)
	if d > 5*time.Second {
		d = 5 * time.Second
	}
	return d/2 + rand.N(d/2+1)
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Check — проверка готовности одной зависимости шлюза.
type Check struct {
	Name string
	// Critical: без этой зависимости экземпляр не может обслуживать запросы.
	// Сбой некритичной зависимости отражается в ответе, но готовность не снимает.
	Critical bool
	Ping     func(ctx context.Context) error
}

// AddCheck добавляет проверку готовности.
func (g *Gateway) AddCheck(c Check) { g.checks = append(g.checks, c) }

// Drain снимает готовность: балансировщик перестаёт направлять запросы
// на экземпляр, а уже принятые продолжают выполняться.
func (g *Gateway) Drain() { g.draining.Store(true) }

func (g *Gateway) handleReady(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	status, state := 200, "ready"
	checks := map[string]string{}
	for _, c := range g.checks {
		if err := c.Ping(ctx); err != nil {
			checks[c.Name] = "недоступно"
			if c.Critical {
				status, state = 503, "not_ready"
			} else if status == 200 {
				state = "degraded"
			}
			continue
		}
		checks[c.Name] = "ok"
	}
	if g.draining.Load() {
		status, state = 503, "draining"
	}
	writeJSON(w, status, map[string]any{"status": state, "checks": checks})
}

// tracked запоминает, начат ли ответ клиенту.
type tracked struct {
	http.ResponseWriter
	wrote bool
}

func (t *tracked) WriteHeader(code int) {
	t.wrote = true
	t.ResponseWriter.WriteHeader(code)
}

func (t *tracked) Write(b []byte) (int, error) {
	t.wrote = true
	return t.ResponseWriter.Write(b)
}

func (t *tracked) Flush() {
	if f, ok := t.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (t *tracked) Unwrap() http.ResponseWriter { return t.ResponseWriter }

// protect перехватывает аварию обработчика: один сбойный запрос
// не должен ронять процесс и оставлять клиента без ответа.
func (g *Gateway) protect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t := &tracked{ResponseWriter: w}
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if err, ok := v.(error); ok && errors.Is(err, http.ErrAbortHandler) {
				panic(v)
			}
			g.Metrics.Panics.Inc()
			g.Log.Error("авария обработчика", "panic", v, "path", r.URL.Path, "stack", string(debug.Stack()))
			if !t.wrote {
				writeError(t, 500, "internal_error", "внутренняя ошибка шлюза")
			}
		}()
		next.ServeHTTP(t, r)
	})
}
