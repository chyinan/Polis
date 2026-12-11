package maintenance

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSnapshotRunArgsEntersDirInsideSnapshotRoot(t *testing.T) {
	command := []string{"go", "vet", "./..."}
	script := func(args []string) (int, string) {
		i := slices.Index(args, "-c")
		if i < 0 || i+1 >= len(args) {
			t.Fatalf("no -c script in %v", args)
		}
		return i + 1, args[i+1]
	}

	// Without a directory the container starts in the snapshot root.
	root := snapshotRunArgs("polis-verify-x", "sha256:img", 90*time.Second, "", command)
	at, rootScript := script(root)
	if !slices.Contains(root, "--workdir=/workspace") {
		t.Fatalf("root run workdir: %v", root)
	}
	if got := root[at+1:]; !slices.Equal(got, append([]string{"polis-verifier", ".", "90s"}, command...)) {
		t.Fatalf("root positional parameters = %v", got)
	}

	// With a directory the workdir stays the snapshot root, extraction targets
	// it explicitly and the directory is only a positional parameter.
	dir := "internal/kernel"
	sub := snapshotRunArgs("polis-verify-x", "sha256:img", 300*time.Second, dir, command)
	at, subScript := script(sub)
	if !slices.Contains(sub, "--workdir=/workspace") {
		t.Fatalf("workdir must stay /workspace: %v", sub)
	}
	for _, a := range sub {
		if strings.HasPrefix(a, "--workdir=") && a != "--workdir=/workspace" {
			t.Fatalf("unexpected workdir %q", a)
		}
	}
	if subScript != rootScript {
		t.Fatal("the script must not depend on the directory")
	}
	if strings.Contains(subScript, dir) || strings.Contains(subScript, "kernel") {
		t.Fatalf("directory leaked into the script: %s", subScript)
	}
	if !strings.Contains(subScript, "tar -xf - -C /workspace || exit 124") {
		t.Fatalf("tar must extract into the snapshot root: %s", subScript)
	}
	if !strings.Contains(subScript, `cd "/workspace/$1" || exit 125`) {
		t.Fatalf("cd must target /workspace/$1 and fail non-zero: %s", subScript)
	}
	if !strings.Contains(subScript, `shift; exec timeout -k 3s "$@" </dev/null`) {
		t.Fatalf("exec section: %s", subScript)
	}
	// $0=name, $1=dir, then the timeout and argv that follow the shift.
	if got := sub[at+1:]; !slices.Equal(got, append([]string{"polis-verifier", dir, "300s"}, command...)) {
		t.Fatalf("positional parameters = %v", got)
	}

	// Hostile-looking text stays an argument and never reaches the script.
	odd := snapshotRunArgs("n", "img", time.Minute, "a b/$(x);y", command)
	if _, s := script(odd); s != rootScript || !slices.Contains(odd, "a b/$(x);y") {
		t.Fatalf("directory text must only be a positional parameter: %v", odd)
	}

	// The isolation boundary is identical for both runs.
	for _, args := range [][]string{root, sub} {
		for _, flag := range []string{"--network=none", "--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges", "--user=65534:65534", "--pull=never", "--entrypoint=/bin/sh", "--pids-limit=256", "--memory=2g", "--cpus=2"} {
			if !slices.Contains(args, flag) {
				t.Errorf("missing %s in %v", flag, args)
			}
		}
		if slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "--volume") || strings.HasPrefix(a, "-v") || strings.HasPrefix(a, "--privileged") }) {
			t.Errorf("unexpected mount or privilege in %v", args)
		}
	}
	if !slices.Equal(root[:at-1], sub[:at-1]) {
		t.Fatalf("docker options differ between root and subdirectory runs")
	}
}
