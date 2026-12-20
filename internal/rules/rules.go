// Package rules реализует слой жёстких правил контура проверки: детерминированный
// поиск секретов, российских идентификаторов и слов из словаря организации.
package rules

import (
	"sort"
)

// Class — класс чувствительных данных из раздела 6.1 технического задания.
type Class string

const (
	ClassSecret   Class = "secret"
	ClassPersonal Class = "personal"
	ClassInternal Class = "internal"
	ClassDocument Class = "document"
)

// Finding — одно срабатывание. Само найденное значение в структуру не входит:
// хранятся только границы в исходном тексте.
type Finding struct {
	Class   Class  `json:"class"`
	Rule    string `json:"rule"`
	Start   int    `json:"start"`
	End     int    `json:"end"`
	Decoded bool   `json:"decoded,omitempty"`
}

// Engine — набор правил с подготовленным словарём организации.
type Engine struct {
	dict *dictionary
}

// New собирает движок. Ошибка возвращается, если словарь содержит
// некорректное регулярное выражение или подсеть.
func New(d Dictionary) (*Engine, error) {
	c, err := compileDictionary(d)
	if err != nil {
		return nil, err
	}
	return &Engine{dict: c}, nil
}

// Scan проверяет текст всеми правилами, включая повторную проверку
// фрагментов, закодированных в Base64 и шестнадцатеричной записи.
func (e *Engine) Scan(text string) []Finding {
	out := e.scanPlain(text)
	out = append(out, e.scanDecoded(text)...)
	return normalize(out)
}

func (e *Engine) scanPlain(text string) []Finding {
	var out []Finding
	out = append(out, scanSecrets(text)...)
	out = append(out, scanPersonal(text)...)
	out = append(out, e.dict.scan(text)...)
	return out
}

// normalize сортирует срабатывания и убирает вложенные дубли одного класса.
func normalize(in []Finding) []Finding {
	sort.SliceStable(in, func(i, j int) bool {
		if in[i].Start != in[j].Start {
			return in[i].Start < in[j].Start
		}
		return in[i].End > in[j].End
	})
	var out []Finding
	for _, f := range in {
		dup := false
		for _, o := range out {
			if o.Class == f.Class && f.Start >= o.Start && f.End <= o.End {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, f)
		}
	}
	return out
}
