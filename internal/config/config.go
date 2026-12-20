// Package config читает настройки шлюза из файла YAML и переменных окружения.
package config

import (
	"fmt"
	"github.com/miroslavrov/uzel/internal/analytics"
	"os"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/miroslavrov/uzel/internal/auth"
	"github.com/miroslavrov/uzel/internal/detect"
	"github.com/miroslavrov/uzel/internal/gateway"
	"github.com/miroslavrov/uzel/internal/journal"
	"github.com/miroslavrov/uzel/internal/models"
	"github.com/miroslavrov/uzel/internal/policy"
)

const (
	ModeHybrid    = "hybrid"
	ModeLocalOnly = "local_only"
)

// Config — настройки шлюза.
type Config struct {
	Listen string         `yaml:"listen"`
	Mode   string         `yaml:"mode"`
	Models []models.Model `yaml:"models"`
	// Policy — начальная политика. Применяется, пока в базе нет ни одной версии.
	Policy policy.Policy `yaml:"policy"`
	// Detector — детектор внутренних документов на локальной модели.
	Detector detect.Config `yaml:"detector"`
	// EgressURL — адрес компонента исходящих соединений. Если задан,
	// внешние модели вызываются только через него.
	EgressURL string `yaml:"egress_url"`
	// Resilience — поведение при сбоях моделей и при остановке.
	Resilience gateway.Resilience `yaml:"resilience"`
	// Journal — очередь записи журнала.
	Journal journal.Config `yaml:"journal"`
	// Alerts — фоновая аналитика и оповещения.
	Alerts analytics.Config `yaml:"alerts"`

	DatabaseURL string `yaml:"-"`
	// AdminLogin и AdminPassword — учётная запись первого администратора.
	// Создаётся при запуске, только если учётных записей ещё нет.
	AdminLogin    string `yaml:"-"`
	AdminPassword string `yaml:"-"`
	// JWTSecret — ключ подписи токенов панели, общий для всех экземпляров.
	JWTSecret string `yaml:"-"`
	WebDir    string `yaml:"-"`
	// RedisURL — адрес Redis с общими счётчиками ограничений. Нужен, когда
	// экземпляров шлюза несколько; без него счётчики живут в памяти процесса.
	RedisURL string `yaml:"-"`
	// MetricsToken — токен для чтения показателей; без него /metrics отключён.
	MetricsToken string `yaml:"-"`
}

// Load читает файл настроек и переменные окружения.
func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c Config
	if err := yaml.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if v := os.Getenv("UZEL_LISTEN"); v != "" {
		c.Listen = v
	}
	if c.Listen == "" {
		c.Listen = ":8080"
	}
	if v := os.Getenv("UZEL_MODE"); v != "" {
		c.Mode = v
	}
	if c.Mode == "" {
		c.Mode = ModeHybrid
	}
	if c.Mode != ModeHybrid && c.Mode != ModeLocalOnly {
		return nil, fmt.Errorf("mode: допустимы %s и %s", ModeHybrid, ModeLocalOnly)
	}
	if v := os.Getenv("UZEL_EGRESS_URL"); v != "" {
		c.EgressURL = v
	}
	c.DatabaseURL = os.Getenv("UZEL_DATABASE_URL")
	c.WebDir = os.Getenv("UZEL_WEB_DIR")
	c.RedisURL = os.Getenv("UZEL_REDIS_URL")
	c.MetricsToken = os.Getenv("UZEL_METRICS_TOKEN")
	c.Resilience.Defaults()
	c.AdminLogin = strings.ToLower(strings.TrimSpace(os.Getenv("UZEL_ADMIN_LOGIN")))
	if c.AdminLogin == "" {
		c.AdminLogin = "admin"
	}
	c.AdminPassword = os.Getenv("UZEL_ADMIN_PASSWORD")
	c.JWTSecret = os.Getenv("UZEL_JWT_SECRET")
	if c.JWTSecret != "" && len(c.JWTSecret) < auth.MinSecret {
		return nil, fmt.Errorf("UZEL_JWT_SECRET: нужно не меньше %d знаков", auth.MinSecret)
	}
	for i := range c.Models {
		if env := c.Models[i].APIKeyEnv; env != "" {
			c.Models[i].APIKey = os.Getenv(env)
		}
	}
	if err := c.Policy.Normalize(); err != nil {
		return nil, fmt.Errorf("policy: %w", err)
	}
	return &c, nil
}
