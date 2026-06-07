package port

import "context"

// RAGQuerier abstracts the retrieval-augmented generation engine used by the
// agent to enrich user queries with relevant knowledge-base content.
// It is the only RAG surface the agent core depends on; infrastructure details
// (Qdrant, reranker, hybrid retrieval) live exclusively in the adapter layer.
type RAGQuerier interface {
	// Query retrieves relevant context for the given natural-language query.
	// Returns the formatted context block, whether any result was found, and any error.
	Query(ctx context.Context, query string) (string, bool, error)

	// SystemPrompt returns the fixed system-level context loaded at bootstrap
	// (for example, role descriptions derived from ingested knowledge).
	// Returns an empty string when no system context is configured.
	SystemPrompt() string

	// ChunksLoaded returns the number of knowledge chunks currently indexed.
	ChunksLoaded() int

	// EmbeddingCacheStats returns runtime statistics for the embedding cache.
	EmbeddingCacheStats() CacheStats
}

// CacheStats holds point-in-time runtime statistics for a response or
// embedding cache. It is defined here so that ports and handlers can refer to
// cache health without importing infrastructure packages (gorag, etc.).
type CacheStats struct {
	Hits    int64   `json:"hits"`
	Misses  int64   `json:"misses"`
	Size    int     `json:"size"`
	HitRate float64 `json:"hit_rate"`
}
