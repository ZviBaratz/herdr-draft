package plan

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/ZviBaratz/herdr-draft/internal/herdrc"
)

// agentSettingsFixture is the file a caller hands ExecOpts.AgentSettingsFile:
// a path with a space in it, because PaneRun quotes for the pane's shell and
// nothing here may quote it a second time.
const agentSettingsFixture = "/board dir/worktree-row-settings.json"

// TestSettingsArgs pins the one spelling both launch paths and create's
// report take: the agent's own flag and the path, or nothing at all.
func TestSettingsArgs(t *testing.T) {
	if got := SettingsArgs(""); got != nil {
		t.Errorf("SettingsArgs(\"\") = %q, want nil: no file is no flag", got)
	}
	want := []string{"--settings", agentSettingsFixture}
	if got := SettingsArgs(agentSettingsFixture); !slices.Equal(got, want) {
		t.Errorf("SettingsArgs = %q, want %q", got, want)
	}
}

// TestExecute_AgentSettingsFileReachesBothLaunchPaths is ExecOpts.
// AgentSettingsFile on herdr's `agent start` and on a pinned account's typed
// launcher alike, appended after everything Build put there; and with the
// option unset, each path is handed exactly what Build made, which is what
// makes the first half mean something.
func TestExecute_AgentSettingsFileReachesBothLaunchPaths(t *testing.T) {
	extraArgs := []string{"--model", "opus"}
	for _, tc := range []struct {
		name string
		pin  string
		// launched is the agent's argument list as the runner received it.
		launched func(t *testing.T, m *mockRunner) []string
	}{
		{
			name: "herdr agent start",
			launched: func(t *testing.T, m *mockRunner) []string {
				if len(m.agentStarts) != 1 {
					t.Fatalf("agent starts = %d, want 1; calls = %v", len(m.agentStarts), m.calls)
				}
				return m.agentStarts[0].ExtraArgs
			},
		},
		{
			name: "a pinned account's launcher",
			pin:  "alpha-1",
			launched: func(t *testing.T, m *mockRunner) []string {
				const launcherCall = "PaneRun(w9:p1,clauth,start,alpha-1,--,"
				for _, call := range m.calls {
					if rest, ok := strings.CutPrefix(call, launcherCall); ok {
						return strings.Split(strings.TrimSuffix(rest, ")"), ",")
					}
				}
				t.Fatalf("no pane run typed the launcher; calls = %v", m.calls)
				return nil
			},
		},
	} {
		for _, settingsFile := range []string{"", agentSettingsFixture} {
			t.Run(tc.name+"/settings="+settingsFile, func(t *testing.T) {
				in := validInput()
				in.ExtraArgs = extraArgs
				in.AccountPin = tc.pin
				ops, err := Build(in)
				if err != nil {
					t.Fatalf("Build: %v", err)
				}
				m := &mockRunner{topo: herdrc.CreatedTopology{WorkspaceID: "w9", TabID: "w9:t1", PaneID: "w9:p1"}}

				Execute(context.Background(), m, ops, ExecOpts{AgentSettingsFile: settingsFile}, nil)

				want := slices.Concat(extraArgs, SettingsArgs(settingsFile))
				if got := tc.launched(t, m); !slices.Equal(got, want) {
					t.Errorf("the agent was launched with %q, want %q", got, want)
				}
				// Execute appends to a copy: the ops Build returned are the
				// plan, and a retried or reported op must not grow.
				for _, op := range ops {
					if op.Agent != nil && !slices.Equal(op.Agent.ExtraArgs, extraArgs) {
						t.Errorf("Execute changed the op's own ExtraArgs to %q", op.Agent.ExtraArgs)
					}
					if op.Kind == OpClauthLaunch && slices.Contains(op.RunArgv, "--settings") {
						t.Errorf("Execute changed the op's own RunArgv to %q", op.RunArgv)
					}
				}
			})
		}
	}
}
