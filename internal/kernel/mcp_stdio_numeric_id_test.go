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

func TestStdioToolCallMatchesNumericResponseID(t *testing.T) {
	t.Run("result", func(t *testing.T) {
		var request bytes.Buffer
		reader := bufio.NewReader(strings.NewReader(`{"jsonrpc":"2.0","id":"2","result":{"text":"stale string"}}
{"jsonrpc":"2.0","id":2.0000000000000001,"result":{"text":"stale number"}}
{"jsonrpc":"2.0","id":2e0,"result":{"text":"current"}}
`))
		result, err := roundTrip(context.Background(), &request, reader, 2, "tools/call", nil)
		if err != nil || string(result) != `{"text":"current"}` {
			t.Fatalf("roundTrip returned result %q and error %v, want current result and nil error", result, err)
		}
	})

	t.Run("error", func(t *testing.T) {
		var request bytes.Buffer
		reader := bufio.NewReader(strings.NewReader(`{"jsonrpc":"2.0","id":2.0,"error":{"code":-32602,"message":"invalid params"}}
`))
		result, err := roundTrip(context.Background(), &request, reader, 2, "tools/call", nil)
		if len(result) != 0 || !errors.Is(err, core.Denied) {
			t.Fatalf("roundTrip returned result %q and error %v, want empty result and core.Denied", result, err)
		}
	})
}
