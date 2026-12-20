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

	"github.com/miroslavrov/uzel/internal/check"
	"github.com/miroslavrov/uzel/internal/config"
	"github.com/miroslavrov/uzel/internal/detect"
	"github.com/miroslavrov/uzel/internal/gateway"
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
	gw := gateway.New(st, ch, reg, cfg.AdminToken, cfg.Mode, log)
	gw.WebDir = cfg.WebDir
	if cfg.EgressURL != "" {
		if err := gw.UseEgress(cfg.EgressURL); err != nil {
			return err
		}
	}
	if cfg.Detector.Enabled {
		m, ok := reg.Get(cfg.Detector.Model)
		if !ok || m.Zone != models.ZoneLocal {
			return fmt.Errorf("detector.model: нужна подключённая модель локальной зоны, получено %q", cfg.Detector.Model)
		}
		ch.Detector = detect.New(cfg.Detector, func() (models.Model, bool) { return reg.Get(cfg.Detector.Model) }, gw.Client)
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

	srv := &http.Server{Addr: cfg.Listen, Handler: gw.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		shut, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		srv.Shutdown(shut)
	}()
	log.Info("шлюз запущен", "listen", cfg.Listen, "mode", cfg.Mode, "models", len(set), "policy", pol.Version, "detector", cfg.Detector.Enabled, "egress", cfg.EgressURL != "")
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
