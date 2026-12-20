// Package models — реестр подключённых моделей.
package models

import (
	"fmt"
	"sort"
	"sync/atomic"
)

const (
	ZoneLocal    = "local"
	ZoneExternal = "external"
)

// Model — подключённая модель. Цены указаны в рублях за миллион токенов.
type Model struct {
	ID string `json:"id" yaml:"id"`
	// Provider — поставщик модели в перечне, который ведут из панели.
	Provider      string   `json:"provider,omitempty" yaml:"-"`
	Zone          string   `json:"zone" yaml:"zone"`
	BaseURL       string   `json:"base_url" yaml:"base_url"`
	UpstreamModel string   `json:"upstream_model" yaml:"upstream_model"`
	APIKeyEnv     string   `json:"api_key_env,omitempty" yaml:"api_key_env"`
	APIKey        string   `json:"-" yaml:"-"`
	PriceIn       float64  `json:"price_in" yaml:"price_in"`
	PriceOut      float64  `json:"price_out" yaml:"price_out"`
	Fallback      []string `json:"fallback,omitempty" yaml:"fallback"`
	Disabled      bool     `json:"disabled,omitempty" yaml:"disabled"`
}

// Upstream — имя модели у поставщика.
func (m Model) Upstream() string {
	if m.UpstreamModel != "" {
		return m.UpstreamModel
	}
	return m.ID
}

// Cost — стоимость запроса в рублях.
func (m Model) Cost(in, out int) float64 {
	return (float64(in)*m.PriceIn + float64(out)*m.PriceOut) / 1e6
}

// Registry — потокобезопасный набор моделей.
type Registry struct {
	v atomic.Pointer[map[string]Model]
}

// Validate проверяет набор моделей. При localOnly внешние модели отбрасываются:
// в режиме «только локальные модели» их нет в списке вовсе.
func Validate(list []Model, localOnly bool) (map[string]Model, error) {
	out := map[string]Model{}
	for _, m := range list {
		if m.ID == "" {
			return nil, fmt.Errorf("модель без идентификатора")
		}
		if m.Zone != ZoneLocal && m.Zone != ZoneExternal {
			return nil, fmt.Errorf("модель %s: зона должна быть local или external", m.ID)
		}
		if m.BaseURL == "" {
			return nil, fmt.Errorf("модель %s: не задан адрес", m.ID)
		}
		if _, dup := out[m.ID]; dup {
			return nil, fmt.Errorf("модель %s описана дважды", m.ID)
		}
		if localOnly && m.Zone == ZoneExternal {
			continue
		}
		out[m.ID] = m
	}
	for id, m := range out {
		var chain []string
		for _, fb := range m.Fallback {
			t, ok := out[fb]
			if !ok {
				if localOnly {
					continue
				}
				return nil, fmt.Errorf("модель %s: резервная модель %s не найдена", id, fb)
			}
			// Резервная цепочка не может вести из локальной зоны во внешнюю.
			if m.Zone == ZoneLocal && t.Zone == ZoneExternal {
				return nil, fmt.Errorf("модель %s: резервная цепочка ведёт из зоны local в external (%s)", id, fb)
			}
			chain = append(chain, fb)
		}
		m.Fallback = chain
		out[id] = m
	}
	return out, nil
}

// Set заменяет набор моделей.
func (r *Registry) Set(m map[string]Model) { r.v.Store(&m) }

// Get возвращает включённую модель.
func (r *Registry) Get(id string) (Model, bool) {
	p := r.v.Load()
	if p == nil {
		return Model{}, false
	}
	m, ok := (*p)[id]
	if !ok || m.Disabled {
		return Model{}, false
	}
	return m, true
}

// List возвращает все модели по алфавиту.
func (r *Registry) List() []Model {
	p := r.v.Load()
	if p == nil {
		return nil
	}
	out := make([]Model, 0, len(*p))
	for _, m := range *p {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
