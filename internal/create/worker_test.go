package create

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ZviBaratz/herdr-draft/internal/config"
	"github.com/ZviBaratz/herdr-draft/internal/herdrc"
	"github.com/ZviBaratz/herdr-draft/internal/plan"
	"github.com/ZviBaratz/herdr-draft/internal/workermark"
)

// `--worker` says the new session reports to the pane that ran the command,
// and has the user's own command record it. These tests hold it to three
// things: the mark names the right two panes, a request that cannot be
// marked is refused before anything is created, and a mark that fails
// leaves a session that is reported as what it is -- created, and unmarked.

// workerConfig is a config.toml with a mark command. The tests never run
// it: every one hands in a fakeMarker, so what matters is that it is there.
const workerConfig = "[worker]\nmark_cmd = [\"mark-worker\", \"mark\"]\n"

// leadPane is the pane the command runs in: the session's lead.
const leadPane = "wL:pL"

// fakeMarker stands in for workermark.CLI: it records every mark it was
// asked for and answers what the test set, so no subprocess runs.
type fakeMarker struct {
	err   error
	marks []string
}

func (m *fakeMarker) Mark(_ context.Context, pane, lead string) error {
	m.marks = append(m.marks, pane+" under "+lead)
	return m.err
}

// workerHarness is a harness whose command runs in leadPane, with a mark
// command configured and a fake standing in for it.
func workerHarness(t *testing.T) (*harness, *fakeMarker) {
	t.Helper()
	h := newHarness(t)
	writeConfig(t, h.env.ConfigDir, workerConfig)
	h.env.WorkspaceID, h.env.TabID, h.env.PaneID = "wL", "wL:tL", leadPane
	m := &fakeMarker{}
	h.deps.WorkerMark = m
	return h, m
}

func TestWorker_MarksTheNewSessionUnderTheCallingPane(t *testing.T) {
	h, m := workerHarness(t)

	if code := h.run("--title", "lane 94", "--no-worktree", "--worker", "--json"); code != ExitOK {
		t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitOK, h.stderr)
	}
	out := decodeReport(t, h.stdout.String())
	if out.PaneID == "" {
		t.Fatalf("the report names no pane:\n%s", h.stdout)
	}
	// The pane is the AGENT's, which is the one a mark command asks herdr
	// about; the lead is the pane the command ran in, not the focused one.
	if want := []string{out.PaneID + " under " + leadPane}; strings.Join(m.marks, "; ") != strings.Join(want, "; ") {
		t.Fatalf("marks = %q, want %q", m.marks, want)
	}
	w := out.Worker
	if w == nil || w.LeadPaneID != leadPane || w.Marked == nil || !*w.Marked || w.MarkError != "" {
		t.Fatalf("worker = %+v, want lead %s, marked, no error\n%s", w, leadPane, h.stdout)
	}
}

// The session exists and its prompt is sent by the time the mark runs, so a
// mark that fails cannot fail the create: exit 0, with the truth in the
// report and on stderr. An exit code of its own would have every caller
// treat a working session as a failure to clean up.
func TestWorker_AFailedMarkIsReportedAndTheSessionStands(t *testing.T) {
	h, m := workerHarness(t)
	m.err = errors.New("worker mark mark-worker: exit status 1: herdr has no Claude session id for pP1")

	if code := h.run("--title", "lane 94", "--no-worktree", "--worker", "--json"); code != ExitOK {
		t.Fatalf("exit = %d, want %d: the session was created\nstderr: %s", code, ExitOK, h.stderr)
	}
	out := decodeReport(t, h.stdout.String())
	if !out.OK || out.PaneID == "" {
		t.Fatalf("the report does not say a session was created:\n%s", h.stdout)
	}
	w := out.Worker
	if w == nil || w.Marked == nil || *w.Marked {
		t.Fatalf("worker = %+v, want marked false", w)
	}
	if !strings.Contains(w.MarkError, "herdr has no Claude session id for pP1") {
		t.Errorf("mark_error = %q, want the command's own words", w.MarkError)
	}
	// And on stderr, for a caller that did not ask for --json: the pane, the
	// lead, and that the session is NOT a worker.
	stderr := h.stderr.String()
	for _, want := range []string{"not marked as a worker", out.PaneID, leadPane, "herdr has no Claude session id"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr does not contain %q:\n%s", want, stderr)
		}
	}
}

// Each refusal is exit 2 with nothing created and no mark attempted: a
// session that came up unmarked after its caller asked for a worker is the
// failure this flag exists to prevent, so it is refused while that is free.
func TestWorker_RefusesARequestItCannotMark(t *testing.T) {
	for name, tc := range map[string]struct {
		prepare func(h *harness)
		args    []string
		want    string
	}{
		"no mark command configured": {
			prepare: func(h *harness) { writeConfig(t, h.env.ConfigDir, "branch_prefix = \"zvi/\"\n") },
			want:    "[worker] mark_cmd",
		},
		"an empty mark command": {
			prepare: func(h *harness) { writeConfig(t, h.env.ConfigDir, "[worker]\nmark_cmd = []\n") },
			want:    "[worker] mark_cmd",
		},
		"not run inside a pane": {
			prepare: func(h *harness) { h.env.PaneID = "" },
			want:    "HERDR_PANE_ID",
		},
		// A different fault with a different remedy: the user may well have
		// a mark_cmd, and it is the exports that are missing. The create is
		// refused for them before --worker is looked at.
		"config.toml was never read": {
			prepare: func(h *harness) { h.env.ConfigDir = "" },
			want:    "HERDR_PLUGIN_CONFIG_DIR is not set",
		},
	} {
		t.Run(name, func(t *testing.T) {
			h, m := workerHarness(t)
			tc.prepare(h)

			code := h.run(append([]string{"--title", "lane 94", "--no-worktree", "--worker"}, tc.args...)...)
			if code != ExitUsage {
				t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitUsage, h.stderr)
			}
			if !strings.Contains(h.stderr.String(), tc.want) {
				t.Errorf("stderr = %q, want it to name %q", h.stderr, tc.want)
			}
			if h.createdAnything() || len(m.marks) != 0 {
				t.Errorf("a refused request still acted: calls %v, marks %v", h.runner.calls, m.marks)
			}
		})
	}
}

// A session on another machine has that machine's pane ids, and its lead is
// a pane on this one: there is no pair of ids a mark command could be given.
func TestWorker_RefusedOnAnotherMachine(t *testing.T) {
	h, _ := machineHarness(t)
	writeConfig(t, h.env.ConfigDir, "[machine.paths]\n\"/home/u/quantivly\" = \"dev\"\n"+workerConfig)
	h.env.WorkspaceID, h.env.TabID, h.env.PaneID = "wL", "wL:tL", leadPane
	m := &fakeMarker{}
	h.deps.WorkerMark = m

	if code := h.run("--title", "lane 94", "--worker"); code != ExitUsage {
		t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitUsage, h.stderr)
	}
	if !strings.Contains(h.stderr.String(), "another machine") {
		t.Errorf("stderr = %q, want it to say why", h.stderr)
	}
	if h.createdAnything() || len(m.marks) != 0 {
		t.Errorf("a refused request still acted: calls %v, marks %v", h.runner.calls, m.marks)
	}
}

// A dry run says who the lead would be and marks nothing: the mark writes
// the user's ledger, and a dry run writes nothing anywhere.
func TestWorker_DryRunNamesTheLeadAndMarksNothing(t *testing.T) {
	h, m := workerHarness(t)

	if code := h.run("--title", "lane 94", "--no-worktree", "--worker", "--dry-run", "--json"); code != ExitOK {
		t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitOK, h.stderr)
	}
	if len(m.marks) != 0 {
		t.Fatalf("a dry run marked: %v", m.marks)
	}
	w := decodeReport(t, h.stdout.String()).Worker
	if w == nil || w.LeadPaneID != leadPane {
		t.Fatalf("worker = %+v, want the lead %s", w, leadPane)
	}
	// Absent, not false: false is what a mark that FAILED says.
	if w.Marked != nil {
		t.Errorf("a dry run reported marked = %v; nothing was attempted", *w.Marked)
	}
}

// A dry run refuses what the real run refuses, which is the whole of what a
// caller dry-runs for.
func TestWorker_DryRunRefusesWithoutAMarkCommand(t *testing.T) {
	h, _ := workerHarness(t)
	writeConfig(t, h.env.ConfigDir, "branch_prefix = \"zvi/\"\n")

	if code := h.run("--title", "lane 94", "--no-worktree", "--worker", "--dry-run"); code != ExitUsage {
		t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitUsage, h.stderr)
	}
	if !strings.Contains(h.stderr.String(), "[worker] mark_cmd") {
		t.Errorf("stderr = %q, want it to name [worker] mark_cmd", h.stderr)
	}
}

// A create that failed made no session worth marking: whatever half-exists
// is --on-failure's, and a ledger entry for it would outlive it.
func TestWorker_AFailedCreateMarksNothing(t *testing.T) {
	h, m := workerHarness(t)
	h.runner.failAt = "AgentStart"

	if code := h.run("--title", "lane 94", "--no-worktree", "--worker", "--json"); code != ExitFailed {
		t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitFailed, h.stderr)
	}
	if len(m.marks) != 0 {
		t.Errorf("a failed create marked: %v", m.marks)
	}
	if w := decodeReport(t, h.stdout.String()).Worker; w != nil {
		t.Errorf("worker = %+v on a failed create, want it absent", w)
	}
}

// Without the flag nothing about a session says worker, however the
// configuration and the environment look: marking is asked for, never
// inferred, because a session wrongly marked is one whose questions the
// user stops seeing.
func TestWorker_NothingIsMarkedWithoutTheFlag(t *testing.T) {
	h, m := workerHarness(t)

	if code := h.run("--title", "lane 94", "--no-worktree", "--json"); code != ExitOK {
		t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitOK, h.stderr)
	}
	if len(m.marks) != 0 {
		t.Errorf("marks = %v without --worker", m.marks)
	}
	if w := decodeReport(t, h.stdout.String()).Worker; w != nil {
		t.Errorf("worker = %+v without --worker, want it absent", w)
	}
}

// The human line says whose worker the session is, and only when it is one.
func TestWorker_HumanLineNamesTheLeadOnlyWhenMarked(t *testing.T) {
	const part = "worker_of=" + leadPane

	h, _ := workerHarness(t)
	if code := h.run("--title", "lane 94", "--no-worktree", "--worker"); code != ExitOK {
		t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitOK, h.stderr)
	}
	if !strings.Contains(h.stdout.String(), part) {
		t.Errorf("stdout = %q, want %s", h.stdout, part)
	}

	h, m := workerHarness(t)
	m.err = errors.New("worker mark mark-worker: exit status 1")
	if code := h.run("--title", "lane 94", "--no-worktree", "--worker"); code != ExitOK {
		t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitOK, h.stderr)
	}
	if strings.Contains(h.stdout.String(), "worker_of=") {
		t.Errorf("stdout = %q names a lead for a session that was not marked", h.stdout)
	}

	h, _ = workerHarness(t)
	if code := h.run("--title", "lane 94", "--no-worktree", "--worker", "--dry-run"); code != ExitOK {
		t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitOK, h.stderr)
	}
	if !strings.Contains(h.stdout.String(), part) {
		t.Errorf("a dry run's line = %q, want %s", h.stdout, part)
	}
}

// The pane handed to the mark command is the AGENT's. When herdr answers a
// worktree create with a workspace that was already open, the agent gets a tab
// of its own there, and the space's pane belongs to another session (#99): a
// mark on that one would hide a session that never asked to be a worker. The
// test above cannot tell the two apart, because without a reuse they are one
// pane.
func TestMarkWorker_MarksTheAgentsPaneNotTheSpaces(t *testing.T) {
	h, m := workerHarness(t)
	resolved := resolution{env: h.env}
	resolved.tiers.cfg = config.Config{Worker: config.WorkerConfig{MarkCmd: []string{"mark-worker"}}}
	result := plan.ExecResult{
		FailedIndex: -1,
		Created:     &herdrc.CreatedTopology{WorkspaceID: "wS", TabID: "wS:t1", PaneID: "wS:pSPACE"},
		AgentAt:     &herdrc.CreatedTopology{WorkspaceID: "wS", TabID: "wS:t2", PaneID: "wS:pAGENT"},
	}

	out := markWorker(context.Background(), resolved, h.deps, result)
	if want := "wS:pAGENT under " + leadPane; len(m.marks) != 1 || m.marks[0] != want {
		t.Fatalf("marks = %q, want [%q]", m.marks, want)
	}
	if !out.marked() {
		t.Fatalf("outcome = %+v, want marked", out)
	}
}

// A create that reported no pane for its agent has nothing to mark. Not
// reachable through plan.Execute, which names the agent's pane whenever
// every op ran -- which is why it is asked of markWorker directly: an empty
// pane id handed on would have the user's command mark whatever herdr
// resolves "" to.
func TestMarkWorker_MarksNothingWithoutAPane(t *testing.T) {
	h, m := workerHarness(t)
	resolved := resolution{env: h.env}
	resolved.tiers.cfg = config.Config{Worker: config.WorkerConfig{MarkCmd: []string{"mark-worker"}}}

	out := markWorker(context.Background(), resolved, h.deps, plan.ExecResult{FailedIndex: -1})
	if len(m.marks) != 0 {
		t.Fatalf("marks = %v for a create that named no pane", m.marks)
	}
	if out.marked() || out.err == nil || !strings.Contains(out.err.Error(), "no pane") {
		t.Fatalf("outcome = %+v, want an error saying there was no pane", out)
	}
}

// With no marker handed in, the one production builds runs the configured
// command -- the seam every other test here replaces.
func TestWorkerMarker_IsTheConfiguredCommand(t *testing.T) {
	cfg := config.Config{Worker: config.WorkerConfig{MarkCmd: []string{"mark-worker", "mark"}}}

	got, ok := workerMarker(cfg, Deps{}).(workermark.CLI)
	if !ok || strings.Join(got.Command, " ") != "mark-worker mark" {
		t.Fatalf("workerMarker = %#v, want the configured command", got)
	}
	if m := workerMarker(config.Config{}, Deps{}); m != nil {
		t.Fatalf("workerMarker = %#v with no command configured, want nil", m)
	}
	fake := &fakeMarker{}
	if m := workerMarker(cfg, Deps{WorkerMark: fake}); m != workermark.Source(fake) {
		t.Fatalf("workerMarker = %#v, want the one Deps carries", m)
	}
}
