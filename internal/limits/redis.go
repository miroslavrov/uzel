package limits

import (
	"context"
	"log/slog"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

// allowScript — «ведро с жетонами» одной атомарной операцией. Время берётся
// у Redis, поэтому расхождение часов экземпляров шлюза на предел не влияет.
// Возвращает 1 и 0, если запрос разрешён, иначе 0 и время ожидания в миллисекундах.
var allowScript = redis.NewScript(`
local rpm = tonumber(ARGV[1])
local t = redis.call('TIME')
local now = t[1] * 1000 + math.floor(t[2] / 1000)
local rate = rpm / 60000
local state = redis.call('HMGET', KEYS[1], 'tokens', 'at')
local tokens = tonumber(state[1])
local at = tonumber(state[2])
if tokens == nil then
  tokens = rpm
  at = now
end
tokens = math.min(rpm, tokens + math.max(0, now - at) * rate)
local allowed = 0
local wait = 0
if tokens >= 1 then
  tokens = tokens - 1
  allowed = 1
else
  wait = math.ceil((1 - tokens) / rate)
end
redis.call('HSET', KEYS[1], 'tokens', tostring(tokens), 'at', tostring(now))
redis.call('PEXPIRE', KEYS[1], 120000)
return {allowed, wait}
`)

// addScript прибавляет расход, только если значение запомнено, и не продлевает срок его жизни.
var addScript = redis.NewScript(`
if redis.call('EXISTS', KEYS[1]) == 1 then
  redis.call('INCRBYFLOAT', KEYS[1], ARGV[1])
end
return 0
`)

// Redis — состояние в Redis, общее для всех экземпляров шлюза.
//
// Если Redis недоступен, шлюз продолжает работать: предел запросов считается
// в памяти экземпляра, расходы — по журналу в базе с памятью в экземпляре. Ограничения при этом
// действуют, но предел запросов на время сбоя становится отдельным для
// каждого экземпляра.
type Redis struct {
	rdb      *redis.Client
	fallback *Memory
	ttl      time.Duration
	log      *slog.Logger
	// OnError вызывается при каждом сбое обращения к Redis.
	OnError func()
}

// OpenRedis подключается к Redis по адресу вида redis://host:6379/0.
func OpenRedis(ctx context.Context, url string, ttl time.Duration, log *slog.Logger) (*Redis, error) {
	opt, err := redis.ParseURL(url)
	if err != nil {
		return nil, err
	}
	// Ограничения проверяются на каждом запросе: ждать Redis долго нельзя.
	opt.DialTimeout, opt.ReadTimeout, opt.WriteTimeout = time.Second, 500*time.Millisecond, 500*time.Millisecond
	opt.MaxRetries = 1
	r := &Redis{rdb: redis.NewClient(opt), fallback: NewMemory(ttl), ttl: ttl, log: log}
	if err := r.Ping(ctx); err != nil {
		r.rdb.Close()
		return nil, err
	}
	return r, nil
}

// Ping проверяет связь с Redis.
func (r *Redis) Ping(ctx context.Context) error { return r.rdb.Ping(ctx).Err() }

// Close закрывает соединения.
func (r *Redis) Close() error { return r.rdb.Close() }

func (r *Redis) fail(op string, err error) {
	if r.OnError != nil {
		r.OnError()
	}
	r.log.Warn("Redis недоступен, ограничение считается без него", "op", op, "err", err)
}

func (r *Redis) Allow(ctx context.Context, keyID string, rpm int) (bool, time.Duration) {
	if rpm <= 0 {
		return true, 0
	}
	res, err := allowScript.Run(ctx, r.rdb, []string{"uzel:rpm:" + keyID}, rpm).Int64Slice()
	if err != nil || len(res) != 2 {
		if ctx.Err() != nil {
			return true, 0
		}
		r.fail("rpm", err)
		return r.fallback.Allow(ctx, keyID, rpm)
	}
	return res[0] == 1, time.Duration(res[1]) * time.Millisecond
}

func (r *Redis) Get(ctx context.Context, id string) (float64, bool) {
	s, err := r.rdb.Get(ctx, "uzel:spend:"+id).Result()
	if err == redis.Nil {
		return 0, false
	}
	if err != nil {
		if ctx.Err() == nil {
			r.fail("spend_get", err)
		}
		return r.fallback.Get(ctx, id)
	}
	v, err := strconv.ParseFloat(s, 64)
	return v, err == nil
}

// Set и Add пишут в память экземпляра, только когда Redis недоступен. Копия,
// которую экземпляр вёл бы постоянно, не знала бы о расходах через другие
// экземпляры и после сбоя Redis занижала бы расход.
func (r *Redis) Set(ctx context.Context, id string, value float64) {
	if err := r.rdb.Set(ctx, "uzel:spend:"+id, strconv.FormatFloat(value, 'f', -1, 64), r.ttl).Err(); err != nil && ctx.Err() == nil {
		r.fail("spend_set", err)
		r.fallback.Set(ctx, id, value)
	}
}

func (r *Redis) Add(ctx context.Context, id string, delta float64) {
	if err := addScript.Run(ctx, r.rdb, []string{"uzel:spend:" + id}, strconv.FormatFloat(delta, 'f', -1, 64)).Err(); err != nil && ctx.Err() == nil {
		r.fail("spend_add", err)
		r.fallback.Add(ctx, id, delta)
	}
}

func (r *Redis) Reset(ctx context.Context) {
	r.fallback.Reset(ctx)
	iter := r.rdb.Scan(ctx, 0, "uzel:spend:*", 100).Iterator()
	for iter.Next(ctx) {
		r.rdb.Del(ctx, iter.Val())
	}
	if err := iter.Err(); err != nil && ctx.Err() == nil {
		r.fail("spend_reset", err)
	}
}
