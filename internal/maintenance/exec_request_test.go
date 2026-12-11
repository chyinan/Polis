package maintenance

import (
	"strings"
	"testing"
)

func TestValidateExecRequestDirAndTimeout(t *testing.T) {
	go1 := []string{"go", "vet", "./..."}

	// Defaults: repository root and 120 seconds.
	got, err := ValidateExecRequest(ExecRequest{Command: go1})
	if err != nil {
		t.Fatal(err)
	}
	if got.Dir != "" || got.TimeoutSeconds != 120 {
		t.Fatalf("defaults = %+v", got)
	}

	// Timeout bounds are inclusive at 10 and 600.
	for _, seconds := range []int{10, 600} {
		if _, err := ValidateExecRequest(ExecRequest{Command: go1, TimeoutSeconds: seconds}); err != nil {
			t.Errorf("timeout %d rejected: %v", seconds, err)
		}
	}
	for _, seconds := range []int{9, 601, -1, 9999} {
		if _, err := ValidateExecRequest(ExecRequest{Command: go1, TimeoutSeconds: seconds}); err == nil {
			t.Errorf("timeout %d accepted", seconds)
		}
	}

	// Directories are normalized to a clean relative path.
	normalized := map[string]string{
		"internal/kernel":  "internal/kernel",
		"internal/kernel/": "internal/kernel",
		"./cmd/polis":      "cmd/polis",
		"a//b":             "a/b",
		".":                "",
		"":                 "",
	}
	for in, want := range normalized {
		got, err := ValidateExecRequest(ExecRequest{Command: go1, Dir: in})
		if err != nil || got.Dir != want {
			t.Errorf("dir %q = %q, %v; want %q", in, got.Dir, err, want)
		}
	}

	// Anything that could leave the snapshot root is refused.
	bad := []string{"../x", "a/../../b", "a/..", "..", "/etc", "C:/x", "a\\b", "a\x00b", strings.Repeat("d", 257)}
	for _, dir := range bad {
		if _, err := ValidateExecRequest(ExecRequest{Command: go1, Dir: dir}); err == nil {
			t.Errorf("dir %q accepted", dir)
		}
	}

	// The command is still validated, and the caller's argv is copied.
	if _, err := ValidateExecRequest(ExecRequest{Command: []string{"-rf"}}); err == nil {
		t.Error("command validation was skipped")
	}
	in := []string{"go", "build"}
	out, err := ValidateExecRequest(ExecRequest{Command: in})
	if err != nil {
		t.Fatal(err)
	}
	out.Command[0] = "changed"
	if in[0] != "go" {
		t.Error("validated request aliases the caller's argv")
	}
}
