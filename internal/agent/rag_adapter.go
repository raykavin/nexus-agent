package agent

import (
	"context"

	"github.com/raykavin/gorag/cache"
	"github.com/raykavin/gorag/engine"
	"github.com/raykavin/nexus/internal/port"
)

// ragQuerierAdapter wraps *engine.RAGEngine behind the port.RAGQuerier interface,
// keeping all gorag concrete types out of the agent's core logic.
type ragQuerierAdapter struct {
	eng *engine.RAGEngine
}

// newRAGQuerierAdapter wraps e in a port.RAGQuerier adapter.
// Returns nil when e is nil so callers can perform the usual nil check.
func newRAGQuerierAdapter(e *engine.RAGEngine) port.RAGQuerier {
	if e == nil {
		return nil
	}
	return &ragQuerierAdapter{eng: e}
}

func (a *ragQuerierAdapter) Query(ctx context.Context, query string) (string, bool, error) {
	return a.eng.Query(ctx, query)
}

func (a *ragQuerierAdapter) SystemPrompt() string { return a.eng.SystemPrompt() }

func (a *ragQuerierAdapter) ChunksLoaded() int { return a.eng.ChunksLoaded() }

func (a *ragQuerierAdapter) EmbeddingCacheStats() port.CacheStats {
	s := a.eng.EmbeddingCacheStats()
	return goragCacheStatsToPort(s)
}

// goragCacheStatsToPort converts a gorag cache.CacheStats into port.CacheStats
// so that handlers and health endpoints do not need to import pkg/gorag.
func goragCacheStatsToPort(s cache.CacheStats) port.CacheStats {
	return port.CacheStats{
		Hits:    s.Hits,
		Misses:  s.Misses,
		Size:    s.Size,
		HitRate: s.HitRate,
	}
}
