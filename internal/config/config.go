// Package config читает настройки шлюза из файла YAML и переменных окружения.
package config

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"

	"github.com/miroslavrov/uzel/internal/detect"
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

	DatabaseURL string `yaml:"-"`
	AdminToken  string `yaml:"-"`
	WebDir      string `yaml:"-"`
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
	c.AdminToken = os.Getenv("UZEL_ADMIN_TOKEN")
	if c.AdminToken == "" {
		return nil, fmt.Errorf("не задана переменная UZEL_ADMIN_TOKEN")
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
