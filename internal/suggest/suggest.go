// Package suggest turns a prompt and a list of the user's projects into
// checked values for the form: the project, the title, the worktree toggle,
// the model, the effort, and whether to plan first (suggest spec §1).
//
// It has four parts, and the order a caller meets them in is the order of a
// suggestion:
//
//   - LoadMap and ListProjects gather what the question is about: the user's
//     map (`projects.md`) and the projects to choose among (§5).
//   - NewQuestion builds the one object that leaves the machine (§6.1).
//   - New gives the Suggester that answers it: the built-in one, which runs
//     `claude`, or the program `[suggest] command` names (§6, §8).
//   - CheckProject and CheckValues are the only way an answer becomes a
//     value (§7). Both are pure.
//
// The model is assumed to be hostile, because a prompt can hold an issue's
// text and a project's description can quote a README (§13). So the safety is
// in the types as much as in the checks: neither Answer nor Values has a
// field for an account, a machine, an agent, a branch, a base or a placement,
// and the only thing an Answer can say about the permission mode is PlanFirst.
//
// The popup calls it through internal/app's suggestask.go, from ⌃G (#418).
package suggest

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Limit is how long one whole suggestion may take, from the key to the rows
// changing (suggest spec §6.3). The caller's context carries it across the
// account pick, the model and the check of the suggested project; a Suggester
// applies it again to its own call, so a caller that forgets is still bounded.
const Limit = 10 * time.Second

// The reasons a suggestion can fail that this package words itself. Each
// reads after "no suggestion: " (suggest spec §9.7).
var (
	// ErrNoAnswer is a spent Limit, whoever spent it.
	ErrNoAnswer = fmt.Errorf("no answer in %d seconds", int(Limit.Seconds()))
	// ErrNotJSON is an answer that is not one JSON object.
	ErrNotJSON = errors.New("the answer was not JSON")
	// ErrUnlistedProject is an answer naming a project the question did not
	// offer. The whole suggestion fails on it (suggest spec §7.1).
	ErrUnlistedProject = errors.New("it named a project that is not on your list")
)

// CallFailure is a call the program itself reported as failed: claude's own
// error result, or a non-zero exit. It is the one kind of failure that can be
// the paying account's, such as a spent limit, so with account_dir the caller
// picks another account for the next call (suggest spec §8.3). A program that
// could not be started, an answer that is not JSON, and a call that ran out
// of time or was stopped are not CallFailures: the account paid, or was
// never asked to.
type CallFailure struct{ Reason error }

func (e *CallFailure) Error() string { return e.Reason.Error() }

func (e *CallFailure) Unwrap() error { return e.Reason }

// contextFailure is the reason a call ended by its context failed: ErrNoAnswer
// for a spent limit, and the stop itself otherwise.
func contextFailure(ctxErr error) error {
	if errors.Is(ctxErr, context.DeadlineExceeded) {
		return ErrNoAnswer
	}
	return fmt.Errorf("stopped: %w", ctxErr)
}

// Suggester answers one question. Every error it returns is a reason, on one
// line and safe to draw, that reads after "no suggestion: ".
type Suggester interface {
	Suggest(ctx context.Context, question Question) (Answer, error)
}
