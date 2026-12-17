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
		{"a class is named when one fits", "**Name the class of work, and pass `--class NAME`**"},
		{"a fallback is reported", "it is not a failure"},
		{"options are chosen per task", "**Choose all three session options for the task, and pass them**"},
		{"a bracketed model id is quoted", "`--model 'claude-opus-5[1m]'`"},
		{"the permission ceiling", "**Never pass a more permissive `--permission-mode` than the one you are running under.**"},
		{"the mode when unknown", "assume `manual`"},
		{"the ceiling beside a class", "pass yours as `--permission-mode` beside it"},
		{"a successor is no worker", "Leave it off for a session the user will talk to, every `plan`-mode session, and your own successor."},
		{"a steered session is not reaped", "Pass `--no-reap` when the dry run's `mark_ready` is true"},
		{"a planned session that then works alone is reaped", "One that works alone once approved (a board row) keeps `--reap`, even awaiting a review."},
		{"an orchestrator is not reaped", "never an orchestrator, a coordinator or a `/loop` session"},
		{"one dry run with a class", "**1. Dry-run it with `--class NAME`.**"},
		{"usage is not a promise", "It cannot see a monthly spend cap or a launch refusal"},
		{"a clean dry run is the go-ahead", "**2. On exit 0, create**"},
		{"an exception asks once", "**Ask once, with `AskUserQuestion`**"},
		{"an exception is never accepted unasked", "**Never pass `--accept` unasked.**"},
		{"nobody to ask", "With nobody to ask, stop and report"},
		// With no class the old flow stands, and its steps are the confirm
		// reference's (policy spec §8), so the read itself is the rule. Two
		// rules about [agents.extra_args] left this list with it: under a
		// class `create` refuses such an argument itself (the `extra-args`
		// exception), and TestSkillShowsTheWholeArgumentList and
		// TestSkillSaysWhenAClassAsks hold them in the reference.
		{"no class reads the reference", "**read `skill confirm` first**"},
		{"every other argument is shown", "every other argument in `agent_args`, word for word"},
		{"no silent account swap", "Never swap an account silently."},
		{"a document may be all they want", "write the brief to a file and create nothing"},
		{"unsent is not resent blind", "**read the pane first**"},
		{"unconfirmed is never resent", "**read the pane. Never resend.**"},
		{"ids belong to the machine", "start each command `herdr --machine <machine.id>`"},
		{"a kept branch may hold work", "never delete a `kept_branch` without reading `kept_branch_reason`"},
		{"the pane is the proof", "**Finish by looking at the pane**"},
		{"a title starts with the workstream's tag", "**Its first word is your workstream's tag**, if any (`skill placement`)"},
		{"a workstream's session goes in its space", "**Without one, a workstream's session goes in its space:** `--placement tab-here` from the lead (your successor too), else `--workspace <id>`"},
		{"a dialog is not answered", "Never press Enter on any of them"},
	} {
		if !strings.Contains(core, rule.line) {
			t.Errorf("the core no longer holds the rule %q: want %q", rule.name, rule.line)
		}
	}
}
