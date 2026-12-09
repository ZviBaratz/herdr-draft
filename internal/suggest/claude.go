package suggest

import (
	"bytes"
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/ZviBaratz/herdr-draft/internal/plan"
	"github.com/ZviBaratz/herdr-draft/internal/skill"
)

// claudeProgram is what the built-in suggester runs.
const claudeProgram = "claude"

// BuiltinModel and BuiltinEffort are what the built-in suggester asks with
// (suggest spec §3.1 has the measurements behind the choice). They are
// exported for the account picker, which is told what its account will run
// (§8.3).
const (
	BuiltinModel  = "sonnet"
	BuiltinEffort = "low"
)

// claudeConfigDirVariable names the directory Claude Code reads its login
// from.
const claudeConfigDirVariable = "CLAUDE_CONFIG_DIR"

// rulesTemplate is the system prompt but for the two values rules fills in.
//
//go:embed rules.md
var rulesTemplate string

// rules is the fixed text the model is given. Nothing of the user's is in it,
// because it is on the command line, where any process can read it.
var rules = strings.NewReplacer(
	"{{TITLE_LENGTH}}", strconv.Itoa(plan.TitleMaxRunes),
	"{{MODEL_GUIDANCE}}\n", skill.ModelGuidance(),
).Replace(rulesTemplate)

// claudeSuggester is the built-in suggester: one call to `claude` with no tools
// (suggest spec §8). It is unexported, like commandSuggester, so that New is
// the only way to one: New is what keeps a suggestion with account_dir set
// from being paid for by another login.
type claudeSuggester struct {
	// stateDir is the plugin's state directory. The call runs there.
	stateDir string
	// configDir is the account's directory, from the account picker. When it
	// is set, that login is the only one the call can use; "" runs the call
	// with the popup's whole environment.
	configDir string
	// environ is the popup's environment.
	environ []string
}

var _ Suggester = claudeSuggester{}

// Suggest asks the model.
func (c claudeSuggester) Suggest(ctx context.Context, question Question) (Answer, error) {
	call, err := c.process(question)
	if err != nil {
		return Answer{}, err
	}
	output, err := call.run(ctx)
	if err != nil {
		return Answer{}, err
	}
	return readClaudeOutput(output)
}

// process is the call for question. The flags are those of `claude --help` of
// claude 2.1.339; docs/manual-smoke.md has the check that they still exist.
//
// `--safe-mode` keeps the user's CLAUDE.md, skills, plugins and hooks out of
// it, and `--tools ""` leaves the model nothing to run. The question goes on
// stdin, so no private text is on a command line.
func (c claudeSuggester) process(question Question) (process, error) {
	stdin, err := question.encode()
	if err != nil {
		return process{}, err
	}
	call := process{
		argv: []string{
			claudeProgram, "-p",
			"--safe-mode",
			"--strict-mcp-config",
			"--tools", "",
			"--no-session-persistence",
			"--model", BuiltinModel,
			"--effort", BuiltinEffort,
			"--output-format", "json",
			"--system-prompt", rules,
		},
		stateDir: c.stateDir,
		stdin:    withoutMentions(stdin),
	}
	if c.configDir != "" {
		call.env = accountEnvironment(c.environ, c.configDir)
	}
	return call, nil
}

// withoutMentions is question with every `@` written as its JSON escape. It is
// the same object to the model, and holds no `@` for Claude Code to find:
// Claude Code replaces an `@/some/file` in a prompt with that file's contents,
// and that is no tool call, so `--tools ""` is not known to stop it. The
// prompt can hold an issue's text, and nobody may send the user's files by
// writing a path in an issue (suggest spec §6.1 and §13).
//
// An `@` is never part of JSON's own syntax, so each one is inside a string,
// where the escape is valid.
func withoutMentions(question []byte) []byte {
	escapedAt := fmt.Appendf(nil, `\u%04x`, '@')
	return bytes.ReplaceAll(question, []byte("@"), escapedAt)
}

// claudeResult is the part of `--output-format json` this package reads.
type claudeResult struct {
	Type    string `json:"type"`
	IsError bool   `json:"is_error"`
	// Result is the model's text, or the error's when IsError.
	Result string `json:"result"`
	// Errors holds the error's text for the kinds of error that have no
	// Result.
	Errors []string `json:"errors"`
}

// reason is what claude said went wrong, or "".
func (r claudeResult) reason() string {
	return cleanLine(cmp.Or(r.Result, strings.Join(r.Errors, "; ")))
}

// resultMessageType is the `type` of the message that carries the result.
const resultMessageType = "result"

// decodeClaudeResult reads claude's output: one object, or, when the user's
// settings make claude verbose, a list of messages with that object in it.
func decodeClaudeResult(stdout []byte) (claudeResult, error) {
	var messages []json.RawMessage
	if err := json.Unmarshal(stdout, &messages); err != nil {
		var result claudeResult
		err := json.Unmarshal(stdout, &result)
		return result, err
	}
	for _, message := range messages {
		// Another kind of message may give these keys another type, so one
		// that does not decode is only not the result.
		var result claudeResult
		if err := json.Unmarshal(message, &result); err == nil && result.Type == resultMessageType {
			return result, nil
		}
	}
	return claudeResult{}, ErrNotJSON
}

// readClaudeOutput is the answer in what claude printed. An error claude
// reports in its JSON, such as a spent limit, is the reason; otherwise a
// failure's reason is on stderr. Both are CallFailures; an answer that does
// not decode is not.
func readClaudeOutput(output processOutput) (Answer, error) {
	result, decodeErr := decodeClaudeResult(output.stdout)
	if reason := result.reason(); decodeErr == nil && result.IsError && reason != "" {
		return Answer{}, &CallFailure{Reason: errors.New(reason)}
	}
	if output.exitCode != 0 {
		return Answer{}, &CallFailure{Reason: output.failure(claudeProgram)}
	}
	if result.IsError {
		return Answer{}, &CallFailure{Reason: errors.New(claudeProgram + " reported an error without a reason")}
	}
	if decodeErr != nil {
		return Answer{}, ErrNotJSON
	}
	return DecodeAnswer([]byte(result.Result))
}

// accountVariables are the only variables a call for a chosen account
// inherits, by name and by prefix (suggest spec §8.3). It is a list of what to
// keep, because Claude Code prefers several variables to a subscription login
// and a list of what to remove would miss the next one it adds.
var (
	accountVariables = []string{
		"HOME", "PATH", "USER", "LOGNAME",
		"LANG", "LANGUAGE",
		"TMPDIR", "TMP", "TEMP",
		"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY",
		"http_proxy", "https_proxy", "all_proxy", "no_proxy",
		"SSL_CERT_FILE", "SSL_CERT_DIR", "NODE_EXTRA_CA_CERTS",
	}
	accountVariablePrefixes = []string{"LC_", "XDG_"}
)

// accountEnvironment is the environment of a call that configDir's account
// pays for, out of environ, the popup's own.
func accountEnvironment(environ []string, configDir string) []string {
	var kept []string
	for _, variable := range environ {
		name, _, _ := strings.Cut(variable, "=")
		hasKeptPrefix := slices.ContainsFunc(accountVariablePrefixes, func(prefix string) bool {
			return strings.HasPrefix(name, prefix)
		})
		if hasKeptPrefix || slices.Contains(accountVariables, name) {
			kept = append(kept, variable)
		}
	}
	return append(kept, claudeConfigDirVariable+"="+configDir)
}
