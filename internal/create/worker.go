// worker.go is `create --worker`: the new session reports to the pane that
// ran this command, its lead, and the user's own command records that.
//
// It is the one flag about the SESSION with no form control behind it and
// nothing in plan.Input (--json and --dry-run have none either, and are
// about the report). The reason is who can be a lead at all. A session made in
// the popup was asked for by a person, and a person is who every session
// reports to unless something says otherwise. Only a command an AGENT runs
// can mean "send its questions to me, not to them" -- so the form has
// nothing to offer, and equivalence_test.go, which compares the two front
// ends' plan.Inputs, is not what this could break. It runs after the plan
// instead, as --on-failure does, on a session that already exists.
package create

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/ZviBaratz/herdr-draft/internal/config"
	"github.com/ZviBaratz/herdr-draft/internal/plan"
	"github.com/ZviBaratz/herdr-draft/internal/workermark"
)

// workerOutcome is what --worker came to, for the report. Nil on a report
// means the flag was not given, or the create failed and nothing was
// attempted.
type workerOutcome struct {
	// leadPaneID is the pane the command ran in.
	leadPaneID string
	// attempted is false for a dry run, which names the lead and marks
	// nothing. err is the mark's own failure, nil when it was recorded.
	attempted bool
	err       error
}

// marked reports whether the session is recorded as a worker: attempted,
// and nothing went wrong.
func (w *workerOutcome) marked() bool { return w != nil && w.attempted && w.err == nil }

// workerMarker is the command a mark runs through: the one Deps carries, or
// the one config.toml's `[worker] mark_cmd` names, or nil for neither --
// accountPicker's shape, for accountPicker's reason.
func workerMarker(cfg config.Config, deps Deps) workermark.Source {
	if deps.WorkerMark != nil {
		return deps.WorkerMark
	}
	if workermark.Configured(cfg.Worker.MarkCmd) {
		return workermark.CLI{Command: cfg.Worker.MarkCmd}
	}
	return nil
}

// refuseUnmarkableWorker refuses a --worker that could not be honoured,
// while refusing is still free. The alternative is a session that comes up
// unmarked after its caller asked for a worker: the caller stops relaying
// its questions, nothing tells the user it has any, and that is the one
// outcome this flag exists to prevent.
//
// The configuration is what is asked about, not whether a marker happens to
// be in hand: a test's fake in Deps is not a command the user configured.
func refuseUnmarkableWorker(req request, resolved resolution) error {
	if !req.worker {
		return nil
	}
	switch {
	case resolved.machine.Remote():
		// Its pane ids are that machine's and its lead is a pane on this
		// one, so there is no pair of ids to hand one command.
		return errors.New("--worker does not apply to a session on another machine: its pane is on that machine and its lead is a pane on this one")
	case strings.TrimSpace(resolved.env.PaneID) == "":
		return errors.New("--worker marks the session as reporting to the pane this command runs in, and HERDR_PANE_ID is not set: run it inside a herdr pane")
	case !workermark.Configured(resolved.tiers.cfg.Worker.MarkCmd):
		if resolved.env.ConfigDir == "" {
			// No config.toml was loaded at all (usablePluginEnv, which has
			// already said why on stderr). Blaming a missing key would send
			// the caller to drop the flag when the remedy is the exports.
			return errors.New("--worker needs [worker] mark_cmd, and config.toml was not read: export HERDR_PLUGIN_ID, HERDR_PLUGIN_CONFIG_DIR and HERDR_PLUGIN_STATE_DIR in the same command, and run it again")
		}
		return errors.New("--worker needs a command to record the mark with, and config.toml has no [worker] mark_cmd (docs/configuration.md, [worker])")
	}
	return nil
}

// markWorker records the session a successful create made as a worker of
// the pane the command ran in, and says how that went on stderr.
//
// A mark that fails does not fail the create. The session exists and its
// prompt has been sent, so every code but 0 would be a lie about that, and
// would have a caller clean up a working session. What it must not do is
// pass quietly: the caller believes it has a worker, so the line names the
// pane, the lead and the reason, and --json carries all three.
//
// It runs inside the window run()'s comment says main's signal handshake
// cannot cover, and lengthens it by up to the mark's own limit: a SIGINT or
// SIGTERM during the mark ends the process before the report is written,
// with the session made and the mark in either state.
func markWorker(ctx context.Context, resolved resolution, deps Deps, result plan.ExecResult) *workerOutcome {
	out := &workerOutcome{leadPaneID: resolved.env.PaneID, attempted: true}
	pane := ""
	if a := result.AgentAt; a != nil {
		pane = a.PaneID
	}
	switch marker := workerMarker(resolved.tiers.cfg, deps); {
	case pane == "":
		// Not reachable through plan.Execute, which reports the agent's
		// pane whenever every op ran. Said rather than assumed.
		out.err = errors.New("the create reported no pane for the agent")
	case marker == nil:
		out.err = errors.New("no [worker] mark_cmd is configured")
	default:
		out.err = marker.Mark(ctx, pane, out.leadPaneID)
	}
	writeWorkerLine(deps.stderr(), pane, out)
	return out
}

// writeWorkerLine is the mark's one line on stderr, after the plan's own
// progress lines and in neither's numbering: it is not a step of the plan.
func writeWorkerLine(stderr io.Writer, pane string, out *workerOutcome) {
	if out.err == nil {
		fmt.Fprintf(stderr, "herdr-draft create: marked pane %s as a worker of %s\n", pane, out.leadPaneID)
		return
	}
	fmt.Fprintf(stderr,
		"herdr-draft create: the session was created, and pane %s is not marked as a worker of %s: %v -- until it is marked, its questions are the user's to answer, not its lead's\n",
		pane, out.leadPaneID, out.err)
}
