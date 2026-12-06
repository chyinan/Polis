package kernel

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"polis/internal/core"
)

type MaintenanceCandidateEvidence struct {
	BaseCommit       string `json:"baseCommit"`
	CandidateCommit  string `json:"candidateCommit"`
	Diff             string `json:"diff"`
	TestEvidence     string `json:"testEvidence"`
	Passed           bool   `json:"passed"`
	ExpectedRevision int64  `json:"-"`
}

type MaintenanceCase struct {
	IsEvolution       bool                         `json:"isEvolution"`
	ReviewedCommit    string                       `json:"reviewedCommit"`
	TrialStatus       string                       `json:"trialStatus"`
	TrialReason       string                       `json:"trialReason"`
	InspectionSummary string                       `json:"inspectionSummary,omitempty"`
	ManagerName       string                       `json:"managerName,omitempty"`
	ID                string                       `json:"id"`
	CompanyID         string                       `json:"companyId"`
	Title             string                       `json:"title"`
	Description       string                       `json:"description"`
	Category          string                       `json:"category"`
	Status            string                       `json:"status"`
	Occurrences       int64                        `json:"occurrences"`
	LastObservationID string                       `json:"lastObservationId"`
	MissionID         string                       `json:"missionId"`
	MissionState      string                       `json:"missionState"`
	TaskState         string                       `json:"taskState"`
	EmployeeID        string                       `json:"employeeId"`
	Revision          int64                        `json:"revision"`
	Evidence          MaintenanceCandidateEvidence `json:"evidence"`
	CreatedAt         time.Time                    `json:"createdAt"`
	UpdatedAt         time.Time                    `json:"updatedAt"`
	AutoAttemptStatus string                       `json:"autoAttemptStatus"`
	AutoAttemptReason string                       `json:"autoAttemptReason"`
	AutoAttemptAt     *time.Time                   `json:"autoAttemptAt"`
}

func (c MaintenanceCase) WorkspaceID() string {
	return "repair-" + fingerprint([]string{c.CompanyID, c.ID})
}

var maintenanceCommitID = regexp.MustCompile(`^(?:[a-f0-9]{40}|[a-f0-9]{64})$`)

const maintenanceMetadata = `SELECT c.id,c.company_id,c.title,c.description,c.category,c.status,c.occurrences,
COALESCE(c.last_observation_id,''),COALESCE(c.mission_id,''),COALESCE(m.state,''),
COALESCE((SELECT t.state FROM tasks t WHERE t.company_id=c.company_id AND t.mission_id=c.mission_id AND t.owner=c.employee_id AND t.kind='compat'),''),
COALESCE(c.employee_id,''),COALESCE((SELECT boss.display_name FROM employees e JOIN employees boss ON boss.company_id=e.company_id AND boss.id=e.manager_id AND boss.enabled WHERE e.company_id=c.company_id AND e.id=c.employee_id),''),
c.revision,c.base_commit,c.candidate_commit,`

const maintenanceFrom = `,c.passed,c.created_at,c.updated_at,c.auto_attempt_status,c.auto_attempt_reason,c.auto_attempt_at,
c.is_evolution,c.reviewed_commit,c.trial_status,c.trial_reason,c.inspection_summary
FROM maintenance_cases c JOIN companies owner ON owner.id=c.company_id AND owner.self_evolution AND owner.state='active'
LEFT JOIN missions m ON m.company_id=c.company_id AND m.id=c.mission_id`

const maintenanceSelect = maintenanceMetadata + "c.diff,c.test_evidence" + maintenanceFrom

func scanMaintenanceCase(row pgx.Row) (MaintenanceCase, error) {
	var c MaintenanceCase
	err := row.Scan(&c.ID, &c.CompanyID, &c.Title, &c.Description, &c.Category, &c.Status, &c.Occurrences,
		&c.LastObservationID, &c.MissionID, &c.MissionState, &c.TaskState, &c.EmployeeID, &c.ManagerName, &c.Revision, &c.Evidence.BaseCommit,
		&c.Evidence.CandidateCommit, &c.Evidence.Diff, &c.Evidence.TestEvidence, &c.Evidence.Passed, &c.CreatedAt, &c.UpdatedAt,
		&c.AutoAttemptStatus, &c.AutoAttemptReason, &c.AutoAttemptAt, &c.IsEvolution, &c.ReviewedCommit, &c.TrialStatus, &c.TrialReason, &c.InspectionSummary)
	if errors.Is(err, pgx.ErrNoRows) {
		return MaintenanceCase{}, core.OutOfScope
	}
	return c, err
}

func (k *Kernel) GetMaintenanceCase(ctx context.Context, companyID, caseID string) (MaintenanceCase, error) {
	return scanMaintenanceCase(k.pool.QueryRow(ctx, maintenanceSelect+" WHERE c.company_id=$1 AND c.id=$2", companyID, caseID))
}

func (k *Kernel) GetMaintenanceCaseForMission(ctx context.Context, companyID, missionID string) (MaintenanceCase, error) {
	// A plain mission has no repair link. A pre-upgrade linked mission cannot
	// fall back to ordinary dispatch when its company lacks the group mandate.
	var authorized bool
	err := k.pool.QueryRow(ctx, `SELECT co.self_evolution AND co.state='active' FROM maintenance_cases c
JOIN companies co ON co.id=c.company_id WHERE c.company_id=$1 AND c.mission_id=$2`, companyID, missionID).Scan(&authorized)
	if errors.Is(err, pgx.ErrNoRows) {
		return MaintenanceCase{}, core.OutOfScope
	}
	if err != nil {
		return MaintenanceCase{}, err
	}
	if !authorized {
		return MaintenanceCase{}, core.Denied
	}
	c, err := scanMaintenanceCase(k.pool.QueryRow(ctx, maintenanceSelect+" WHERE c.company_id=$1 AND c.mission_id=$2", companyID, missionID))
	if errors.Is(err, core.OutOfScope) {
		return MaintenanceCase{}, core.Denied
	}
	return c, err
}

func (k *Kernel) ListMaintenanceCases(ctx context.Context, companyID string) ([]MaintenanceCase, error) {
	if err := k.RequireSelfEvolutionCompany(ctx, companyID); err != nil {
		return nil, err
	}
	// Queue polling fetches metadata; only the selected detail reads potentially large logs and diffs.
	rows, err := k.pool.Query(ctx, maintenanceMetadata+"''::text,''::text"+maintenanceFrom+" WHERE c.company_id=$1 ORDER BY c.updated_at DESC,c.id", companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cases := []MaintenanceCase{}
	for rows.Next() {
		c, err := scanMaintenanceCase(rows)
		if err != nil {
			return nil, err
		}
		if c.IsEvolution {
			c.InspectionSummary = evolutionOutcome(c.Status, c.InspectionSummary)
		}
		cases = append(cases, c)
	}
	return cases, rows.Err()
}

var inspectionParagraphBreak = regexp.MustCompile(`\n[\t\r\n\p{Zs}]*\n`)
var inspectionApprovalPreamble = regexp.MustCompile(`^(?:批准|接收)[^。！？\n]*提交[ \t]*[a-f0-9]{7,64}\b(?s:.*?)(?:请[^。！？\n]*归档|将该提交[^。！？\n]*归档)`)

func evolutionOutcome(status, summary string) string {
	if status != "approved" {
		return summary
	}
	paragraphs := inspectionParagraphBreak.Split(strings.TrimSpace(summary), 3)
	if len(paragraphs) == 1 {
		return summary
	}
	first := strings.TrimSpace(paragraphs[0])
	if outcome := strings.TrimSpace(paragraphs[1]); outcome != "" && inspectionApprovalPreamble.MatchString(first) {
		return outcome
	}
	return first
}

func validMaintenanceText(value string, limit int) bool {
	return len(value) <= limit && utf8.ValidString(value) && !strings.ContainsRune(value, 0)
}

func (k *Kernel) CreateMaintenanceCase(ctx context.Context, companyID, title, description, requestID string) (MaintenanceCase, error) {
	title, description = strings.TrimSpace(title), strings.TrimSpace(description)
	if title == "" || description == "" || !validMaintenanceText(title, 200) || !validMaintenanceText(description, core.MaxContent) {
		return MaintenanceCase{}, core.Malformed
	}
	r, err := k.TXWrite(ctx, Scope{companyID}, nil, requestID, "maintenance.create", []string{title, description}, func(tx pgx.Tx) (Receipt, error) {
		id := newID()
		_, err := tx.Exec(ctx, `INSERT INTO maintenance_cases(company_id,id,title,description,category) VALUES($1,$2,$3,$4,'request')`, companyID, id, title, description)
		return Receipt{ID: id, Status: "queued"}, err
	})
	if err != nil {
		return MaintenanceCase{}, err
	}
	return k.GetMaintenanceCase(ctx, companyID, r.ID)
}

// Bind the draft before starting its worker. The normal mission slot remains authoritative.
func (k *Kernel) BindMaintenanceMission(ctx context.Context, companyID, caseID, missionID, employeeID, baseCommit, requestID string) (MaintenanceCase, error) {
	r, err := k.TXWrite(ctx, Scope{companyID}, nil, requestID, "maintenance.bind", []string{caseID, missionID, employeeID, baseCommit}, func(tx pgx.Tx) (Receipt, error) {
		return bindMaintenanceMissionTx(ctx, tx, companyID, caseID, missionID, employeeID, baseCommit)
	})
	if err != nil {
		return MaintenanceCase{}, err
	}
	return k.GetMaintenanceCase(ctx, companyID, r.ID)
}

func bindMaintenanceMissionTx(ctx context.Context, tx pgx.Tx, companyID, caseID, missionID, employeeID, baseCommit string) (Receipt, error) {
	if !core.ValidID(caseID) || !core.ValidID(missionID) || !core.ValidID(employeeID) || !maintenanceCommitID.MatchString(baseCommit) {
		return Receipt{}, core.Malformed
	}
	c, err := scanMaintenanceCase(tx.QueryRow(ctx, maintenanceSelect+" WHERE c.company_id=$1 AND c.id=$2", companyID, caseID))
	if err != nil {
		return Receipt{}, err
	}
	if c.MissionID == missionID && c.EmployeeID == employeeID && c.Evidence.BaseCommit == baseCommit {
		return Receipt{ID: caseID, Status: c.Status}, nil
	}
	if c.Status != "queued" || c.MissionID != "" {
		return Receipt{}, core.Conflict
	}
	if c.IsEvolution {
		s, err := scanEvolution(tx.QueryRow(ctx, evolutionStateSQL, companyID))
		if err != nil {
			return Receipt{}, err
		}
		if !s.Enabled || s.BaseCommit != baseCommit || s.PendingCaseID != "" {
			return Receipt{}, core.Conflict
		}
		allowed, err := hasEvolutionTeam(ctx, tx, companyID, employeeID)
		if err != nil {
			return Receipt{}, err
		}
		if !allowed {
			return Receipt{}, core.Denied
		}
	}
	tag, err := tx.Exec(ctx, `UPDATE maintenance_cases SET mission_id=$3,employee_id=$4,base_commit=$5,updated_at=now()
WHERE company_id=$1 AND id=$2 AND EXISTS (SELECT 1 FROM missions WHERE company_id=$1 AND id=$3 AND state='draft')
AND EXISTS (SELECT 1 FROM employees WHERE company_id=$1 AND id=$4 AND enabled AND NOT standby)
AND NOT EXISTS (SELECT 1 FROM maintenance_cases WHERE company_id=$1 AND mission_id=$3)`, companyID, caseID, missionID, employeeID, baseCommit)
	if err == nil && tag.RowsAffected() != 1 {
		return Receipt{}, core.Conflict
	}
	return Receipt{ID: caseID, Status: c.Status}, err
}

// An observation and its deduplicated maintenance case commit in the same transaction.
// Only the observation ID is linked; provider payloads can contain private diagnostics.
func recordMaintenanceIncident(ctx context.Context, tx pgx.Tx, b Binding, category, observationID string) error {
	if category == "" {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO maintenance_cases(company_id,id,title,description,category,last_observation_id)
SELECT $1,$2,$3,format('Worker %s reported %s in mission %s, task %s. Inspect worker observation %s and reproduce the failure before verifying a repair.',t.owner,$4::text,t.mission_id,t.id,$5::text),$4,$5
FROM tasks t JOIN companies co ON co.id=t.company_id AND co.self_evolution AND co.state='active' WHERE t.company_id=$1 AND t.id=$6
AND NOT EXISTS (SELECT 1 FROM maintenance_cases c WHERE c.company_id=t.company_id AND c.mission_id=t.mission_id)
ON CONFLICT (company_id,category) WHERE category NOT IN ('request','evolution') AND status NOT IN ('approved','rejected','failed','no_change')
DO UPDATE SET occurrences=maintenance_cases.occurrences+1,last_observation_id=EXCLUDED.last_observation_id,description=EXCLUDED.description,updated_at=now()`,
		b.scope.company, newID(), "Investigate "+category, category, observationID, b.task)
	return err
}

func maintenanceRuntimeFailure(reason string, evidence any) string {
	switch reason {
	case "provider_thread_start":
		return reason
	case "provider_initialization":
		// The provider's classifier supplies a fixed category. Never copy arbitrary exception text.
		fields, _ := evidence.(map[string]any)
		category, _ := fields["failure_category"].(string)
		switch category {
		case "context_cancelled":
			return ""
		case "process_handle_lost", "pipe_closed", "stdin_unavailable", "persistence_failed_before_initialize", "initialize_write_failed", "initialize_failed":
			return "provider_initialization_" + category
		default:
			return reason
		}
	default:
		return ""
	}
}

func maintenanceTurnFailure(state, outcome string) string {
	if outcome == "cancelled" || (state != "failed" && state != "inconclusive") {
		return ""
	}
	switch outcome {
	case "tool_failure", "transport_failure", "runtime_failure":
		return outcome
	default:
		return "provider_turn_failure"
	}
}
