// pattern: Imperative Shell
package runner

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	processGroupStopRoleEnv   = "POLIS_PROCESS_GROUP_STOP_ROLE"
	processGroupStopPIDPrefix = "grandchild-pid="
	processGroupStopTestRun   = "-test.run=^TestStopTerminatesDescendantProcessGroup$"
)

func processGroupStopEnv(role string) []string {
	env := make([]string, 0, len(os.Environ())+1)
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, processGroupStopRoleEnv+"=") {
			continue
		}
		env = append(env, kv)
	}
	return append(env, processGroupStopRoleEnv+"="+role)
}

// processGroupStopDescendantAlive reports whether pid still exists and is not a zombie.
func processGroupStopDescendantAlive(pid int) bool {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return false
	}
	s := string(b)
	i := strings.LastIndex(s, ")")
	if i < 0 || i+2 >= len(s) {
		return true
	}
	return s[i+2] != 'Z'
}

func TestStopTerminatesDescendantProcessGroup(t *testing.T) {
	switch os.Getenv(processGroupStopRoleEnv) {
	case "grandchild":
		time.Sleep(time.Minute)
		return
	case "child":
		executable, err := os.Executable()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		// No Setpgid: the grandchild stays in the child's process group.
		cmd := exec.Command(executable, processGroupStopTestRun)
		cmd.Env = processGroupStopEnv("grandchild")
		if err := cmd.Start(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		fmt.Fprintf(os.Stdout, "%s%d\n", processGroupStopPIDPrefix, cmd.Process.Pid)
		time.Sleep(time.Minute)
		return
	}

	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	const id = "process-group-stop"
	p, err := Start(id, []string{executable, processGroupStopTestRun}, processGroupStopEnv("child"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		p.Stop()
		p.Out.Close()
		p.Err.Close()
	})

	pidCh := make(chan int, 1)
	errCh := make(chan error, 1)
	go func() {
		s := bufio.NewScanner(p.Out)
		for s.Scan() {
			line := strings.TrimSpace(s.Text())
			if !strings.HasPrefix(line, processGroupStopPIDPrefix) {
				continue
			}
			pid, err := strconv.Atoi(strings.TrimPrefix(line, processGroupStopPIDPrefix))
			if err != nil {
				errCh <- err
				return
			}
			pidCh <- pid
			return
		}
		errCh <- fmt.Errorf("child exited before reporting grandchild pid: %v", s.Err())
	}()

	var grandchild int
	select {
	case grandchild = <-pidCh:
	case err := <-errCh:
		t.Fatal(err)
	case <-time.After(20 * time.Second):
		t.Fatal("timed out waiting for grandchild pid")
	}
	if grandchild <= 0 {
		t.Fatalf("invalid grandchild pid %d", grandchild)
	}
	t.Cleanup(func() { syscall.Kill(grandchild, syscall.SIGKILL) })

	if pgid, err := syscall.Getpgid(grandchild); err != nil || pgid != p.PID() {
		t.Fatalf("grandchild %d not in child process group %d: pgid=%d err=%v", grandchild, p.PID(), pgid, err)
	}

	proof, err := p.Stop()
	if err != nil {
		t.Fatalf("stop failed: %v", err)
	}
	if !proof.For(id) {
		t.Fatalf("stop proof lacks session ownership: %+v", proof)
	}

	deadline := time.Now().Add(5 * time.Second)
	for processGroupStopDescendantAlive(grandchild) {
		if time.Now().After(deadline) {
			t.Fatalf("grandchild %d still alive after Stop returned", grandchild)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
