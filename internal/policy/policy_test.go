package policy

import (
	"testing"

	"github.com/miroslavrov/uzel/internal/rules"
)

func f(c rules.Class, rule string) Finding {
	return Finding{Finding: rules.Finding{Class: c, Rule: rule}}
}

func TestDecideStrictest(t *testing.T) {
	p := Default()
	if d := p.Decide(nil); d.Action != External || d.Reason != "clean" {
		t.Fatalf("чистый запрос: %+v", d)
	}
	d := p.Decide([]Finding{f(rules.ClassPersonal, "inn"), f(rules.ClassSecret, "jwt"), f(rules.ClassPersonal, "inn")})
	if d.Action != Block {
		t.Fatalf("ожидался block, получено %s", d.Action)
	}
	if d.Reason != "personal:inn,secret:jwt" {
		t.Fatalf("причина: %s", d.Reason)
	}
	if d := p.Decide([]Finding{f(rules.ClassInternal, "codename")}); d.Action != Local {
		t.Fatalf("ожидался local, получено %s", d.Action)
	}
}

func TestOnErrorCannotBeLenient(t *testing.T) {
	for _, a := range []Action{External, Mask, "что-то"} {
		p := Default()
		p.OnError = a
		if err := p.Normalize(); err == nil {
			t.Errorf("on_error=%s должно отклоняться", a)
		}
	}
	p := Policy{OnError: External}
	if d := p.OnFailure(); d.Action != Block {
		t.Errorf("сбой проверки при некорректной политике должен давать block, получено %s", d.Action)
	}
}

func TestNormalizeDefaults(t *testing.T) {
	p := Policy{Actions: map[rules.Class]Action{rules.ClassSecret: Mask}}
	if err := p.Normalize(); err != nil {
		t.Fatal(err)
	}
	if p.Actions[rules.ClassSecret] != Mask || p.Actions[rules.ClassPersonal] != Local || p.OnError != Local {
		t.Fatalf("%+v", p)
	}
	bad := Policy{Actions: map[rules.Class]Action{"чужой": Block}}
	if err := bad.Normalize(); err == nil {
		t.Error("неизвестный класс должен отклоняться")
	}
}
