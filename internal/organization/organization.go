// pattern: Functional Core
package organization

import (
	"fmt"
	"strings"
	"unicode"

	"polis/internal/core"
)

const (
	EmployeePlanning = "emp-planning"
	EmployeeBackend  = "emp-backend"
	EmployeeFrontend = "emp-frontend"
	EmployeeReview   = "emp-review"
	MaxCompanyName   = 200
	MaxWorkspaceRoot = 1024
	MaxEmployeeLabel = 120
	MaxEmployeeRole  = 120
	MaxModelProfile  = 200
)

// Employee IDs remain stable across staffing changes.
type EmployeeDraft struct {
	ManagerID    string `json:"managerId,omitempty"`
	Standby      bool   `json:"standby,omitempty"`
	ID           string `json:"id"`
	DisplayName  string `json:"displayName"`
	Role         string `json:"role"`
	ModelProfile string `json:"modelProfile"`
}

// A catalog selection identifies its CLI transport. Existing free-form profiles
// remain descriptive and inherit the effective company runtime.
type EmployeeModelSelection struct {
	Provider string
	Model    string
	Effort   string
}

func ParseEmployeeModelProfile(profile string) (EmployeeModelSelection, error) {
	transport, model, found := strings.Cut(strings.TrimSpace(profile), ":")
	if !found || (transport != "codex" && transport != "opencode") {
		return EmployeeModelSelection{}, nil
	}
	effort := ""
	if split := strings.LastIndexByte(model, '#'); split >= 0 {
		effort, model = model[split+1:], model[:split]
		if effort == "" {
			return EmployeeModelSelection{}, fmt.Errorf("employee model selection is missing its reasoning effort")
		}
	}
	if model == "" || strings.ContainsFunc(model+effort, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return EmployeeModelSelection{}, fmt.Errorf("invalid employee model selection")
	}
	if transport == "opencode" {
		provider, name, ok := strings.Cut(model, "/")
		if !ok || name == "" || provider == "" {
			return EmployeeModelSelection{}, fmt.Errorf("OpenCode employee model must use provider/model")
		}
	}
	return EmployeeModelSelection{Provider: transport, Model: model, Effort: effort}, nil
}

// CompanyDraft is the pure, user-facing organization configuration.
type CompanyDraft struct {
	UnlimitedTools *bool           `json:"unlimitedTools,omitempty"`
	ID             string          `json:"id"`
	Name           string          `json:"name"`
	WorkspaceRoot  string          `json:"workspaceRoot"`
	Roster         []EmployeeDraft `json:"roster"`
}

// DefaultRoster is an editable starter team.
func DefaultRoster() []EmployeeDraft {
	return []EmployeeDraft{
		{ID: EmployeePlanning, Standby: true, DisplayName: "规划工程师", Role: "planning", ModelProfile: "deterministic/fake"},
		{ID: EmployeeBackend, DisplayName: "后端工程师", Role: "backend", ModelProfile: "deterministic/fake"},
		{ID: EmployeeFrontend, DisplayName: "前端工程师", Role: "frontend", ModelProfile: "deterministic/fake"},
		{ID: EmployeeReview, Standby: true, DisplayName: "独立验收员", Role: "review", ModelProfile: "deterministic/fake"},
	}
}

// ValidateCompanyDraft checks the company roster and reporting relationships without I/O.
func ValidateCompanyDraft(draft CompanyDraft) error {
	if !core.ValidID(draft.ID) {
		return fmt.Errorf("invalid company id")
	}
	if value := strings.TrimSpace(draft.Name); value == "" || len(value) > MaxCompanyName {
		return fmt.Errorf("company name must be between 1 and %d characters", MaxCompanyName)
	}
	if value := strings.TrimSpace(draft.WorkspaceRoot); value == "" || len(value) > MaxWorkspaceRoot {
		return fmt.Errorf("workspace root must be between 1 and %d characters", MaxWorkspaceRoot)
	}
	if draft.Roster == nil {
		return fmt.Errorf("roster is required")
	}
	seen := make(map[string]string, len(draft.Roster))
	for _, employee := range draft.Roster {
		if _, exists := seen[employee.ID]; exists {
			return fmt.Errorf("company roster contains duplicate employee %q", employee.ID)
		}
		seen[employee.ID] = employee.ManagerID
		if !core.ValidID(employee.ID) {
			return fmt.Errorf("company roster contains unknown employee %q", employee.ID)
		}
		if value := strings.TrimSpace(employee.DisplayName); value == "" || len(value) > MaxEmployeeLabel {
			return fmt.Errorf("employee %q display name is invalid", employee.ID)
		}
		if value := strings.TrimSpace(employee.Role); value == "" || len(value) > MaxEmployeeRole {
			return fmt.Errorf("employee %q role is invalid", employee.ID)
		}
		if value := strings.TrimSpace(employee.ModelProfile); value == "" || len(value) > MaxModelProfile {
			return fmt.Errorf("employee %q model profile is invalid", employee.ID)
		}
		if _, err := ParseEmployeeModelProfile(employee.ModelProfile); err != nil {
			return fmt.Errorf("employee %q: %w", employee.ID, err)
		}
	}
	for id := range seen {
		path := map[string]bool{}
		for id != "" {
			manager, ok := seen[id]
			if !ok {
				return fmt.Errorf("manager %q is outside the roster", id)
			}
			if path[id] {
				return fmt.Errorf("reporting cycle at %q", id)
			}
			path[id] = true
			id = manager
		}
	}
	return nil
}
