// Package workermark runs the user's worker-mark command: the thing
// `create --worker` asks for and herdr has no way to hold.
//
// A session an agent spawns and reads itself reports to that agent, its
// lead, and not to the person at the keyboard. herdr has no such relation
// between two panes, so recording it is left to whatever the user runs for
// the purpose -- a ledger their status line reads, a token on the pane, a
// line in a file. This package speaks one documented invocation to that
// command (docs/configuration.md, `[worker]`) and knows nothing about what
// it does with it, the way internal/picker speaks the account-picker protocol without
// depending on any one picker.
//
// It imports nothing else from this module.
package workermark

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// leadFlag introduces the lead's pane id, after the new session's own. A
// flag rather than a second positional so that a command with one argument
// of its own to place -- `mark <pane>` -- reads the same with or without it.
const leadFlag = "--lead"

// Source records that the session in pane reports to the session in lead.
// Both are herdr pane ids on this machine. nil means recorded.
type Source interface {
	Mark(ctx context.Context, pane, lead string) error
}

// Configured reports whether command names something to run: a list whose
// first element is not blank. `[worker] mark_cmd = []` and a file with no
// [worker] table are the same answer, and `create --worker` refuses both.
func Configured(command []string) bool {
	return len(command) > 0 && strings.TrimSpace(command[0]) != ""
}

// Argv is the documented invocation: the configured command and its own
// arguments, then the new session's pane id, then --lead and its lead's.
//
// It copies, so the configured slice is never appended into: the same
// Config value is read again after this call.
func Argv(command []string, pane, lead string) []string {
	argv := make([]string, 0, len(command)+3)
	argv = append(argv, command...)
	return append(argv, pane, leadFlag, lead)
}

// CLI is the production Source: the configured argv, run with no shell and
// with this process's own environment, so the command reaches the same
// herdr server this one does.
type CLI struct{ Command []string }

// markTimeout bounds one mark. The command usually asks herdr one question
// and writes one small file, and it may wait a few seconds of its own for
// herdr to learn the new agent's session id; twenty seconds is past both
// and short of making a caller wonder whether the create hung. A var for
// the one test that sits through it.
var markTimeout = 20 * time.Second

// markWaitDelay is how long Wait may go on waiting for the command's pipes
// once it has been killed, for internal/picker's pickerWaitDelay's reason:
// exec.CommandContext kills the process it started, and a child of that
// process holding the stderr pipe open would otherwise hold Wait open with
// it, past the deadline that was supposed to end the call.
var markWaitDelay = 2 * time.Second

// maxNoteRunes caps how much of the command's stderr an error quotes. The
// error becomes one line of create's report; a traceback does not belong
// in it, and its first lines are the ones that say what went wrong.
const maxNoteRunes = 300

// Mark runs the command once and reports anything but a clean exit. It
// never retries: the command decides what is worth waiting for, since only
// it knows what it is waiting on.
func (c CLI) Mark(ctx context.Context, pane, lead string) error {
	if !Configured(c.Command) {
		return errors.New("worker mark: no command configured")
	}
	name := c.Command[0]
	ctx, cancel := context.WithTimeout(ctx, markTimeout)
	defer cancel()

	argv := Argv(c.Command, pane, lead)
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.WaitDelay = markWaitDelay
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	runErr := cmd.Run()
	note := stderrNote(stderr.String())

	var exitErr *exec.ExitError
	switch {
	case runErr == nil:
		return nil
	case ctx.Err() != nil:
		// The deadline, or the caller's own cancel: either way the command
		// did not answer, which is a different statement from a refusal.
		return fmt.Errorf("worker mark %s: no answer within %s%s", name, markTimeout, note)
	case errors.As(runErr, &exitErr):
		return fmt.Errorf("worker mark %s: exit status %d%s", name, exitErr.ExitCode(), note)
	default:
		// Could not start: not on PATH, not executable.
		return fmt.Errorf("worker mark %s: %w%s", name, runErr, note)
	}
}

// stderrNote is the command's own stderr as the tail of an error message:
// flattened to one line and cut to maxNoteRunes, or "" when it said nothing.
func stderrNote(stderr string) string {
	note := strings.Join(strings.Fields(stderr), " ")
	if note == "" {
		return ""
	}
	if runes := []rune(note); len(runes) > maxNoteRunes {
		note = string(runes[:maxNoteRunes]) + "…"
	}
	return ": " + note
}
