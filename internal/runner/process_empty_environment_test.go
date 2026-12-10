// pattern: Imperative Shell
package runner

import (
	"io"
	"runtime"
	"strings"
	"testing"
	"time"
)

// 回归测试：显式传入空环境（非 nil 的 []string{}）启动员工进程时，
// 子进程不得继承父进程环境（API key、token、DSN 等）。
func TestStartWithEmptyEnvironmentDoesNotInheritAmbientEnvironment(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("依赖 /bin/sh，Windows 上跳过")
	}
	t.Setenv("POLIS_AMBIENT_LEAK_SENTINEL", "leak")
	argv := []string{"/bin/sh", "-c", "if [ -n \"${POLIS_AMBIENT_LEAK_SENTINEL+x}\" ]; then echo leaked; else echo clean; fi"}

	spec, err := NewProcessLaunchSpec(argv, []string{}, "", ProcessLaunchDirectories{})
	if err != nil {
		t.Fatal(err)
	}
	if spec.Environment == nil || len(spec.Environment) != 0 {
		t.Errorf("显式空环境应保持为非 nil 的空切片，实际 nil=%v len=%d", spec.Environment == nil, len(spec.Environment))
	}

	const id = "empty-environment"
	p, err := Start(id, argv, []string{})
	if err != nil {
		t.Fatal(err)
	}
	p.In.Close()

	type readResult struct {
		b   []byte
		err error
	}
	ch := make(chan readResult, 1)
	go func() {
		b, e := io.ReadAll(io.LimitReader(p.Out, 4096))
		ch <- readResult{b, e}
	}()
	var output []byte
	select {
	case r := <-ch:
		if r.err != nil {
			t.Errorf("读取子进程输出失败: %v", r.err)
		}
		output = r.b
	case <-time.After(10 * time.Second):
		t.Error("等待子进程输出超时")
	}

	proof, err := p.Stop()
	if err != nil {
		t.Errorf("停止子进程失败: %v", err)
	} else if !proof.For(id) {
		t.Errorf("停止证明未绑定会话 %q: %+v", id, proof)
	}
	p.Out.Close()
	p.Err.Close()

	if got := strings.TrimSpace(string(output)); got != "clean" {
		t.Fatalf("子进程继承了父进程环境：期望输出 clean，实际 %q", got)
	}
}
