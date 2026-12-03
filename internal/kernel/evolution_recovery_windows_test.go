package kernel

import (
	"os"
	"os/exec"
	"testing"
)

func TestDesktopRecoveryRequiresAbsentProcess(t *testing.T) {
	if desktopProcessGone(0) || desktopProcessGone(uint32(os.Getpid())) {
		t.Fatal("unknown and live processes must remain fenced")
	}
	cmd := exec.Command("cmd.exe", "/c", "exit", "0")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	if !desktopProcessGone(uint32(cmd.Process.Pid)) {
		t.Fatal("exited worker was not recognized")
	}
}
