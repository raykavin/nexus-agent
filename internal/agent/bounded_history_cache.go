package agent

import (
	"sync"

	"github.com/raykavin/nexus/internal/models"
)

// boundedHistoryCache is a bounded FIFO in-memory cache for compressed history
// slices. It replaces an unbounded sync.Map, preventing OOM in long-running
// deployments with many concurrent sessions.
type boundedHistoryCache struct {
	mu      sync.Mutex
	entries map[string][]models.Message
	order   []string
	maxSize int
}

func newBoundedHistoryCache(maxSize int) *boundedHistoryCache {
	if maxSize <= 0 {
		maxSize = 2000
	}
	return &boundedHistoryCache{
		entries: make(map[string][]models.Message, maxSize),
		order:   make([]string, 0, maxSize),
		maxSize: maxSize,
	}
}

func (b *boundedHistoryCache) get(key string) ([]models.Message, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	v, ok := b.entries[key]
	return v, ok
}

func (b *boundedHistoryCache) set(key string, value []models.Message) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.entries[key]; !ok {
		if len(b.order) >= b.maxSize {
			oldest := b.order[0]
			b.order = b.order[1:]
			delete(b.entries, oldest)
		}
		b.order = append(b.order, key)
	}
	b.entries[key] = value
}
