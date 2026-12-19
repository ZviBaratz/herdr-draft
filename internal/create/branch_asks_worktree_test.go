package create

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/ZviBaratz/herdr-draft/internal/config"
)

// These pin the v2 spec §13 amendment of 2026-12-19: --branch names a
// worktree's branch and --base the commit one is cut from, so either asks
// for a worktree when neither worktree flag was given. Both used to be
// dropped in silence wherever a default had turned the worktree off, and a
// session meant for branch NAME started on whatever its checkout had.

// harnessProjectDir is the project every harness run is made in.
const harnessProjectDir = "/projects/thing"

// worktreeOffCause is one default that turns the worktree off with neither
// worktree flag on the command line.
type worktreeOffCause struct {
	// tier is the provenance a create reports for the worktree it did not
	// make, which is what shows this cause, and not another, turned it off.
	tier    string
	turnOff func(t *testing.T, h *harness)
}

// worktreeOffCauses is every tier of v2 spec §10 that can hold the worktree
// toggle, highest first. A project outside git is the fifth cause, and has
// its own test: there the worktree is refused, not made.
var worktreeOffCauses = []worktreeOffCause{
	{
		tier: "projects.json",
		turnOff: func(t *testing.T, h *harness) {
			projectKey := projectMemoryKey(harnessProjectDir, harnessProjectDir)
			remembered := `{"version":1,"entries":{"` + projectKey +
				`":{"kind":"claude","worktree":false,"placement":"new-space","seen":"2026-09-01T00:00:00Z"}}}`
			writeFile(t, filepath.Join(h.env.StateDir, "projects.json"), remembered)
		},
	},
	{
		tier: ".herdr-draft.toml",
		turnOff: func(_ *testing.T, h *harness) {
			h.deps.RepoConfig = func(string) config.RepoConfig {
				return config.RepoConfig{DefaultWorktree: boolp(false)}
			}
		},
	},
	{
		tier: "last-used.json",
		turnOff: func(t *testing.T, h *harness) {
			writeFile(t, filepath.Join(h.env.StateDir, "last-used.json"),
				`{"kind":"claude","placement":"new-space","worktree":false}`)
		},
	},
	{
		tier: "config.toml",
		turnOff: func(t *testing.T, h *harness) {
			writeConfig(t, h.env.ConfigDir, worktreeOffByDefault)
		},
	},
}

// dryRunReport runs one --dry-run --json create and decodes what it would
// make, failing the test when the create is refused.
func dryRunReport(t *testing.T, h *harness, args ...string) jsonReport {
	t.Helper()
	if code := h.run(append(args, "--dry-run", "--json")...); code != ExitOK {
		t.Fatalf("create %v: exit = %d, want %d\nstderr: %s", args, code, ExitOK, h.stderr)
	}
	return decodeReport(t, h.stdout.String())
}

// refusalLine is the line a refused create says why on: the first of stderr.
// A malformed command line gets the whole usage after it, which names every
// flag, so a test of what a refusal names reads this line and no further.
func refusalLine(h *harness) string {
	line, _, _ := strings.Cut(h.stderr.String(), "\n")
	return line
}

// TestBranchOrBaseAsksForAWorktreeOverEveryDefault: under each default that
// turns the worktree off, --branch alone and --base alone still get the
// worktree they describe, and --json says a flag decided it.
//
// The first run of each case is the guard on the premise: with neither
// flag, this cause turns the worktree off, and says so by its own name.
func TestBranchOrBaseAsksForAWorktreeOverEveryDefault(t *testing.T) {
	const branch, base = "you/fix", "main"
	for _, cause := range worktreeOffCauses {
		t.Run(cause.tier, func(t *testing.T) {
			h := newHarness(t)
			cause.turnOff(t, h)
			withNeither := dryRunReport(t, h, "--title", "t")
			if withNeither.Worktree || withNeither.Provenance["worktree"] != cause.tier {
				t.Fatalf("test setup: worktree = %v from %q, want it off from %s",
					withNeither.Worktree, withNeither.Provenance["worktree"], cause.tier)
			}

			h = newHarness(t)
			cause.turnOff(t, h)
			withBranch := dryRunReport(t, h, "--title", "t", "--branch", branch)
			if !withBranch.Worktree || withBranch.Branch != branch {
				t.Errorf("--branch %s: worktree = %v, branch = %q; want a worktree on that branch",
					branch, withBranch.Worktree, withBranch.Branch)
			}
			if got := withBranch.Provenance["worktree"]; got != provenanceFlag {
				t.Errorf("--branch: provenance[worktree] = %q, want %q", got, provenanceFlag)
			}

			h = newHarness(t)
			cause.turnOff(t, h)
			withBase := dryRunReport(t, h, "--title", "t", "--base", base)
			if !withBase.Worktree || withBase.Base != base || withBase.Branch == "" {
				t.Errorf("--base %s: worktree = %v, base = %q, branch = %q; want a worktree cut from it on the derived branch",
					base, withBase.Worktree, withBase.Base, withBase.Branch)
			}
			if got := withBase.Provenance["worktree"]; got != provenanceFlag {
				t.Errorf("--base: provenance[worktree] = %q, want %q", got, provenanceFlag)
			}
		})
	}
}

// TestBranchAloneCreatesItsWorktree is the rule past the report: a real
// create asks herdr for the worktree on the named branch, and what ran is
// what is remembered, as for every other create.
func TestBranchAloneCreatesItsWorktree(t *testing.T) {
	const branch = "you/fix"
	h := newHarness(t)
	writeConfig(t, h.env.ConfigDir, worktreeOffByDefault)

	if code := h.run("--title", "t", "--branch", branch); code != ExitOK {
		t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitOK, h.stderr)
	}
	creates := worktreeCreates(h)
	if len(creates) != 1 || !strings.Contains(creates[0], branch) {
		t.Fatalf("worktree creates = %v, want exactly one, on %s", creates, branch)
	}
	state, _ := config.LoadState(h.env.StateDir)
	if state.LastWorktree == nil || !*state.LastWorktree {
		t.Errorf("last-used worktree = %v, want a recorded true: the session ran in a worktree", state.LastWorktree)
	}
}

// TestBranchAloneOnABranchThatExistsIsRefused is the case the silence hurt
// most: a session meant for a branch that is already there. Asking for a
// worktree, --branch meets the refusal --worktree --branch always met.
func TestBranchAloneOnABranchThatExistsIsRefused(t *testing.T) {
	h := newHarness(t)
	writeConfig(t, h.env.ConfigDir, worktreeOffByDefault)
	h.git.branches = map[string]bool{branchThatExists: true}

	if code := h.run("--title", "fix login", "--branch", branchThatExists); code != ExitUsage {
		t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitUsage, h.stderr)
	}
	if !strings.Contains(h.stderr.String(), `"`+branchThatExists+`"`) {
		t.Errorf("stderr should name the branch:\n%s", h.stderr)
	}
	if h.createdAnything() {
		t.Errorf("a refused create must create nothing, got %v", h.runner.calls)
	}
}

// TestExitTwo_BranchOrBaseOutsideGit: outside a repository no worktree can
// be made, so the flag that asks for one is refused, by its own name and
// the directory's. A caller who never typed --worktree could not otherwise
// tell why a worktree was wanted at all.
func TestExitTwo_BranchOrBaseOutsideGit(t *testing.T) {
	for _, tc := range []struct {
		flagName string
		args     []string
	}{
		{"--branch", []string{"--title", "t", "--branch", "you/fix"}},
		{"--base", []string{"--title", "t", "--base", "main"}},
	} {
		t.Run(tc.flagName, func(t *testing.T) {
			h := newHarness(t)
			h.git.isRepo, h.git.commits = false, nil

			if code := h.run(tc.args...); code != ExitUsage {
				t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitUsage, h.stderr)
			}
			for _, want := range []string{tc.flagName, harnessProjectDir, "git repository"} {
				if !strings.Contains(h.stderr.String(), want) {
					t.Errorf("stderr = %q, want it to name %s", h.stderr, want)
				}
			}
			if h.createdAnything() {
				t.Errorf("a refused create must create nothing, got %v", h.runner.calls)
			}
		})
	}
}

// TestExitTwo_BaseWithoutAWorktree: --base asks for a worktree, so beside a
// request for none it is a contradiction, refused before anything reaches
// herdr, as --branch beside one is (TestExitTwo_BranchWithoutAWorktree). It
// used to be accepted and dropped.
func TestExitTwo_BaseWithoutAWorktree(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"no-worktree first", []string{"--title", "t", "--no-worktree", "--base", "main"}},
		{"base first", []string{"--title", "t", "--base", "main", "--no-worktree"}},
		{"worktree=false", []string{"--title", "t", "--worktree=false", "--base", "main"}},
		{"empty base", []string{"--title", "t", "--no-worktree", "--base", ""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			if code := h.run(tc.args...); code != ExitUsage {
				t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitUsage, h.stderr)
			}
			if h.runner.called("WorkspaceList") {
				t.Errorf("the refused pair reached herdr: %v", h.runner.calls)
			}
			for _, flagName := range []string{"--base", "--no-worktree"} {
				if !strings.Contains(refusalLine(h), flagName) {
					t.Errorf("the refusal is %q, want it to name %s", refusalLine(h), flagName)
				}
			}
		})
	}
}

// TestBaseWithAWorktreeRequestIsNotRefused guards the refusal above against
// reading --no-worktree's presence and not its value, as
// TestBranchWithAWorktreeRequestIsNotRefused guards --branch's.
func TestBaseWithAWorktreeRequestIsNotRefused(t *testing.T) {
	const base = "main"
	h := newHarness(t)
	if got := dryRunReport(t, h, "--title", "t", "--no-worktree=false", "--base", base).Base; got != base {
		t.Errorf("report's base = %q, want %q", got, base)
	}
}

// TestPlacementBesideBranchNamesTheFlagThatAsked: a placement only a session
// without a worktree can have is refused beside --branch, and the refusal
// says --branch is why there is a worktree. Sent to --no-worktree with no
// more than that, the caller would meet a second refusal.
func TestPlacementBesideBranchNamesTheFlagThatAsked(t *testing.T) {
	h := newHarness(t)
	writeConfig(t, h.env.ConfigDir, worktreeOffByDefault)
	h.env.WorkspaceID, h.env.TabID, h.env.PaneID = "wS9", "tT9", "pP9"

	if code := h.run("--title", "t", "--branch", "you/fix", "--placement", "tab-here"); code != ExitUsage {
		t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitUsage, h.stderr)
	}
	if want := "the worktree is on here from --branch"; !strings.Contains(h.stderr.String(), want) {
		t.Errorf("stderr = %q, want it to say %q", h.stderr, want)
	}
	if h.createdAnything() {
		t.Errorf("a refused create must create nothing, got %v", h.runner.calls)
	}
}
