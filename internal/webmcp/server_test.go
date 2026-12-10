package webmcp

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"strings"
	"testing"
)

func TestServeHandshakeAndToolList(t *testing.T) {
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"web_search","arguments":{"query":"polis"}}}
`)
	var out bytes.Buffer
	if err := Serve(context.Background(), Config{}, in, &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 replies, got %d: %s", len(lines), out.String())
	}
	if !strings.Contains(lines[0], `"polis-web"`) || !strings.Contains(lines[1], `"web_fetch"`) || !strings.Contains(lines[1], `"web_search"`) {
		t.Fatalf("unexpected handshake: %s", out.String())
	}
	var r struct {
		Result struct{ IsError bool } `json:"result"`
	}
	if json.Unmarshal([]byte(lines[2]), &r) != nil || !r.Result.IsError || !strings.Contains(lines[2], "not configured") {
		t.Fatalf("unconfigured search must fail explicitly: %s", lines[2])
	}
}

func TestFetchRefusesNonPublicTargets(t *testing.T) {
	for _, u := range []string{"http://example.com/", "https://127.0.0.1/", "https://10.0.0.1/", "https://[::1]/", "https://169.254.169.254/", "https://user:pw@example.com/", "file:///etc/passwd"} {
		if _, err := Fetch(context.Background(), u); err == nil || !strings.Contains(err.Error(), "refused") {
			t.Errorf("%s: expected refusal, got %v", u, err)
		}
	}
	for _, ip := range []string{"100.64.0.1", "192.168.1.1", "0.0.0.0"} {
		if PublicAddress(net.ParseIP(ip)) {
			t.Errorf("%s should not be public", ip)
		}
	}
	if !PublicAddress(net.ParseIP("8.8.8.8")) {
		t.Error("8.8.8.8 should be public")
	}
}

func TestParseArgsRequiresHTTPS(t *testing.T) {
	if _, err := ParseArgs([]string{"--search-endpoint", "http://search.local/"}); err == nil {
		t.Fatal("http endpoint must be rejected")
	}
	if c, err := ParseArgs([]string{"--search-endpoint", "https://search.example/api"}); err != nil || c.SearchEndpoint == "" {
		t.Fatal(err)
	}
}
