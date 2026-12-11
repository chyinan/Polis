// Mission inbox delivery for tool results and explicit waits.
package kernel

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

type MissionPeerMessage struct {
	ID                  string `json:"id"`
	Sender              string `json:"sender"`
	Body                string `json:"body"`
	ChangesRequirements bool   `json:"changes_requirements,omitempty"`
	Remaining           int    `json:"remaining,omitempty"`
}

type peerInboxAddress struct{ company, task string }

// The kernel owns the writer lease. Wakeups announce a commit; the database
// retains the message even when nobody is waiting.
type peerMessageWaiters struct {
	mu      sync.Mutex
	waiting map[peerInboxAddress]map[chan struct{}]struct{}
}

func (w *peerMessageWaiters) subscribe(addr peerInboxAddress) (<-chan struct{}, func()) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.waiting == nil {
		w.waiting = make(map[peerInboxAddress]map[chan struct{}]struct{})
	}
	if w.waiting[addr] == nil {
		w.waiting[addr] = make(map[chan struct{}]struct{})
	}
	ch := make(chan struct{}, 1)
	w.waiting[addr][ch] = struct{}{}
	return ch, func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		delete(w.waiting[addr], ch)
		if len(w.waiting[addr]) == 0 {
			delete(w.waiting, addr)
		}
	}
}

func (w *peerMessageWaiters) notify(addr peerInboxAddress) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for ch := range w.waiting[addr] {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

const unreadPeerMessages = ` FROM messages m JOIN events e ON e.company_id=m.company_id AND e.kind='mission.peer.sent' AND e.payload->>'id'=m.id
WHERE m.company_id=$1 AND m.task_id=$2 AND m.recipient=$3 AND m.delivery_state='persisted'`

var errPeerChangePending = errors.New("unread peer requirement change")

func acknowledgePeerMessage(ctx context.Context, tx pgx.Tx, b Binding, changesOnly bool) (Receipt, error) {
	var id, kind, sender, body string
	err := tx.QueryRow(ctx, "SELECT m.id,m.kind,m.sender,m.body"+unreadPeerMessages+" AND (NOT $4 OR m.kind='request') ORDER BY e.company_seq LIMIT 1 FOR UPDATE OF m", b.scope.company, b.task, b.employee, changesOnly).Scan(&id, &kind, &sender, &body)
	if err != nil {
		return Receipt{}, err
	}
	_, err = tx.Exec(ctx, "UPDATE messages SET delivery_state='acknowledged' WHERE company_id=$1 AND id=$2", b.scope.company, id)
	if err != nil {
		return Receipt{ID: id, Status: "acknowledged"}, err
	}
	// An acknowledged requirement change becomes part of the task goal in the
	// same transaction, so work_current, review and recovery all see it.
	if kind == "request" {
		var note string
		if err = tx.QueryRow(ctx, "SELECT flow_note FROM tasks WHERE company_id=$1 AND id=$2 FOR UPDATE", b.scope.company, b.task).Scan(&note); err != nil {
			return Receipt{ID: id, Status: "acknowledged"}, err
		}
		if next := requirementChangeNote(note, sender, body); next != note {
			_, err = tx.Exec(ctx, "UPDATE tasks SET flow_note=$3 WHERE company_id=$1 AND id=$2", b.scope.company, b.task, next)
		}
	}
	return Receipt{ID: id, Status: "acknowledged"}, err
}

// Most tool results have no mail. Check without taking the company writer
// lock; a send committed after this read remains pending for the next call.
func (t EmployeeTools) inlinePeerMessage(ctx context.Context, key string) (*MissionPeerMessage, error) {
	k, b := t.Kernel, t.Binding
	var available bool
	err := k.pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1"+unreadPeerMessages+") OR EXISTS(SELECT 1 FROM receipts WHERE company_id=$1 AND actor=$3 AND key=$4)", b.scope.company, b.task, b.employee, key).Scan(&available)
	if err != nil || !available {
		return nil, err
	}
	msg, err := t.takePeerMessage(ctx, key)
	if err != nil {
		return nil, err
	}
	msg.Remaining = t.remainingPeerMessages(ctx)
	return msg, nil
}

func (t EmployeeTools) takePeerMessage(ctx context.Context, key string) (*MissionPeerMessage, error) {
	k, b := t.Kernel, t.Binding
	receipt, err := k.TXWrite(ctx, b.scope, &b, key, "mission.peer.received", b.task, func(tx pgx.Tx) (Receipt, error) {
		return acknowledgePeerMessage(ctx, tx, b, false)
	})
	if err != nil {
		return nil, err
	}
	return t.readPeerMessage(ctx, receipt.ID)
}

func (t EmployeeTools) readPeerMessage(ctx context.Context, id string) (*MissionPeerMessage, error) {
	k, b := t.Kernel, t.Binding
	msg := MissionPeerMessage{ID: id}
	err := k.pool.QueryRow(ctx, "SELECT sender,body,kind='request' FROM messages WHERE company_id=$1 AND task_id=$2 AND id=$3", b.scope.company, b.task, id).Scan(&msg.Sender, &msg.Body, &msg.ChangesRequirements)
	return &msg, err
}

func (t EmployeeTools) receivePeerMessage(ctx context.Context, key string) (ToolResult, error) {
	b := t.Binding
	// Subscribe before looking for unread rows so a concurrent send cannot
	// fall between the initial query and the wait.
	wake, release := t.Kernel.peerWaiters.subscribe(peerInboxAddress{b.scope.company, b.task})
	defer release()
	timer := time.NewTimer(12 * time.Second)
	defer timer.Stop()
	for {
		msg, err := t.takePeerMessage(ctx, key)
		if err == nil {
			return ToolResult{Receipt: &Receipt{ID: msg.ID, Status: "acknowledged"}, Data: peerReceiveData(msg, t.remainingPeerMessages(ctx))}, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return ToolResult{}, err
		}
		select {
		case <-ctx.Done():
			return ToolResult{}, ctx.Err()
		case <-timer.C:
			return ToolResult{Data: peerReceiveData(nil, 0)}, nil
		case <-wake:
		}
	}
}

func (t EmployeeTools) deferredSubmission(ctx context.Context, receipt Receipt) (ToolResult, error) {
	msg, err := t.readPeerMessage(ctx, receipt.ID)
	if err != nil {
		return ToolResult{}, err
	}
	return ToolResult{Error: "PEER_CHANGE_PENDING", PeerMessage: msg, Detail: "Review this change, update and validate your workspace as needed, then make a new submission."}, nil
}
