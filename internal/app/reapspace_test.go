package app

import (
	"errors"
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ZviBaratz/herdr-draft/internal/form"
	"github.com/ZviBaratz/herdr-draft/internal/herdrc"
	"github.com/ZviBaratz/herdr-draft/internal/plan"
)

// spaceMarkCall is how submitFakeRunner records the token write.
const spaceMarkCall = "WorkspaceReportToken"

// reapSubmit is a settled form, ready for ⌃S, for a session in a new plain
// space whose prompt ends with the reap instruction when reap is set.
func reapSubmit(t *testing.T, runner *submitFakeRunner, reap bool) Model {
	t.Helper()
	runner.topo = herdrc.CreatedTopology{WorkspaceID: "ws-1", TabID: "tab-1", PaneID: "pane-1"}
	m := newSubmitTestModel(t, runner, testSetup{Ctx: herdrc.Context{WorkspaceCwd: "/repo"}})
	m = settle(t, m)
	m.title.SetTitle("Fix pagination", false)
	m.prompt.SetValue("look at the login redirect loop", false)
	m.prompt.SetMarkReady(reap)
	return m
}

// TestSubmit_TheToggleDecidesWhetherTheNewSpaceIsMarked: the popup and
// `create` run one plan, so the form's `keep · reap` toggle decides the
// space token exactly as --reap and --no-reap do.
func TestSubmit_TheToggleDecidesWhetherTheNewSpaceIsMarked(t *testing.T) {
	for _, reap := range []bool{true, false} {
		runner := &submitFakeRunner{}
		m := reapSubmit(t, runner, reap)
		next, cmd := m.Update(form.SubmitMsg{})
		m = next.(Model)
		_, _, done := drainSubmitProgress(t, m, cmd)

		if done.result.FailedIndex != -1 {
			t.Fatalf("reap=%v: FailedIndex = %d, want a success", reap, done.result.FailedIndex)
		}
		if marked := slices.Contains(runner.calls, spaceMarkCall); marked != reap {
			t.Errorf("reap=%v: space marked = %v; calls = %v", reap, marked, runner.calls)
		}
	}
}

// TestSubmit_ASpaceThatCouldNotBeMarkedIsAWarningToRead: the session was
// created, so the popup does not offer keep-or-clean -- and does not close
// either, because the pane will now stay open when its agent finishes and
// the line that says so ends in the command that fixes it (#230's hold).
func TestSubmit_ASpaceThatCouldNotBeMarkedIsAWarningToRead(t *testing.T) {
	runner := &submitFakeRunner{failAt: spaceMarkCall, failErr: errors.New("herdr said no")}
	m := reapSubmit(t, runner, true)
	next, cmd := m.Update(form.SubmitMsg{})
	m = next.(Model)
	m, _, done := drainSubmitProgress(t, m, cmd)

	if done.result.FailedIndex != -1 {
		t.Fatalf("FailedIndex = %d, want -1: %+v", done.result.FailedIndex, done.result)
	}
	if row := m.submitSteps[0]; row.State != plan.StepFailedNonFatal {
		t.Fatalf("space row = %+v, want StepFailedNonFatal", row)
	}

	m, _ = m.handleSubmitDone(done)
	next, cmd = m.Update(statePersistedMsg{})
	m = next.(Model)
	if cmd != nil {
		if _, quit := cmd().(tea.QuitMsg); quit {
			t.Fatal("the popup quit with a warning nobody has read")
		}
	}
	frame := ansi.Strip(m.submitView.ViewAt(80, 24))
	if !containsAll(frame, "pane_reaper_space=disposable", "herdr said no", "esc close") {
		t.Fatalf("held frame does not show the warning and the way out:\n%s", frame)
	}
}
