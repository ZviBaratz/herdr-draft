package create

import (
	"os"
	"strings"
	"testing"

	"github.com/ZviBaratz/herdr-draft/internal/clauth"
)

// A create runs with the plugin's environment or not at all (v2 spec §13, as
// amended 2026-12-19). It used to print one warning and go on from built-in
// defaults: the launcher was then `clauth start` whatever config.toml said,
// and the folder-trust check, which config.toml switches on, was off. Nine
// real creates ran that way in a month, and two of their callers had filtered
// the warning out of what they read.

const (
	// foreignPluginID is another plugin's id, as a shell started in that
	// plugin's pane inherits it.
	foreignPluginID = "someone.else"
	// foreignContextJSON is another plugin's invocation context: its pane and
	// workspace, not the ones this command runs in.
	foreignContextJSON = `{"workspace_id":"wOTHER","tab_id":"tOTHER"}`
	// foreignConfigTOML changes what a create does if it is read as ours: the
	// first favorite is the kind an unspecified --agent falls through to.
	foreignConfigTOML = "[agents]\nfavorites = [\"codex\"]\n"
	// pinnedAccount is the account every row names, so that a create which
	// goes on shows the launcher it fell back to.
	pinnedAccount = "alpha-1"
	// wantNothingWasCreated is what every refusal says of its outcome.
	wantNothingWasCreated = "nothing was created"
)

// unusablePluginEnv is one shape of environment a create must refuse.
type unusablePluginEnv struct {
	name string
	// arrange puts the harness's environment in that shape, and returns the
	// directories of another plugin it points at, which must stay empty.
	arrange func(t *testing.T, h *harness) (foreignDirs []string)
	// wantInRefusal is what the refusal says about this shape, and
	// unwantedInRefusal what would send its reader to the wrong remedy.
	wantInRefusal     []string
	unwantedInRefusal []string
}

// unusablePluginEnvs is every shape a missing or foreign plugin environment
// arrives in. The second is the one observed live in an agent's pane on
// 2026-12-19: both directories, another plugin's, and no id.
func unusablePluginEnvs() []unusablePluginEnv {
	clearAll := func(h *harness) {
		h.env.PluginID, h.env.ConfigDir, h.env.StateDir, h.env.ContextJSON = "", "", "", ""
	}
	foreignDirectories := func(t *testing.T, h *harness) []string {
		t.Helper()
		foreignConfigDir, foreignStateDir := t.TempDir(), t.TempDir()
		writeConfig(t, foreignConfigDir, foreignConfigTOML)
		h.env.ConfigDir, h.env.StateDir = foreignConfigDir, foreignStateDir
		return []string{foreignStateDir}
	}
	return []unusablePluginEnv{
		{
			name: "nothing set",
			arrange: func(_ *testing.T, h *harness) []string {
				clearAll(h)
				return nil
			},
			wantInRefusal:     []string{"HERDR_PLUGIN_CONFIG_DIR and HERDR_PLUGIN_STATE_DIR are not set"},
			unwantedInRefusal: []string{"does not say whose it is", "belongs to plugin"},
		},
		{
			name: "both directories of another plugin and no id",
			arrange: func(t *testing.T, h *harness) []string {
				clearAll(h)
				return foreignDirectories(t, h)
			},
			wantInRefusal: []string{"HERDR_PLUGIN_ID is not set", "does not say whose it is"},
		},
		{
			name: "the whole inherited environment and no id",
			arrange: func(t *testing.T, h *harness) []string {
				clearAll(h)
				h.env.ContextJSON = foreignContextJSON
				return foreignDirectories(t, h)
			},
			wantInRefusal: []string{"HERDR_PLUGIN_ID is not set", "does not say whose it is"},
		},
		{
			name: "the context JSON alone",
			arrange: func(_ *testing.T, h *harness) []string {
				clearAll(h)
				h.env.ContextJSON = foreignContextJSON
				return nil
			},
			wantInRefusal: []string{"HERDR_PLUGIN_ID is not set", "does not say whose it is"},
		},
		{
			// Either directory alone is an inherited environment. The rows
			// above set both, so neither half of that test was held by
			// itself: without this row and the next, a directory alone and
			// no id could be reported as the OTHER directory being unset.
			name: "the state directory of another plugin alone and no id",
			arrange: func(t *testing.T, h *harness) []string {
				clearAll(h)
				foreignStateDir := t.TempDir()
				h.env.StateDir = foreignStateDir
				return []string{foreignStateDir}
			},
			wantInRefusal:     []string{"HERDR_PLUGIN_ID is not set", "does not say whose it is"},
			unwantedInRefusal: []string{"HERDR_PLUGIN_CONFIG_DIR is not set"},
		},
		{
			name: "the config directory of another plugin alone and no id",
			arrange: func(t *testing.T, h *harness) []string {
				clearAll(h)
				foreignConfigDir := t.TempDir()
				writeConfig(t, foreignConfigDir, foreignConfigTOML)
				h.env.ConfigDir = foreignConfigDir
				return nil
			},
			wantInRefusal:     []string{"HERDR_PLUGIN_ID is not set", "does not say whose it is"},
			unwantedInRefusal: []string{"HERDR_PLUGIN_STATE_DIR is not set"},
		},
		{
			name: "another plugin's id",
			arrange: func(t *testing.T, h *harness) []string {
				clearAll(h)
				h.env.PluginID = foreignPluginID
				return foreignDirectories(t, h)
			},
			wantInRefusal: []string{`belongs to plugin "` + foreignPluginID + `"`},
		},
		{
			// The coordinator of 2026-12-16 asked herdr for a state directory,
			// got none, and created with config.toml and no remembered defaults.
			name: "our id and the config directory only",
			arrange: func(_ *testing.T, h *harness) []string {
				h.env.StateDir = ""
				return nil
			},
			wantInRefusal:     []string{"HERDR_PLUGIN_STATE_DIR is not set", "remembered defaults"},
			unwantedInRefusal: []string{"HERDR_PLUGIN_CONFIG_DIR and", "your config.toml"},
		},
		{
			name: "our id and the state directory only",
			arrange: func(_ *testing.T, h *harness) []string {
				h.env.ConfigDir = ""
				return []string{h.env.StateDir}
			},
			wantInRefusal:     []string{"HERDR_PLUGIN_CONFIG_DIR is not set", "your config.toml"},
			unwantedInRefusal: []string{"and HERDR_PLUGIN_STATE_DIR", "remembered defaults"},
		},
	}
}

// TestCreateWithoutThePluginEnvironmentIsRefused: every unusable shape, for
// a real create and for a dry run, is refused before anything is read, asked
// of herdr or made. All of the harms #91 recorded stay asserted: nothing is
// written into another plugin's directory, and its config.toml and its
// invocation context reach nothing, because nothing runs at all.
func TestCreateWithoutThePluginEnvironmentIsRefused(t *testing.T) {
	for _, shape := range unusablePluginEnvs() {
		for _, mode := range []struct {
			name      string
			extraArgs []string
		}{
			{name: "a real create"},
			{name: "a dry run", extraArgs: []string{"--dry-run", "--json"}},
		} {
			t.Run(shape.name+"/"+mode.name, func(t *testing.T) {
				h := newHarness(t)
				h.deps.Clauth = &fakeClauth{status: clauth.Status{Schema: 1, Profiles: []clauth.Profile{
					{Name: pinnedAccount, AuthStatus: clauth.AuthOK},
				}}}
				foreignDirs := shape.arrange(t, h)

				args := append([]string{"--title", "t", "--no-worktree", "--account", pinnedAccount}, mode.extraArgs...)
				code := h.run(args...)

				typedLaunch := strings.Join(h.runner.runArgv, " ")
				if code != ExitUsage {
					t.Fatalf("exit = %d, want %d: the create went on without its config.toml\ntyped launch: %q\ncalls: %v\nstderr: %s",
						code, ExitUsage, typedLaunch, h.runner.calls, h.stderr)
				}
				if len(h.runner.calls) != 0 {
					t.Errorf("a refused create reached herdr: %v", h.runner.calls)
				}
				if h.stdout.Len() != 0 {
					t.Errorf("stdout = %q, want nothing from a refused create", h.stdout)
				}
				for _, foreignDir := range foreignDirs {
					if entries, _ := os.ReadDir(foreignDir); len(entries) != 0 {
						t.Errorf("wrote %d file(s) into %s, which is not this create's to write", len(entries), foreignDir)
					}
				}

				refusal := refusalLine(h)
				if lineCount := strings.Count(h.stderr.String(), "\n"); lineCount != 1 {
					t.Errorf("stderr holds %d lines, want the refusal alone:\n%s", lineCount, h.stderr)
				}
				wantInEveryRefusal := []string{
					wantNothingWasCreated,
					`HERDR_PLUGIN_ID="` + pluginID + `"`,
					`HERDR_PLUGIN_CONFIG_DIR="$(herdr plugin config-dir ` + pluginID + `)"`,
					`HERDR_PLUGIN_STATE_DIR="`,
				}
				for _, want := range append(wantInEveryRefusal, shape.wantInRefusal...) {
					if !strings.Contains(refusal, want) {
						t.Errorf("the refusal does not say %q:\n%s", want, refusal)
					}
				}
				for _, unwanted := range shape.unwantedInRefusal {
					if strings.Contains(refusal, unwanted) {
						t.Errorf("the refusal says %q, which is another shape's fault:\n%s", unwanted, refusal)
					}
				}
			})
		}
	}
}

// TestCreateWithoutThePluginEnvironmentNeverReadsTheWorkingDirectory: an
// empty directory variable must mean "there is none". config.Load joins its
// argument with a file name, so "" would be a relative path, and a project's
// own config.toml would be parsed as this plugin's. The fixture is not even
// TOML: read, it would change the refusal into a parse error.
func TestCreateWithoutThePluginEnvironmentNeverReadsTheWorkingDirectory(t *testing.T) {
	h := newHarness(t)
	h.env.PluginID, h.env.ConfigDir, h.env.StateDir = "", "", ""

	workingDir := t.TempDir()
	t.Chdir(workingDir)
	writeConfig(t, workingDir, "this is not toml at all ][\n")

	if code := h.run("--title", "t", "--no-worktree"); code != ExitUsage {
		t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitUsage, h.stderr)
	}
	if refusal := refusalLine(h); !strings.Contains(refusal, "HERDR_PLUGIN_CONFIG_DIR and HERDR_PLUGIN_STATE_DIR are not set") {
		t.Errorf("the refusal is not about the unset variables, so the working directory's config.toml was read:\n%s", refusal)
	}
	entries, err := os.ReadDir(workingDir)
	if err != nil {
		t.Fatalf("read working directory: %v", err)
	}
	for _, entry := range entries {
		if entry.Name() != "config.toml" {
			t.Errorf("create left %q in the working directory", entry.Name())
		}
	}
}

// TestCreateWithThePluginEnvironmentSaysNothingAboutIt guards the refusal
// above against firing on the environment herdr gives a plugin, which is the
// one every other test in this package runs in.
func TestCreateWithThePluginEnvironmentSaysNothingAboutIt(t *testing.T) {
	h := newHarness(t)
	if code := h.run("--title", "t", "--no-worktree"); code != ExitOK {
		t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitOK, h.stderr)
	}
	if strings.Contains(h.stderr.String(), "HERDR_PLUGIN") {
		t.Errorf("stderr names the plugin's variables with all three set:\n%s", h.stderr)
	}
}

// TestCreateHelpNeedsNoPluginEnvironment: the usage is how a caller learns
// what the command needs, so it is printed without it, and names the three.
func TestCreateHelpNeedsNoPluginEnvironment(t *testing.T) {
	h := newHarness(t)
	h.env.PluginID, h.env.ConfigDir, h.env.StateDir = "", "", ""

	if code := h.run("--help"); code != ExitOK {
		t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitOK, h.stderr)
	}
	for _, variable := range []string{"HERDR_PLUGIN_ID", "HERDR_PLUGIN_CONFIG_DIR", "HERDR_PLUGIN_STATE_DIR"} {
		if !strings.Contains(h.stdout.String(), variable) {
			t.Errorf("the usage does not name %s", variable)
		}
	}
}
