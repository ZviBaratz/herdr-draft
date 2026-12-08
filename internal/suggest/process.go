package suggest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// pipeGrace is how long a suggester's output may stay open after the program
// itself has ended. Without it a child the program left behind would hold the
// call open past its limit: exec.CommandContext kills only the process it
// started. internal/picker's pickerWaitDelay is the same setting with the
// measurement behind it; this one is shorter because it comes on top of a
// limit a person is waiting out.
const pipeGrace = 500 * time.Millisecond

// processLimit is the part of Limit one program may spend, which is all of
// it. A var, not a const, only so a test can shorten it.
var processLimit = Limit

// process is one program to run: everything about the call that a test wants
// to pin, decided before anything runs.
type process struct {
	argv []string
	// env is the whole environment, or nil for the popup's own.
	env []string
	// stateDir is the plugin's state directory, where it runs. openWorkDir
	// says what happens when there is none.
	stateDir string
	// stdin carries the question, and with it every private text.
	stdin []byte
}

// processOutput is what a program that ran to its end left behind.
type processOutput struct {
	exitCode       int
	stdout, stderr []byte
}

// run runs p within processLimit. An error means there is no output to read: the
// program could not be started, ran out of time, or was stopped by the
// caller. A program that failed by itself is no error here, because the built-in
// suggester says why on stdout.
func (p process) run(ctx context.Context) (processOutput, error) {
	workDir, closeWorkDir, err := openWorkDir(p.stateDir)
	if err != nil {
		return processOutput{}, err
	}
	defer closeWorkDir()
	ctx, cancel := context.WithTimeout(ctx, processLimit)
	defer cancel()

	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, p.argv[0], p.argv[1:]...)
	cmd.Env = p.env
	cmd.Dir = workDir
	cmd.Stdin = bytes.NewReader(p.stdin)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.WaitDelay = pipeGrace
	runErr := cmd.Run()

	exitCode, err := readRunError(filepath.Base(p.argv[0]), runErr, ctx.Err())
	if err != nil {
		return processOutput{}, err
	}
	return processOutput{exitCode: exitCode, stdout: stdout.Bytes(), stderr: stderr.Bytes()}, nil
}

// readRunError turns what exec.Cmd.Run returned, and the state of its
// context, into an exit code or the reason there is none. It is pure, so the
// order of its cases can be tested without timing a real process.
//
// An answer in hand beats a context that is done, so success is read first.
// exec.ErrWaitDelay is a success: it is returned only for a program that
// exited 0 while something it started still held its output. After that the
// context is read before the exit code, because a program the context killed
// reports an ordinary exit error. internal/picker's classifyRun has the same
// order and the long form of the argument.
func readRunError(program string, runErr, ctxErr error) (exitCode int, err error) {
	var exitErr *exec.ExitError
	switch {
	case runErr == nil, errors.Is(runErr, exec.ErrWaitDelay):
		return 0, nil
	case ctxErr != nil:
		return 0, contextFailure(ctxErr)
	case errors.As(runErr, &exitErr):
		return exitErr.ExitCode(), nil
	case errors.Is(runErr, exec.ErrNotFound):
		return 0, fmt.Errorf("%s is not on PATH", program)
	default:
		return 0, fmt.Errorf("could not run %s: %w", program, runErr)
	}
}

// failure is the reason a program that ended with exitCode gave: the first
// line it wrote to stderr, or the code when it wrote none.
func (o processOutput) failure(program string) error {
	for line := range strings.Lines(string(o.stderr)) {
		if reason := cleanLine(line); reason != "" {
			return errors.New(reason)
		}
	}
	return fmt.Errorf("%s exited %d", program, o.exitCode)
}

// errNoWorkDir is a machine with neither a state directory nor a usable
// temporary one.
var errNoWorkDir = errors.New("there is no directory to run the suggester in")

// openWorkDir is where a suggester runs, and the call that cleans up after
// it: the plugin's state directory, or a fresh directory inside the system's
// temporary one where there is none. Never the directory the popup was
// started in, which is usually a project.
//
// The stand-in is a directory of its own, and not the temporary directory
// itself, because other users of the machine can write there, and a program
// may trust what it finds where it runs.
func openWorkDir(stateDir string) (dir string, closeDir func(), err error) {
	if filepath.IsAbs(stateDir) && isDirectory(stateDir) {
		return stateDir, func() {}, nil
	}
	if !filepath.IsAbs(os.TempDir()) {
		return "", nil, errNoWorkDir // a relative $TMPDIR is under the popup's own directory
	}
	dir, err = os.MkdirTemp("", "herdr-draft-suggest-")
	if err != nil {
		return "", nil, errNoWorkDir
	}
	return dir, func() { _ = os.RemoveAll(dir) }, nil
}
