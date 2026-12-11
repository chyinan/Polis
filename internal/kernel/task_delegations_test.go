package kernel

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"polis/internal/codex"
)

func TestSummarizeDelegationsExposesDeliverableOnlyWhenSubmitted(t *testing.T) {
	records := []delegationRecord{
		{TaskID: "t-5", Owner: "emp-docs", State: "completed", Goal: "Write docs", Deliverable: []byte("docs done")},
		{TaskID: "t-2", Owner: "emp-frontend", State: "working", Goal: "Build UI", Deliverable: []byte("half-finished")},
		{TaskID: "t-4", Owner: "emp-qa", State: "candidate", Goal: "Test it", Deliverable: []byte("qa report")},
		{TaskID: "t-3", Owner: "emp-ops", State: "ready", Goal: "Deploy", Deliverable: []byte("not started")},
		{TaskID: "t-1", Owner: "emp-idle", State: "blocked", Goal: "Blocked job"},
	}
	views := summarizeDelegations(records)
	if len(views) != len(records) {
		t.Fatalf("views = %d, want %d", len(views), len(records))
	}
	wantOrder := []string{"t-1", "t-2", "t-3", "t-4", "t-5"}
	for i, id := range wantOrder {
		if views[i].TaskID != id {
			t.Fatalf("views[%d] = %s, want %s (ordered by task id)", i, views[i].TaskID, id)
		}
	}
	wantDeliverable := map[string]string{"t-4": "qa report", "t-5": "docs done"}
	for _, v := range views {
		if got := v.Deliverable; got != wantDeliverable[v.TaskID] {
			t.Fatalf("task %s (%s) deliverable = %q, want %q", v.TaskID, v.State, got, wantDeliverable[v.TaskID])
		}
	}
	if views[1].Owner != "emp-frontend" || views[1].State != "working" || views[1].Goal != "Build UI" {
		t.Fatalf("working child view = %+v", views[1])
	}
	// A submitted child with an empty workspace carries no deliverable key.
	raw, err := json.Marshal(summarizeDelegations([]delegationRecord{{TaskID: "t-9", Owner: "emp-qa", State: "candidate", Goal: "g"}}))
	if err != nil || strings.Contains(string(raw), "deliverable") {
		t.Fatalf("empty deliverable must be omitted: %s, %v", raw, err)
	}
}

func TestSummarizeDelegationsTruncatesUTF8(t *testing.T) {
	// 3-byte runes never align with the byte limits, so a naive cut would split one.
	goal := strings.Repeat("委", delegationGoalLimit)
	deliverable := strings.Repeat("交", delegationDeliverableLimit)
	views := summarizeDelegations([]delegationRecord{{TaskID: "t-1", Owner: "emp-qa", State: "completed", Goal: goal, Deliverable: []byte(deliverable)}})
	v := views[0]
	if len(v.Goal) > delegationGoalLimit || !utf8.ValidString(v.Goal) || v.Goal == "" {
		t.Fatalf("goal = %d bytes, valid=%v", len(v.Goal), utf8.ValidString(v.Goal))
	}
	if len(v.Deliverable) > delegationDeliverableLimit || !utf8.ValidString(v.Deliverable) || v.Deliverable == "" {
		t.Fatalf("deliverable = %d bytes, valid=%v", len(v.Deliverable), utf8.ValidString(v.Deliverable))
	}
	if !strings.HasPrefix(goal, v.Goal) || !strings.HasPrefix(deliverable, v.Deliverable) {
		t.Fatal("truncation must keep a prefix of the original text")
	}
	// Short ASCII text passes through untouched; invalid bytes are dropped.
	if got := clipDelegationText("short", delegationGoalLimit); got != "short" {
		t.Fatalf("short text = %q", got)
	}
	if got := clipDelegationText("a\xffb", delegationGoalLimit); got != "ab" || !utf8.ValidString(got) {
		t.Fatalf("invalid bytes = %q", got)
	}
}

func TestWorkCurrentKeepsHandoverShapeAndAddsDelegations(t *testing.T) {
	h := HandoverBundle{EmployeeID: "emp-backend", Contract: "c1"}
	plain, err := json.Marshal(h)
	if err != nil {
		t.Fatal(err)
	}
	with, err := json.Marshal(handoverWithDelegations{HandoverBundle: h, Delegations: []delegationView{{TaskID: "t-1", Owner: "emp-qa", State: "candidate", Goal: "Test", Deliverable: "ok"}}})
	if err != nil {
		t.Fatal(err)
	}
	var base, extended map[string]json.RawMessage
	if err = json.Unmarshal(plain, &base); err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(with, &extended); err != nil {
		t.Fatal(err)
	}
	if _, ok := base["delegations"]; ok {
		t.Fatal("the plain handover must not carry a delegations key")
	}
	for key, value := range base {
		if string(extended[key]) != string(value) {
			t.Fatalf("handover field %s changed: %s != %s", key, extended[key], value)
		}
	}
	var listed []delegationView
	if err = json.Unmarshal(extended["delegations"], &listed); err != nil || len(listed) != 1 || listed[0].Deliverable != "ok" {
		t.Fatalf("delegations = %s, %v", extended["delegations"], err)
	}
}

func TestWorkCurrentDelegationsHiddenFromMaintenanceAndReadOnly(t *testing.T) {
	h := HandoverBundle{EmployeeID: "emp-backend"}
	cases := map[string]EmployeeTools{
		"maintenance": {ProductSurface: true, Maintenance: &MaintenanceEmployeeTools{}},
		"read-only":   {ProductSurface: true, ReadOnly: true},
		"non-product": {},
	}
	for name, tools := range cases {
		result, err := tools.workCurrentResult(context.Background(), h, nil)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, plain := result.Data.(HandoverBundle); !plain {
			t.Fatalf("%s work_current returned %T, want the plain handover bundle", name, result.Data)
		}
	}
	// An upstream handover error is passed through untouched.
	failing := EmployeeTools{ProductSurface: true}
	if _, err := failing.workCurrentResult(context.Background(), h, context.Canceled); err != context.Canceled {
		t.Fatalf("handover error = %v, want context.Canceled", err)
	}
}

func TestTaskDelegateDescriptionPointsToWorkCurrentDelegations(t *testing.T) {
	base := len(codex.ProductEmployeeTools())
	if with := len(codex.ProductEmployeeToolsWithDelegation()); with != base+1 {
		t.Fatalf("delegation surface = %d tools, want the base %d plus task_delegate only", with, base)
	}
	var description string
	for _, raw := range codex.ProductEmployeeToolsWithDelegation() {
		tool := raw.(map[string]any)
		if tool["name"] == "polis_task_delegate" {
			description, _ = tool["description"].(string)
		}
	}
	if !strings.Contains(description, "work_current") || !strings.Contains(description, "delegations") || !strings.Contains(description, "deliverable") {
		t.Fatalf("task_delegate description does not explain how to collect results: %q", description)
	}
}
