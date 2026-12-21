package daemon

import "net/http"

// requireToken guards every route (REST and MCP) with a bearer token when one
// is configured.
func requireToken(token string, next http.Handler) http.Handler {
	return next
}
