// reapspace.go is the other half of a reap session: the mark on its SPACE.
// reap.go asks the agent to mark its pane ready; pane-reaper then closes
// that pane, and with a space's last pane the space goes too. So the reaper
// closes a last pane only when the space itself says it was made for one
// session that will end: a linked worktree record, or the token written
// here (quantivly/dotfiles, pane-reaper's recheck.sh). A session without a
// worktree has no such record, so without the token its pane stays open.
package plan

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/ZviBaratz/herdr-draft/internal/herdrc"
)

// The token pane-reaper's gate reads on a space, under
// `.result.workspace.tokens` of `herdr workspace get`. The name and value
// are the reaper's contract, as ReapInstruction's command is: change them
// there first. TestReapSpaceToken_IsWhatPaneReaperReads holds the three.
const (
	reapSpaceTokenSource = "herdr-draft"
	reapSpaceTokenName   = "pane_reaper_space"
	reapSpaceTokenValue  = "disposable"
)

// spaceTokenWriteTimeout bounds the token write: it is best-effort and
// sits between a new space and the agent that is started in it, so a herdr
// that has stopped answering must not hold the create for it. A local
// write answers in milliseconds; five seconds also covers one forwarded to
// another machine. A var only so a test can shorten it.
var spaceTokenWriteTimeout = 5 * time.Second

// markReapSpace marks the space workspaceID, which this run has just made
// on machine on, as pane-reaper's to close. r is the runner Execute already
// scoped to that machine.
//
// It returns nil, or a caveat for the step that made the space: never a
// reason to fail the create, since the session exists either way and what
// is lost is only that its pane will not close by itself. The caveat says
// that, gives herdr's reason, and ends in the command that marks the space
// by hand, as untrackBase's does.
func markReapSpace(ctx context.Context, r herdrc.Runner, on Machine, workspaceID string) error {
	writeCtx, cancel := context.WithTimeout(ctx, spaceTokenWriteTimeout)
	defer cancel()
	err := r.WorkspaceReportToken(writeCtx, herdrc.WorkspaceTokenReq{
		WorkspaceID: workspaceID,
		Source:      reapSpaceTokenSource,
		Name:        reapSpaceTokenName,
		Value:       reapSpaceTokenValue,
	})
	if err == nil {
		return nil
	}

	reason := err.Error()
	// Both, when the bound ran out: the error of a killed call says only
	// that it was killed, and an error that arrived as the bound expired
	// is still the better reason.
	if errors.Is(writeCtx.Err(), context.DeadlineExceeded) {
		reason = fmt.Sprintf("herdr did not answer within %s: %s", spaceTokenWriteTimeout, reason)
	}
	// The step's own label already says which machine; the command has
	// to, since it is typed on this one.
	herdrCommand := "herdr"
	if on.Remote() {
		herdrCommand = "herdr --machine " + on.ID
	}
	token := reapSpaceTokenName + "=" + reapSpaceTokenValue
	return fmt.Errorf("space %s is not marked for pane-reaper, so its last pane will stay open when the agent finishes (%s); `%s workspace report-metadata %s --source %s --token %s` marks it",
		workspaceID, reason, herdrCommand, workspaceID, reapSpaceTokenSource, token)
}

// joinCaveats is both caveats of one step on one line, or whichever there
// is: `create` prints a step's caveat as a single stderr line.
func joinCaveats(first, second error) error {
	switch {
	case first == nil:
		return second
	case second == nil:
		return first
	}
	return fmt.Errorf("%w; and %w", first, second)
}
