// pattern: Imperative Shell
package runner

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const NativeVersion = "codex-cli 0.151.0"
const NativeVersionNumber = "0.151.0"
const NativeConfig = `approval_policy = "never"
sandbox_mode = "read-only"
web_search = "disabled"
cli_auth_credentials_store = "file"
project_doc_max_bytes = 0
model_reasoning_effort = "medium"
model_provider = "polis-openai"
[model_providers.polis-openai]
name = "OpenAI"
requires_openai_auth = true
request_max_retries = 0
stream_max_retries = 0
supports_websockets = false
[features]
shell_tool = false
unified_exec = false
apply_patch_freeform = false
shell_snapshot = false
multi_agent = false
multi_agent_v2 = false
apps = false
plugins = false
hooks = false
plugin_hooks = false
js_repl = false
code_mode_host = true
browser_use = false
computer_use = false
image_generation = false
view_image = false
tool_search = false
skill_search = false
skip_host_skill_discovery = false
skill_mcp_dependency_install = false
memories = false
goals = false
responses_websockets = false
responses_websockets_v2 = false
[features.tool_registry]
error_on_tool_collisions = true
turn_metadata_includes_tool_info = true
`

type NativeTransportPolicy string

const (
	NativeTransportPolicyExplicitlyDisabled NativeTransportPolicy = "explicitly_disabled"
	NativeTransportPolicyNativeDefault      NativeTransportPolicy = "native_default"
)

var NativeDefaultConfig = strings.ReplaceAll(strings.ReplaceAll(NativeConfig, "supports_websockets = false\n", ""), "responses_websockets = false\n", "")

func NativeArgs(binary, home, authFile string, proxy ...string) ([]string, error) {
	proxyURL := ""
	if len(proxy) > 0 {
		proxyURL = proxy[0]
	}
	return NativeArgsWithTransportPolicy(binary, home, authFile, proxyURL, NativeTransportPolicyExplicitlyDisabled)
}

func NativeArgsWithTransportPolicy(binary, home, authFile, proxyURL string, policy NativeTransportPolicy) ([]string, error) {
	if binary == "" || home == "" {
		return nil, fmt.Errorf("native binary and home are required")
	}
	helper := NativeCodeModeHostPath(binary)
	if info, err := os.Stat(helper); err != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("native code-mode host unavailable: %s", helper)
	}
	config := NativeConfig
	switch policy {
	case NativeTransportPolicyExplicitlyDisabled:
	case NativeTransportPolicyNativeDefault:
		config = NativeDefaultConfig
	default:
		return nil, fmt.Errorf("unsupported native transport policy: %s", policy)
	}
	if err := os.MkdirAll(home, 0700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(config), 0600); err != nil {
		return nil, err
	}
	if runtime.GOOS == "windows" {
		if authFile != "" {
			auth, err := os.ReadFile(authFile)
			if err != nil {
				return nil, fmt.Errorf("read native auth file: %w", err)
			}
			if err := os.WriteFile(filepath.Join(home, "auth.json"), auth, 0600); err != nil {
				return nil, fmt.Errorf("write native auth snapshot: %w", err)
			}
		}
		return []string{binary, "app-server", "--stdio"}, nil
	}
	args := []string{"bwrap", "--unshare-all", "--share-net", "--die-with-parent", "--new-session", "--ro-bind", "/usr", "/usr", "--ro-bind", "/lib", "/lib", "--ro-bind", "/lib64", "/lib64", "--ro-bind", "/etc/ssl", "/etc/ssl", "--ro-bind", "/etc/resolv.conf", "/etc/resolv.conf", "--ro-bind", "/etc/hosts", "/etc/hosts", "--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp", "--dir", "/work", "--bind", home, "/home/codex", "--ro-bind", binary, "/codex", "--chdir", "/work", "--clearenv", "--setenv", "PATH", "/usr/bin:/bin", "--setenv", "HOME", "/home/codex", "--setenv", "CODEX_HOME", "/home/codex", "--setenv", "LANG", "C.UTF-8"}
	if authFile != "" {
		args = append(args, "--ro-bind", authFile, "/home/codex/auth.json")
	}
	args = append(args, "--ro-bind", helper, "/codex-code-mode-host")
	if proxyURL != "" {
		args = append(args, "--setenv", "HTTPS_PROXY", proxyURL, "--setenv", "HTTP_PROXY", proxyURL)
	}
	args = append(args, "/codex", "app-server", "--stdio")
	return args, nil
}

// NativeCodeModeHostPath returns the exact sibling helper path selected by the
// native runner for a given CLI binary.
func NativeCodeModeHostPath(binary string) string {
	helper := filepath.Join(filepath.Dir(binary), "codex-code-mode-host")
	if (runtime.GOOS == "windows" || strings.HasSuffix(strings.ToLower(binary), ".exe")) && !fileExists(helper) {
		helper += ".exe"
	}
	return helper
}

func NativeEnvironment(home string) []string {
	return BuildControlledEnvironment(os.Environ(), home, filepath.Join(home, "tmp"))
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
