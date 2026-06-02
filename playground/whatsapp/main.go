package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/joho/godotenv"
	"github.com/mdp/qrterminal/v3"
	"github.com/raykavin/nexus/internal/models"
	"go.mau.fi/whatsmeow"
	waProto "go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store/sqlstore"
	waTypes "go.mau.fi/whatsmeow/types"
	waEvents "go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
	"google.golang.org/protobuf/proto"

	_ "modernc.org/sqlite"
)

// Constants

const (
	defaultServerURL      = "http://localhost:3000"
	defaultRequestTimeout = 20 * time.Minute
	defaultTypingInterval = 4 * time.Second
	defaultInitialData    = `{"protocol":"whatsapp","name":"WhatsApp User","phone":""}`
	defaultDBPath         = "whatsapp.db"
	defaultDBDialect      = "sqlite"
	whatsappMediaMaxBytes = 20 << 20 // 20 MB
	whatsappMessageLimit  = 4000
)

var errInvalidInitialData = errors.New("initial_data must be a valid JSON object")

// Config
type config struct {
	ServerURL   string
	InitialData string
	DBPath      string
	TTS         bool
}

func loadConfig() (config, error) {
	var cfg config
	flag.StringVar(&cfg.ServerURL, "server", defaultServerURL, "Chat API base URL")
	flag.StringVar(&cfg.InitialData, "initial-data", defaultInitialData, "Initial payload sent in history[0].input")
	flag.StringVar(&cfg.DBPath, "db", defaultDBPath, "Path to WhatsApp session SQLite file")
	flag.BoolVar(&cfg.TTS, "tts", false, "Forwards tts=true to the API")
	flag.Parse()

	if strings.TrimSpace(cfg.ServerURL) == "" {
		return cfg, errors.New("server cannot be empty")
	}
	if err := validateInitialData(cfg.InitialData); err != nil {
		return cfg, err
	}
	if strings.TrimSpace(cfg.DBPath) == "" {
		return cfg, errors.New("db cannot be empty")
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
	wa      *whatsmeow.Client
	chatAPI *chatAPI

	historyMu sync.Mutex
	history   map[string][]models.HistoryItem
}

func newApp(cfg config, wa *whatsmeow.Client) *app {
	return &app{
		cfg: cfg,
		chatAPI: &chatAPI{
			baseURL: strings.TrimRight(cfg.ServerURL, "/"),
			http:    &http.Client{Timeout: defaultRequestTimeout},
		},
		wa:      wa,
		history: make(map[string][]models.HistoryItem),
	}
}

// Entry point

func main() {
	godotenv.Load()

	cfg, err := loadConfig()
	if err != nil {
		fail(err)
	}

	ctx := context.Background()

	dbURI, err := buildSQLiteURI(cfg.DBPath)
	if err != nil {
		fail(err)
	}

	rawDB, err := sql.Open(defaultDBDialect, dbURI)
	if err != nil {
		fail(fmt.Errorf("failed to open WhatsApp sqlite database: %w", err))
	}
	rawDB.SetMaxOpenConns(1)
	rawDB.SetMaxIdleConns(1)

	storeContainer := sqlstore.NewWithDB(
		rawDB,
		defaultDBDialect,
		waLog.Stdout("wa-db", "ERROR", true),
	)
	if err := storeContainer.Upgrade(ctx); err != nil {
		fail(fmt.Errorf("failed to initialize WhatsApp store: %w", err))
	}
	if err := rawDB.PingContext(ctx); err != nil {
		fail(fmt.Errorf("failed to validate WhatsApp sqlite database: %w", err))
	}
	defer storeContainer.Close()

	deviceStore, err := storeContainer.GetFirstDevice(ctx)
	if err != nil {
		fail(fmt.Errorf("failed to load WhatsApp session: %w", err))
	}

	waClient := whatsmeow.NewClient(deviceStore, waLog.Stdout("wa-client", "ERROR", true))
	a := newApp(cfg, waClient)
	waClient.AddEventHandler(a.onEvent)

	if err := connectWhatsApp(ctx, waClient); err != nil {
		fail(err)
	}

	fmt.Printf("Running whatsapp handler | server=%s\n", cfg.ServerURL)

	sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-sigCtx.Done()

	waClient.Disconnect()
}

// connectWhatsApp handles both first-time QR pairing and session reconnection.
func connectWhatsApp(ctx context.Context, client *whatsmeow.Client) error {
	if client.Store.ID != nil {
		if err := client.Connect(); err != nil {
			return fmt.Errorf("failed to reconnect WhatsApp Web session: %w", err)
		}
		return nil
	}

	qrChan, err := client.GetQRChannel(ctx)
	if err != nil {
		return fmt.Errorf("failed to initialize QR channel: %w", err)
	}
	if err := client.Connect(); err != nil {
		return fmt.Errorf("failed to connect to WhatsApp Web: %w", err)
	}

	fmt.Println("Scan the QR code with WhatsApp on your phone:")
	for evt := range qrChan {
		switch evt.Event {
		case whatsmeow.QRChannelEventCode:
			qrterminal.GenerateWithConfig(evt.Code, qrterminal.Config{
				Level:      qrterminal.L,
				Writer:     os.Stdout,
				HalfBlocks: true,
				QuietZone:  0,
			})
		case "success":
			fmt.Println("Pairing completed.")
		default:
			fmt.Printf("login event: %s\n", evt.Event)
		}
	}
	return nil
}

// Event handling

func (a *app) onEvent(evt any) {
	switch event := evt.(type) {
	case *waEvents.Message:
		go a.handleIncomingMessage(event)
	case *waEvents.LoggedOut:
		fmt.Printf("WhatsApp session logged out: %s\n", event.Reason)
	}
}

func (a *app) handleIncomingMessage(evt *waEvents.Message) {
	if evt == nil || evt.Message == nil || evt.Info.IsFromMe {
		return
	}
	if evt.Message.GetProtocolMessage() != nil {
		return
	}

	chatJID := evt.Info.Chat
	chatKey := chatJID.String()
	if strings.TrimSpace(chatKey) == "" {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), defaultRequestTimeout)
	defer cancel()

	userText := strings.TrimSpace(extractMessageText(evt.Message))
	media, err := a.extractRequestMedia(ctx, evt.Message)
	if err != nil {
		_ = a.sendMessage(ctx, chatJID, "Error processing WhatsApp media: "+err.Error())
		return
	}
	if userText == "" && len(media) == 0 {
		_ = a.sendMessage(ctx, chatJID, "Send text, image, or audio to continue.")
		return
	}

	if a.handleCommand(ctx, chatJID, chatKey, userText) {
		return
	}

	a.processChat(ctx, chatJID, chatKey, userText, media)
}

// handleCommand processes bot commands and returns true if the message was a command.
func (a *app) handleCommand(ctx context.Context, chat waTypes.JID, chatKey, text string) bool {
	const welcomeMsg = "Bot connected. Send text, image, or audio and I will forward it to /chat.\n\n" +
		"Commands:\n/start - show this message\n/reset - reset conversation history"

	switch strings.ToLower(strings.TrimSpace(text)) {
	case "/start":
		a.resetHistory(chatKey)
		_ = a.sendMessage(ctx, chat, welcomeMsg)
		return true
	case "/reset":
		a.resetHistory(chatKey)
		_ = a.sendMessage(ctx, chat, "Conversation history has been reset.")
		return true
	}
	return false
}

// processChat sends the message to the chat API and delivers the response.
func (a *app) processChat(
	ctx context.Context,
	chat waTypes.JID,
	chatKey, userText string,
	media []models.MediaInput,
) {
	req := &models.ChatRequest{
		History: a.getHistory(chatKey),
		Text:    userText,
		Media:   media,
		TTS:     a.cfg.TTS,
		Channel: "whatsapp",
	}

	stopTyping := a.startTypingIndicator(ctx, chat)
	resp, err := a.chatAPI.Chat(ctx, req)
	stopTyping()

	if err != nil {
		_ = a.sendMessage(ctx, chat, "Error calling chat API: "+err.Error())
		return
	}

	output := strings.TrimSpace(resp.Output)
	if output == "" {
		output = "Could not generate a response."
	}

	a.appendTurn(chatKey, historyInputForTurn(userText, media), output)

	if err := a.sendTextInChunks(ctx, chat, output); err != nil {
		fmt.Printf("error sending response (chat=%s): %v\n", chatKey, err)
	}

	fmt.Printf("chat=%s latency=%dms cache_hit=%v rag_used=%v tools=%d\n",
		chatKey, resp.LatencyMs, resp.CacheHit, resp.RAGUsed, len(resp.ToolCalls),
	)
}

// Typing indicator

func (a *app) startTypingIndicator(ctx context.Context, chat waTypes.JID) func() {
	typingCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})

	go func() {
		defer close(done)
		_ = a.sendTyping(typingCtx, chat)

		ticker := time.NewTicker(defaultTypingInterval)
		defer ticker.Stop()

		for {
			select {
			case <-typingCtx.Done():
				return
			case <-ticker.C:
				_ = a.sendTyping(typingCtx, chat)
			}
		}
	}()

	return func() {
		cancel()
		<-done
		pauseCtx, pauseCancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer pauseCancel()
		_ = a.wa.SendChatPresence(pauseCtx, chat, waTypes.ChatPresencePaused, waTypes.ChatPresenceMediaText)
	}
}

func (a *app) sendTyping(ctx context.Context, chat waTypes.JID) error {
	return a.wa.SendChatPresence(ctx, chat, waTypes.ChatPresenceComposing, waTypes.ChatPresenceMediaText)
}

// Messaging

func (a *app) sendMessage(ctx context.Context, chat waTypes.JID, text string) error {
	_, err := a.wa.SendMessage(ctx, chat, &waProto.Message{
		Conversation: proto.String(normalizeWhatsAppText(text)),
	})
	return err
}

func (a *app) sendTextInChunks(ctx context.Context, chat waTypes.JID, text string) error {
	chunks := splitMessage(text, whatsappMessageLimit)
	if len(chunks) == 0 {
		chunks = []string{"Could not generate a response."}
	}
	for _, chunk := range chunks {
		if err := a.sendMessage(ctx, chat, chunk); err != nil {
			return err
		}
	}
	return nil
}

func normalizeWhatsAppText(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return "..."
	}
	runes := []rune(text)
	if len(runes) <= whatsappMessageLimit {
		return text
	}
	return strings.TrimSpace(string(runes[:whatsappMessageLimit-3])) + "..."
}

func splitMessage(text string, limit int) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if limit <= 0 {
		limit = whatsappMessageLimit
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

// Message text extraction

func extractMessageText(msg *waProto.Message) string {
	if msg == nil {
		return ""
	}
	candidates := []string{
		msg.GetConversation(),
		msg.GetExtendedTextMessage().GetText(),
		msg.GetImageMessage().GetCaption(),
		msg.GetVideoMessage().GetCaption(),
		msg.GetDocumentMessage().GetCaption(),
	}
	for _, c := range candidates {
		if t := strings.TrimSpace(c); t != "" {
			return t
		}
	}
	return ""
}

// Media extraction

func (a *app) extractRequestMedia(ctx context.Context, msg *waProto.Message) ([]models.MediaInput, error) {
	if msg == nil {
		return nil, nil
	}

	type mediaCandidate struct {
		downloadable whatsmeow.DownloadableMessage
		mediaType    string
		mimeHint     string
		nameHint     string
		baseName     string
	}

	var candidates []mediaCandidate

	if img := msg.GetImageMessage(); img != nil {
		candidates = append(candidates, mediaCandidate{
			downloadable: img,
			mediaType:    "image",
			mimeHint:     img.GetMimetype(),
			baseName:     "whatsapp_image",
		})
	}
	if audio := msg.GetAudioMessage(); audio != nil {
		candidates = append(candidates, mediaCandidate{
			downloadable: audio,
			mediaType:    "audio",
			mimeHint:     audio.GetMimetype(),
			baseName:     "whatsapp_audio",
		})
	}
	if doc := msg.GetDocumentMessage(); doc != nil {
		mimeType := normalizeMIME(doc.GetMimetype())
		if mediaType := mediaTypeFromMIME(mimeType); mediaType != "" {
			candidates = append(candidates, mediaCandidate{
				downloadable: doc,
				mediaType:    mediaType,
				mimeHint:     mimeType,
				nameHint:     doc.GetFileName(),
				baseName:     "whatsapp_document",
			})
		}
	}

	media := make([]models.MediaInput, 0, len(candidates))
	for _, c := range candidates {
		item, err := a.downloadMedia(ctx, c.downloadable, c.mediaType, c.mimeHint, c.nameHint, c.baseName)
		if err != nil {
			return nil, err
		}
		media = append(media, item)
	}
	return media, nil
}

func (a *app) downloadMedia(
	ctx context.Context,
	downloadable whatsmeow.DownloadableMessage,
	mediaType, mimeHint, nameHint, defaultBaseName string,
) (models.MediaInput, error) {
	data, err := a.wa.Download(ctx, downloadable)
	if err != nil {
		return models.MediaInput{}, fmt.Errorf("failed to download WhatsApp media: %w", err)
	}
	if len(data) == 0 {
		return models.MediaInput{}, errors.New("WhatsApp media is empty")
	}
	if len(data) > whatsappMediaMaxBytes {
		return models.MediaInput{}, fmt.Errorf("WhatsApp file exceeds limit of %d bytes", whatsappMediaMaxBytes)
	}

	mimeType := normalizeMIME(mimeHint)
	if mimeType == "" {
		mimeType = normalizeMIME(http.DetectContentType(data))
	}

	fileName := strings.TrimSpace(nameHint)
	if fileName == "" {
		ext := extensionFromMIME(mimeType)
		if ext == "" {
			ext = defaultExtensionForType(mediaType)
		}
		fileName = defaultBaseName + ext
	}

	return models.MediaInput{
		Type:     mediaType,
		Data:     base64.StdEncoding.EncodeToString(data),
		MIMEType: mimeType,
		Name:     fileName,
	}, nil
}

// MIME helpers

func normalizeMIME(mimeType string) string {
	mimeType = strings.ToLower(strings.TrimSpace(mimeType))
	if idx := strings.Index(mimeType, ";"); idx >= 0 {
		mimeType = strings.TrimSpace(mimeType[:idx])
	}
	return mimeType
}

func mediaTypeFromMIME(mimeType string) string {
	switch {
	case strings.HasPrefix(mimeType, "image/"):
		return "image"
	case strings.HasPrefix(mimeType, "audio/"):
		return "audio"
	default:
		return ""
	}
}

// mimeToExtension maps MIME types to file extensions for WhatsApp media.
var mimeToExtension = map[string]string{
	"image/jpeg":  ".jpg",
	"image/jpg":   ".jpg",
	"image/png":   ".png",
	"image/webp":  ".webp",
	"image/gif":   ".gif",
	"audio/ogg":   ".ogg",
	"audio/opus":  ".ogg",
	"audio/mpeg":  ".mp3",
	"audio/wav":   ".wav",
	"audio/x-wav": ".wav",
	"audio/mp4":   ".m4a",
	"audio/webm":  ".webm",
}

func extensionFromMIME(mimeType string) string {
	return mimeToExtension[normalizeMIME(mimeType)]
}

func defaultExtensionForType(mediaType string) string {
	switch strings.ToLower(strings.TrimSpace(mediaType)) {
	case "image":
		return ".jpg"
	case "audio":
		return ".ogg"
	default:
		return ".bin"
	}
}

// History management

func (a *app) getHistory(chatKey string) []models.HistoryItem {
	a.historyMu.Lock()
	defer a.historyMu.Unlock()

	if _, ok := a.history[chatKey]; !ok {
		a.history[chatKey] = a.freshHistory()
	}
	return cloneHistory(a.history[chatKey])
}

func (a *app) appendTurn(chatKey, input, output string) {
	a.historyMu.Lock()
	defer a.historyMu.Unlock()

	if _, ok := a.history[chatKey]; !ok {
		a.history[chatKey] = a.freshHistory()
	}
	a.history[chatKey] = append(a.history[chatKey], models.HistoryItem{Input: input, Output: output})
}

func (a *app) resetHistory(chatKey string) {
	a.historyMu.Lock()
	defer a.historyMu.Unlock()
	a.history[chatKey] = a.freshHistory()
}

func (a *app) freshHistory() []models.HistoryItem {
	return []models.HistoryItem{{Input: a.cfg.InitialData, Output: ""}}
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

	httpResp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("failed to call /chat: %w", err)
	}
	defer httpResp.Body.Close()

	rawResp, err := io.ReadAll(httpResp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read /chat response: %w", err)
	}

	var parsed models.ChatResponse
	if err := json.Unmarshal(rawResp, &parsed); err != nil {
		return nil, fmt.Errorf("failed to parse /chat response (%d): %s",
			httpResp.StatusCode, strings.TrimSpace(string(rawResp)))
	}
	if httpResp.StatusCode >= http.StatusBadRequest {
		if parsed.Error != nil {
			return nil, fmt.Errorf("chat API error status %d: %s", httpResp.StatusCode, *parsed.Error)
		}
		return nil, fmt.Errorf("chat API error status %d: %s",
			httpResp.StatusCode, strings.TrimSpace(string(rawResp)))
	}

	return &chatResponse{
		Output:    parsed.Output,
		ToolCalls: parsed.ToolCalls,
		LatencyMs: parsed.Latency,
		RAGUsed:   parsed.RAGUsed,
		CacheHit:  parsed.CacheHit,
	}, nil
}

// SQLite URI
func buildSQLiteURI(dbPath string) (string, error) {
	dbPath = strings.TrimSpace(dbPath)
	if dbPath == "" {
		return "", errors.New("db path is empty")
	}

	if !strings.HasPrefix(dbPath, "file:") {
		cleanPath := filepath.Clean(dbPath)
		if dir := filepath.Dir(cleanPath); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return "", fmt.Errorf("failed to create db directory: %w", err)
			}
		}
		dbPath = "file:" + cleanPath
	}

	u, err := url.Parse(dbPath)
	if err != nil {
		return "", fmt.Errorf("invalid sqlite dsn: %w", err)
	}

	query := u.Query()
	if !hasForeignKeysPragma(query["_pragma"]) {
		query.Add("_pragma", "foreign_keys(ON)")
	}
	if !hasPragma(query["_pragma"], "busy_timeout") {
		query.Add("_pragma", "busy_timeout(15000)")
	}
	if !hasPragma(query["_pragma"], "journal_mode") {
		query.Add("_pragma", "journal_mode(WAL)")
	}
	u.RawQuery = query.Encode()
	return u.String(), nil
}

func hasForeignKeysPragma(values []string) bool {
	return hasPragma(values, "foreign_keys")
}

func hasPragma(values []string, keyword string) bool {
	keyword = strings.ToLower(strings.TrimSpace(keyword))
	if keyword == "" {
		return false
	}
	for _, value := range values {
		normalized := strings.ToLower(strings.TrimSpace(value))
		if strings.Contains(normalized, keyword) {
			return true
		}
	}
	return false
}

// Utilities

func fail(err error) {
	fmt.Fprintf(os.Stderr, "error: %v\n", err)
	os.Exit(1)
}
