//go:build windows

package provider

import (
	"context"
	"golang.org/x/sys/windows/registry"
	"os"
	"os/exec"
	"strings"
	"syscall"
)

// OpenCode's HTTP client honors proxy environment variables. Windows desktop
// applications commonly have only the user's Internet Settings configured.
func openCodeSystemProxy() []string {
	if os.Getenv("HTTPS_PROXY") != "" || os.Getenv("HTTP_PROXY") != "" || os.Getenv("ALL_PROXY") != "" {
		return nil
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer key.Close()
	enabled, _, _ := key.GetIntegerValue("ProxyEnable")
	if enabled == 0 {
		return nil
	}
	server, _, _ := key.GetStringValue("ProxyServer")
	proxies := map[string]string{}
	for _, part := range strings.Split(server, ";") {
		scheme, address, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			address = scheme
			scheme = "both"
		}
		if address == "" {
			continue
		}
		if !strings.Contains(address, "://") {
			address = "http://" + address
		}
		if scheme == "http" || scheme == "both" {
			proxies["HTTP_PROXY"] = address
		}
		if scheme == "https" || scheme == "both" {
			proxies["HTTPS_PROXY"] = address
		}
	}
	var env []string
	for k, v := range proxies {
		env = append(env, k+"="+v)
	}
	if len(env) != 0 && os.Getenv("NO_PROXY") == "" {
		bypass, _, _ := key.GetStringValue("ProxyOverride")
		hosts := []string{"localhost", "127.0.0.1", "::1"}
		for _, host := range strings.Split(bypass, ";") {
			if host != "" && host != "<local>" {
				hosts = append(hosts, strings.TrimPrefix(host, "*."))
			}
		}
		env = append(env, "NO_PROXY="+strings.Join(hosts, ","))
	}
	return env
}

func openCodeCommand(ctx context.Context, bin string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd
}
