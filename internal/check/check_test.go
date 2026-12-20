package check

import (
	"context"
	"testing"

	"github.com/miroslavrov/uzel/internal/chat"
	"github.com/miroslavrov/uzel/internal/policy"
)

func TestCheck(t *testing.T) {
	c, err := New(policy.Default())
	if err != nil {
		t.Fatal(err)
	}
	clean := []chat.Message{{Index: 0, Text: "напиши сортировку пузырьком"}}
	if r := c.Check(context.Background(), clean); r.Action != policy.External {
		t.Fatalf("чистый запрос: %+v", r)
	}
	// Секрет в результате инструмента в середине истории.
	msgs := []chat.Message{
		{Index: 0, Role: "user", Text: "прочитай настройки"},
		{Index: 1, Role: "tool", Text: "-----BEGIN RSA PRIVATE KEY-----\nMIIEow\n-----END RSA PRIVATE KEY-----"},
		{Index: 2, Role: "user", Text: "спасибо"},
	}
	r := c.Check(context.Background(), msgs)
	if r.Action != policy.Block || len(r.Findings) == 0 || r.Findings[0].Message != 1 {
		t.Fatalf("секрет в результате инструмента: %+v", r)
	}
}

func TestCheckFailsClosed(t *testing.T) {
	c, _ := New(policy.Default())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := c.Check(ctx, []chat.Message{{Text: "обычный текст"}})
	if r.Action != policy.Local || r.Reason != "check_error" {
		t.Fatalf("прерванная проверка должна считаться сбоем: %+v", r)
	}
	// Сломанное состояние вызывает панику внутри проверки.
	c.st.Load().engine = nil
	r = c.Check(context.Background(), []chat.Message{{Text: "обычный текст"}})
	if r.Action != policy.Local || r.Reason != "check_error:panic" {
		t.Fatalf("паника должна давать строгое решение: %+v", r)
	}
}

func TestSetPolicyRejectsBad(t *testing.T) {
	c, _ := New(policy.Default())
	p := policy.Default()
	p.OnError = policy.External
	if err := c.SetPolicy(p); err == nil {
		t.Fatal("ожидалась ошибка")
	}
	if c.Policy().OnError != policy.Local {
		t.Fatal("некорректная политика не должна применяться")
	}
}
