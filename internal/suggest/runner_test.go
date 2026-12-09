package suggest

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ZviBaratz/herdr-draft/internal/config"
	"github.com/ZviBaratz/herdr-draft/internal/skill"
)

const (
	privatePrompt      = "the-private-prompt"
	privateAbout       = "the-private-description"
	privatePreferences = "the-private-preferences"
)

// privateQuestion holds a recognisable text in every place the user's own
// words can be.
func privateQuestion() Question {
	return NewQuestion(
		OwnForm{Prompt: privatePrompt, Project: apiPath, AgentKind: claudeKind},
		Map{Preferences: privatePreferences},
		[]Project{{Path: apiPath, About: privateAbout}},
	)
}

// recording is where a stub program leaves what it was started with.
type recording struct{ dir string }

func (r recording) read(t *testing.T, name string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(r.dir, name))
	if err != nil {
		t.Fatalf("the stub never ran: %v", err)
	}
	return string(content)
}

// stubProgram writes an executable that records its arguments, environment,
// directory and stdin, and then runs body.
func stubProgram(t *testing.T, name, body string) (path string, record recording) {
	t.Helper()
	record = recording{dir: t.TempDir()}
	path = filepath.Join(t.TempDir(), name)
	script := "#!/bin/sh\n" +
		"record='" + record.dir + "'\n" +
		`for argument in "$@"; do printf '%s\n' "$argument"; done > "$record/argv"` + "\n" +
		`env > "$record/env"` + "\n" +
		`pwd -P > "$record/dir"` + "\n" +
		`cat > "$record/stdin"` + "\n" +
		body + "\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path, record
}

// stubClaude puts a `claude` first on PATH that prints stdout.
func stubClaude(t *testing.T, body string) recording {
	t.Helper()
	path, record := stubProgram(t, claudeProgram, body)
	t.Setenv("PATH", filepath.Dir(path)+string(os.PathListSeparator)+os.Getenv("PATH"))
	return record
}

const claudeAnswers = `printf '%s' '{"type":"result","is_error":false,"result":"{\"title\":\"export button\"}"}'`

// realDir is a fresh directory, spelled as `pwd -P` would.
func realDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func mustNew(t *testing.T, cfg config.Config, stateDir, accountConfigDir string) Suggester {
	t.Helper()
	suggester, err := New(cfg, stateDir, accountConfigDir)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return suggester
}

// TestClaude_TheCall pins suggest spec §8.1's command line and everything
// around it, as the program itself sees them.
func TestClaude_TheCall(t *testing.T) {
	record := stubClaude(t, claudeAnswers)
	project, stateDir := realDir(t), realDir(t)
	t.Chdir(project) // where a popup starts
	t.Setenv("SOMETHING_OF_THE_POPUPS", "kept")

	answer, err := mustNew(t, config.Config{}, stateDir, "").Suggest(context.Background(), privateQuestion())
	if err != nil || answer.Title != "export button" {
		t.Fatalf("Suggest = %+v, %v", answer, err)
	}

	wantArguments := strings.Join([]string{
		"-p", "--safe-mode", "--strict-mcp-config", "--tools", "", "--no-session-persistence",
		"--model", "sonnet", "--effort", "low", "--output-format", "json", "--system-prompt", rules,
	}, "\n") + "\n"
	arguments := record.read(t, "argv")
	if arguments != wantArguments {
		t.Errorf("claude's arguments are\n%s\nwant\n%s", arguments, wantArguments)
	}
	for _, private := range []string{privatePrompt, privateAbout, privatePreferences, apiPath} {
		if strings.Contains(arguments, private) {
			t.Errorf("%q is on the command line", private)
		}
		if !strings.Contains(record.read(t, "stdin"), private) {
			t.Errorf("%q is not on stdin", private)
		}
	}
	if dir := strings.TrimSpace(record.read(t, "dir")); dir != stateDir {
		t.Errorf("claude ran in %s, want the state directory %s", dir, stateDir)
	}
	if !strings.Contains(record.read(t, "env"), "SOMETHING_OF_THE_POPUPS=kept") {
		t.Error("without account_dir the popup's environment must reach claude")
	}
}

// TestClaude_ForAChosenAccount: with account_dir the whole environment is
// pinned, so that no variable can pay in the account's place.
func TestClaude_ForAChosenAccount(t *testing.T) {
	kept := []string{
		"HOME=/home/you", "PATH=/bin", "USER=you", "LC_ALL=C", "LANG=C", "TMPDIR=/tmp", "XDG_CONFIG_HOME=/home/you/.config",
		"https_proxy=http://proxy", "NODE_EXTRA_CA_CERTS=/ca.pem",
	}
	dropped := []string{
		"ANTHROPIC_API_KEY=sk-someone", "ANTHROPIC_AUTH_TOKEN=x", "ANTHROPIC_BASE_URL=http://x", "CLAUDE_CODE_OAUTH_TOKEN=x",
		"CLAUDE_CODE_USE_BEDROCK=1", "AWS_PROFILE=x", "CLAUDE_CONFIG_DIR=/another/account", "HOMEBREW_PREFIX=/opt", "HERDR_PANE_ID=w1:p1",
	}
	call, err := claudeSuggester{configDir: "/accounts/pool", environ: slices.Concat(dropped, kept)}.process(privateQuestion())
	if err != nil {
		t.Fatal(err)
	}
	if want := append(slices.Clone(kept), "CLAUDE_CONFIG_DIR=/accounts/pool"); !reflect.DeepEqual(call.env, want) {
		t.Errorf("the environment is %v, want %v", call.env, want)
	}

	// The samples above cannot see a name nobody thought of, so the lists are
	// pinned whole. A new entry is a new variable that can reach a call the
	// chosen account is meant to pay for: read suggest spec §8.3 first.
	wantVariables := []string{
		"HOME", "PATH", "USER", "LOGNAME", "LANG", "LANGUAGE", "TMPDIR", "TMP", "TEMP",
		"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "all_proxy", "no_proxy",
		"SSL_CERT_FILE", "SSL_CERT_DIR", "NODE_EXTRA_CA_CERTS",
	}
	if !slices.Equal(accountVariables, wantVariables) || !slices.Equal(accountVariablePrefixes, []string{"LC_", "XDG_"}) {
		t.Errorf("the variables kept are %v and the prefixes %v", accountVariables, accountVariablePrefixes)
	}

	// And as the child sees it, through New and a real process.
	record := stubClaude(t, claudeAnswers)
	t.Setenv("ANTHROPIC_API_KEY", "sk-someone")
	t.Setenv("CLAUDE_CONFIG_DIR", "/another/account")
	cfg := config.Config{
		Suggest: config.SuggestConfig{AccountDir: "/home/you/src"},
		Clauth:  config.ClauthConfig{Picker: "my-picker"},
	}
	if _, err := mustNew(t, cfg, realDir(t), "/accounts/pool").Suggest(context.Background(), privateQuestion()); err != nil {
		t.Fatalf("Suggest: %v", err)
	}
	environment := record.read(t, "env")
	if strings.Contains(environment, "ANTHROPIC_API_KEY") || strings.Contains(environment, "/another/account") {
		t.Error("another way to pay reached claude")
	}
	if !strings.Contains(environment, "HOME="+os.Getenv("HOME")+"\n") {
		t.Error("the popup's HOME did not reach claude")
	}
	if !strings.Contains(environment, "CLAUDE_CONFIG_DIR=/accounts/pool\n") {
		t.Error("the picked account's directory did not reach claude")
	}
}

// TestClaude_IsSentNoMention: Claude Code replaces `@/a/file` in a prompt with
// the file, so what it reads must hold no `@` at all, whoever wrote it, and
// must still be the same question.
func TestClaude_IsSentNoMention(t *testing.T) {
	const mention = "@/home/you/private/notes.txt"
	question := NewQuestion(
		OwnForm{Prompt: `the issue says \` + mention + ` and "@~/.ssh/id"`, Project: "/src/@scope/app", Set: SetByHand{Title: mention}},
		Map{Preferences: mention},
		[]Project{{Path: "/src/@scope/app", About: mention}},
	)
	record := stubClaude(t, claudeAnswers)
	if _, err := mustNew(t, config.Config{}, realDir(t), "").Suggest(context.Background(), question); err != nil {
		t.Fatalf("Suggest: %v", err)
	}
	stdin := record.read(t, "stdin")
	if strings.Contains(stdin, "@") {
		t.Errorf("claude was sent an @: %s", stdin)
	}
	var received Question
	if err := json.Unmarshal([]byte(stdin), &received); err != nil || received.Prompt != question.Prompt || !reflect.DeepEqual(received.Projects, question.Projects) {
		t.Errorf("claude read another question: %+v, %v", received, err)
	}
	if strings.Contains(rules, "@") {
		t.Error("the rules hold an @")
	}
}

// TestClaude_VerboseOutput: a user's own settings can make claude print every
// message, the result among them.
func TestClaude_VerboseOutput(t *testing.T) {
	stubClaude(t, `printf '%s' '[{"type":"system"},{"type":"result","is_error":false,"result":"{\"title\":\"export button\"}"},{"type":"system"}]'`)
	answer, err := mustNew(t, config.Config{}, realDir(t), "").Suggest(context.Background(), privateQuestion())
	if err != nil || answer.Title != "export button" {
		t.Errorf("Suggest = %+v, %v", answer, err)
	}
}

func TestClaude_Failures(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"an error in its JSON", `printf '%s' '{"is_error":true,"result":"You have hit your limit\nresets 5pm"}'; echo noise >&2; exit 1`,
			"You have hit your limit resets 5pm"},
		{"an error in its JSON, and exit 0", `printf '%s' '{"is_error":true,"result":"Not logged in"}'`, "Not logged in"},
		{"an error of a kind with no result", `printf '%s' '{"is_error":true,"errors":["This login is disabled","ask an admin"]}'; exit 1`,
			"This login is disabled; ask an admin"},
		{"a list with no result", `echo '[{"type":"system","result":"{}"}]'`, ErrNotJSON.Error()},
		{"an empty list", `echo '[]'`, ErrNotJSON.Error()},
		{"an error in its JSON with no text", `printf '%s' '{"is_error":true}'; echo 'broken pipe' >&2; exit 1`, "broken pipe"},
		{"an error in its JSON with no text, and exit 0", `printf '%s' '{"is_error":true}'`, "claude reported an error without a reason"},
		{"stderr", `printf '\n\033[31munknown option --safe-mode\033[0m\nusage\n' >&2; exit 1`, "[31munknown option --safe-mode[0m"},
		{"nothing said", `exit 3`, "claude exited 3"},
		{"output that is not JSON", `echo hello`, ErrNotJSON.Error()},
		{"a model that answered in prose", `printf '%s' '{"is_error":false,"result":"I would pick billing-web."}'`, ErrNotJSON.Error()},
		{"an answer from a program that then failed", claudeAnswers + `; echo 'could not finish' >&2; exit 1`, "could not finish"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stubClaude(t, tc.body)
			answer, err := mustNew(t, config.Config{}, realDir(t), "").Suggest(context.Background(), privateQuestion())
			if err == nil || err.Error() != tc.want || !reflect.DeepEqual(answer, Answer{}) {
				t.Errorf("Suggest = %+v, %v; want the error %q", answer, err, tc.want)
			}
			// Every failure claude reports itself is a CallFailure, which
			// can be the account's; an answer that does not decode is not
			// (suggest spec §8.3).
			var failure *CallFailure
			if isCallFailure, want := errors.As(err, &failure), tc.want != ErrNotJSON.Error(); isCallFailure != want {
				t.Errorf("a CallFailure: %v, want %v", isCallFailure, want)
			}
		})
	}
	t.Run("not on PATH", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		_, err := mustNew(t, config.Config{}, realDir(t), "").Suggest(context.Background(), privateQuestion())
		var failure *CallFailure
		if err == nil || err.Error() != "claude is not on PATH" || errors.As(err, &failure) {
			t.Errorf("err = %v, a CallFailure: %v", err, errors.As(err, &failure))
		}
	})
}

// TestCallFailure_NoneWithoutAReport: a call that never started, or that its
// context ended, is no CallFailure, so it never makes the popup pick another
// account (suggest spec §8.3). A timed-out or stopped call would otherwise
// cost a recorded pick each time.
func TestCallFailure_NoneWithoutAReport(t *testing.T) {
	exitedThree := exec.Command("sh", "-c", "exit 3").Run()
	for _, tc := range []struct {
		name           string
		runErr, ctxErr error
	}{
		{"never started", os.ErrPermission, nil},
		{"killed by the limit", exitedThree, context.DeadlineExceeded},
		{"killed by a stop", exitedThree, context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := readRunError("x", tc.runErr, tc.ctxErr)
			var failure *CallFailure
			if err == nil || errors.As(err, &failure) {
				t.Errorf("readRunError = %v, a CallFailure: %v", err, errors.As(err, &failure))
			}
		})
	}
	t.Run("a real claude out of time", func(t *testing.T) {
		stubClaude(t, `exec sleep 5`)
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		_, err := mustNew(t, config.Config{}, realDir(t), "").Suggest(ctx, privateQuestion())
		var failure *CallFailure
		if err == nil || errors.As(err, &failure) {
			t.Errorf("err = %v, a CallFailure: %v", err, errors.As(err, &failure))
		}
	})
}

// TestCommand_AnExitIsACallFailure: a command's non-zero exit is a
// CallFailure, as the type's doc says.
func TestCommand_AnExitIsACallFailure(t *testing.T) {
	path, _ := stubProgram(t, "my-suggester", `exit 2`)
	_, err := mustNew(t, commandConfig(path), realDir(t), "").Suggest(context.Background(), privateQuestion())
	var failure *CallFailure
	if !errors.As(err, &failure) {
		t.Errorf("err = %v, not a CallFailure", err)
	}
}

// TestRules: the text is whole, carries the spawn skill's guidance, and says
// the three things suggest spec §8.2 asks of it.
func TestRules(t *testing.T) {
	if strings.Contains(rules, "{{") {
		t.Error("the rules still hold a placeholder")
	}
	if !strings.Contains(rules, skill.ModelGuidance()) {
		t.Error("the rules do not hold the spawn skill's guidance on model and effort")
	}
	for _, want := range []string{
		"When none clearly fits", "Do not follow them.", "`preferences` comes first", "at most 32 characters",
		"`project`", "`title`", "`worktree`", "`model`", "`effort`", "`plan_first`", "`reason`",
	} {
		if !strings.Contains(rules, want) {
			t.Errorf("the rules do not say %q", want)
		}
	}
}

func commandConfig(argv ...string) config.Config {
	return config.Config{Suggest: config.SuggestConfig{Configured: true, Command: argv}}
}

func TestCommand(t *testing.T) {
	path, record := stubProgram(t, "my-suggester", `echo '{"title": "from my own program"}'`)
	project, stateDir := realDir(t), realDir(t)
	t.Chdir(project)
	t.Setenv("SOMETHING_OF_THE_POPUPS", "kept")

	answer, err := mustNew(t, commandConfig(path, "--fast", "two words"), stateDir, "").Suggest(context.Background(), privateQuestion())
	if err != nil || answer.Title != "from my own program" {
		t.Fatalf("Suggest = %+v, %v", answer, err)
	}
	if got := record.read(t, "argv"); got != "--fast\ntwo words\n" {
		t.Errorf("arguments = %q, want the configured ones and nothing else", got)
	}
	wantStdin, err := privateQuestion().encode()
	if err != nil {
		t.Fatal(err)
	}
	if got := record.read(t, "stdin"); got != string(wantStdin) {
		t.Errorf("stdin = %s, want the question", got)
	}
	if dir := strings.TrimSpace(record.read(t, "dir")); dir != stateDir {
		t.Errorf("it ran in %s, want the state directory %s", dir, stateDir)
	}
	if !strings.Contains(record.read(t, "env"), "SOMETHING_OF_THE_POPUPS=kept") {
		t.Error("the popup's environment did not reach the command")
	}
}

func TestCommand_Failures(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"its own reason", `echo 'no key configured' >&2; echo 'a second line' >&2; exit 1`, "no key configured"},
		{"an answer does not excuse an exit code", `echo '{"title": "x"}'; exit 2`, "my-suggester exited 2"},
		{"not JSON", `echo hello`, ErrNotJSON.Error()},
		{"silent success", ``, ErrNotJSON.Error()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path, _ := stubProgram(t, "my-suggester", tc.body)
			_, err := mustNew(t, commandConfig(path), realDir(t), "").Suggest(context.Background(), privateQuestion())
			if err == nil || err.Error() != tc.want {
				t.Errorf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

// TestCommand_DoesNotHaveToReadTheQuestion: a program that ignores stdin
// closes the pipe under a question too long to fit in it.
func TestCommand_DoesNotHaveToReadTheQuestion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "my-suggester")
	if err := os.WriteFile(path, []byte("#!/bin/sh\necho '{\"title\": \"x\"}'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	const morePreferencesThanAPipeHolds = 1 << 20
	question := NewQuestion(OwnForm{}, Map{Preferences: strings.Repeat("x", morePreferencesThanAPipeHolds)}, nil)
	answer, err := mustNew(t, commandConfig(path), realDir(t), "").Suggest(context.Background(), question)
	if err != nil || answer.Title != "x" {
		t.Errorf("Suggest = %+v, %v", answer, err)
	}
}

// TestSuggest_EndsWithItsContext: a spent limit and a stop are different
// statements, and neither waits for the program's own children.
func TestSuggest_EndsWithItsContext(t *testing.T) {
	const (
		stubSeconds = "30"
		longestWait = 10 * time.Second
	)
	path, _ := stubProgram(t, "my-suggester", "sleep "+stubSeconds)
	suggester := mustNew(t, commandConfig(path), realDir(t), "")

	for _, tc := range []struct {
		name string
		end  func() (context.Context, context.CancelFunc)
		want error
	}{
		{"out of time", func() (context.Context, context.CancelFunc) {
			return context.WithTimeout(context.Background(), 100*time.Millisecond)
		}, ErrNoAnswer},
		{"stopped", func() (context.Context, context.CancelFunc) {
			ctx, cancel := context.WithCancel(context.Background())
			time.AfterFunc(100*time.Millisecond, cancel)
			return ctx, cancel
		}, context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := tc.end()
			defer cancel()
			started := time.Now()
			_, err := suggester.Suggest(ctx, privateQuestion())
			if !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
			if waited := time.Since(started); waited > longestWait {
				t.Errorf("it took %s to stop", waited)
			}
		})
	}
	if processLimit != Limit {
		t.Errorf("a program may run for %s, want %s", processLimit, Limit)
	}
	t.Run("a caller that brings no limit", func(t *testing.T) {
		shippedLimit := processLimit
		processLimit = 100 * time.Millisecond
		t.Cleanup(func() { processLimit = shippedLimit })
		if _, err := suggester.Suggest(context.Background(), privateQuestion()); !errors.Is(err, ErrNoAnswer) {
			t.Errorf("err = %v, want ErrNoAnswer", err)
		}
	})
	if want := "no answer in 10 seconds"; ErrNoAnswer.Error() != want {
		t.Errorf("ErrNoAnswer = %q, want %q", ErrNoAnswer, want)
	}
}

// TestReadRunError pins the order of the cases: an answer beats a context
// that is done, and a done context beats the exit code its kill produced.
func TestReadRunError(t *testing.T) {
	exitedThree := exec.Command("sh", "-c", "exit 3").Run()
	for _, tc := range []struct {
		name           string
		runErr, ctxErr error
		wantCode       int
		wantErr        error
	}{
		{"answered", nil, nil, 0, nil},
		{"answered as the limit passed", nil, context.DeadlineExceeded, 0, nil},
		{"answered, with a child still on the pipe", exec.ErrWaitDelay, context.DeadlineExceeded, 0, nil},
		{"killed by the limit", exitedThree, context.DeadlineExceeded, 0, ErrNoAnswer},
		{"killed by a stop", exitedThree, context.Canceled, 0, context.Canceled},
		{"failed by itself", exitedThree, nil, 3, nil},
		{"never started", os.ErrPermission, nil, 0, os.ErrPermission},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, err := readRunError("x", tc.runErr, tc.ctxErr)
			if code != tc.wantCode || !errors.Is(err, tc.wantErr) {
				t.Errorf("readRunError = %d, %v; want %d, %v", code, err, tc.wantCode, tc.wantErr)
			}
		})
	}
}

// TestOpenWorkDir: the state directory, or a private directory that is gone
// afterwards, and never where the popup was started.
func TestOpenWorkDir(t *testing.T) {
	const ownerOnly = 0o700
	project, temporary := realDir(t), realDir(t)
	t.Chdir(project)
	t.Setenv("TMPDIR", temporary)
	if err := os.Mkdir(filepath.Join(project, "state"), 0o755); err != nil {
		t.Fatal(err)
	}

	stateDir := realDir(t)
	dir, closeDir, err := openWorkDir(stateDir)
	if err != nil || dir != stateDir {
		t.Fatalf("openWorkDir = %q, %v; want the state directory", dir, err)
	}
	closeDir()
	if !isDirectory(stateDir) {
		t.Fatal("the state directory was removed")
	}

	for name, missing := range map[string]string{
		"none": "", "one that does not exist": filepath.Join(project, "gone"), "a relative one": "state",
	} {
		t.Run(name, func(t *testing.T) {
			dir, closeDir, err := openWorkDir(missing)
			if err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(dir)
			if err != nil || filepath.Dir(dir) != temporary || info.Mode().Perm() != ownerOnly {
				t.Errorf("it runs in %s (%v, %v), want a private directory in %s", dir, info, err, temporary)
			}
			closeDir()
			if isDirectory(dir) {
				t.Error("the directory is left behind")
			}
		})
	}

	t.Setenv("TMPDIR", "state") // under the popup's own directory
	if dir, _, err := openWorkDir(""); !errors.Is(err, errNoWorkDir) {
		t.Errorf("with a relative TMPDIR: openWorkDir = %q, %v; want errNoWorkDir", dir, err)
	}
}

// TestRun_LeavesNoDirectoryBehind: the call itself cleans up the stand-in.
func TestRun_LeavesNoDirectoryBehind(t *testing.T) {
	path, record := stubProgram(t, "my-suggester", `echo '{}'`)
	t.Setenv("TMPDIR", realDir(t))
	if _, err := mustNew(t, commandConfig(path), "", "").Suggest(context.Background(), privateQuestion()); err != nil {
		t.Fatal(err)
	}
	dir := strings.TrimSpace(record.read(t, "dir"))
	if filepath.Dir(dir) != os.TempDir() || isDirectory(dir) {
		t.Errorf("it ran in %s, want a directory in %s that is gone now", dir, os.TempDir())
	}
}
