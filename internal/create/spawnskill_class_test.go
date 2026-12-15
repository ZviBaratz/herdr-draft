package create

import (
	"strings"
	"testing"

	"github.com/ZviBaratz/herdr-draft/internal/agentopts"
	"github.com/ZviBaratz/herdr-draft/internal/policy"
)

// The class table's first and last lines in the core, which the tests below
// read it between. The table is internal/skill/class_guidance.md.
const (
	classTableHeader      = "| class | the task | starts |"
	classTableModeLine    = "Every class starts in "
	classRowCellCount     = 5 // "", class, the task, starts, ""
	classRowNameCell      = 1
	classRowStartsCell    = 3
	classStartsValueCount = 2 // `model` at `effort`
)

// skillClassRow is one row of the skill's class table.
type skillClassRow struct{ model, effort string }

// skillClassTable reads the class table out of the core: every class it
// names, with the model and effort it says the class starts.
func skillClassTable(t *testing.T) map[string]skillClassRow {
	t.Helper()
	rows := map[string]skillClassRow{}
	tableLines := linesBetween(t, strings.Split(renderedCore(), "\n"), classTableHeader, classTableModeLine)
	const headerAndRuleLines = 2
	for _, line := range tableLines[headerAndRuleLines:] {
		cells := strings.Split(line, "|")
		if len(cells) != classRowCellCount {
			continue
		}
		names := backticked(cells[classRowNameCell])
		starts := backticked(cells[classRowStartsCell])
		if len(names) != 1 || len(starts) != classStartsValueCount {
			t.Fatalf("a class row is not `class` | the task | `model` at `effort`:\n  %s", line)
		}
		rows[names[0]] = skillClassRow{model: starts[0], effort: starts[1]}
	}
	if len(rows) == 0 {
		t.Fatal("the class table has no rows -- every assertion on it would pass vacuously")
	}
	return rows
}

// TestSkillClassTableMatchesThePolicy holds the skill's class table to the
// built-in one (policy spec §3, §8), in both directions. An agent picks a
// class from this table with no question asked, so a row that names a model
// the class does not start is a session its user never sees misdescribed,
// and a class the table omits is one no agent ever picks.
func TestSkillClassTableMatchesThePolicy(t *testing.T) {
	documented := skillClassTable(t)
	builtin := policy.Builtin()

	for name, row := range documented {
		class, isBuiltin := builtin.Class(name)
		if !isBuiltin {
			t.Errorf("the skill's table names class `%s`, which the built-in table does not hold", name)
			continue
		}
		if got := class.Options[agentopts.ModelOption]; got != row.model {
			t.Errorf("the skill says `%s` starts `%s`; the built-in table says `%s`", name, row.model, got)
		}
		if got := class.Options[agentopts.EffortOption]; got != row.effort {
			t.Errorf("the skill says `%s` runs at `%s`; the built-in table says `%s`", name, row.effort, got)
		}
	}
	for _, name := range builtin.Names() {
		if _, isDocumented := documented[name]; !isDocumented {
			t.Errorf("the built-in table holds class `%s` and the skill's table never names it", name)
		}
	}
}

// TestSkillStatesTheClassesPermissionMode holds the one sentence that says
// which mode a class starts in to every built-in class. The permission
// ceiling's class form rests on it: an agent passes its own mode beside a
// class only because it was told the class's is `auto`.
func TestSkillStatesTheClassesPermissionMode(t *testing.T) {
	var statedModes []string
	for _, line := range strings.Split(renderedCore(), "\n") {
		if strings.HasPrefix(line, classTableModeLine) {
			statedModes = backticked(line)
			break
		}
	}
	if len(statedModes) == 0 {
		t.Fatalf("no line starting %q names the mode a class starts in", classTableModeLine)
	}
	statedMode := statedModes[0]

	builtin := policy.Builtin()
	for _, name := range builtin.Names() {
		class, _ := builtin.Class(name)
		if got := class.Options[policy.PermissionModeOption]; got != statedMode {
			t.Errorf("the skill says every class starts in `%s`; `%s` starts in `%s`", statedMode, name, got)
		}
	}
}

// TestSkillSaysWhenAClassAsks holds the skill to policy spec §8: with a
// class it is one dry run and then the create, and a person is asked only
// when create refuses with exit 6.
//
// The class flow's steps are pinned in ORDER as well as by their words, as
// TestSkillWeighsTheAccountUsage's branches are: a list of phrases would
// stay green with `--accept` moved in front of the question, which is the
// one reordering that turns "ask, then accept" into "accept".
func TestSkillSaysWhenAClassAsks(t *testing.T) {
	core := strings.Join(strings.Fields(renderedCore()), " ")
	confirmReference := strings.Join(strings.Fields(renderedReference("confirm")), " ")
	accountsReference := strings.Join(strings.Fields(renderedReference("accounts")), " ")

	for _, where := range []struct {
		name, text string
		want       []string
		// order is phrases that must appear, each after the one before it.
		order []string
	}{
		{
			name: "the core",
			text: core,
			want: []string{
				// The seat rule's fallback is a result to report, never a
				// question and never a failure to retry.
				"`policy.fallback`", "it is not a failure",
				// A scheduler, or a worker with no person behind it.
				"With nobody to ask, stop and report",
				// The real pick can differ from the dry pick (policy spec §6).
				"The create can exit 6 too, and again after a yes",
			},
			order: []string{
				"**Name the class of work, and pass `--class NAME`**",
				"pass yours as `--permission-mode` beside it",
				"**1. Dry-run it with `--class NAME`.**",
				"**2. On exit 0, create**",
				"**3. On exit 6, nothing was created.**",
				"**Ask once, with `AskUserQuestion`**",
				"repeat the dry run with `--accept NAME`, then create with it",
				"**Never pass `--accept` unasked.**",
				// A task with no class keeps the flow it had, and its detail
				// is the reference's: the read is the rule.
				"**With no class**", "**read `skill confirm` first**",
			},
		},
		{
			name: "the confirm reference",
			text: confirmReference,
			want: []string{
				"`policy.exceptions`",
				// Several exceptions print together and each is named.
				"`--accept window=alpha-1,extra-args`",
				// What the no-class flow keeps, which left the core.
				"No flag drops one of those arguments",
			},
			order: []string{
				"### With a class",
				"One dry run is enough",
				"**Never pass `--accept` unasked.**",
				"### With no class",
				"**1. Dry-run it without the option flags.**",
				"**Then ask.**",
			},
		},
		{
			name: "the accounts reference",
			text: accountsReference,
			want: []string{
				"**Exit 6**", "`--accept NAME`", "Never pass `--accept` unasked",
				"`policy.fallback`",
			},
		},
	} {
		for _, phrase := range where.want {
			if !strings.Contains(where.text, phrase) {
				t.Errorf("%s never says %q", where.name, phrase)
			}
		}
		previousAt := -1
		for i, phrase := range where.order {
			at := strings.Index(where.text, phrase)
			if at < 0 {
				t.Errorf("%s never says %q", where.name, phrase)
				break
			}
			if at < previousAt {
				t.Errorf("%s says %q before %q; the flow's steps have swapped", where.name, phrase, where.order[i-1])
			}
			previousAt = at
		}
	}

	// Part B left one sentence saying the old question still applied. It is
	// retired (verdict 3b), and must not come back beside the new flow.
	if strings.Contains(accountsReference, "Section 7's question still applies") {
		t.Error("the accounts reference still says section 7's question applies to a class")
	}
}
