// Package mask заменяет найденные значения метками перед отправкой во внешнюю
// модель и возвращает их на место в ответе. Соответствие «метка — значение»
// живёт только в памяти на время одного запроса.
package mask

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/miroslavrov/uzel/internal/rules"
)

var labels = map[string]string{
	"inn": "ИНН", "snils": "СНИЛС", "card": "КАРТА", "passport": "ПАСПОРТ", "phone": "ТЕЛЕФОН", "account": "СЧЁТ",
	"internal_domain": "ДОМЕН", "internal_repo": "РЕПОЗИТОРИЙ", "internal_address": "АДРЕС",
	"codename": "НАЗВАНИЕ", "custom_regex": "ДАННЫЕ",
}

func label(f rules.Finding) string {
	if l, ok := labels[f.Rule]; ok {
		return l
	}
	if f.Class == rules.ClassSecret {
		return "СЕКРЕТ"
	}
	return "ДАННЫЕ"
}

var tokenRe = regexp.MustCompile(`\[\[[А-ЯЁ]+_\d+\]\]`)

// maxToken — наибольшая длина метки в байтах; нужна при разборе потока.
const maxToken = 64

// Masker хранит соответствие меток и значений одного запроса.
type Masker struct {
	engine  *rules.Engine
	want    func(rules.Class) bool
	byValue map[string]string
	byToken map[string]string
	counts  map[string]int
}

// New создаёт маскировщик. want сообщает, значения каких классов заменять.
func New(e *rules.Engine, want func(rules.Class) bool) *Masker {
	return &Masker{engine: e, want: want, byValue: map[string]string{}, byToken: map[string]string{}, counts: map[string]int{}}
}

// Count — число разных замаскированных значений.
func (m *Masker) Count() int { return len(m.byToken) }

// Text заменяет в тексте найденные значения метками. Одинаковые значения
// получают одну и ту же метку во всём запросе. Чтобы значение, найденное в
// позднем сообщении, было заменено и в ранних, запрос обходят дважды.
func (m *Masker) Text(text string) string {
	type span struct {
		start, end int
		label      string
	}
	var spans []span
	for _, f := range m.engine.Scan(text) {
		if m.want(f.Class) && f.Start >= 0 && f.End <= len(text) && f.Start < f.End {
			spans = append(spans, span{f.Start, f.End, label(f)})
		}
	}
	if len(spans) == 0 {
		return m.known(text)
	}
	sort.SliceStable(spans, func(i, j int) bool { return spans[i].start < spans[j].start })
	// Пересекающиеся срабатывания объединяются в один участок.
	merged := spans[:1]
	for _, s := range spans[1:] {
		last := &merged[len(merged)-1]
		if s.start < last.end {
			if s.end > last.end {
				last.end = s.end
			}
			continue
		}
		merged = append(merged, s)
	}
	var b strings.Builder
	pos := 0
	for _, s := range merged {
		b.WriteString(text[pos:s.start])
		b.WriteString(m.token(text[s.start:s.end], s.label))
		pos = s.end
	}
	b.WriteString(text[pos:])
	return m.known(b.String())
}

// known заменяет уже известные значения там, где правило само не сработало:
// например, номер, который найден рядом со словом «ИНН», а ниже повторён без него.
func (m *Masker) known(text string) string {
	if len(m.byValue) == 0 {
		return text
	}
	values := make([]string, 0, len(m.byValue))
	for v := range m.byValue {
		values = append(values, v)
	}
	sort.Slice(values, func(i, j int) bool { return len(values[i]) > len(values[j]) })
	for _, v := range values {
		if strings.Contains(text, v) {
			text = strings.ReplaceAll(text, v, m.byValue[v])
		}
	}
	return text
}

func (m *Masker) token(value, label string) string {
	if t, ok := m.byValue[value]; ok {
		return t
	}
	m.counts[label]++
	t := fmt.Sprintf("[[%s_%d]]", label, m.counts[label])
	m.byValue[value], m.byToken[t] = t, value
	return t
}

// Restore возвращает значения на место меток.
func (m *Masker) Restore(s string) string {
	if !strings.Contains(s, "[[") {
		return s
	}
	return tokenRe.ReplaceAllStringFunc(s, func(t string) string {
		if v, ok := m.byToken[t]; ok {
			return v
		}
		return t
	})
}

// RestoreEscaped делает то же для фрагмента строки JSON: значение
// экранируется, чтобы аргументы вызова инструмента остались корректными.
func (m *Masker) RestoreEscaped(s string) string {
	if !strings.Contains(s, "[[") {
		return s
	}
	return tokenRe.ReplaceAllStringFunc(s, func(t string) string {
		v, ok := m.byToken[t]
		if !ok {
			return t
		}
		b, _ := json.Marshal(v)
		return string(b[1 : len(b)-1])
	})
}

// RestoreValue возвращает значения во всех строках разобранного ответа.
// Аргументы вызовов инструментов — это JSON внутри строки, они разбираются отдельно.
func (m *Masker) RestoreValue(v any) any {
	switch x := v.(type) {
	case string:
		return m.Restore(x)
	case []any:
		for i, e := range x {
			x[i] = m.RestoreValue(e)
		}
	case map[string]any:
		for k, e := range x {
			if s, ok := e.(string); ok && k == "arguments" {
				x[k] = m.restoreArguments(s)
				continue
			}
			x[k] = m.RestoreValue(e)
		}
	}
	return v
}

func (m *Masker) restoreArguments(s string) string {
	var parsed any
	if json.Unmarshal([]byte(s), &parsed) != nil {
		return m.RestoreEscaped(s)
	}
	b, err := json.Marshal(m.RestoreValue(parsed))
	if err != nil {
		return m.RestoreEscaped(s)
	}
	return string(b)
}

// Stream возвращает значения в тексте, который приходит частями: метка может
// быть разорвана между частями, поэтому незавершённый хвост придерживается.
type Stream struct {
	m       *Masker
	escaped bool
	held    string
}

// NewStream создаёт разборщик потока. escaped включает экранирование для JSON.
func (m *Masker) NewStream(escaped bool) *Stream { return &Stream{m: m, escaped: escaped} }

// Feed принимает очередную часть и возвращает текст, который уже можно отдать.
func (s *Stream) Feed(part string) string {
	text := s.held + part
	s.held = ""
	cut := len(text)
	if i := strings.LastIndex(text, "[["); i >= 0 && !strings.Contains(text[i:], "]]") && len(text)-i <= maxToken {
		cut = i
	} else if strings.HasSuffix(text, "[") {
		cut = len(text) - 1
	}
	text, s.held = text[:cut], text[cut:]
	return s.restore(text)
}

// Flush отдаёт придержанный хвост в конце потока.
func (s *Stream) Flush() string {
	text := s.held
	s.held = ""
	return s.restore(text)
}

func (s *Stream) restore(text string) string {
	if s.escaped {
		return s.m.RestoreEscaped(text)
	}
	return s.m.Restore(text)
}
