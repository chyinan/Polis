package maintenance

import "testing"

// TestPromotionScopeMatchesTrialScript pins trialScopePath to the regular
// expression used by Assert-GoChanges in scripts/try-maintenance-version.ps1.
func TestPromotionScopeMatchesTrialScript(t *testing.T) {
	cases := map[string]bool{
		"internal/kernel/x.go":                true,
		"cmd/polis/main.go":                   true,
		"db/migrations/0029_x.sql":            true,
		"frontend/src/App.tsx":                true,
		"frontend/package.json":               true,
		"internal/.go":                        false,
		"internal/kernel/x.txt":               false,
		"cmd/other/main.go":                   false,
		"db/migrations/sub/x.sql":             false,
		"db/migrations/x.txt":                 false,
		"frontend/node_modules/a/index.js":    false,
		"frontend/dist/index.html":            false,
		"frontend/":                           false,
		"desktop/src-tauri/src/core.rs":       false,
		"desktop/src-tauri/tauri.conf.json":   false,
		"scripts/try-maintenance-version.ps1": false,
		"README.md":                           false,
		"go.mod":                              false,
	}
	for name, want := range cases {
		if got := trialScopePath(name); got != want {
			t.Errorf("trialScopePath(%q)=%v, want %v", name, got, want)
		}
	}
}
