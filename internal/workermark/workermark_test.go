package workermark

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// stubMark writes an executable shell script that records its own argv one
// argument per line in <dir>/argv, runs body, and exits with whatever body
// leaves -- so a test asserts the exact invocation as well as the outcome.
func stubMark(t *testing.T, body string) (bin, argvFile string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("stub mark command is a POSIX shell script")
	}
	dir := t.TempDir()
	bin = filepath.Join(dir, "stub-mark")
	argvFile = filepath.Join(dir, "argv")
	script := "#!/bin/sh\n" +
		": > " + argvFile + "\n" +
		"for a in \"$@\"; do printf '%s\\n' \"$a\" >> " + argvFile + "; done\n" +
		body + "\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatalf("write stub: %v", err)
	}
	return bin, argvFile
}

func recordedArgv(t *testing.T, argvFile string) []string {
	t.Helper()
	b, err := os.ReadFile(argvFile)
	if err != nil {
		t.Fatalf("the stub never ran: %v", err)
	}
	return strings.Split(strings.TrimRight(string(b), "\n"), "\n")
}

// The invocation is the whole protocol, so it is pinned as one string: the
// configured command with its own arguments first, then the new session's
// pane, then --lead and the lead's. docs/configuration.md's `[worker]`
// states the same line, and a mark command is written against that.
func TestArgvIsTheDocumentedInvocation(t *testing.T) {
	got := strings.Join(Argv([]string{"python3", "/opt/role.py", "mark"}, "w2:p1", "w1:p1"), " ")
	if want := "python3 /opt/role.py mark w2:p1 --lead w1:p1"; got != want {
		t.Fatalf("Argv = %q, want %q", got, want)
	}
}

// Argv must not write into the configured slice: the same Config value is
// read again by the report, and an append that reused its backing array
// would put one session's pane ids into the next reader's command.
func TestArgvLeavesTheConfiguredCommandAlone(t *testing.T) {
	command := make([]string, 1, 8)
	command[0] = "mark"
	_ = Argv(command, "w2:p1", "w1:p1")
	if got := command[:cap(command)][1]; got != "" {
		t.Fatalf("Argv wrote %q into the configured command's spare capacity", got)
	}
}

func TestConfigured(t *testing.T) {
	for name, tc := range map[string]struct {
		command []string
		want    bool
	}{
		"a command":           {[]string{"mark"}, true},
		"no table at all":     {nil, false},
		"an empty list":       {[]string{}, false},
		"a blank first word":  {[]string{"  ", "mark"}, false},
		"a command with args": {[]string{"python3", "role.py", "mark"}, true},
	} {
		if got := Configured(tc.command); got != tc.want {
			t.Errorf("%s: Configured(%q) = %v, want %v", name, tc.command, got, tc.want)
		}
	}
}

func TestMarkRunsTheCommandWithBothPanes(t *testing.T) {
	bin, argvFile := stubMark(t, "exit 0")

	if err := (CLI{Command: []string{bin, "mark"}}).Mark(context.Background(), "w2:p1", "w1:p1"); err != nil {
		t.Fatalf("Mark = %v, want nil", err)
	}
	got := strings.Join(recordedArgv(t, argvFile), " ")
	if want := "mark w2:p1 --lead w1:p1"; got != want {
		t.Fatalf("the command was run with %q, want %q", got, want)
	}
}

// A refusal is the command's own words, on one line: it is quoted in
// create's report, where a second line would read as a second message.
func TestMarkReportsARefusalInTheCommandsWords(t *testing.T) {
	bin, _ := stubMark(t, "printf 'herdr has no Claude session id\\n  for w2:p1\\n' >&2\nexit 1")

	err := CLI{Command: []string{bin}}.Mark(context.Background(), "w2:p1", "w1:p1")
	if err == nil {
		t.Fatal("Mark = nil for a command that exited 1")
	}
	for _, want := range []string{"exit status 1", "herdr has no Claude session id for w2:p1"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Mark = %q, want it to contain %q", err, want)
		}
	}
	if strings.Contains(err.Error(), "\n") {
		t.Errorf("Mark = %q, want one line", err)
	}
}

func TestMarkReportsACommandThatCannotStart(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-such-command")

	err := CLI{Command: []string{missing}}.Mark(context.Background(), "w2:p1", "w1:p1")
	if err == nil || !strings.Contains(err.Error(), missing) {
		t.Fatalf("Mark = %v, want an error naming %s", err, missing)
	}
}

func TestMarkRefusesWithNoCommand(t *testing.T) {
	if err := (CLI{}).Mark(context.Background(), "w2:p1", "w1:p1"); err == nil {
		t.Fatal("Mark = nil with no command configured")
	}
}

// A command that never answers is given up on, and said to be exactly that:
// "no answer" is not "refused", and the caller reports the two differently.
func TestMarkGivesUpOnACommandThatHangs(t *testing.T) {
	bin, _ := stubMark(t, "exec sleep 30")
	restore := shortenTimeouts(50*time.Millisecond, 50*time.Millisecond)
	defer restore()

	started := time.Now()
	err := CLI{Command: []string{bin}}.Mark(context.Background(), "w2:p1", "w1:p1")
	if err == nil || !strings.Contains(err.Error(), "no answer within") {
		t.Fatalf("Mark = %v, want a no-answer error", err)
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("Mark took %s to give up on a 50ms budget", elapsed)
	}
}

// A command that exits 0 has recorded the mark, even when something it started
// still holds its stderr: Go reports that as exec.ErrWaitDelay, which is not
// nil and not an exit error. Read as a failure, a session that IS marked would
// be reported to its lead as not one.
func TestMarkTakesACleanExitWithAHeldPipeAsDone(t *testing.T) {
	bin, _ := stubMark(t, "( sleep 5 & )\nexit 0")
	restore := shortenTimeouts(10*time.Second, 50*time.Millisecond)
	defer restore()

	if err := (CLI{Command: []string{bin}}).Mark(context.Background(), "w2:p1", "w1:p1"); err != nil {
		t.Fatalf("Mark = %v for a command that exited 0, want nil", err)
	}
}

// A caller's cancel is not the command failing to answer, and must not be
// worded as one: "no answer within 20s" about a call that was cancelled after
// one second sends its reader looking for a slow command.
//
// Cancelled while the command runs, not before it starts: a context already
// done fails the start itself, and that error names the cancel whatever this
// package does with it.
func TestMarkReportsACancelAsACancel(t *testing.T) {
	bin, _ := stubMark(t, "exec sleep 30")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	time.AfterFunc(200*time.Millisecond, cancel)

	err := CLI{Command: []string{bin}}.Mark(ctx, "w2:p1", "w1:p1")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Mark = %v, want an error wrapping context.Canceled", err)
	}
	if strings.Contains(err.Error(), "no answer within") {
		t.Errorf("Mark = %q: a cancel was reported as a timeout", err)
	}
}

// The limit has to end the CALL, not only the command. A wrapper killed at the
// deadline leaves whatever it started running, and that child holds the stderr
// pipe: without the wait delay, Mark would sit until the child exited, and a
// daemon would hold `create` for good. The plain hang test cannot see this,
// because `exec sleep` leaves no child behind.
func TestMarkGivesUpWhenAChildOfTheCommandHoldsThePipe(t *testing.T) {
	bin, _ := stubMark(t, "sleep 10 &\nwait")
	restore := shortenTimeouts(50*time.Millisecond, 50*time.Millisecond)
	defer restore()

	started := time.Now()
	err := CLI{Command: []string{bin}}.Mark(context.Background(), "w2:p1", "w1:p1")
	if err == nil || !strings.Contains(err.Error(), "no answer within") {
		t.Fatalf("Mark = %v, want a no-answer error", err)
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("Mark took %s: it waited for the command's child, not for its own limit", elapsed)
	}
}

// shortenTimeouts swaps the two budgets for a test and returns the undo.
func shortenTimeouts(timeout, waitDelay time.Duration) func() {
	oldTimeout, oldWaitDelay := markTimeout, markWaitDelay
	markTimeout, markWaitDelay = timeout, waitDelay
	return func() { markTimeout, markWaitDelay = oldTimeout, oldWaitDelay }
}
