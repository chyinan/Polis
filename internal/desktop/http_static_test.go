// pattern: Imperative Shell
package desktop

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func serveStatic(t *testing.T, method, target, host, origin, token string) int {
	t.Helper()
	h := Middleware("session", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	r := httptest.NewRequest(method, target, nil)
	if host != "" {
		r.Host = host
	}
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	if token != "" {
		r.Header.Set("X-Polis-Desktop-Token", token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Code
}

func TestStaticUIReadsNeedNoToken(t *testing.T) {
	for _, p := range []string{"/", "/index.html", "/assets/app.js", "/companies/x/overview"} {
		if c := serveStatic(t, http.MethodGet, p, "", "", ""); c != http.StatusNoContent {
			t.Fatalf("GET %s status=%d", p, c)
		}
	}
}

func TestAPIAndWritesStillNeedToken(t *testing.T) {
	cases := []struct{ method, path string }{
		{http.MethodGet, "/api/workbench/companies"},
		{http.MethodGet, "/api"},
		{http.MethodGet, "/healthz"},
		{http.MethodPost, "/api/desktop/shutdown"},
		{http.MethodPost, "/"},
	}
	for _, c := range cases {
		if code := serveStatic(t, c.method, c.path, "", "", ""); code != http.StatusUnauthorized {
			t.Fatalf("%s %s status=%d, want 401", c.method, c.path, code)
		}
	}
}

func TestSameLoopbackOrigin(t *testing.T) {
	if c := serveStatic(t, http.MethodGet, "/api/workbench/companies", "127.0.0.1:5555", "http://127.0.0.1:5555", "session"); c != http.StatusNoContent {
		t.Fatalf("same loopback origin status=%d", c)
	}
	if c := serveStatic(t, http.MethodGet, "/api/workbench/companies", "127.0.0.1:5555", "http://127.0.0.1:6666", "session"); c != http.StatusForbidden {
		t.Fatalf("other port origin status=%d", c)
	}
	if c := serveStatic(t, http.MethodGet, "/api/workbench/companies", "evil.example:80", "http://evil.example:80", "session"); c != http.StatusForbidden {
		t.Fatalf("non-loopback same origin status=%d", c)
	}
}
