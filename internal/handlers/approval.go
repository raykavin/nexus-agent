package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/raykavin/nexus/internal/agent"
)

// PendingApprovalsHandler returns the list of tool calls currently waiting
// for human review.
//
// GET /tools/approvals
func PendingApprovalsHandler(store *agent.ApprovalStore) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"pending": store.ListPending()})
	}
}

// ApproveHandler signals that the operator approved a pending tool call.
//
// POST /tools/approvals/:id/approve
func ApproveHandler(store *agent.ApprovalStore) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		if err := store.Resolve(id, true); err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "approved"})
	}
}

// RejectHandler signals that the operator rejected a pending tool call.
// The paused tool execution will receive a rejection message and the agent
// will continue without running the tool.
//
// POST /tools/approvals/:id/reject
func RejectHandler(store *agent.ApprovalStore) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		if err := store.Resolve(id, false); err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "rejected"})
	}
}
