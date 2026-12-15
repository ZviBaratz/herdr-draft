package create

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/ZviBaratz/herdr-draft/internal/agentopts"
	"github.com/ZviBaratz/herdr-draft/internal/policy"
)

// markdownTableRows is the body of the table whose header line starts with
// header: each row's cells, trimmed, without the empty ones outside the
// first and last pipe. It fails on a table with no rows, because every
// assertion over one would pass on nothing.
func markdownTableRows(t *testing.T, document, header string) [][]string {
	t.Helper()
	const headerAndRuleLines = 2
	tableLines := linesBetween(t, strings.Split(document, "\n"), header, "")
	var rows [][]string
	for lineIndex, line := range tableLines {
		if lineIndex < headerAndRuleLines {
			continue
		}
		if !strings.HasPrefix(line, "|") {
			break
		}
		cells := strings.Split(strings.Trim(strings.TrimSpace(line), "|"), "|")
		for cellIndex := range cells {
			cells[cellIndex] = strings.TrimSpace(cells[cellIndex])
		}
		rows = append(rows, cells)
	}
	if len(rows) == 0 {
		t.Fatalf("the table under %q has no rows -- every assertion on it would pass vacuously", header)
	}
	return rows
}

// The passages of the skill that name the exceptions.
const (
	coreExceptionStep        = "**3. On exit 6"
	coreExceptionStepEnd     = "**With no class**"
	accountsExceptionPassage = "**Exit 6** is a class"
	accountsExceptionEnd     = "**With no class, choose"
	exceptionBulletPrefix    = "- `"
	acceptPlaceholderInProse = "NAME"
	acceptedNameSeparator    = ","
)

// coreExceptionList is the parenthesised list in the core's step 3, which
// tells an agent what an exit 6 can be about before it has seen one.
var coreExceptionList = regexp.MustCompile(`stderr names each exception \(([^)]*)\)`)

// acceptFlagWithNames is `--accept` followed by what the skill passes it,
// wherever it stands: in a command, in prose, in a printed refusal.
var acceptFlagWithNames = regexp.MustCompile(`--accept ([A-Za-z][A-Za-z,-]*)`)

// TestSkillNamesEveryException holds the skill's exception names to
// policy.ExceptionNames (policy spec §7), in the three places it spells
// them. An agent decides what to put in its one question from these names,
// so a name the skill drops is an exception asked about with nothing to
// say, and one it invents is an `--accept` create refuses with exit 2.
func TestSkillNamesEveryException(t *testing.T) {
	exceptionNames := policy.ExceptionNames()

	// The core lists them, in the order the refusal prints them.
	coreStep := passageText(t, coreDocument, coreExceptionStep, coreExceptionStepEnd)
	listed := coreExceptionList.FindStringSubmatch(coreStep)
	if listed == nil {
		t.Fatalf("the core's step 3 no longer lists the exceptions after %q", "stderr names each exception (")
	}
	if listedNames := backticked(listed[1]); !slices.Equal(listedNames, exceptionNames) {
		t.Errorf("the core's step 3 lists the exceptions %v; create has %v", listedNames, exceptionNames)
	}

	// The accounts reference says what the question holds for each, one
	// bullet an exception.
	accountsPassage := linesBetween(t, strings.Split(renderedReference("accounts"), "\n"), accountsExceptionPassage, accountsExceptionEnd)
	var explainedNames []string
	for _, line := range accountsPassage {
		if !strings.HasPrefix(line, exceptionBulletPrefix) {
			continue
		}
		bulletNames := backticked(line)
		if len(bulletNames) == 0 {
			t.Fatalf("a bullet under exit 6 names nothing:\n  %s", line)
		}
		explainedNames = append(explainedNames, bulletNames[0])
	}
	for _, name := range exceptionNames {
		if !slices.Contains(explainedNames, name) {
			t.Errorf("the accounts reference never says what the question holds for the exception `%s`", name)
		}
	}
	for _, name := range explainedNames {
		if !policy.IsException(name) {
			t.Errorf("the accounts reference explains an exception `%s`, which create does not have", name)
		}
	}

	// Every `--accept` the skill spells out takes names create accepts.
	realNameCount := 0
	for _, accept := range acceptFlagWithNames.FindAllStringSubmatch(renderedSkill(), -1) {
		if accept[1] == acceptPlaceholderInProse {
			continue
		}
		for _, name := range strings.Split(accept[1], acceptedNameSeparator) {
			if name == "" {
				// A comma that ends a clause of prose, not a list.
				continue
			}
			realNameCount++
			if !policy.IsException(name) {
				t.Errorf("the skill writes %q, and `%s` is no exception: create refuses it", accept[0], name)
			}
		}
	}
	if realNameCount == 0 {
		t.Error("the skill never spells `--accept` with a real exception's name -- the loop above checked nothing")
	}
}

// TestSkillStatesTheFallbackTheSeatRuleTakes holds what the skill says a
// marked class starts on instead to policy.FallbackFor (policy spec §6), in
// the core and in both references that repeat it. The agent reports a
// fallback to the user after the create and is told it is not a failure, so
// a wrong model or effort here is a report that contradicts the pane.
func TestSkillStatesTheFallbackTheSeatRuleTakes(t *testing.T) {
	builtin := policy.Builtin()
	fallbackByFamily := map[string]policy.Fallback{}
	for _, name := range builtin.Names() {
		class, _ := builtin.Class(name)
		if fallback, isMarked := policy.FallbackFor(class.Options[agentopts.ModelOption]); isMarked {
			fallbackByFamily[fallback.Family] = fallback
		}
	}
	if len(fallbackByFamily) == 0 {
		t.Fatal("no built-in class starts a model with a fallback -- every assertion below would pass vacuously")
	}

	core := strings.Join(strings.Fields(renderedCore()), " ")
	accountsReference := strings.Join(strings.Fields(renderedReference("accounts")), " ")
	confirmReference := strings.Join(strings.Fields(renderedReference("confirm")), " ")
	for _, fallback := range fallbackByFamily {
		coreSentence := fmt.Sprintf("A %s class starts `%s` at `%s`", fallback.Family, fallback.Model, fallback.Effort)
		accountsSentence := fmt.Sprintf("anywhere else it starts %s at `%s`", fallback.Model, fallback.Effort)
		confirmSentence := fmt.Sprintf("when a %s class would start on %s", fallback.Family, fallback.Model)
		for _, stated := range []struct{ where, text, sentence string }{
			{"the core", core, coreSentence},
			{"the accounts reference", accountsReference, accountsSentence},
			{"the confirm reference", confirmReference, confirmSentence},
		} {
			if !strings.Contains(stated.text, stated.sentence) {
				t.Errorf("%s never says %q, which is the %s fallback policy.FallbackFor gives", stated.where, stated.sentence, fallback.Family)
			}
		}
	}
}

// The refusal the confirm reference shows: one account, one window, nearly
// out. These are the example's inputs. What it prints is create's.
const (
	refusalExamplePassage        = "**Exit 6: ask once.**"
	refusalExampleFenceOpen      = "```console"
	refusalExampleFenceClose     = "```"
	refusalExampleAccount        = "alpha-1"
	refusalExampleWindowLabel    = "7d"
	refusalExampleUtilizationPct = 96
)

// TestSkillQuotesTheRefusalAsCreatePrintsIt holds the refusal the confirm
// reference prints to refuseExceptions, byte for byte. The agent is told to
// put each reason in its question "word for word" and finds the reasons by
// this example's shape, so an example create does not print teaches it to
// look for a line that never comes.
func TestSkillQuotesTheRefusalAsCreatePrintsIt(t *testing.T) {
	nearlyOutWindow := []policy.UsageWindow{{Label: refusalExampleWindowLabel, UtilizationPct: refusalExampleUtilizationPct}}
	exception, isFired := policy.WindowException(refusalExampleAccount, nearlyOutWindow, "", "")
	if !isFired {
		t.Fatalf("a window at %d%% is no exception, so the reference's example is of nothing create prints", refusalExampleUtilizationPct)
	}
	var printed bytes.Buffer
	var noEarlierYes []policy.Acceptance
	if code := refuseExceptions(&printed, []policy.Exception{exception}, noEarlierYes, ""); code != ExitException {
		t.Fatalf("refuseExceptions returned %d, want %d", code, ExitException)
	}

	confirmLines := strings.Split(renderedReference("confirm"), "\n")
	exceptionPassage := linesBetween(t, confirmLines, refusalExamplePassage, "")
	fencedExample := linesBetween(t, exceptionPassage, refusalExampleFenceOpen, refusalExampleFenceClose)
	const fenceOpenLines = 1
	documented := strings.Join(fencedExample[fenceOpenLines:], "\n") + "\n"

	if documented != printed.String() {
		t.Errorf("the confirm reference's refusal is not what create prints.\nthe reference:\n%screate:\n%s", documented, printed.String())
	}
}

// The class table as the policy spec records it (§3), and as the skill
// prints it. The spec's table is the record of what each class is for: the
// code holds a class's options and no description.
const (
	policySpecFile             = "2026-12-12-spawn-policy-design.md"
	policySpecClassTableHeader = "| class | for | model | effort | mode |"
	policySpecClassCell        = 0
	policySpecDescriptionCell  = 1
	skillClassCell             = 0
	skillDescriptionCell       = 1
)

// classDescriptions reads a class table's description column: what each
// class it names is for.
func classDescriptions(t *testing.T, document, header string, classCell, descriptionCell int) map[string]string {
	t.Helper()
	descriptions := map[string]string{}
	for _, cells := range markdownTableRows(t, document, header) {
		if len(cells) <= max(classCell, descriptionCell) {
			t.Fatalf("a class table row is too short:\n  %s", strings.Join(cells, " | "))
		}
		names := backticked(cells[classCell])
		if len(names) != 1 {
			t.Fatalf("a class table row does not name one class:\n  %s", strings.Join(cells, " | "))
		}
		descriptions[names[0]] = cells[descriptionCell]
	}
	return descriptions
}

// TestSkillDescribesEachClassAsTheSpecDoes holds the skill's "the task"
// column to the policy spec's §3 table, in both directions. The column is
// all an agent has to pick a class by, with no question asked, and
// TestSkillClassTableMatchesThePolicy reads only the other one: #435's
// review gave `routine` the description of `critical` and the suite stayed
// green, which is every clear spec in one repository started on fable.
//
// It reads the spec, not a copy of the six descriptions, so the fact keeps
// one home: rewording a class in the skill is a change to what the class is
// for, and it is made where that is recorded.
func TestSkillDescribesEachClassAsTheSpecDoes(t *testing.T) {
	policySpecPath := filepath.Join("..", "..", "docs", "specs", policySpecFile)
	policySpec, err := os.ReadFile(policySpecPath)
	if err != nil {
		t.Fatalf("cannot read the policy spec: %v", err)
	}
	recorded := classDescriptions(t, string(policySpec), policySpecClassTableHeader, policySpecClassCell, policySpecDescriptionCell)
	printed := classDescriptions(t, renderedCore(), classTableHeader, skillClassCell, skillDescriptionCell)

	for name, description := range printed {
		recordedDescription, isRecorded := recorded[name]
		if !isRecorded {
			t.Errorf("the skill's table describes class `%s`, which the policy spec's §3 table does not hold", name)
			continue
		}
		if description != recordedDescription {
			t.Errorf("the skill says `%s` is for %q; the policy spec's §3 table says %q", name, description, recordedDescription)
		}
	}
	for name := range recorded {
		if _, isPrinted := printed[name]; !isPrinted {
			t.Errorf("the policy spec's §3 table holds class `%s` and the skill's table never describes it", name)
		}
	}
}
