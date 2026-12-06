package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"polis/internal/core"
	"polis/internal/maintenance"
)

// The installed controller owns selection. Child versions never run migrations.
const incorporated = "9378f4efeae44f2a0525bf9ca556b4ca89b54129"

var revisionID = regexp.MustCompile(`^[0-9a-f]{40}$`)

type groupVersion struct{ Commit, Digest, Pages string }
type groupSelection struct {
	Stock             string
	Current, Previous groupVersion
	Failed            string
	Confirmed         bool
}
type groupHost struct {
	repo, root, installed, company string
	db                             *pgx.Conn
	state                          groupSelection
	cmd                            *exec.Cmd
	done                           chan error
}

func (g *groupHost) git(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"--no-replace-objects", "-C", g.repo}, args...)...)
	data, err := cmd.Output()
	return strings.TrimSpace(string(data)), err
}
func fileDigest(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), err
}
func (g *groupHost) save() error {
	b, err := json.Marshal(g.state)
	if err != nil {
		return err
	}
	p := filepath.Join(g.root, "selection.json")
	if err = os.WriteFile(p+".tmp", b, 0600); err != nil {
		return err
	}
	return os.Rename(p+".tmp", p)
}
func (g *groupHost) request(method, path string) (string, error) {
	req, err := http.NewRequest(method, "http://"+os.Getenv("POLIS_WORKBENCH_ADDR")+path, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("X-Polis-Desktop-Token", os.Getenv("POLIS_DESKTOP_SESSION_TOKEN"))
	client := http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return "", fmt.Errorf("backend HTTP %d", resp.StatusCode)
	}
	var health struct{ RuntimeRevision string }
	err = json.NewDecoder(io.LimitReader(resp.Body, 8192)).Decode(&health)
	return health.RuntimeRevision, err
}
func (g *groupHost) start(v groupVersion) error {
	if !revisionID.MatchString(v.Commit) {
		return errors.New("invalid runtime commit")
	}
	path := g.installed
	if v.Commit != g.state.Stock {
		path = filepath.Join(g.root, v.Commit+".exe")
		digest, err := fileDigest(path)
		if err != nil || digest != v.Digest {
			return errors.New("group executable digest mismatch")
		}
	}
	cmd := exec.Command(path, "serve-worker")
	cmd.Env = append(os.Environ(), "POLIS_GROUP_RUNTIME=1", "POLIS_MAINTENANCE_BASE_COMMIT="+v.Commit)
	if v.Pages != "" {
		ui := filepath.Join(g.root, v.Commit+".json")
		hash, e := fileDigest(ui)
		if e != nil || hash != v.Pages {
			return errors.New("page bundle digest mismatch")
		}
		cmd.Env = append(cmd.Env, "POLIS_GROUP_PAGES="+ui, "POLIS_GROUP_PAGES_HASH="+hash)
	}
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	g.cmd, g.done = cmd, done
	for deadline := time.Now().Add(12 * time.Second); time.Now().Before(deadline); {
		select {
		case <-done:
			return errors.New("group backend exited before ready")
		default:
		}
		if rev, err := g.request("GET", "/healthz"); err == nil && rev == v.Commit {
			return nil
		}
		time.Sleep(150 * time.Millisecond)
	}
	cmd.Process.Kill()
	<-done
	return errors.New("group backend health check failed")
}
func (g *groupHost) rollback() error {
	g.state.Failed = g.state.Current.Commit
	g.state.Current = g.state.Previous
	g.state.Previous = groupVersion{Commit: g.state.Stock}
	g.state.Confirmed = true
	if err := g.save(); err != nil {
		return err
	}
	log.Print("group backend rollback to ", g.state.Current.Commit)
	return g.start(g.state.Current)
}

func serveGroup() error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stock := core.MaintenanceRevision
	g := &groupHost{repo: os.Getenv("POLIS_MAINTENANCE_REPOSITORY")}
	if runtime.GOOS != "windows" || os.Getenv("POLIS_DESKTOP_SESSION_TOKEN") == "" || os.Getenv("POLIS_DESKTOP_EXPECTED_BACKEND_COMMIT") != "" || !filepath.IsAbs(g.repo) || !revisionID.MatchString(stock) {
		return serveWorkbench()
	}
	company, err := g.git(ctx, "config", "--local", "--get", "polis.groupAutoUpgrade")
	if err != nil || !core.ValidID(company) {
		return serveWorkbench()
	}
	g.company = company
	g.installed, err = os.Executable()
	if err != nil {
		return err
	}
	g.root = filepath.Join(filepath.Dir(os.Getenv("POLIS_BLOB_ROOT")), "group-versions", stock)
	if err = os.MkdirAll(g.root, 0700); err != nil {
		return err
	}
	base := groupVersion{Commit: stock}
	g.state = groupSelection{Stock: stock, Current: base, Previous: base, Confirmed: true}
	if data, e := os.ReadFile(filepath.Join(g.root, "selection.json")); e == nil {
		if json.Unmarshal(data, &g.state) != nil || g.state.Stock != stock {
			return errors.New("invalid group version selection")
		}
	}
	if err = g.start(g.state.Current); err != nil {
		if g.state.Current.Commit == stock {
			return err
		}
		if err = g.rollback(); err != nil {
			return err
		}
	}
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	defer func() {
		if g.db != nil {
			g.db.Close(context.Background())
		}
	}()
	type result struct {
		source  string
		version groupVersion
		err     error
	}
	var build chan result
	var ready *result
	var retry time.Time
	for {
		select {
		case err = <-g.done:
			if err == nil || g.state.Current.Commit == stock {
				return err
			}
			if err = g.rollback(); err != nil {
				return err
			}
		case r := <-build:
			build = nil
			if r.err != nil {
				log.Print("group build deferred: ", r.err)
				retry = time.Now().Add(5 * time.Minute)
			} else {
				ready = &r
			}
		case <-tick.C:
			if g.db == nil || g.db.IsClosed() {
				g.db, err = pgx.Connect(ctx, os.Getenv("POLIS_DSN"))
				if err != nil {
					continue
				}
			}
			if !g.state.Confirmed {
				var outcome string
				err = g.db.QueryRow(ctx, `SELECT o.data->>'state' FROM worker_observations o WHERE o.reason='provider_terminal'
 AND EXISTS (SELECT 1 FROM worker_observations v WHERE v.company_id=o.company_id AND v.session_id=o.session_id AND v.data->>'runtime_revision'=$1)
 ORDER BY o.data->'usage'->>'finished_at' LIMIT 1`, g.state.Current.Commit).Scan(&outcome)
				if err != nil {
					continue
				}
				if outcome != "completed" {
					if g.idleStop(ctx, "") {
						g.unlock(ctx)
						if err = g.rollback(); err != nil {
							return err
						}
					}
					continue
				}
				g.state.Confirmed = true
				_ = g.save()
			}
			var sha string
			err = g.db.QueryRow(ctx, `SELECT co.evolution_base_commit FROM companies co JOIN maintenance_cases c ON c.company_id=co.id AND c.id=co.evolution_base_case_id
 WHERE co.id=$1 AND co.state='active' AND co.self_evolution AND co.evolution_enabled AND c.passed AND c.is_evolution AND c.status='approved' AND c.trial_status='promoted'
 AND c.candidate_commit=co.evolution_base_commit AND c.reviewed_commit=c.candidate_commit`, company).Scan(&sha)
			if err != nil || !revisionID.MatchString(sha) || sha == g.state.Current.Commit || sha == g.state.Failed {
				continue
			}
			if ready != nil && ready.source != sha {
				ready = nil
			}
			if ready == nil {
				if build == nil && time.Now().After(retry) {
					ch := make(chan result, 1)
					build = ch
					go func(head string) { v, e := g.build(ctx, head, stock); ch <- result{head, v, e} }(sha)
				}
				continue
			}
			if !g.idleStop(ctx, sha) {
				continue
			}
			previous := g.state.Current
			g.state.Previous = previous
			g.state.Current = ready.version
			g.state.Confirmed = false
			err = g.save()
			if err == nil {
				err = g.start(ready.version)
			}
			if err != nil {
				if err = g.rollback(); err != nil {
					return err
				}
				g.state.Failed = sha
				_ = g.save()
			} else if ready.version.Commit != sha {
				// Align future work with the merged source that is actually running.
				_, err = g.db.Exec(ctx, `UPDATE companies SET evolution_base_commit=$1 WHERE id=$2 AND evolution_base_commit=$3`, ready.version.Commit, company, sha)
				if err != nil {
					log.Print("group baseline reconciliation pending")
				}
			}
			g.unlock(ctx)
			ready = nil
		}
	}
}

func (g *groupHost) unlock(ctx context.Context) {
	if _, err := g.db.Exec(ctx, "SELECT pg_advisory_unlock(714209832)"); err != nil {
		g.db.Close(ctx)
	}
}

func (g *groupHost) idleStop(ctx context.Context, expected string) (stopped bool) {
	var locked, busy bool
	if g.db.QueryRow(ctx, "SELECT pg_try_advisory_lock(714209832)").Scan(&locked) != nil || !locked {
		return false
	}
	defer func() {
		if !stopped {
			g.unlock(ctx)
		}
	}()
	if expected != "" {
		var current bool
		if g.db.QueryRow(ctx, "SELECT self_evolution AND state='active' AND evolution_enabled AND evolution_base_commit=$2 FROM companies WHERE id=$1", g.company, expected).Scan(&current) != nil || !current {
			return false
		}
	}
	err := g.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM worker_sessions WHERE state<>'stopped'
 UNION ALL SELECT 1 FROM maintenance_cases WHERE trial_status='testing' OR auto_attempt_status='claimed'
 UNION ALL SELECT 1 FROM missions WHERE company_id=$1 AND state IN ('active','paused'))`, g.company).Scan(&busy)
	if err != nil || busy {
		return false
	}
	if _, err = g.request("POST", "/api/desktop/shutdown"); err != nil {
		return false
	}
	select {
	case <-g.done:
		return true
	case <-time.After(20 * time.Second):
		return false
	}
}

func (g *groupHost) build(ctx context.Context, head, stock string) (groupVersion, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Minute)
	defer cancel()
	var v groupVersion
	rev := head
	if _, err := g.git(ctx, "merge-base", "--is-ancestor", stock, head); err != nil {
		if _, err = g.git(ctx, "merge-base", "--is-ancestor", incorporated, head); err != nil {
			return v, errors.New("unknown group source lineage")
		}
		tree, err := g.git(ctx, "merge-tree", "--write-tree", "--merge-base="+incorporated, stock, head)
		if err != nil || !revisionID.MatchString(tree) {
			return v, errors.New("release integration conflict")
		}
		rev, err = g.git(ctx, "-c", "user.name=Polis", "-c", "user.email=polis@users.noreply.github.com", "commit-tree", tree, "-p", head, "-p", stock, "-m", "Integrate installed group release")
		if err != nil {
			return v, err
		}
		if _, err = g.git(ctx, "update-ref", "refs/polis/group-integration/"+rev, rev); err != nil {
			return v, err
		}
	}
	paths, err := g.git(ctx, "diff", "--no-renames", "--name-only", stock, rev)
	if err != nil {
		return v, err
	}
	pages := false
	for _, path := range strings.Fields(paths) {
		if maintenance.PagePath(path) {
			pages = true
			continue
		}
		if !strings.HasPrefix(path, "internal/") || !strings.HasSuffix(path, ".go") {
			return v, errors.New("change requires an installer")
		}
	}
	archive, err := os.CreateTemp(g.root, "source-*.tar")
	if err != nil {
		return v, err
	}
	defer os.Remove(archive.Name())
	defer archive.Close()
	cmd := exec.CommandContext(ctx, "git", "--no-replace-objects", "-C", g.repo, "archive", rev)
	cmd.Stdout = archive
	if err = cmd.Run(); err != nil {
		return v, err
	}
	archive.Seek(0, 0)
	tmp, err := os.CreateTemp(g.root, "build-*.exe")
	if err != nil {
		return v, err
	}
	defer os.Remove(tmp.Name())
	cmd = exec.CommandContext(ctx, "docker", "--host", "npipe:////./pipe/dockerDesktopLinuxEngine", "run", "--rm", "-i", "--pull=never", "--network=none", "--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges", "--user=65534:65534", "--memory=3g", "--cpus=2", "--pids-limit=256", "--tmpfs", "/tmp:exec,mode=1777,size=2g", "-e", "HOME=/tmp", "-w", "/tmp", "--entrypoint=/bin/sh", "polis-maintenance-go:local", "-c",
		`set -e; mkdir src; cd src; tar xf -; GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-X polis/internal/core.MaintenanceRevision=$1" -o /tmp/polis.exe ./cmd/polis; go test -count=1 ./... >&2; cat /tmp/polis.exe`, "build", rev)
	cmd.Stdin = archive
	cmd.Stdout = tmp
	err = cmd.Run()
	tmp.Close()
	if err != nil {
		return v, errors.New("isolated group tests or build failed")
	}
	digest, err := fileDigest(tmp.Name())
	if err != nil {
		return v, err
	}
	if err = os.Rename(tmp.Name(), filepath.Join(g.root, rev+".exe")); err != nil {
		return v, err
	}
	version := groupVersion{Commit: rev, Digest: digest}
	if pages {
		bundle, err := (maintenance.Engine{Repository: g.repo, StateRoot: g.root}).BuildPages(ctx, rev)
		if err != nil {
			return v, err
		}
		if err = os.WriteFile(filepath.Join(g.root, rev+".json"), bundle, 0600); err != nil {
			return v, err
		}
		version.Pages = fmt.Sprintf("%x", sha256.Sum256(bundle))
	}
	return version, nil
}
