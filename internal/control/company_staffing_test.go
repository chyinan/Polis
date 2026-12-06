package control

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"polis/internal/kernel"
	"polis/internal/organization"
	"polis/internal/provider"
)

func TestStaffingChangesDuringMission(t *testing.T) {
	ctx := context.Background()
	dsn := r05b5TestDSN(t)
	k, err := kernel.Open(ctx, dsn, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	adapter, err := NewRealProviderWorkerAdapter(k, provider.NewFakeRuntime(provider.FakeRuntimeConfig{TurnDelay: 4 * time.Second}))
	if err != nil {
		t.Fatal(err)
	}
	service := NewService(k, adapter)
	defer service.Close()
	first := organization.EmployeeDraft{ID: "research", DisplayName: "Researcher", Role: "Investigate", ModelProfile: "company-default"}
	second := organization.EmployeeDraft{ID: "editor", DisplayName: "Editor", Role: "Edit", ModelProfile: "company-default", ManagerID: first.ID}
	company := fmt.Sprintf("staff-%x", time.Now().UnixNano())
	draft := organization.CompanyDraft{ID: company, Name: "Team", WorkspaceRoot: t.TempDir(), Roster: []organization.EmployeeDraft{first, second}}
	if _, err = service.CreateCompany(ctx, CreateCompanyRequest{CompanyDraft: draft, RequestID: "create-company"}); err != nil {
		t.Fatal(err)
	}
	contract := r05b5AcceptanceContract()
	created, err := service.CreateMission(ctx, company, CreateMissionRequest{Title: "Team output", Goal: "Publish the requested artifact", AcceptanceContract: &contract, RequestID: "create-work"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.StartMission(ctx, company, MissionCommandRequest{MissionID: created.TargetID, RequestID: "start"})
	if err != nil {
		t.Fatal(err)
	}
	count := func(q string, want int) {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, q, company).Scan(&n); err != nil || n != want {
			t.Fatalf("%s: count=%d want=%d err=%v", q, n, want, err)
		}
	}
	count("SELECT count(*) FROM worker_sessions WHERE company_id=$1 AND state='active'", 2)
	third := organization.EmployeeDraft{ID: "analyst", DisplayName: "Analyst", Role: "Verify", ModelProfile: "company-default", ManagerID: first.ID}
	draft.Roster = append(draft.Roster, third)
	save := func(key string) {
		t.Helper()
		if _, err := service.UpdateCompany(ctx, company, UpdateCompanyRequest{CompanyDraft: draft, RequestID: key}); err != nil {
			t.Fatal(err)
		}
	}
	save("expand")
	count("SELECT count(*) FROM worker_sessions WHERE company_id=$1 AND state='active'", 3)
	adapter.mu.Lock()
	sender := adapter.workers[company+"/"+created.TargetID+"/research"].binding
	receiver := adapter.workers[company+"/"+created.TargetID+"/analyst"].binding
	adapter.mu.Unlock()
	senderTools := kernel.EmployeeTools{Kernel: k, Binding: sender, ProductSurface: true}
	receiverTools := kernel.EmployeeTools{Kernel: k, Binding: receiver, ProductSurface: true}
	sent := senderTools.Call(ctx, "peer_send", "send-to-analyst", json.RawMessage(`{"recipient":"analyst","body":"Please verify the sample."}`))
	if sent.Error != "" || sent.Receipt == nil {
		t.Fatalf("send: %+v", sent)
	}
	received := receiverTools.Call(ctx, "peer_receive", "receive-from-research", json.RawMessage(`{}`))
	if received.Error != "" || received.Receipt == nil || received.Receipt.ID != sent.Receipt.ID {
		t.Fatalf("receive: %+v", received)
	}
	// Recovery reads preserve chronology, attribution and mailbox state.
	for _, instruction := range []kernel.OperatorInstructionInput{
		{MissionID: created.TargetID, TaskID: receiver.TaskID(), EmployeeID: "analyst", Content: "Inspect the pending sample."},
		{MissionID: created.TargetID, EmployeeID: "research", Content: "Only for the research employee."},
	} {
		if _, err := k.TXCreateOperatorInstruction(ctx, k.LocalScope(company), instruction, "instruction-"+instruction.EmployeeID); err != nil {
			t.Fatal(err)
		}
	}
	newMail := senderTools.Call(ctx, "peer_send", "pending-peer-update", json.RawMessage(`{"recipient":"analyst","body":"The sample is ready."}`))
	if newMail.Error != "" {
		t.Fatal(newMail)
	}
	raw, err := k.CompactionState(ctx, receiver)
	if err != nil {
		t.Fatal(err)
	}
	var snapshot struct {
		Goal     string `json:"original_goal_recorded_at"`
		Assigned string `json:"assigned_at"`
		Notes    []struct {
			Content   string
			CreatedAt string `json:"created_at"`
		} `json:"recent_operator_instructions"`
		Mail []struct {
			Sender, Body string
			State        string `json:"delivery_state"`
			At           string `json:"sent_at"`
		} `json:"recent_peer_messages"`
	}
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.Goal == "" || snapshot.Assigned == "" || len(snapshot.Notes) != 1 || snapshot.Notes[0].CreatedAt == "" || snapshot.Notes[0].Content != "Inspect the pending sample." || len(snapshot.Mail) != 2 || snapshot.Mail[1].Sender != "research" || snapshot.Mail[1].State != "persisted" || snapshot.Mail[1].At == "" {
		t.Fatalf("unexpected recovery snapshot: %s", raw)
	}
	third.ManagerID = second.ID
	second.ManagerID = ""
	draft.Roster = []organization.EmployeeDraft{second, third}
	save("shrink")
	count("SELECT count(*) FROM worker_sessions WHERE company_id=$1 AND employee_id='research' AND state='stopped'", 1)
	count("SELECT count(*) FROM tasks WHERE company_id=$1 AND owner='research' AND state='blocked'", 1)
	list, err := service.ListCompanies(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range list {
		if c.ID == company {
			found = len(c.Roster) == 2
			for _, m := range c.Roster {
				if m.ID == "analyst" && m.ManagerID != "editor" {
					t.Fatalf("wrong manager %+v", m)
				}
			}
		}
	}
	if !found {
		t.Fatal("updated roster missing in directory")
	}
	// A returning employee resumes the same assignment and workspace.
	draft.Roster = append(draft.Roster, first)
	save("return")
	count("SELECT count(*) FROM worker_sessions WHERE company_id=$1 AND employee_id='research'", 2)
	deadline := time.Now().Add(12 * time.Second)
	for {
		var n int
		err := pool.QueryRow(ctx, "SELECT count(*) FROM artifacts WHERE company_id=$1", company).Scan(&n)
		if err != nil {
			t.Fatal(err)
		}
		if n == 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected three delivered artifacts, got %d", n)
		}
		time.Sleep(50 * time.Millisecond)
	}
	draft.Roster = []organization.EmployeeDraft{}
	save("retire-team")
	count("SELECT count(*) FROM employees WHERE company_id=$1 AND enabled", 0)
	count("SELECT count(*) FROM artifacts WHERE company_id=$1", 3)
}
