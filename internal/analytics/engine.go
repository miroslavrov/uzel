package analytics

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/miroslavrov/uzel/internal/egress"
	"github.com/miroslavrov/uzel/internal/store"
)

// Config — настройки фоновой аналитики и оповещений.
type Config struct {
	// IntervalS — как часто ведущий экземпляр обновляет свёртку и оценивает правила, секунд.
	IntervalS int `yaml:"interval_s"`
	// LookbackH — за сколько последних часов свёртка пересчитывается каждый раз:
	// запись журнала может прийти из очереди с опозданием.
	LookbackH int `yaml:"lookback_h"`
	// WebhookHosts — адреса, на которые разрешено доставлять оповещения:
	// «узел», «узел:порт» или «*.домен». Пустой список отключает веб-хуки.
	WebhookHosts []string `yaml:"webhook_hosts"`
	// WebhookAttempts — сколько раз пробовать доставку, прежде чем признать её неудачной.
	WebhookAttempts int `yaml:"webhook_attempts"`
}

func (c *Config) defaults() {
	if c.IntervalS <= 0 {
		c.IntervalS = 30
	}
	if c.LookbackH <= 0 {
		c.LookbackH = 2
	}
	if c.WebhookAttempts <= 0 {
		c.WebhookAttempts = 6
	}
}

// leadName — имя фоновой работы, которую ведёт один экземпляр.
const leadName = "analytics"

// Engine ведёт почасовую свёртку, оценивает правила оповещений и доставляет
// срабатывания. Работает на всех экземплярах шлюза, но действует только
// ведущий: тот, кто держит блокировку в PostgreSQL.
type Engine struct {
	Store store.Store
	Log   *slog.Logger
	cfg   Config
	allow egress.Proxy
	// Client возвращает клиента для веб-хуков: через компонент исходящих
	// соединений, если он настроен.
	Client func() *http.Client
	// Now и Backoff подменяются в проверках.
	Now     func() time.Time
	Backoff func(attempt int) time.Duration
}

// New создаёт фоновую аналитику.
func New(st store.Store, log *slog.Logger, cfg Config, client func() *http.Client) *Engine {
	cfg.defaults()
	return &Engine{Store: st, Log: log, cfg: cfg, allow: egress.Proxy{Allow: cfg.WebhookHosts}, Client: client, Now: time.Now, Backoff: backoff}
}

// Run пытается стать ведущим и, пока ведёт, выполняет работу раз в интервал.
// Возвращается, когда ctx отменён.
func (e *Engine) Run(ctx context.Context) {
	for ctx.Err() == nil {
		lead, ok, err := e.Store.TryLead(ctx, leadName)
		if err != nil && ctx.Err() == nil {
			e.Log.Warn("аналитика: не удалось проверить ведение", "err", err)
		}
		if ok {
			e.Log.Info("аналитика: экземпляр стал ведущим")
			e.lead(ctx, lead)
			lead.Release()
		}
		if !wait(ctx, 10*time.Second) {
			return
		}
	}
}

func (e *Engine) lead(ctx context.Context, lead store.Lead) {
	for {
		if err := e.Tick(ctx); err != nil && ctx.Err() == nil {
			e.Log.Error("аналитика: проход не выполнен", "err", err)
		}
		if !wait(ctx, time.Duration(e.cfg.IntervalS)*time.Second) {
			return
		}
		if !lead.Alive(ctx) {
			e.Log.Warn("аналитика: ведение потеряно")
			return
		}
	}
}

// Tick выполняет один проход: свёртка, оценка правил, доставка.
// Сбой одного шага не отменяет остальные.
func (e *Engine) Tick(ctx context.Context) error {
	err := e.Rollup(ctx)
	if err2 := e.Evaluate(ctx); err == nil {
		err = err2
	}
	if err2 := e.Deliver(ctx); err == nil {
		err = err2
	}
	return err
}

// Rollup достраивает свёртку до текущего часа и пересчитывает последние часы.
func (e *Engine) Rollup(ctx context.Context) error {
	now := e.Now().UTC()
	through, err := e.Store.RollupThrough(ctx)
	if err != nil {
		return err
	}
	from := through.Add(-time.Duration(e.cfg.LookbackH) * time.Hour)
	if through.IsZero() {
		// Первый запуск: свёртка строится по всему журналу.
		if from, err = e.Store.FirstRequestTime(ctx); err != nil {
			return err
		}
		if from.IsZero() {
			from = now
		}
	}
	if limit := now.Add(-time.Duration(e.cfg.LookbackH) * time.Hour); from.After(limit) {
		from = limit
	}
	hour := now.Truncate(time.Hour)
	if err := e.Store.RefreshRollup(ctx, from.Truncate(time.Hour), hour.Add(time.Hour)); err != nil {
		return err
	}
	return e.Store.SetRollupThrough(ctx, hour)
}

func wait(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
