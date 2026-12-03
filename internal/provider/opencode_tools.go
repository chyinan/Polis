package provider

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"

	"strings"
	"sync"
	"time"
)

// One private loopback MCP endpoint per employee session. The bearer credential
// is passed in the child environment and referenced by the project config.
type openCodeTools struct {
	server          *http.Server
	endpoint, token string
	tools           []any
	names           map[string]bool
	mu              sync.Mutex
	handler         ToolHandler
	calls           int
	limit           int
	replies         map[string]openCodeToolReply
}
type openCodeToolReply struct {
	name, args string
	result     any
}
type mcpRequest struct {
	JSONRPC string
	ID      json.RawMessage
	Method  string
	Params  json.RawMessage
}

func serveOpenCodeTools(surface ToolSurface, limit int) (*openCodeTools, error) {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, err
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	b := &openCodeTools{endpoint: "http://" + l.Addr().String() + "/mcp", token: hex.EncodeToString(secret), limit: limit, names: map[string]bool{}, replies: map[string]openCodeToolReply{}}
	for _, raw := range surface.Tools {
		t := raw.(map[string]any)
		name := strings.TrimPrefix(t["name"].(string), "polis_")
		b.names[name] = true
		b.tools = append(b.tools, map[string]any{"name": name, "description": t["description"], "inputSchema": t["inputSchema"]})
	}
	b.server = &http.Server{Handler: b, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, IdleTimeout: 30 * time.Second}
	go b.server.Serve(l)
	return b, nil
}

func (b *openCodeTools) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/mcp" {
		http.NotFound(w, r)
		return
	}
	if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+b.token)) != 1 {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.Method != "POST" {
		w.Header().Set("Allow", "POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req mcpRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10)).Decode(&req); err != nil || req.JSONRPC != "2.0" {
		http.Error(w, "invalid JSON-RPC", 400)
		return
	}
	if len(req.ID) == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	reply := map[string]any{"jsonrpc": "2.0", "id": req.ID}
	switch req.Method {
	case "initialize":
		var p struct{ ProtocolVersion string }
		_ = json.Unmarshal(req.Params, &p)
		reply["result"] = map[string]any{"protocolVersion": p.ProtocolVersion, "capabilities": map[string]any{"tools": map[string]any{}, "prompts": map[string]any{}}, "serverInfo": map[string]string{"name": "polis", "version": "1"}}
	case "ping":
		reply["result"] = map[string]any{}
	case "prompts/list":
		reply["result"] = map[string]any{"prompts": []any{map[string]string{"name": "assignment", "description": "Read your current Polis assignment"}}}
	case "prompts/get":
		var params struct{ Name string }
		if json.Unmarshal(req.Params, &params) != nil || params.Name != "assignment" {
			reply["error"] = map[string]any{"code": -32602, "message": "unknown prompt"}
		} else {
			reply["result"] = map[string]any{"messages": []any{map[string]any{"role": "user", "content": map[string]string{"type": "text", "text": "Use polis_work_current to read your assignment."}}}}
		}
	case "tools/list":
		reply["result"] = map[string]any{"tools": b.tools}
	case "tools/call":
		result, err := b.call(req)
		if err != nil {
			reply["error"] = map[string]any{"code": -32602, "message": err.Error()}
		} else {
			reply["result"] = result
		}
	default:
		reply["error"] = map[string]any{"code": -32601, "message": "method not found"}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(reply)
}
func (b *openCodeTools) call(req mcpRequest) (any, error) {
	var args struct {
		Name      string
		Arguments json.RawMessage
	}
	if err := json.Unmarshal(req.Params, &args); err != nil || !b.names[args.Name] {
		return nil, errors.New("unknown Polis tool")
	}
	if len(args.Arguments) == 0 {
		args.Arguments = json.RawMessage(`{}`)
	} else if args.Arguments[0] != '{' {
		return nil, errors.New("tool arguments must be a JSON object")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.handler == nil {
		return nil, errors.New("employee turn is not active")
	}
	id := string(req.ID)
	if len(id) > 128 {
		return nil, errors.New("invalid call ID")
	}
	if old, ok := b.replies[id]; ok {
		if old.name != args.Name || old.args != string(args.Arguments) {
			return nil, errors.New("conflicting call ID")
		}
		return old.result, nil
	}
	if b.limit > 0 && b.calls >= b.limit {
		return nil, fmt.Errorf("employee reached its %d tool call budget", b.limit)
	}
	b.calls++
	raw, _ := b.handler(args.Name, "opencode-"+id, args.Arguments)
	var status struct{ Error string }
	if err := json.Unmarshal(raw, &status); err != nil {
		return nil, err
	}
	result := map[string]any{"content": []any{map[string]string{"type": "text", "text": string(raw)}}, "isError": status.Error != ""}
	b.replies[id] = openCodeToolReply{args.Name, string(args.Arguments), result}
	return result, nil
}
func (b *openCodeTools) setHandler(h ToolHandler) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.handler = h
	return b.calls
}
