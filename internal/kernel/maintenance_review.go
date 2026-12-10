package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"polis/internal/core"
	"polis/internal/maintenance"
)

const evidencePageBytes = 16 << 10

type evidencePage struct {
	Text       string `json:"text"`
	NextOffset int    `json:"nextOffset,omitempty"`
	TotalBytes int    `json:"totalBytes"`
}

func pageOfEvidence(value string, offset int) (evidencePage, error) {
	if offset < 0 || offset > len(value) || (offset < len(value) && !utf8.RuneStart(value[offset])) {
		return evidencePage{}, core.Malformed
	}
	end := min(len(value), offset+evidencePageBytes)
	for end < len(value) && !utf8.RuneStart(value[end]) {
		end--
	}
	page := evidencePage{Text: value[offset:end], TotalBytes: len(value)}
	if end < len(value) {
		page.NextOffset = end
	}
	return page, nil
}

func inlineReviewEvidence(section, evidence string) string {
	if len(evidence) <= evidencePageBytes/2 {
		return evidence
	}
	return fmt.Sprintf("Read all %d bytes using repository_evidence with section %q, starting at offset 0 and following nextOffset.", len(evidence), section)
}

// Legacy review notes include a full copy of the diff and report. Keep the
// work order and commit in task context and present evidence once, at dispatch.
func (m *MaintenanceEmployeeTools) reviewNote(note string) string {
	e := m.Case.Evidence
	if e.CandidateCommit == "" {
		return note
	}
	evidence := "\n" + e.Diff + "\n" + e.TestEvidence
	if strings.HasSuffix(note, "\nCandidate "+e.CandidateCommit+evidence) {
		return strings.TrimSuffix(note, evidence)
	}
	return note
}

func (m *MaintenanceEmployeeTools) ReviewPrompt(note string) string {
	e := m.Case.Evidence
	tests := inlineReviewEvidence("tests", e.TestEvidence)
	var report maintenance.VerificationResult
	if err := json.Unmarshal([]byte(e.TestEvidence), &report); err == nil && report.CandidateCommit == e.CandidateCommit {
		tests = fmt.Sprintf("Baseline %s (%d passed, %d failed, exit %d). Candidate %s (%d passed, %d failed, exit %d). Repaired tests: %v. Command: %v. For detailed logs use repository_evidence with section tests.",
			report.Baseline.Outcome, report.Baseline.TestsPassed, report.Baseline.TestsFailed, report.Baseline.ExitCode,
			report.Candidate.Outcome, report.Candidate.TestsPassed, report.Candidate.TestsFailed, report.Candidate.ExitCode, report.RepairedTests, report.Command)
		if s := report.BaselineSuite; s != nil {
			tests += fmt.Sprintf(" Unmodified baseline suite %s (%d passed, %d failed, exit %d). New capability tests: %v.", s.Outcome, s.TestsPassed, s.TestsFailed, s.ExitCode, report.NewTests)
		}
	}
	return m.reviewNote(note) + "\nPatch:\n" + inlineReviewEvidence("diff", e.Diff) + "\nCheck results:\n" + tests
}

func patchReceiptKey(taskID, commit string, offset int) string {
	return "patch-" + fingerprint([]any{taskID, commit, offset})
}

// An autonomous approval must be based on the whole patch. Small patches
// are already present in the supervisor's prompt.
func requirePatchDelivery(ctx context.Context, tx pgx.Tx, s Scope, task Task, commit, diff string) error {
	if len(diff) <= evidencePageBytes/2 {
		return nil
	}
	var keys []string
	var offsets []int
	for offset := 0; ; {
		keys = append(keys, patchReceiptKey(task.ID, commit, offset))
		offsets = append(offsets, offset)
		page, err := pageOfEvidence(diff, offset)
		if err != nil {
			return err
		}
		if page.NextOffset == 0 {
			break
		}
		offset = page.NextOffset
	}
	var missing int
	err := tx.QueryRow(ctx, `SELECT i FROM unnest($3::text[]) WITH ORDINALITY pages(key,i)
WHERE NOT EXISTS(SELECT 1 FROM receipts r WHERE r.company_id=$1 AND r.actor=$2 AND r.key=pages.key)
ORDER BY i LIMIT 1`, s.company, task.Owner, keys).Scan(&missing)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return productDeliveryDenied("unread_patch", fmt.Sprintf("Read repository_evidence section diff from offset %d and follow nextOffset through the remaining pages before approval.", offsets[missing-1]), "decision", "complete patch delivery", "missing_diff_page")
}

// The direct manager can inspect the pinned source for only the current
// generation of the subordinate's assignment. This grants no editor access.
func supervisorMaintenanceCase(ctx context.Context, tx pgx.Tx, b Binding, caseID string) (MaintenanceCase, string, error) {
	var phase string
	err := tx.QueryRow(ctx, `SELECT h.flow_phase FROM tasks h
JOIN tasks p ON p.company_id=h.company_id AND p.id=h.flow_parent AND p.generation=h.flow_generation AND p.mission_id=h.mission_id
JOIN employees e ON e.company_id=p.company_id AND e.id=p.owner AND (e.manager_id=h.owner OR (h.flow_phase IN ('impact','acceptance') AND h.owner<>p.owner AND EXISTS(SELECT 1 FROM employees x WHERE x.company_id=h.company_id AND x.id=h.owner AND x.enabled AND NOT x.standby AND x.role_name=CASE h.flow_phase WHEN 'impact' THEN 'frontend' ELSE 'review' END)))
JOIN maintenance_cases c ON c.company_id=p.company_id AND c.mission_id=p.mission_id AND c.employee_id=p.owner
WHERE h.company_id=$1 AND h.id=$2 AND h.owner=$3 AND c.id=$4 AND h.state='working' AND
 ((h.flow_phase='plan' AND p.flow_phase='awaiting_plan' AND c.status IN ('queued','verification_failed')) OR
  (h.flow_phase IN ('review','impact','acceptance') AND p.state='candidate' AND c.status='candidate' AND c.passed))`,
		b.scope.company, b.task, b.employee, caseID).Scan(&phase)
	if errors.Is(err, pgx.ErrNoRows) {
		return MaintenanceCase{}, "", core.Denied
	}
	if err != nil {
		return MaintenanceCase{}, "", err
	}
	c, err := scanMaintenanceCase(tx.QueryRow(ctx, maintenanceSelect+" WHERE c.company_id=$1 AND c.id=$2 AND m.state='active'", b.scope.company, caseID))
	if specialist(phase) {
		phase = "review"
	}
	return c, phase, err
}

func (t EmployeeTools) supervisorSource(ctx context.Context) (MaintenanceCase, string, error) {
	tx, err := t.Kernel.pool.Begin(ctx)
	if err != nil {
		return MaintenanceCase{}, "", err
	}
	defer tx.Rollback(ctx)
	if err = t.Kernel.guard(ctx, tx, t.Binding.scope, &t.Binding); err != nil {
		return MaintenanceCase{}, "", err
	}
	c, phase, err := supervisorMaintenanceCase(ctx, tx, t.Binding, t.Maintenance.Case.ID)
	if err != nil {
		return MaintenanceCase{}, "", err
	}
	if phase != t.Maintenance.SupervisorPhase || c.Revision != t.Maintenance.Case.Revision {
		return MaintenanceCase{}, "", core.Conflict
	}
	commit := c.Evidence.BaseCommit
	if phase == "review" {
		commit = c.Evidence.CandidateCommit
	}
	if !maintenanceCommitID.MatchString(commit) {
		return MaintenanceCase{}, "", core.Integrity
	}
	return c, commit, nil
}
