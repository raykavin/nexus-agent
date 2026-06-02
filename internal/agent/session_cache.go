package agent

import (
	"sync"
	"time"
)

// sessionEntry holds a pinned provider name with an expiry timestamp.
type sessionEntry struct {
	provider LLMProvider
	expiry   time.Time
}

// boundedSessionCache is a fixed-size FIFO cache for session→provider pinning
// with per-entry TTL. It replaces the unbounded sync.Map that grew without
// limit in long-running deployments.
type boundedSessionCache struct {
	mu      sync.Mutex
	entries map[string]sessionEntry
	order   []string
	maxSize int
	ttl     time.Duration
}

func newBoundedSessionCache(maxSize int, ttl time.Duration) *boundedSessionCache {
	if maxSize <= 0 {
		maxSize = 100_000
	}
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	return &boundedSessionCache{
		entries: make(map[string]sessionEntry, maxSize),
		order:   make([]string, 0, maxSize),
		maxSize: maxSize,
		ttl:     ttl,
	}
}

func (c *boundedSessionCache) load(key string) (LLMProvider, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok {
		return "", false
	}
	if time.Now().After(e.expiry) {
		c.deleteNoLock(key)
		return "", false
	}
	return e.provider, true
}

func (c *boundedSessionCache) store(key string, provider LLMProvider) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.entries[key]; !exists {
		if len(c.order) >= c.maxSize {
			oldest := c.order[0]
			c.order = c.order[1:]
			delete(c.entries, oldest)
		}
		c.order = append(c.order, key)
	}
	c.entries[key] = sessionEntry{provider: provider, expiry: time.Now().Add(c.ttl)}
}

func (c *boundedSessionCache) delete(key string) {
	c.mu.Lock()
	c.deleteNoLock(key)
	c.mu.Unlock()
}

func (c *boundedSessionCache) deleteNoLock(key string) {
	if _, ok := c.entries[key]; !ok {
		return
	}
	delete(c.entries, key)
	for i, k := range c.order {
		if k == key {
			c.order = append(c.order[:i], c.order[i+1:]...)
			break
		}
	}
}
