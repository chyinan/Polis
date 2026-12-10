package kernel

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"polis/internal/core"
)

// 服务端→客户端的请求（ping、roots/list 等）与客户端请求的 id 属于不同命名空间，
// 即使 id 恰好相同，也不能被 roundTrip 当作本次请求的响应。
func TestStdioRoundTripSkipsServerRequestWithMatchingID(t *testing.T) {
	t.Run("ping before result", func(t *testing.T) {
		var request bytes.Buffer
		reader := bufio.NewReader(strings.NewReader(`{"jsonrpc":"2.0","id":2,"method":"ping"}
{"jsonrpc":"2.0","id":2,"result":{"content":[]}}
`))
		result, err := roundTrip(context.Background(), &request, reader, 2, "tools/call", nil)
		if err != nil || string(result) != `{"content":[]}` {
			t.Fatalf("roundTrip returned result %q and error %v, want {\"content\":[]} and nil error", result, err)
		}
	})

	t.Run("roots list before error", func(t *testing.T) {
		var request bytes.Buffer
		reader := bufio.NewReader(strings.NewReader(`{"jsonrpc":"2.0","id":2,"method":"roots/list"}
{"jsonrpc":"2.0","id":2,"error":{"code":-32602,"message":"invalid params"}}
`))
		result, err := roundTrip(context.Background(), &request, reader, 2, "tools/call", nil)
		if len(result) != 0 || !errors.Is(err, core.Denied) {
			t.Fatalf("roundTrip returned result %q and error %v, want empty result and core.Denied", result, err)
		}
	})

	t.Run("matching id without result", func(t *testing.T) {
		var request bytes.Buffer
		reader := bufio.NewReader(strings.NewReader(`{"jsonrpc":"2.0","id":2}
`))
		result, err := roundTrip(context.Background(), &request, reader, 2, "tools/call", nil)
		if len(result) != 0 || !errors.Is(err, core.Malformed) {
			t.Fatalf("roundTrip returned result %q and error %v, want empty result and core.Malformed", result, err)
		}
	})
}
