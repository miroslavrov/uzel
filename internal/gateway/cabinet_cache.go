package gateway

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"time"

	"github.com/miroslavrov/uzel/internal/models"
	"github.com/miroslavrov/uzel/internal/store"
)

// ReplyCache — память ответов моделей. Реализация обязана хранить значения
// только в оперативной памяти и только до истечения срока (Redis без
// сохранения на диск).
type ReplyCache interface {
	CacheGet(ctx context.Context, key string) ([]byte, bool, error)
	CacheSet(ctx context.Context, key string, value []byte, ttl time.Duration) error
}

// Bus — рассылка сигналов между экземплярами шлюза.
type Bus interface {
	Publish(ctx context.Context, channel, message string) error
	Subscribe(ctx context.Context, channel string, fn func(message string))
}

// cacheMaxBody — наибольший размер ответа, который запоминается.
const cacheMaxBody = 1 << 20

// cacheTimeout — сколько шлюз ждёт Redis при обращении к кэшу.
const cacheTimeout = 300 * time.Millisecond

const reasonCached = "ответ из кэша"

// cached — запомненный ответ в том виде, в каком его получил клиент.
type cached struct {
	ContentType string  `json:"content_type"`
	Body        []byte  `json:"body"`
	Model       string  `json:"model"`
	Cost        float64 `json:"cost"`
}

// recorder копирует ответ клиенту, чтобы запомнить его после успешного завершения.
type recorder struct {
	http.ResponseWriter
	buf    bytes.Buffer
	status int
	over   bool
}

func (c *recorder) WriteHeader(code int) {
	c.status = code
	c.ResponseWriter.WriteHeader(code)
}

func (c *recorder) Write(b []byte) (int, error) {
	if c.status == 0 {
		c.status = 200
	}
	if !c.over {
		if c.buf.Len()+len(b) > cacheMaxBody {
			c.over = true
			c.buf.Reset()
		} else {
			c.buf.Write(b)
		}
	}
	return c.ResponseWriter.Write(b)
}

func (c *recorder) Flush() { http.NewResponseController(c.ResponseWriter).Flush() }

func (c *recorder) Unwrap() http.ResponseWriter { return c.ResponseWriter }

// cacheKey — имя записи кэша: хеш входа, модели, области и нормализованного
// запроса. Нормализация — запись JSON с упорядоченными полями без пробелов;
// служебный параметр stream_options, который шлюз выставляет сам, в хеш не входит.
func cacheKey(api, model, scope string, body map[string]any) (string, bool) {
	norm := make(map[string]any, len(body))
	for k, v := range body {
		if k != "stream_options" && k != "model" {
			norm[k] = v
		}
	}
	raw, err := json.Marshal(norm)
	if err != nil {
		return "", false
	}
	h := sha256.New()
	for _, part := range []string{api, model, scope} {
		h.Write([]byte(part))
		h.Write([]byte{0})
	}
	h.Write(raw)
	return hex.EncodeToString(h.Sum(nil)), true
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// cacheable решает, можно ли запоминать ответ на этот запрос. Кэш работает
// только для запросов, которые проверка пропустила во внешнюю модель без
// единой находки: запросы с маскированием, с находками и запросы локальной
// зоны в кэш не попадают и из кэша не обслуживаются.
func (g *Gateway) cacheable(c CacheRules, out *reply, key store.Key, target models.Model, rec *store.Request) bool {
	return g.Cache != nil && c.Enabled && rec.Decision == "external" && len(rec.Findings) == 0 && out.masker == nil &&
		target.Zone == models.ZoneExternal && (contains(c.Models, target.ID) || contains(c.Keys, key.ID))
}

// around готовит передачу ответа: подключает проверку ответа и кэш.
// Возвращает hit, если ответ уже отдан из кэша, и функцию, которую нужно
// вызвать после передачи ответа.
func (g *Gateway) around(out *reply, r *http.Request, key store.Key, target models.Model, body map[string]any, rec *store.Request) (hit bool, finish func()) {
	prot := g.protection()
	if prot.Reply.Enabled {
		out.guard = newReplyGuard(prot.Reply)
	}
	guardDone := func() {
		if gd := out.guard; gd != nil {
			rec.Findings = append(rec.Findings, gd.findings...)
			if gd.cut {
				rec.Error = "response_blocked"
				if !gd.streamed {
					rec.Status = 502
				}
			}
			if len(gd.findings) > 0 || gd.cut {
				rec.Reason = joinReason(rec.Reason, gd.reason())
			}
		}
	}
	if !g.cacheable(prot.Cache, out, key, target, rec) {
		return false, guardDone
	}
	scope := key.ID
	if prot.Cache.Shared {
		scope = ""
	}
	ck, ok := cacheKey(out.api, target.ID, scope, body)
	if !ok {
		return false, guardDone
	}
	ctx, cancel := context.WithTimeout(r.Context(), cacheTimeout)
	raw, found, err := g.Cache.CacheGet(ctx, ck)
	cancel()
	if err != nil {
		// Redis недоступен: запрос идёт к модели как обычно, ответ не запоминается.
		return false, guardDone
	}
	var c cached
	if found && json.Unmarshal(raw, &c) == nil && len(c.Body) > 0 {
		w := out.w
		w.Header().Set("X-Uzel-Cache", "hit")
		w.Header().Set("X-Uzel-Model", c.Model)
		if c.ContentType != "" {
			w.Header().Set("Content-Type", c.ContentType)
		}
		w.WriteHeader(200)
		w.Write(c.Body)
		rec.ModelUsed, rec.Zone, rec.Status = c.Model, models.ZoneExternal, 200
		rec.Reason = joinReason(rec.Reason, reasonCached)
		g.cacheStat(c.Model, true, c.Cost)
		return true, func() {}
	}
	out.w.Header().Set("X-Uzel-Cache", "miss")
	rc := &recorder{ResponseWriter: out.w}
	out.w = rc
	ttl := time.Duration(prot.Cache.TTLSeconds) * time.Second
	return false, func() {
		guardDone()
		g.cacheStat(target.ID, false, 0)
		// Запоминается только полностью полученный успешный ответ самой
		// запрошенной модели, в котором проверка ответа ничего не нашла.
		if rc.over || rc.status != 200 || rec.Status != 200 || rec.Error != "" || rec.ModelUsed != target.ID ||
			len(rec.Findings) > 0 || r.Context().Err() != nil || rc.buf.Len() == 0 {
			return
		}
		if rec.Stream && !bytes.Contains(rc.buf.Bytes(), []byte("[DONE]")) && !bytes.Contains(rc.buf.Bytes(), []byte("message_stop")) {
			return
		}
		value, err := json.Marshal(cached{ContentType: rc.Header().Get("Content-Type"), Body: rc.buf.Bytes(), Model: target.ID, Cost: rec.Cost})
		if err != nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), cacheTimeout)
		defer cancel()
		g.Cache.CacheSet(ctx, ck, value, ttl)
	}
}

func joinReason(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	return a + "; " + b
}

// cacheStat учитывает попадание или промах. Сбой учёта запросу не мешает.
func (g *Gateway) cacheStat(model string, hit bool, saved float64) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := g.Store.AddCacheStat(ctx, time.Now(), model, hit, saved); err != nil {
			g.Log.Warn("учёт кэша не записан", "err", err)
		}
	}()
}
