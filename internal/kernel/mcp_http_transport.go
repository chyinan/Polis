package kernel

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"polis/internal/core"
)

const (
	mcpHTTPProbeTimeout = 20 * time.Second
	mcpHTTPCallTimeout  = 30 * time.Second
	mcpHTTPMaxBody      = 256 * 1024
)

func validateMCPHTTPEndpoint(raw string) (*url.URL, error) {
	if raw == "" || len(raw) > 512 || strings.ContainsAny(raw, "\r\n \t") {
		return nil, core.Malformed
	}
	u, err := url.Parse(raw)
	if err != nil || u == nil {
		return nil, core.Malformed
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, core.Malformed
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, core.Malformed
	}
	if u.Hostname() == "" {
		return nil, core.Malformed
	}
	return u, nil
}

func isLocalMCPHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "localhost" || h == "127.0.0.1" || h == "::1" || h == "[::1]" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

const mcpHTTPSessionHeader = "Mcp-Session-Id"

type mcpHTTPOperation struct {
	endpoint string
	session  mcpHTTPSession
}

type mcpHTTPSession struct {
	id     string
	issuer string
}

func (op *mcpHTTPOperation) post(ctx context.Context, payload any, responseID *int) (json.RawMessage, mcpHTTPSession, error) {
	u, err := validateMCPHTTPEndpoint(op.endpoint)
	if err != nil {
		return nil, mcpHTTPSession{}, err
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, mcpHTTPSession{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return nil, mcpHTTPSession{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	client := &http.Client{} // context controls timeout
	if op.session.id != "" {
		if req.URL.String() == op.session.issuer {
			req.Header.Set(mcpHTTPSessionHeader, op.session.id)
		}
		client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("stopped after 10 redirects")
			}
			if next.URL.String() == op.session.issuer {
				next.Header.Set(mcpHTTPSessionHeader, op.session.id)
			} else {
				next.Header.Del(mcpHTTPSessionHeader)
			}
			return nil
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, mcpHTTPSession{}, err
	}
	defer resp.Body.Close()
	status := resp.StatusCode
	if status == http.StatusAccepted || status == http.StatusNoContent {
		return nil, mcpHTTPSession{}, nil
	}
	if status < 200 || status >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, mcpHTTPSession{}, fmt.Errorf("%w: http status %d", core.Denied, status)
	}
	session := mcpHTTPSession{
		id:     resp.Header.Get(mcpHTTPSessionHeader),
		issuer: resp.Request.URL.String(),
	}
	mediaType, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err == nil && mediaType == "text/event-stream" {
		msg, err := readSSEResponse(resp.Body, responseID)
		return msg, session, err
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, mcpHTTPMaxBody+1))
	if err != nil {
		return nil, mcpHTTPSession{}, err
	}
	if len(data) > mcpHTTPMaxBody {
		return nil, mcpHTTPSession{}, core.TooLarge
	}
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return nil, mcpHTTPSession{}, nil
	}
	return json.RawMessage(data), session, nil
}

func readSSEResponse(r io.Reader, responseID *int) (json.RawMessage, error) {
	sc := bufio.NewScanner(r)
	buf := make([]byte, 0, 64*1024)
	sc.Buffer(buf, mcpHTTPMaxBody)
	var dataLines []string
	var dataSize int
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			if len(dataLines) > 0 {
				payload := strings.Join(dataLines, "\n")
				if matchesSSEResponse(payload, responseID) {
					return json.RawMessage([]byte(payload)), nil
				}
				dataLines = nil
				dataSize = 0
			}
			continue
		}
		if strings.HasPrefix(line, "data:") {
			value := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			dataSize += len(value) + 1
			if dataSize > mcpHTTPMaxBody {
				return nil, core.TooLarge
			}
			dataLines = append(dataLines, value)
		}
	}
	if err := sc.Err(); err != nil {
		if err == bufio.ErrTooLong {
			return nil, core.TooLarge
		}
		return nil, err
	}
	if len(dataLines) > 0 {
		payload := strings.Join(dataLines, "\n")
		if matchesSSEResponse(payload, responseID) {
			return json.RawMessage([]byte(payload)), nil
		}
	}
	return nil, core.Malformed
}

func matchesSSEResponse(payload string, responseID *int) bool {
	if responseID == nil {
		return strings.TrimSpace(payload) != ""
	}
	var fields map[string]json.RawMessage
	return json.Unmarshal([]byte(payload), &fields) == nil &&
		(len(fields["result"]) > 0 || len(fields["error"]) > 0) &&
		matchesJSONResponseID(fields["id"], *responseID)
}

const mcpHTTPMethodNotFound = -32601

type mcpHTTPRPCError struct {
	method string
	code   int64
}

func (e *mcpHTTPRPCError) Error() string {
	return fmt.Sprintf("%v: mcp http %s failed", core.Denied, e.method)
}

func (e *mcpHTTPRPCError) Unwrap() error {
	return core.Denied
}

func (op *mcpHTTPOperation) roundTrip(ctx context.Context, id int, method string, params any) (json.RawMessage, error) {
	body, session, err := op.post(ctx, map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}, &id)
	if err != nil {
		return nil, err
	}
	if len(body) == 0 {
		return nil, core.Malformed
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(body, &fields); err != nil || !matchesJSONResponseID(fields["id"], id) {
		return nil, core.Malformed
	}
	result, hasResult := fields["result"]
	rpcErrorRaw := fields["error"]
	if len(rpcErrorRaw) > 0 && string(bytes.TrimSpace(rpcErrorRaw)) != "null" {
		var version string
		var rpcError map[string]json.RawMessage
		if json.Unmarshal(fields["jsonrpc"], &version) != nil || version != "2.0" ||
			hasResult || json.Unmarshal(rpcErrorRaw, &rpcError) != nil {
			return nil, core.Malformed
		}
		var code *int64
		var message *string
		if json.Unmarshal(rpcError["code"], &code) != nil || code == nil ||
			json.Unmarshal(rpcError["message"], &message) != nil || message == nil {
			return nil, core.Malformed
		}
		return nil, &mcpHTTPRPCError{method: method, code: *code}
	}
	if !hasResult {
		return nil, core.Malformed
	}
	if method == "initialize" {
		op.session = session
	}
	return result, nil
}

func matchesJSONResponseID(raw json.RawMessage, id int) bool {
	if len(raw) == 0 || (raw[0] != '-' && (raw[0] < '0' || raw[0] > '9')) {
		return false
	}
	number := string(raw)
	if i := strings.IndexAny(number, "eE"); i >= 0 {
		exponent, err := strconv.Atoi(number[i+1:])
		// Bound the work of Rat.SetString. Beyond this range, a nonzero
		// mantissa cannot represent an int, given its encoded length.
		if err != nil || exponent < -len(number)-20 || exponent > len(number)+20 {
			return id == 0 && strings.Trim(number[:i], "-0.") == ""
		}
	}
	value, ok := new(big.Rat).SetString(number)
	return ok && value.IsInt() && value.Num().Cmp(big.NewInt(int64(id))) == 0
}

func QualifyStreamableHTTPMCP(ctx context.Context, endpoint string) (StdioProbeResult, error) {
	ctx, cancel := context.WithTimeout(ctx, mcpHTTPProbeTimeout)
	defer cancel()
	if _, err := validateMCPHTTPEndpoint(endpoint); err != nil {
		return StdioProbeResult{}, err
	}
	op := mcpHTTPOperation{endpoint: endpoint}
	initResult, err := op.roundTrip(ctx, 1, "initialize", map[string]any{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "polis-capability-probe", "version": "0.15.0"},
	})
	if err != nil {
		return StdioProbeResult{}, err
	}
	if _, _, err := op.post(ctx, map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized", "params": map[string]any{}}, nil); err != nil {
		return StdioProbeResult{}, err
	}
	toolsResult, resourceID, err := probeToolPages(func(id int, params map[string]any) (json.RawMessage, error) {
		return op.roundTrip(ctx, id, "tools/list", params)
	})
	if err != nil {
		return StdioProbeResult{}, err
	}
	resourcesResult, err := op.roundTrip(ctx, resourceID, "resources/list", map[string]any{})
	if err != nil {
		var rpcErr *mcpHTTPRPCError
		if !errors.As(err, &rpcErr) || rpcErr.code != mcpHTTPMethodNotFound {
			return StdioProbeResult{}, err
		}
		resourcesResult = json.RawMessage(`{"resources":[]}`)
	}
	result, err := probeResult(initResult, toolsResult, resourcesResult)
	if err != nil {
		return StdioProbeResult{}, err
	}
	result.NetworkRestricted = false
	return result, nil
}

func CallStreamableHTTPMCPTool(ctx context.Context, endpoint, toolName string, arguments json.RawMessage) (StdioCallResult, error) {
	if toolName == "" || strings.ContainsAny(toolName, "\r\n\t") {
		return StdioCallResult{}, core.Malformed
	}
	if len(arguments) == 0 {
		arguments = json.RawMessage(`{}`)
	}
	if !json.Valid(arguments) || len(arguments) > maxToolCallArguments {
		if len(arguments) > maxToolCallArguments {
			return StdioCallResult{}, core.TooLarge
		}
		return StdioCallResult{}, core.Malformed
	}
	ctx, cancel := context.WithTimeout(ctx, mcpHTTPCallTimeout)
	defer cancel()
	if _, err := validateMCPHTTPEndpoint(endpoint); err != nil {
		return StdioCallResult{}, err
	}
	op := mcpHTTPOperation{endpoint: endpoint}
	initResult, err := op.roundTrip(ctx, 1, "initialize", map[string]any{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "polis-tool-call", "version": "0.15.0"},
	})
	if err != nil {
		return StdioCallResult{}, err
	}
	if _, _, err := op.post(ctx, map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized", "params": map[string]any{}}, nil); err != nil {
		return StdioCallResult{}, err
	}
	var init struct {
		ProtocolVersion string `json:"protocolVersion"`
		ServerInfo      struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"serverInfo"`
	}
	if err = json.Unmarshal(initResult, &init); err != nil {
		return StdioCallResult{}, core.Malformed
	}
	callResult, err := op.roundTrip(ctx, 2, "tools/call", map[string]any{
		"name":      toolName,
		"arguments": json.RawMessage(arguments),
	})
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return StdioCallResult{ProtocolVersion: init.ProtocolVersion, ServerName: init.ServerInfo.Name, ServerVersion: init.ServerInfo.Version, ToolsCalled: 1}, context.DeadlineExceeded
		}
		return StdioCallResult{ProtocolVersion: init.ProtocolVersion, ServerName: init.ServerInfo.Name, ServerVersion: init.ServerInfo.Version, ToolsCalled: 1}, err
	}
	if len(callResult) > mcpCallMaxResult {
		return StdioCallResult{ProtocolVersion: init.ProtocolVersion, ServerName: init.ServerInfo.Name, ServerVersion: init.ServerInfo.Version, ToolsCalled: 1}, core.TooLarge
	}
	var envelope struct {
		IsError bool `json:"isError"`
	}
	_ = json.Unmarshal(callResult, &envelope)
	return StdioCallResult{ProtocolVersion: init.ProtocolVersion, ServerName: init.ServerInfo.Name, ServerVersion: init.ServerInfo.Version, Result: callResult, IsError: envelope.IsError, ToolsCalled: 1}, nil
}
