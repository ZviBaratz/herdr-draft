package create

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ZviBaratz/herdr-draft/internal/agentopts"
)

// classReport runs a create that must succeed and decodes its --json.
func classReport(t *testing.T, h *harness, args ...string) jsonReport {
	t.Helper()
	args = append([]string{"--title", "t", "--no-worktree", "--json"}, args...)
	if code := h.run(args...); code != ExitOK {
		t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitOK, h.stderr)
	}
	var out jsonReport
	if err := json.Unmarshal([]byte(h.stdout.String()), &out); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, h.stdout)
	}
	return out
}

// wantProvenance asserts where each of the three session options came from.
func wantProvenance(t *testing.T, out jsonReport, model, effort, mode string) {
	t.Helper()
	for field, want := range map[string]string{
		"option.model": model, "option.effort": effort, "option.permission_mode": mode,
	} {
		if got := out.Provenance[field]; got != want {
			t.Errorf("provenance[%s] = %q, want %q", field, got, want)
		}
	}
}

// Policy spec §5: a class supplies the three session options, --json names
// the class and its source, and provenance says the policy set each.
func TestClass_SetsTheOptionsAndSaysSo(t *testing.T) {
	h := newHarness(t)
	out := classReport(t, h, "--class", "routine")

	want := agentopts.Values{"model": "opus", "effort": "high", "permission_mode": "auto"}
	if !reflect.DeepEqual(out.AgentOptions, want) {
		t.Errorf("agent_options = %v, want %v", out.AgentOptions, want)
	}
	if !reflect.DeepEqual(out.LaunchOptions, want) {
		t.Errorf("launch_options = %v, want %v", out.LaunchOptions, want)
	}
	if out.Policy == nil || !reflect.DeepEqual(*out.Policy, jsonPolicy{Class: "routine", Source: "built-in"}) {
		t.Errorf("policy = %+v, want routine from built-in and nothing else", out.Policy)
	}
	wantProvenance(t, out, "policy", "policy", "policy")
}

// A dry run reports the class the same way: it is what a caller reads
// before the create.
func TestClass_DryRunReportsThePolicy(t *testing.T) {
	h := newHarness(t)
	out := classReport(t, h, "--class", "mechanical", "--dry-run")
	if out.Policy == nil || out.Policy.Class != "mechanical" {
		t.Errorf("policy = %+v, want mechanical", out.Policy)
	}
	if want := (agentopts.Values{"model": "sonnet", "effort": "medium", "permission_mode": "auto"}); !reflect.DeepEqual(out.LaunchOptions, want) {
		t.Errorf("launch_options = %v, want %v", out.LaunchOptions, want)
	}
	if h.createdAnything() {
		t.Errorf("a dry run created something: %v", h.runner.calls)
	}
}

// An option flag beside the class wins, which is how a caller running under
// `plan` keeps the permission ceiling, and provenance tells the two apart.
func TestClass_AnOptionFlagStillWins(t *testing.T) {
	h := newHarness(t)
	out := classReport(t, h, "--class", "critical", "--model", "opus", "--permission-mode", "plan")

	if want := (agentopts.Values{"model": "opus", "effort": "high", "permission_mode": "plan"}); !reflect.DeepEqual(out.AgentOptions, want) {
		t.Errorf("agent_options = %v, want %v", out.AgentOptions, want)
	}
	wantProvenance(t, out, "flag", "policy", "flag")
}

// `inherit` beside a class sends no flag for that option, as it does
// without one.
func TestClass_InheritDropsOneOption(t *testing.T) {
	h := newHarness(t)
	out := classReport(t, h, "--class", "routine", "--effort", "inherit")
	if want := (agentopts.Values{"model": "opus", "permission_mode": "auto"}); !reflect.DeepEqual(out.AgentOptions, want) {
		t.Errorf("agent_options = %v, want %v", out.AgentOptions, want)
	}
	wantProvenance(t, out, "policy", "flag", "policy")
}

// The class replaces config.toml's own defaults and displaces what
// [agents.extra_args] passes for the same flags, so no session of a class
// runs on a model nobody chose for it.
func TestClass_BeatsConfiguredDefaultsAndExtraArgs(t *testing.T) {
	h := newHarness(t)
	writeConfig(t, h.env.ConfigDir, `
[agents.extra_args]
claude = ["--model", "opus[1m]", "--effort", "xhigh", "--verbose"]

[agents.options.claude]
effort = "low"
permission_mode = "plan"
`)
	// --verbose is an argument the class does not set, which is an exception
	// (policy spec §7); accepted here, since this test is about precedence.
	out := classReport(t, h, "--class", "mechanical", "--accept", "extra-args")

	if want := (agentopts.Values{"model": "sonnet", "effort": "medium", "permission_mode": "auto"}); !reflect.DeepEqual(out.LaunchOptions, want) {
		t.Errorf("launch_options = %v, want %v", out.LaunchOptions, want)
	}
	if slices.Contains(out.AgentArgs, "opus[1m]") || slices.Contains(out.AgentArgs, "xhigh") {
		t.Errorf("agent_args still carries what extra_args passed: %v", out.AgentArgs)
	}
	if !slices.Contains(out.AgentArgs, "--verbose") {
		t.Errorf("agent_args lost an argument the class does not set: %v", out.AgentArgs)
	}
	wantProvenance(t, out, "policy", "policy", "policy")
}

// Policy spec §4: config.toml re-cuts a built-in class and adds its own,
// and the report's source says which table the values came from.
func TestClass_ConfigReCutsAndAdds(t *testing.T) {
	const policyTable = `
[policy.class.routine]
effort = "medium"

[policy.class.spike]
model = "haiku"
`
	h := newHarness(t)
	writeConfig(t, h.env.ConfigDir, policyTable)
	out := classReport(t, h, "--class", "routine")
	if want := (agentopts.Values{"model": "opus", "effort": "medium", "permission_mode": "auto"}); !reflect.DeepEqual(out.AgentOptions, want) {
		t.Errorf("routine agent_options = %v, want %v", out.AgentOptions, want)
	}
	if out.Policy == nil || out.Policy.Source != "config.toml" {
		t.Errorf("routine policy = %+v, want source config.toml", out.Policy)
	}

	h = newHarness(t)
	writeConfig(t, h.env.ConfigDir, policyTable)
	out = classReport(t, h, "--class", "spike")
	if want := (agentopts.Values{"model": "haiku"}); !reflect.DeepEqual(out.AgentOptions, want) {
		t.Errorf("spike agent_options = %v, want %v", out.AgentOptions, want)
	}
	wantProvenance(t, out, "policy", "built-in", "built-in")

	h = newHarness(t)
	writeConfig(t, h.env.ConfigDir, policyTable)
	out = classReport(t, h, "--class", "critical")
	if out.Policy == nil || out.Policy.Source != "built-in" {
		t.Errorf("critical policy = %+v, want source built-in: the config names other classes", out.Policy)
	}
}

// With no --class nothing changes: no policy in the report, and the options
// resolve as they did before the flag existed.
func TestClass_AbsentChangesNothing(t *testing.T) {
	h := newHarness(t)
	out := classReport(t, h)
	if out.Policy != nil {
		t.Errorf("policy = %+v with no --class", out.Policy)
	}
	if strings.Contains(h.stdout.String(), `"policy"`) {
		t.Errorf("the report carries a policy key with no --class:\n%s", h.stdout)
	}
	if out.AgentOptions != nil {
		t.Errorf("agent_options = %v with no --class and no option flag", out.AgentOptions)
	}
}

// Everything --class can get wrong is a usage error, reported before
// anything is created.
func TestClass_Refusals(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want []string
	}{
		{"unknown", []string{"--class", "nope"}, []string{
			`unknown --class "nope"`, "coordinator, critical, design, mechanical, reviewer, routine, spike", "[policy.class.<name>]"}},
		{"another agent kind", []string{"--agent", "codex", "--class", "routine"}, []string{
			"--class does not apply to agent kind codex", "claude's session options"}},
		{"blank", []string{"--class", " "}, []string{"--class needs a class"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			writeConfig(t, h.env.ConfigDir, "[agents]\nfavorites = [\"claude\", \"codex\"]\n[policy.class.spike]\nmodel = \"haiku\"\n")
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

// config.toml's refused [policy] entries reach stderr and do not stop a
// create: the class's other values still apply.
func TestClass_ConfigWarningsReachStderr(t *testing.T) {
	h := newHarness(t)
	writeConfig(t, h.env.ConfigDir, "[policy.class.routine]\neffort = \"ultra\"\n")
	out := classReport(t, h, "--class", "routine")
	if want := `herdr-draft create: ignoring [policy.class.routine] effort = "ultra"`; !strings.Contains(h.stderr.String(), want) {
		t.Errorf("stderr does not contain %q:\n%s", want, h.stderr)
	}
	if out.AgentOptions["effort"] != "high" {
		t.Errorf("effort = %q, want the built-in class's high", out.AgentOptions["effort"])
	}
}

// designAtPlan is a config.toml whose [policy] holds the `design` class to
// plan mode: the user's own decision about that kind of work.
const designAtPlan = "[policy.class.design]\npermission_mode = \"plan\"\n"

// A flag beside a class lowers the class's mode and never raises it (policy
// spec §5, row 3cr's finding 4). The skill tells a caller to pass its own
// mode beside a class, so a caller in acceptEdits would otherwise start a
// session above a class the user set to plan. The create refuses as its
// dry run does: a ceiling only the dry run held would start the session.
func TestClass_AModeFlagNeverRaisesTheClass(t *testing.T) {
	for _, moreThanPlan := range []string{"acceptEdits", "auto"} {
		for _, extraArgs := range [][]string{{"--dry-run"}, nil} {
			h := newHarness(t)
			writeConfig(t, h.env.ConfigDir, designAtPlan)
			args := append([]string{"--title", "t", "--no-worktree", "--class", "design", "--permission-mode", moreThanPlan, "--json"}, extraArgs...)

			code := h.run(args...)

			if code != ExitUsage {
				t.Errorf("--permission-mode %s over a plan class %v: exit = %d, want %d\nstderr: %s", moreThanPlan, extraArgs, code, ExitUsage, h.stderr)
			}
			want := "--permission-mode " + moreThanPlan + " is more permissive than class design's plan"
			if !strings.Contains(h.stderr.String(), want) || h.stdout.Len() != 0 {
				t.Errorf("--permission-mode %s %v: stderr lacks %q, or stdout is not empty:\n%s", moreThanPlan, extraArgs, want, h.stderr)
			}
			if h.createdAnything() {
				t.Errorf("--permission-mode %s %v: a refused create made something: %v", moreThanPlan, extraArgs, h.runner.calls)
			}
		}
	}
}

// `--permission-mode inherit` sends no flag, so the mode would be whatever
// the agent's own settings or [agents.extra_args] say, which this command
// cannot show to be within the class's. It is refused beside every class
// that holds a mode: the ceiling fails closed.
func TestClass_AnInheritedModeIsNotShownToBeWithinTheClass(t *testing.T) {
	for _, tc := range []struct{ name, config, classMode string }{
		{"a class [policy] holds to plan", designAtPlan, "plan"},
		{"a built-in class", "", "auto"},
	} {
		h := newHarness(t)
		if tc.config != "" {
			writeConfig(t, h.env.ConfigDir, tc.config)
		}

		code := h.run("--title", "t", "--no-worktree", "--class", "design", "--permission-mode", "inherit", "--dry-run", "--json")

		want := "--permission-mode inherit beside class design leaves the mode to the agent's own settings, which may be more permissive than the class's " + tc.classMode
		if code != ExitUsage || !strings.Contains(h.stderr.String(), want) || h.stdout.Len() != 0 {
			t.Errorf("%s: exit = %d, want %d with %q and nothing on stdout\nstderr: %s", tc.name, code, ExitUsage, want, h.stderr)
		}
	}
}

// What the ceiling leaves alone: a flag at or below the class's mode still
// wins, and a class with no mode of its own has nothing to raise.
func TestClass_AModeFlagStillLowersTheClass(t *testing.T) {
	t.Run("below a built-in class", func(t *testing.T) {
		h := newHarness(t)
		out := classReport(t, h, "--class", "design", "--permission-mode", "acceptEdits", "--dry-run")
		if got := out.LaunchOptions["permission_mode"]; got != "acceptEdits" || out.Provenance["option.permission_mode"] != "flag" {
			t.Errorf("permission_mode = %q from %q, want acceptEdits from the flag", got, out.Provenance["option.permission_mode"])
		}
	})
	t.Run("manual beside a plan class", func(t *testing.T) {
		h := newHarness(t)
		writeConfig(t, h.env.ConfigDir, designAtPlan)
		out := classReport(t, h, "--class", "design", "--permission-mode", "manual", "--dry-run")
		if got := out.LaunchOptions["permission_mode"]; got != "manual" {
			t.Errorf("permission_mode = %q, want manual: neither of plan and manual raises the other", got)
		}
	})
	t.Run("a class whose mode [policy] dropped", func(t *testing.T) {
		h := newHarness(t)
		writeConfig(t, h.env.ConfigDir, "[policy.class.design]\npermission_mode = \"inherit\"\n")
		out := classReport(t, h, "--class", "design", "--permission-mode", "auto", "--dry-run")
		if got := out.LaunchOptions["permission_mode"]; got != "auto" {
			t.Errorf("permission_mode = %q, want auto: the class holds no mode to raise", got)
		}
		h = newHarness(t)
		writeConfig(t, h.env.ConfigDir, "[policy.class.design]\npermission_mode = \"inherit\"\n")
		if code := h.run("--title", "t", "--no-worktree", "--class", "design", "--permission-mode", "inherit", "--dry-run", "--json"); code != ExitOK {
			t.Errorf("--permission-mode inherit beside a class with no mode: exit = %d, want %d\nstderr: %s", code, ExitOK, h.stderr)
		}
	})
}
