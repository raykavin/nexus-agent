package config

import (
	"time"

	"github.com/raykavin/nexus/internal/port"
)

type ragConfig struct {
	Enabled             bool          `mapstructure:"enabled"`
	TopK                int           `mapstructure:"top_k"`
	MinScore            float32       `mapstructure:"min_score"`
	KnowledgePath       string        `mapstructure:"knowledge_path"`
	RetrievalMode       string        `mapstructure:"retrieval_mode"`
	ForceAlways         bool          `mapstructure:"force_always"`
	EmbedWorkers        int           `mapstructure:"embed_workers"`
	RerankerURL         string        `mapstructure:"reranker_url"`
	RerankerPath        string        `mapstructure:"reranker_path"`
	RerankerAPIKey      string        `mapstructure:"reranker_api_key"`
	RerankerModel       string        `mapstructure:"reranker_model"`
	RerankerCandidates  int           `mapstructure:"reranker_candidates"`
	RerankerTimeout     time.Duration `mapstructure:"reranker_timeout"`
	QdrantURL           string        `mapstructure:"qdrant_url"`
	QdrantAPIKey        string        `mapstructure:"qdrant_api_key"`
	QdrantCollection    string        `mapstructure:"qdrant_collection"`
	QdrantReIndexOnBoot bool          `mapstructure:"qdrant_reindex_on_boot"`
}

var _ port.RAGConfigProvider = ragConfig{}

// IsEnabled implements [port.RAGConfigProvider].
func (r ragConfig) IsEnabled() bool { return r.Enabled }

// GetQdrantAPIKey implements [port.RAGConfigProvider].
func (r ragConfig) GetQdrantAPIKey() string { return r.QdrantAPIKey }

// GetQdrantCollection implements [port.RAGConfigProvider].
func (r ragConfig) GetQdrantCollection() string { return r.QdrantCollection }

// GetQdrantURL implements [port.RAGConfigProvider].
func (r ragConfig) GetQdrantURL() string { return r.QdrantURL }

// GetEmbedWorkers implements [port.RAGConfigProvider].
func (r ragConfig) GetEmbedWorkers() int { return r.EmbedWorkers }

// GetForceAlways implements [port.RAGConfigProvider].
func (r ragConfig) GetForceAlways() bool { return r.ForceAlways }

// GetKnowledgePath implements [port.RAGConfigProvider].
func (r ragConfig) GetKnowledgePath() string { return r.KnowledgePath }

// GetMinScore implements [port.RAGConfigProvider].
func (r ragConfig) GetMinScore() float32 { return r.MinScore }

// GetReRankerAPIKey implements [port.RAGConfigProvider].
func (r ragConfig) GetReRankerAPIKey() string { return r.RerankerAPIKey }

// GetReRankerCandidates implements [port.RAGConfigProvider].
func (r ragConfig) GetReRankerCandidates() int { return r.RerankerCandidates }

// GetReRankerModel implements [port.RAGConfigProvider].
func (r ragConfig) GetReRankerModel() string { return r.RerankerModel }

// GetReRankerPath implements [port.RAGConfigProvider].
func (r ragConfig) GetReRankerPath() string { return r.RerankerPath }

// GetReRankerTimeout implements [port.RAGConfigProvider].
func (r ragConfig) GetReRankerTimeout() time.Duration { return r.RerankerTimeout }

// GetReRankerURL implements [port.RAGConfigProvider].
func (r ragConfig) GetReRankerURL() string { return r.RerankerURL }

// GetRetrievalMode implements [port.RAGConfigProvider].
func (r ragConfig) GetRetrievalMode() string { return r.RetrievalMode }

// GetTopK implements [port.RAGConfigProvider].
func (r ragConfig) GetTopK() int { return r.TopK }

// IsQdrantReIndexOnBoot implements [port.RAGConfigProvider].
func (r ragConfig) IsQdrantReIndexOnBoot() bool { return r.QdrantReIndexOnBoot }
