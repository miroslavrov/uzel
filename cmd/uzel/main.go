// Команда uzel запускает шлюз.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/miroslavrov/uzel/internal/analytics"
	"github.com/miroslavrov/uzel/internal/auth"
	"github.com/miroslavrov/uzel/internal/catalog"
	"github.com/miroslavrov/uzel/internal/check"
	"github.com/miroslavrov/uzel/internal/config"
	"github.com/miroslavrov/uzel/internal/detect"
	"github.com/miroslavrov/uzel/internal/gateway"
	"github.com/miroslavrov/uzel/internal/journal"
	"github.com/miroslavrov/uzel/internal/limits"
	"github.com/miroslavrov/uzel/internal/models"
	"github.com/miroslavrov/uzel/internal/store"
)

func main() {
	path := flag.String("config", envOr("UZEL_CONFIG", "uzel.yaml"), "файл настроек")
	flag.Parse()
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(*path, log); err != nil {
		log.Error("шлюз остановлен", "err", err)
		os.Exit(1)
	}
}

func envOr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

func run(path string, log *slog.Logger) error {
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	set, err := models.Validate(cfg.Models, cfg.Mode == config.ModeLocalOnly)
	if err != nil {
		return err
	}
	reg := &models.Registry{}
	reg.Set(set)

	var st store.Store
	if cfg.DatabaseURL == "" {
		log.Warn("UZEL_DATABASE_URL не задана: данные хранятся в памяти и пропадут при перезапуске")
		st = store.NewMemory()
	} else {
		pg, err := store.OpenPostgres(ctx, cfg.DatabaseURL)
		if err != nil {
			return err
		}
		st = pg
	}
	defer st.Close()

	ch, err := check.New(cfg.Policy)
	if err != nil {
		return err
	}
	gw := gateway.New(st, ch, reg, cfg.Mode, log)
	if cfg.JWTSecret != "" {
		if gw.Auth, err = auth.NewIssuer([]byte(cfg.JWTSecret)); err != nil {
			return err
		}
		// Из того же секрета выводится ключ шифрования ключей поставщиков.
		gw.Box = catalog.NewBox([]byte(cfg.JWTSecret))
	} else {
		log.Warn("UZEL_JWT_SECRET не задана: ключ подписи токенов случайный, вход в панель сбросится при перезапуске и не работает на нескольких экземплярах")
	}
	if err := gw.EnsureAdmin(ctx, cfg.AdminLogin, cfg.AdminPassword); err != nil {
		return err
	}
	gw.WebDir, gw.MetricsToken = cfg.WebDir, cfg.MetricsToken
	gw.Configure(cfg.Resilience)
	if cfg.EgressURL != "" {
		if err := gw.UseEgress(cfg.EgressURL); err != nil {
			return err
		}
	}
	if cfg.RedisURL != "" {
		rd, err := limits.OpenRedis(ctx, cfg.RedisURL, 3*time.Second, log)
		if err != nil {
			return fmt.Errorf("redis: %w", err)
		}
		defer rd.Close()
		rd.OnError = gw.Metrics.RedisErrors.Inc
		gw.Limiter, gw.Spend = rd, rd
		gw.Cache, gw.Bus = rd, rd
		// Без Redis шлюз работает, но предел запросов считается отдельно в каждом экземпляре.
		gw.AddCheck(gateway.Check{Name: "redis", Ping: rd.Ping})
	} else {
		log.Warn("UZEL_REDIS_URL не задана: счётчики ограничений хранятся в памяти, запускать можно только один экземпляр")
	}

	// Журнал пишется через очередь. Она закрывается после остановки сервера,
	// когда все запросы завершены, и до закрытия хранилища.
	count := func(result string) func(int) {
		return func(n int) { gw.Metrics.Journal.WithLabelValues(result).Add(float64(n)) }
	}
	jr := journal.New(st, cfg.Journal, log, journal.Events{
		Written: count("written"), Lost: count("lost"),
		Direct: func() { count("direct")(1) }, Retry: func() { count("retry")(1) },
	})
	gw.Journal = jr
	gw.Metrics.QueueDepth(jr.Len)
	defer func() {
		flush, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := jr.Close(flush); err != nil {
			log.Error("журнал: очередь не записана до конца", "err", err)
		}
	}()

	if cfg.Detector.Enabled {
		m, ok := reg.Get(cfg.Detector.Model)
		if !ok || m.Zone != models.ZoneLocal {
			return fmt.Errorf("detector.model: нужна подключённая модель локальной зоны, получено %q", cfg.Detector.Model)
		}
		ch.Detector = detect.New(cfg.Detector, func() (models.Model, bool) { return reg.Get(cfg.Detector.Model) }, gw.Client())
	}

	// Действует последняя версия политики из базы; файл задаёт только начальную.
	pol := cfg.Policy
	latest, err := st.LatestPolicy(ctx)
	switch {
	case err == nil:
		pol = latest.Policy
	case errors.Is(err, store.ErrNotFound):
		if pol.Version, err = st.SavePolicy(ctx, pol, "config"); err != nil {
			return err
		}
	default:
		return err
	}
	if err := gw.ApplyPolicy(pol); err != nil {
		return err
	}

	// Поставщики, модели и параметры отказоустойчивости берутся из базы;
	// файл задаёт только начальные значения.
	if cfg.Detector.Enabled {
		gw.DetectorModel = cfg.Detector.Model
	}
	if err := gw.InitSettings(ctx, cfg.Models); err != nil {
		return err
	}

	// Свёртку журнала и оповещения ведёт один экземпляр; остальные ждут своей очереди.
	gw.Analytics = analytics.New(st, log, cfg.Alerts, gw.WebhookClient)
	go gw.Analytics.Run(ctx)
	go gw.SyncPolicy(ctx, 2*time.Second)
	go gw.SyncSettings(ctx, 2*time.Second)
	go gw.CabinetJobs(ctx, 30*time.Second)

	srv := &http.Server{Addr: cfg.Listen, Handler: gw.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		// Остановка в три шага: экземпляр снимает готовность и ждёт, пока
		// балансировщик перестанет слать ему запросы; затем перестаёт принимать
		// соединения и даёт запросам в работе, включая потоковые, завершиться;
		// по истечении срока оставшиеся соединения закрываются.
		res := cfg.Resilience
		log.Info("остановка: готовность снята", "drain_s", res.DrainS, "shutdown_s", res.ShutdownS)
		gw.Drain()
		time.Sleep(time.Duration(res.DrainS) * time.Second)
		shut, cancel := context.WithTimeout(context.Background(), time.Duration(res.ShutdownS)*time.Second)
		defer cancel()
		if err := srv.Shutdown(shut); err != nil {
			log.Warn("остановка: не все запросы успели завершиться, соединения закрыты", "err", err)
			srv.Close()
		}
	}()
	log.Info("шлюз запущен", "listen", cfg.Listen, "mode", cfg.Mode, "models", len(set), "policy", pol.Version,
		"detector", cfg.Detector.Enabled, "egress", cfg.EgressURL != "", "redis", cfg.RedisURL != "")
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-stopped
	log.Info("шлюз остановлен")
	return nil
}
