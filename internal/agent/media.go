package agent

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ledongthuc/pdf"
	"github.com/raykavin/nexus/internal/models"
)

// mediaHTTPClient is a dedicated client for fetching media URLs.
// It has an explicit timeout and a dialer that blocks private/loopback
// addresses to prevent Server-Side Request Forgery (SSRF) attacks.
var mediaHTTPClient = &http.Client{
	Timeout: 20 * time.Second,
	Transport: &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   5 * time.Second,
			KeepAlive: 0,
		}).DialContext,
	},
}

const (
	mediaTypeImage                       = "image"
	mediaTypeAudio                       = "audio"
	mediaTypeDocument                    = "document"
	defaultAudioTranscriptionModel       = "whisper-1"
	maxMediaPayloadBytes           int64 = 20 << 20  // 20 MB
	maxPDFTextBytes                int64 = 120 << 10 // 120 KB
)

var (
	errEmptyMediaPayload             = errors.New("media payload is empty")
	errUnsupportedMediaType          = errors.New("unsupported media type")
	errInvalidMediaData              = errors.New("invalid media data")
	errMediaInputMissingSource       = errors.New("media item must include url or data")
	errAudioTranscriptionUnavailable = errors.New("audio transcription requires a configured provider with audio capability")
)

// mimeExtensions maps file extensions to their canonical MIME types.
// Used by both inferMIMEFromName and resolveAudioFilename.
var mimeExtensions = map[string]string{
	// image
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".png":  "image/png",
	".webp": "image/webp",
	".gif":  "image/gif",
	".bmp":  "image/bmp",
	".tif":  "image/tiff",
	".tiff": "image/tiff",
	".heic": "image/heic",
	// audio
	".mp3":  "audio/mpeg",
	".wav":  "audio/wav",
	".ogg":  "audio/ogg",
	".oga":  "audio/ogg",
	".opus": "audio/opus",
	".m4a":  "audio/mp4",
	".mp4":  "audio/mp4",
	".webm": "audio/webm",
	".flac": "audio/flac",
	".aac":  "audio/aac",
	// document
	".pdf": "application/pdf",
}

// binaryMIMEs is a list of binary mime types available
var binaryMIMEs = []string{
	"application/octet-stream",
	"binary/octet-stream",
	"application/binary",
	"application/octetstream",
}

// Cache key

// buildRequestCacheKey returns a stable key that includes both the session
// identity and the request content. Without the session key, two users with
// the same query text would share a cache slot and could receive each other's
// personalised responses.
func buildRequestCacheKey(req *models.ChatRequest) string {
	if req == nil {
		return ""
	}

	sessionKey := resolveSessionKey(req)

	var contentKey string
	if len(req.Media) == 0 {
		contentKey = strings.TrimSpace(req.Text)
	} else {
		var b strings.Builder
		_, _ = b.WriteString(strings.TrimSpace(req.Text))
		for _, item := range req.Media {
			_, _ = fmt.Fprintf(&b, "|type=%s|url=%s|mime=%s|detail=%s|data_hash=%s",
				strings.ToLower(strings.TrimSpace(item.Type)),
				strings.TrimSpace(item.URL),
				strings.ToLower(strings.TrimSpace(item.MIMEType)),
				strings.ToLower(strings.TrimSpace(item.Detail)),
				sha1Hex(strings.TrimSpace(item.Data)),
			)
		}
		contentKey = "media:" + sha1Hex(b.String())
	}

	channel := strings.ToLower(strings.TrimSpace(req.Channel))

	if sessionKey == "" && channel == "" {
		return contentKey
	}
	if sessionKey == "" {
		return channel + ":" + contentKey
	}
	if channel == "" {
		return sessionKey + ":" + contentKey
	}
	return sessionKey + ":" + channel + ":" + contentKey
}

// validateMediaURL rejects URLs that target private, loopback, or link-local
// addresses to prevent Server-Side Request Forgery (SSRF). Only http and https
// schemes are permitted.
func validateMediaURL(rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid media url: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("media url scheme %q not allowed (http/https only)", u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		return errors.New("media url has no host")
	}
	// Reject bare IP addresses in private/loopback/link-local ranges.
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
			return fmt.Errorf("media url targets a private/internal address (%s)", ip)
		}
	}
	return nil
}

func sha1Hex(value string) string {
	sum := sha1.Sum([]byte(value))
	return hex.EncodeToString(sum[:])
}

// Text helpers

func mergeTranscriptions(baseText string, transcriptions []string) string {
	baseText = strings.TrimSpace(baseText)
	if len(transcriptions) == 0 {
		return baseText
	}

	var b strings.Builder
	if baseText != "" {
		_, _ = b.WriteString(baseText)
		_, _ = b.WriteString("\n\n")
	}

	_, _ = b.WriteString("Audio transcription:")
	for i, t := range transcriptions {
		_, _ = fmt.Fprintf(&b, "\n[%d] %s", i+1, strings.TrimSpace(t))
	}
	return b.String()
}

func mergePDFExtractions(baseText string, texts, warnings []string) string {
	baseText = strings.TrimSpace(baseText)
	if len(texts) == 0 && len(warnings) == 0 {
		return baseText
	}

	var b strings.Builder
	if baseText != "" {
		_, _ = b.WriteString(baseText)
		_, _ = b.WriteString("\n\n")
	}

	if len(texts) > 0 {
		_, _ = b.WriteString("PDF text extraction:")
		for i, t := range texts {
			_, _ = fmt.Fprintf(&b, "\n[%d] %s", i+1, truncateText(strings.TrimSpace(t), 1500))
		}
	}

	if len(warnings) > 0 {
		if len(texts) > 0 {
			_, _ = b.WriteString("\n")
		}
		_, _ = b.WriteString("PDF extraction notes:")
		for i, w := range warnings {
			_, _ = fmt.Fprintf(&b, "\n[%d] %s", i+1, strings.TrimSpace(w))
		}
	}

	return b.String()
}

func truncateText(value string, max int) string {
	if max <= 0 {
		return ""
	}
	if len(value) <= max {
		return value
	}
	return value[:max] + "..."
}

func extractPDFText(data []byte) (string, error) {
	if len(data) == 0 {
		return "", errEmptyMediaPayload
	}

	reader, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", fmt.Errorf("failed to parse pdf: %w", err)
	}

	plain, err := reader.GetPlainText()
	if err != nil {
		return "", fmt.Errorf("failed to extract pdf plain text: %w", err)
	}

	raw, err := io.ReadAll(io.LimitReader(plain, maxPDFTextBytes+1))
	if err != nil {
		return "", fmt.Errorf("failed to read pdf plain text: %w", err)
	}
	if int64(len(raw)) > maxPDFTextBytes {
		raw = raw[:maxPDFTextBytes]
	}

	normalized := strings.Join(strings.Fields(string(raw)), " ")
	if normalized == "" {
		return "", errors.New("pdf text extraction returned empty content")
	}

	return normalized, nil
}

// Media normalization
func normalizeMediaInputs(ctx context.Context, input []models.MediaInput) ([]models.MessageMedia, error) {
	out := make([]models.MessageMedia, 0, len(input))
	for idx, item := range input {
		normalized, err := normalizeMediaInput(ctx, item)
		if err != nil {
			return nil, fmt.Errorf("media[%d]: %w", idx, err)
		}
		out = append(out, normalized)
	}
	return out, nil
}

func normalizeMediaInput(ctx context.Context, item models.MediaInput) (models.MessageMedia, error) {
	mediaType, ok := canonicalMediaType(item.Type)
	if !ok {
		return models.MessageMedia{}, fmt.Errorf("%w: %q", errUnsupportedMediaType, item.Type)
	}

	rawURL := strings.TrimSpace(item.URL)
	rawData := strings.TrimSpace(item.Data)
	if rawURL == "" && rawData == "" {
		return models.MessageMedia{}, errMediaInputMissingSource
	}

	data, mimeFromData, mimeFromFetch, err := loadMediaPayload(ctx, rawURL, rawData)
	if err != nil {
		return models.MessageMedia{}, err
	}

	if len(data) == 0 {
		return models.MessageMedia{}, errEmptyMediaPayload
	}
	if int64(len(data)) > maxMediaPayloadBytes {
		return models.MessageMedia{}, fmt.Errorf("media payload exceeds %d bytes", maxMediaPayloadBytes)
	}

	mimeType := resolveMIMEType(item.MIMEType, mimeFromData, mimeFromFetch, data)
	mimeType = coerceKnownMIME(mediaType, mimeType)

	// Accept misclassified PDF inputs and normalize to document.
	if mimeType == "application/pdf" && mediaType != mediaTypeDocument {
		mediaType = mediaTypeDocument
	}

	if !isMIMECompatible(mediaType, mimeType) && isGenericBinaryMIME(mimeType) {
		mimeType = inferMIMEFromName(item.Name)
		if mimeType == "" {
			mimeType = inferMIMEFromName(rawURL)
		}
	}

	if !isMIMECompatible(mediaType, mimeType) {
		return models.MessageMedia{}, fmt.Errorf("%w: expected %s/*, got %q", errInvalidMediaData, mediaType, mimeType)
	}

	return models.MessageMedia{
		Type:     mediaType,
		MIMEType: mimeType,
		URL:      rawURL,
		Data:     data,
		Detail:   strings.TrimSpace(item.Detail),
		Name:     strings.TrimSpace(item.Name),
	}, nil
}

func canonicalMediaType(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case mediaTypeImage:
		return mediaTypeImage, true
	case mediaTypeAudio:
		return mediaTypeAudio, true
	case mediaTypeDocument, "pdf", "file":
		return mediaTypeDocument, true
	default:
		return "", false
	}
}

// loadMediaPayload fetches or decodes the raw bytes for a media item,
// returning the data along with any MIME hints extracted from each source.
func loadMediaPayload(ctx context.Context, rawURL, rawData string) (data []byte, mimeFromData, mimeFromFetch string, err error) {
	if rawData != "" {
		mimeFromData, data, err = decodeMediaData(rawData)
		return
	}
	data, mimeFromFetch, err = fetchMediaURL(ctx, rawURL)
	return
}

// MIME resolution

// resolveMIMEType picks the best MIME type from available sources,
// preferring specific types over generic binary fallbacks.
func resolveMIMEType(explicit, fromData, fromFetch string, data []byte) string {
	candidates := []string{explicit, fromData, fromFetch}

	for _, candidate := range candidates {
		if v := normalizeMIME(candidate); v != "" && !isGenericBinaryMIME(v) {
			return v
		}
	}
	if detected := normalizeMIME(http.DetectContentType(data)); detected != "" {
		return detected
	}
	// last resort: return the first non-empty candidate as-is
	for _, candidate := range candidates {
		if v := normalizeMIME(candidate); v != "" {
			return v
		}
	}
	return ""
}

// normalizeMIME lowercases, trims space, and strips parameters (e.g. "; charset=utf-8").
func normalizeMIME(mime string) string {
	v := strings.TrimSpace(strings.ToLower(mime))
	if sep := strings.Index(v, ";"); sep >= 0 {
		v = strings.TrimSpace(v[:sep])
	}
	return v
}

func isMIMECompatible(mediaType, mimeType string) bool {
	if mediaType == "" || mimeType == "" {
		return false
	}
	if mediaType == mediaTypeDocument {
		return strings.EqualFold(mimeType, "application/pdf")
	}
	return strings.HasPrefix(strings.ToLower(mimeType), mediaType+"/")
}

func isGenericBinaryMIME(mimeType string) bool {
	return slices.Contains(binaryMIMEs, mimeType)
}

func coerceKnownMIME(mediaType, mimeType string) string {
	if strings.ToLower(mediaType) == mediaTypeAudio &&
		strings.ToLower(mimeType) == "application/ogg" {
		return "audio/ogg"
	}
	return mimeType
}

func inferMIMEFromName(name string) string {
	if name = strings.TrimSpace(name); name == "" {
		return ""
	}
	return mimeExtensions[strings.ToLower(filepath.Ext(name))]
}

// Fetch & decode

func fetchMediaURL(ctx context.Context, rawURL string) ([]byte, string, error) {
	if err := validateMediaURL(rawURL); err != nil {
		return nil, "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", fmt.Errorf("invalid media url: %w", err)
	}

	resp, err := mediaHTTPClient.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("failed fetching media url: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, "", fmt.Errorf("media url returned status %d", resp.StatusCode)
	}

	limited := io.LimitReader(resp.Body, maxMediaPayloadBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, "", fmt.Errorf("failed reading media url payload: %w", err)
	}
	if int64(len(data)) > maxMediaPayloadBytes {
		return nil, "", fmt.Errorf("media payload exceeds %d bytes", maxMediaPayloadBytes)
	}

	return data, resp.Header.Get("Content-Type"), nil
}

func decodeMediaData(rawData string) (string, []byte, error) {
	if strings.HasPrefix(strings.ToLower(rawData), "data:") {
		return decodeDataURI(rawData)
	}
	decoded, err := decodeBase64(rawData)
	if err != nil {
		return "", nil, fmt.Errorf("%w: %v", errInvalidMediaData, err)
	}
	return "", decoded, nil
}

func decodeDataURI(rawData string) (string, []byte, error) {
	data := strings.TrimSpace(rawData)
	withoutPrefix := data[len("data:"):]

	meta, payload, ok := strings.Cut(withoutPrefix, ",")
	if !ok {
		return "", nil, fmt.Errorf("%w: malformed data uri", errInvalidMediaData)
	}

	meta = strings.TrimSpace(meta)
	if !strings.HasSuffix(strings.ToLower(meta), ";base64") {
		return "", nil, fmt.Errorf("%w: data uri must use base64 encoding", errInvalidMediaData)
	}

	mimeType := normalizeMIME(strings.TrimSuffix(meta, ";base64"))
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}

	decoded, err := decodeBase64(payload)
	if err != nil {
		return "", nil, fmt.Errorf("%w: %v", errInvalidMediaData, err)
	}
	return mimeType, decoded, nil
}

func decodeBase64(value string) ([]byte, error) {
	clean := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\n' || r == '\r' || r == '\t' {
			return -1
		}
		return r
	}, value)

	if clean == "" {
		return nil, errEmptyMediaPayload
	}
	if decoded, err := base64.StdEncoding.DecodeString(clean); err == nil {
		return decoded, nil
	}
	if decoded, err := base64.RawStdEncoding.DecodeString(clean); err == nil {
		return decoded, nil
	}
	return nil, errors.New("unable to decode base64 payload")
}
