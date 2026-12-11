package webui

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func get(t *testing.T, method, p string) int {
	t.Helper()
	w := httptest.NewRecorder()
	Handler().ServeHTTP(w, httptest.NewRequest(method, p, nil))
	return w.Code
}

func TestHandler(t *testing.T) {
	if get(t, http.MethodPost, "/") != http.StatusMethodNotAllowed {
		t.Fatal("POST should be rejected")
	}
	if get(t, http.MethodGet, "/.gitkeep") != http.StatusNotFound {
		t.Fatal(".gitkeep must not be served")
	}
	if get(t, http.MethodGet, "/assets/missing-file.js") != http.StatusNotFound {
		t.Fatal("missing asset should be 404")
	}
	if !Available() {
		if get(t, http.MethodGet, "/") != http.StatusNotFound {
			t.Fatal("without a build / should be 404")
		}
		return
	}
	for _, p := range []string{"/", "/companies/x/overview"} {
		if get(t, http.MethodGet, p) != http.StatusOK {
			t.Fatalf("%s should serve index.html", p)
		}
	}
}
