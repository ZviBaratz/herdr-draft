package create

import (
	"strings"
	"testing"

	"github.com/ZviBaratz/herdr-draft/internal/skill"
)

// maxCoreBytes bounds SKILL.md as installed. An agent that loads the skill
// carries the core for the rest of its session, so a new rule goes in the
// core as its operative line, and its reasons go in a reference.
const maxCoreBytes = 15_000

// TestCoreStaysSmall: the document grew to 54 KB, about 14K tokens a load,
// one justified paragraph at a time.
func TestCoreStaysSmall(t *testing.T) {
	// Longer than any real install path, so the limit holds where it is read.
	const longBinPath = "/home/some-long-user-name/.config/herdr/plugins/github/zvibaratz.draft/bin/herdr-draft"
	if size := len(skill.Render(longBinPath, "10.10.10")); size > maxCoreBytes {
		t.Errorf("the rendered core is %d bytes, over %d: move the reasons to internal/skill/references and keep the rule", size, maxCoreBytes)
	}
}

// TestCorePointsAtEveryReference: a reference the core never names is one no
// agent will print.
func TestCorePointsAtEveryReference(t *testing.T) {
	core := renderedCore()
	for _, topic := range skill.Topics() {
		if !strings.Contains(core, "`skill "+topic+"`") {
			t.Errorf("no rule in the core sends its reader to `skill %s`", topic)
		}
	}
}

// TestCoreHoldsTheOperativeRules lists the rules whose loss from the core
// would cost something an agent cannot undo: a session under the wrong
// configuration, spent money, a prompt delivered twice, lost work. References
// are read rarely, so a rule that stands only in one is a rule not followed.
func TestCoreHoldsTheOperativeRules(t *testing.T) {
	core := strings.Join(strings.Fields(renderedCore()), " ")
	for _, rule := range []struct{ name, line string }{
		{"not in herdr", "you are not in herdr: say so and stop"},
		{"a stale copy is the user's to regenerate", "do not run it yourself"},
		{"the exports go in the same command", "**Run the whole block as one command, every time**"},
		{"uncommitted work", "**Uncommitted work does not travel.**"},
		{"the base", "Pass `--base origin/main`"},
		{"no placement with a worktree", "**With a worktree, pass neither `--placement` nor `--workspace`**"},
		{"another machine's base", "an unset `--base`, or `HEAD`, is origin's default branch there"},
		{"accounts are the user's", "**Leave `--agent` and `--account` off unless the user asked.**"},
		{"a picker call spends", "`--account auto` spends a pick"},
		{"the probe", "**Probe a launch you have not seen succeed**"},
		{"a refused probe is final", "never work around it"},
		{"options are chosen per task", "**Choose all three session options for the task, and pass them**"},
		{"a bracketed model id is quoted", "`--model 'claude-opus-5[1m]'`"},
		{"the permission ceiling", "**Never pass a more permissive `--permission-mode` than the one you are running under.**"},
		{"the mode when unknown", "assume `manual`"},
		{"a successor is no worker", "Leave it off for a session the user will talk to, every `plan`-mode session, and your own successor."},
		{"a steered session is not reaped", "Pass `--no-reap` when the dry run's `mark_ready` is true"},
		{"an orchestrator is not reaped", "never an orchestrator or a `/loop` session"},
		{"two dry runs", "**1. Dry-run it without the option flags.**"},
		{"usage is not a promise", "It cannot see a monthly spend cap or a launch refusal"},
		{"ask once", "**Then ask once, with `AskUserQuestion`**"},
		{"every other argument is shown", "every other argument in `agent_args`, word for word"},
		{"a permission-changing argument", "say so in the question itself"},
		{"an extra argument cannot be dropped", "No flag drops one"},
		{"no silent account swap", "Never swap an account silently."},
		{"a document may be all they want", "write the brief to a file and create nothing"},
		{"unsent is not resent blind", "**read the pane first**"},
		{"unconfirmed is never resent", "**read the pane. Never resend.**"},
		{"ids belong to the machine", "start each command `herdr --machine <machine.id>`"},
		{"a kept branch may hold work", "never delete a `kept_branch` without reading `kept_branch_reason`"},
		{"the pane is the proof", "**Finish by looking at the pane**"},
		{"the spend dialog is not answered", "Never press Enter on the spend dialog"},
	} {
		if !strings.Contains(core, rule.line) {
			t.Errorf("the core no longer holds the rule %q: want %q", rule.name, rule.line)
		}
	}
}
