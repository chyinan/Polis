package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// A candidate branched from an older installed release must integrate into a
// newer stock from their real common ancestor, not a fixed older commit.
func TestIntegrationTreeUsesRealMergeBase(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	ctx := context.Background()
	dir := t.TempDir()
	g := &groupHost{repo: dir}
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "core.autocrlf=false"}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	commit := func(msg string) string {
		run("add", "-A")
		run("commit", "-q", "-m", msg)
		out, _ := g.git(ctx, "rev-parse", "HEAD")
		return out
	}
	run("init", "-q", "-b", "main")
	write("a.go", "package a\n\nvar A = 0\n")
	write("b.go", "package a\n\nvar B = 0\n")
	commit("old incorporated")
	// An older release rewrites a.go; the candidate branches from it.
	write("a.go", "package a\n\nvar A = 1\n")
	oldStock := commit("old stock")
	run("checkout", "-q", "-b", "candidate")
	write("b.go", "package a\n\nvar B = 2\n")
	head := commit("candidate")
	// The newer installed release continues from the old stock.
	run("checkout", "-q", "main")
	write("c.go", "package a\n\nvar C = 3\n")
	stock := commit("new stock")

	tree, err := g.integrationTree(ctx, stock, head)
	if err != nil {
		t.Fatalf("candidate from %s should integrate into %s: %v", oldStock, stock, err)
	}
	for name, want := range map[string]string{"a.go": "var A = 1", "b.go": "var B = 2", "c.go": "var C = 3"} {
		got, err := g.git(ctx, "show", tree+":"+name)
		if err != nil || !contains(got, want) {
			t.Fatalf("%s = %q (%v), want %q", name, got, err, want)
		}
	}

	// A genuine conflict is still reported.
	run("checkout", "-q", "candidate")
	write("c.go", "package a\n\nvar C = 9\n")
	conflicting := commit("conflicting candidate")
	if _, err = g.integrationTree(ctx, stock, conflicting); err == nil {
		t.Fatal("conflicting candidate must be rejected")
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
