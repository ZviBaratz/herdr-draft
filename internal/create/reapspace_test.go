package create

import (
	"errors"
	"strings"
	"testing"
)

// spaceMarkCall is the write pane-reaper's gate reads, as fakeRunner
// records it for the first space a run makes (wS1).
const spaceMarkCall = "WorkspaceReportToken(wS1,herdr-draft,pane_reaper_space=disposable)"

// TestReap_MarksTheNewSpaceItMade: `create --reap` in a new plain space
// marks that space, so pane-reaper may close its last pane when the agent
// marks itself ready. A `--no-worktree` space has no linked worktree record
// for the reaper to go by, so the token is the only thing that says so.
func TestReap_MarksTheNewSpaceItMade(t *testing.T) {
	h := newHarness(t)
	code := h.run("--title", "t", "--no-worktree", "--placement", "new-space", "--prompt", "look at the login redirect loop", "--reap")
	if code != ExitOK {
		t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitOK, h.stderr)
	}
	if got := h.runner.countCalls("WorkspaceReportToken"); got != 1 {
		t.Fatalf("the space was marked %d times, want once: %v", got, h.runner.calls)
	}
	if calls := strings.Join(h.runner.calls, "\n"); !strings.Contains(calls, spaceMarkCall) {
		t.Errorf("calls = %v, want %s", h.runner.calls, spaceMarkCall)
	}
}

// TestReap_MarksNoSpaceItWasNotAskedToOrDidNotMake: `--no-reap` is held by
// code -- such a space keeps its last pane even if a prompt pasted later
// marks the pane -- and a tab or a split is in a space that was already
// somebody's.
func TestReap_MarksNoSpaceItWasNotAskedToOrDidNotMake(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"--no-reap", []string{"--no-worktree", "--placement", "new-space", "--no-reap"}},
		{"neither flag, with [reaper] mark_ready off", []string{"--no-worktree", "--placement", "new-space"}},
		{"a tab here", []string{"--no-worktree", "--placement", "tab-here", "--reap"}},
		{"a split here", []string{"--no-worktree", "--placement", "split-here", "--reap"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			// The invoking pane, which the two `here` placements need.
			h.env.WorkspaceID, h.env.TabID, h.env.PaneID = "wS9", "tT9", "pP9"
			args := append([]string{"--title", "t", "--prompt", "look at the login redirect loop"}, tc.args...)
			if code := h.run(args...); code != ExitOK {
				t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitOK, h.stderr)
			}
			if h.runner.called("WorkspaceReportToken") {
				t.Errorf("calls = %v: a space was marked", h.runner.calls)
			}
		})
	}
}

// TestReap_ASpaceItCouldNotMarkDoesNotFailTheCreate: the session is made
// and prompted, the exit is 0, and stderr carries one "failed, continuing"
// line that ends in the command to run by hand.
func TestReap_ASpaceItCouldNotMarkDoesNotFailTheCreate(t *testing.T) {
	h := newHarness(t)
	h.runner.failAt, h.runner.failErr = "WorkspaceReportToken", errors.New("herdr said no")
	code := h.run("--title", "t", "--no-worktree", "--placement", "new-space", "--prompt", "look at the login redirect loop", "--reap")
	if code != ExitOK {
		t.Fatalf("exit = %d, want %d: a space left unmarked is not a failed create\nstderr: %s", code, ExitOK, h.stderr)
	}
	if !h.runner.called("AgentPrompt") {
		t.Errorf("calls = %v: the run stopped at the space it could not mark", h.runner.calls)
	}
	var caveats []string
	for _, line := range strings.Split(h.stderr.String(), "\n") {
		if strings.Contains(line, "failed, continuing") {
			caveats = append(caveats, line)
		}
	}
	if len(caveats) != 1 {
		t.Fatalf("stderr has %d caveat lines, want one:\n%s", len(caveats), h.stderr)
	}
	const fixCommand = "herdr workspace report-metadata wS1 --source herdr-draft --token pane_reaper_space=disposable"
	if !strings.Contains(caveats[0], fixCommand) || !strings.Contains(caveats[0], "herdr said no") {
		t.Errorf("caveat = %q, want it to give %q and herdr's reason", caveats[0], fixCommand)
	}
	if !strings.Contains(h.stdout.String(), "pP1") {
		t.Errorf("stdout = %q, want the created session reported as for any success", h.stdout)
	}
}
