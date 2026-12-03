// pattern: Functional Core
package organization

import "testing"

func TestValidateCompanyDraftRequiresRuntimeRoster(t *testing.T) {
	draft := CompanyDraft{
		ID:            "dogfood-company",
		Name:          "Dogfood Company",
		WorkspaceRoot: "C:/workspace/dogfood",
		Roster: []EmployeeDraft{
			{ID: "emp-planning", DisplayName: "Planner", Role: "planning", ModelProfile: "deterministic/fake"},
			{ID: "emp-backend", DisplayName: "Backend", Role: "backend", ModelProfile: "deterministic/fake"},
			{ID: "emp-frontend", DisplayName: "Frontend", Role: "frontend", ModelProfile: "deterministic/fake"},
			{ID: "emp-review", DisplayName: "Reviewer", Role: "review", ModelProfile: "deterministic/fake"},
		},
	}

	if err := ValidateCompanyDraft(draft); err != nil {
		t.Fatalf("ValidateCompanyDraft: %v", err)
	}
}

func TestValidateCompanyDraftRejectsDuplicateOrUnknownRosterMembers(t *testing.T) {
	draft := CompanyDraft{
		ID:            "dogfood-company",
		Name:          "Dogfood Company",
		WorkspaceRoot: "C:/workspace/dogfood",
		Roster: []EmployeeDraft{
			{ID: "emp-planning", DisplayName: "Planner", Role: "planning", ModelProfile: "deterministic/fake"},
			{ID: "emp-backend", DisplayName: "Backend", Role: "backend", ModelProfile: "deterministic/fake"},
			{ID: "emp-frontend", DisplayName: "Frontend", Role: "frontend", ModelProfile: "deterministic/fake"},
			{ID: "emp-frontend", DisplayName: "Reviewer", Role: "review", ModelProfile: "deterministic/fake"},
		},
	}

	if err := ValidateCompanyDraft(draft); err == nil {
		t.Fatal("ValidateCompanyDraft unexpectedly accepted duplicate roster member")
	}
}
func TestEditableReportingLines(t *testing.T) {
	member := EmployeeDraft{ID: "writer", DisplayName: "Writer", Role: "copy", ModelProfile: "company-default"}
	lead := EmployeeDraft{ID: "producer", DisplayName: "Producer", Role: "production", ModelProfile: "company-default"}
	member.ManagerID = lead.ID
	draft := CompanyDraft{ID: "studio", Name: "Studio", WorkspaceRoot: ".", Roster: []EmployeeDraft{member, lead}}
	if err := ValidateCompanyDraft(draft); err != nil {
		t.Fatal(err)
	}
	draft.Roster[1].ManagerID = member.ID
	if err := ValidateCompanyDraft(draft); err == nil {
		t.Fatal("reporting cycle accepted")
	}
	draft.Roster = draft.Roster[:1]
	if err := ValidateCompanyDraft(draft); err == nil {
		t.Fatal("missing manager accepted")
	}
	draft.Roster = []EmployeeDraft{}
	if err := ValidateCompanyDraft(draft); err != nil {
		t.Fatalf("empty company: %v", err)
	}
}
