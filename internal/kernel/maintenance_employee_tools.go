package kernel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"polis/internal/core"
	"polis/internal/maintenance"
	"polis/internal/runner"
)

const (
	repositoryExecTimeout   = 30 * time.Second
	repositoryExecMaxOutput = 64 << 10
)

type MaintenanceEmployeeTools struct {
	Case            MaintenanceCase
	Engine          maintenance.Engine
	SupervisorPhase string
}

func isMaintenanceTool(name string) bool {
	switch name {
	case "repository_list", "repository_read", "repository_search", "repository_write", "repository_edit", "repository_remove", "repository_diff", "repository_verify", "repository_exec", "repository_evidence", "evolution_no_change":
		return true
	}
	return false
}

func decodeRepositoryArguments(raw []byte, args any) error {
	if len(raw) > 128<<10 {
		return core.TooLarge
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return core.Malformed
	}
	d := json.NewDecoder(bytes.NewReader(trimmed))
	d.DisallowUnknownFields()
	if err := d.Decode(args); err != nil || d.Decode(new(any)) != io.EOF {
		return core.Malformed
	}
	return nil
}

func (t EmployeeTools) callMaintenanceTool(ctx context.Context, name, key string, raw []byte) (ToolResult, error) {
	if name == "evolution_no_change" {
		var args struct{ Summary string }
		if err := decodeRepositoryArguments(raw, &args); err != nil {
			return ToolResult{}, err
		}
		err := t.Kernel.FinishEvolutionInspectionForWorker(ctx, t.Binding, t.Maintenance.Case.ID, args.Summary, key)
		return ToolResult{Data: map[string]string{"status": "no_change"}}, err
	}
	// The case claim checks employee, session, task, mission, epoch and case
	// status under the company writer fence. The payload cannot choose a path
	// outside the checkout or name another case, repository, command or image.
	var c MaintenanceCase
	var revision string
	var err error
	if t.Maintenance.SupervisorPhase != "" {
		switch name {
		case "repository_list", "repository_read", "repository_search", "repository_evidence":
			c, revision, err = t.supervisorSource(ctx)
		default:
			return ToolResult{}, core.Denied
		}
	} else {
		c, err = t.Kernel.ClaimMaintenanceCaseForWorker(ctx, t.Binding, t.Maintenance.Case.ID, key+"-claim")
	}
	if err != nil {
		return ToolResult{}, err
	}
	engine, id := t.Maintenance.Engine, c.WorkspaceID()
	var data any
	switch name {
	case "repository_evidence":
		if t.Maintenance.SupervisorPhase != "review" {
			return ToolResult{}, core.Denied
		}
		var args struct {
			Section string
			Offset  int
		}
		if err := decodeRepositoryArguments(raw, &args); err != nil {
			return ToolResult{}, err
		}
		var content string
		switch args.Section {
		case "tests":
			content = c.Evidence.TestEvidence
		case "diff":
			content = c.Evidence.Diff
		default:
			return ToolResult{}, core.Malformed
		}
		page, err := pageOfEvidence(content, args.Offset)
		if err != nil {
			return ToolResult{}, err
		}
		if c.IsEvolution && args.Section == "diff" && len(content) > evidencePageBytes/2 {
			key := patchReceiptKey(t.Binding.task, revision, args.Offset)
			_, err = t.Kernel.TXWrite(ctx, t.Binding.scope, &t.Binding, key, "maintenance.review.patch", key, func(pgx.Tx) (Receipt, error) {
				return Receipt{ID: c.ID, Status: "patch_read", Revision: c.Revision}, nil
			})
			if err != nil {
				return ToolResult{}, err
			}
		}
		data = struct {
			evidencePage
			CandidateCommit string `json:"candidateCommit"`
		}{page, revision}
	case "repository_search":
		var args struct{ Path, Query string }
		if err := decodeRepositoryArguments(raw, &args); err != nil {
			return ToolResult{}, err
		}
		if revision == "" {
			snapshot, snapshotErr := engine.Snapshot(ctx, id)
			if snapshotErr != nil {
				err = snapshotErr
				break
			}
			revision = snapshot.CandidateCommit
		}
		data, err = engine.SearchRevision(ctx, revision, args.Path, args.Query)
	case "repository_read", "repository_diff":
		var args struct {
			Path   *string
			Offset int
		}
		if err := decodeRepositoryArguments(raw, &args); err != nil {
			return ToolResult{}, err
		}
		if (name == "repository_read") != (args.Path != nil) {
			return ToolResult{}, core.Malformed
		}
		var content string
		switch {
		case name == "repository_diff":
			content, err = engine.Diff(ctx, id)
		case revision != "":
			content, err = engine.ReadRevision(ctx, revision, *args.Path)
		default:
			content, err = engine.Read(ctx, id, *args.Path)
		}
		if err != nil {
			break
		}
		if args.Offset == 0 && len(content) <= evidencePageBytes {
			data = content
		} else {
			data, err = pageOfEvidence(content, args.Offset)
		}
	case "repository_list", "repository_remove":
		var args struct{ Path *string }
		if err := decodeRepositoryArguments(raw, &args); err != nil {
			return ToolResult{}, err
		}
		if args.Path == nil {
			return ToolResult{}, core.Malformed
		}
		switch name {
		case "repository_list":
			if revision != "" {
				data, err = engine.ListRevision(ctx, revision, *args.Path)
			} else {
				data, err = engine.List(ctx, id, *args.Path)
			}
		case "repository_remove":
			err = engine.Remove(ctx, id, *args.Path)
		}
	case "repository_write":
		var args struct{ Path, Content *string }
		if err := decodeRepositoryArguments(raw, &args); err != nil {
			return ToolResult{}, err
		}
		if args.Path == nil || args.Content == nil {
			return ToolResult{}, core.Malformed
		}
		err = engine.Write(ctx, id, *args.Path, *args.Content)
	case "repository_edit":
		var args struct{ Path, Before, After *string }
		if err := decodeRepositoryArguments(raw, &args); err != nil {
			return ToolResult{}, err
		}
		if args.Path == nil || args.Before == nil || args.After == nil || *args.Before == "" {
			return ToolResult{}, core.Malformed
		}
		err = engine.Edit(ctx, id, *args.Path, *args.Before, *args.After)
	case "repository_exec":
		var args struct{ Argv []string }
		if err := decodeRepositoryArguments(raw, &args); err != nil {
			return ToolResult{}, err
		}
		if args.Argv == nil {
			return ToolResult{}, core.Malformed
		}
		// A refused command is a structured result and never starts a process.
		command, policyErr := runner.DefaultCommandPolicy().Command(args.Argv)
		if policyErr != nil {
			return ToolResult{Error: "COMMAND_NOT_ALLOWED", Detail: policyErr.Error()}, nil
		}
		var execResult runner.ExecResult
		err = engine.WithTree(ctx, id, func(tree string) error {
			var runErr error
			execResult, runErr = runner.RunInDir(ctx, tree, command, repositoryExecTimeout, repositoryExecMaxOutput)
			return runErr
		})
		execResult.Output = maintenanceLogExcerpt(execResult.Output)
		data = execResult
	case "repository_verify":
		if err := decodeRepositoryArguments(raw, &struct{}{}); err != nil {
			return ToolResult{}, err
		}
		result, verifyErr := engine.Verify(ctx, id)
		if ctx.Err() != nil {
			return ToolResult{}, ctx.Err()
		}
		if result.BaseCommit == "" {
			result.BaseCommit = c.Evidence.BaseCommit
		}
		if len(result.Diff) > 512<<10 {
			result.Diff = ""
			verifyErr = errors.New("the patch exceeds 512 KiB; narrow the change before submitting it for review")
		}
		if verifyErr == nil && result.Passed && c.IsEvolution && c.Category != "request" && !result.AutonomousEvidence() {
			verifyErr = errors.New("add a regression test that executes and fails on the baseline and passes on the candidate, or new named tests for a new capability that pass on the candidate while the full baseline suite passes, then verify again")
		}
		result.Baseline.Output = maintenanceLogExcerpt(result.Baseline.Output)
		result.Candidate.Output = maintenanceLogExcerpt(result.Candidate.Output)
		if result.BaselineSuite != nil {
			suite := *result.BaselineSuite
			suite.Output = maintenanceLogExcerpt(suite.Output)
			result.BaselineSuite = &suite
		}
		reportData := struct {
			maintenance.VerificationResult
			Error string `json:"error,omitempty"`
		}{VerificationResult: result}
		if verifyErr != nil {
			reportData.Passed = false
			reportData.Error = maintenanceLogExcerpt(verifyErr.Error())
		}
		report, err := json.Marshal(reportData)
		if err != nil {
			return ToolResult{}, err
		}
		evidence := MaintenanceCandidateEvidence{ExpectedRevision: c.Revision, BaseCommit: result.BaseCommit, CandidateCommit: result.CandidateCommit, TestEvidence: string(report), Diff: result.Diff, Passed: reportData.Passed}
		_, err = t.Kernel.RecordMaintenanceCandidateForWorker(ctx, t.Binding, c.ID, evidence, key)
		if err != nil {
			return ToolResult{}, err
		}
		// Persist the diagnostics, then return just the result for passing runs.
		if reportData.Passed || reportData.Baseline.Outcome == "passed" {
			reportData.Baseline.Output = ""
		}
		if reportData.Candidate.Outcome == "passed" {
			reportData.Candidate.Output = ""
		}
		if reportData.BaselineSuite != nil && reportData.BaselineSuite.Outcome == "passed" {
			suite := *reportData.BaselineSuite
			suite.Output = ""
			reportData.BaselineSuite = &suite
		}
		return ToolResult{Data: reportData}, nil
	default:
		return ToolResult{}, core.Malformed
	}
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return ToolResult{}, err
		}
		return ToolResult{Error: "REPOSITORY_OPERATION_FAILED", Detail: err.Error()}, nil
	}
	if data == nil {
		data = map[string]string{"status": "applied"}
	}
	return ToolResult{Data: data}, nil
}

// Keep both diagnostics and final status visible within the stored evidence limit.
func maintenanceLogExcerpt(s string) string {
	const edge = 3 << 10
	if len(s) <= 2*edge {
		return s
	}
	return strings.ToValidUTF8(s[:edge], "") + "\n[... output truncated ...]\n" + strings.ToValidUTF8(s[len(s)-edge:], "")
}
