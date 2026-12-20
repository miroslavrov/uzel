package limits

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
)

var ctx = context.Background()

func open(t *testing.T) (*miniredis.Miniredis, *Redis) {
	t.Helper()
	srv := miniredis.RunT(t)
	r, err := OpenRedis(ctx, "redis://"+srv.Addr(), 3*time.Second, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	return srv, r
}

func TestMemoryLimiter(t *testing.T) {
	now := time.Unix(1000, 0)
	m := NewMemory(time.Second)
	m.Now = func() time.Time { return now }
	for i := 0; i < 6; i++ {
		if ok, _ := m.Allow(ctx, "k", 6); !ok {
			t.Fatalf("запрос %d отклонён в пределах лимита", i+1)
		}
	}
	ok, wait := m.Allow(ctx, "k", 6)
	if ok || wait <= 0 || wait > 10*time.Second {
		t.Fatalf("сверх предела: ok=%v wait=%v", ok, wait)
	}
	if ok, _ := m.Allow(ctx, "other", 6); !ok {
		t.Fatal("предел одного ключа повлиял на другой")
	}
	now = now.Add(10 * time.Second)
	if ok, _ := m.Allow(ctx, "k", 6); !ok {
		t.Fatal("через 10 секунд должен появиться один запрос")
	}
	if ok, _ := m.Allow(ctx, "k", 0); !ok {
		t.Fatal("нулевой предел означает отсутствие ограничения")
	}
}

// Два экземпляра шлюза с общим Redis вместе пропускают ровно предел.
func TestRedisLimiterIsShared(t *testing.T) {
	srv, a := open(t)
	b, err := OpenRedis(ctx, "redis://"+srv.Addr(), time.Second, a.log)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	var allowed atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			l := a
			if i%2 == 1 {
				l = b
			}
			if ok, _ := l.Allow(ctx, "k", 10); ok {
				allowed.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if allowed.Load() != 10 {
		t.Fatalf("пропущено %d запросов, предел 10", allowed.Load())
	}
	ok, wait := a.Allow(ctx, "k", 10)
	if ok || wait <= 0 || wait > 6*time.Second {
		t.Fatalf("сверх предела: ok=%v wait=%v", ok, wait)
	}
}

func TestRedisSpend(t *testing.T) {
	srv, r := open(t)
	if _, ok := r.Get(ctx, "b1"); ok {
		t.Fatal("значение не должно быть запомнено")
	}
	// Прибавление к незапомненному значению не создаёт его: иначе сумма
	// по журналу никогда не была бы посчитана.
	r.Add(ctx, "b1", 5)
	if _, ok := r.Get(ctx, "b1"); ok {
		t.Fatal("Add создал значение")
	}
	r.Set(ctx, "b1", 10)
	r.Add(ctx, "b1", 2.5)
	if v, ok := r.Get(ctx, "b1"); !ok || v != 12.5 {
		t.Fatalf("получено %v %v, ожидалось 12.5", v, ok)
	}
	// Значение забывается по сроку, прибавления срок не продлевают.
	srv.FastForward(2 * time.Second)
	r.Add(ctx, "b1", 1)
	srv.FastForward(2 * time.Second)
	if _, ok := srv.Get("uzel:spend:b1"); ok == nil {
		t.Fatal("значение пережило срок хранения")
	}
	r.Set(ctx, "b2", 1)
	r.Reset(ctx)
	if _, ok := r.Get(ctx, "b2"); ok {
		t.Fatal("Reset не забыл значение")
	}
}

// Сбой Redis не отключает ограничения и не останавливает шлюз.
func TestRedisOutage(t *testing.T) {
	srv, r := open(t)
	var errors atomic.Int32
	r.OnError = func() { errors.Add(1) }
	r.Set(ctx, "b1", 7)
	srv.Close()

	allowed := 0
	started := time.Now()
	for i := 0; i < 5; i++ {
		if ok, _ := r.Allow(ctx, "k", 3); ok {
			allowed++
		}
	}
	if allowed != 3 {
		t.Fatalf("без Redis пропущено %d запросов, предел 3", allowed)
	}
	// Значение, запомненное до сбоя, могло устареть: расход считается заново.
	if _, ok := r.Get(ctx, "b1"); ok {
		t.Fatal("после сбоя Redis использовано значение, запомненное до сбоя")
	}
	r.Set(ctx, "b1", 9)
	r.Add(ctx, "b1", 1)
	if v, ok := r.Get(ctx, "b1"); !ok || v != 10 {
		t.Fatalf("без Redis расход должен помниться в экземпляре: %v %v", v, ok)
	}
	if errors.Load() == 0 {
		t.Fatal("сбой Redis не учтён")
	}
	if d := time.Since(started); d > 15*time.Second {
		t.Fatalf("сбой Redis задержал запросы на %v", d)
	}
}
