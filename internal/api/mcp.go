package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"meerkit/internal/mcpserver"
)

func (a *APIServer) mcpTools(c *gin.Context) {
	enabled := false
	if a.runtime != nil {
		enabled = a.runtime.Snapshot().MCP.Enabled
	}
	c.Header("Cache-Control", "no-store")
	writeJSON(c.Writer, http.StatusOK, map[string]any{
		"enabled": enabled,
		"tools":   mcpserver.ToolCatalog(),
	})
}

func (a *APIServer) mcpDebug(c *gin.Context) {
	if _, exists := c.Get(authSessionKey); !exists || isBearerPrincipal(c) {
		writeError(c.Writer, http.StatusForbidden, "forbidden", "administrator session required")
		return
	}
	handler, ok := a.mcp.(interface {
		ServeConsoleHTTP(http.ResponseWriter, *http.Request)
	})
	if !ok || (a.runtime != nil && !a.runtime.Snapshot().MCP.Enabled) {
		writeError(c.Writer, http.StatusServiceUnavailable, "mcp_disabled", "MCP 服务尚未启用，请先在系统设置中启用。")
		return
	}
	c.Header("Cache-Control", "no-store")
	handler.ServeConsoleHTTP(c.Writer, c.Request)
}
