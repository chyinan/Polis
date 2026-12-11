package desktop

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newFrontendDir(t *testing.T) (string, string) {
	t.Helper()
	base := t.TempDir()
	dir := filepath.Join(base, "dist")
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>INDEX</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "a.js"), []byte("console.log('a')"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "secret"), []byte("TOPSECRET"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, base
}

func serve(h http.Handler, method, target string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	h.ServeHTTP(recorder, httptest.NewRequest(method, target, nil))
	return recorder
}

func TestFrontendOverrideDisabledWithoutIndex(t *testing.T) {
	if _, ok := FrontendOverride(""); ok {
		t.Fatal("empty dir must be disabled")
	}
	if _, ok := FrontendOverride(t.TempDir()); ok {
		t.Fatal("empty directory must be disabled")
	}
	if _, ok := FrontendOverride(filepath.Join(t.TempDir(), "missing")); ok {
		t.Fatal("missing path must be disabled")
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "index.html"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, ok := FrontendOverride(dir); ok {
		t.Fatal("index.html directory must be disabled")
	}
}

func TestFrontendOverrideServesIndexAndAssets(t *testing.T) {
	dir, _ := newFrontendDir(t)
	h, ok := FrontendOverride(dir)
	if !ok {
		t.Fatal("expected override enabled")
	}
	if r := serve(h, http.MethodGet, "/"); r.Code != 200 || !strings.Contains(r.Body.String(), "INDEX") {
		t.Fatalf("index: %d %q", r.Code, r.Body.String())
	}
	if r := serve(h, http.MethodGet, "/assets/a.js"); r.Code != 200 || r.Body.String() != "console.log('a')" {
		t.Fatalf("asset: %d %q", r.Code, r.Body.String())
	}
}

func TestFrontendOverrideSPAFallback(t *testing.T) {
	dir, _ := newFrontendDir(t)
	h, _ := FrontendOverride(dir)
	if r := serve(h, http.MethodGet, "/missions/x"); r.Code != 200 || !strings.Contains(r.Body.String(), "INDEX") {
		t.Fatalf("spa: %d %q", r.Code, r.Body.String())
	}
	if r := serve(h, http.MethodGet, "/api/x"); r.Code != http.StatusNotFound {
		t.Fatalf("api must not fall back: %d", r.Code)
	}
}

func TestFrontendOverrideRejectsTraversal(t *testing.T) {
	dir, _ := newFrontendDir(t)
	h, _ := FrontendOverride(dir)
	for _, target := range []string{"/../secret", "/%2e%2e/secret", "/assets/../../secret", "/assets/%2e%2e/%2e%2e/secret"} {
		r := serve(h, http.MethodGet, target)
		if strings.Contains(r.Body.String(), "TOPSECRET") {
			t.Fatalf("%s leaked secret", target)
		}
		if r.Code != http.StatusNotFound {
			t.Fatalf("%s: expected 404, got %d", target, r.Code)
		}
	}
}

func TestFrontendOverrideMethodNotAllowed(t *testing.T) {
	dir, _ := newFrontendDir(t)
	h, _ := FrontendOverride(dir)
	if r := serve(h, http.MethodPost, "/"); r.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", r.Code)
	}
}
