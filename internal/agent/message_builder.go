package agent

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/raykavin/nexus/internal/models"
	"github.com/tmc/langchaingo/schema"
	"github.com/tmc/langchaingo/vectorstores"
)

// prepareInputs normalizes request content and performs the RAG lookup.
func (a *Agent) prepareInputs(ctx context.Context, req *models.ChatRequest) (preparedInputs, bool, error) {
	if err := validatePrepareRequest(req); err != nil {
		return preparedInputs{}, false, err
	}

	userInput, userMedia, err := a.prepareUserInput(ctx, req)
	if err != nil {
		return preparedInputs{}, false, err
	}

	ragContext, ragUsed, err := a.queryRAG(ctx, userInput)
	if err != nil {
		return preparedInputs{}, false, err
	}

	return preparedInputs{
		initialData: strings.TrimSpace(req.History[0].Input),
		history:     req.History,
		userInput:   userInput,
		userMedia:   userMedia,
		ragContext:  ragContext,
		userPrompt:  req.UserPrompt,
		sessionKey:  resolveSessionKey(req), // P2: carried for history compression cache
		channel:     strings.ToLower(strings.TrimSpace(req.Channel)),
	}, ragUsed, nil
}

// resolveSystemPrompt returns the request override or the provider-specific prompt,
// appending the RAG engine's system context when present.
func (a *Agent) resolveSystemPrompt(provider *providerRuntime, userPrompt string) (string, error) {
	systemPrompt := strings.TrimSpace(userPrompt)
	if systemPrompt == "" && provider != nil {
		systemPrompt = strings.TrimSpace(provider.systemPrompt)
	}
	if systemPrompt == "" {
		return "", ErrMissingSystemPrompt
	}

	if a == nil || a.ragQuerier == nil {
		return systemPrompt, nil
	}

	if roleSystemContext := strings.TrimSpace(a.ragQuerier.SystemPrompt()); roleSystemContext != "" {
		return systemPrompt + "\n\n" + roleSystemContext, nil
	}
	return systemPrompt, nil
}

// queryRAG runs a RAG lookup and logs the result.
func (a *Agent) queryRAG(ctx context.Context, text string) (string, bool, error) {
	if !a.cfg.RAGEnabled || a.ragQuerier == nil {
		return "", false, nil
	}
	if text = strings.TrimSpace(text); text == "" {
		return "", false, nil
	}

	var ragContext string
	var ragUsed bool
	var err error

	// Use direct store search when available so relevance scores are included
	// in the context block delivered to the LLM.
	if a.ragStore != nil {
		ragContext, ragUsed, err = a.queryRAGWithScores(ctx, text)
	} else {
		ragContext, ragUsed, err = a.ragQuerier.Query(ctx, text)
	}
	if err != nil {
		return "", false, err
	}

	a.log.
		WithField("rag_used", strconv.FormatBool(ragUsed)).
		WithField("rag_context_chars", len(ragContext)).
		WithField("text_chars", len(text)).
		Debug("RAG Query")

	return ragContext, ragUsed, nil
}

// queryRAGWithScores performs a direct similarity search against the vector store
// and formats the retrieved chunks with their relevance scores.
func (a *Agent) queryRAGWithScores(ctx context.Context, text string) (string, bool, error) {
	results, err := a.ragStore.SimilaritySearch(
		ctx, text, a.ragTopK,
		vectorstores.WithScoreThreshold(a.ragMinScore),
	)
	if err != nil {
		return "", false, fmt.Errorf("similarity search: %w", err)
	}

	if len(results) == 0 && a.ragForceAlways {
		results, err = a.ragStore.SimilaritySearch(ctx, text, a.ragTopK)
		if err != nil {
			return "", false, fmt.Errorf("similarity search fallback: %w", err)
		}
	}

	if len(results) == 0 {
		return "", false, nil
	}

	return buildContextBlockWithScores(results), true, nil
}

// buildContextBlockWithScores formats retrieved documents into a prompt-ready
// context block that includes the relevance score for each chunk.
func buildContextBlockWithScores(docs []schema.Document) string {
	var b strings.Builder
	_, _ = b.WriteString("## Relevant Context\n")
	written := 0
	for _, doc := range docs {
		content := strings.TrimSpace(doc.PageContent)
		if content == "" {
			continue
		}
		if written > 0 {
			_, _ = b.WriteString("\n\n")
		}
		if doc.Score > 0 {
			_, _ = b.WriteString(fmt.Sprintf("[relevance: %.2f] ", doc.Score))
		}
		_, _ = b.WriteString(content)
		written++
	}
	return b.String()
}

// buildMessages assembles the final message slice for a given provider.
func (a *Agent) buildMessages(provider *providerRuntime, prep preparedInputs) ([]models.Message, error) {
	systemPrompt, err := a.resolveSystemPrompt(provider, prep.userPrompt)
	if err != nil {
		return nil, err
	}

	userInput := a.applyUserPromptPrefix(provider, prep.userInput)
	documentPrompt := ""
	if provider != nil {
		documentPrompt = provider.documentIdentifierPrompt
	}
	userInput = applyDocumentIdentifier(userInput, prep.userMedia, documentPrompt)

	maxTokens := a.getMaxTokens(provider)
	cm := NewContextManager(a.cfg.MaxHistoryTurns, maxTokens)

	// P2: cache compressed history to avoid re-compressing on every provider attempt.
	compressedHistory := a.cachedCompressHistory(cm, prep)

	return cm.BuildPrompt(
		systemPrompt,
		prep.ragContext,
		prep.initialData,
		compressedHistory,
		userInput,
		prep.userMedia,
		prep.channel,
	), nil
}

// cachedCompressHistory returns the compressed history for this request,
// using a per-session cache keyed by sessionKey + ":" + historyLen + ":" + maxTokens.
// History only grows monotonically within a session, so the length is sufficient
// to detect stale entries; the maxTokens key handles per-provider differences.
func (a *Agent) cachedCompressHistory(cm *ContextManager, prep preparedInputs) []models.Message {
	if prep.sessionKey == "" || len(prep.history) == 0 {
		return cm.CompressHistory(prep.history)
	}

	key := fmt.Sprintf("%s:%d:%d", prep.sessionKey, len(prep.history), cm.maxContextTokens)
	if cached, ok := a.historyCache.get(key); ok {
		return cached
	}

	compressed := cm.CompressHistory(prep.history)
	a.historyCache.set(key, compressed)
	return compressed
}

func (a *Agent) applyUserPromptPrefix(provider *providerRuntime, userInput string) string {
	prefix := a.userPromptPrefixForProvider(provider)
	if strings.TrimSpace(prefix) == "" {
		return userInput
	}

	trimmedInput := strings.TrimSpace(userInput)
	if trimmedInput == "" {
		return prefix
	}
	if strings.HasPrefix(trimmedInput, prefix) {
		return trimmedInput
	}

	sep := " "
	if strings.ContainsAny(string(prefix[len(prefix)-1]), " \n\t") {
		sep = ""
	}
	return prefix + sep + trimmedInput
}

func (a *Agent) userPromptPrefixForProvider(provider *providerRuntime) string {
	if provider == nil {
		return ""
	}
	if cfg := a.cfg.ProviderConfig(provider.name); cfg != nil {
		return cfg.UserPromptPrefix
	}
	return ""
}

func (a *Agent) getMaxTokens(provider *providerRuntime) int {
	maxTokens := a.cfg.MaxTokens
	if maxTokens <= 0 {
		maxTokens = defaultMaxContextTokens
	}

	if provider != nil && provider.name.IsOllama() {
		if cfg := a.cfg.ProviderConfig(provider.name); cfg != nil && cfg.NumCtx > 0 && maxTokens > cfg.NumCtx {
			return cfg.NumCtx
		}
	}
	return maxTokens
}

// prepareUserInput normalizes media inputs and merges transcriptions and PDF
// extractions into the final user text.
func (a *Agent) prepareUserInput(ctx context.Context, req *models.ChatRequest) (string, []models.MessageMedia, error) {
	userText := strings.TrimSpace(req.Text)
	if len(req.Media) == 0 {
		return userText, nil, nil
	}

	normalized, err := normalizeMediaInputs(ctx, req.Media)
	if err != nil {
		return "", nil, err
	}

	images, transcriptions, pdfTexts, pdfWarnings, err := a.categorizeMedia(ctx, normalized)
	if err != nil {
		return "", nil, err
	}

	merged := mergeTranscriptions(userText, transcriptions)
	merged = mergePDFExtractions(merged, pdfTexts, pdfWarnings)
	return merged, images, nil
}

// categorizeMedia splits normalized media items into images, audio transcriptions,
// and PDF extractions. Returns an error only for hard audio transcription failures.
func (a *Agent) categorizeMedia(
	ctx context.Context,
	normalized []models.MessageMedia,
) (images []models.MessageMedia, transcriptions, pdfTexts, pdfWarnings []string, err error) {
	images = make([]models.MessageMedia, 0, len(normalized))
	transcriptions = make([]string, 0, 1)
	pdfTexts = make([]string, 0, 1)
	pdfWarnings = make([]string, 0, 1)

	for _, media := range normalized {
		switch media.Type {
		case mediaTypeImage:
			images = append(images, media)

		case mediaTypeAudio:
			text, transcribeErr := a.transcribeAudio(ctx, media)
			if transcribeErr != nil {
				err = transcribeErr
				return
			}
			if t := strings.TrimSpace(text); t != "" {
				transcriptions = append(transcriptions, t)
			}

		case mediaTypeDocument:
			text, extractErr := extractPDFText(media.Data)
			if extractErr != nil {
				pdfWarnings = append(pdfWarnings, "Nao consegui ler o texto do PDF anexado.")
				continue
			}
			if t := strings.TrimSpace(text); t != "" {
				pdfTexts = append(pdfTexts, t)
			} else {
				pdfWarnings = append(pdfWarnings, "PDF anexado sem texto legivel.")
			}
		}
	}
	return
}
