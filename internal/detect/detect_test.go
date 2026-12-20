package detect

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/miroslavrov/uzel/internal/models"
)

func TestDetector(t *testing.T) {
	var calls atomic.Int32
	answer := atomic.Value{}
	answer.Store(`{"internal": true}`)
	status := atomic.Int32{}
	status.Store(200)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(int(status.Load()))
		fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}]}`, answer.Load())
	}))
	defer srv.Close()
	zone := models.ZoneLocal
	d := New(Config{MinChars: 10}, func() (models.Model, bool) { return models.Model{ID: "m", Zone: zone, BaseURL: srv.URL}, true }, srv.Client())
	ctx := context.Background()

	if d.Wants("коротко") || !d.Wants("достаточно длинный текст") {
		t.Fatal("порог длины")
	}
	if v, err := d.Internal(ctx, "текст договора"); err != nil || !v {
		t.Fatalf("%v %v", v, err)
	}
	if d.Internal(ctx, "текст договора"); calls.Load() != 1 {
		t.Fatalf("повторный текст должен браться из кеша, обращений: %d", calls.Load())
	}
	answer.Store("Конечно! Вот ответ: {\"internal\": false}")
	if v, err := d.Internal(ctx, "другой текст"); err != nil || v {
		t.Fatalf("%v %v", v, err)
	}
	// Непонятный ответ и сбой модели — ошибка, а не «чисто».
	answer.Store("не знаю")
	if _, err := d.Internal(ctx, "третий текст"); err == nil {
		t.Fatal("ответ не по форме должен быть ошибкой")
	}
	status.Store(500)
	if _, err := d.Internal(ctx, "четвёртый текст"); err == nil {
		t.Fatal("сбой модели должен быть ошибкой")
	}
	zone = models.ZoneExternal
	if _, err := d.Internal(ctx, "пятый текст"); err == nil || !strings.Contains(err.Error(), "локальной") {
		t.Fatalf("внешняя модель недопустима: %v", err)
	}
}

func TestShorten(t *testing.T) {
	s := shorten(strings.Repeat("а", 50)+strings.Repeat("я", 50), 30)
	if !strings.HasPrefix(s, strings.Repeat("а", 20)) || !strings.HasSuffix(s, strings.Repeat("я", 10)) || len([]rune(s)) != 33 {
		t.Fatalf("%q", s)
	}
}
