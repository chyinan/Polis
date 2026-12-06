package codex

import (
	"context"
	"encoding/json"
	"testing"
)

func TestCompactionRecoveryRetriesNullSnapshot(t *testing.T) {
	recovery, err := NewCompactionRecovery(t.TempDir(), "task-test")
	if err != nil {
		t.Fatal(err)
	}
	recovery.pending = true
	recovery.synchronous = true
	ctx := context.Background()
	client := &Client{}
	const data = `{"task":"task-test"}`
	const records = `{"checkpoint":"saved"}`
	calls := 0
	opts := TurnOptions{CompactionState: func(context.Context) (json.RawMessage, error) {
		calls++
		if calls == 1 {
			return json.RawMessage(" \n null \t"), nil
		}
		return json.RawMessage(records), nil
	}}
	read := func(id string) json.RawMessage {
		t.Helper()
		result := recovery.afterTool(ctx, client, opts, "work_current", id, []byte(`{"data":`+data+`}`))
		var response struct {
			Data json.RawMessage `json:"data"`
			Recovery json.RawMessage `json:"compaction_recovery"`
		}
		if err := json.Unmarshal(result, &response); err != nil {
			t.Fatal(err)
		}
		if string(response.Data) != data {
			t.Fatalf("%s data = %s, want %s", id, response.Data, data)
		}
		return response.Recovery
	}
	packet := read("read-1")
	var first struct { Records json.RawMessage `json:"polis_records"` }
	if err := json.Unmarshal(packet, &first); err != nil { t.Fatal(err) }
	if string(first.Records) != `{"status":"snapshot unavailable; retry work_current"}` {
		t.Fatalf("first recovery records = %s", first.Records)
	}
	if !recovery.pending { t.Fatal("pending cleared after null snapshot") }
	packet = read("read-2")
	var second struct { Records json.RawMessage `json:"polis_records"` }
	if err := json.Unmarshal(packet, &second); err != nil { t.Fatal(err) }
	if string(second.Records) != records { t.Fatalf("second recovery records = %s, want %s", second.Records, records) }
	if recovery.pending { t.Fatal("pending remains after valid snapshot") }
	if packet := read("read-3"); packet != nil { t.Fatalf("third read repeated recovery packet: %s", packet) }
	if calls != 2 { t.Fatalf("snapshot callback called %d times, want 2", calls) }
}
