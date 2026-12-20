// Package catalog описывает поставщиков и модели, которые настраивают из панели.
//
// Поставщик — это адрес API, зона и ключ. Модель принадлежит поставщику и
// наследует его зону. У модели есть упорядоченная резервная цепочка: модели
// того же или другого поставщика, к которым шлюз переходит при сбое.
package catalog

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"

	"github.com/miroslavrov/uzel/internal/models"
)

// Provider — поставщик моделей.
type Provider struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Zone    string `json:"zone"`
	BaseURL string `json:"base_url"`
	// APIKeyEnv — имя переменной окружения шлюза с ключом поставщика.
	APIKeyEnv string `json:"api_key_env,omitempty"`
	// Secret — ключ поставщика, введённый в панели, в зашифрованном виде.
	Secret   string `json:"secret,omitempty"`
	Disabled bool   `json:"disabled,omitempty"`
}

// Model — модель поставщика.
type Model struct {
	ID       string `json:"id"`
	Provider string `json:"provider"`
	// UpstreamModel — имя модели у поставщика; пустое значит то же, что ID.
	UpstreamModel string   `json:"upstream_model,omitempty"`
	PriceIn       float64  `json:"price_in"`
	PriceOut      float64  `json:"price_out"`
	Fallback      []string `json:"fallback,omitempty"`
	Disabled      bool     `json:"disabled,omitempty"`
}

// Catalog — перечень поставщиков и моделей.
type Catalog struct {
	Providers []Provider `json:"providers"`
	Models    []Model    `json:"models"`
}

var idPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,95}$`)
var envPattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)

// Validate проверяет перечень целиком и приводит его к нормальному виду.
func (c *Catalog) Validate() error {
	providers := map[string]Provider{}
	for i := range c.Providers {
		p := &c.Providers[i]
		p.ID, p.Name, p.BaseURL, p.APIKeyEnv = strings.TrimSpace(p.ID), strings.TrimSpace(p.Name), strings.TrimRight(strings.TrimSpace(p.BaseURL), "/"), strings.TrimSpace(p.APIKeyEnv)
		if !idPattern.MatchString(p.ID) {
			return fmt.Errorf("поставщик %q: идентификатор — латинские буквы, цифры, точка, дефис, до 96 знаков", p.ID)
		}
		if _, dup := providers[p.ID]; dup {
			return fmt.Errorf("поставщик %s описан дважды", p.ID)
		}
		if p.Name == "" {
			p.Name = p.ID
		}
		if p.Zone != models.ZoneLocal && p.Zone != models.ZoneExternal {
			return fmt.Errorf("поставщик %s: зона должна быть local или external", p.ID)
		}
		u, err := url.Parse(p.BaseURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
			return fmt.Errorf("поставщик %s: адрес должен начинаться с http:// или https:// и не содержать логина и пароля", p.ID)
		}
		if p.APIKeyEnv != "" && !envPattern.MatchString(p.APIKeyEnv) {
			return fmt.Errorf("поставщик %s: имя переменной окружения — заглавные латинские буквы, цифры и подчёркивание", p.ID)
		}
		providers[p.ID] = *p
	}
	zone := map[string]string{}
	for i := range c.Models {
		m := &c.Models[i]
		m.ID, m.UpstreamModel = strings.TrimSpace(m.ID), strings.TrimSpace(m.UpstreamModel)
		if !idPattern.MatchString(m.ID) {
			return fmt.Errorf("модель %q: идентификатор — латинские буквы, цифры, точка, дефис, до 96 знаков", m.ID)
		}
		if _, dup := zone[m.ID]; dup {
			return fmt.Errorf("модель %s описана дважды", m.ID)
		}
		p, ok := providers[m.Provider]
		if !ok {
			return fmt.Errorf("модель %s: поставщик %q не найден", m.ID, m.Provider)
		}
		if m.PriceIn < 0 || m.PriceOut < 0 {
			return fmt.Errorf("модель %s: цена не может быть отрицательной", m.ID)
		}
		zone[m.ID] = p.Zone
	}
	for i := range c.Models {
		m := &c.Models[i]
		seen := map[string]bool{m.ID: true}
		for _, fb := range m.Fallback {
			z, ok := zone[fb]
			if !ok {
				return fmt.Errorf("модель %s: резервная модель %s не найдена", m.ID, fb)
			}
			if seen[fb] {
				return fmt.Errorf("модель %s: резервная модель %s указана повторно или совпадает с самой моделью", m.ID, fb)
			}
			seen[fb] = true
			// Данные, которым место в локальной зоне, не должны уйти наружу из-за сбоя.
			if zone[m.ID] == models.ZoneLocal && z == models.ZoneExternal {
				return fmt.Errorf("модель %s локальная: её резервная цепочка не может вести во внешнюю модель %s", m.ID, fb)
			}
		}
		if len(m.Fallback) > 8 {
			return fmt.Errorf("модель %s: в резервной цепочке больше 8 моделей", m.ID)
		}
	}
	return nil
}

// Resolve превращает перечень в набор моделей для шлюза: подставляет адрес,
// зону и ключ поставщика. Модель отключённого поставщика отключена.
func (c Catalog) Resolve(box *Box) ([]models.Model, error) {
	providers := map[string]Provider{}
	keys := map[string]string{}
	for _, p := range c.Providers {
		providers[p.ID] = p
		switch {
		case p.Secret != "":
			k, err := box.Open(p.Secret)
			if err != nil {
				return nil, fmt.Errorf("поставщик %s: ключ не расшифрован: %w", p.ID, err)
			}
			keys[p.ID] = k
		case p.APIKeyEnv != "":
			keys[p.ID] = os.Getenv(p.APIKeyEnv)
		}
	}
	out := make([]models.Model, 0, len(c.Models))
	for _, m := range c.Models {
		p := providers[m.Provider]
		out = append(out, models.Model{
			ID: m.ID, Provider: p.ID, Zone: p.Zone, BaseURL: p.BaseURL, UpstreamModel: m.UpstreamModel,
			APIKeyEnv: p.APIKeyEnv, APIKey: keys[p.ID], PriceIn: m.PriceIn, PriceOut: m.PriceOut,
			Fallback: append([]string(nil), m.Fallback...), Disabled: m.Disabled || p.Disabled,
		})
	}
	return out, nil
}

// FromModels строит перечень из моделей файла настроек: модели с одним
// адресом, зоной и ключом объединяются в одного поставщика.
func FromModels(list []models.Model) Catalog {
	c := Catalog{Providers: []Provider{}, Models: []Model{}}
	byKey := map[string]string{}
	used := map[string]bool{}
	for _, m := range list {
		key := m.Zone + "|" + m.BaseURL + "|" + m.APIKeyEnv
		id, ok := byKey[key]
		if !ok {
			id = providerID(m.BaseURL)
			for base, n := id, 2; used[id]; n++ {
				id = fmt.Sprintf("%s-%d", base, n)
			}
			used[id], byKey[key] = true, id
			c.Providers = append(c.Providers, Provider{ID: id, Name: id, Zone: m.Zone, BaseURL: m.BaseURL, APIKeyEnv: m.APIKeyEnv})
		}
		c.Models = append(c.Models, Model{
			ID: m.ID, Provider: id, UpstreamModel: m.UpstreamModel, PriceIn: m.PriceIn, PriceOut: m.PriceOut,
			Fallback: append([]string(nil), m.Fallback...), Disabled: m.Disabled,
		})
	}
	return c
}

func providerID(base string) string {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" {
		return "provider"
	}
	return u.Hostname()
}

// Box шифрует ключи поставщиков перед записью в базу (AES-256-GCM).
type Box struct{ aead cipher.AEAD }

// NewBox выводит ключ шифрования из главного секрета установки.
func NewBox(master []byte) *Box {
	mac := hmac.New(sha256.New, master)
	mac.Write([]byte("uzel/provider-keys/v1"))
	block, err := aes.NewCipher(mac.Sum(nil))
	if err != nil {
		panic(err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		panic(err)
	}
	return &Box{aead: aead}
}

// Seal шифрует значение.
func (b *Box) Seal(plain string) (string, error) {
	if b == nil {
		return "", errors.New("шифрование ключей не настроено")
	}
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return "v1:" + base64.RawStdEncoding.EncodeToString(b.aead.Seal(nonce, nonce, []byte(plain), nil)), nil
}

// Open расшифровывает значение.
func (b *Box) Open(sealed string) (string, error) {
	if b == nil {
		return "", errors.New("шифрование ключей не настроено")
	}
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(sealed, "v1:"))
	if err != nil || !strings.HasPrefix(sealed, "v1:") || len(raw) < b.aead.NonceSize() {
		return "", errors.New("повреждённое значение")
	}
	n := b.aead.NonceSize()
	plain, err := b.aead.Open(nil, raw[:n], raw[n:], nil)
	if err != nil {
		return "", errors.New("ключ шифрования не подходит")
	}
	return string(plain), nil
}
