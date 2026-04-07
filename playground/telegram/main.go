package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	tgbot "github.com/go-telegram/bot"
	tgmodels "github.com/go-telegram/bot/models"
	"github.com/joho/godotenv"
	"github.com/raykavin/nexus/internal/models"
)

// Constants

const (
	defaultServerURL      = "http://localhost:3000"
	defaultPollTimeoutSec = 30
	defaultRequestTimeout = 20 * time.Minute
	defaultTypingInterval = 4 * time.Second
	defaultInitialData    = `{}`
	telegramMessageLimit  = 4096
	telegramMediaMaxBytes = 20 << 20 // 20 MB
)

var (
	errMissingToken       = errors.New("telegram bot token not provided")
	errInvalidInitialData = errors.New("initial_data must be a valid JSON object")
)

// Config

type config struct {
	TelegramToken string
	ServerURL     string
	PollTimeout   int
	InitialData   string
	TTS           bool
	HistoryFile   string
}

func loadConfig() (config, error) {
	var cfg config
	flag.StringVar(&cfg.TelegramToken, "token", "", "Telegram bot token (or TELEGRAM_BOT_TOKEN env var)")
	flag.StringVar(&cfg.ServerURL, "server", defaultServerURL, "Chat API base URL")
	flag.IntVar(&cfg.PollTimeout, "poll-timeout", defaultPollTimeoutSec, "getUpdates timeout in seconds")
	flag.StringVar(&cfg.InitialData, "initial-data", defaultInitialData, "Initial payload sent in history[0].input")
	flag.BoolVar(&cfg.TTS, "tts", false, "Forwards tts=true to the API")
	flag.StringVar(&cfg.HistoryFile, "history-file", "", "Path to JSON file for persisting conversation history across restarts")
	flag.Parse()

	if strings.TrimSpace(cfg.TelegramToken) == "" {
		cfg.TelegramToken = strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN"))
	}
	if strings.TrimSpace(cfg.TelegramToken) == "" {
		return cfg, errMissingToken
	}
	if strings.TrimSpace(cfg.ServerURL) == "" {
		return cfg, errors.New("server cannot be empty")
	}
	if cfg.PollTimeout <= 0 {
		cfg.PollTimeout = defaultPollTimeoutSec
	}
	if err := validateInitialData(cfg.InitialData); err != nil {
		return cfg, err
	}
	return cfg, nil
}

func validateInitialData(raw string) error {
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return fmt.Errorf("%w: %v", errInvalidInitialData, err)
	}
	return nil
}

// App

type app struct {
	cfg     config
	tg      *tgbot.Bot
	chatAPI *chatAPI

	historyMu sync.Mutex
	history   map[int64][]models.HistoryItem
}

func newApp(cfg config) *app {
	return &app{
		cfg: cfg,
		chatAPI: &chatAPI{
			baseURL: strings.TrimRight(cfg.ServerURL, "/"),
			http:    &http.Client{Timeout: defaultRequestTimeout},
		},
		history: make(map[int64][]models.HistoryItem),
	}
}

// Entry point

func main() {
	godotenv.Load()

	cfg, err := loadConfig()
	if err != nil {
		fail(err)
	}

	a := newApp(cfg)
	a.loadHistoryFromFile()

	tg, err := tgbot.New(cfg.TelegramToken,
		tgbot.WithDefaultHandler(a.onUpdate),
		tgbot.WithHTTPClient(time.Duration(cfg.PollTimeout)*time.Second, a.chatAPI.http),
		tgbot.WithAllowedUpdates(tgbot.AllowedUpdates{tgmodels.AllowedUpdateMessage}),
		tgbot.WithErrorsHandler(func(err error) { fmt.Printf("telegram error: %v\n", err) }),
	)
	if err != nil {
		fail(fmt.Errorf("failed to create Telegram bot: %w", err))
	}
	a.tg = tg

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	fmt.Printf("Running telegram handler | server=%s\n", cfg.ServerURL)
	a.tg.Start(ctx)
}

// Event handling

func (a *app) onUpdate(ctx context.Context, _ *tgbot.Bot, update *tgmodels.Update) {
	if update == nil || update.Message == nil {
		return
	}

	msg := update.Message
	reqCtx, cancel := context.WithTimeout(ctx, defaultRequestTimeout)
	defer cancel()

	if a.handleCommand(reqCtx, msg) {
		return
	}

	a.processChat(reqCtx, msg)
}

// handleCommand handles bot commands and returns true if the message was a command.
func (a *app) handleCommand(ctx context.Context, msg *tgmodels.Message) bool {
	welcomeMsg := "Bot connected. Send text, image, or audio and I will forward it to /chat.\n\n" +
		"Commands:\n/start - show this message\n/reset - reset conversation history"

	switch strings.TrimSpace(msg.Text) {
	case "/start":
		a.resetHistory(msg.Chat.ID)
		_, _ = a.sendMessage(ctx, msg.Chat.ID, msg.ID, welcomeMsg)
		return true
	case "/reset":
		a.resetHistory(msg.Chat.ID)
		_, _ = a.sendMessage(ctx, msg.Chat.ID, msg.ID,
			"Conversation history has been reset.")
		return true
	}
	return false
}

// processChat sends the message to the chat API and delivers the response.
func (a *app) processChat(ctx context.Context, msg *tgmodels.Message) {
	userText := strings.TrimSpace(msg.Text)
	if userText == "" {
		userText = strings.TrimSpace(msg.Caption)
	}

	media, err := a.extractRequestMedia(ctx, msg)
	if err != nil {
		_, _ = a.sendMessage(ctx, msg.Chat.ID, msg.ID,
			fmt.Sprint("Error processing Telegram media: ", err.Error()))
		return
	}
	if userText == "" && len(media) == 0 {
		_, _ = a.sendMessage(ctx, msg.Chat.ID, msg.ID,
			"Send text, image, or audio to continue.")
		return
	}

	req := &models.ChatRequest{
		History: a.getHistory(msg.Chat.ID),
		Text:    userText,
		Media:   media,
		TTS:     a.cfg.TTS,
		Channel: "telegram",
	}

	stopTyping := a.startTypingIndicator(ctx, msg.Chat.ID)
	resp, err := a.chatAPI.Chat(ctx, req)
	stopTyping()

	if err != nil {
		_, _ = a.sendMessage(ctx, msg.Chat.ID, msg.ID,
			fmt.Sprint("Error calling chat API: ", err.Error()))
		return
	}

	output := strings.TrimSpace(resp.Output)
	if output == "" {
		output = "Could not generate a response."
	}

	a.appendTurn(msg.Chat.ID, historyInputForTurn(userText, media), output)

	if err := a.sendTextInChunks(ctx, msg.Chat.ID, msg.ID, output); err != nil {
		fmt.Printf("error sending response (chat=%d): %v\n", msg.Chat.ID, err)
	}

	fmt.Printf("chat=%d latency=%dms cache_hit=%v rag_used=%v tools=%d\n",
		msg.Chat.ID, resp.LatencyMs, resp.CacheHit, resp.RAGUsed, len(resp.ToolCalls),
	)
}

// Typing indicator

func (a *app) startTypingIndicator(ctx context.Context, chatID int64) func() {
	typingCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})

	go func() {
		defer close(done)
		_ = a.sendTyping(typingCtx, chatID)

		ticker := time.NewTicker(defaultTypingInterval)
		defer ticker.Stop()

		for {
			select {
			case <-typingCtx.Done():
				return
			case <-ticker.C:
				_ = a.sendTyping(typingCtx, chatID)
			}
		}
	}()

	return func() {
		cancel()
		<-done
	}
}

func (a *app) sendTyping(ctx context.Context, chatID int64) error {
	_, err := a.tg.SendChatAction(ctx, &tgbot.SendChatActionParams{
		ChatID: chatID,
		Action: tgmodels.ChatActionTyping,
	})
	return err
}

// Messaging

func (a *app) sendMessage(ctx context.Context, chatID int64, replyTo int, text string) (*tgmodels.Message, error) {
	params := &tgbot.SendMessageParams{
		ChatID:    chatID,
		Text:      normalizeText(text, telegramMessageLimit),
		ParseMode: tgmodels.ParseModeMarkdownV1,
	}
	if replyTo > 0 {
		params.ReplyParameters = &tgmodels.ReplyParameters{
			MessageID:                replyTo,
			AllowSendingWithoutReply: true,
		}
	}
	msg, err := a.tg.SendMessage(ctx, params)
	if err != nil {
		// Telegram rejects malformed Markdown (e.g. unbalanced * or _).
		// Fall back to plain text so the message is always delivered.
		params.ParseMode = ""
		return a.tg.SendMessage(ctx, params)
	}
	return msg, nil
}

func (a *app) sendTextInChunks(ctx context.Context, chatID int64, replyTo int, text string) error {
	chunks := splitMessage(text, telegramMessageLimit)
	if len(chunks) == 0 {
		chunks = []string{"Could not generate a response."}
	}
	for i, chunk := range chunks {
		// Only reply-to on the first chunk.
		reply := 0
		if i == 0 {
			reply = replyTo
		}
		if _, err := a.sendMessage(ctx, chatID, reply, chunk); err != nil {
			return err
		}
	}
	return nil
}

// Text helpers

// normalizeText trims the text and truncates it to limit runes if necessary.
func normalizeText(text string, limit int) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return "..."
	}
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return strings.TrimSpace(string(runes[:limit-3])) + "..."
}

func splitMessage(text string, limit int) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if limit <= 0 {
		limit = telegramMessageLimit
	}

	runes := []rune(text)
	if len(runes) <= limit {
		return []string{text}
	}

	chunks := make([]string, 0, len(runes)/limit+1)
	for len(runes) > 0 {
		if len(runes) <= limit {
			if chunk := strings.TrimSpace(string(runes)); chunk != "" {
				chunks = append(chunks, chunk)
			}
			break
		}
		idx := bestSplitIndex(runes, limit)
		if chunk := strings.TrimSpace(string(runes[:idx])); chunk != "" {
			chunks = append(chunks, chunk)
		}
		runes = runes[idx:]
	}
	return chunks
}

func bestSplitIndex(runes []rune, limit int) int {
	for i := limit; i > limit/2; i-- {
		if runes[i-1] == '\n' || runes[i-1] == ' ' {
			return i
		}
	}
	return limit
}

// History management

func (a *app) getHistory(chatID int64) []models.HistoryItem {
	a.historyMu.Lock()
	defer a.historyMu.Unlock()

	if _, ok := a.history[chatID]; !ok {
		a.history[chatID] = a.freshHistory(chatID)
	}
	return cloneHistory(a.history[chatID])
}

func (a *app) appendTurn(chatID int64, input, output string) {
	a.historyMu.Lock()
	if _, ok := a.history[chatID]; !ok {
		a.history[chatID] = a.freshHistory(chatID)
	}
	a.history[chatID] = append(a.history[chatID], models.HistoryItem{Input: input, Output: output})
	a.historyMu.Unlock()
	a.saveHistoryToFile()
}

func (a *app) resetHistory(chatID int64) {
	a.historyMu.Lock()
	a.history[chatID] = a.freshHistory(chatID)
	a.historyMu.Unlock()
	a.saveHistoryToFile()
}

// freshHistory creates the initial history entry for a chat session.
// The chatID is embedded in the JSON so each user gets a unique sessionKey
// on the server side, preventing historyCache and respCache collisions between
// different users that would otherwise share the same key when initialData = "{}".
func (a *app) freshHistory(chatID int64) []models.HistoryItem {
	var m map[string]any
	if err := json.Unmarshal([]byte(a.cfg.InitialData), &m); err != nil {
		m = make(map[string]any)
	}
	m["chat_id"] = strconv.FormatInt(chatID, 10)
	b, _ := json.Marshal(m)
	return []models.HistoryItem{{Input: string(b), Output: ""}}
}

// loadHistoryFromFile restores persisted conversation history from disk.
// Silently returns when the file is absent or the path is unconfigured.
func (a *app) loadHistoryFromFile() {
	if a.cfg.HistoryFile == "" {
		return
	}
	data, err := os.ReadFile(a.cfg.HistoryFile)
	if err != nil {
		return
	}
	var raw map[string][]models.HistoryItem
	if err := json.Unmarshal(data, &raw); err != nil {
		fmt.Printf("warning: could not parse history file %s: %v\n", a.cfg.HistoryFile, err)
		return
	}
	a.historyMu.Lock()
	defer a.historyMu.Unlock()
	for k, v := range raw {
		chatID, err := strconv.ParseInt(k, 10, 64)
		if err != nil {
			continue
		}
		a.history[chatID] = v
	}
	fmt.Printf("Loaded history for %d chat(s) from %s\n", len(raw), a.cfg.HistoryFile)
}

// saveHistoryToFile persists the current in-memory history map to disk using
// an atomic write (write to .tmp then rename) to avoid partial writes on crash.
func (a *app) saveHistoryToFile() {
	if a.cfg.HistoryFile == "" {
		return
	}
	a.historyMu.Lock()
	raw := make(map[string][]models.HistoryItem, len(a.history))
	for k, v := range a.history {
		raw[strconv.FormatInt(k, 10)] = cloneHistory(v)
	}
	a.historyMu.Unlock()

	data, err := json.Marshal(raw)
	if err != nil {
		return
	}
	tmp := a.cfg.HistoryFile + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		fmt.Printf("warning: could not write history file %s: %v\n", tmp, err)
		return
	}
	if err := os.Rename(tmp, a.cfg.HistoryFile); err != nil {
		fmt.Printf("warning: could not rename history file: %v\n", err)
	}
}

func cloneHistory(in []models.HistoryItem) []models.HistoryItem {
	out := make([]models.HistoryItem, len(in))
	copy(out, in)
	return out
}

func historyInputForTurn(text string, media []models.MediaInput) string {
	text = strings.TrimSpace(text)
	if len(media) == 0 {
		return text
	}

	labels := make([]string, 0, len(media))
	for _, item := range media {
		if t := strings.TrimSpace(item.Type); t != "" {
			labels = append(labels, t)
		}
	}
	if len(labels) == 0 {
		labels = append(labels, "media")
	}

	mediaInfo := "[media: " + strings.Join(labels, ", ") + "]"
	if text == "" {
		return mediaInfo
	}
	return text + "\n" + mediaInfo
}

// Chat API client

type chatAPI struct {
	baseURL string
	http    *http.Client
}

type chatResponse struct {
	Output    string
	ToolCalls []models.ToolCallLog
	LatencyMs int64
	RAGUsed   bool
	CacheHit  bool
}

func (c *chatAPI) Chat(ctx context.Context, req *models.ChatRequest) (*chatResponse, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("failed to serialize chat request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("failed to create /chat request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("failed to call /chat: %w", err)
	}
	defer resp.Body.Close()

	rawResp, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read /chat response: %w", err)
	}

	var parsed models.ChatResponse
	if err := json.Unmarshal(rawResp, &parsed); err != nil {
		return nil, fmt.Errorf("failed to parse /chat response (%d): %s",
			resp.StatusCode, strings.TrimSpace(string(rawResp)))
	}
	if resp.StatusCode >= http.StatusBadRequest {
		if parsed.Error != nil {
			return nil, fmt.Errorf("chat API error status %d: %s", resp.StatusCode, *parsed.Error)
		}
		return nil, fmt.Errorf("chat API error status %d: %s",
			resp.StatusCode, strings.TrimSpace(string(rawResp)))
	}

	return &chatResponse{
		Output:    parsed.Output,
		ToolCalls: parsed.ToolCalls,
		LatencyMs: parsed.Latency,
		RAGUsed:   parsed.RAGUsed,
		CacheHit:  parsed.CacheHit,
	}, nil
}

// Media extraction

func (a *app) extractRequestMedia(ctx context.Context, msg *tgmodels.Message) ([]models.MediaInput, error) {
	if msg == nil {
		return nil, nil
	}

	type mediaCandidate struct {
		fileID    string
		mediaType string
		mimeHint  string
		nameHint  string
	}

	var candidates []mediaCandidate

	if len(msg.Photo) > 0 {
		best := pickLargestPhoto(msg.Photo)
		candidates = append(candidates, mediaCandidate{
			fileID:    best.FileID,
			mediaType: "image",
		})
	}
	if msg.Voice != nil {
		candidates = append(candidates, mediaCandidate{
			fileID:    msg.Voice.FileID,
			mediaType: "audio",
			mimeHint:  msg.Voice.MimeType,
			nameHint:  "telegram_voice.ogg",
		})
	}
	if msg.Audio != nil {
		candidates = append(candidates, mediaCandidate{
			fileID:    msg.Audio.FileID,
			mediaType: "audio",
			mimeHint:  msg.Audio.MimeType,
			nameHint:  msg.Audio.FileName,
		})
	}

	media := make([]models.MediaInput, 0, len(candidates))
	for _, c := range candidates {
		item, err := a.downloadMedia(ctx, c.fileID, c.mediaType, c.mimeHint, c.nameHint)
		if err != nil {
			return nil, err
		}
		media = append(media, item)
	}
	return media, nil
}

func pickLargestPhoto(photos []tgmodels.PhotoSize) tgmodels.PhotoSize {
	best := photos[0]
	bestPixels := best.Width * best.Height
	for _, p := range photos[1:] {
		pixels := p.Width * p.Height
		if p.FileSize > best.FileSize || (p.FileSize == best.FileSize && pixels > bestPixels) {
			best = p
			bestPixels = pixels
		}
	}
	return best
}

func (a *app) downloadMedia(
	ctx context.Context,
	fileID, mediaType, mimeHint, nameHint string,
) (models.MediaInput, error) {
	data, mimeType, fileName, err := a.downloadTelegramFile(ctx, fileID)
	if err != nil {
		return models.MediaInput{}, err
	}

	if hint := strings.TrimSpace(mimeHint); hint != "" {
		mimeType = hint
	}
	if strings.TrimSpace(fileName) == "" {
		if hint := strings.TrimSpace(nameHint); hint != "" {
			fileName = hint
		}
	}

	return models.MediaInput{
		Type:     mediaType,
		Data:     base64.StdEncoding.EncodeToString(data),
		MIMEType: mimeType,
		Name:     fileName,
	}, nil
}

func (a *app) downloadTelegramFile(ctx context.Context, fileID string) ([]byte, string, string, error) {
	fileID = strings.TrimSpace(fileID)
	if fileID == "" {
		return nil, "", "", errors.New("file_id is empty")
	}

	file, err := a.tg.GetFile(ctx, &tgbot.GetFileParams{FileID: fileID})
	if err != nil {
		return nil, "", "", fmt.Errorf("failed to fetch Telegram file metadata: %w", err)
	}
	if file == nil || strings.TrimSpace(file.FilePath) == "" {
		return nil, "", "", errors.New("Telegram file has empty file_path")
	}

	link := a.tg.FileDownloadLink(file)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, "", "", fmt.Errorf("failed to create Telegram file download request: %w", err)
	}

	resp, err := a.chatAPI.http.Do(httpReq)
	if err != nil {
		return nil, "", "", fmt.Errorf("failed to download Telegram file: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, "", "", fmt.Errorf("download retornou status %d", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, telegramMediaMaxBytes+1))
	if err != nil {
		return nil, "", "", fmt.Errorf("failed to read Telegram file: %w", err)
	}
	if len(data) > telegramMediaMaxBytes {
		return nil, "", "", fmt.Errorf("Telegram file exceeds limit of %d bytes", telegramMediaMaxBytes)
	}

	mimeType := strings.TrimSpace(resp.Header.Get("Content-Type"))
	if mimeType == "" {
		mimeType = http.DetectContentType(data)
	}

	return data, strings.TrimSpace(mimeType), filepath.Base(file.FilePath), nil
}

// Utilities

func fail(err error) {
	fmt.Fprintf(os.Stderr, "error: %v\n", err)
	os.Exit(1)
}
