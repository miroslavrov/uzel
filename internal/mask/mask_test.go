package mask

import (
	"strings"
	"testing"

	"github.com/miroslavrov/uzel/internal/rules"
)

func newMasker(t *testing.T) (*Masker, *rules.Engine) {
	e, err := rules.New(rules.Dictionary{Codenames: []string{"Гранит"}})
	if err != nil {
		t.Fatal(err)
	}
	return New(e, func(c rules.Class) bool { return c != rules.ClassSecret }), e
}

func TestMaskAndRestore(t *testing.T) {
	m, e := newMasker(t)
	src := "Клиент с ИНН 7707083893 по проекту Гранит, телефон +7 912 345-67-89. Повтор: 7707083893."
	masked := m.Text(src)
	for _, leak := range []string{"7707083893", "Гранит", "345-67-89"} {
		if strings.Contains(masked, leak) {
			t.Errorf("значение %q осталось в тексте: %s", leak, masked)
		}
	}
	if strings.Count(masked, "[[ИНН_1]]") != 2 {
		t.Errorf("одинаковые значения должны получить одну метку: %s", masked)
	}
	if fs := e.Scan(masked); len(fs) != 0 {
		t.Errorf("в замаскированном тексте остались срабатывания: %+v в %s", fs, masked)
	}
	if got := m.Restore("Ответ про [[ИНН_1]] и [[НАЗВАНИЕ_1]], а [[ИНН_9]] неизвестна"); got != "Ответ про 7707083893 и Гранит, а [[ИНН_9]] неизвестна" {
		t.Errorf("восстановление: %s", got)
	}
	if m.Restore(masked) != src {
		t.Errorf("текст не восстановился: %s", m.Restore(masked))
	}
	if m.Count() != 3 {
		t.Errorf("значений: %d", m.Count())
	}
}

func TestSkipsUnwantedClass(t *testing.T) {
	m, _ := newMasker(t)
	src := "token: ghp_0123456789abcdefghijklmnopqrstuvwxyzAB"
	if m.Text(src) != src {
		t.Error("секреты маскировать не просили")
	}
}

func TestStreamSplitToken(t *testing.T) {
	m, _ := newMasker(t)
	m.Text("ИНН 7707083893")
	for _, parts := range [][]string{
		{"ИНН: [[ИН", "Н_1]] готово"},
		{"ИНН: [", "[ИНН_1", "]", "] готово"},
		{"ИНН: [[ИНН_1]] готово"},
		{"ИНН: ", "[[ИНН_1]]", " готово"},
	} {
		s := m.NewStream(false)
		var out strings.Builder
		for _, p := range parts {
			out.WriteString(s.Feed(p))
		}
		out.WriteString(s.Flush())
		if out.String() != "ИНН: 7707083893 готово" {
			t.Errorf("%q → %q", parts, out.String())
		}
	}
	// Обычные квадратные скобки не задерживаются навсегда.
	s := m.NewStream(false)
	got := s.Feed("массив a[") + s.Feed("0] и [[1,2],[3]]") + s.Flush()
	if got != "массив a[0] и [[1,2],[3]]" {
		t.Errorf("скобки: %q", got)
	}
}

func TestRestoreArguments(t *testing.T) {
	e, _ := rules.New(rules.Dictionary{Regexes: []string{`путь "[^"]+"`}})
	m := New(e, func(rules.Class) bool { return true })
	masked := m.Text(`открой путь "C:\dir"`)
	if strings.Contains(masked, "dir") {
		t.Fatalf("не замаскировано: %s", masked)
	}
	resp := map[string]any{"function": map[string]any{"arguments": `{"q":"[[ДАННЫЕ_1]]"}`}}
	m.RestoreValue(resp)
	if got := resp["function"].(map[string]any)["arguments"]; got != `{"q":"путь \"C:\\dir\""}` {
		t.Errorf("аргументы: %s", got)
	}
	if got := m.NewStream(true).Feed(`{"q":"[[ДАННЫЕ_1]]"}`); got != `{"q":"путь \"C:\\dir\""}` {
		t.Errorf("поток аргументов: %s", got)
	}
}
