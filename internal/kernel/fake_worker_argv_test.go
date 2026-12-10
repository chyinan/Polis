// pattern: Imperative Shell
package kernel

import "runtime"

// fakeWorkerArgv returns a long-running, side-effect-free process for tests that
// need a live worker PID. /bin/sleep does not exist on Windows, so use PING there.
func fakeWorkerArgv() []string {
	if runtime.GOOS == "windows" {
		return []string{`C:\Windows\System32\PING.EXE`, "-n", "61", "127.0.0.1"}
	}
	return []string{"/bin/sleep", "60"}
}
