package maintenance

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"path"
	"slices"
	"strings"
)

var (
	ErrInsufficientRegressionEvidence = errors.New("an autonomous change must repair a named failing baseline test or add new tests that pass on the candidate")
	ErrVerificationCoverage           = errors.New("package outside the configured Go checks")
	ErrIneligibleChange               = errors.New("改动超出自动试跑范围")
)

// CheckPromotion evaluates the kernel's stored verification receipt against
// Git objects. The caller supplies the recorded case origin, checks the active
// base and fences the approval on the case revision and independent review.
func (e Engine) CheckPromotion(ctx context.Context, baseCommit, candidateCommit, diff, testEvidence string, explicitlyRequested bool) error {
	if !commitID.MatchString(baseCommit) || !commitID.MatchString(candidateCommit) || baseCommit == candidateCommit || len(diff) == 0 || len(diff) > 512<<10 || len(testEvidence) > 128<<10 {
		return errors.New("promotion requires a changed, bounded patch and full commit IDs")
	}
	var receipt struct {
		VerificationResult
		Error string `json:"error"`
	}
	if err := json.Unmarshal([]byte(testEvidence), &receipt); err != nil || receipt.Error != "" || !receipt.Passed ||
		receipt.BaseCommit != baseCommit || receipt.CandidateCommit != candidateCommit ||
		!imageID.MatchString(receipt.Image) || !slices.Equal(receipt.Command, e.Verification.Command) {
		return errors.New("verification does not match the selected revisions and trusted test profile")
	}
	command := receipt.Command
	if len(command) < 5 || !slices.Equal(command[:4], []string{"go", "test", "-json", "-count=1"}) {
		return errors.New("automatic promotion requires the configured Go test profile")
	}
	for _, pattern := range command[4:] {
		if !goPackage.MatchString(pattern) {
			return errors.New("invalid Go test package pattern")
		}
	}
	if err := receipt.checkOutcomes(explicitlyRequested); err != nil {
		return err
	}
	if _, err := e.ResolveBase(ctx, baseCommit); err != nil {
		return err
	}
	ref, err := e.git(ctx, e.Repository, 256, "rev-parse", "--verify", "refs/polis/maintenance/"+candidateCommit)
	if err != nil || strings.TrimSpace(ref) != candidateCommit {
		return errors.New("approved candidate ref is unavailable or has changed")
	}
	parent, err := e.git(ctx, e.Repository, 512, "rev-list", "--parents", "-n", "1", candidateCommit)
	if err != nil || strings.TrimSpace(parent) != candidateCommit+" "+baseCommit {
		return errors.New("candidate must be a direct child of the approved baseline")
	}
	c := Candidate{BaseCommit: baseCommit, CandidateCommit: candidateCommit}
	actual, err := e.candidateDiff(ctx, c)
	if err != nil {
		return err
	}
	if actual != diff {
		return errors.New("stored patch differs from the selected Git revisions")
	}
	if err = e.checkBackendChanges(ctx, c, command[4:]); err != nil {
		return err
	}
	tree, tests, err := e.comparisonTree(ctx, c)
	if err != nil {
		return err
	}
	if tree != receipt.BaselineTree || !slices.Equal(tests, receipt.RegressionTests) {
		return errors.New("comparison source differs from the verified baseline and tests")
	}
	return nil
}

func (r VerificationResult) checkOutcomes(explicitlyRequested bool) error {
	if r.Candidate.ExitCode != 0 || r.Candidate.Outcome != "passed" || r.Candidate.TestsPassed <= 0 || r.Candidate.TestsFailed != 0 || len(r.MissingBaselineTests) != 0 {
		return errors.New("candidate did not pass the baseline test inventory")
	}
	switch r.Baseline.Outcome {
	case "passed":
		if r.Baseline.ExitCode != 0 || r.Baseline.TestsPassed <= 0 || r.Baseline.TestsFailed != 0 {
			return errors.New("invalid baseline pass")
		}
	case "test_failed":
		if r.Baseline.ExitCode <= 0 || r.Baseline.TestsFailed <= 0 {
			return errors.New("invalid baseline test failure")
		}
	case "build_failed":
		if r.Baseline.ExitCode <= 0 {
			return errors.New("invalid baseline build failure")
		}
	default:
		return errors.New("baseline comparison did not complete")
	}
	if explicitlyRequested {
		return nil
	}
	if !r.HasRegressionEvidence() {
		return ErrInsufficientRegressionEvidence
	}
	return nil
}

// HasRegressionEvidence is the single rule shared by the employee verifier and
// promotion. An autonomous change proves itself by repairing a named failing
// baseline test (bug fix) or by adding test files that demonstrate new
// behavior. The comparison baseline is the promoted base plus the added tests,
// and the promoted base builds, so a baseline build failure can only come from
// added tests referencing code the candidate introduces. On a passing
// baseline, skipped tests are not counted, so the candidate must pass strictly
// more tests, proving the added tests actually executed.
func (r VerificationResult) HasRegressionEvidence() bool {
	if !r.Passed && r.Candidate.Outcome != "passed" {
		return false
	}
	repaired := r.Baseline.Outcome == "test_failed" && len(r.RepairedTests) > 0 && strings.TrimSpace(r.RepairedTests[0]) != ""
	addedTests := len(r.RegressionTests) > 0 && strings.TrimSpace(r.RegressionTests[0]) != ""
	added := addedTests && r.Candidate.TestsPassed > 0 &&
		(r.Baseline.Outcome == "build_failed" || (r.Baseline.Outcome == "passed" && r.Candidate.TestsPassed > r.Baseline.TestsPassed))
	return repaired || added
}

func coversPackage(patterns []string, dir string) bool {
	for _, p := range patterns {
		if p == "./..." || p == "./"+dir {
			return true
		}
		if subtree, ok := strings.CutSuffix(p, "/..."); ok && ("./"+dir == subtree || strings.HasPrefix("./"+dir, subtree+"/")) {
			return true
		}
	}
	return false
}

// Compare executable declarations by package, so formatting, comments,
// test-only changes and moving a file within a package cannot trigger a
// deployment. SQL migrations under db/migrations/ and frontend/ sources are
// also promotable; the trial applies and builds them before activation.
// trialScopePath mirrors the regular expression of Assert-GoChanges in
// scripts/try-maintenance-version.ps1:
// ^(?:(?:internal|cmd/polis)/.+\.go|db/migrations/[^/]+\.sql|frontend/(?!node_modules/|dist/).+)$
func trialScopePath(name string) bool {
	for _, prefix := range []string{"internal/", "cmd/polis/"} {
		if rest, ok := strings.CutPrefix(name, prefix); ok && len(rest) > len(".go") && strings.HasSuffix(rest, ".go") {
			return true
		}
	}
	if rest, ok := strings.CutPrefix(name, "db/migrations/"); ok {
		return len(rest) > len(".sql") && strings.HasSuffix(rest, ".sql") && !strings.Contains(rest, "/")
	}
	if rest, ok := strings.CutPrefix(name, "frontend/"); ok {
		return rest != "" && !strings.HasPrefix(rest, "node_modules/") && !strings.HasPrefix(rest, "dist/")
	}
	return false
}

func (e Engine) checkBackendChanges(ctx context.Context, c Candidate, patterns []string) error {
	raw, err := e.git(ctx, e.Repository, diffLimit, "diff", "--raw", "--no-abbrev", "--no-renames", "-z", c.BaseCommit, c.CandidateCommit, "--")
	if err != nil {
		return err
	}
	rows := strings.Split(strings.TrimSuffix(raw, "\x00"), "\x00")
	if len(rows)%2 != 0 || len(rows) > 512 {
		return errors.New("invalid or oversized changed-path inventory")
	}
	declarations := make(map[string]int)
	changed := false
	for i := 0; i < len(rows); i += 2 {
		name := rows[i+1]
		if _, err := workspacePath(name, false); err != nil {
			return err
		}
		// Review must accept exactly what the isolated trial accepts
		// (Assert-GoChanges in scripts/try-maintenance-version.ps1); otherwise an
		// approved candidate can never pass the trial. Non-Go files must be SQL
		// migrations or frontend sources and must be ordinary files; Go backend
		// sources below still need verification coverage and a real declaration change.
		if !((strings.HasPrefix(name, "internal/") || strings.HasPrefix(name, "cmd/polis/")) && strings.HasSuffix(name, ".go")) {
			if !trialScopePath(name) {
				return fmt.Errorf("%w：%s 不在自动试跑范围内（只允许 internal/、cmd/polis/ 下的 Go 源码、db/migrations/*.sql 与 frontend/ 文件；desktop/、scripts/ 等改动需要新安装包）", ErrIneligibleChange, name)
			}
			fields := strings.Fields(strings.TrimPrefix(rows[i], ":"))
			if len(fields) != 5 || (fields[4] != "A" && fields[4] != "M" && fields[4] != "D") {
				return fmt.Errorf("unsupported source change: %s", name)
			}
			for j := range 2 {
				if fields[j] != "000000" && fields[j] != "100644" && fields[j] != "100755" {
					return fmt.Errorf("%w：%s 不是普通文件（不允许符号链接或子模块）", ErrIneligibleChange, name)
				}
			}
			changed = true
			continue
		}
		for _, part := range strings.Split(name, "/") {
			if part == "testdata" || part == "vendor" || strings.HasPrefix(part, ".") || strings.HasPrefix(part, "_") {
				return fmt.Errorf("%w: %s", ErrVerificationCoverage, name)
			}
		}
		if !coversPackage(patterns, path.Dir(name)) {
			return fmt.Errorf("%w: %s", ErrVerificationCoverage, name)
		}
		fields := strings.Fields(strings.TrimPrefix(rows[i], ":"))
		if len(fields) != 5 || (fields[4] != "A" && fields[4] != "M" && fields[4] != "D") {
			return fmt.Errorf("unsupported source change: %s", name)
		}
		for j := range 2 {
			if fields[j] == "000000" {
				continue
			}
			if fields[j] != "100644" && fields[j] != "100755" {
				return fmt.Errorf("expected regular Go source: %s", name)
			}
			if baselineTest(name) {
				continue
			}
			content, err := e.readBlob(ctx, fields[j+2])
			if err != nil {
				return err
			}
			source, err := parser.ParseFile(token.NewFileSet(), name, content, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			for _, declaration := range source.Decls {
				if g, ok := declaration.(*ast.GenDecl); ok && g.Tok == token.IMPORT {
					continue
				}
				var code bytes.Buffer
				if err := printer.Fprint(&code, token.NewFileSet(), declaration); err != nil {
					return err
				}
				key := path.Dir(name) + "\x00" + code.String()
				if j == 0 {
					declarations[key]--
				} else {
					declarations[key]++
				}
			}
		}
	}
	for _, delta := range declarations {
		if delta != 0 {
			changed = true
		}
	}
	if !changed {
		return fmt.Errorf("%w：缺少实质源码变更：只有注释、格式或测试文件变化，internal/ 或 cmd/polis/ 下至少要有一处可执行声明改变", ErrIneligibleChange)
	}
	return nil
}
