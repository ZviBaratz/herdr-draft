package create

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The one rule for a class beside `--no-worktree`, in the words both
// documents hold it in. It is one constant so the two cannot drift: the
// review of #435 found the core and the confirm reference telling a reader
// opposite things about this session's mode.
const noWorktreeBesideAClassRule = "With `--no-worktree`, pass `plan` beside it, or `manual` if it reports to you, unless the session has that checkout to itself (`skill placement`)."

// onOneLineOfWords is a document with every run of whitespace made one
// space, so a rule is found however its paragraph wraps.
func onOneLineOfWords(document string) string {
	return strings.Join(strings.Fields(document), " ")
}

// TestSkillHoldsTheRulesAClassLeaves pins what the review of #435 found a
// class left open (its findings 1 to 4 and 7), each where an agent reads
// it. Two of them are create's own now, a yes that names its account and a
// flag that never raises a class; the prose says what create does, and
// seat_test.go and class_test.go hold create to it.
func TestSkillHoldsTheRulesAClassLeaves(t *testing.T) {
	core := onOneLineOfWords(renderedCore())
	confirmReference := onOneLineOfWords(renderedReference("confirm"))
	accountsReference := onOneLineOfWords(renderedReference("accounts"))
	placementReference := onOneLineOfWords(renderedReference("placement"))

	for _, rule := range []struct{ name, document, text, want string }{
		// Finding 1: both dry runs named one account and both creates
		// billed another, and only two references said why.
		{"a class asks the picker", "the core", core, "With no `--account` a class asks the user's account picker"},
		{"the dry run's account is a dry pick", "the core", core, "`account` is then a dry pick, and the create can bill another"},
		{"the dry pick is probed, the create's account reported", "the accounts reference", accountsReference, "probe the dry pick, and report the account the create names"},
		{"an account a refusal names is probed", "the confirm reference", confirmReference, "probe it (section 5) before you repeat the command"},

		// Finding 2: a yes about one account's window let any account's
		// through.
		{"the yes is copied from stderr", "the core", core, "NAME is as stderr prints it: `window=ACCOUNT` covers that account alone."},
		{"a yes is about one account", "the confirm reference", confirmReference, "**A yes to `window` is about one account.**"},
		{"a second account is asked about", "the confirm reference", confirmReference, "ask about it, and on a yes pass the value stderr prints"},
		{"the question says what a yes buys", "the confirm reference", confirmReference, "Say in the question what a yes buys: that account's window is let through if the picker hands it out again, and the picker may still pick another."},
		// create prints every yes already passed beside the new one
		// (policy.AcceptValuesToRepeatWith), so the reader copies and never
		// has to choose between adding and replacing.
		{"the printed value is the whole one", "the confirm reference", confirmReference, "every yes you already passed, then the new one"},
		{"a later refusal is a new question", "the core", core, "The create can exit 6 too, and again after a yes: each is a new question."},
		{"a user's own account is theirs to pin", "the confirm reference", confirmReference, "An account the user names as their answer is theirs to pin"},
		// The fix that was not taken, and why: a pinned account skips the
		// picker's judgement, and fable starts where the picker said no.
		{"the account is not pinned to get past the picker", "the confirm reference", confirmReference, "Do not pin `--account` to hold the session to the account you asked about"},

		// Finding 3: one rule, the same in both documents.
		{"a class beside --no-worktree", "the core", core, noWorktreeBesideAClassRule},
		{"a class beside --no-worktree", "the confirm reference", confirmReference, noWorktreeBesideAClassRule},
		{"a class beside --no-worktree", "the accounts reference", accountsReference, "with a class or without one, unless the session has that checkout to itself"},
		{"a checkout of its own keeps the class's mode", "the placement reference", placementReference, "a class keeps its own mode there"},
		// The tabletop's reader had `plan` or `manual` and nothing to
		// choose by: who answers the session decides.
		{"plan is for a session the user is at", "the confirm reference", confirmReference, "`plan` is for a session the user will be at"},
		{"manual is for a session that reports to its spawner", "the confirm reference", confirmReference, "`manual` is for one that reports to you: it reads freely and stops at an edit"},
		// With no `[worker] mark_cmd` the flag is dropped, and a rule tied to the
		// flag then gave `plan` to a session nobody approves (row 3fr's finding 6).
		{"the mode follows who answers, not the flag", "the confirm reference", confirmReference, "a session that reports to you gets `manual` even where `--worker` was refused"},
		{"a manual session is briefed to read", "the confirm reference", confirmReference, "So tell it in its brief to work by reading and to leave its result as its last message, and tell the user what it cannot do."},
		{"an unattended class session gets a worktree", "the confirm reference", confirmReference, "A class session that has to run unattended therefore gets a worktree"},
		{"a user who refused a worktree is obeyed", "the confirm reference", confirmReference, "When the user said not to make one, do as they said"},

		// Finding 4: the ceiling's other half is create's.
		{"a flag never raises a class", "the confirm reference", confirmReference, "A flag beside a class lowers its mode and never raises it."},
		{"a refused flag is left off", "the confirm reference", confirmReference, "leave the flag off, and the class's own mode stands"},
		// The line names the one refusal it means. `create` also exits 2 on a
		// mode it does not take (`default`, `dontAsk`), and a caller that left
		// the flag off for that started a class in `auto`, above itself (row
		// 3fr's finding 1).
		{"a flag above the class is left off, and only that one", "the core", core, "With a class, unless `auto` is your mode, pass yours as `--permission-mode` beside it. If exit 2 calls it more permissive than the class's, leave it off."},
		{"a mode create does not take is manual", "the core", core, "If your mode is unknown, or not one `create` takes, assume `manual`."},
		{"a mode create does not take is manual", "the confirm reference", confirmReference, "leaving the flag off then would start the class in `auto`, above you, so pass `manual`"},
		{"a session below auto is reported as one that asks", "the confirm reference", confirmReference, "nobody answers a permission prompt for it"},

		// Finding 7: a reserved pick's reason names no window.
		{"a reserved pick names no window", "the accounts reference", accountsReference, "That second kind names no window."},

		// From the reviews of #437 and of the reaper: what the readers
		// guessed at, and what a routed repository needs.
		{"a stale copy does not stop the spawn", "the core", core, "When it says `stale`, carry on too, trusting `create --help` over this file"},
		{"the generated copy is never copied", "the core", core, "regenerate this file after an upgrade, never copy it."},
		{"a short prompt is a file too", "the confirm reference", confirmReference, "However short it is, **write it to a durable file first and pipe that in**"},
		{"the result reference says what to accept with", "the result reference", onOneLineOfWords(renderedReference("result")), "repeat the same command with the `--accept` value stderr prints"},
		{"a coordinator is not reaped", "the core", core, "never an orchestrator, a coordinator or a `/loop` session"},
		{"the account reported is the report's", "the core", core, "the report's `account` (if any)"},
		{"a branch follows the repository's rule", "the placement reference", placementReference, "pass a name that follows it"},
		{"a session that reports to you starts here", "the placement reference", placementReference, "pass `--machine local`, and `--account` where the user pins accounts"},
		{"the machine exception is still asked about", "the placement reference", placementReference, "asked about (section 7) and never accepted unasked"},
	} {
		if !strings.Contains(rule.text, rule.want) {
			t.Errorf("%s no longer holds the rule %q: want %q", rule.document, rule.name, rule.want)
		}
	}

	// The sentence the two documents disagreed through is gone from where it
	// said a flag beside a class always wins.
	if strings.Contains(confirmReference, "A flag beside a class wins.") {
		t.Error("the confirm reference still says a flag beside a class wins, with no word that it never raises the class's mode")
	}
}

// TestCoreNamesTheRefusalOfAFlagAboveTheClass holds the words the core
// tells an agent to leave its flag off for to the refusal that prints
// them, and keeps them out of the other exit 2 a mode can get. A caller
// whose own mode `create` does not take (`default`, `dontAsk`) must not
// read that refusal as the class's: with the flag left off, the class
// starts in `auto`, above the caller (row 3fr's finding 1).
func TestCoreNamesTheRefusalOfAFlagAboveTheClass(t *testing.T) {
	const wordsTheCoreNames = "more permissive than"
	if core := onOneLineOfWords(renderedCore()); !strings.Contains(core, "If exit 2 calls it "+wordsTheCoreNames+" the class's, leave it off.") {
		t.Fatalf("the core no longer ties leaving the flag off to a refusal that says %q", wordsTheCoreNames)
	}

	aboveTheClass := newHarness(t)
	writeConfig(t, aboveTheClass.env.ConfigDir, designAtPlan)
	if code := aboveTheClass.run("--title", "t", "--no-worktree", "--class", "design", "--permission-mode", "acceptEdits", "--dry-run"); code != ExitUsage {
		t.Fatalf("a flag above the class: exit = %d, want %d\nstderr: %s", code, ExitUsage, aboveTheClass.stderr)
	}
	if !strings.Contains(aboveTheClass.stderr.String(), wordsTheCoreNames+" class design's plan") {
		t.Errorf("create refuses a flag above the class without the words the core names (%q):\n%s", wordsTheCoreNames, aboveTheClass.stderr)
	}

	for _, modeCreateDoesNotTake := range []string{"default", "dontAsk", "bypassPermissions"} {
		notTaken := newHarness(t)
		code := notTaken.run("--title", "t", "--no-worktree", "--class", "routine", "--permission-mode", modeCreateDoesNotTake, "--dry-run")
		if code != ExitUsage {
			t.Errorf("--permission-mode %s: exit = %d, want %d\nstderr: %s", modeCreateDoesNotTake, code, ExitUsage, notTaken.stderr)
		}
		if strings.Contains(notTaken.stderr.String(), wordsTheCoreNames) {
			t.Errorf("--permission-mode %s is refused in the words the core tells an agent to leave its flag off for (%q):\n%s",
				modeCreateDoesNotTake, wordsTheCoreNames, notTaken.stderr)
		}
	}
}

// TestCoreAndCreateAgreeOnThePluginEnvironment holds section 2 of the core,
// and the setup reference behind it, to refuseUnusablePluginEnv. The core
// says a create without the exports is refused and that the refusal ends
// with the block's three assignments; the reference names the words each
// refusal is recognised by. A reworded refusal, or a block that sets
// something else, is an agent following one and reading the other.
func TestCoreAndCreateAgreeOnThePluginEnvironment(t *testing.T) {
	const (
		exportPrefix                = "export "
		coreSaysRefused             = "the create is refused, exit 2"
		someConfigDir, someStateDir = "/cfg", "/state"
	)
	core := renderedCore()
	setupReference := renderedReference("setup")
	if !strings.Contains(core, coreSaysRefused) {
		t.Errorf("the core no longer says %q of a create without the exports", coreSaysRefused)
	}

	var blockAssignments []string
	for _, line := range strings.Split(core, "\n") {
		if assignment, isExport := strings.CutPrefix(line, exportPrefix); isExport {
			blockAssignments = append(blockAssignments, assignment)
		}
	}
	const wantAssignments = 3
	if len(blockAssignments) != wantAssignments {
		t.Fatalf("the core's block exports %d variables, want %d: %q", len(blockAssignments), wantAssignments, blockAssignments)
	}

	for _, refused := range []struct {
		name string
		env  Env
		// recognisedBy is the words the setup reference names this refusal by.
		recognisedBy string
	}{
		{"nothing exported", Env{}, "not set"},
		{"another plugin's directories and no id", Env{ConfigDir: someConfigDir, StateDir: someStateDir}, "does not say whose it is"},
		{"another plugin's id", Env{PluginID: "someone.else", ConfigDir: someConfigDir, StateDir: someStateDir}, "belongs to plugin"},
	} {
		err := refuseUnusablePluginEnv(refused.env)
		if err == nil {
			t.Fatalf("%s: create no longer refuses, and the core says it does", refused.name)
		}
		for _, assignment := range blockAssignments {
			if !strings.Contains(err.Error(), assignment) {
				t.Errorf("%s: the refusal does not give the block's %q:\n%v", refused.name, assignment, err)
			}
		}
		if !strings.Contains(err.Error(), refused.recognisedBy) {
			t.Errorf("%s: the refusal no longer says %q:\n%v", refused.name, refused.recognisedBy, err)
		}
		if !strings.Contains(setupReference, "**"+refused.recognisedBy+"**") {
			t.Errorf("%s: the setup reference no longer names the refusal's words **%s**", refused.name, refused.recognisedBy)
		}
	}
}

// The class table docs/configuration.md prints for a person editing
// [policy], which nothing held to the spec's (the review of #436).
const (
	configurationDocFile          = "configuration.md"
	configurationClassTableHeader = "| class | for | model | effort | mode |"
)

// TestConfigurationDocClassTableMatchesTheSpec holds docs/configuration.md's
// class table to the policy spec's §3 table, row for row and cell for cell.
// The spec's table is the record, and TestSkillClassTableMatchesThePolicy
// with TestSkillDescribesEachClassAsTheSpecDoes hold the skill to it and to
// the code; this is the third copy, the one a person reads before changing a
// class.
func TestConfigurationDocClassTableMatchesTheSpec(t *testing.T) {
	docsDir := filepath.Join("..", "..", "docs")
	policySpec, err := os.ReadFile(filepath.Join(docsDir, "specs", policySpecFile))
	if err != nil {
		t.Fatalf("cannot read the policy spec: %v", err)
	}
	configurationDoc, err := os.ReadFile(filepath.Join(docsDir, configurationDocFile))
	if err != nil {
		t.Fatalf("cannot read docs/%s: %v", configurationDocFile, err)
	}

	rowsByClass := func(document, header string) map[string]string {
		rows := map[string]string{}
		for _, cells := range markdownTableRows(t, document, header) {
			rows[cells[policySpecClassCell]] = strings.Join(cells, " | ")
		}
		return rows
	}
	recorded := rowsByClass(string(policySpec), policySpecClassTableHeader)
	documented := rowsByClass(string(configurationDoc), configurationClassTableHeader)

	for class, documentedRow := range documented {
		recordedRow, isRecorded := recorded[class]
		if !isRecorded {
			t.Errorf("docs/%s lists class %s, which the policy spec's §3 table does not hold", configurationDocFile, class)
			continue
		}
		if documentedRow != recordedRow {
			t.Errorf("docs/%s and the policy spec's §3 table disagree about %s:\n  the document: %s\n  the spec:     %s", configurationDocFile, class, documentedRow, recordedRow)
		}
	}
	for class := range recorded {
		if _, isDocumented := documented[class]; !isDocumented {
			t.Errorf("the policy spec's §3 table holds class %s and docs/%s never lists it", class, configurationDocFile)
		}
	}
}
