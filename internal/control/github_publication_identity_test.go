package control

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// publicationRepo 是一个真实的 git 维护仓库夹具：已发布基线 base（导出锚点 anchor），
// 以及一个由组集成引用连接到 base 的待发布源提交 head。
type publicationRepo struct {
	t      *testing.T
	dir    string
	env    []string
	pushes []string
	base   string
	anchor string
	head   string
	tree   string
}

func fixtureIdentity(args ...string) []string {
	return append([]string{"-c", "user.name=Fixture", "-c", "user.email=fixture@example.com"}, args...)
}

func newPublicationRepo(t *testing.T) *publicationRepo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	r := &publicationRepo{t: t, dir: t.TempDir()}
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			r.env = append(r.env, kv)
		}
	}
	// 隔离全局与系统配置，身份只来自测试写入的仓库本地配置。
	r.env = append(r.env, "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0")
	r.must("init", "-q")
	r.write("a.txt", "base\n")
	r.must("add", "a.txt")
	r.must(fixtureIdentity("commit", "-q", "-m", "base")...)
	r.base = r.must("rev-parse", "HEAD")
	baseTree := r.must("rev-parse", "HEAD^{tree}")
	r.anchor = r.must(fixtureIdentity("commit-tree", baseTree, "-m", "published baseline")...)
	r.must("update-ref", "refs/polis/export/"+r.base, r.anchor)
	r.must("update-ref", "refs/polis/github-published", r.base)
	release := r.must(fixtureIdentity("commit-tree", baseTree, "-m", "installed release")...)
	r.write("a.txt", "promoted\n")
	r.must("add", "a.txt")
	r.tree = r.must("write-tree")
	r.head = r.must(fixtureIdentity("commit-tree", r.tree, "-p", r.base, "-p", release, "-m", "group integration")...)
	r.must("update-ref", "refs/polis/group-integration/release", r.head)
	return r
}

func (r *publicationRepo) write(name, content string) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.dir, name), []byte(content), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *publicationRepo) run(args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"--no-replace-objects", "-C", r.dir, "-c", "core.hooksPath=" + os.DevNull}, args...)...)
	cmd.Env = r.env
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

func (r *publicationRepo) must(args ...string) string {
	r.t.Helper()
	out, err := r.run(args...)
	if err != nil {
		r.t.Fatalf("git %v: %v", args, err)
	}
	return out
}

// publish 运行真实的发布流程；推送被截获记录，不访问网络。
func (r *publicationRepo) publish() (message string, err error) {
	r.t.Helper()
	git := func(args ...string) (string, error) {
		for _, a := range args {
			if a == "push" {
				r.pushes = append(r.pushes, args[len(args)-1])
				return "", nil
			}
		}
		return r.run(args...)
	}
	defer func() {
		if p := recover(); p != nil {
			r.t.Fatalf("publishing a group integration chain required the maintenance database: %v", p)
		}
	}()
	return (&Service{}).syncPublication(context.Background(), git, "company", "owner/repo", r.head)
}

func (r *publicationRepo) exported() (string, bool) {
	sha, err := r.run("rev-parse", "--verify", "--quiet", "refs/polis/export/"+r.head)
	return sha, err == nil && sha != ""
}

func TestPublicationExportCommitUsesOperatorGitIdentity(t *testing.T) {
	r := newPublicationRepo(t)
	r.must("config", "user.name", "[REDACTED_NAME]")
	r.must("config", "user.email", "operator@example.com")
	message, err := r.publish()
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	exported, ok := r.exported()
	if !ok {
		t.Fatal("export ref was not created")
	}
	if got := r.must("show", "-s", "--format=%an|%ae|%cn|%ce", exported); got != "[REDACTED_NAME]|operator@example.com|[REDACTED_NAME]|operator@example.com" {
		t.Fatalf("exported commit identity = %q, want the operator as author and committer", got)
	}
	if got := r.must("show", "-s", "--format=%T %P", exported); got != r.tree+" "+r.anchor {
		t.Fatalf("exported ancestry = %q, want %s %s", got, r.tree, r.anchor)
	}
	if body := r.must("show", "-s", "--format=%B", exported); !strings.HasPrefix(body, "Polis evolution "+r.head[:8]) || !strings.Contains(body, "Polis-Source: "+r.head) {
		t.Fatalf("exported message = %q", body)
	}
	if len(r.pushes) != 1 || r.pushes[0] != exported+":refs/heads/polis/evolution" {
		t.Fatalf("pushes = %v", r.pushes)
	}
	if got := r.must("rev-parse", "refs/polis/github-published"); got != r.head {
		t.Fatalf("publication checkpoint = %s, want %s", got, r.head)
	}
	if !strings.Contains(message, exported[:8]) {
		t.Fatalf("status = %q", message)
	}
}

func TestPublicationExportCommitPrefersPolisAuthorOverride(t *testing.T) {
	r := newPublicationRepo(t)
	r.must("config", "user.name", "Machine Account")
	r.must("config", "user.email", "machine@example.com")
	r.must("config", "polis.githubAuthorName", "Operator Override")
	r.must("config", "polis.githubAuthorEmail", "override@example.com")
	if _, err := r.publish(); err != nil {
		t.Fatalf("publish: %v", err)
	}
	exported, ok := r.exported()
	if !ok {
		t.Fatal("export ref was not created")
	}
	if got := r.must("show", "-s", "--format=%an|%ae|%cn|%ce", exported); got != "Operator Override|override@example.com|Operator Override|override@example.com" {
		t.Fatalf("exported commit identity = %q, want the polis.githubAuthor* override", got)
	}
}

func TestPublicationWithoutOperatorIdentityPushesNothing(t *testing.T) {
	for label, config := range map[string][]string{
		"unconfigured":  nil,
		"missing email": {"user.name", "[REDACTED_NAME]"},
		"invalid email": {"user.name", "[REDACTED_NAME]", "user.email", "operator"},
	} {
		t.Run(label, func(t *testing.T) {
			r := newPublicationRepo(t)
			for i := 0; i+1 < len(config); i += 2 {
				r.must("config", config[i], config[i+1])
			}
			_, err := r.publish()
			if err == nil || !strings.Contains(err.Error(), "identity") {
				t.Fatalf("publish error = %v, want a missing identity error", err)
			}
			if sha, ok := r.exported(); ok {
				t.Fatalf("created export %s without an operator identity: %s", sha, r.must("show", "-s", "--format=%an <%ae>", sha))
			}
			if len(r.pushes) != 0 {
				t.Fatalf("pushed without an operator identity: %v", r.pushes)
			}
			if got := r.must("rev-parse", "refs/polis/github-published"); got != r.base {
				t.Fatalf("publication checkpoint moved to %s", got)
			}
		})
	}
}

func TestPublicationReusesExistingExportWithoutIdentity(t *testing.T) {
	r := newPublicationRepo(t)
	existing := r.must(fixtureIdentity("commit-tree", r.tree, "-p", r.anchor, "-m", "Polis evolution "+r.head[:8]+"\n\nPolis-Source: "+r.head)...)
	r.must("update-ref", "refs/polis/export/"+r.head, existing)
	if _, err := r.publish(); err != nil {
		t.Fatalf("publish: %v", err)
	}
	if got, _ := r.exported(); got != existing {
		t.Fatalf("existing export was rewritten: %s, want %s", got, existing)
	}
	if len(r.pushes) != 1 || r.pushes[0] != existing+":refs/heads/polis/evolution" {
		t.Fatalf("pushes = %v", r.pushes)
	}
}
