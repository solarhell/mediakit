package cache

import (
	"container/list"
	"context"
	"sync"
	"sync/atomic"
	"time"
)

// Stats reports live cache effectiveness for observability (/status).
type Stats struct {
	Entries   int    `json:"entries"`
	Capacity  int    `json:"capacity"`
	Hits      uint64 `json:"hits"`
	Misses    uint64 `json:"misses"`
	Coalesced uint64 `json:"coalesced"`
}

type entry[V any] struct {
	key       string
	value     V
	expiresAt time.Time
}

type flight[V any] struct {
	done chan struct{}
	val  V
	err  error
}

// Cache is a thread-safe, bounded LRU cache with per-entry TTL and
// in-flight request coalescing (singleflight) to prevent stampedes.
type Cache[V any] struct {
	mu       sync.Mutex
	capacity int
	now      func() time.Time
	items    map[string]*list.Element
	order    *list.List // front = most recently used
	flights  map[string]*flight[V]

	hits      atomic.Uint64
	misses    atomic.Uint64
	coalesced atomic.Uint64
}

func New[V any](capacity int) *Cache[V] {
	if capacity <= 0 {
		capacity = 1024
	}
	return &Cache[V]{
		capacity: capacity,
		now:      time.Now,
		items:    make(map[string]*list.Element, capacity),
		order:    list.New(),
		flights:  make(map[string]*flight[V]),
	}
}

// Get returns a cached value if present and unexpired.
func (c *Cache[V]) Get(key string) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	var zero V
	el, ok := c.items[key]
	if !ok {
		return zero, false
	}
	ent := el.Value.(*entry[V])
	if !ent.expiresAt.IsZero() && c.now().After(ent.expiresAt) {
		c.order.Remove(el)
		delete(c.items, key)
		return zero, false
	}
	c.order.MoveToFront(el)
	c.hits.Add(1)
	return ent.value, true
}

// Set inserts or updates key with ttl.
func (c *Cache[V]) Set(key string, value V, ttl time.Duration) {
	if ttl <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	exp := c.now().Add(ttl)
	if el, ok := c.items[key]; ok {
		ent := el.Value.(*entry[V])
		ent.value = value
		ent.expiresAt = exp
		c.order.MoveToFront(el)
		return
	}

	el := c.order.PushFront(&entry[V]{
		key:       key,
		value:     value,
		expiresAt: exp,
	})
	c.items[key] = el

	for c.order.Len() > c.capacity {
		oldest := c.order.Back()
		if oldest == nil {
			break
		}
		c.order.Remove(oldest)
		delete(c.items, oldest.Value.(*entry[V]).key)
	}
}

// GetOrDo returns the cached value for key, or executes fn once across concurrent callers
// (singleflight) and stores successful results for the TTL returned by fn.
func (c *Cache[V]) GetOrDo(ctx context.Context, key string, fn func(context.Context) (V, time.Duration, error)) (V, bool, error) {
	if val, ok := c.Get(key); ok {
		return val, true, nil
	}

	c.mu.Lock()
	// Re-check under lock.
	if el, ok := c.items[key]; ok {
		ent := el.Value.(*entry[V])
		if ent.expiresAt.IsZero() || !c.now().After(ent.expiresAt) {
			c.order.MoveToFront(el)
			c.hits.Add(1)
			val := ent.value
			c.mu.Unlock()
			return val, true, nil
		}
		c.order.Remove(el)
		delete(c.items, key)
	}

	if existing, ok := c.flights[key]; ok {
		c.coalesced.Add(1)
		c.mu.Unlock()
		select {
		case <-existing.done:
			return existing.val, true, existing.err
		case <-ctx.Done():
			var zero V
			return zero, false, ctx.Err()
		}
	}

	fl := &flight[V]{done: make(chan struct{})}
	c.flights[key] = fl
	c.misses.Add(1)
	c.mu.Unlock()

	val, ttl, err := fn(ctx)
	if err == nil && ttl > 0 {
		c.Set(key, val, ttl)
	}

	fl.val = val
	fl.err = err
	close(fl.done)

	c.mu.Lock()
	delete(c.flights, key)
	c.mu.Unlock()

	return val, false, err
}

// Stats returns a point-in-time snapshot of cache counters.
func (c *Cache[V]) Stats() Stats {
	if c == nil {
		return Stats{}
	}
	c.mu.Lock()
	entries := c.order.Len()
	capacity := c.capacity
	c.mu.Unlock()
	return Stats{
		Entries:   entries,
		Capacity:  capacity,
		Hits:      c.hits.Load(),
		Misses:    c.misses.Load(),
		Coalesced: c.coalesced.Load(),
	}
}
