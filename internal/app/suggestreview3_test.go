package app

// These are review 3 of #418's second half (3b).

import (
	"context"
	"slices"
	"testing"

	"github.com/ZviBaratz/herdr-draft/internal/config"
	"github.com/ZviBaratz/herdr-draft/internal/form"
	"github.com/ZviBaratz/herdr-draft/internal/picker"
	"github.com/ZviBaratz/herdr-draft/internal/suggest"
)

// modelPicker answers by directory while no model is set, and alpha-2
// everywhere once one is.
type modelPicker struct{}

func (modelPicker) Pick(_ context.Context, dir string, o picker.Options) (picker.Result, error) {
	if o.Model == "" && dir == apiRepo {
		return picker.Result{Profile: "alpha-1", Tier: "Max"}, nil
	}
	return picker.Result{Profile: "alpha-2", Tier: "Max"}, nil
}

// R3-1: own apiRepo, auto -> alpha-1. Landing 1 moves to webRepo (alpha-2).
// The user sets the model by hand; the own project would now name alpha-2
// as well. Landing 2 moves to webRepo again: the account row is compared with
// the reading from before landing 1 (accountRowLags), which the model change
// has made stale.
func TestReview3_ModelByHandBetweenLandingsMarksTheAccount(t *testing.T) {
	fake := &fakeSuggest{answers: []suggest.Answer{{Project: webRepo, Title: "Export button"}, {Project: webRepo, Title: "Export button"}}}
	fake.listed = []suggest.Project{{Path: apiRepo}, {Path: webRepo}}
	setup := testSetup{
		Suggest: fake,
		Clauth:  &fakeClauth{status: twoProfileStatus()}, ClauthStatus: twoProfileStatus(),
		Picker: modelPicker{},
		Config: config.Config{Clauth: config.ClauthConfig{Picker: "stub"}},
	}
	setup.Config.Suggest.Configured = true
	m := apiFormWith(t, setup)
	m.form.FocusByID("prompt")
	m = typeInto(t, m, "the export button")
	t.Logf("own: %q options %q", m.form.RowText("account"), m.form.RowText("options"))
	m = askAndLand(t, m)
	t.Logf("landing 1: %q marks %v", m.form.RowText("account"), m.form.Marks())
	m = pressKeys(t, m, "options", keyRight)
	m = answerAll(t, m)
	t.Logf("model by hand: options %q account %q", m.form.RowText("options"), m.form.RowText("account"))
	m.form.FocusByID("prompt")
	m = typeInto(t, m, " again")
	m = askAndLand(t, m)
	landedRow, landedMarks := m.form.RowText("account"), slices.Clone(m.form.Marks())
	t.Logf("landing 2: row %q own %q marks %v", landedRow, m.landing.ownRows[accountRowID], landedMarks)
	u, cmd := m.undoSuggestion()
	u = answerAll(t, u, cmd)
	t.Logf("after undo: dir %q account %q options %q", u.dir.Value(), u.form.RowText("account"), u.form.RowText("options"))
	if accountNamed(u.form.RowText("account")) == accountNamed(landedRow) && slices.Contains(landedMarks, accountRowID) {
		t.Errorf("the account row names %q, as the own form does (%q), and is marked", landedRow, u.form.RowText("account"))
	}
}

// R3-2 (passes; guards the declared miss): review 2's 2(a), now a declared miss: the row must be unmarked
// (a miss), never marked when it should not be, under every order of
// pin/auto between two landings.
func TestReview3_AutoRecordNeverMarks(t *testing.T) {
	for _, second := range []string{webRepo, apiRepo} {
		fake := &fakeSuggest{answers: []suggest.Answer{{Project: webRepo, Title: "Export button"}, {Project: second, Title: "Export button"}}, projectMap: suggest.Map{IsFound: true}}
		m := suggestingFormWithPicker(t, fake)
		m = selectAccount(t, m, "alpha-2")
		m.form.FocusByID("prompt")
		m = askAndLand(t, m)
		m = selectAccount(t, m, "")
		m.form.FocusByID("prompt")
		m = typeInto(t, m, " again")
		m = askAndLand(t, m)
		row, marks := m.form.RowText("account"), slices.Clone(m.form.Marks())
		u, cmd := m.undoSuggestion()
		u = answerAll(t, u, cmd)
		t.Logf("second %s: row %q own %q marks %v; undo %q", second, row, m.landing.ownRows[accountRowID], marks, u.form.RowText("account"))
		if accountNamed(u.form.RowText("account")) == accountNamed(row) && slices.Contains(marks, accountRowID) {
			t.Errorf("wrong mark: %q against own %q", row, u.form.RowText("account"))
		}
	}
}

// R3-4: a refused create that MOVES the focus must take the landed line down
// (§9.5: the line stays until you move the focus).
func TestReview3_RefusedCreateThatMovesFocusEndsTheLine(t *testing.T) {
	m := suggestingForm(t, &fakeSuggest{answers: []suggest.Answer{{Project: webRepo, Reason: "export is its invoice page"}}})
	m = askAndLand(t, m)
	if !m.landing.active || m.form.FocusedID() != "prompt" || m.title.Value() != "" || m.ask.line != lineLanded {
		t.Fatalf("setup: landed %v focus %q title %q line %v", m.landing.active, m.form.FocusedID(), m.title.Value(), m.ask.line)
	}
	m.ask.landedAt = m.ask.landedAt.AddDate(0, 0, -1)
	next, cmd := m.Update(form.SubmitMsg{})
	m = next.(Model)
	t.Logf("right after ⌃S: focus %q line %v status %q", m.form.FocusedID(), m.ask.line, m.form.FooterStatus())
	_ = cmd
	t.Logf("after its cmds: focus %q held %v line %v status %q undoes-hint", m.form.FocusedID(), m.createHeld(), m.ask.line, m.form.FooterStatus())
	if m.form.FocusedID() != "prompt" && m.ask.line == lineLanded {
		t.Errorf("the create moved the focus to %q and the landed line %q is still up", m.form.FocusedID(), m.form.FooterStatus())
	}
}
