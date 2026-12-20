package models

import "testing"

func TestValidate(t *testing.T) {
	local := Model{ID: "l", Zone: ZoneLocal, BaseURL: "http://l"}
	ext := Model{ID: "e", Zone: ZoneExternal, BaseURL: "http://e"}

	bad := local
	bad.Fallback = []string{"e"}
	if _, err := Validate([]Model{bad, ext}, false); err == nil {
		t.Error("резервный путь local → external должен отклоняться")
	}

	ok := ext
	ok.Fallback = []string{"l"}
	m, err := Validate([]Model{local, ok}, false)
	if err != nil || len(m) != 2 {
		t.Fatalf("external → local допустим: %v", err)
	}

	m, err = Validate([]Model{local, ok}, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, has := m["e"]; has || len(m) != 1 {
		t.Error("в режиме «только локальные модели» внешних моделей быть не должно")
	}

	if _, err := Validate([]Model{{ID: "x", Zone: "cloud", BaseURL: "http://x"}}, false); err == nil {
		t.Error("неизвестная зона должна отклоняться")
	}
}

func TestCost(t *testing.T) {
	m := Model{PriceIn: 100, PriceOut: 300}
	if got := m.Cost(1000, 2000); got != 0.7 {
		t.Errorf("стоимость: %v", got)
	}
}
