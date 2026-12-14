package create

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ZviBaratz/herdr-draft/internal/picker"
)

// workerRowSettings is a settings file of the shape a board hands a row:
// one JSON object, as Claude Code's own settings files are.
const workerRowSettings = `{"enabledPlugins": {"superpowers@claude-plugins-official": true}}`

// writeSettingsFile writes body to a file in a directory of the test's own
// and returns its absolute path.
func writeSettingsFile(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "row settings.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// wantSettingsLast asserts an argument list ends with the settings flag and
// the file, after exactly what it would have carried without them.
func wantSettingsLast(t *testing.T, what string, got, before []string, file string) {
	t.Helper()
	want := slices.Concat(before, []string{"--settings", file})
	if !slices.Equal(got, want) {
		t.Errorf("%s = %q, want %q", what, got, want)
	}
}

// --settings hands the file to the agent as claude's own --settings, on
// herdr's `agent start`, and --json says so in agent_settings and in
// agent_args, the list the launch used.
func TestSettings_HandedOnToTheAgent(t *testing.T) {
	file := writeSettingsFile(t, workerRowSettings)
	h := newHarness(t)
	out := classReport(t, h, "--settings", file)

	wantSettingsLast(t, "agent start's arguments", h.runner.startArgs, nil, file)
	wantSettingsLast(t, "agent_args", out.AgentArgs, nil, file)
	if out.AgentSettings != file {
		t.Errorf("agent_settings = %q, want %q", out.AgentSettings, file)
	}
}

// A pinned account's launcher is typed into the pane, and the file goes
// after everything else the launch carries there too.
func TestSettings_HandedOnThroughAPinnedLauncher(t *testing.T) {
	file := writeSettingsFile(t, workerRowSettings)
	h := newHarness(t)
	writeConfig(t, h.env.ConfigDir, "[clauth]\ndefault = \"alpha-1\"\n")
	classReport(t, h, "--settings", file)

	launcher := []string{"clauth", "start", "alpha-1", "--"}
	wantSettingsLast(t, "the typed launch", h.runner.runArgv, launcher, file)
}

// A relative path is the caller's, so it is made absolute here: the agent's
// shell starts in the session's own directory, where it would name another
// file or none.
func TestSettings_ARelativePathIsTheCallersOwn(t *testing.T) {
	file := writeSettingsFile(t, workerRowSettings)
	t.Chdir(filepath.Dir(file))
	h := newHarness(t)
	out := classReport(t, h, "--settings", filepath.Base(file))

	if out.AgentSettings != file {
		t.Errorf("agent_settings = %q, want the absolute %q", out.AgentSettings, file)
	}
	wantSettingsLast(t, "agent start's arguments", h.runner.startArgs, nil, file)
}

// --class refuses an argument [agents.extra_args] passes beside the
// session's options. A settings file is not one: it reaches the agent with
// the class's options and raises no exception.
func TestSettings_WorksWithClass(t *testing.T) {
	file := writeSettingsFile(t, workerRowSettings)
	h := newHarness(t)
	out := classReport(t, h, "--class", "routine", "--settings", file)

	classArgs := []string{"--model", "opus", "--effort", "high", "--permission-mode", "auto"}
	wantSettingsLast(t, "agent start's arguments", h.runner.startArgs, classArgs, file)
	if out.Policy == nil || out.Policy.Class != "routine" {
		t.Errorf("policy = %+v, want routine", out.Policy)
	}
}

// A dry run reports the file it would hand on, and creates nothing.
func TestSettings_DryRunReportsIt(t *testing.T) {
	file := writeSettingsFile(t, workerRowSettings)
	h := newHarness(t)
	out := classReport(t, h, "--settings", file, "--dry-run")

	if out.AgentSettings != file {
		t.Errorf("agent_settings = %q, want %q", out.AgentSettings, file)
	}
	wantSettingsLast(t, "agent_args", out.AgentArgs, nil, file)
	if h.createdAnything() {
		t.Errorf("a dry run created something: %v", h.runner.calls)
	}
}

// With no --settings the launch is what it was before the flag existed:
// nothing appended, and no agent_settings key in the report.
func TestSettings_AbsentChangesNothing(t *testing.T) {
	h := newHarness(t)
	writeConfig(t, h.env.ConfigDir, "[agents.extra_args]\nclaude = [\"--verbose\"]\n")
	out := classReport(t, h)

	if want := []string{"--verbose"}; !slices.Equal(h.runner.startArgs, want) {
		t.Errorf("agent start's arguments = %q, want %q", h.runner.startArgs, want)
	}
	if strings.Contains(h.stdout.String(), `"agent_settings"`) {
		t.Errorf("the report carries agent_settings with no --settings:\n%s", h.stdout)
	}
	if slices.Contains(out.AgentArgs, "--settings") {
		t.Errorf("agent_args = %q with no --settings", out.AgentArgs)
	}
}

// Everything --settings can get wrong is a usage error, reported before
// anything is created.
func TestSettings_Refusals(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "absent.json")
	notJSON := writeSettingsFile(t, "enabledPlugins = {}\n")
	notAnObject := writeSettingsFile(t, `["enabledPlugins"]`)
	null := writeSettingsFile(t, "null")
	aDirectory := t.TempDir()
	good := writeSettingsFile(t, workerRowSettings)

	for _, tc := range []struct {
		name   string
		config string
		args   []string
		want   []string
	}{
		{name: "a file that does not exist", args: []string{"--settings", missing},
			want: []string{"--settings", missing, "no such file"}},
		{name: "a file that is not JSON", args: []string{"--settings", notJSON},
			want: []string{"--settings", notJSON, "not JSON"}},
		{name: "JSON that is not an object", args: []string{"--settings", notAnObject},
			want: []string{"--settings", notAnObject, "JSON object"}},
		{name: "null", args: []string{"--settings", null},
			want: []string{"--settings", null, "JSON object"}},
		{name: "a directory", args: []string{"--settings", aDirectory},
			want: []string{"--settings", aDirectory, "not a regular file", "a directory"}},
		{name: "blank", args: []string{"--settings", " "},
			want: []string{"--settings needs a settings file"}},
		{name: "another agent kind", config: "[agents]\nfavorites = [\"claude\", \"codex\"]\n",
			args: []string{"--agent", "codex", "--settings", good},
			want: []string{"--settings does not apply to agent kind codex"}},
		{name: "extra_args already passes one", config: "[agents.extra_args]\nclaude = [\"--settings\", \"/elsewhere.json\"]\n",
			args: []string{"--settings", good},
			want: []string{"[agents.extra_args] already passes --settings"}},
		{name: "extra_args already passes one, joined", config: "[agents.extra_args]\nclaude = [\"--settings=/elsewhere.json\"]\n",
			args: []string{"--settings", good},
			want: []string{"[agents.extra_args] already passes --settings"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			writeConfig(t, h.env.ConfigDir, tc.config)
			args := append([]string{"--title", "t", "--no-worktree"}, tc.args...)
			if code := h.run(args...); code != ExitUsage {
				t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitUsage, h.stderr)
			}
			for _, want := range tc.want {
				if !strings.Contains(h.stderr.String(), want) {
					t.Errorf("stderr does not contain %q:\n%s", want, h.stderr)
				}
			}
			if h.createdAnything() {
				t.Errorf("a refused request created something: %v", h.runner.calls)
			}
		})
	}
}

// The file is on this machine, and a session on another one would be handed
// a path that names nothing there.
func TestSettings_RefusedOnAnotherMachine(t *testing.T) {
	file := writeSettingsFile(t, workerRowSettings)
	h, _ := machineHarness(t)
	if code := h.run("--title", "lane 94", "--settings", file); code != ExitUsage {
		t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitUsage, h.stderr)
	}
	if !strings.Contains(h.stderr.String(), "another machine") {
		t.Errorf("stderr = %q, want it to say why", h.stderr)
	}
	if h.createdAnything() {
		t.Errorf("a refused request created something: %v", h.runner.calls)
	}
}

// pipeRefusalDeadline bounds TestSettings_RefusesANamedPipe: a check that
// reads the pipe instead of refusing it blocks until a writer comes, and the
// test would otherwise hang rather than fail.
const pipeRefusalDeadline = 10 * time.Second

// A pipe is not a settings file. `--settings <(jq ...)` hands create a
// /dev/fd path that names nothing in the agent's own process, and a named
// pipe with no writer would hold create in its read for good. Both stat as
// a pipe, so a named one stands in for the two here: it is the one that
// exists on every platform this runs on.
func TestSettings_RefusesANamedPipe(t *testing.T) {
	pipePath := filepath.Join(t.TempDir(), "row-settings.fifo")
	if err := syscall.Mkfifo(pipePath, 0o600); err != nil {
		t.Fatalf("mkfifo: %v", err)
	}
	h := newHarness(t)
	exitCode := make(chan int, 1)
	go func() { exitCode <- h.run("--title", "t", "--no-worktree", "--settings", pipePath) }()

	select {
	case code := <-exitCode:
		if code != ExitUsage {
			t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitUsage, h.stderr)
		}
	case <-time.After(pipeRefusalDeadline):
		// Free the blocked read before failing: opening the write end and
		// closing it gives the reader its EOF.
		if writer, err := os.OpenFile(pipePath, os.O_WRONLY, 0); err == nil {
			writer.Close()
		}
		<-exitCode
		t.Fatalf("create read the pipe instead of refusing it")
	}
	for _, want := range []string{"--settings", pipePath, "not a regular file", "a pipe"} {
		if !strings.Contains(h.stderr.String(), want) {
			t.Errorf("stderr does not contain %q:\n%s", want, h.stderr)
		}
	}
	if h.createdAnything() {
		t.Errorf("a refused request created something: %v", h.runner.calls)
	}
}

// The file is checked before the account pick: a pick that is not a dry
// run writes the picker's ledger (#211), so a request refused after it
// would leave an account recorded for a session that never existed.
func TestSettings_RefusedBeforeTheAccountPick(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "absent.json")
	notJSON := writeSettingsFile(t, "enabledPlugins = {}\n")
	for _, settingsPath := range []string{missing, notJSON, t.TempDir()} {
		h := newHarness(t)
		writeConfig(t, h.env.ConfigDir, "[clauth]\npicker = \"stub\"\n")
		accountPicker := &fakePicker{res: picker.Result{Profile: "alpha-1", ConfigDir: "/dirs/alpha-1"}}
		h.deps.Picker = accountPicker

		code := h.run("--title", "t", "--worktree", "--base", "main", "--account", "auto", "--settings", settingsPath)
		if code != ExitUsage {
			t.Fatalf("--settings %s: exit = %d, want %d\nstderr: %s", settingsPath, code, ExitUsage, h.stderr)
		}
		if len(accountPicker.calls) != 0 {
			t.Errorf("--settings %s: the picker was called %d times before the refusal", settingsPath, len(accountPicker.calls))
		}
		if h.createdAnything() {
			t.Errorf("--settings %s: a refused request created something: %v", settingsPath, h.runner.calls)
		}
	}
}
