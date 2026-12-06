package maintenance

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// ResolveBase pins a full local commit without creating a worktree.
func (e Engine) ResolveBase(ctx context.Context, base string) (string, error) {
	if base == "" {
		base = "HEAD"
	}
	if base != "HEAD" && !commitID.MatchString(base) {
		return "", errors.New("base must be HEAD or a full Git commit ID")
	}
	if err := e.validatePaths(); err != nil {
		return "", err
	}
	repo, err := filepath.EvalSymlinks(e.Repository)
	if err != nil {
		return "", err
	}
	top, err := e.git(ctx, repo, 4096, "rev-parse", "--show-toplevel")
	if err != nil || !samePath(repo, filepath.FromSlash(strings.TrimSpace(top))) {
		return "", errors.New("configured maintenance repository must be a Git worktree root")
	}
	value, err := e.git(ctx, repo, 256, "rev-parse", "--verify", base+"^{commit}")
	if err != nil {
		return "", err
	}
	value = strings.TrimSpace(value)
	if !commitID.MatchString(value) || (base != "HEAD" && base != value) {
		return "", errors.New("invalid local base commit")
	}
	return value, nil
}

func revisionPath(commit, p string, allowRoot bool) (string, error) {
	if !commitID.MatchString(commit) {
		return "", errors.New("review requires a pinned commit ID")
	}
	name, err := workspacePath(p, allowRoot)
	if err != nil {
		return "", err
	}
	return filepath.ToSlash(name), nil
}

// ListRevision and ReadRevision access Git objects directly. A later worktree
// edit or HEAD movement cannot change the files an independent reviewer sees.
func (e Engine) ListRevision(ctx context.Context, commit, p string) ([]Entry, error) {
	name, err := revisionPath(commit, p, true)
	if err != nil {
		return nil, err
	}
	tree := commit
	if name != "." {
		tree += ":" + name
	}
	raw, err := e.git(ctx, e.Repository, diffLimit, "ls-tree", "-l", "-z", tree)
	if err != nil {
		return nil, err
	}
	out := []Entry{}
	for _, record := range strings.Split(raw, "\x00") {
		if record == "" {
			continue
		}
		meta, name, ok := strings.Cut(record, "\t")
		if !ok || protectedComponent(name) {
			continue
		}
		fields := strings.Fields(meta)
		if len(fields) != 4 {
			return nil, errors.New("invalid Git tree entry")
		}
		switch fields[0] {
		case "040000":
			out = append(out, Entry{Name: name, Directory: true})
		case "100644", "100755":
			size, err := strconv.ParseInt(fields[3], 10, 64)
			if err != nil {
				return nil, err
			}
			out = append(out, Entry{Name: name, Size: size})
		}
		if len(out) > 4096 {
			return nil, errors.New("directory listing exceeds limit")
		}
	}
	return out, nil
}

func (e Engine) ReadRevision(ctx context.Context, commit, p string) (string, error) {
	name, err := revisionPath(commit, p, false)
	if err != nil {
		return "", err
	}
	meta, err := e.git(ctx, e.Repository, 256, "ls-tree", "--format=%(objectmode) %(objectname) %(objectsize)", commit, "--", name)
	if err != nil {
		return "", err
	}
	fields := strings.Fields(meta)
	if len(fields) != 3 || (fields[0] != "100644" && fields[0] != "100755") {
		return "", errors.New("expected an existing regular source file")
	}
	size, err := strconv.ParseInt(fields[2], 10, 64)
	if err != nil || size > fileLimit {
		return "", errors.New("source file exceeds 1 MiB")
	}
	return e.readBlob(ctx, fields[1])
}

func (e Engine) readBlob(ctx context.Context, id string) (string, error) {
	content, err := e.git(ctx, e.Repository, fileLimit, "cat-file", "blob", id)
	if err != nil {
		return "", err
	}
	if !utf8.ValidString(content) || strings.ContainsRune(content, 0) {
		return "", errors.New("expected UTF-8 source text")
	}
	return content, nil
}

type Match struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

// SearchRevision returns a bounded literal search of committed text blobs.
func (e Engine) SearchRevision(ctx context.Context, commit, p, query string) ([]Match, error) {
	name, err := revisionPath(commit, p, true)
	if err != nil {
		return nil, err
	}
	if query == "" || len(query) > 256 || strings.ContainsAny(query, "\x00\r\n") {
		return nil, errors.New("expected a single-line literal search of up to 256 bytes")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	args := []string{"grep", "-n", "-F", "--full-name", "--no-color", "-I", "--no-textconv", "--no-column", "--no-heading", "--no-break", "-z", "-e", query, commit, "--"}
	if name != "." {
		args = append(args, name)
	}
	cmd := e.gitCmd(ctx, e.Repository, args...)
	out := cappedOutput{limit: 1 << 20}
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return []Match{}, nil
		}
		return nil, fmt.Errorf("search committed text: %w", err)
	}
	matches := []Match{}
	lines := strings.Split(out.String(), "\n")
	for _, line := range lines[:len(lines)-1] {
		fields := strings.SplitN(line, "\x00", 3)
		if len(fields) != 3 {
			continue
		}
		path, ok := strings.CutPrefix(fields[0], commit+":")
		if !ok {
			continue
		}
		if _, err := workspacePath(path, false); err != nil {
			continue
		}
		number, err := strconv.Atoi(fields[1])
		if err != nil {
			return nil, err
		}
		text := strings.TrimSuffix(fields[2], "\r")
		start := max(0, strings.Index(text, query)-128)
		text = strings.ToValidUTF8(text[start:min(start+512, len(text))], "")
		matches = append(matches, Match{Path: path, Line: number, Text: text})
		if len(matches) == 64 {
			break
		}
	}
	if len(matches) == 0 && out.truncated {
		return nil, errors.New("search exceeded output limit; narrow the directory or literal query")
	}
	return matches, nil
}
