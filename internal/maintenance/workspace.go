// Package maintenance provides detached, task-scoped Git workspaces for Polis employees.
package maintenance

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type Engine struct {
	Repository   string
	StateRoot    string
	Verification VerificationProfile
}

type Workspace struct {
	ID         string `json:"id"`
	BaseCommit string `json:"baseCommit"`
}

type Candidate struct {
	BaseCommit      string `json:"baseCommit"`
	CandidateCommit string `json:"candidateCommit"`
}

type Entry struct {
	Name      string `json:"name"`
	Directory bool   `json:"directory"`
	Size      int64  `json:"size"`
}

type manifest struct {
	Workspace
	Repository string `json:"repository"`
	GitDir     string `json:"gitDir,omitempty"`
}

var (
	workspaceID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,95}$`)
	commitID    = regexp.MustCompile(`^(?:[a-f0-9]{40}|[a-f0-9]{64})$`)
	goPackage   = regexp.MustCompile(`^(?:\.|\./(?:[a-zA-Z0-9_-]+/)*(?:[a-zA-Z0-9_-]+|\.\.\.))$`)
)

const (
	fileLimit = 1 << 20
	diffLimit = 2 << 20
)

// EnvironmentEngine reads the operator's configuration without starting a process.
func EnvironmentEngine() (Engine, error) {
	e := Engine{Repository: os.Getenv("POLIS_MAINTENANCE_REPOSITORY"), StateRoot: os.Getenv("POLIS_MAINTENANCE_STATE_ROOT")}
	if err := e.validatePaths(); err != nil {
		return Engine{}, err
	}
	packages := strings.Fields(os.Getenv("POLIS_MAINTENANCE_GO_PACKAGES"))
	if len(packages) == 0 {
		packages = []string{"./..."}
	}
	for _, p := range packages {
		if !goPackage.MatchString(p) {
			return Engine{}, errors.New("invalid POLIS_MAINTENANCE_GO_PACKAGES value")
		}
	}
	image := os.Getenv("POLIS_MAINTENANCE_IMAGE")
	if image == "" {
		image = "polis-maintenance-go:local"
	}
	e.Verification = VerificationProfile{Image: image, Command: append([]string{"go", "test", "-json", "-count=1"}, packages...), Timeout: 5 * time.Minute}
	return e, nil
}

func (e Engine) validatePaths() error {
	if !filepath.IsAbs(e.Repository) || !filepath.IsAbs(e.StateRoot) {
		return errors.New("configure absolute POLIS_MAINTENANCE_REPOSITORY and POLIS_MAINTENANCE_STATE_ROOT paths")
	}
	repo, err := filepath.EvalSymlinks(e.Repository)
	if err != nil {
		return fmt.Errorf("maintenance repository: %w", err)
	}
	root, err := resolvedPath(e.StateRoot)
	if err != nil {
		return err
	}
	// Worktrees stay outside the live checkout. Also keep the checkout out of
	// the private state directory, which the service owns.
	if within(repo, root) || within(root, repo) {
		return errors.New("maintenance state and repository directories must be separate")
	}
	return nil
}

func resolvedPath(p string) (string, error) {
	resolved, err := filepath.EvalSymlinks(p)
	if err == nil || !errors.Is(err, fs.ErrNotExist) {
		return resolved, err
	}
	parent := filepath.Dir(p)
	if parent == p {
		return "", err
	}
	// A dangling link must not later resolve into the primary checkout.
	if _, statErr := os.Lstat(p); statErr == nil {
		return "", err
	}
	ancestor, err := resolvedPath(parent)
	if err != nil {
		return "", err
	}
	return filepath.Join(ancestor, filepath.Base(p)), nil
}

func within(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && (rel == "." || filepath.IsLocal(rel))
}

func samePath(a, b string) bool { return within(a, b) && within(b, a) }

func (e Engine) withWorkspace(ctx context.Context, id string, create bool, fn func(string) error) error {
	if err := e.validatePaths(); err != nil {
		return err
	}
	if !workspaceID.MatchString(id) || !filepath.IsLocal(id) {
		return errors.New("invalid maintenance workspace ID")
	}
	state, err := resolvedPath(e.StateRoot)
	if err != nil {
		return err
	}
	dir := filepath.Join(state, "workspaces", id)
	resolved, err := resolvedPath(dir)
	if err != nil || !samePath(dir, resolved) {
		return errors.New("workspace directory has been redirected")
	}
	if create {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
	}
	lock, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	for {
		busy, err := tryWorkspaceLock(lock)
		if err != nil {
			return err
		}
		if !busy {
			defer unlockWorkspace(lock)
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}
	if !create {
		if _, err := os.Stat(filepath.Join(dir, "checkout.pending")); !errors.Is(err, fs.ErrNotExist) {
			return errors.New("maintenance worktree checkout is incomplete")
		}
		m, err := e.load(dir)
		if err != nil {
			return err
		}
		if err = e.validateTree(ctx, dir, m); err != nil {
			return err
		}
	}
	return fn(dir)
}

func gitPointer(dir, value string) string {
	path := filepath.FromSlash(strings.TrimSpace(value))
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(dir, path)
}

// A syntactically valid .git pointer can still point at the primary index.
// Verify both Git's reverse pointer and the detached HEAD before using it.
func (e Engine) validateTree(ctx context.Context, dir string, m manifest) error {
	tree := filepath.Join(dir, "tree")
	resolved, err := filepath.EvalSymlinks(tree)
	if err != nil || !samePath(resolved, tree) {
		return errors.New("maintenance worktree directory moved")
	}
	gitFile := filepath.Join(tree, ".git")
	info, err := os.Lstat(gitFile)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4096 {
		return errors.New("expected a linked maintenance worktree")
	}
	value, err := os.ReadFile(gitFile)
	if err != nil {
		return err
	}
	pointer, ok := strings.CutPrefix(string(value), "gitdir: ")
	if !ok {
		return errors.New("invalid maintenance worktree pointer")
	}
	admin := gitPointer(tree, pointer)
	common := m.GitDir
	if common == "" {
		common, err = e.git(ctx, e.Repository, 4096, "rev-parse", "--path-format=absolute", "--git-common-dir")
		if err != nil {
			return err
		}
		common = strings.TrimSpace(common)
	}
	if !samePath(filepath.Dir(admin), filepath.Join(filepath.FromSlash(common), "worktrees")) {
		return errors.New("worktree does not have a private index in the authorized repository")
	}
	reverse, err := os.ReadFile(filepath.Join(admin, "gitdir"))
	if err != nil || !samePath(gitPointer(admin, string(reverse)), gitFile) {
		return errors.New("worktree registration does not match its source directory")
	}
	head, err := os.ReadFile(filepath.Join(admin, "HEAD"))
	if err != nil || strings.TrimSpace(string(head)) != m.BaseCommit {
		return errors.New("worktree must remain detached at its pinned base")
	}
	return nil
}

func (e Engine) load(dir string) (manifest, error) {
	var m manifest
	data, err := os.ReadFile(filepath.Join(dir, "workspace.json"))
	if err != nil {
		return m, err
	}
	repo, err := filepath.EvalSymlinks(e.Repository)
	if err != nil {
		return m, err
	}
	if json.Unmarshal(data, &m) != nil || m.ID != filepath.Base(dir) || !commitID.MatchString(m.BaseCommit) || !samePath(m.Repository, repo) {
		return m, errors.New("maintenance workspace binding does not match the configured repository")
	}
	return m, nil
}

// Prepare pins HEAD once. An explicit base must be a full local commit ID.
func (e Engine) Prepare(ctx context.Context, id, base string) (Workspace, error) {
	var w Workspace
	if base == "" {
		base = "HEAD"
	}
	if base != "HEAD" && !commitID.MatchString(base) {
		return w, errors.New("base must be HEAD or a full Git commit ID")
	}
	err := e.withWorkspace(ctx, id, true, func(dir string) error {
		m, err := e.load(dir)
		if errors.Is(err, fs.ErrNotExist) {
			repo, err := filepath.EvalSymlinks(e.Repository)
			if err != nil {
				return err
			}
			pinned, err := e.ResolveBase(ctx, base)
			if err != nil {
				return err
			}
			common, err := e.git(ctx, repo, 4096, "rev-parse", "--path-format=absolute", "--git-common-dir")
			if err != nil {
				return err
			}
			m = manifest{Workspace: Workspace{ID: id, BaseCommit: pinned}, Repository: repo, GitDir: strings.TrimSpace(common)}
			data, _ := json.Marshal(m)
			if err = os.WriteFile(filepath.Join(dir, "workspace.pending"), data, 0600); err != nil {
				return err
			}
			if err = os.Rename(filepath.Join(dir, "workspace.pending"), filepath.Join(dir, "workspace.json")); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		if base != "HEAD" && m.BaseCommit != base {
			return errors.New("maintenance workspace already pinned to a different base")
		}
		tree := filepath.Join(dir, "tree")
		// Git for Windows can reject the absolute GIT_DIR its own checkout
		// subprocess sets in a deep worktree. Register first, then discover the
		// private index from the tree. Only an unfinished checkout is retried.
		pending := filepath.Join(dir, "checkout.pending")
		if _, err = os.Lstat(tree); errors.Is(err, fs.ErrNotExist) {
			if err = e.rejectHostFilters(ctx, m.Repository); err != nil {
				return err
			}
			if err = os.WriteFile(pending, []byte(m.BaseCommit), 0600); err != nil {
				return err
			}
			if _, err = e.git(ctx, m.Repository, 2048, "worktree", "add", "--detach", "--no-checkout", "--quiet", "--", tree, m.BaseCommit); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		if err = e.validateTree(ctx, dir, m); err != nil {
			return err
		}
		if _, err = os.Stat(pending); err == nil {
			if err = e.rejectHostFilters(ctx, tree); err != nil {
				return err
			}
			if _, err = e.git(ctx, tree, 2048, "read-tree", "--reset", "-u", m.BaseCommit); err != nil {
				return err
			}
			if err = os.Remove(pending); err != nil {
				return err
			}
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		w = m.Workspace
		return nil
	})
	return w, err
}

func (e Engine) gitCmd(ctx context.Context, dir string, args ...string) *exec.Cmd {
	prefix := []string{"--no-pager", "-c", "core.hooksPath=" + filepath.Join(e.StateRoot, "disabled-hooks"), "-c", "core.fsmonitor=false", "-c", "core.autocrlf=false", "-c", "submodule.recurse=false", "-c", "commit.gpgSign=false", "-c", "maintenance.auto=false", "-c", "gc.auto=0", "-C", dir}
	if runtime.GOOS == "windows" {
		prefix = append(prefix, "-c", "core.longpaths=true")
	}
	// check-ignore accepts literal paths and rejects global pathspec magic.
	if args[0] != "check-ignore" && args[0] != "add" {
		prefix = append(prefix, "--literal-pathspecs")
	}
	cmd := exec.CommandContext(ctx, "git", append(prefix, args...)...)
	for _, v := range os.Environ() {
		name, _, _ := strings.Cut(v, "=")
		switch strings.ToUpper(name) {
		case "PATH", "SYSTEMROOT", "WINDIR", "SYSTEMDRIVE", "PATHEXT", "TMP", "TEMP", "TMPDIR", "COMSPEC":
			cmd.Env = append(cmd.Env, v)
		}
	}
	cmd.Env = append(cmd.Env, "HOME="+e.StateRoot, "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=file", "LC_ALL=C")
	cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "GIT_NO_REPLACE_OBJECTS=1", "GIT_AUTHOR_NAME=Polis", "GIT_COMMITTER_NAME=Polis", "GIT_AUTHOR_EMAIL=maintenance@polis.invalid", "GIT_COMMITTER_EMAIL=maintenance@polis.invalid", "GIT_AUTHOR_DATE=2000-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2000-01-01T00:00:00Z")
	cmd.WaitDelay = 3 * time.Second
	return cmd
}

// Attributes in a candidate may select a locally configured external filter.
// Neither checkout nor staging may launch that command on the host.
func (e Engine) rejectHostFilters(ctx context.Context, dir string) error {
	cmd := e.gitCmd(ctx, dir, "config", "--includes", "--name-only", "--get-regexp", `^filter\..*\.(clean|smudge|process)$`)
	err := cmd.Run()
	if err == nil {
		return errors.New("a maintenance repository requires a Git configuration without external checkout or staging filters")
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return nil
	}
	return fmt.Errorf("inspect Git filter configuration: %w", err)
}

type cappedOutput struct {
	buffer    bytes.Buffer
	limit     int
	truncated bool
}

func (b *cappedOutput) Write(p []byte) (int, error) {
	size := len(p)
	remaining := b.limit - b.buffer.Len()
	if size > remaining {
		b.truncated = true
		p = p[:remaining]
	}
	_, _ = b.buffer.Write(p)
	return size, nil
}

func (b *cappedOutput) String() string { return b.buffer.String() }

func (e Engine) git(ctx context.Context, dir string, limit int, args ...string) (string, error) {
	cmd := e.gitCmd(ctx, dir, args...)
	return runGitOutput(cmd, limit, args[0])
}

func runGitOutput(cmd *exec.Cmd, limit int, operation string) (string, error) {
	out, diag := cappedOutput{limit: limit}, cappedOutput{limit: 4096}
	cmd.Stdout, cmd.Stderr = &out, &diag
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", operation, err, strings.TrimSpace(diag.String()))
	}
	if out.truncated {
		return "", errors.New("maintenance git output exceeds its size limit")
	}
	return out.String(), nil
}

func protectedComponent(s string) bool {
	lower := strings.ToLower(s)
	// Also reject NTFS short names, alternate streams, devices, trailing dots
	// and spaces on every host, so the same workspace has portable semantics.
	device := strings.SplitN(lower, ".", 2)[0]
	switch lower {
	case ".git", ".gitmodules", ".gitattributes", ".gitignore", ".gitconfig":
		return true
	}
	return s == "" || strings.HasPrefix(lower, ".polis-write-") || strings.ContainsAny(s, "\\:~<>|\"?*") ||
		strings.HasSuffix(s, ".") || strings.HasSuffix(s, " ") || device == "con" || device == "nul" || device == "prn" || device == "aux" ||
		(len(device) == 4 && (strings.HasPrefix(device, "com") || strings.HasPrefix(device, "lpt")) && device[3] >= '0' && device[3] <= '9') ||
		strings.IndexFunc(s, func(r rune) bool { return r < 32 || r == 127 || unicode.Is(unicode.Cf, r) }) >= 0
}

func workspacePath(p string, allowRoot bool) (string, error) {
	if allowRoot && (p == "" || p == ".") {
		return ".", nil
	}
	if !fs.ValidPath(p) || !filepath.IsLocal(filepath.FromSlash(p)) || p == "." || len(p) > 1024 {
		return "", errors.New("invalid repository-relative path")
	}
	for _, part := range strings.Split(p, "/") {
		if protectedComponent(part) {
			return "", errors.New("protected repository path")
		}
	}
	return filepath.FromSlash(p), nil
}

func inspectPath(root *os.Root, path string, allowMissing bool) (fs.FileInfo, error) {
	var info fs.FileInfo
	current := "."
	for _, part := range strings.Split(path, string(filepath.Separator)) {
		current = filepath.Join(current, part)
		var err error
		info, err = root.Lstat(current)
		if allowMissing && errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			return nil, errors.New("links and special files are outside the source workspace")
		}
	}
	return info, nil
}

func (e Engine) file(ctx context.Context, id, p string, allowRoot, allowMissing bool, fn func(*os.Root, string, fs.FileInfo) error) error {
	path, err := workspacePath(p, allowRoot)
	if err != nil {
		return err
	}
	return e.withWorkspace(ctx, id, false, func(dir string) error {
		root, err := os.OpenRoot(filepath.Join(dir, "tree"))
		if err != nil {
			return err
		}
		defer root.Close()
		info, err := inspectPath(root, path, allowMissing)
		if err != nil {
			return err
		}
		return fn(root, path, info)
	})
}

func (e Engine) List(ctx context.Context, id, p string) ([]Entry, error) {
	entries := []Entry{}
	err := e.file(ctx, id, p, true, false, func(root *os.Root, path string, _ fs.FileInfo) error {
		items, err := fs.ReadDir(root.FS(), filepath.ToSlash(path))
		if err != nil {
			return err
		}
		for _, item := range items {
			if protectedComponent(item.Name()) {
				continue
			}
			info, err := item.Info()
			if err != nil {
				return err
			}
			if info.IsDir() || info.Mode().IsRegular() {
				entries = append(entries, Entry{item.Name(), info.IsDir(), info.Size()})
			}
			if len(entries) > 4096 {
				return errors.New("directory listing exceeds limit")
			}
		}
		return nil
	})
	return entries, err
}

func (e Engine) Read(ctx context.Context, id, p string) (string, error) {
	var content string
	err := e.file(ctx, id, p, false, false, func(root *os.Root, path string, info fs.FileInfo) error {
		var err error
		content, err = readText(root, path, info)
		return err
	})
	return content, err
}

func readText(root *os.Root, path string, info fs.FileInfo) (string, error) {
	if !info.Mode().IsRegular() || info.Size() > fileLimit {
		return "", errors.New("expected a regular text source file within 1 MiB")
	}
	f, err := root.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	content, err := io.ReadAll(io.LimitReader(f, fileLimit+1))
	if err != nil {
		return "", err
	}
	if len(content) > fileLimit || !utf8.Valid(content) || bytes.IndexByte(content, 0) >= 0 {
		return "", errors.New("expected UTF-8 text source within 1 MiB")
	}
	return string(content), nil
}

func uniqueSuffix() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Case-fold the comparison even on Unix. A task can add its own tests, but
// existing tests stay as an independent acceptance input on every host.
func (e Engine) checkEditable(ctx context.Context, dir, path string) error {
	path = filepath.ToSlash(path)
	if baselineTest(path) {
		list, err := e.git(ctx, dir, diffLimit, "ls-tree", "-r", "--name-only", "-z", "HEAD")
		if err != nil {
			return err
		}
		for _, name := range strings.Split(list, "\x00") {
			if strings.EqualFold(path, name) {
				return errors.New("existing baseline test is protected; add a separate regression test")
			}
		}
	}
	cmd := e.gitCmd(ctx, dir, "check-ignore", "--quiet", "--", path)
	diag := cappedOutput{limit: 512}
	cmd.Stderr = &diag
	err := cmd.Run()
	if err == nil {
		return errors.New("ignored repository path is outside the candidate")
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return nil
	}
	return fmt.Errorf("check repository path: %w: %s", err, diag.String())
}

func (e Engine) Write(ctx context.Context, id, p, content string) error {
	return e.file(ctx, id, p, false, true, func(root *os.Root, path string, info fs.FileInfo) error {
		return e.writeText(ctx, root, path, info, content)
	})
}

// Edit replaces a unique literal snippet in a single locked operation.
func (e Engine) Edit(ctx context.Context, id, p, before, after string) error {
	if before == "" || len(before) > fileLimit || len(after) > fileLimit {
		return errors.New("expected a nonempty bounded source snippet")
	}
	return e.file(ctx, id, p, false, false, func(root *os.Root, path string, info fs.FileInfo) error {
		content, err := readText(root, path, info)
		if err != nil {
			return err
		}
		first := strings.Index(content, before)
		if first < 0 || strings.Contains(content[first+1:], before) {
			return errors.New("source snippet must match exactly once; re-read the file")
		}
		return e.writeText(ctx, root, path, info, content[:first]+after+content[first+len(before):])
	})
}

func (e Engine) writeText(ctx context.Context, root *os.Root, path string, info fs.FileInfo, content string) error {
	if len(content) > fileLimit || !utf8.ValidString(content) || strings.ContainsRune(content, 0) {
		return errors.New("expected UTF-8 text source within 1 MiB")
	}
	if err := e.checkEditable(ctx, root.Name(), path); err != nil {
		return err
	}
	mode := fs.FileMode(0644)
	if info != nil {
		if !info.Mode().IsRegular() {
			return errors.New("expected a source file")
		}
		mode = info.Mode().Perm()
	}
	parent := filepath.Dir(path)
	if err := root.MkdirAll(parent, 0755); err != nil {
		return err
	}
	tmp := filepath.Join(parent, ".polis-write-"+uniqueSuffix())
	f, err := root.OpenFile(tmp, os.O_EXCL|os.O_CREATE|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	_, err = io.WriteString(f, content)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return root.Rename(tmp, path)
}

func (e Engine) Remove(ctx context.Context, id, p string) error {
	return e.file(ctx, id, p, false, false, func(root *os.Root, path string, info fs.FileInfo) error {
		if err := e.checkEditable(ctx, root.Name(), path); err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return errors.New("only individual source files can be removed")
		}
		return root.Remove(path)
	})
}

// snapshot writes a deterministic commit without moving a branch or the worker's HEAD.
func (e Engine) snapshot(ctx context.Context, dir string) (Candidate, error) {
	m, err := e.load(dir)
	if err != nil {
		return Candidate{}, err
	}
	treeDir := filepath.Join(dir, "tree")
	if err = e.rejectHostFilters(ctx, treeDir); err != nil {
		return Candidate{}, err
	}
	if _, err = e.git(ctx, treeDir, 4096, "add", "--all", "--", ".", ":(exclude,glob)**/.polis-write-*"); err != nil {
		return Candidate{}, err
	}
	tree, err := e.git(ctx, treeDir, 256, "write-tree")
	if err != nil {
		return Candidate{}, err
	}
	baseTree, err := e.git(ctx, treeDir, 256, "rev-parse", m.BaseCommit+"^{tree}")
	if err != nil {
		return Candidate{}, err
	}
	c := Candidate{m.BaseCommit, m.BaseCommit}
	if tree == baseTree {
		return c, nil
	}
	commit, err := e.git(ctx, treeDir, 256, "commit-tree", strings.TrimSpace(tree), "-p", m.BaseCommit, "-m", "Polis maintenance candidate")
	if err != nil {
		return Candidate{}, err
	}
	c.CandidateCommit = strings.TrimSpace(commit)
	if !commitID.MatchString(c.CandidateCommit) {
		return Candidate{}, errors.New("invalid candidate commit")
	}
	_, err = e.git(ctx, treeDir, 256, "update-ref", "refs/polis/maintenance/"+c.CandidateCommit, c.CandidateCommit)
	return c, err
}

func (e Engine) Snapshot(ctx context.Context, id string) (Candidate, error) {
	var c Candidate
	err := e.withWorkspace(ctx, id, false, func(dir string) error { var err error; c, err = e.snapshot(ctx, dir); return err })
	return c, err
}

func (e Engine) Diff(ctx context.Context, id string) (string, error) {
	c, err := e.Snapshot(ctx, id)
	if err != nil {
		return "", err
	}
	return e.candidateDiff(ctx, c)
}

func (e Engine) candidateDiff(ctx context.Context, c Candidate) (string, error) {
	return e.git(ctx, e.Repository, diffLimit, "diff", "--no-color", "--no-ext-diff", "--no-textconv", c.BaseCommit, c.CandidateCommit, "--")
}
