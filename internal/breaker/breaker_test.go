package breaker

import (
	"testing"
	"time"
)

func TestBreaker(t *testing.T) {
	now := time.Unix(0, 0)
	var changes []State
	b := New(Config{Failures: 3, OpenFor: 10 * time.Second}, func(s State) { changes = append(changes, s) })
	b.now = func() time.Time { return now }

	// Сбои вперемешку с успехами предохранитель не размыкают.
	for i := 0; i < 5; i++ {
		b.Allow()
		b.Failure()
		b.Allow()
		b.Failure()
		b.Allow()
		b.Success()
	}
	if b.State() != Closed {
		t.Fatalf("состояние %v, ожидалось closed", b.State())
	}

	for i := 0; i < 3; i++ {
		if !b.Allow() {
			t.Fatal("замкнутый предохранитель отклонил запрос")
		}
		b.Failure()
	}
	if b.Allow() {
		t.Fatal("разомкнутый предохранитель пропустил запрос")
	}

	now = now.Add(10 * time.Second)
	if b.State() != HalfOpen {
		t.Fatalf("состояние %v, ожидалось half_open", b.State())
	}
	if !b.Allow() {
		t.Fatal("пробный запрос отклонён")
	}
	if b.Allow() {
		t.Fatal("пропущен второй пробный запрос")
	}
	b.Failure()
	if b.Allow() {
		t.Fatal("после сбоя пробного запроса предохранитель должен быть разомкнут")
	}

	now = now.Add(10 * time.Second)
	if !b.Allow() {
		t.Fatal("пробный запрос отклонён")
	}
	// Отменённый пробный запрос освобождает место следующему.
	b.Cancel()
	if !b.Allow() {
		t.Fatal("после отмены пробный запрос отклонён")
	}
	b.Success()
	if b.State() != Closed || !b.Allow() {
		t.Fatal("после успешного пробного запроса предохранитель должен быть замкнут")
	}

	want := []State{Open, HalfOpen, Open, HalfOpen, Closed}
	if len(changes) != len(want) {
		t.Fatalf("смены состояния %v, ожидались %v", changes, want)
	}
	for i := range want {
		if changes[i] != want[i] {
			t.Fatalf("смены состояния %v, ожидались %v", changes, want)
		}
	}
}

func TestSet(t *testing.T) {
	var got string
	s := NewSet(Config{Failures: 1}, func(model string, st State) { got = model + ":" + st.String() })
	if s.For("a") != s.For("a") || s.For("a") == s.For("b") {
		t.Fatal("у каждой модели должен быть свой предохранитель")
	}
	s.For("a").Failure()
	if got != "a:open" {
		t.Fatalf("получено %q", got)
	}
	if !s.For("b").Allow() {
		t.Fatal("сбой одной модели не должен влиять на другую")
	}
}
