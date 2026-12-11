package maintenance

import (
	"fmt"
	"time"
)

// snapshotScript extracts the frozen source into the snapshot root, enters the
// requested directory and runs the command. $0 is the shell name, $1 the
// directory relative to the snapshot root ("." for the root), $2 the timeout
// and the remaining arguments the argv. The directory is only ever a
// positional parameter, never part of the script text. A failed cd exits 125,
// which the verifier treats as an infrastructure failure rather than a result.
const snapshotScript = `tar -xf - -C /workspace || exit 124; cd "/workspace/$1" || exit 125; shift; exec timeout -k 3s "$@" </dev/null`

// snapshotRunArgs builds the docker run argv for one offline, read-only,
// unprivileged verifier run. The container working directory is always the
// snapshot root; dir is a validated slash-separated path relative to it.
func snapshotRunArgs(name, image string, timeout time.Duration, dir string, command []string) []string {
	if dir == "" {
		dir = "."
	}
	args := []string{"run", "--interactive", "--name", name, "--pull=never", "--network=none", "--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges", "--user=65534:65534",
		"--pids-limit=256", "--memory=2g", "--memory-swap=2g", "--cpus=2", "--log-driver=none",
		"--tmpfs", "/workspace:rw,nosuid,nodev,exec,size=768m,mode=1777", "--tmpfs", "/tmp:rw,nosuid,nodev,exec,size=1g,mode=1777", "--workdir=/workspace",
		"--env=HOME=/tmp", "--env=GOCACHE=/tmp/go-cache", "--env=GOTOOLCHAIN=local", "--env=GOPROXY=off", "--env=GOSUMDB=off", "--entrypoint=/bin/sh", image,
		"-c", snapshotScript, "polis-verifier", dir, fmt.Sprintf("%ds", max(1, int(timeout.Seconds())))}
	return append(args, command...)
}
