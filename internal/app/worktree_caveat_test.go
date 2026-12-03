package app

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ZviBaratz/herdr-draft/internal/herdrc"
)

// caveatBranch is the branch unsetBlockedSubmit's session is cut on.
const caveatBranch = "zvi/fix-pagination"

// unsetBlockedSubmit is a settled worktree form, ready for ⌃S, whose plan
// ends its worktree step StepFailedNonFatal: the one step that still can
// since placement spec §15.5 (#221). The project is a real clone with an
// origin/develop; runner's worktree create cuts the branch from it, leaves
// it tracking that base the way git's default branch.autoSetupMerge does,
// and then locks the clone's config, so the unset that follows fails.
// popupTab is the tab the popup was opened over ("" for none).
func unsetBlockedSubmit(t *testing.T, runner *submitFakeRunner, popupTab string) Model {
	t.Helper()
	// branch.autoSetupMerge=always in a developer's own config would make
	// the tracking deliberate, and the step would have nothing to report.
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	upstream := t.TempDir()
	gitIn(t, upstream, "init", "-q", "-b", "main")
	gitIn(t, upstream, "commit", "-q", "--allow-empty", "-m", "init")
	gitIn(t, upstream, "checkout", "-qb", "develop")
	gitIn(t, upstream, "commit", "-q", "--allow-empty", "-m", "develop's own")
	gitIn(t, upstream, "checkout", "-q", "main")
	repo := filepath.Join(t.TempDir(), "clone")
	gitIn(t, upstream, "clone", "-q", upstream, repo)

	checkout := filepath.Join(t.TempDir(), "wt")
	runner.topo = herdrc.CreatedTopology{WorkspaceID: "ws-1", TabID: "tab-1", PaneID: "pane-1", CheckoutPath: checkout, Branch: caveatBranch}
	// This runs on Execute's goroutine, where a t.Fatal would end that
	// goroutine and leave the submit waiting for good, so it reports with
	// t.Error and lets the plan go on to fail the test's own checks.
	runner.onWorktreeCreate = func(req herdrc.WorktreeCreateReq) {
		if err := gitRun(repo, "worktree", "add", "-q", "--no-track", "-b", req.Branch, checkout, req.Base); err != nil {
			t.Error(err)
			return
		}
		if err := gitRun(repo, "branch", "--set-upstream-to="+req.Base, req.Branch); err != nil {
			t.Error(err)
			return
		}
		// Another git writing the config at the same moment: git takes
		// this lock for every config write.
		if err := os.WriteFile(filepath.Join(repo, ".git", "config.lock"), nil, 0o644); err != nil {
			t.Errorf("lock config: %v", err)
		}
	}

	m := newSubmitTestModel(t, runner, testSetup{Ctx: herdrc.Context{WorkspaceCwd: repo, TabID: popupTab}})
	m = settle(t, m)
	m.title.SetTitle("Fix pagination", false)
	m.worktree.SetGitTarget(true) // must precede SetOn: the chip row starts inert
	m.worktree.SetOn(true)
	m.worktree.SetBranch(caveatBranch, false)
	m.worktree.SetBaseItems(1, []string{"main", "origin/develop"})
	m.worktree.SetBase("origin/develop")
	return m
}

// gitIn runs git in dir for a test's fixture, failing the test if it
// fails. Only for the test's own goroutine; see gitRun.
func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	if err := gitRun(dir, args...); err != nil {
		t.Fatal(err)
	}
}

// gitRun runs git in dir and returns its failure with its output. GIT_* is
// stripped from the environment for the reason internal/gitx's tests give:
// `git rebase --exec` exports GIT_DIR in a linked worktree, and a helper
// that inherits it acts on the repository running the tests (#186).
func gitRun(dir string, args ...string) error {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env,
		"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_SYSTEM="+os.DevNull,
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git %v (in %s): %w\n%s", args, dir, err, out)
	}
	return nil
}
