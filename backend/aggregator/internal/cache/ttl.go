package cache

import (
	"sync"
	"time"
)

type entry[V any] struct {
	value     V
	expiresAt time.Time
}

// TTLCache is a thread-safe key-value cache with per-entry TTL.
// The onHit and onMiss callbacks are called on cache hits and misses respectively,
// allowing callers to integrate with external metrics systems without importing
// prometheus in this package.
type TTLCache[K comparable, V any] struct {
	mu      sync.RWMutex
	entries map[K]entry[V]
	ttl     time.Duration
	onHit   func()
	onMiss  func()
}

// New creates a new TTLCache with the given TTL duration and optional hit/miss callbacks.
// Pass nil for onHit or onMiss if you don't need the callbacks.
func New[K comparable, V any](ttl time.Duration, onHit func(), onMiss func()) *TTLCache[K, V] {
	if onHit == nil {
		onHit = func() {}
	}
	if onMiss == nil {
		onMiss = func() {}
	}
	return &TTLCache[K, V]{
		entries: make(map[K]entry[V]),
		ttl:     ttl,
		onHit:   onHit,
		onMiss:  onMiss,
	}
}

// Set stores a value with the configured TTL.
func (c *TTLCache[K, V]) Set(key K, value V) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[key] = entry[V]{
		value:     value,
		expiresAt: time.Now().Add(c.ttl),
	}
}

// Get returns the value and true if present and not expired.
// Returns the zero value and false if the key is missing or expired.
func (c *TTLCache[K, V]) Get(key K) (V, bool) {
	c.mu.RLock()
	e, ok := c.entries[key]
	c.mu.RUnlock()

	if !ok || time.Now().After(e.expiresAt) {
		c.onMiss()
		var zero V
		return zero, false
	}

	c.onHit()
	return e.value, true
}

// Delete removes a key from the cache.
func (c *TTLCache[K, V]) Delete(key K) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, key)
}
