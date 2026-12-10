package control

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"polis/internal/kernel"
)

type githubStatus struct{ company, message string }
type publicationState struct{ latest atomic.Pointer[githubStatus] }

var repositoryName = regexp.MustCompile(`^[A-Za-z0-9_-]+/[A-Za-z0-9_-][A-Za-z0-9._-]*$`)
var sourceSHA = regexp.MustCompile(`^[a-f0-9]{40}$`)

// errPublicationIdentity 表示维护仓库没有可用的 git 作者身份，导出提交不能创建。
var errPublicationIdentity = errors.New("publication identity is not configured")

const publicationIdentityStatus = "推送暂停 · 请为维护仓库配置 git user.name 和 user.email（或 polis.githubAuthorName/Email）"

type publicationGit func(...string) (string, error)

// Local registration binds a company and an already published baseline.
// Only the controller uses the GitHub login. The worker never chooses the destination.
//
// 导出到 GitHub 的提交以操作员身份署名（作者与提交者相同）：优先使用维护仓库本地配置
// polis.githubAuthorName / polis.githubAuthorEmail，否则使用该仓库生效的 git user.name /
// user.email（local > global > system）。身份缺失或无效时暂停推送，绝不回退为 Polis 账号。
func (s *Service) runPublisher(ctx context.Context) {
	repo := os.Getenv("POLIS_MAINTENANCE_REPOSITORY")
	if !filepath.IsAbs(repo) {
		return
	}
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for ctx.Err() == nil {
		run, cancel := context.WithTimeout(ctx, 3*time.Minute)
		git := func(args ...string) (string, error) {
			cmd := exec.CommandContext(run, "git", append([]string{"--no-replace-objects", "-C", repo, "-c", "core.hooksPath=" + os.DevNull}, args...)...)
			cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GH_PROMPT_DISABLED=1", "GCM_INTERACTIVE=never")
			cmd.WaitDelay = 3 * time.Second
			data, err := cmd.Output()
			return strings.TrimSpace(string(data)), err
		}
		company, _ := git("config", "--local", "--get", "polis.githubCompany")
		target, _ := git("config", "--local", "--get", "polis.githubRepository")
		if company != "" && repositoryName.MatchString(target) {
			state, err := s.runtime.GetEvolution(run, company)
			if err == nil && state.Enabled {
				message, e := s.syncPublication(run, git, company, target, state.BaseCommit)
				if e != nil {
					message = publicationErrorStatus(e)
				}
				s.publication.latest.Store(&githubStatus{company, message})
			} else {
				s.publication.latest.Store(nil)
			}
		} else {
			s.publication.latest.Store(nil)
		}
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// publicationErrorStatus 把推送失败转换为操作员可执行的状态说明。
func publicationErrorStatus(err error) string {
	if errors.Is(err, errPublicationIdentity) {
		return publicationIdentityStatus
	}
	return "推送待重试 · 请检查 GitHub 登录、网络和远端分支"
}

// publicationIdentity 解析导出提交使用的操作员身份，不提供任何默认值。
func publicationIdentity(git publicationGit) (string, string, error) {
	lookup := func(override, fallback string) string {
		if v, err := git("config", "--local", "--get", override); err == nil && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
		v, err := git("config", "--get", fallback)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(v)
	}
	name := lookup("polis.githubAuthorName", "user.name")
	email := lookup("polis.githubAuthorEmail", "user.email")
	if name == "" || email == "" || strings.ContainsAny(name+email, "\x00\r\n<>") || !strings.Contains(email, "@") {
		return "", "", errPublicationIdentity
	}
	return name, email, nil
}

// exportCommitArgs 生成导出提交的 commit-tree 参数，作者与提交者均为操作员身份。
func exportCommitArgs(name, email, tree, parent, sha string) []string {
	return []string{"-c", "user.name=" + name, "-c", "user.email=" + email, "commit-tree", tree, "-p", parent, "-m", "Polis evolution " + sha[:8] + "\n\nPolis-Source: " + sha}
}

func (s *Service) syncPublication(ctx context.Context, git publicationGit, company, target, head string) (string, error) {
	const checkpoint = "refs/polis/github-published"
	base, err := git("rev-parse", "--verify", checkpoint)
	if err != nil {
		return "", err
	}
	published, err := git("rev-parse", "--verify", "refs/polis/export/"+base)
	if err != nil || !sourceSHA.MatchString(published) {
		return "", errors.New("missing publication anchor")
	}
	if head != base {
		// A group integration joins a tested installed release to a promoted source.
		bridges := make(map[string]string)
		var linked []kernel.MaintenanceCase
		refs, err := git("for-each-ref", "--format=%(objectname)", "refs/polis/group-integration/")
		if err != nil {
			return "", err
		}
		for _, rev := range strings.Fields(refs) {
			line, e := git("rev-list", "--parents", "-n", "1", rev)
			parts := strings.Fields(line)
			if e != nil || len(parts) != 3 {
				continue
			}
			bridges[rev] = line
			linked = append(linked, kernel.MaintenanceCase{IsEvolution: true, Status: "approved", TrialStatus: "promoted", ReviewedCommit: rev, Evidence: kernel.MaintenanceCandidateEvidence{BaseCommit: parts[1], CandidateCommit: rev, Passed: true}})
		}
		// 调用方已通过 GetEvolution 确认公司处于启用的自我进化状态。组集成引用已能连接基线时
		// 无需再读取维护记录；否则合并已晋升的维护记录（组集成记录在后，与原先的覆盖顺序一致）。
		chain, err := publicationChain(linked, base, head)
		if err != nil {
			cases, err := s.runtime.ListMaintenanceCases(ctx, company)
			if err != nil {
				return "", err
			}
			if chain, err = publicationChain(append(cases, linked...), base, head); err != nil {
				return "", err
			}
		}
		if published, err = exportChain(git, chain, bridges, published); err != nil {
			return "", err
		}
		if _, err = git("-c", "credential.helper=", "-c", "credential.helper=!gh auth git-credential", "push", "--no-follow-tags", "https://github.com/"+target+".git", published+":refs/heads/polis/evolution"); err != nil {
			return "", err
		}
		if _, err = git("update-ref", checkpoint, head, base); err != nil {
			return "", err
		}
	}
	return target + " · polis/evolution · 已推送 " + published[:8], nil
}

// exportChain 为每个已晋升的源提交创建或复用导出提交，返回最新导出提交。
// 已存在的导出引用原样复用；只有需要新建导出提交时才解析操作员身份。
func exportChain(git publicationGit, chain []kernel.MaintenanceCase, bridges map[string]string, published string) (string, error) {
	var name, email string
	for _, c := range chain {
		sha := c.Evidence.CandidateCommit
		parents, err := git("rev-list", "--parents", "-n", "1", sha)
		if err != nil || (parents != sha+" "+c.Evidence.BaseCommit && parents != bridges[sha]) {
			return "", errors.New("unexpected source ancestry")
		}
		tree, err := git("rev-parse", sha+"^{tree}")
		if err != nil {
			return "", err
		}
		ref := "refs/polis/export/" + sha
		next, err := git("rev-parse", "--verify", "--quiet", ref)
		if err != nil {
			if name == "" {
				if name, email, err = publicationIdentity(git); err != nil {
					return "", err
				}
			}
			next, err = git(exportCommitArgs(name, email, tree, published, sha)...)
			if err != nil {
				return "", err
			}
			if _, err = git("update-ref", ref, next, strings.Repeat("0", 40)); err != nil {
				return "", err
			}
		}
		proof, err := git("show", "-s", "--format=%T %P", next)
		if err != nil || proof != tree+" "+published {
			return "", errors.New("unexpected export ancestry")
		}
		published = next
	}
	return published, nil
}

func publicationChain(cases []kernel.MaintenanceCase, base, head string) ([]kernel.MaintenanceCase, error) {
	byCommit := make(map[string]kernel.MaintenanceCase)
	for _, c := range cases {
		if c.IsEvolution && c.Status == "approved" && c.TrialStatus == "promoted" && c.Evidence.Passed && c.ReviewedCommit == c.Evidence.CandidateCommit {
			byCommit[c.ReviewedCommit] = c
		}
	}
	var chain []kernel.MaintenanceCase
	for head != base {
		c, ok := byCommit[head]
		if !ok || !sourceSHA.MatchString(head) {
			return nil, errors.New("missing approved ancestor")
		}
		delete(byCommit, head)
		chain = append(chain, c)
		head = c.Evidence.BaseCommit
	}
	slices.Reverse(chain)
	return chain, nil
}
