package handlers

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/gin-gonic/gin"
	"github.com/raykavin/nexus/internal/models"
	"golang.org/x/text/unicode/norm"
)

// requestError represents a client-side validation error (HTTP 400).
// Handlers use errors.As(err, &requestError{}) to distinguish validation
// failures from internal errors.
type requestError struct {
	message string
}

func (e requestError) Error() string { return e.message }

func newRequestError(msg string) error { return requestError{message: msg} }

const (
	errInvalidPayload = "invalid payload"
	errEmptyInput     = "text cannot be empty when media is not provided"
	errEmptyHistory   = "history must contain at least 1 item"
)

func bindAndValidateRequest(c *gin.Context) (*models.ChatRequest, error) {
	var req models.ChatRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		return nil, newRequestError(errInvalidPayload)
	}
	req.Text = sanitizeInput(req.Text)
	if req.Text == "" && len(req.Media) == 0 {
		return nil, newRequestError(errEmptyInput)
	}
	if len(req.History) == 0 {
		return nil, newRequestError(errEmptyHistory)
	}
	if err := validateMediaPayload(req.Media); err != nil {
		return nil, err
	}
	return &req, nil
}

// sanitizeInput applies NFC normalization and strips Unicode format characters
// (category Cf: zero-width spaces, joiners, BOM, soft-hyphen, etc.) from
// user-supplied text before it reaches the agent.
func sanitizeInput(s string) string {
	s = norm.NFC.String(s)
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

func validateMediaPayload(media []models.MediaInput) error {
	for i, item := range media {
		if !isSupportedMediaType(strings.ToLower(strings.TrimSpace(item.Type))) {
			return newRequestError(fmt.Sprintf("media[%d].type must be image, audio, or document", i))
		}
		if strings.TrimSpace(item.URL) == "" && strings.TrimSpace(item.Data) == "" {
			return newRequestError(fmt.Sprintf("media[%d] must include url or data", i))
		}
	}
	return nil
}

func isSupportedMediaType(t string) bool {
	switch t {
	case "image", "audio", "document", "pdf", "file":
		return true
	default:
		return false
	}
}
