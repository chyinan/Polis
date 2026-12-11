package desktop

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newFrontendMiddleware(t *testing.T, token string) http.Handler {
	t.Helper()
	dir, _ := newFrontendDir(t)
	frontend, ok := FrontendOverride(dir)
	if !ok {
		t.Fatal("expected override enabled")
	}
	next := http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		response.WriteHeader(http.StatusNoContent)
	})
	return MiddlewareWithFrontend(token, frontend, next)
}

func doRequest(handler http.Handler, method, target, origin, token string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, target, nil)
	if origin != "" {
		request.Header.Set("Origin", origin)
	}
	if token != "" {
		request.Header.Set("X-Polis-Desktop-Token", token)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestFrontendMiddlewareServesStaticWithoutToken(t *testing.T) {
	handler := newFrontendMiddleware(t, "session")
	if r := doRequest(handler, http.MethodGet, "/", "", ""); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), "INDEX") {
		t.Fatalf("GET / without token: %d %q", r.Code, r.Body.String())
	}
	if r := doRequest(handler, http.MethodGet, "/assets/a.js", "", ""); r.Code != http.StatusOK || r.Body.String() != "console.log('a')" {
		t.Fatalf("GET /assets/a.js without token: %d %q", r.Code, r.Body.String())
	}
	if r := doRequest(handler, http.MethodHead, "/assets/a.js", "", ""); r.Code != http.StatusOK {
		t.Fatalf("HEAD /assets/a.js without token: %d", r.Code)
	}
	if r := doRequest(handler, http.MethodGet, "/assets/a.js", "tauri://localhost", ""); r.Code != http.StatusOK {
		t.Fatalf("allowed origin static: %d", r.Code)
	}
}

func TestFrontendMiddlewareKeepsAPIAndHealthProtected(t *testing.T) {
	handler := newFrontendMiddleware(t, "session")
	for _, target := range []string{"/api/workbench/x", "/api/desktop/active-work", "/healthz", "/./api/workbench/x", "//api/workbench/x", "/assets/../api/workbench/x"} {
		if r := doRequest(handler, http.MethodGet, target, "", ""); r.Code != http.StatusUnauthorized {
			t.Fatalf("GET %s without token: got %d, want 401", target, r.Code)
		}
	}
	if r := doRequest(handler, http.MethodGet, "/api/workbench/x", "", "session"); r.Code != http.StatusNoContent {
		t.Fatalf("GET /api with token: %d", r.Code)
	}
}

func TestFrontendMiddlewareDoesNotExemptWrites(t *testing.T) {
	handler := newFrontendMiddleware(t, "session")
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		if r := doRequest(handler, method, "/", "", ""); r.Code != http.StatusUnauthorized {
			t.Fatalf("%s / without token: got %d, want 401", method, r.Code)
		}
		if r := doRequest(handler, method, "/assets/a.js", "", ""); r.Code != http.StatusUnauthorized {
			t.Fatalf("%s /assets/a.js without token: got %d, want 401", method, r.Code)
		}
	}
}

func TestFrontendMiddlewareRejectsForeignOrigin(t *testing.T) {
	handler := newFrontendMiddleware(t, "session")
	if r := doRequest(handler, http.MethodGet, "/", "https://attacker.example", ""); r.Code != http.StatusForbidden {
		t.Fatalf("foreign origin GET /: got %d, want 403", r.Code)
	}
	if r := doRequest(handler, http.MethodGet, "/assets/a.js", "https://attacker.example", "session"); r.Code != http.StatusForbidden {
		t.Fatalf("foreign origin with token: got %d, want 403", r.Code)
	}
}

func TestMiddlewareWithoutFrontendStillRequiresToken(t *testing.T) {
	next := http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		response.WriteHeader(http.StatusNoContent)
	})
	handler := MiddlewareWithFrontend("session", nil, next)
	if r := doRequest(handler, http.MethodGet, "/", "", ""); r.Code != http.StatusUnauthorized {
		t.Fatalf("no frontend GET / without token: got %d, want 401", r.Code)
	}
}
