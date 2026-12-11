// pattern: Imperative Shell
package desktop

import (
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// FrontendOverride returns a static handler for an externally supplied frontend
// build directory. It reports false unless dir is a directory that contains a
// regular index.html file. The handler only serves files that resolve inside
// dir, falls back to index.html for unknown non-API paths (SPA routing) and
// accepts GET and HEAD only. Token and origin checks remain in Middleware.
func FrontendOverride(dir string) (http.Handler, bool) {
	if strings.TrimSpace(dir) == "" {
		return nil, false
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, false
	}
	root, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, false
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return nil, false
	}
	indexInfo, err := os.Stat(filepath.Join(root, "index.html"))
	if err != nil || !indexInfo.Mode().IsRegular() {
		return nil, false
	}
	return &frontendHandler{root: root}, true
}

type frontendHandler struct {
	root string
}

func (h *frontendHandler) ServeHTTP(response http.ResponseWriter, request *http.Request) {
	if request.Method != http.MethodGet && request.Method != http.MethodHead {
		response.Header().Set("Allow", "GET, HEAD")
		response.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	requestPath := request.URL.Path
	if requestPath == "" {
		requestPath = "/"
	}
	if strings.ContainsAny(requestPath, "\\\x00") || !strings.HasPrefix(requestPath, "/") {
		http.NotFound(response, request)
		return
	}
	for _, segment := range strings.Split(requestPath, "/") {
		if segment == ".." {
			http.NotFound(response, request)
			return
		}
	}
	clean := path.Clean(requestPath)
	if clean == "/api" || strings.HasPrefix(clean, "/api/") {
		http.NotFound(response, request)
		return
	}
	rel := strings.TrimPrefix(clean, "/")
	if rel != "" {
		resolved, err := filepath.EvalSymlinks(filepath.Join(h.root, filepath.FromSlash(rel)))
		if err == nil {
			inside, relErr := filepath.Rel(h.root, resolved)
			if relErr != nil || inside == ".." || strings.HasPrefix(inside, ".."+string(filepath.Separator)) {
				http.NotFound(response, request)
				return
			}
			if info, statErr := os.Stat(resolved); statErr == nil && info.Mode().IsRegular() {
				h.serveFile(response, request, resolved)
				return
			}
		}
	}
	h.serveFile(response, request, filepath.Join(h.root, "index.html"))
}

func (h *frontendHandler) serveFile(response http.ResponseWriter, request *http.Request, file string) {
	opened, err := os.Open(file)
	if err != nil {
		http.NotFound(response, request)
		return
	}
	defer opened.Close()
	info, err := opened.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(response, request)
		return
	}
	http.ServeContent(response, request, filepath.Base(file), info.ModTime(), opened)
}
