package maintenance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"
)

var pagePath = regexp.MustCompile(`^frontend/src/(pages|components)/[A-Za-z0-9_./-]+\.(tsx?|css)$`)

func PagePath(name string) bool { return pagePath.MatchString(name) && !strings.Contains(name, "..") }
func (e Engine) pageChange(ctx context.Context, c Candidate) (bool, error) {
	paths, err := e.git(ctx, e.Repository, 1<<20, "diff", "--name-status", "--no-renames", c.BaseCommit, c.CandidateCommit)
	if err != nil {
		return false, err
	}
	if !strings.Contains(paths, "\tfrontend/") {
		return false, nil
	}
	implementation := false
	for _, line := range strings.Split(strings.TrimSpace(paths), "\n") {
		kind, name, _ := strings.Cut(line, "\t")
		if !PagePath(name) {
			return false, fmt.Errorf("UI changes must be separate from backend and configuration changes: %s", name)
		}
		if strings.Contains(name, ".test.") || strings.Contains(name, ".spec.") {
			if kind != "A" {
				return false, errors.New("existing UI tests are protected")
			}
		} else {
			implementation = true
		}
	}
	if !implementation {
		return false, ErrIneligibleChange
	}
	return true, nil
}

// Build and test an immutable tree with pinned dependencies and no host mounts.
func (e Engine) BuildPages(ctx context.Context, revision string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	host, err := localDockerHost(ctx)
	if err != nil {
		return nil, err
	}
	f, err := os.CreateTemp("", "polis-pages-*.tar")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	archive := e.gitCmd(ctx, e.Repository, "archive", revision, "--", "frontend")
	archive.Stdout = f
	if err = archive.Run(); err != nil {
		return nil, err
	}
	f.Seek(0, 0)
	name := "polis-pages-" + uniqueSuffix()
	cmd := dockerAt(ctx, host, "run", "--rm", "--name", name, "-i", "--network=none", "--pull=never", "--read-only", "--user=65534:65534", "--cap-drop=ALL", "--security-opt=no-new-privileges", "--memory=2g", "--pids-limit=256", "--cpus=2", "--tmpfs", "/tmp:exec,size=1g,mode=1777", "-e", "HOME=/tmp", "-w", "/tmp", "polis-ui:local", "sh", "-ec", `
 tar xf -
 cd frontend
 tr -d '\r' < package-lock.json > /tmp/local
 tr -d '\r' < /deps/package-lock.json > /tmp/pinned
 cmp /tmp/local /tmp/pinned >&2
 cp -r /deps/node_modules .
 npm run build >&2
 node -e 'const fs=require("fs"),dir="dist/assets/";function asset(s){const a=fs.readdirSync(dir).filter(x=>x.endsWith(s));if(a.length!==1)throw Error("expected one bundle");return fs.readFileSync(dir+a[0],"utf8")} console.log(JSON.stringify({js:asset(".js"),css:asset(".css")}))'
 npm test -- --maxWorkers=2 >&2
 `)
	cmd.Stdin = f
	out, diag := cappedOutput{limit: 8 << 20}, cappedOutput{limit: 8192}
	cmd.Stdout = &out
	cmd.Stderr = &diag
	if err = cmd.Run(); err != nil {
		cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		_ = dockerAt(cleanup, host, "rm", "-f", name).Run()
		return nil, fmt.Errorf("frontend build/test failed: %s", diag.String())
	}
	data := []byte(out.String())
	if out.truncated || !json.Valid(data) {
		return nil, errors.New("unsupported frontend bundle")
	}
	return data, nil
}
