package eval

import (
	"reflect"
	"strings"
	"testing"

	"github.com/miroslavrov/uzel/internal/rules"
)

func TestBuildIsReproducible(t *testing.T) {
	a, b := Build(7, 5), Build(7, 5)
	if !reflect.DeepEqual(a, b) {
		t.Fatal("набор при одном зерне должен совпадать")
	}
	if reflect.DeepEqual(a, Build(8, 5)) {
		t.Fatal("набор при другом зерне должен отличаться")
	}
	for _, c := range a {
		if strings.Contains(c.Text, "%!") {
			t.Fatalf("шаблон заполнен с ошибкой: %s", c.Text)
		}
		if c.Value != "" && !strings.Contains(c.Text, c.Value) {
			t.Fatalf("%s: значения нет в тексте", c.Kind)
		}
	}
	for _, d := range Documents(7, 20) {
		if strings.Contains(d.Text, "%!") {
			t.Fatalf("шаблон заполнен с ошибкой: %s", d.Text)
		}
	}
}

// Типичные запросы — то, ради чего правила написаны: их пропуск считается ошибкой.
func TestTypicalCases(t *testing.T) {
	cases := Build(1, 20)
	res, err := Rules(cases)
	if err != nil {
		t.Fatal(err)
	}
	if r := res.Typical.Recall(); r < 0.99 {
		t.Errorf("полнота на типичных запросах %.3f", r)
	}
	if res.Typical.FP != 0 {
		t.Errorf("ложные срабатывания на типичных чистых запросах: %d", res.Typical.FP)
	}
	m, err := Masking(cases)
	if err != nil {
		t.Fatal(err)
	}
	if m.Total == 0 || m.Leaked != 0 || m.Restored != m.Masked || m.Masked+m.Local != m.Total {
		t.Errorf("маскирование: %+v", m)
	}
}

// Документы для детектора не должны ловиться правилами: иначе до детектора они не дойдут.
func TestDocumentsPassRules(t *testing.T) {
	e, err := rules.New(Dictionary)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range Documents(1, 20) {
		if f := e.Scan(d.Text); len(f) > 0 {
			t.Errorf("%s: правило %s", d.Kind, f[0].Rule)
		}
	}
}

func TestReport(t *testing.T) {
	check, err := CheckLatency([]int{1}, 5)
	if err != nil {
		t.Fatal(err)
	}
	over, err := Overhead([]int{1}, 5)
	if err != nil {
		t.Fatal(err)
	}
	md := Report{Seed: 1, PerKind: 2, Check: check, Overhead: over}.Markdown()
	if !strings.Contains(md, "## 5.") || strings.Contains(md, "%!") {
		t.Fatalf("отчёт собран с ошибкой:\n%s", md)
	}
}
