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

type publicationGit func(...string) (string, error)

// Local registration binds a company and an already published baseline.
// Only the controller uses the GitHub login. The worker never chooses the destination.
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
					message = "推送待重试 · 请检查 GitHub 登录、网络和远端分支"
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
		cases, err := s.runtime.ListMaintenanceCases(ctx, company)
		if err != nil {
			return "", err
		}
		// A group integration joins a tested installed release to a promoted source.
		bridges := make(map[string]string)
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
			cases = append(cases, kernel.MaintenanceCase{IsEvolution: true, Status: "approved", TrialStatus: "promoted", ReviewedCommit: rev, Evidence: kernel.MaintenanceCandidateEvidence{BaseCommit: parts[1], CandidateCommit: rev, Passed: true}})
		}
		chain, err := publicationChain(cases, base, head)
		if err != nil {
			return "", err
		}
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
				next, err = git("-c", "user.name=Polis", "-c", "user.email=polis@users.noreply.github.com", "commit-tree", tree, "-p", published, "-m", "Polis evolution "+sha[:8]+"\n\nPolis-Source: "+sha)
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
		if _, err = git("-c", "credential.helper=", "-c", "credential.helper=!gh auth git-credential", "push", "--no-follow-tags", "https://github.com/"+target+".git", published+":refs/heads/polis/evolution"); err != nil {
			return "", err
		}
		if _, err = git("update-ref", checkpoint, head, base); err != nil {
			return "", err
		}
	}
	return target + " · polis/evolution · 已推送 " + published[:8], nil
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
