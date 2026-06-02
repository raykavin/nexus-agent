package config

import (
	"time"

	"github.com/raykavin/nexus/internal/port"
)

type cacheConfig struct {
	ResponseTTLInterval      time.Duration `mapstructure:"response_ttl_interval"`
	ResponseCleanupInterval  time.Duration `mapstructure:"response_cleanup_interval"`
	EmbeddingTTLInterval     time.Duration `mapstructure:"embedding_ttl_interval"`
	EmbeddingCleanupInterval time.Duration `mapstructure:"embedding_cleanup_interval"`
	MaxResponse              int           `mapstructure:"max_response"`
}

var _ port.CacheConfigProvider = cacheConfig{}

// GetEmbeddingCleanupInterval implements [port.CacheConfigProvider].
func (c cacheConfig) GetEmbeddingCleanupInterval() time.Duration { return c.EmbeddingCleanupInterval }

// GetEmbeddingTTLInterval implements [port.CacheConfigProvider].
func (c cacheConfig) GetEmbeddingTTLInterval() time.Duration { return c.EmbeddingTTLInterval }

// GetMaxResponse implements [port.CacheConfigProvider].
func (c cacheConfig) GetMaxResponse() int { return c.MaxResponse }

// GetResponseCleanupInterval implements [port.CacheConfigProvider].
func (c cacheConfig) GetResponseCleanupInterval() time.Duration { return c.ResponseCleanupInterval }

// GetResponseTTLInterval implements [port.CacheConfigProvider].
func (c cacheConfig) GetResponseTTLInterval() time.Duration { return c.ResponseTTLInterval }
