package plan

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ZviBaratz/herdr-draft/internal/herdrc"
)

// reapPrompt is a prompt that can carry the reap instruction (ReapApplies).
const reapPrompt = "fix the login redirect loop"

// markCallPrefix is how mockRunner records the token write.
const markCallPrefix = "WorkspaceReportToken("

// reapInput is a session whose prompt ends with the reap instruction, in a
// new plain space: the one pane-reaper could not close before the token
// (a `--no-worktree` space has no linked worktree record to go by).
func reapInput() Input {
	in := validInput()
	in.Prompt = reapPrompt
	in.MarkReady = true
	return in
}

// newSpaceRunner answers every create with a space that was not open
// before, and a screen the prompt guard lets a prompt through.
func newSpaceRunner() *mockRunner {
	return &mockRunner{
		workspacesBeforeCreate: []herdrc.WorkspaceInfo{{WorkspaceID: "w1"}},
		topo:                   herdrc.CreatedTopology{WorkspaceID: "w9", TabID: "w9:t1", PaneID: "w9:p1", CheckoutPath: "/tmp/wt"},
	}
}

// executeBuilt builds in's plan and runs it, returning every progress
// report of the first op, which is the space op in every plan here.
func executeBuilt(t *testing.T, in Input, m *mockRunner) (ExecResult, []Progress) {
	t.Helper()
	ops, err := Build(in)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	var spaceSteps []Progress
	result := Execute(context.Background(), m, ops, ExecOpts{}, func(p Progress) {
		if p.Index == 0 {
			spaceSteps = append(spaceSteps, p)
		}
	})
	return result, spaceSteps
}

// withSpaceTokenWriteTimeout shortens the token write's bound for one test.
func withSpaceTokenWriteTimeout(t *testing.T, d time.Duration) {
	t.Helper()
	saved := spaceTokenWriteTimeout
	spaceTokenWriteTimeout = d
	t.Cleanup(func() { spaceTokenWriteTimeout = saved })
}

// TestSpaceTokenWriteTimeout_IsFiveSeconds pins the token write's bound.
// The write sits between a new space and the agent started in it, so the
// bound is what a herdr that never answers costs every create; a bound
// raised to hours went unnoticed by every other row (review of PR 444,
// mutant R2).
func TestSpaceTokenWriteTimeout_IsFiveSeconds(t *testing.T) {
	if spaceTokenWriteTimeout != 5*time.Second {
		t.Errorf("spaceTokenWriteTimeout = %v, want 5s", spaceTokenWriteTimeout)
	}
}

// TestReapSpaceToken_IsWhatPaneReaperReads pins the contract with
// pane-reaper's gate (quantivly/dotfiles, pane-reaper's recheck.sh): it
// closes a space's last pane only when `workspace get` shows
// tokens.pane_reaper_space == "disposable". The literals are repeated here,
// as TestReapInstruction_IsHspawnsSentence repeats the sentence, so an edit
// to a constant has to change this test too.
func TestReapSpaceToken_IsWhatPaneReaperReads(t *testing.T) {
	m := newSpaceRunner()
	executeBuilt(t, reapInput(), m)

	const want = "WorkspaceReportToken(w9,herdr-draft,pane_reaper_space=disposable)"
	if !containsCall(m.calls, want) {
		t.Fatalf("calls = %v, want %s", m.calls, want)
	}
}

// TestExecute_MarksANewPlainSpaceForAReapSession: the space `workspace
// create` just made is marked, by the id herdr answered with, after the
// create and before the agent is started in it.
func TestExecute_MarksANewPlainSpaceForAReapSession(t *testing.T) {
	m := newSpaceRunner()
	result, _ := executeBuilt(t, reapInput(), m)

	if result.FailedIndex != -1 {
		t.Fatalf("FailedIndex = %d, want -1", result.FailedIndex)
	}
	created, marked, started := callIndex(m.calls, "WorkspaceCreate("), callIndex(m.calls, markCallPrefix), callIndex(m.calls, "AgentStart(")
	if created < 0 || marked < created || started < marked {
		t.Fatalf("calls = %v, want WorkspaceCreate, then the mark, then AgentStart", m.calls)
	}
	if n := countCallsWithPrefix(m.calls, markCallPrefix); n != 1 {
		t.Errorf("the space was marked %d times, want once: %v", n, m.calls)
	}
}

// TestExecute_MarksANewWorktreeSpaceForAReapSession: a worktree session's
// own new space is marked too. pane-reaper would close it on its linked
// record alone; the token is what still says so if herdr renames that field.
func TestExecute_MarksANewWorktreeSpaceForAReapSession(t *testing.T) {
	in := reapInput()
	in.UseWorktree = true
	m := newSpaceRunner()
	result, _ := executeBuilt(t, in, m)

	if result.FailedIndex != -1 || result.SpaceReused {
		t.Fatalf("result = %+v, want a new space and no failure", result)
	}
	created, marked := callIndex(m.calls, "WorktreeCreate("), callIndex(m.calls, markCallPrefix)
	if created < 0 || marked < created {
		t.Fatalf("calls = %v, want WorktreeCreate and then the mark", m.calls)
	}
	if !containsCall(m.calls, "WorkspaceReportToken(w9,herdr-draft,pane_reaper_space=disposable)") {
		t.Errorf("calls = %v, want w9 marked", m.calls)
	}
}

// TestExecute_NeverMarksASpaceItDidNotMake is the other half of the rule:
// the token says "this space was made for one session that will end", which
// is false of a space somebody already had, of the space a tab is opened in
// and of the space a pane is split in -- and of any space whose session was
// not asked to mark itself (`--no-reap`), or cannot be (no prompt, or a
// slash command, neither of which carries the instruction).
func TestExecute_NeverMarksASpaceItDidNotMake(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*Input, *mockRunner)
	}{
		{"the toggle is off (--no-reap)", func(in *Input, _ *mockRunner) { in.MarkReady = false }},
		{"a worktree with the toggle off", func(in *Input, _ *mockRunner) {
			in.UseWorktree = true
			in.MarkReady = false
		}},
		{"there is no prompt to carry the instruction", func(in *Input, _ *mockRunner) { in.Prompt = "" }},
		{"the prompt is a slash command", func(in *Input, _ *mockRunner) { in.Prompt = "/loop 5m check CI" }},
		{"a tab in the invoking space", func(in *Input, _ *mockRunner) { in.Placement = PlacementTabHere }},
		{"a tab in a named space", func(in *Input, _ *mockRunner) {
			in.Placement = PlacementTabIn
			in.Space = Space{WorkspaceID: "w4"}
		}},
		{"a split of the invoking pane", func(in *Input, _ *mockRunner) { in.Placement = PlacementSplitHere }},
		{"a worktree whose space herdr reused", func(in *Input, m *mockRunner) {
			in.UseWorktree = true
			m.workspacesBeforeCreate = []herdrc.WorkspaceInfo{{WorkspaceID: "w9", Label: "somebody-else"}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in, m := reapInput(), newSpaceRunner()
			tc.change(&in, m)
			result, _ := executeBuilt(t, in, m)

			if result.FailedIndex != -1 {
				t.Fatalf("FailedIndex = %d, want -1: the plan must run for its calls to mean anything", result.FailedIndex)
			}
			if n := countCallsWithPrefix(m.calls, markCallPrefix); n != 0 {
				t.Errorf("calls = %v: a space this run did not make for a reap session was marked", m.calls)
			}
		})
	}
}

// TestExecute_ASpaceThatWasNotMadeIsNotMarked: a create herdr refused left
// nothing to mark, and a worktree create that answered with another branch
// fails its step with the space still to be kept or cleaned -- not a
// session that will end by itself.
func TestExecute_ASpaceThatWasNotMadeIsNotMarked(t *testing.T) {
	t.Run("workspace create failed", func(t *testing.T) {
		m := newSpaceRunner()
		m.failAt, m.failCount, m.failErr = "WorkspaceCreate", 1, errors.New("herdr said no")
		result, _ := executeBuilt(t, reapInput(), m)
		if result.FailedIndex != 0 {
			t.Fatalf("FailedIndex = %d, want 0", result.FailedIndex)
		}
		if n := countCallsWithPrefix(m.calls, markCallPrefix); n != 0 {
			t.Errorf("calls = %v: a space that was never made was marked", m.calls)
		}
	})
	t.Run("worktree create answered with another branch", func(t *testing.T) {
		in := reapInput()
		in.UseWorktree = true
		m := newSpaceRunner()
		m.topo.Branch = "somebody/elses-branch"
		result, _ := executeBuilt(t, in, m)
		if result.FailedIndex != 0 {
			t.Fatalf("FailedIndex = %d, want 0: the step fails on the wrong branch", result.FailedIndex)
		}
		if n := countCallsWithPrefix(m.calls, markCallPrefix); n != 0 {
			t.Errorf("calls = %v: a space whose step failed was marked", m.calls)
		}
	})
}

// TestExecute_ASpaceItCouldNotMarkIsACaveatNotAFailure: the session exists
// and the agent is next, so a refused write stops nothing. The step says
// what the consequence is -- the pane stays open -- and ends in the command
// that marks the space by hand, in the state every caller reads as "done,
// with something to read" and never as "the plan stopped here".
func TestExecute_ASpaceItCouldNotMarkIsACaveatNotAFailure(t *testing.T) {
	m := newSpaceRunner()
	m.failAt, m.failCount, m.failErr = "WorkspaceReportToken", 1, errors.New("herdr workspace report-metadata: workspace_not_found: workspace w9 not found")
	result, steps := executeBuilt(t, reapInput(), m)

	if result.FailedIndex != -1 {
		t.Fatalf("FailedIndex = %d, want -1: a space left unmarked must not fail the create", result.FailedIndex)
	}
	if result.Created == nil || result.Created.WorkspaceID != "w9" || agentPaneID(result) != "w9:p1" {
		t.Errorf("result = %+v, want the space and the agent's pane recorded as for any successful step", result)
	}
	last := steps[len(steps)-1]
	if last.State != StepFailedNonFatal || last.Err == nil {
		t.Fatalf("space step's last progress = %+v, want StepFailedNonFatal with the reason", last)
	}
	for _, want := range []string{
		"stay open",
		"herdr workspace report-metadata w9 --source herdr-draft --token pane_reaper_space=disposable",
		"workspace w9 not found",
	} {
		if !strings.Contains(last.Err.Error(), want) {
			t.Errorf("error = %q, want it to say %q", last.Err, want)
		}
	}
	if strings.Contains(last.Err.Error(), "\n") {
		t.Errorf("error = %q spans lines; create prints a caveat as one line", last.Err)
	}
	if !callsInclude(m.calls, "AgentStart(") || !callsInclude(m.calls, "AgentPrompt(") {
		t.Errorf("calls = %v: the plan stopped after the space step", m.calls)
	}
}

// TestExecute_AMarkHerdrNeverAnswersIsTheSameCaveat: a herdr that takes the
// request and does not reply cannot hold a create for a token. The write is
// bounded, and running out the bound reads as the caveat, not as a hang and
// not as a failure.
func TestExecute_AMarkHerdrNeverAnswersIsTheSameCaveat(t *testing.T) {
	withSpaceTokenWriteTimeout(t, 20*time.Millisecond)
	m := newSpaceRunner()
	m.blockingReportToken = true

	type outcome struct {
		result ExecResult
		steps  []Progress
	}
	finished := make(chan outcome, 1)
	go func() {
		result, steps := executeBuilt(t, reapInput(), m)
		finished <- outcome{result, steps}
	}()
	var got outcome
	select {
	case got = <-finished:
	case <-time.After(10 * time.Second):
		t.Fatal("Execute is still waiting on a token write herdr never answered")
	}

	if got.result.FailedIndex != -1 {
		t.Fatalf("FailedIndex = %d, want -1", got.result.FailedIndex)
	}
	last := got.steps[len(got.steps)-1]
	if last.State != StepFailedNonFatal || last.Err == nil {
		t.Fatalf("space step's last progress = %+v, want StepFailedNonFatal", last)
	}
	if !strings.Contains(last.Err.Error(), "did not answer") {
		t.Errorf("error = %q, want it to say herdr did not answer", last.Err)
	}
	if !callsInclude(m.calls, "AgentStart(") {
		t.Errorf("calls = %v: the plan stopped after the space step", m.calls)
	}
}

// TestExecute_AWorktreeSpaceItCouldNotMarkIsNoCaveat: a worktree session's
// space is a linked worktree's, and pane-reaper closes a linked space's
// last pane on that record alone, so a mark that fails there loses nothing.
// A caveat saying its last pane "will stay open" was false, held the
// popup's screen for esc, and at 80x12 pushed the branch's own command off
// it (review of PR 444, finding 1). The branch's caveat (#221) is said as
// before, alone.
func TestExecute_AWorktreeSpaceItCouldNotMarkIsNoCaveat(t *testing.T) {
	t.Run("and the branch was untracked", func(t *testing.T) {
		in := reapInput()
		in.UseWorktree = true
		m := newSpaceRunner()
		m.failAt, m.failCount, m.failErr = "WorkspaceReportToken", 1, errors.New("herdr said no")
		result, steps := executeBuilt(t, in, m)

		if result.FailedIndex != -1 {
			t.Fatalf("FailedIndex = %d, want -1", result.FailedIndex)
		}
		if !callsInclude(m.calls, markCallPrefix) {
			t.Fatalf("calls = %v, want the mark tried", m.calls)
		}
		if last := steps[len(steps)-1]; last.State != StepDone || last.Err != nil {
			t.Errorf("worktree step's last progress = %+v, want StepDone with no caveat", last)
		}
	})
	t.Run("and the branch still tracks its base", func(t *testing.T) {
		repo := upstreamClone(t)
		path := filepath.Join(t.TempDir(), "wt")
		m := unsetBlockedRunner(t, repo, path)
		m.failAt, m.failCount, m.failErr = "WorkspaceReportToken", 1, errors.New("herdr said no")
		in := worktreeInput(repo, "zvi/session")
		in.BaseRef = "origin/develop"
		in.Prompt, in.MarkReady = reapPrompt, true
		result, steps := executeBuilt(t, in, m)

		if result.FailedIndex != -1 {
			t.Fatalf("FailedIndex = %d, want -1", result.FailedIndex)
		}
		last := steps[len(steps)-1]
		if last.State != StepFailedNonFatal || last.Err == nil {
			t.Fatalf("worktree step's last progress = %+v, want StepFailedNonFatal", last)
		}
		if !strings.Contains(last.Err.Error(), "git branch --unset-upstream zvi/session") {
			t.Errorf("error = %q, want the branch's command", last.Err)
		}
		if strings.Contains(last.Err.Error(), "report-metadata") {
			t.Errorf("error = %q names the mark: a linked space loses nothing without it", last.Err)
		}
	})
}

// TestExecute_MarksASpaceOnAnotherMachineThere: the space is on dev's
// server, so the mark goes through the runner Execute scoped to it -- an
// unscoped write would name a space of this server's, or none -- and a
// failed one gives the command as it is typed from here. (The machine's
// name is in the step's own label, so the caveat does not repeat it.)
func TestExecute_MarksASpaceOnAnotherMachineThere(t *testing.T) {
	in := remoteInput()
	in.Prompt, in.MarkReady = reapPrompt, true

	// Each mark must be recorded by the runner On(af09) returned
	// (machineScopedRunner), and none by the runner Execute was handed.
	const scopedMark = "On(af09).WorkspaceReportToken(w9,herdr-draft,pane_reaper_space=disposable)"
	t.Run("a plain space, through the scoped runner", func(t *testing.T) {
		m := newSpaceRunner()
		executeBuilt(t, in, m)
		if !containsCall(m.calls, scopedMark) || callsInclude(m.calls, markCallPrefix) {
			t.Fatalf("calls = %v, want %s and no unscoped mark", m.calls, scopedMark)
		}
	})
	t.Run("a failed mark's command is routed to the machine", func(t *testing.T) {
		m := newSpaceRunner()
		m.failAt, m.failCount, m.failErr = "WorkspaceReportToken", 1, errors.New("herdr said no")
		_, steps := executeBuilt(t, in, m)
		last := steps[len(steps)-1]
		if last.State != StepFailedNonFatal || last.Err == nil {
			t.Fatalf("space step's last progress = %+v, want StepFailedNonFatal", last)
		}
		if want := "`herdr --machine af09 workspace report-metadata w9 "; !strings.Contains(last.Err.Error(), want) {
			t.Errorf("error = %q, want it to give %q", last.Err, want)
		}
	})
}

// TestExecute_MarksAWorktreeSpaceOnAnotherMachineThere is the worktree twin
// of the row above: the worktree step marks its space through the scoped
// runner too. Without it, skipping the worktree step's mark on another
// machine passed every row (review of PR 444, finding 2, mutant R6). The
// setup is TestExecuteFetchesOnTheRemoteBeforeCutting's.
func TestExecute_MarksAWorktreeSpaceOnAnotherMachineThere(t *testing.T) {
	_, remote := remoteClone(t)
	fakeSSH(t, "")
	path := filepath.Join(t.TempDir(), "wt")
	m := &mockRunner{
		topo:             createdTopo(path, "zvi/new"),
		onWorktreeCreate: trackingWorktreeAdd(t, remote, path, "origin/main"),
	}
	in := remoteInput()
	in.UseWorktree = true
	in.Branch = "zvi/new"
	in.Machine.Dir = remote
	in.Prompt, in.MarkReady = reapPrompt, true

	result, failed := executeRemote(t, in, m)

	if result.FailedIndex != -1 {
		t.Fatalf("FailedIndex = %d: %v", result.FailedIndex, failed)
	}
	const scopedMark = "On(af09).WorkspaceReportToken(ws-1,herdr-draft,pane_reaper_space=disposable)"
	if !containsCall(m.calls, scopedMark) || callsInclude(m.calls, markCallPrefix) {
		t.Fatalf("calls = %v, want %s and no unscoped mark", m.calls, scopedMark)
	}
}
