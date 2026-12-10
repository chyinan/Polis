package maintenance

import (
	"strings"
	"testing"
)

func TestValidateExecCommand(t *testing.T) {
	bad := [][]string{nil, {""}, {"-rf"}, {"go", strings.Repeat("x", 1025)}, {"go", "a\x00b"}, make([]string, 33)}
	for _, argv := range bad {
		if ValidateExecCommand(argv) == nil {
			t.Errorf("expected rejection for %q", argv)
		}
	}
	if err := ValidateExecCommand([]string{"go", "build", "./..."}); err != nil {
		t.Fatal(err)
	}
}
