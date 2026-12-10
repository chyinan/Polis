package maintenance

import "testing"

func TestHasRegressionEvidence(t *testing.T) {
	passed := VerificationRun{Outcome: "passed", TestsPassed: 10}
	more := VerificationRun{Outcome: "passed", TestsPassed: 12}
	cases := []struct {
		name string
		r    VerificationResult
		want bool
	}{
		{"repaired failing baseline test", VerificationResult{Passed: true, Baseline: VerificationRun{Outcome: "test_failed", TestsFailed: 1}, Candidate: more, RepairedTests: []string{"p.TestX"}}, true},
		{"added tests on green baseline", VerificationResult{Passed: true, Baseline: passed, Candidate: more, RegressionTests: []string{"internal/p/x_test.go"}}, true},
		{"added tests reference new code", VerificationResult{Passed: true, Baseline: VerificationRun{Outcome: "build_failed", ExitCode: 1}, Candidate: more, RegressionTests: []string{"internal/p/x_test.go"}}, true},
		{"added tests already pass on baseline", VerificationResult{Passed: true, Baseline: more, Candidate: more, RegressionTests: []string{"internal/p/x_test.go"}}, false},
		{"build failure without added tests", VerificationResult{Passed: true, Baseline: VerificationRun{Outcome: "build_failed", ExitCode: 1}, Candidate: more}, false},
		{"no tests at all", VerificationResult{Passed: true, Baseline: passed, Candidate: passed}, false},
		{"candidate failed", VerificationResult{Baseline: VerificationRun{Outcome: "build_failed", ExitCode: 1}, Candidate: VerificationRun{Outcome: "test_failed", TestsFailed: 1}, RegressionTests: []string{"internal/p/x_test.go"}}, false},
	}
	for _, c := range cases {
		if got := c.r.HasRegressionEvidence(); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}
