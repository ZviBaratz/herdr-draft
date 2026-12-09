package app

// Review 4 of #418's second half (3b), fixed in #419.

import (
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/ZviBaratz/herdr-draft/internal/config"
	"github.com/ZviBaratz/herdr-draft/internal/herdrc"
	"github.com/ZviBaratz/herdr-draft/internal/suggest"
)

// R4-1: own apiRepo on this machine, auto -> alpha-1. Landing 1 moves to
// webRepo (alpha-2). The user sets the machine to dev by hand, and the account
// row then reads dev's own login whatever the project. Landing 2 moves to
// webRepo again: the account row reads as the user's own form does, so it is
// not marked. The machine decides whether the picker is asked at all, so it
// is part of what it is asked with (pickerAsk).
func TestReview4_MachineByHandBetweenLandingsMarksTheAccount(t *testing.T) {
	fake := &fakeSuggest{answers: []suggest.Answer{{Project: webRepo, Title: "Export button"}, {Project: webRepo, Title: "Export button"}}}
	fake.listed = []suggest.Project{{Path: apiRepo}, {Path: webRepo}}
	setup := testSetup{Suggest: fake, Clauth: &fakeClauth{status: twoProfileStatus()}, ClauthStatus: twoProfileStatus(),
		Picker: dirPicker{}, Config: config.Config{Clauth: config.ClauthConfig{Picker: "stub"}},
		Machines: []herdrc.MachineInfo{savedDev}, Prober: &fakeMachineProber{report: devReport()}}
	setup.Config.Suggest.Configured = true
	setup.Config.Machine = config.MachineConfig{Configured: true, Rules: []config.MachineRule{{Dir: "/elsewhere", Selector: "dev"}}}
	m := apiFormWith(t, setup)
	m.form.FocusByID("prompt")
	m = typeInto(t, m, "the export button")
	m = askAndLand(t, m)
	m = answerAll(t, pressKeys(t, m, "machine", key(tea.KeyLeft, 0)))
	m.form.FocusByID("prompt")
	m = typeInto(t, m, " again")
	m = askAndLand(t, m)
	row, marks := m.form.RowText("account"), slices.Clone(m.form.Marks())
	u, cmd := m.undoSuggestion()
	u = answerAll(t, u, cmd)
	if accountNamed(u.form.RowText("account")) == accountNamed(row) && slices.Contains(marks, accountRowID) {
		t.Errorf("the account row reads %q, as the own form does, and is marked", row)
	}
}
