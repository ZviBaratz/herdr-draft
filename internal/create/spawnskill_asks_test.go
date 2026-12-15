package create

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// coreDocument names the core where a pinned passage says which document it
// stands in. Any other name is a reference's topic.
const coreDocument = "core"

// The two rules of the core's section 5 that the class flow points at by
// section number, from the core and from the confirm reference.
const (
	probeRule           = "**Probe a launch you have not seen succeed**"
	modeWithNoClassRule = "**Permission mode follows who decides first:**"
)

// coreSectionHeading is a numbered section's heading in the core.
var coreSectionHeading = regexp.MustCompile(`^## (\d+)\. `)

// coreSectionHolding is the number of the core's section that holds rule. A
// sentence that sends its reader to "section 5" is right only while the rule
// it means still stands under that number.
func coreSectionHolding(t *testing.T, rule string) int {
	t.Helper()
	sectionNumber := 0
	var sectionWords []string
	sectionHoldsRule := func() bool { return strings.Contains(strings.Join(sectionWords, " "), rule) }
	for _, line := range strings.Split(renderedCore(), "\n") {
		heading := coreSectionHeading.FindStringSubmatch(line)
		if heading == nil {
			sectionWords = append(sectionWords, strings.Fields(line)...)
			continue
		}
		if sectionHoldsRule() {
			return sectionNumber
		}
		nextSectionNumber, err := strconv.Atoi(heading[1])
		if err != nil {
			t.Fatalf("the core's heading %q does not carry a section number: %v", line, err)
		}
		sectionNumber = nextSectionNumber
		sectionWords = nil
	}
	if sectionHoldsRule() {
		return sectionNumber
	}
	t.Fatalf("no section of the core holds the rule %q -- if it moved to a reference, move this test with it", rule)
	return 0
}

// passageText is one passage of a document as a single line, so a phrase the
// prose wraps still matches: the lines from the one starting with from, up to
// the next one starting with to.
func passageText(t *testing.T, document, from, to string) string {
	t.Helper()
	text := renderedCore()
	if document != coreDocument {
		text = renderedReference(document)
	}
	passageLines := linesBetween(t, strings.Split(text, "\n"), from, to)
	return strings.Join(strings.Fields(strings.Join(passageLines, " ")), " ")
}

// pinnedPhrase is one phrase a passage must hold, and what goes wrong
// without it.
type pinnedPhrase struct {
	// withoutIt is what an agent reading the passage does once the phrase is
	// cut, in the words a failure prints.
	withoutIt string
	phrase    string
}

// pinnedPassage is one passage of the skill and the phrases it must hold.
type pinnedPassage struct {
	name, document, from, to string
	// inOrder is the phrases, each after the one before it.
	inOrder []pinnedPhrase
}

// checkPinnedPassage fails for each phrase of passage that its text no longer
// holds, or holds out of order.
func checkPinnedPassage(t *testing.T, passage pinnedPassage) {
	t.Helper()
	text := passageText(t, passage.document, passage.from, passage.to)
	searchFrom := 0
	for _, pinned := range passage.inOrder {
		at := strings.Index(text[searchFrom:], pinned.phrase)
		if at >= 0 {
			searchFrom += at + len(pinned.phrase)
			continue
		}
		if strings.Contains(text, pinned.phrase) {
			t.Errorf("%s says %q out of its order; the steps have swapped", passage.name, pinned.phrase)
			continue
		}
		t.Errorf("%s no longer says %q: without it, %s", passage.name, pinned.phrase, pinned.withoutIt)
	}
}

// TestSkillAsksOnlyOnAnException pins the words that make the class flow
// "create on exit 0 with no question, ask on exit 6 before any `--accept`"
// (policy spec §8), in the core and in the two references that repeat it.
//
// None of these has a fact in the code to be held to: each is an instruction
// about a person, and the only thing that can hold it is its own wording.
// They are pinned because they are the cheapest sentences to cut. #435's
// review broke the prose one line at a time and nineteen breaks of twenty-eight
// left the suite green, these among them, while the core stood 9 bytes
// under its limit: the next rule added to it takes one of them, and
// "repeat the dry run with `--accept NAME`" reads as complete with its
// "Only on a yes" gone.
//
// Each phrase is looked for inside its own passage and in order, as
// TestSkillWeighsTheAccountUsage's are, because several occur twice in a
// document: "say so in the question" is also the usage rule's, and a pin on
// the whole text would be satisfied by the wrong one.
func TestSkillAsksOnlyOnAnException(t *testing.T) {
	probeSection := coreSectionHolding(t, probeRule)
	modeWithNoClassSection := coreSectionHolding(t, modeWithNoClassRule)
	coreProbePointer := fmt.Sprintf("after section %d's probe", probeSection)
	confirmProbePointer := fmt.Sprintf("Probe the launch first where section %d calls for it", probeSection)
	confirmModePointer := fmt.Sprintf(
		`Section %d's "who decides first" is for choosing a mode with no class; it does not pick the flag here.`,
		modeWithNoClassSection,
	)

	for _, passage := range []pinnedPassage{
		{
			name: "the core's step 2", document: coreDocument,
			from: "**2. On exit 0, create**", to: "**3. On exit 6",
			inOrder: []pinnedPhrase{
				{"it creates on an account it never saw launch", coreProbePointer},
				{"it asks the user to confirm a create the class already decided", "without `--dry-run`, with no confirmation."},
			},
		},
		{
			name: "the core's step 3", document: coreDocument,
			from: "**3. On exit 6", to: "**With no class**",
			inOrder: []pinnedPhrase{
				{"the question carries the agent's summary and no way to say no", "the reasons as printed, and go ahead or create nothing"},
				{"it passes `--accept` whatever the answer was", "Only on a yes, repeat the dry run with `--accept NAME`, then create with it."},
				{"a create that exits 6 is retried with `--accept` and no question", "The create can exit 6 too, and again after a yes: each is a new question."},
			},
		},
		{
			name: "the confirm reference's exit 0", document: "confirm",
			from: "**Exit 0: create.**", to: "**Exit 6: ask once.**",
			inOrder: []pinnedPhrase{
				{"it creates on an account it never saw launch", confirmProbePointer},
				{"it asks the user to confirm a create the class already decided", "and do not ask the user to confirm it."},
			},
		},
		{
			name: "the confirm reference's exit 6", document: "confirm",
			from: "**Exit 6: ask once.**", to: "**The create can exit 6 after a clean dry run.**",
			inOrder: []pinnedPhrase{
				{"it passes `--accept` whatever the answer was", "On a yes, repeat the dry run with each exception named"},
				{"a no is not said to end it", "On a no, create nothing."},
				{"one yes is taken for every exception that prints later", "A yes covers the exceptions it was asked about and no others"},
			},
		},
		{
			name: "the confirm reference's exit 6 from the create", document: "confirm",
			from: "**The create can exit 6 after a clean dry run.**", to: "**With nobody to ask",
			inOrder: []pinnedPhrase{
				{"a create that exits 6 is retried with `--accept` and no question", "Ask the same way."},
			},
		},
		{
			name: "the confirm reference's permission ceiling", document: "confirm",
			from: "**The permission ceiling still binds**", to: "An unknown class exits 2",
			inOrder: []pinnedPhrase{
				{"the no-class rule picks the mode beside a class, and can raise it", confirmModePointer},
			},
		},
		{
			name: "the accounts reference's exit 6", document: "accounts",
			from: "**Exit 6** is a class", to: "**With no class, choose",
			inOrder: []pinnedPhrase{
				{"it passes `--accept` whatever the answer was", "and only on a yes repeat the dry run, and then the create, with `--accept NAME`."},
				{"it offers a cheaper class for a full window, which changes the task", "A cheaper class is not one: the class is the task's."},
				{"an argument that stops the agent asking is accepted unremarked", "say so in the question itself."},
			},
		},
	} {
		checkPinnedPassage(t, passage)
	}
}

// The core's exit table, section 8: what each exit code means and what to
// do about it.
const (
	exitTableHeader     = "| exit | meaning | what to do |"
	exitTableCellCount  = 3
	exitTableCodeCell   = 0
	exitTableActionCell = 2
	acceptFlagAsWritten = "`--accept NAME`"
)

// askWord is the word "ask" on its own, so "unasked" and "task" do not count.
var askWord = regexp.MustCompile(`\bask\b`)

// TestSkillExitTableAsksBeforeItAccepts holds the exit table's row for a
// class exception to the flow above it. The table is where an agent looks
// with an exit code in hand, having read section 7 some time ago, and a row
// that says only "add `--accept NAME`" is the whole rule as far as that
// reader can tell.
func TestSkillExitTableAsksBeforeItAccepts(t *testing.T) {
	exceptionCode := strconv.Itoa(ExitException)
	for _, cells := range markdownTableRows(t, renderedCore(), exitTableHeader) {
		if len(cells) != exitTableCellCount {
			t.Fatalf("an exit table row is not exit | meaning | what to do:\n  %s", strings.Join(cells, " | "))
		}
		if strings.Trim(cells[exitTableCodeCell], "`") != exceptionCode {
			continue
		}
		action := cells[exitTableActionCell]
		asksAt := askWord.FindStringIndex(action)
		acceptsAt := strings.Index(action, acceptFlagAsWritten)
		if asksAt == nil {
			t.Errorf("the exit table's row for exit %s never says to ask: %q", exceptionCode, action)
			return
		}
		if acceptsAt < 0 {
			t.Errorf("the exit table's row for exit %s never names %s: %q", exceptionCode, acceptFlagAsWritten, action)
			return
		}
		if acceptsAt < asksAt[0] {
			t.Errorf("the exit table's row for exit %s names %s before it says to ask: %q", exceptionCode, acceptFlagAsWritten, action)
		}
		return
	}
	t.Fatalf("the exit table has no row for exit %s", exceptionCode)
}
