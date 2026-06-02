package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/raykavin/gorag/cache"
	"github.com/raykavin/gorag/engine"
	rmodels "github.com/raykavin/gorag/pkg/models"
	ragstore "github.com/raykavin/gorag/pkg/store"
	"github.com/raykavin/nexus/internal/knowledge"
	"github.com/raykavin/nexus/internal/port"
	"github.com/tmc/langchaingo/embeddings"
	"github.com/tmc/langchaingo/schema"
	"github.com/tmc/langchaingo/vectorstores"
)

const (
	knowledgeRoleUser   = "user"
	knowledgeRoleSystem = "system"
)

// buildRAGEngine assembles a fully configured RAGEngine from the given dependencies.
// It loads the knowledge base, prepares the Qdrant collection, indexes documents
// when required, and wires the optional reranker.
func buildRAGEngine(
	ctx context.Context,
	ragCfg port.RAGConfigProvider,
	cachedEmbedder embeddings.Embedder,
	embCache *cache.Embedding,
	log port.Logger,
) (*engine.RAGEngine, vectorstores.VectorStore, int, error) {
	kb, err := loadKnowledge(ragCfg)
	if err != nil {
		return nil, nil, 0, err
	}

	reranker, err := buildReranker(ragCfg, log)
	if err != nil {
		return nil, nil, 0, err
	}

	vectorStore, chunksLoaded, vectorSize, err := prepareVectorStore(ctx, ragCfg, cachedEmbedder, kb, log)
	if err != nil {
		return nil, nil, 0, err
	}

	return engine.NewRAGEngine(vectorStore, reranker, embCache, engine.Config{
		TopK:          ragCfg.GetTopK(),
		MinScore:      ragCfg.GetMinScore(),
		ForceAlways:   ragCfg.GetForceAlways(),
		RetrievalMode: ragCfg.GetRetrievalMode(),
		RerankerK:     ragCfg.GetReRankerCandidates(),
		ChunksLoaded:  chunksLoaded,
		KeywordDocs:   kb.userDocs,
		SystemPrompt:  kb.systemPrompt,
	}), vectorStore, vectorSize, nil
}

// knowledgeBase holds the processed output of the knowledge file.
// userChunks is kept alongside userDocs because ragstore.ProbeEmbeddingSize
// requires the original []rmodels.KnowledgeChunk, not []schema.Document.
type knowledgeBase struct {
	systemPrompt string
	userChunks   []rmodels.KnowledgeChunk
	userDocs     []schema.Document
}

// loadKnowledge reads and splits knowledge chunks into system-prompt content,
// raw user chunks, and converted langchain documents.
// Returns an empty knowledgeBase without error when knowledge_path is not configured.
func loadKnowledge(ragCfg port.RAGConfigProvider) (knowledgeBase, error) {
	if strings.TrimSpace(ragCfg.GetKnowledgePath()) == "" {
		return knowledgeBase{}, nil
	}

	chunks, err := knowledge.ReadKnowledge(ragCfg.GetKnowledgePath())
	if err != nil {
		return knowledgeBase{}, fmt.Errorf("failed to load knowledge base: %w", err)
	}

	systemPrompt, userChunks := splitKnowledgeChunksByRole(chunks)
	return knowledgeBase{
		systemPrompt: systemPrompt,
		userChunks:   userChunks,
		userDocs:     knowledgeChunksToDocuments(userChunks),
	}, nil
}

// splitKnowledgeChunksByRole partitions chunks into system-prompt content
// (joined as a single string) and user-facing chunks (preserved as-is).
// Empty content is discarded from both sides.
func splitKnowledgeChunksByRole(chunks []rmodels.KnowledgeChunk) (string, []rmodels.KnowledgeChunk) {
	userChunks := make([]rmodels.KnowledgeChunk, 0, len(chunks))
	systemParts := make([]string, 0, len(chunks))

	for _, chunk := range chunks {
		content := strings.TrimSpace(chunk.Content)
		if content == "" {
			continue
		}
		if normalizeKnowledgeRole(chunk.Role) == knowledgeRoleSystem {
			systemParts = append(systemParts, content)
		} else {
			userChunks = append(userChunks, chunk)
		}
	}

	return strings.Join(systemParts, "\n\n---\n\n"), userChunks
}

// normalizeKnowledgeRole returns knowledgeRoleSystem when role matches
// "system" (case-insensitive), otherwise knowledgeRoleUser.
func normalizeKnowledgeRole(role string) string {
	if strings.EqualFold(strings.TrimSpace(role), knowledgeRoleSystem) {
		return knowledgeRoleSystem
	}
	return knowledgeRoleUser
}

// knowledgeChunksToDocuments converts user knowledge chunks into langchain
// documents. Chunks with empty content are skipped. Non-empty ID, category,
// and source fields are included as document metadata.
func knowledgeChunksToDocuments(chunks []rmodels.KnowledgeChunk) []schema.Document {
	docs := make([]schema.Document, 0, len(chunks))
	for _, chunk := range chunks {
		content := strings.TrimSpace(chunk.Content)
		if content == "" {
			continue
		}
		docs = append(docs, schema.Document{
			PageContent: content,
			Metadata:    chunkMetadata(chunk),
		})
	}
	return docs
}

// chunkMetadata builds the metadata map for a knowledge chunk,
// omitting fields that are empty after trimming.
func chunkMetadata(chunk rmodels.KnowledgeChunk) map[string]any {
	meta := make(map[string]any, 3)
	if id := strings.TrimSpace(chunk.ID); id != "" {
		meta["id"] = id
	}
	if cat := strings.TrimSpace(chunk.Category); cat != "" {
		meta["category"] = cat
	}
	if src := strings.TrimSpace(chunk.Source); src != "" {
		meta["source"] = src
	}
	return meta
}

// prepareVectorStore initialises the Qdrant collection, indexes documents when
// required, and returns the query-ready store alongside the count of loaded chunks.
func prepareVectorStore(
	ctx context.Context,
	ragCfg port.RAGConfigProvider,
	cachedEmbedder embeddings.Embedder,
	kb knowledgeBase,
	log port.Logger,
) (store vectorstores.VectorStore, chunksLoaded int, vectorSize int, err error) {
	// When no static knowledge is configured, use a synthetic probe chunk
	// so that the Qdrant collection can still be created with the correct vector size.
	probeChunks := kb.userChunks
	if len(probeChunks) == 0 {
		probeChunks = []rmodels.KnowledgeChunk{{Content: "probe"}}
	}
	vectorSize, err = ragstore.ProbeEmbeddingSize(ctx, cachedEmbedder, probeChunks)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("failed to probe embedding size: %w", err)
	}

	bootstrap, err := ragstore.PrepareCollection(
		ctx,
		ragCfg.GetQdrantURL(),
		ragCfg.GetQdrantAPIKey(),
		ragCfg.GetQdrantCollection(),
		vectorSize,
		ragCfg.IsQdrantReIndexOnBoot(),
	)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("failed to prepare qdrant collection: %w", err)
	}

	chunksLoaded, err = ensureKnowledgeIndexed(ctx, ragCfg, cachedEmbedder, kb.userDocs, bootstrap, log)
	if err != nil {
		return nil, 0, 0, err
	}

	queryStore, err := newQdrantStore(ragCfg, cachedEmbedder)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("failed to initialize qdrant vector store: %w", err)
	}

	return queryStore, chunksLoaded, vectorSize, nil
}

// ensureKnowledgeIndexed indexes docs into Qdrant when bootstrap indicates it
// is necessary, otherwise logs that the collection is already up to date.
func ensureKnowledgeIndexed(
	ctx context.Context,
	ragCfg port.RAGConfigProvider,
	cachedEmbedder embeddings.Embedder,
	docs []schema.Document,
	bootstrap ragstore.BootstrapResult,
	log port.Logger,
) (int, error) {
	if !bootstrap.ShouldIndex {
		log.WithField("collection", ragCfg.GetQdrantCollection()).
			WithField("chunks", bootstrap.PointsCount).
			Debug("Knowledge base already indexed")
		return bootstrap.PointsCount, nil
	}

	total := len(docs)
	embedWorkers := ragCfg.GetEmbedWorkers()

	log.WithField("embed_workers", embedWorkers).
		WithField("chunks", total).
		Debug("Indexing knowledge base...")

	progressEmbedder, err := engine.NewProgressEmbedder(cachedEmbedder, total, embedWorkers)
	if err != nil {
		return 0, fmt.Errorf("failed to initialize indexing embedder: %w", err)
	}

	// A separate store is created here to use the progress-aware embedder
	// during indexing, while the query store uses the cached embedder.
	indexStore, err := newQdrantStore(ragCfg, progressEmbedder)
	if err != nil {
		return 0, fmt.Errorf("failed to initialize qdrant store for indexing: %w", err)
	}

	indexed, err := indexKnowledge(ctx, indexStore, docs)
	if err != nil {
		return 0, fmt.Errorf("failed to index knowledge in qdrant: %w", err)
	}

	log.WithField("collection", ragCfg.GetQdrantCollection()).
		WithField("chunks", indexed).
		Debug("Knowledge base indexed")

	return indexed, nil
}

// buildReranker creates a CrossEncoderReranker when the retrieval mode requires
// one, and returns nil without error otherwise.
func buildReranker(ragCfg port.RAGConfigProvider, log port.Logger) (engine.DocumentReranker, error) {
	mode := strings.ToLower(strings.TrimSpace(ragCfg.GetRetrievalMode()))
	if mode != string(engine.RetrievalReranker) && mode != string(engine.RetrievalHybridReranker) {
		return nil, nil
	}

	reranker, err := engine.NewCrossEncoderReranker(engine.CrossEncoderConfig{
		BaseURL:      ragCfg.GetReRankerURL(),
		EndpointPath: ragCfg.GetReRankerPath(),
		APIKey:       ragCfg.GetReRankerAPIKey(),
		Model:        ragCfg.GetReRankerModel(),
		Timeout:      ragCfg.GetReRankerTimeout(),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to initialize reranker: %w", err)
	}

	log.WithField("retrieval_mode", ragCfg.GetRetrievalMode()).
		WithField("model", ragCfg.GetReRankerModel()).
		WithField("candidates", ragCfg.GetReRankerCandidates()).
		Debug("ReRanker configured")

	return reranker, nil
}

// newQdrantStore creates a Qdrant vector store with the provided embedder.
func newQdrantStore(ragCfg port.RAGConfigProvider, embedder embeddings.Embedder) (vectorstores.VectorStore, error) {
	return ragstore.NewQdrant(
		ragCfg.GetQdrantURL(),
		ragCfg.GetQdrantAPIKey(),
		ragCfg.GetQdrantCollection(),
		embedder,
	)
}

// indexKnowledge adds documents to the vector store.
// Returns the number of indexed documents, or 0 when docs is empty.
func indexKnowledge(ctx context.Context, store vectorstores.VectorStore, docs []schema.Document) (int, error) {
	if len(docs) == 0 {
		return 0, nil
	}
	if _, err := store.AddDocuments(ctx, docs); err != nil {
		return 0, err
	}
	return len(docs), nil
}
