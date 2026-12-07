package artwork

import (
	"sync"
	"time"
)

type cachedMetadata[T any] struct {
	value  T
	expiry time.Time
}

type metadataCache[T any] struct {
	mu    sync.Mutex
	items map[string]cachedMetadata[T]
}

func (c *metadataCache[T]) get(key string) (T, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	item, ok := c.items[key]
	if ok && !time.Now().Before(item.expiry) {
		delete(c.items, key)
		var zero T
		return zero, false
	}
	return item.value, ok
}

func (c *metadataCache[T]) put(key string, value T, duration time.Duration, limit int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.items == nil {
		c.items = make(map[string]cachedMetadata[T])
	}
	if _, exists := c.items[key]; !exists && len(c.items) >= limit {
		for evicted := range c.items {
			delete(c.items, evicted)
			break
		}
	}
	c.items[key] = cachedMetadata[T]{value, time.Now().Add(duration)}
}
