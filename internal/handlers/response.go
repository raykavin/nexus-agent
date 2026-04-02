package handlers

import (
	"net/http"
	"strconv"

	"github.com/raykavin/nexus/internal/models"

	"github.com/gin-gonic/gin"
)

const (
	headerCacheHit = "X-Cache-Hit"
	headerRAGUsed  = "X-RAG-Used"
	headerLatency  = "X-Latency-Ms"
)

func writeBadRequest(c *gin.Context, message string) {
	c.JSON(http.StatusBadRequest, models.ChatResponse{Error: strPtr(message)})
}

func writeInternalError(c *gin.Context, message string) {
	c.Header(headerCacheHit, "false")
	c.Header(headerRAGUsed, "false")
	c.Header(headerLatency, "0")
	c.JSON(http.StatusInternalServerError, models.ChatResponse{Error: strPtr(message)})
}

func writeErrorMessage(c *gin.Context, status int, message string) {
	c.JSON(status, map[string]any{"error": message})
}

func setResponseHeaders(c *gin.Context, resp *models.ChatResponse) {
	c.Header(headerCacheHit, boolHeader(resp.CacheHit))
	c.Header(headerLatency, int64Header(resp.Latency))
	c.Header(headerRAGUsed, boolHeader(resp.RAGUsed))
}

func setSSEHeaders(c *gin.Context) {
	c.Writer.Header().Set("Content-Type", sseContentType)
	c.Writer.Header().Set("Cache-Control", sseNoCache)
	c.Writer.Header().Set("Connection", sseKeepAlive)
	c.Writer.Header().Set("X-Accel-Buffering", "no")
}

func boolHeader(v bool) string {
	if v {
		return "true"
	}
	return "false"
}

func int64Header(v int64) string {
	return strconv.FormatInt(v, 10)
}

func strPtr(v string) *string { return &v }
