package daemon

import (
	"net/http"

	"github.com/mark3labs/mcp-go/server"
)

func newMCPHandler(c *core) http.Handler {
	s := server.NewMCPServer("epd", "2", server.WithToolCapabilities(false))
	return server.NewStreamableHTTPServer(s)
}
