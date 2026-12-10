package kernel

import "testing"

func TestEvolutionCloseAllowedKeepsPassedCandidate(t *testing.T) {
	cases := []struct {
		status string
		passed bool
		want   bool
	}{
		{"candidate", true, false},
		{"approved", true, false},
		{"candidate", false, true},
		{"verification_failed", false, true},
		{"queued", false, true},
	}
	for _, tc := range cases {
		if got := evolutionCloseAllowed(tc.status, tc.passed); got != tc.want {
			t.Fatalf("evolutionCloseAllowed(%q,%v)=%v want %v", tc.status, tc.passed, got, tc.want)
		}
	}
}
