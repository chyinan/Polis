package desktop

import (
	"net/http"
	"strings"
	"testing"
)

func newSelfOriginMiddleware(t *testing.T, enabled bool) http.Handler {
	t.Helper()
	next := http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		response.WriteHeader(http.StatusNoContent)
	})
	if !enabled {
		return MiddlewareWithFrontendOrigins("session", nil, SelfOrigins("127.0.0.1:8080", false), next)
	}
	dir, _ := newFrontendDir(t)
	frontend, ok := FrontendOverride(dir)
	if !ok {
		t.Fatal("expected override enabled")
	}
	return MiddlewareWithFrontendOrigins("session", frontend, SelfOrigins("127.0.0.1:8080", true), next)
}

func TestFrontendSelfOriginWriteWithTokenAllowed(t *testing.T) {
	handler := newSelfOriginMiddleware(t, true)
	for _, origin := range []string{"http://127.0.0.1:8080", "http://localhost:8080"} {
		for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
			if r := doRequest(handler, method, "/api/workbench/x", origin, "session"); r.Code != http.StatusNoContent {
				t.Fatalf("%s from %s with token: got %d, want 204", method, origin, r.Code)
			}
		}
	}
}

func TestFrontendSelfOriginWriteWithoutTokenRejected(t *testing.T) {
	handler := newSelfOriginMiddleware(t, true)
	for _, origin := range []string{"http://127.0.0.1:8080", "http://localhost:8080"} {
		if r := doRequest(handler, http.MethodPost, "/api/workbench/x", origin, ""); r.Code != http.StatusUnauthorized {
			t.Fatalf("POST from %s without token: got %d, want 401", origin, r.Code)
		}
		if r := doRequest(handler, http.MethodPost, "/api/workbench/x", origin, "wrong"); r.Code != http.StatusUnauthorized {
			t.Fatalf("POST from %s with wrong token: got %d, want 401", origin, r.Code)
		}
	}
}

func TestFrontendSelfOriginRejectsForeignOrigins(t *testing.T) {
	handler := newSelfOriginMiddleware(t, true)
	foreign := []string{"https://attacker.example", "http://127.0.0.1:9999", "http://localhost:9999", "http://127.0.0.1:8080.evil.example", "https://127.0.0.1:8080", "http://[::1]:8080", "null"}
	for _, origin := range foreign {
		if r := doRequest(handler, http.MethodPost, "/api/workbench/x", origin, "session"); r.Code != http.StatusForbidden {
			t.Fatalf("POST from %s with token: got %d, want 403", origin, r.Code)
		}
	}
}

func TestFrontendSelfOriginDisabledWithoutOverride(t *testing.T) {
	handler := newSelfOriginMiddleware(t, false)
	for _, origin := range []string{"http://127.0.0.1:8080", "http://localhost:8080"} {
		if r := doRequest(handler, http.MethodPost, "/api/workbench/x", origin, "session"); r.Code != http.StatusForbidden {
			t.Fatalf("POST from %s without override: got %d, want 403", origin, r.Code)
		}
	}
	if r := doRequest(handler, http.MethodPost, "/api/workbench/x", "tauri://localhost", "session"); r.Code != http.StatusNoContent {
		t.Fatalf("baseline tauri origin: got %d, want 204", r.Code)
	}
}

func TestSelfOriginsDerivedFromListenAddress(t *testing.T) {
	got := SelfOrigins("127.0.0.1:8080", true)
	if strings.Join(got, ",") != "http://127.0.0.1:8080,http://localhost:8080" {
		t.Fatalf("unexpected origins %v", got)
	}
	if got := SelfOrigins("[::1]:9000", true); strings.Join(got, ",") != "http://127.0.0.1:9000,http://localhost:9000" {
		t.Fatalf("unexpected origins for ipv6 listener %v", got)
	}
	if got := SelfOrigins("127.0.0.1:8080", false); got != nil {
		t.Fatalf("disabled override must yield no origins, got %v", got)
	}
	for _, bad := range []string{"", "bogus", "127.0.0.1:0", "127.0.0.1:abc", "127.0.0.1:70000"} {
		if got := SelfOrigins(bad, true); got != nil {
			t.Fatalf("SelfOrigins(%q) = %v, want nil", bad, got)
		}
	}
}
