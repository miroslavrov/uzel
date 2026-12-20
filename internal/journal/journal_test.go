package journal

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miroslavrov/uzel/internal/store"
)

type sink struct {
	mu      sync.Mutex
	got     map[string]int
	batches []int
	down    atomic.Bool
	block   chan struct{}
}

func (s *sink) InsertRequests(_ context.Context, batch []store.Request) error {
	if s.block != nil {
		<-s.block
	}
	if s.down.Load() {
		return errors.New("база недоступна")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.got == nil {
		s.got = map[string]int{}
	}
	for _, r := range batch {
		s.got[r.ID]++
	}
	s.batches = append(s.batches, len(batch))
	return nil
}

func (s *sink) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.got)
}

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func wait(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("не дождались: %s", what)
}

func TestBatches(t *testing.T) {
	s := &sink{}
	j := New(s, Config{Queue: 1000, Batch: 50, FlushMS: 20}, quiet, Events{})
	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				j.Add(store.Request{ID: fmt.Sprintf("%d-%d", w, i)})
			}
		}(w)
	}
	wg.Wait()
	if err := j.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.count() != 800 {
		t.Fatalf("записано %d из 800", s.count())
	}
	if len(s.batches) >= 800 {
		t.Fatalf("записи не объединены в пачки: %d вставок", len(s.batches))
	}
	for _, n := range s.batches {
		if n > 50 {
			t.Fatalf("пачка из %d записей больше предела", n)
		}
	}
}

func TestSurvivesOutage(t *testing.T) {
	s := &sink{}
	s.down.Store(true)
	var retries atomic.Int32
	j := New(s, Config{Queue: 100, Batch: 10, FlushMS: 10}, quiet, Events{Retry: func() { retries.Add(1) }})
	started := time.Now()
	for i := 0; i < 30; i++ {
		j.Add(store.Request{ID: fmt.Sprint(i)})
	}
	if d := time.Since(started); d > time.Second {
		t.Fatalf("сбой базы задержал приём записей на %v", d)
	}
	wait(t, "повтор записи", func() bool { return retries.Load() > 0 })
	s.down.Store(false)
	wait(t, "запись после восстановления базы", func() bool { return s.count() == 30 })
	j.Close(context.Background())
}

func TestFullQueueWritesDirectly(t *testing.T) {
	s := &sink{block: make(chan struct{})}
	var direct atomic.Int32
	j := New(s, Config{Queue: 2, Batch: 1, FlushMS: 10}, quiet, Events{Direct: func() { direct.Add(1) }})
	// Запись пачки остановлена: одна запись у неё, две в очереди.
	j.Add(store.Request{ID: "a"})
	wait(t, "первая пачка взята в работу", func() bool { return j.Len() == 0 })
	j.Add(store.Request{ID: "b"})
	j.Add(store.Request{ID: "c"})
	done := make(chan struct{})
	go func() {
		j.Add(store.Request{ID: "d"})
		close(done)
	}()
	select {
	case <-done:
		t.Fatal("при заполненной очереди запись должна ждать базу")
	case <-time.After(50 * time.Millisecond):
	}
	close(s.block)
	<-done
	j.Close(context.Background())
	if direct.Load() != 1 || s.count() != 4 {
		t.Fatalf("напрямую записано %d, всего %d; ожидалось 1 и 4", direct.Load(), s.count())
	}
}

func TestCloseReportsLoss(t *testing.T) {
	s := &sink{}
	s.down.Store(true)
	var lost atomic.Int32
	j := New(s, Config{Queue: 10, Batch: 10, FlushMS: 10}, quiet, Events{Lost: func(n int) { lost.Add(int32(n)) }})
	for i := 0; i < 5; i++ {
		j.Add(store.Request{ID: fmt.Sprint(i)})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	j.Close(ctx)
	if lost.Load() != 5 {
		t.Fatalf("учтено потерянных записей: %d, ожидалось 5", lost.Load())
	}
	// После остановки запись идёт напрямую, а не пропадает.
	s.down.Store(false)
	j.Add(store.Request{ID: "late"})
	if s.count() != 1 {
		t.Fatal("запись после остановки не сохранена")
	}
}
