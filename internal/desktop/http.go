// pattern: Imperative Shell
package desktop

import (
	"encoding/json"
	"net/http"
	"path"
	"strings"
)

// Middleware applies the ephemeral desktop token when configured and always
// enforces the narrow local Origin policy. Tokenless browser mode remains
// loopback-only at server startup and cannot accept foreign-origin writes.
func Middleware(token string, next http.Handler) http.Handler {
	return MiddlewareWithFrontend(token, nil, next)
}

// MiddlewareWithFrontend behaves like Middleware and additionally serves the
// optional static frontend handler without a token. The token exemption is
// deliberately narrow: only GET and HEAD requests outside /api/ and /healthz
// reach the frontend handler, and the Origin policy is still enforced first.
// API routes, health checks and every write still require the session token.
func MiddlewareWithFrontend(token string, frontend http.Handler, next http.Handler) http.Handler {
	return MiddlewareWithFrontendOrigins(token, frontend, nil, next)
}

// MiddlewareWithFrontendOrigins is MiddlewareWithFrontend plus an exact list of
// extra allowed browser origins (the backend's own loopback origins when the
// frontend override is enabled). Extra origins never relax the token check.
func MiddlewareWithFrontendOrigins(token string, frontend http.Handler, extraOrigins []string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		origin := request.Header.Get("Origin")
		if !AllowedOrigin(origin) && !originInList(origin, extraOrigins) {
			writeError(response, http.StatusForbidden, "desktop origin is not allowed")
			return
		}
		if origin != "" {
			response.Header().Set("Access-Control-Allow-Origin", origin)
			response.Header().Set("Vary", "Origin")
			response.Header().Set("Access-Control-Allow-Headers", "Accept, Content-Type, X-Request-ID, X-Polis-Desktop-Token, Authorization")
			response.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		}
		if request.Method == http.MethodOptions {
			response.WriteHeader(http.StatusNoContent)
			return
		}
		if frontend != nil && isStaticFrontendRequest(request) {
			frontend.ServeHTTP(response, request)
			return
		}
		presented := PresentedToken(request.Header.Get("X-Polis-Desktop-Token"), request.Header.Get("Authorization"), request.URL.Query().Get("desktop_token"))
		if token != "" && !TokenMatches(token, presented) {
			writeError(response, http.StatusUnauthorized, "desktop session token is missing or invalid")
			return
		}
		next.ServeHTTP(response, request)
	})
}

// isStaticFrontendRequest reports whether the request may be answered by the
// static frontend without a session token.
func isStaticFrontendRequest(request *http.Request) bool {
	if request.Method != http.MethodGet && request.Method != http.MethodHead {
		return false
	}
	clean := path.Clean("/" + request.URL.Path)
	if clean == "/api" || strings.HasPrefix(clean, "/api/") {
		return false
	}
	if clean == "/healthz" {
		return false
	}
	return true
}

func writeError(response http.ResponseWriter, status int, message string) {
	response.Header().Set("Content-Type", "application/json")
	response.WriteHeader(status)
	_ = json.NewEncoder(response).Encode(map[string]string{"error": message})
}
