package limits

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

// Кэш ответов моделей и рассылка сигналов между экземплярами шлюза.
// Значения кэша живут только в памяти Redis и только до истечения срока:
// на диск шлюз их не пишет.

// CacheGet возвращает запомненный ответ. Сбой Redis возвращается ошибкой:
// вызывающий считает его промахом и обращается к модели.
func (r *Redis) CacheGet(ctx context.Context, key string) ([]byte, bool, error) {
	b, err := r.rdb.Get(ctx, "uzel:cache:"+key).Bytes()
	if err == redis.Nil {
		return nil, false, nil
	}
	if err != nil {
		if ctx.Err() == nil {
			r.fail("cache_get", err)
		}
		return nil, false, err
	}
	return b, true, nil
}

// CacheSet запоминает ответ на срок ttl.
func (r *Redis) CacheSet(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	err := r.rdb.Set(ctx, "uzel:cache:"+key, value, ttl).Err()
	if err != nil && ctx.Err() == nil {
		r.fail("cache_set", err)
	}
	return err
}

// Publish сообщает остальным экземплярам, что у пользователя появилось уведомление.
func (r *Redis) Publish(ctx context.Context, channel, message string) error {
	return r.rdb.Publish(ctx, "uzel:"+channel, message).Err()
}

// Subscribe вызывает fn для каждого сообщения канала, пока не отменён ctx.
// Обрыв соединения с Redis клиент переживает сам: подписка восстанавливается.
func (r *Redis) Subscribe(ctx context.Context, channel string, fn func(message string)) {
	sub := r.rdb.Subscribe(ctx, "uzel:"+channel)
	defer sub.Close()
	ch := sub.Channel()
	for {
		select {
		case <-ctx.Done():
			return
		case m, ok := <-ch:
			if !ok {
				return
			}
			fn(m.Payload)
		}
	}
}
