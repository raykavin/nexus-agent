package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	mcpproto "github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/raykavin/gomcp/server"
	"github.com/raykavin/nexus/internal/agent"
	"github.com/raykavin/nexus/internal/port"
)

// MCP server

func buildMCPServer(toolDefs []agent.ToolDef) (*mcpserver.MCPServer, error) {
	srv := mcpserver.NewMCPServer(appName, appVersion)
	for _, def := range toolDefs {
		def := def
		err := srv.AddToolFunc(
			def.Tool.Name(),
			def.Description,
			toMCPJSONSchema(def.Schema),
			func(ctx context.Context, req mcpproto.CallToolRequest) (*mcpproto.CallToolResult, error) {
				rawArgs, err := json.Marshal(req.GetRawArguments())
				if err != nil {
					return mcpserver.ResultError("invalid tool arguments", err), nil
				}
				output, err := def.Tool.Call(ctx, string(rawArgs))
				if err != nil {
					return mcpserver.ResultError("tool call failed", err), nil
				}
				return mcpserver.ResultText(output), nil
			},
		)
		if err != nil {
			return nil, fmt.Errorf("failed to register MCP tool %q: %w", def.Tool.Name(), err)
		}
	}
	return srv, nil
}

func toMCPJSONSchema(s agent.JSONSchema) mcpserver.JSONSchema {
	props := make(map[string]mcpserver.JSONSchemaProperty, len(s.Properties))
	for key, field := range s.Properties {
		props[key] = mcpserver.JSONSchemaProperty{
			Type:        field.Type,
			Description: field.Description,
			Enum:        field.Enum,
		}
	}
	return mcpserver.JSONSchema{Type: s.Type, Properties: props, Required: s.Required}
}

func toAgentToolDefs(definitions []agent.Definition) []agent.ToolDef {
	out := make([]agent.ToolDef, 0, len(definitions))
	for _, def := range definitions {
		out = append(out, agent.ToolDef{
			Tool:             def.Tool,
			Schema:           def.Schema,
			Description:      def.Description,
			RequiresApproval: def.RequiresApproval,
		})
	}
	return out
}

func startMCPServerIfEnabled(
	ctx context.Context,
	srv *mcpserver.MCPServer,
	cfg port.ConfigProvider,
	log port.Logger,
) {
	if !cfg.GetMCP().IsServerEnabled() || srv == nil {
		return
	}
	go func() {
		mcpCfg := cfg.GetMCP()
		addr := mcpCfg.GetServerAddr()
		token := strings.TrimSpace(mcpCfg.GetToken())

		var middleware func(http.Handler) http.Handler
		if token != "" {
			middleware = mcpBearerAuthMiddleware(token)
			log.WithField("addr", addr).Info("Starting MCP server (token auth enabled)")
		} else {
			log.WithField("addr", addr).Warn("Starting MCP server without authentication")
		}

		if err := srv.StartWithMiddleware(ctx, addr, middleware); err != nil && !isClosedError(err) {
			log.WithError(err).Error("MCP server error")
		}
	}()
}

// mcpBearerAuthMiddleware returns an HTTP middleware that requires a valid
// Bearer token in the Authorization header. Requests with a missing or
// incorrect token are rejected with 401 before reaching the MCP handler.
func mcpBearerAuthMiddleware(token string) func(http.Handler) http.Handler {
	expected := "Bearer " + token
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != expected {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
