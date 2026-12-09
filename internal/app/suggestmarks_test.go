package app

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ZviBaratz/herdr-draft/internal/config"
	"github.com/ZviBaratz/herdr-draft/internal/form"
	"github.com/ZviBaratz/herdr-draft/internal/herdrc"
	"github.com/ZviBaratz/herdr-draft/internal/suggest"
)

// These pin #418's second half: the marks, the line after a landing, and
// what ⌃G offers on the prompt (suggest spec §9.4, §9.5, §9.7).

// webWithReason moves to webRepo with a reason, a title and a model.
var webWithReason = suggest.Answer{Project: webRepo, Title: "Export button", Model: "opus", PlanFirst: true, Reason: "export is its invoice page"}

// landedForm is suggestingForm with answer landed and every check it
// scheduled answered.
func landedForm(t *testing.T, fake *fakeSuggest) Model {
	t.Helper()
	m := suggestingForm(t, fake)
	m, askCmd := askNow(t, m)
	next, cmd := m.Update(answerOf(t, askCmd))
	m = answerAll(t, next.(Model), cmd)
	if !m.landing.active {
		t.Fatalf("setup: nothing landed, the footer says %q", m.form.FooterStatus())
	}
	return m
}

// drawnFooter is the footer as drawn at width, without style.
func drawnFooter(m Model, w, h int) string {
	lines := strings.Split(ansi.Strip(m.form.ViewAt(w, h)), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.Contains(lines[i], "create") {
			return lines[i]
		}
	}
	return ""
}

// --- the mark (suggest spec §9.4) -------------------------------------------

func TestMarks_ALandingMarksEveryRowThatReadsDifferently(t *testing.T) {
	m := landedForm(t, &fakeSuggest{answers: []suggest.Answer{webWithReason}})
	// The agent is claude in both projects, so its row reads the same; the
	// prompt is never the suggestion's.
	want := []string{"title", "dir", "worktree", "placement", "options"}
	if got := m.form.Marks(); !slices.Equal(got, want) {
		t.Errorf("marked %v, want %v", got, want)
	}
	m.form.FocusByID("prompt")
	screen := ansi.Strip(m.form.ViewAt(101, 30))
	for _, row := range []string{"✦ title", "✦ project", "✦ options", "  agent", "▌ prompt"} {
		if !strings.Contains(screen, row) {
			t.Errorf("the screen has no %q:\n%s", row, screen)
		}
	}
}

func TestMarks_ARowKeepsItsMarkWhileAnyOfTheSuggestionIsLeftInIt(t *testing.T) {
	stay := suggest.Answer{Model: "opus", Effort: "high"}
	m := landedForm(t, &fakeSuggest{answers: []suggest.Answer{stay}})
	if !slices.Contains(m.form.Marks(), "options") {
		t.Fatalf("setup: marks %v", m.form.Marks())
	}
	m = pressKeys(t, m, "options", keyDown, keyRight) // The effort is now yours.
	if !slices.Contains(m.form.Marks(), "options") {
		t.Error("the model is still the suggestion's, and the options row lost its mark")
	}
	m = pressKeys(t, m, "options", key(tea.KeyUp, 0), keyRight) // And the model.
	if slices.Contains(m.form.Marks(), "options") {
		t.Errorf("nothing of the suggestion is left in the options row, and it is marked: %q", m.form.RowText("options"))
	}
}

// The placement row follows the worktree toggle: a worktree gets its own
// space. A suggestion that turns the worktree on in the same project changes
// it, and no answer names it.
func TestMarks_ARowThatFollowsASuggestedValueIsMarked(t *testing.T) {
	stay := suggest.Answer{Project: apiRepo, Worktree: ptrBool(true)}
	m := landedForm(t, &fakeSuggest{answers: []suggest.Answer{stay}})
	if m.dir.Value() != apiRepo || !m.worktreeIsSuggested() {
		t.Fatalf("setup: on %q, worktree suggested %v", m.dir.Value(), m.worktreeIsSuggested())
	}
	want := []string{"worktree", "placement"}
	if got := m.form.Marks(); !slices.Equal(got, want) {
		t.Errorf("marked %v, want %v: placement reads %q", got, want, m.form.RowText("placement"))
	}
}

func TestMarks_UndoTakesEveryMarkOff(t *testing.T) {
	m := landedForm(t, &fakeSuggest{answers: []suggest.Answer{webWithReason}})
	m, cmd := askNow(t, m)
	m = answerAll(t, m, cmd)
	if m.landing.active || len(m.form.Marks()) != 0 {
		t.Errorf("landing %v, marks %v after an undo", m.landing.active, m.form.Marks())
	}
}

func TestMarks_AFocusedRowSaysSuggestedInItsPanelInstead(t *testing.T) {
	m := landedForm(t, &fakeSuggest{answers: []suggest.Answer{webWithReason}})
	m.form.FocusByID("title")
	screen := ansi.Strip(m.form.ViewAt(101, 30))
	if !strings.Contains(screen, "▌ title") || strings.Contains(screen, "✦ title") {
		t.Errorf("the focus bar does not have the title's cell:\n%s", screen)
	}
	if !strings.Contains(screen, "  suggested") {
		t.Errorf("the title's panel does not say it is suggested:\n%s", screen)
	}
	m.form.FocusByID("agent") // Not marked: it reads the same.
	if strings.Contains(ansi.Strip(m.form.ViewAt(101, 30)), "  suggested") {
		t.Error("a row the suggestion did not change says it is suggested")
	}
}

func TestMarks_TheAccountRowIsComparedByTheAccountItNames(t *testing.T) {
	cases := []struct {
		name, now, own string
		want           bool
	}{
		{"a usage figure moved", "personal · Max · 5h 40%", "personal · Max · 5h 3%", false},
		{"another account", "auto → work · Max", "auto → personal · Max", true},
		{"the picker has not answered", "auto · checking…", "auto → personal · Max", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := accountReadsDifferently(c.now, c.own); got != c.want {
				t.Errorf("accountReadsDifferently(%q, %q) = %v, want %v", c.now, c.own, got, c.want)
			}
		})
	}
}

// --- the line (suggest spec §9.5) -------------------------------------------

func TestLine_EachForm(t *testing.T) {
	found := suggest.Map{IsFound: true}
	cases := []struct {
		name    string
		answers []suggest.Answer
		asks    int
		mapped  suggest.Map
		want    string
	}{
		{"moved", []suggest.Answer{webWithReason}, 1, found,
			`✦ moved to /repo-web · "export is its invoice page" · ⌃G undo`},
		{"stays", []suggest.Answer{{Project: apiRepo, Title: "Export button"}}, 1, found,
			"✦ stays in /repo-api · ⌃G undo"},
		{"no project stands out", []suggest.Answer{{Title: "Export button"}}, 1, found,
			"✦ no project stands out, so it stays /repo-api · ⌃G undo"},
		{"no map yet", []suggest.Answer{{Title: "Export button"}}, 1, suggest.Map{},
			"✦ no project map yet, so it stays /repo-api · ⌃G undo"},
		{"back", []suggest.Answer{planWeb, {Project: apiRepo, Title: "Second"}}, 2, found,
			"✦ back to /repo-api · ⌃G undo"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := landedForm(t, &fakeSuggest{answers: c.answers, projectMap: c.mapped})
			for range c.asks - 1 {
				// A second ask about another prompt: ⌃G asks rather than undoes.
				m.form.FocusByID("prompt")
				m = typeInto(t, m, " again")
				var askCmd tea.Cmd
				m, askCmd = askNow(t, m)
				next, cmd := m.Update(answerOf(t, askCmd))
				m = answerAll(t, next.(Model), cmd)
			}
			if got := m.form.FooterStatus(); got != c.want {
				t.Errorf("the line is %q, want %q", got, c.want)
			}
		})
	}
}

func TestLine_EditedDuringTheWaitOffersToAskAgain(t *testing.T) {
	m := suggestingForm(t, &fakeSuggest{answers: []suggest.Answer{webWithReason}})
	m, askCmd := askNow(t, m)
	m = typeInto(t, m, " please")
	m = update(t, m, answerOf(t, askCmd))
	if got := m.form.FooterStatus(); !strings.HasSuffix(got, " · ⌃G suggest again") {
		t.Errorf("the line is %q, want it to offer ⌃G suggest again", got)
	}
}

func TestLine_ShortensInANarrowPopup(t *testing.T) {
	status := landedLineRungs(landedMoved, "~/src/billing-web", "export is its invoice page", landedUndoKey)
	want := []string{
		`✦ moved to ~/src/billing-web · "export is its invoice page" · ⌃G undo`,
		"✦ moved to ~/src/billing-web · ⌃G undo",
		"✦ moved to …/src/billing-web · ⌃G undo",
		"✦ moved to …/billing-web · ⌃G undo",
		"✦ …/billing-web · ⌃G undo",
	}
	if !slices.Equal(status.Rungs, want) || status.Tail != "…/billing-web · ⌃G undo" {
		t.Errorf("rungs %q, tail %q\nwant %q", status.Rungs, status.Tail, want)
	}
	stays := landedLineRungs(landedNoneStandsOut, "~/src/acme-api", "", landedUndoKey)
	if last := stays.Rungs[len(stays.Rungs)-1]; last != "✦ no project stands out · ⌃G undo" || stays.Tail != " · ⌃G undo" {
		t.Errorf("the narrowest no-project line is %q, tail %q: `so it stays …` goes whole", last, stays.Tail)
	}
}

func TestLine_TheNarrowestStillKeepsUndo(t *testing.T) {
	m := landedForm(t, &fakeSuggest{answers: []suggest.Answer{webWithReason}})
	m.form.SetFooterStatus(landedLineRungs(landedMoved, "~/a-very-long-directory-name-indeed", "", landedUndoKey))
	// The name and ⌃G undo do not fit together: the line is cut from its
	// left, as a path is, and both ends of what matters stay.
	line := drawnFooter(m, 57, 18)
	if !strings.Contains(line, "name-indeed · ⌃G undo") {
		t.Errorf("at 57 cells the line is %q: want it cut from its left", line)
	}
	m.form.SetFooterStatus(landedLineRungs(landedStays, "~/src/acme-api", "a reason long enough to need cutting at this width", landedUndoKey))
	// A project it stays in has no name to keep: cut at its end, ⌃G undo kept.
	if line := drawnFooter(m, 57, 18); !strings.Contains(line, "✦ stays in …/acme") || !strings.Contains(line, "… · ⌃G undo") {
		t.Errorf("at 57 cells a stays line is %q", line)
	}
}

func TestLine_StaysWhileAnswersArriveAndGoesWhenARowChanges(t *testing.T) {
	m := suggestingForm(t, &fakeSuggest{answers: []suggest.Answer{{Project: apiRepo, Title: "Export button", Worktree: ptrBool(true)}}})
	m.form.FocusByID("worktree")
	m, askCmd := askNow(t, m)
	next, cmd := m.Update(answerOf(t, askCmd))
	// The base list and the checks the landing scheduled change rows by
	// themselves.
	m = answerAll(t, next.(Model), cmd)
	if m.ask.line != lineLanded {
		t.Fatalf("the line did not outlast the answers the landing asked for: %q", m.form.FooterStatus())
	}
	before := m.form.RowText("worktree")
	m = press(t, m, keyRight)
	if m.form.RowText("worktree") == before || m.form.FocusedID() != "worktree" {
		t.Fatalf("setup: the key did not change the worktree row in place (%q)", m.form.RowText("worktree"))
	}
	if m.form.FooterStatus() != "" {
		t.Errorf("a row changed by hand left the line up: %q", m.form.FooterStatus())
	}
}

func TestLine_AnIssueChosenAfterALandingEndsIt(t *testing.T) {
	m := landedForm(t, &fakeSuggest{answers: []suggest.Answer{webWithReason}})
	issues := frameIssues()
	m = update(t, m, form.IssueChosenMsg{Issue: &issues[0]})
	if m.form.FooterStatus() != "" {
		t.Errorf("an issue replaced the prompt and the line still says %q", m.form.FooterStatus())
	}
}

func TestLine_ThePromptOffersUndoOnceTheLineIsGone(t *testing.T) {
	m := landedForm(t, &fakeSuggest{answers: []suggest.Answer{webWithReason}})
	m = press(t, m, key(tea.KeyTab, tea.ModShift)) // To the title, and back.
	m = press(t, m, key(tea.KeyTab, 0))
	if m.form.FocusedID() != "prompt" || m.form.FooterStatus() != "" {
		t.Fatalf("setup: on %q, the line says %q", m.form.FocusedID(), m.form.FooterStatus())
	}
	if line := drawnFooter(m, 101, 30); !strings.Contains(line, "⌃G undo") {
		t.Errorf("the prompt's hints are %q, want ⌃G undo among them", line)
	}
	m = typeInto(t, m, "!")
	if line := drawnFooter(m, 101, 30); !strings.Contains(line, "⌃G suggest") {
		t.Errorf("after an edit the prompt's hints are %q, want ⌃G suggest", line)
	}
}

// --- review 3 of #418's first half, L1 --------------------------------------

// A line that lasts until the next key outlasts what is not a key: a wheel,
// a click, a host colour's reply.
func TestLine_AFailureOutlastsWhatIsNotAKey(t *testing.T) {
	m := suggestingForm(t, &fakeSuggest{err: suggest.ErrNotJSON})
	m, askCmd := askNow(t, m)
	m = update(t, m, answerOf(t, askCmd))
	want := failedLinePrefix + suggest.ErrNotJSON.Error()
	m = update(t, m, tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	if m.form.FooterStatus() != want {
		t.Errorf("after a wheel the footer says %q, want %q", m.form.FooterStatus(), want)
	}
	m = press(t, m, keyRight)
	if m.form.FooterStatus() != "" {
		t.Error("the failure outlived the next key")
	}
}

// The question's project is webRepo and the answer lands in webLane, a
// checkout of it: the two share a key, so the worktree choice goes with it.
func TestAsk_AWorktreeChoiceFollowsTheProjectIntoItsCheckout(t *testing.T) {
	m := suggestingForm(t, &fakeSuggest{answers: []suggest.Answer{{Title: "Export button", Worktree: ptrBool(false)}}})
	m = answerAll(t, m, chooseProject(t, &m, webRepo)...)
	m, askCmd := askNow(t, m)
	m = answerAll(t, m, chooseProject(t, &m, webLane)...)
	if !m.worktree.On() {
		t.Fatal("setup: webRepo's own default is on, and the toggle is off")
	}
	next, cmd := m.Update(answerOf(t, askCmd))
	m = answerAll(t, next.(Model), cmd)
	if m.worktree.On() || !m.worktreeIsSuggested() {
		t.Errorf("worktree %v, suggested %v: want the choice made for webRepo in its checkout", m.worktree.On(), m.worktreeIsSuggested())
	}
}

// Undo would move the row back to a project whose check never answered: no
// key is known for it, whatever key the form last held.
//
// No sequence of keys found so far leaves a key behind on such a project (a
// clear resets it with the row), so the stale key is put there by hand. The
// rule is what ownProjectKey states, and this keeps it stated.
func TestAsk_AnOwnProjectNeverCheckedLendsNoKeyAfterALanding(t *testing.T) {
	m := newTestModel(t, testSetup{Git: suggestionGit(), Ctx: herdrc.Context{WorkspaceCwd: apiRepo}})
	m, _ = land(t, m, moveTo(m, webRepo))
	if m.landing.own.projectAnswered || !m.undoMovesProject() {
		t.Fatalf("setup: own project answered %v, undo moves it %v", m.landing.own.projectAnswered, m.undoMovesProject())
	}
	m.landing.own.projectKey = webRepo
	if got := m.ownProjectKey(); got != "" {
		t.Errorf("ownProjectKey = %q, want none: apiRepo was never checked", got)
	}
}

// --- review 3 of #417 --------------------------------------------------------

// The list asked for by a landing that goes back to the own project can fail.
func TestUndo_GivesBackTheBaseListThatWasThere(t *testing.T) {
	git := suggestionGit()
	git.listBranchesResult = []string{"develop", "main"}
	git.currentBranchResult = "trunk"
	m := apiFormWith(t, testSetup{Git: git})
	m.projects = memoryFor(map[string]config.ProjectDefaults{apiRepo: {Worktree: ptrBool(true)}})
	m = answerAll(t, m, m.scheduleDirCheck(apiRepo))
	m = answerAll(t, m, m.scheduleBaseCheck(apiRepo))
	if !m.worktree.On() {
		t.Fatal("setup: the worktree is off, so its row does not name the base")
	}
	before := frames(t, m)

	m, cmd := land(t, m, moveTo(m, webRepo))
	m = answerAll(t, m, cmd)
	m, _ = land(t, m, suggestion{project: apiRepo, projectKey: apiRepo, title: "Back"})
	m = update(t, m, baseResultMsg{req: request{version: m.reqs.base, key: apiRepo}, err: true})
	m, cmd = m.undoSuggestion()
	m = answerAll(t, m, cmd)
	assertFrames(t, frames(t, m), before)
}

// Text in the project's filter makes the project the user's without moving
// the row. The base check that gave up was still the suggestion's.
func TestUndo_AsksAgainWithAFilterTyped(t *testing.T) {
	m := apiForm(t)
	m, cmd := land(t, m, moveTo(m, webRepo))
	m = answerAll(t, m, cmd)
	m, _ = land(t, m, suggestion{project: apiRepo, projectKey: apiRepo, worktree: ptrBool(true)})
	m = update(t, m, baseSettledMsg{version: m.reqs.baseSettle, timedOut: true})
	m = pressKeys(t, m, "dir", rn('a'))
	if m.dir.Value() != apiRepo || !m.baseUnknown() {
		t.Fatalf("setup: the row is on %q, base unknown %v", m.dir.Value(), m.baseUnknown())
	}
	m, cmd = m.undoSuggestion()
	m = answerAll(t, m, cmd)
	if m.baseUnknown() || m.baseSettlePending() {
		t.Errorf("base unknown %v, being checked %v: a create is refused over a check only the suggestion asked for", m.baseUnknown(), m.baseSettlePending())
	}
}

// --- frames (suggest spec §15) ----------------------------------------------

func TestSuggestFrames(t *testing.T) {
	t.Run("waiting", func(t *testing.T) {
		m := suggestingForm(t, holdingSuggest(webWithReason))
		m, _ = askNow(t, m)
		assertAppFrame(t, "suggest-waiting-101x30", m, 101, 30)
	})
	t.Run("landed", func(t *testing.T) {
		m := landedForm(t, &fakeSuggest{answers: []suggest.Answer{webWithReason}})
		assertAppFrame(t, "suggest-landed-101x30", m, 101, 30)
		assertAppFrame(t, "suggest-landed-80x24", m, 80, 24)
		for m.form.FocusedID() != "options" {
			m = press(t, m, key(tea.KeyTab, 0)) // As the user would: the line goes.
		}
		assertAppFrame(t, "suggest-landed-focused-101x30", m, 101, 30)
	})
	t.Run("no project", func(t *testing.T) {
		m := landedForm(t, &fakeSuggest{answers: []suggest.Answer{{Title: "Export button"}}, projectMap: suggest.Map{IsFound: true}})
		assertAppFrame(t, "suggest-no-project-101x30", m, 101, 30)
	})
	t.Run("failed", func(t *testing.T) {
		m := suggestingForm(t, &fakeSuggest{err: suggest.ErrNotJSON})
		m, askCmd := askNow(t, m)
		m = update(t, m, answerOf(t, askCmd))
		assertAppFrame(t, "suggest-failed-101x30", m, 101, 30)
	})
	t.Run("refused by the guard", func(t *testing.T) {
		m := landedForm(t, &fakeSuggest{answers: []suggest.Answer{webWithReason}})
		m = update(t, m, form.SubmitMsg{})
		if m.submitting || m.form.FooterStatus() != justSuggestedLine {
			t.Fatalf("setup: submitting %v, the footer says %q", m.submitting, m.form.FooterStatus())
		}
		assertAppFrame(t, "suggest-refused-101x30", m, 101, 30)
	})
}
