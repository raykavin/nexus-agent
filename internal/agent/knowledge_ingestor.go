package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/raykavin/nexus/internal/knowledge"
	"github.com/tmc/langchaingo/embeddings"
	"github.com/tmc/langchaingo/schema"
	"github.com/tmc/langchaingo/vectorstores"
)

var (
	ErrNilVectorStore       = errors.New("vector store cannot be nil")
	ErrNilIngestEmbedder    = errors.New("embedder cannot be nil")
	ErrEmbeddingDimMismatch = errors.New("embedding dimension mismatch")
	ErrEmptyIngestText      = errors.New("ingest text cannot be empty")
	ErrEmptyIngestFile      = errors.New("file content cannot be empty")
)

// KnowledgeIngestor dynamically chunks, validates, and indexes text into the
// vector store without requiring an application restart.
type KnowledgeIngestor struct {
	store       vectorstores.VectorStore
	embedder    embeddings.Embedder
	expectedDim int
}

// NewKnowledgeIngestor creates a KnowledgeIngestor. expectedDim is the embedding
// dimension probed at startup; a value of zero disables dimension validation.
func NewKnowledgeIngestor(
	store vectorstores.VectorStore,
	embedder embeddings.Embedder,
	expectedDim int,
) (*KnowledgeIngestor, error) {
	if store == nil {
		return nil, ErrNilVectorStore
	}
	if embedder == nil {
		return nil, ErrNilIngestEmbedder
	}
	return &KnowledgeIngestor{
		store:       store,
		embedder:    embedder,
		expectedDim: expectedDim,
	}, nil
}

// IngestText chunks the provided text, validates the embedding dimension against
// the expected value, and indexes the resulting documents into the vector store.
// Returns the number of chunks indexed.
func (ki *KnowledgeIngestor) IngestText(
	ctx context.Context,
	text, category, source string,
) (int, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0, ErrEmptyIngestText
	}

	rawChunks := knowledge.SplitText(text)
	docs := make([]schema.Document, 0, len(rawChunks))
	cat := strings.TrimSpace(category)
	src := strings.TrimSpace(source)
	for _, chunk := range rawChunks {
		if chunk = strings.TrimSpace(chunk); chunk == "" {
			continue
		}
		meta := make(map[string]any, 2)
		if cat != "" {
			meta["category"] = cat
		}
		if src != "" {
			meta["source"] = src
		}
		docs = append(docs, schema.Document{
			PageContent: chunk,
			Metadata:    meta,
		})
	}

	if len(docs) == 0 {
		return 0, nil
	}

	if err := ki.validateEmbeddingDim(ctx, docs[0].PageContent); err != nil {
		return 0, err
	}

	if _, err := ki.store.AddDocuments(ctx, docs); err != nil {
		return 0, fmt.Errorf("indexing documents: %w", err)
	}
	return len(docs), nil
}

// IngestFile chunks the provided file content using the format inferred from
// filename's extension, validates the embedding dimension, and indexes the
// resulting documents into the vector store. Accepted extensions: .md, .txt,
// .markdown, .csv. Returns the number of chunks indexed.
func (ki *KnowledgeIngestor) IngestFile(
	ctx context.Context,
	filename string,
	content []byte,
	category, source string,
) (int, error) {
	if len(content) == 0 {
		return 0, ErrEmptyIngestFile
	}

	rawChunks, err := knowledge.SplitFileContent(filename, content)
	if err != nil {
		return 0, err
	}

	cat := strings.TrimSpace(category)
	src := strings.TrimSpace(source)
	docs := make([]schema.Document, 0, len(rawChunks))
	for _, chunk := range rawChunks {
		if chunk = strings.TrimSpace(chunk); chunk == "" {
			continue
		}
		meta := make(map[string]any, 2)
		if cat != "" {
			meta["category"] = cat
		}
		if src != "" {
			meta["source"] = src
		}
		docs = append(docs, schema.Document{
			PageContent: chunk,
			Metadata:    meta,
		})
	}

	if len(docs) == 0 {
		return 0, nil
	}

	if err := ki.validateEmbeddingDim(ctx, docs[0].PageContent); err != nil {
		return 0, err
	}

	if _, err := ki.store.AddDocuments(ctx, docs); err != nil {
		return 0, fmt.Errorf("indexing documents: %w", err)
	}
	return len(docs), nil
}

// validateEmbeddingDim embeds a sample text and checks its dimension against
// the expected value. A zero expectedDim skips the validation.
func (ki *KnowledgeIngestor) validateEmbeddingDim(ctx context.Context, sample string) error {
	if ki.expectedDim == 0 {
		return nil
	}
	vec, err := ki.embedder.EmbedQuery(ctx, sample)
	if err != nil {
		return fmt.Errorf("embedding validation probe: %w", err)
	}
	if len(vec) != ki.expectedDim {
		return fmt.Errorf("%w: expected %d, got %d", ErrEmbeddingDimMismatch, ki.expectedDim, len(vec))
	}
	return nil
}
