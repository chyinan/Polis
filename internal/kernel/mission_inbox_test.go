package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestInboxDeliveryAndConcurrentRequirementChange(t *testing.T) {
	ctx := context.Background()
	k, scope, task := prepareProductDeliveryTask(t)
	defer k.Close()
	binding, process := activateProductDeliveryWorker(t, k, scope, task)
	defer stopProductDeliveryWorker(t, k, binding, process)
	other, err := k.PrepareAssignedProductTask(ctx, scope, task.Mission, "Review the deliverable", "prepare-reviewer", "emp-frontend")
	if err != nil {
		t.Fatal(err)
	}
	otherBinding, otherProcess := activateProductDeliveryWorker(t, k, scope, other)
	defer stopProductDeliveryWorker(t, k, otherBinding, otherProcess)
	writer := EmployeeTools{Kernel: k, Binding: binding, ProductSurface: true}
	peer := EmployeeTools{Kernel: k, Binding: otherBinding, ProductSurface: true}
	send := func(id, body string, change bool) string {
		t.Helper()
		args := mustJSON(t, map[string]any{"body": body, "recipient": binding.employee, "changes_requirements": change})
		result := peer.Call(ctx, "peer_send", id, args)
		if result.Error != "" || result.Receipt == nil {
			t.Fatalf("send: %+v", result)
		}
		return result.Receipt.ID
	}
	normal := send("note", "Testing now", false)
	if again := send("note", "Testing now", false); again != normal {
		t.Fatal("send retry duplicated message")
	}
	read := writer.Call(ctx, "team_list", "roster", []byte(`{}`))
	if read.Error != "" || read.PeerMessage == nil || read.PeerMessage.ID != normal || read.PeerMessage.Body != "Testing now" {
		t.Fatalf("inline: %+v", read)
	}
	// A replay must not consume the next unread message.
	next := send("update", "Test passed", false)
	replay := writer.Call(ctx, "team_list", "roster", []byte(`{}`))
	if replay.PeerMessage == nil || replay.PeerMessage.ID != normal {
		t.Fatalf("replayed inline: %+v", replay)
	}
	explicit := writer.Call(ctx, "peer_receive", "read-next", []byte(`{}`))
	if explicit.Receipt == nil || explicit.Receipt.ID != next {
		t.Fatalf("explicit: %+v", explicit)
	}

	waiting := make(chan ToolResult, 1)
	go func() { waiting <- writer.Call(ctx, "peer_receive", "wait", []byte(`{}`)) }()
	addr := peerInboxAddress{scope.company, binding.task}
	deadline := time.Now().Add(2 * time.Second)
	for {
		k.peerWaiters.mu.Lock()
		registered := len(k.peerWaiters.waiting[addr]) > 0
		k.peerWaiters.mu.Unlock()
		if registered {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("receiver did not register")
		}
		time.Sleep(time.Millisecond)
	}
	start := time.Now()
	wanted := send("wake", "Start review", false)
	select {
	case result := <-waiting:
		if result.Receipt == nil || result.Receipt.ID != wanted {
			t.Fatalf("wake: %+v", result)
		}
		t.Logf("sender call start to waiting receiver result: %v", time.Since(start))
	case <-time.After(2 * time.Second):
		t.Fatal("committed send did not wake receiver")
	}

	content := strings.Join(task.ValidationBinding.Contract.RequiredText, "\n")
	writeAndCheck := func(id, body string) {
		t.Helper()
		w, err := k.Workspace(ctx, binding)
		if err != nil {
			t.Fatal(err)
		}
		args := mustJSON(t, map[string]any{"expected_digest": w.Digest, "expected_revision": w.Revision, "content": body})
		if res := writer.Call(ctx, "workspace_replace", "write-"+id, args); res.Error != "" {
			t.Fatalf("write: %+v", res)
		}
		if res := writer.Call(ctx, "workspace_check", "check-"+id, []byte(`{}`)); res.Error != "" {
			t.Fatalf("check: %+v", res)
		}
	}
	writeAndCheck("v1", content)
	var changeID string
	submitKey := "tool-" + fingerprint([]string{binding.session, "attempt-v1"})[:60]
	handover, err := k.Handover(ctx, binding)
	if err != nil {
		t.Fatal(err)
	}
	receipt, _, err := k.txSubmitTaskDelivery(ctx, binding, handover.Task, submitKey, []byte(content), func(point productDeliveryFaultPoint) error {
		if point == productDeliveryAfterCASPublish {
			changeID = send("new-contract", "Use version two", true)
		}
		return nil
	})
	if !errors.Is(err, errPeerChangePending) || receipt.ID != changeID {
		t.Fatalf("concurrent change: %+v %v", receipt, err)
	}
	_, artifacts, _, state := productDeliveryCounts(t, k, scope, task)
	if artifacts != 0 || state != "working" {
		t.Fatalf("premature delivery: %s / %d", state, artifacts)
	}
	deferred := writer.Call(ctx, "task_submit", "attempt-v1", []byte(`{}`))
	if deferred.Error != "PEER_CHANGE_PENDING" || deferred.PeerMessage == nil || deferred.PeerMessage.ID != changeID || !deferred.PeerMessage.ChangesRequirements {
		t.Fatalf("deferred replay: %+v", deferred)
	}
	writeAndCheck("v2", content+"\nversion two")
	finalNote := send("fyi", "Looks good", false)
	delivered := writer.Call(ctx, "task_submit", "attempt-v2", json.RawMessage(`{}`))
	if delivered.Error != "" || delivered.Receipt == nil || delivered.Receipt.Status != "candidate" || delivered.PeerMessage == nil || delivered.PeerMessage.ID != finalNote {
		t.Fatalf("FYI at submission: %+v", delivered)
	}
}
