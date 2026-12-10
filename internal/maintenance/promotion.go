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
	ErrInsufficientRegressionEvidence = errors.New("an autonomous change must make a named failing baseline test pass on the candidate, or add new named tests that pass on the candidate while the full baseline suite passes")
	ErrVerificationCoverage           = errors.New("package outside the configured Go checks")
	ErrIneligibleChange               = errors.New("改动超出自动试跑范围")
)

// changeKind 把改动路径归类，便于在拒绝原因里用中文说明规则。
func changeKind(name string) string {
	switch {
	case strings.HasSuffix(name, ".go") && (strings.HasPrefix(name, "internal/") || strings.HasPrefix(name, "cmd/polis/")):
		return "go_backend"
	case strings.HasPrefix(name, "desktop/"):
		return "desktop"
	case strings.HasPrefix(name, "frontend/"):
		return "frontend"
	case strings.HasPrefix(name, "db/migrations/"):
		return "migration"
	}
	return "other"
}

// ineligiblePathReason 返回面向操作员的中文原因，写明具体文件与规则。
func ineligiblePathReason(name string) error {
	var why string
	switch changeKind(name) {
	case "frontend":
		why = "属于前端文件，需要单独的前端构建与激活流程"
	case "migration":
		why = "属于数据库迁移，不在自动晋升白名单"
	default:
		why = "不在自动晋升白名单"
	}
	return fmt.Errorf("%w：%s %s（允许 internal/、cmd/polis/ 下的 .go 及随附的 desktop/ 文件）", ErrIneligibleChange, name, why)
}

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
	// A baseline that merely passes proves nothing about the change. A failing
	// baseline test must be repaired, or the added tests must require the new
	// code to build while the unmodified baseline suite passes in full.
	if !explicitlyRequested && !r.AutonomousEvidence() {
		return ErrInsufficientRegressionEvidence
	}
	return nil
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
// deployment. db/, migration scripts and project manifests are outside the
// Go backend release. The external trial boots against the existing schema.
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
	var desktopFiles []string
	for i := 0; i < len(rows); i += 2 {
		name := rows[i+1]
		if _, err := workspacePath(name, false); err != nil {
			return err
		}
		if changeKind(name) == "desktop" {
			// 桌面外壳文件只能随 Go 后端实质改动一起提交，不参与声明比较。
			fields := strings.Fields(strings.TrimPrefix(rows[i], ":"))
			if len(fields) != 5 || (fields[4] != "A" && fields[4] != "M" && fields[4] != "D") {
				return fmt.Errorf("unsupported source change: %s", name)
			}
			for j := range 2 {
				if fields[j] != "000000" && fields[j] != "100644" && fields[j] != "100755" {
					return fmt.Errorf("%w：%s 不是普通文件（不允许符号链接或子模块）", ErrIneligibleChange, name)
				}
			}
			desktopFiles = append(desktopFiles, name)
			continue
		}
		if changeKind(name) != "go_backend" {
			return ineligiblePathReason(name)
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
	changed := false
	for code, delta := range declarations {
		if delta == 0 {
			continue
		}
		if strings.HasPrefix(code, "internal/kernel\x00func openKernel(") {
			return fmt.Errorf("%w：internal/kernel 的 openKernel 数据库闸门被改动，不允许自动晋升", ErrIneligibleChange)
		}
		changed = true
	}
	if !changed {
		if len(desktopFiles) > 0 {
			return fmt.Errorf("%w：缺少实质源码变更：%s 属于桌面外壳，只能随 internal/ 或 cmd/polis/ 下的 Go 后端实质改动一起提交", ErrIneligibleChange, strings.Join(desktopFiles, "、"))
		}
		return fmt.Errorf("%w：缺少实质源码变更：只有注释、格式或测试文件变化，internal/ 或 cmd/polis/ 下至少要有一处可执行声明改变", ErrIneligibleChange)
	}
	return nil
}
