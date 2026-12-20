package catalog

import (
	"strings"
	"testing"

	"github.com/miroslavrov/uzel/internal/models"
)

func base() Catalog {
	return Catalog{
		Providers: []Provider{
			{ID: "ollama", Zone: "local", BaseURL: "http://ollama:11434/v1/"},
			{ID: "openai", Zone: "external", BaseURL: "https://api.openai.com/v1", APIKeyEnv: "OPENAI_API_KEY"},
			{ID: "anthropic", Zone: "external", BaseURL: "https://api.anthropic.com/v1"},
		},
		Models: []Model{
			{ID: "qwen", Provider: "ollama", UpstreamModel: "qwen2.5:3b"},
			{ID: "llama", Provider: "ollama", Fallback: []string{"qwen"}},
			{ID: "gpt-4o", Provider: "openai", PriceIn: 250, PriceOut: 1000, Fallback: []string{"gpt-4o-mini", "claude", "qwen"}},
			{ID: "gpt-4o-mini", Provider: "openai"},
			{ID: "claude", Provider: "anthropic"},
		},
	}
}

func TestValidate(t *testing.T) {
	c := base()
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	if c.Providers[0].BaseURL != "http://ollama:11434/v1" || c.Providers[0].Name != "ollama" {
		t.Fatalf("%+v", c.Providers[0])
	}
	bad := map[string]func(*Catalog){
		"из зоны local в external":        func(c *Catalog) { c.Models[0].Fallback = []string{"gpt-4o"} },
		"неизвестная резервная модель":    func(c *Catalog) { c.Models[2].Fallback = []string{"нет"} },
		"модель в своей цепочке":          func(c *Catalog) { c.Models[2].Fallback = []string{"gpt-4o"} },
		"повтор в цепочке":                func(c *Catalog) { c.Models[2].Fallback = []string{"claude", "claude"} },
		"неизвестный поставщик":           func(c *Catalog) { c.Models[4].Provider = "нет" },
		"повтор модели":                   func(c *Catalog) { c.Models[4].ID = "qwen" },
		"повтор поставщика":               func(c *Catalog) { c.Providers[2].ID = "openai" },
		"зона":                            func(c *Catalog) { c.Providers[2].Zone = "dmz" },
		"адрес без схемы":                 func(c *Catalog) { c.Providers[2].BaseURL = "api.anthropic.com" },
		"адрес с паролем":                 func(c *Catalog) { c.Providers[2].BaseURL = "https://u:p@api.anthropic.com" },
		"имя переменной":                  func(c *Catalog) { c.Providers[2].APIKeyEnv = "key; rm" },
		"отрицательная цена":              func(c *Catalog) { c.Models[2].PriceIn = -1 },
		"идентификатор модели":            func(c *Catalog) { c.Models[2].ID = "gpt 4o" },
		"пустой идентификатор поставщика": func(c *Catalog) { c.Providers[0].ID = "" },
	}
	for name, mut := range bad {
		c := base()
		mut(&c)
		if err := c.Validate(); err == nil {
			t.Errorf("%s: перечень принят", name)
		}
	}
}

func TestResolve(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-from-env")
	box := NewBox([]byte("главный секрет установки, 32 байта и больше"))
	c := base()
	sealed, err := box.Seal("sk-ant-from-panel")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sealed, "sk-ant") {
		t.Fatal("ключ записан открыто")
	}
	c.Providers[2].Secret = sealed
	c.Providers[1].Disabled = true
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	list, err := c.Resolve(box)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]models.Model{}
	for _, m := range list {
		by[m.ID] = m
	}
	if m := by["gpt-4o"]; m.APIKey != "sk-from-env" || m.Zone != "external" || m.BaseURL != "https://api.openai.com/v1" || !m.Disabled || m.Provider != "openai" {
		t.Fatalf("%+v", m)
	}
	if m := by["claude"]; m.APIKey != "sk-ant-from-panel" || m.Disabled {
		t.Fatalf("%+v", m)
	}
	if m := by["qwen"]; m.Zone != "local" || m.Upstream() != "qwen2.5:3b" {
		t.Fatalf("%+v", m)
	}
	if _, err := models.Validate(list, false); err != nil {
		t.Fatal(err)
	}

	// Другой главный секрет ключ не расшифрует, и это ошибка, а не пустой ключ.
	if _, err := c.Resolve(NewBox([]byte("другой секрет установки, тоже длинный"))); err == nil {
		t.Fatal("ключ расшифрован чужим секретом")
	}
	a, _ := box.Seal("x")
	b, _ := box.Seal("x")
	if a == b {
		t.Fatal("одинаковые шифротексты")
	}
}

func TestFromModels(t *testing.T) {
	c := FromModels([]models.Model{
		{ID: "a", Zone: "local", BaseURL: "http://local:9000/v1"},
		{ID: "b", Zone: "local", BaseURL: "http://local:9000/v1", Fallback: []string{"a"}},
		{ID: "c", Zone: "external", BaseURL: "https://api.example.com/v1", APIKeyEnv: "K1", PriceIn: 10},
		{ID: "d", Zone: "external", BaseURL: "https://api.example.com/v1", APIKeyEnv: "K2"},
	})
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	if len(c.Providers) != 3 || c.Providers[0].ID != "local" || c.Providers[2].ID != "api.example.com-2" {
		t.Fatalf("%+v", c.Providers)
	}
	if c.Models[1].Provider != "local" || c.Models[1].Fallback[0] != "a" || c.Models[2].PriceIn != 10 {
		t.Fatalf("%+v", c.Models)
	}
}
