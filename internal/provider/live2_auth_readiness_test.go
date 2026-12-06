// pattern: Imperative Shell
package provider

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"polis/internal/codex"
)

func live2CodexRuntimeWithAuth(t *testing.T, auth []byte) *CodexRuntime {
	t.Helper()
	root := t.TempDir()
	binary := filepath.Join(root, "codex.exe")
	authPath := filepath.Join(root, "auth.json")
	evidenceRoot := filepath.Join(root, "evidence")
	if err := os.Mkdir(evidenceRoot, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binary, []byte("test binary placeholder"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(authPath, auth, 0600); err != nil {
		t.Fatal(err)
	}
	runtime := NewCodexRuntime(CodexRuntimeConfig{
		Binary: binary, AuthFile: authPath, Root: filepath.Join(root, "provider-root"), EvidenceRoot: evidenceRoot,
		Model: "gpt-5.6-luna", Effort: "medium", ExpectedVersion: "0.154.0-alpha.6.2",
		TransportPolicy: codex.DefaultTransportPolicy(), ToolSurface: ProductToolSurface(),
		Purpose:                  "product-artifact",
		ExecutionEnvelope:        "test-runtime",
		ToolSurfaceQualification: ProductToolSurfaceQualification,
		ToolCallLimit:            16,
	})
	return runtime
}

func live2AuthFile(t *testing.T, accessToken, refreshToken string) []byte {
	t.Helper()
	header, err := json.Marshal(map[string]string{"alg": "none"})
	if err != nil {
		t.Fatal(err)
	}
	claims, err := json.Marshal(map[string]string{"iss": "https://auth.openai.com", "sub": "fixture-user", "auth_provider": "chatgpt"})
	if err != nil {
		t.Fatal(err)
	}
	idToken := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(claims) + ".fixture-signature"
	raw, err := json.Marshal(map[string]any{
		"auth_mode": "chatgpt",
		"tokens":    map[string]string{"id_token": idToken, "access_token": accessToken, "refresh_token": refreshToken},
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
