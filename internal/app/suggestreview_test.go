package app

import (
	"context"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/ZviBaratz/herdr-draft/internal/config"
	"github.com/ZviBaratz/herdr-draft/internal/form"
	"github.com/ZviBaratz/herdr-draft/internal/picker"
	"github.com/ZviBaratz/herdr-draft/internal/suggest"
)

// These are review 1 of #418's second half (3b): each failed on a691d60.

// dirPicker picks alpha-1 for apiRepo and alpha-2 for anything else.
type dirPicker struct{}

func (dirPicker) Pick(_ context.Context, dir string, _ picker.Options) (picker.Result, error) {
	if dir == apiRepo {
		return picker.Result{Profile: "alpha-1", Tier: "Max"}, nil
	}
	return picker.Result{Profile: "alpha-2", Tier: "Max"}, nil
}

func suggestingFormWithPicker(t *testing.T, fake *fakeSuggest) Model {
	t.Helper()
	if fake.listed == nil {
		fake.listed = []suggest.Project{{Path: apiRepo}, {Path: webRepo}}
	}
	setup := testSetup{
		Suggest: fake,
		Clauth:  &fakeClauth{status: twoProfileStatus()}, ClauthStatus: twoProfileStatus(),
		Picker: dirPicker{},
		Config: config.Config{Clauth: config.ClauthConfig{Picker: "stub"}},
	}
	setup.Config.Suggest.Configured = true
	m := apiFormWith(t, setup)
	m.form.FocusByID("prompt")
	return typeInto(t, m, "the export button")
}

func askAndLand(t *testing.T, m Model) Model {
	t.Helper()
	m, askCmd := askNow(t, m)
	next, cmd := m.Update(answerOf(t, askCmd))
	return answerAll(t, next.(Model), cmd)
}

// R1: the landing moved the project and left the options row reading the
// same. The user then changes the model by hand: nothing of the suggestion
// is in that difference, and the row takes the mark.
func TestReview_OptionsChangedByHandAfterAMoveTakeTheMark(t *testing.T) {
	m := suggestingForm(t, &fakeSuggest{answers: []suggest.Answer{{Project: webRepo, Title: "Export button"}}})
	m = askAndLand(t, m)
	if slices.Contains(m.form.Marks(), "options") {
		t.Fatalf("setup: options already marked: %v (%q vs own %q)", m.form.Marks(), m.form.RowText("options"), m.landing.ownRows["options"])
	}
	m = pressKeys(t, m, "options", keyRight) // the model, by hand
	if m.form.RowText("options") == m.landing.ownRows["options"] {
		t.Fatalf("setup: the key changed nothing: %q", m.form.RowText("options"))
	}
	if slices.Contains(m.form.Marks(), "options") {
		t.Errorf("the options row reads %q, own %q: every difference is the user's, and it is marked", m.form.RowText("options"), m.landing.ownRows["options"])
	}
}

// R2: a pin made by hand after a moving landing, then a second landing on
// top: the account row names the user's own pin, and is marked.
func TestReview_APinByHandIsMarkedAfterASecondLanding(t *testing.T) {
	fake := &fakeSuggest{answers: []suggest.Answer{{Project: webRepo, Title: "Export button"}, {Project: webRepo, Title: "Export button"}}}
	m := suggestingFormWithPicker(t, fake)
	t.Logf("own account row: %q", m.form.RowText("account"))
	m = askAndLand(t, m)
	t.Logf("after landing 1: account %q, marks %v", m.form.RowText("account"), m.form.Marks())

	// Pin alpha-2 by hand: down the list to it and enter.
	m.form.FocusByID("account")
	for i := 0; i < 6 && m.account.Pin() != "alpha-2"; i++ {
		m = press(t, m, keyDown)
		m = press(t, m, key(tea.KeyEnter, 0))
		m.form.FocusByID("account")
	}
	t.Logf("after pin: marks %v placement %q", m.form.Marks(), m.form.RowText("placement"))
	if m.account.Pin() != "alpha-2" {
		t.Fatalf("setup: pin %q", m.account.Pin())
	}
	if slices.Contains(m.form.Marks(), accountRowID) {
		t.Fatalf("setup: the pin is marked after landing 1: %q", m.form.RowText("account"))
	}
	m.form.FocusByID("prompt")
	m = typeInto(t, m, " again")
	m = askAndLand(t, m)
	if !m.landing.active {
		t.Fatalf("setup: second landing did not land: %q", m.form.FooterStatus())
	}
	t.Logf("placement now %q own %q changedSince %v", m.form.RowText("placement"), m.landing.ownRows["placement"], m.landing.placementChangedSince)
	t.Logf("after landing 2: account %q, own %q, marks %v", m.form.RowText("account"), m.landing.ownRows[accountRowID], m.form.Marks())
	if slices.Contains(m.form.Marks(), accountRowID) {
		t.Errorf("the account row is the user's own pin %q and carries the mark", m.form.RowText("account"))
	}
}

// R3: ⌃G undo is offered while a create is held, when ⌃G says
// `waiting to create`.
func TestReview_UndoHintWhileACreateIsHeld(t *testing.T) {
	m := landedForm(t, &fakeSuggest{answers: []suggest.Answer{{Project: apiRepo, Title: "Export button"}}})
	m.ask.landedAt = m.ask.landedAt.AddDate(0, 0, -1) // past the guard
	// Move the project by hand so the create holds on its check.
	m.form.FocusByID("title")
	checks := chooseProject(t, &m, webRepo)
	_ = checks
	m.form.FocusByID("prompt")
	m = m.updateModel(t, form.SubmitMsg{})
	t.Logf("held %v resolving %v submitting %v landing %v", m.submitHeld, m.submitResolving, m.submitting, m.landing.active)
	if !m.createHeld() {
		t.Fatal("setup: the create is not held")
	}
	line := drawnFooter(m, 101, 30)
	m2, _ := askNow(t, m)
	if strings.Contains(line, "⌃G undo") && m2.form.FooterStatus() == waitingToCreateLine {
		t.Errorf("the footer offers ⌃G undo (%q) and ⌃G says %q", line, m2.form.FooterStatus())
	}
}

func (m Model) updateModel(t *testing.T, msg tea.Msg) Model {
	t.Helper()
	next, _ := m.Update(msg)
	return next.(Model)
}

// R4: the own form's account row captured while its picker had not answered.
func TestReview_AccountCapturedBeforeItsPickerAnswered(t *testing.T) {
	fake := &fakeSuggest{answers: []suggest.Answer{{Project: apiRepo, Model: "opus", Effort: "high"}}}
	m := suggestingFormWithPicker(t, fake)
	// The user changes the effort by hand: the preview is asked again and
	// has not answered when the suggestion lands.
	m = pressKeys(t, m, "options", keyDown, keyRight)
	m.form.FocusByID("prompt")
	t.Logf("own account row before the landing: %q", m.form.RowText("account"))
	m, askCmd := askNow(t, m)
	next, cmd := m.Update(answerOf(t, askCmd))
	m = next.(Model)
	t.Logf("landed own %q, now %q", m.landing.ownRows[accountRowID], m.form.RowText("account"))
	m = answerAll(t, m, cmd)
	if slices.Contains(m.form.Marks(), accountRowID) {
		t.Errorf("the account row names alpha-1, as the own form does for apiRepo, and is marked: %q", m.form.RowText("account"))
	}
}

// R5: a second landing on top of a moving first captures the own rows before
// the derived rows (inertness) have followed the form put back.
func TestReview_SecondLandingCapturesTheOwnRowsAsUndoWouldLeaveThem(t *testing.T) {
	fake := &fakeSuggest{answers: []suggest.Answer{{Project: webRepo, Title: "Export button"}, {Project: webRepo, Title: "Export button"}}}
	m := suggestingForm(t, fake)
	m = askAndLand(t, m)
	first := m.landing.ownRows
	m.form.FocusByID("prompt")
	m = typeInto(t, m, " again")
	m = askAndLand(t, m)
	second := m.landing.ownRows
	t.Logf("marks after landing 2: %v", m.form.Marks())
	for _, id := range m.form.SectionIDs() {
		if id == "prompt" {
			continue
		}
		if first[id] != second[id] {
			t.Errorf("row %s: own at landing 1 %q, at landing 2 %q", id, first[id], second[id])
		}
	}
	if !slices.Contains(m.form.Marks(), "placement") {
		t.Errorf("placement reads %q, own form %q, and is not marked", m.form.RowText("placement"), first["placement"])
	}
}

// R6: an answer that goes back to the own project: nothing reads differently
// from the own form but the title.
func TestReview_BackToMarksOnlyWhatDiffers(t *testing.T) {
	fake := &fakeSuggest{answers: []suggest.Answer{planWeb, {Project: apiRepo, Title: "Second"}}, projectMap: suggest.Map{IsFound: true}}
	m := suggestingForm(t, fake)
	own := map[string]string{}
	for _, id := range m.form.SectionIDs() {
		own[id] = m.form.RowText(id)
	}
	m = askAndLand(t, m)
	m.form.FocusByID("prompt")
	m = typeInto(t, m, " again")
	m = askAndLand(t, m)
	t.Logf("line %q", m.form.FooterStatus())
	for _, id := range m.form.Marks() {
		if id == "prompt" {
			continue
		}
		if m.form.RowText(id) == own[id] {
			t.Errorf("row %s is marked and reads as the own form did: %q", id, own[id])
		}
	}
	t.Logf("marks %v", m.form.Marks())
}

func TestReview_NarrowKeepsTheName(t *testing.T) {
	m := landedForm(t, &fakeSuggest{answers: []suggest.Answer{webWithReason}})
	m.form.SetFooterStatus(landedLineRungs(landedMoved, "~/src/billing-web", "export is its invoice page", landedUndoKey))
	if line := drawnFooter(m, 57, 24); !strings.Contains(line, "billing-web") {
		t.Errorf("at 57 cells the line is %q: the project moved to lost its name", line)
	}
}

// R7: options suggested for claude, then the agent changed by hand.
func TestReview_AgentChangedByHandAfterSuggestedOptions(t *testing.T) {
	fake := &fakeSuggest{answers: []suggest.Answer{{Project: apiRepo, Model: "opus", Effort: "high"}}}
	m := suggestingFormWithPicker(t, fake)
	m = askAndLand(t, m)
	t.Logf("landed marks %v", m.form.Marks())
	m = pressKeys(t, m, "agent", keyRight)
	m = answerAll(t, m)
	t.Logf("agent %q touched %v; options %q (own %q); account %q (own %q); marks %v",
		m.agent.Value(), m.agentTouched, m.form.RowText("options"), m.landing.ownRows["options"],
		m.form.RowText("account"), m.landing.ownRows["account"], m.form.Marks())
	for _, id := range []string{"options", accountRowID} {
		if slices.Contains(m.form.Marks(), id) {
			t.Errorf("%s is marked after the agent was changed by hand: %q", id, m.form.RowText(id))
		}
	}
}

// R8a: after a back-to landing, focusing the project row marks it.
func TestReview_BackToThenFocusTheProject(t *testing.T) {
	fake := &fakeSuggest{answers: []suggest.Answer{planWeb, {Project: apiRepo, Title: "Second"}}, projectMap: suggest.Map{IsFound: true}}
	m := suggestingForm(t, fake)
	m = askAndLand(t, m)
	m.form.FocusByID("prompt")
	m = typeInto(t, m, " again")
	m = askAndLand(t, m)
	m = press(t, m, key(tea.KeyTab, 0))
	for m.form.FocusedID() != "dir" {
		m = press(t, m, key(tea.KeyTab, 0))
	}
	if slices.Contains(m.form.Marks(), "dir") {
		t.Errorf("the project row is back on the own project and its panel says suggested: marks %v", m.form.Marks())
	}
}

// R8b: ⌃G with the project row focused, the landing moves it: the focused
// row's panel does not say suggested.
func TestReview_MovedWithTheProjectRowFocused(t *testing.T) {
	m := suggestingForm(t, &fakeSuggest{answers: []suggest.Answer{webWithReason}})
	m.form.FocusByID("dir")
	m = askAndLand(t, m)
	if m.dir.Value() != webRepo || m.form.FocusedID() != "dir" {
		t.Fatalf("setup: %q focused %q", m.dir.Value(), m.form.FocusedID())
	}
	if !slices.Contains(m.form.Marks(), "dir") {
		t.Errorf("the project moved under the focused row, and it is not marked: marks %v", m.form.Marks())
	}
}
