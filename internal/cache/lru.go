package cache

import (
	"time"

	lru "github.com/hashicorp/golang-lru/v2"
)

// entry stores a cached response with its creation time.
type entry struct {
	data      []byte
	createdAt time.Time
}

// LRU is a TTL-aware LRU cache for API responses.
type LRU struct {
	cache    *lru.Cache[string, entry]
	ttl      time.Duration
	disabled bool
}

// New creates an LRU cache with the given size and TTL.
func New(size int, ttl time.Duration, disabled bool) (*LRU, error) {
	c, err := lru.New[string, entry](size)
	if err != nil {
		return nil, err
	}
	return &LRU{cache: c, ttl: ttl, disabled: disabled}, nil
}

// Get retrieves a cached response. Returns nil if miss, expired, or cache is disabled.
func (l *LRU) Get(key string) []byte {
	if l.disabled {
		return nil
	}
	e, ok := l.cache.Get(key)
	if !ok {
		return nil
	}
	if time.Since(e.createdAt) > l.ttl {
		l.cache.Remove(key)
		return nil
	}
	return e.data
}

// Set stores a response in the cache.
func (l *LRU) Set(key string, data []byte) {
	if l.disabled {
		return
	}
	l.cache.Add(key, entry{data: data, createdAt: time.Now()})
}

// Len returns the number of items in the cache.
func (l *LRU) Len() int {
	return l.cache.Len()
}
