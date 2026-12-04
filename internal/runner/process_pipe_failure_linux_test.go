package runner

import (
	"errors"
	"os"
	"os/exec"
	"runtime/debug"
	"syscall"
	"testing"
)

func TestLaunchPipeSetupFailureReleasesDescriptors(t *testing.T) {
	const childStage = "POLIS_TEST_LAUNCH_PIPE_FAILURE_STAGE"
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		stage string
		slots int
	}{
		{stage: "stdout", slots: 2},
		{stage: "stderr", slots: 4},
	} {
		t.Run(tc.stage, func(t *testing.T) {
			if stage := os.Getenv(childStage); stage != "" {
				if stage != tc.stage {
					t.Fatalf("unexpected helper stage %q", stage)
				}
				checkLaunchPipeFailureDescriptors(t, executable, tc.slots)
				return
			}

			cmd := exec.Command(executable, "-test.run=^TestLaunchPipeSetupFailureReleasesDescriptors$/^"+tc.stage+"$")
			cmd.Env = append(os.Environ(), childStage+"="+tc.stage)
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("descriptor-limit subprocess failed: %v\n%s", err, output)
			}
		})
	}
}

func checkLaunchPipeFailureDescriptors(t *testing.T, executable string, slots int) {
	t.Helper()

	// Initialize the runtime poller before counting available descriptors.
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	r.Close()
	w.Close()
	debug.SetGCPercent(-1)

	var limit syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &limit); err != nil {
		t.Fatal(err)
	}
	limit.Cur = min(limit.Cur, 64)
	if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &limit); err != nil {
		t.Fatal(err)
	}

	// The helper process owns the fillers until it exits.
	var fillers []int
	for {
		fd, err := syscall.Open(os.DevNull, syscall.O_RDONLY|syscall.O_CLOEXEC, 0)
		if errors.Is(err, syscall.EMFILE) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		fillers = append(fillers, fd)
	}
	if len(fillers) < slots {
		t.Fatalf("only %d filler descriptors available, need %d", len(fillers), slots)
	}
	for _, fd := range fillers[len(fillers)-slots:] {
		if err := syscall.Close(fd); err != nil {
			t.Fatal(err)
		}
	}

	// Each pipe needs two slots, so stdin fits in both cases and stdout
	// only fits when four slots are available.
	p, err := StartWithLaunchSpec("pipe-failure-test", ProcessLaunchSpec{Argv: []string{executable}})
	var failure *LaunchFailure
	if p != nil || !errors.As(err, &failure) ||
		failure.Phase != LaunchPhaseStdioPipeSetup || failure.ReasonCode != LaunchReasonPipeSetupFailed ||
		!errors.Is(failure.Cause, syscall.EMFILE) {
		t.Fatalf("expected EMFILE during launch pipe setup, got process=%v error=%v", p, err)
	}

	for reopened := 0; reopened < slots; reopened++ {
		_, err := syscall.Open(os.DevNull, syscall.O_RDONLY|syscall.O_CLOEXEC, 0)
		if errors.Is(err, syscall.EMFILE) {
			t.Fatalf("only %d of %d launch descriptor slots are immediately reusable", reopened, slots)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}
