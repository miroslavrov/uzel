// Package journal — запись журнала запросов через очередь.
//
// Обработчик запроса кладёт запись в очередь и сразу отвечает клиенту.
// Отдельная горутина забирает записи пачками и вставляет их в базу одним
// обращением. Сбой базы не задерживает ответы: пачка повторяется с растущей
// паузой, а записи тем временем копятся в очереди.
//
// Записи не отбрасываются молча. Если очередь заполнена, запись вставляется
// напрямую, то есть обработчик ждёт базу, как ждал бы без очереди. Если
// и это не удалось, запись целиком выводится в журнал процесса: содержимого
// запросов в ней нет, а восстановить её оттуда можно.
package journal

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/miroslavrov/uzel/internal/store"
)

// Sink — куда пишутся записи. Повторная вставка записи с тем же
// идентификатором не должна создавать дубликат.
type Sink interface {
	InsertRequests(ctx context.Context, batch []store.Request) error
}

// Config — настройки очереди.
type Config struct {
	// Queue — размер очереди в записях.
	Queue int `yaml:"queue"`
	// Batch — наибольший размер пачки.
	Batch int `yaml:"batch"`
	// FlushMS — как долго запись может ждать в очереди, пока набирается пачка.
	FlushMS int `yaml:"flush_ms"`
}

func (c *Config) defaults() {
	if c.Queue <= 0 {
		c.Queue = 10000
	}
	if c.Batch <= 0 {
		c.Batch = 200
	}
	if c.FlushMS <= 0 {
		c.FlushMS = 500
	}
}

// Events — счётчики для метрик. Любое поле может быть nil.
type Events struct {
	Written func(n int)
	Direct  func()
	Lost    func(n int)
	Retry   func()
}

// Journal — очередь записей журнала.
type Journal struct {
	sink Sink
	cfg  Config
	log  *slog.Logger
	ev   Events

	queue chan store.Request
	// mu не даёт закрыть очередь, пока в неё кто-то пишет.
	mu     sync.RWMutex
	closed bool
	stop   chan struct{}
	done   chan struct{}
}

// New создаёт очередь и запускает запись.
func New(sink Sink, cfg Config, log *slog.Logger, ev Events) *Journal {
	cfg.defaults()
	j := &Journal{
		sink: sink, cfg: cfg, log: log, ev: ev,
		queue: make(chan store.Request, cfg.Queue),
		stop:  make(chan struct{}), done: make(chan struct{}),
	}
	go j.run()
	return j
}

// Len возвращает число записей в очереди.
func (j *Journal) Len() int { return len(j.queue) }

// Add принимает запись. Не блокируется, пока в очереди есть место.
func (j *Journal) Add(r store.Request) {
	j.mu.RLock()
	if !j.closed {
		select {
		case j.queue <- r:
			j.mu.RUnlock()
			return
		default:
		}
	}
	j.mu.RUnlock()
	// Очередь заполнена или уже закрыта: запись идёт в базу напрямую.
	if j.ev.Direct != nil {
		j.ev.Direct()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := j.sink.InsertRequests(ctx, []store.Request{r}); err != nil {
		j.lose([]store.Request{r}, err)
	}
}

func (j *Journal) lose(batch []store.Request, err error) {
	if j.ev.Lost != nil {
		j.ev.Lost(len(batch))
	}
	for _, r := range batch {
		j.log.Error("запись журнала не сохранена в базе", "err", err, "record", r)
	}
}

func (j *Journal) run() {
	defer close(j.done)
	flush := time.Duration(j.cfg.FlushMS) * time.Millisecond
	batch := make([]store.Request, 0, j.cfg.Batch)
	timer := time.NewTimer(flush)
	defer timer.Stop()
	for {
		select {
		case r, ok := <-j.queue:
			if !ok {
				j.write(batch, true)
				return
			}
			batch = append(batch, r)
			if len(batch) < j.cfg.Batch {
				continue
			}
		case <-timer.C:
		}
		if len(batch) > 0 {
			j.write(batch, false)
			batch = batch[:0]
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(flush)
	}
}

// write вставляет пачку, повторяя попытки при сбое базы. При остановке
// (final) и после сигнала stop попытка одна: ждать базу уже некогда.
func (j *Journal) write(batch []store.Request, final bool) {
	if len(batch) == 0 {
		return
	}
	pause := 200 * time.Millisecond
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err := j.sink.InsertRequests(ctx, batch)
		cancel()
		if err == nil {
			if j.ev.Written != nil {
				j.ev.Written(len(batch))
			}
			return
		}
		if final {
			j.lose(batch, err)
			return
		}
		if j.ev.Retry != nil {
			j.ev.Retry()
		}
		j.log.Warn("журнал: база недоступна, пачка будет записана повторно", "err", err, "records", len(batch), "queue", len(j.queue))
		select {
		case <-j.stop:
			final = true
		case <-time.After(pause):
		}
		if pause *= 2; pause > 5*time.Second {
			pause = 5 * time.Second
		}
	}
}

// Close дописывает очередь в базу и останавливает запись. Ждёт не дольше ctx.
func (j *Journal) Close(ctx context.Context) error {
	j.mu.Lock()
	if !j.closed {
		j.closed = true
		close(j.queue)
	}
	j.mu.Unlock()
	select {
	case <-j.done:
		return nil
	case <-ctx.Done():
		// Время вышло: текущая пачка получает последнюю попытку.
		close(j.stop)
		<-j.done
		return ctx.Err()
	}
}
