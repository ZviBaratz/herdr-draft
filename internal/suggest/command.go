package suggest

import (
	"context"
	"path/filepath"
)

// commandSuggester is a suggester of the user's own: the program `[suggest] command`
// names, speaking the format docs/suggester.md describes. How it answers, and
// who pays, is its own business.
type commandSuggester struct {
	// argv is the program and its arguments, run with no shell.
	argv []string
	// stateDir is the plugin's state directory. The program runs there.
	stateDir string
}

var _ Suggester = commandSuggester{}

// Suggest runs the program, with the question on its stdin and the popup's
// environment. Exit 0 means answered.
func (c commandSuggester) Suggest(ctx context.Context, question Question) (Answer, error) {
	stdin, err := question.encode()
	if err != nil {
		return Answer{}, err
	}
	output, err := process{argv: c.argv, stateDir: c.stateDir, stdin: stdin}.run(ctx)
	if err != nil {
		return Answer{}, err
	}
	if output.exitCode != 0 {
		return Answer{}, &CallFailure{Reason: output.failure(filepath.Base(c.argv[0]))}
	}
	return DecodeAnswer(output.stdout)
}
