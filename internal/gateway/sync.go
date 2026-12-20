package gateway

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/miroslavrov/uzel/internal/store"
)

// Ключи запоминаются в экземпляре ненадолго. Это снимает обращение к базе
// с каждого запроса и позволяет пережить короткий сбой базы.
const (
	// keyFresh — сколько ключ используется без обращения к базе. Отозванный
	// ключ перестаёт действовать на других экземплярах не позже этого срока.
	keyFresh = 5 * time.Second
	// keyStale — сколько запомненный ключ можно использовать, если база недоступна.
	keyStale = 5 * time.Minute
	keyLimit = 10000
)

type keyCache struct {
	mu sync.Mutex
	m  map[string]keyEntry
}

type keyEntry struct {
	key store.Key
	at  time.Time
}

func (c *keyCache) get(hash string) (keyEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[hash]
	return e, ok
}

func (c *keyCache) put(hash string, k store.Key, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil || len(c.m) >= keyLimit {
		c.m = map[string]keyEntry{}
	}
	c.m[hash] = keyEntry{key: k, at: now}
}

func (c *keyCache) drop(hash string) {
	c.mu.Lock()
	delete(c.m, hash)
	c.mu.Unlock()
}

func (c *keyCache) reset() {
	c.mu.Lock()
	c.m = nil
	c.mu.Unlock()
}

// lookupKey находит ключ по хешу. Неизвестные ключи не запоминаются.
func (g *Gateway) lookupKey(ctx context.Context, hash string) (store.Key, error) {
	now := time.Now()
	e, cached := g.keys.get(hash)
	if cached && now.Sub(e.at) < keyFresh {
		return e.key, nil
	}
	k, err := g.Store.KeyByHash(ctx, hash)
	switch {
	case err == nil:
		g.keys.put(hash, k, now)
		return k, nil
	case errors.Is(err, store.ErrNotFound):
		g.keys.drop(hash)
		return k, err
	case cached && now.Sub(e.at) < keyStale && ctx.Err() == nil:
		g.Log.Warn("хранилище недоступно, ключ взят из памяти экземпляра", "err", err, "key", e.key.ID)
		return e.key, nil
	}
	return k, err
}

// SyncPolicy следит за версией политики в хранилище, пока не отменён ctx.
// Политику меняют через один экземпляр шлюза; остальные подхватывают её здесь.
func (g *Gateway) SyncPolicy(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		g.refreshPolicy(ctx)
	}
}

func (g *Gateway) refreshPolicy(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	latest, err := g.Store.LatestPolicy(ctx)
	if err != nil {
		// Хранилище недоступно: действует последняя известная политика.
		return
	}
	if latest.Policy.Version == g.Checker.Policy().Version {
		return
	}
	if err := g.ApplyPolicy(latest.Policy); err != nil {
		g.Log.Error("новая версия политики не применена", "version", latest.Policy.Version, "err", err)
		return
	}
	g.Log.Info("применена новая версия политики", "version", latest.Policy.Version)
}
