package main

import "testing"

func TestHotUpgradable(t *testing.T) {
	cases := map[string]bool{
		"internal/kernel/x.go":         true,
		"internal/webui/dist/.gitkeep": true,
		"frontend/src/app/App.tsx":     true,
		"frontend/index.html":          true,
		"frontend/package.json":        false,
		"frontend/package-lock.json":   false,
		"frontend/node_modules/x/a.js": false,
		"db/migrations/1.sql":          false,
		"desktop/src-tauri/src/lib.rs": false,
		"cmd/polis/main.go":            false,
		"internal/kernel/README.md":    false,
	}
	for p, want := range cases {
		if got := hotUpgradable(p); got != want {
			t.Errorf("hotUpgradable(%q)=%v, want %v", p, got, want)
		}
	}
}
