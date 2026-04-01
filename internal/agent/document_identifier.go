package agent

import (
	"strings"

	"github.com/raykavin/nexus/internal/models"
)

func applyDocumentIdentifier(userInput string, userMedia []models.MessageMedia, prompt string) string {
	if strings.TrimSpace(prompt) == "" || !hasIdentifiableMedia(userMedia) {
		return strings.TrimSpace(userInput)
	}

	base := strings.TrimSpace(userInput)
	if base == "" {
		return prompt
	}
	return base + "\n\n" + prompt
}

func hasIdentifiableMedia(userMedia []models.MessageMedia) bool {
	for _, media := range userMedia {
		switch strings.ToLower(strings.TrimSpace(media.Type)) {
		case mediaTypeImage, mediaTypeDocument:
			return true
		}
	}
	return false
}
