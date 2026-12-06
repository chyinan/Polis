package maintenance

import (
	"io"
	"strings"
	"testing"
)

func TestFailedVerificationKeepsTestNameInExcerpt(t *testing.T) {
	log := verificationLog{goJSON: true, text: cappedOutput{limit: 64 << 10}}
	ordinary := strings.Repeat(`{"Action":"output","Package":"sample/ledger","Output":"ordinary verifier output line\n"}`+"\n", 4096)
	for _, input := range []string{
		ordinary,
		`{"Action":"output","Package":"sample/ledger","Test":"TestSaveReceipt","Output":"--- FAIL: TestSaveReceipt (0.00s)\n"}` + "\n",
		`{"Action":"fail","Package":"sample/ledger","Test":"TestSaveReceipt"}` + "\n",
		ordinary,
	} {
		if _, err := io.WriteString(&log, input); err != nil {
			t.Fatal(err)
		}
	}

	run := log.result(1)
	if run.ExitCode != 1 || run.Outcome != "test_failed" || run.TestsFailed != 1 {
		t.Fatalf("got exitCode=%d outcome=%q testsFailed=%d, want 1, test_failed, 1",
			run.ExitCode, run.Outcome, run.TestsFailed)
	}
	const edge = 3 << 10
	excerpt := run.Output
	if len(excerpt) > 2*edge {
		excerpt = strings.ToValidUTF8(excerpt[:edge], "") + "\n[... output truncated ...]\n" +
			strings.ToValidUTF8(excerpt[len(excerpt)-edge:], "")
	}
	const name = "sample/ledger.TestSaveReceipt"
	if !strings.Contains(excerpt, name) {
		t.Fatalf("persisted verification excerpt is missing %q", name)
	}
}
