package codex

import (
	"context"
	"encoding/json"
	"testing"
)

func TestCompactionRecoveryRetriesMalformedSnapshot(t *testing.T) {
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
	opts := TurnOptions{
		CompactionState: func(context.Context) (json.RawMessage, error) {
			calls++
			if calls == 1 {
				return json.RawMessage(`{"checkpoint":`), nil
			}
			return json.RawMessage(records), nil
		},
	}
	read := func(id string) json.RawMessage {
		t.Helper()
		result := recovery.afterTool(ctx, client, opts, "work_current", id, []byte(`{"data":`+data+`}`))
		var response struct {
			Data     json.RawMessage `json:"data"`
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
	checkRecords := func(id, want string) {
		t.Helper()
		packet := read(id)
		var payload struct {
			Records json.RawMessage `json:"polis_records"`
		}
		if err := json.Unmarshal(packet, &payload); err != nil {
			t.Fatalf("%s recovery packet = %s: %v", id, packet, err)
		}
		if string(payload.Records) != want {
			t.Fatalf("%s recovery packet = %s, want polis_records %s", id, packet, want)
		}
	}

	checkRecords("read-1", `{"status":"snapshot unavailable; retry work_current"}`)
	checkRecords("read-2", records)
	if packet := read("read-3"); packet != nil {
		t.Fatalf("read-3 repeated recovery packet: %s", packet)
	}
	if calls != 2 {
		t.Fatalf("snapshot callback called %d times, want 2", calls)
	}
}
