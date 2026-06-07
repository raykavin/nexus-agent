package handlers

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/raykavin/nexus/internal/agent"
	"github.com/raykavin/nexus/internal/knowledge"
	"github.com/raykavin/nexus/internal/port"
)

// ingestRequest is the payload for JSON-body text ingestion.
type ingestRequest struct {
	Text     string `json:"text"`
	Category string `json:"category,omitempty"`
	Source   string `json:"source,omitempty"`
}

// ingestResponse is returned by both ingestion paths.
type ingestResponse struct {
	ChunksIndexed int    `json:"chunks_indexed"`
	Message       string `json:"message"`
}

// maxIngestFileSize is the upload size limit for file ingestion (10 MB).
const maxIngestFileSize = 10 << 20

// IngestHandler handles POST /knowledge/ingest.
// Accepts two content types:
//   - application/json          → JSON body with "text", "category", "source"
//   - multipart/form-data       → file upload with optional "category", "source" fields
//     Accepted file extensions: .md, .txt, .markdown, .csv
func IngestHandler(srvCfg port.ServerConfigProvider, a *agent.Agent, log port.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		if a == nil {
			writeErrorMessage(c, http.StatusServiceUnavailable, "agent is not initialized")
			return
		}

		if strings.HasPrefix(c.ContentType(), "multipart/form-data") {
			handleFileIngest(c, a, log)
		} else {
			handleTextIngest(c, a, log)
		}
	}
}

func handleTextIngest(c *gin.Context, a *agent.Agent, log port.Logger) {
	var req ingestRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeErrorMessage(c, http.StatusBadRequest, "invalid payload")
		return
	}
	if strings.TrimSpace(req.Text) == "" {
		writeErrorMessage(c, http.StatusBadRequest, "text cannot be empty")
		return
	}

	n, err := a.IngestKnowledge(c.Request.Context(), req.Text, req.Category, req.Source)
	writeIngestResult(c, n, err, log)
}

func handleFileIngest(c *gin.Context, a *agent.Agent, log port.Logger) {
	if err := c.Request.ParseMultipartForm(maxIngestFileSize); err != nil {
		writeErrorMessage(c, http.StatusBadRequest, "failed to parse multipart form")
		return
	}

	file, header, err := c.Request.FormFile("file")
	if err != nil {
		writeErrorMessage(c, http.StatusBadRequest, "missing file field in multipart form")
		return
	}
	defer file.Close()

	content := make([]byte, header.Size)
	if _, err := file.Read(content); err != nil {
		writeErrorMessage(c, http.StatusBadRequest, "failed to read uploaded file")
		return
	}

	category := c.Request.FormValue("category")
	source := c.Request.FormValue("source")
	if source == "" {
		source = header.Filename
	}

	n, err := a.IngestFile(c.Request.Context(), header.Filename, content, category, source)
	writeIngestResult(c, n, err, log)
}

// writeIngestResult maps IngestKnowledge/IngestFile errors to HTTP status codes
// and writes the response.
func writeIngestResult(c *gin.Context, n int, err error, log port.Logger) {
	if err != nil {
		switch {
		case errors.Is(err, knowledge.ErrEmptyIngestText), errors.Is(err, knowledge.ErrEmptyIngestFile):
			writeErrorMessage(c, http.StatusBadRequest, err.Error())
		case errors.Is(err, knowledge.ErrEmbeddingDimMismatch):
			writeErrorMessage(c, http.StatusUnprocessableEntity, err.Error())
		default:
			log.WithError(err).Error("knowledge ingestion failed")
			writeErrorMessage(c, http.StatusInternalServerError, "knowledge ingestion failed")
		}
		return
	}

	c.JSON(http.StatusOK, ingestResponse{
		ChunksIndexed: n,
		Message:       fmt.Sprintf("%d chunk(s) indexed successfully", n),
	})
}
