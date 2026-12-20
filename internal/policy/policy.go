// Package policy описывает политику безопасности и правило выбора итогового решения.
package policy

import (
	"fmt"
	"sort"
	"strings"

	"github.com/miroslavrov/uzel/internal/rules"
)

// Action — решение контура проверки по запросу.
type Action string

const (
	External Action = "external" // разрешить внешнюю модель
	Mask     Action = "mask"     // замаскировать и отправить наружу
	Local    Action = "local"    // направить в локальную модель
	Block    Action = "block"    // отклонить
)

var rank = map[Action]int{External: 0, Mask: 1, Local: 2, Block: 3}

// Valid сообщает, известно ли такое решение.
func (a Action) Valid() bool { _, ok := rank[a]; return ok }

// Stricter возвращает более строгое из двух решений.
func Stricter(a, b Action) Action {
	if rank[b] > rank[a] {
		return b
	}
	return a
}

// Policy — версия политики. Хранится в базе целиком, каждая правка создаёт новую версию.
type Policy struct {
	Version    int                    `json:"version" yaml:"-"`
	Actions    map[rules.Class]Action `json:"actions" yaml:"actions"`
	OnError    Action                 `json:"on_error" yaml:"on_error"`
	LocalModel string                 `json:"local_model" yaml:"local_model"`
	Dictionary rules.Dictionary       `json:"dictionary" yaml:"dictionary"`
}

// Default — политика по умолчанию из раздела 6.1 технического задания.
func Default() Policy {
	return Policy{
		Actions: map[rules.Class]Action{
			rules.ClassSecret:   Block,
			rules.ClassPersonal: Local,
			rules.ClassInternal: Local,
			rules.ClassDocument: Local,
		},
		OnError: Local,
	}
}

// Normalize подставляет значения по умолчанию и проверяет политику.
func (p *Policy) Normalize() error {
	def := Default()
	if p.Actions == nil {
		p.Actions = map[rules.Class]Action{}
	}
	for c, a := range def.Actions {
		if _, ok := p.Actions[c]; !ok {
			p.Actions[c] = a
		}
	}
	for c, a := range p.Actions {
		if _, known := def.Actions[c]; !known {
			return fmt.Errorf("неизвестный класс данных %q", c)
		}
		if !a.Valid() {
			return fmt.Errorf("класс %s: неизвестное действие %q", c, a)
		}
	}
	if p.OnError == "" {
		p.OnError = def.OnError
	}
	// Сбой проверки нельзя трактовать как «чисто»: допустимы только строгие действия.
	if p.OnError != Local && p.OnError != Block {
		return fmt.Errorf("on_error: допустимы только local и block, получено %q", p.OnError)
	}
	if _, err := rules.New(p.Dictionary); err != nil {
		return fmt.Errorf("словарь: %w", err)
	}
	return nil
}

// Finding — срабатывание с номером сообщения запроса.
type Finding struct {
	rules.Finding
	Message int `json:"message"`
}

// Decision — итог проверки запроса.
type Decision struct {
	Action   Action
	Reason   string
	Findings []Finding
}

// Decide выбирает самое строгое действие по всем срабатываниям.
func (p *Policy) Decide(findings []Finding) Decision {
	d := Decision{Action: External, Reason: "clean", Findings: findings}
	if len(findings) == 0 {
		return d
	}
	seen := map[string]bool{}
	var reasons []string
	for _, f := range findings {
		a, ok := p.Actions[f.Class]
		if !ok {
			a = Block
		}
		d.Action = Stricter(d.Action, a)
		k := string(f.Class) + ":" + f.Rule
		if !seen[k] {
			seen[k] = true
			reasons = append(reasons, k)
		}
	}
	sort.Strings(reasons)
	if len(reasons) > 6 {
		reasons = append(reasons[:6], "…")
	}
	d.Reason = strings.Join(reasons, ",")
	return d
}

// OnFailure — решение при сбое проверки: отказ в безопасную сторону.
func (p *Policy) OnFailure() Decision {
	a := p.OnError
	if a != Local && a != Block {
		a = Block
	}
	return Decision{Action: a, Reason: "check_error"}
}
