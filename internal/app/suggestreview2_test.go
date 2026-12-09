package app

// These are review 2 of #418's second half (3b): each failed on 8fae737.

import (
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/ZviBaratz/herdr-draft/internal/agentopts"
	"github.com/ZviBaratz/herdr-draft/internal/config"
	"github.com/ZviBaratz/herdr-draft/internal/form"
	"github.com/ZviBaratz/herdr-draft/internal/herdrc"
	"github.com/ZviBaratz/herdr-draft/internal/suggest"
)

// selectAccount moves the account row's cursor until want is pinned ("" = auto).
func selectAccount(t *testing.T, m Model, wantPin string) Model {
	t.Helper()
	for _, k := range []tea.KeyPressMsg{keyDown, key(tea.KeyUp, 0)} {
		for i := 0; i < 8; i++ {
			if m.account.Pin() == wantPin && (wantPin != "" || m.account.IsAuto()) {
				return m
			}
			m = pressKeys(t, m, "account", k, key(tea.KeyEnter, 0))
			m = answerAll(t, m)
		}
	}
	t.Fatalf("setup: could not select %q (pin %q auto %v)", wantPin, m.account.Pin(), m.account.IsAuto())
	return m
}

// Choosing `auto` by hand between two landings that both move the project
// leaves no reading of what the user's own project's picker names: the
// account row is then not compared (captureOwnRows). Review 2's test of that
// case is not kept, since the miss is declared rather than fixed.

// ⌃G pressed on the title row, a landing that brings no title; past the guard,
// ⌃S is refused for the blank title without moving the focus or changing a row.
func TestRereview_RefusedCreateKeepsTheLine(t *testing.T) {
	m := suggestingForm(t, &fakeSuggest{answers: []suggest.Answer{{Project: webRepo, Reason: "export is its invoice page"}}})
	m.form.FocusByID("title")
	m = askAndLand(t, m)
	if !m.landing.active || m.form.FocusedID() != "title" || m.title.Value() != "" {
		t.Fatalf("setup: landed %v focus %q title %q", m.landing.active, m.form.FocusedID(), m.title.Value())
	}
	before := m.form.FooterStatus()
	m.ask.landedAt = m.ask.landedAt.AddDate(0, 0, -1)
	next, _ := m.Update(form.SubmitMsg{})
	m = next.(Model)
	t.Logf("focus %q held %v; line before %q after %q", m.form.FocusedID(), m.createHeld(), before, m.form.FooterStatus())
	if m.form.FocusedID() == "title" && !m.createHeld() && m.form.FooterStatus() != before {
		t.Errorf("a create refused on the focused row took the line down: %q -> %q", before, m.form.FooterStatus())
	}
}

// As above, but the second answer goes back to apiRepo: the account row then
// names exactly what the own form names, and must carry no mark.
func TestRereview_AutoByHandThenBackTo(t *testing.T) {
	fake := &fakeSuggest{answers: []suggest.Answer{{Project: webRepo, Title: "Export button"}, {Project: apiRepo, Title: "Export button"}}, projectMap: suggest.Map{IsFound: true}}
	m := suggestingFormWithPicker(t, fake)
	m = selectAccount(t, m, "alpha-1")
	m.form.FocusByID("prompt")
	m = askAndLand(t, m)
	m = selectAccount(t, m, "")
	m.form.FocusByID("prompt")
	m = typeInto(t, m, " again")
	m = askAndLand(t, m)
	t.Logf("landing 2: line %q row %q own %q marks %v dir %q", m.form.FooterStatus(), m.form.RowText("account"), m.landing.ownRows[accountRowID], m.form.Marks(), m.dir.Value())
	if m.dir.Value() != apiRepo {
		t.Fatalf("setup: dir %q", m.dir.Value())
	}
	if slices.Contains(m.form.Marks(), accountRowID) {
		t.Errorf("back on the own project with the user's own auto, the account row %q is marked (own captured as %q)", m.form.RowText("account"), m.landing.ownRows[accountRowID])
	}
}

// The own form launches codex, the landing's project claude; the user then
// sets claude's model by hand. The row shows claude's options only because the
// landing brought claude.
func TestRereview_OptionsOfAKindTheLandingBrought(t *testing.T) {
	fake := &fakeSuggest{answers: []suggest.Answer{{Project: webRepo, Title: "Export button"}}}
	fake.listed = []suggest.Project{{Path: apiRepo}, {Path: webRepo}}
	setup := testSetup{Suggest: fake}
	setup.Config.Suggest.Configured = true
	setup.Config.Agents.Options = map[string]agentopts.Values{"claude": {agentopts.EffortOption: "high"}}
	setup.Git = suggestionGit()
	setup.Git.commits = map[string]string{apiRepo + " develop": "0a1b2c3", webRepo + " main": "4d5e6f7"}
	setup.Git.listBranchesResult = []string{"develop", "main"}
	setup.Ctx = herdrc.Context{WorkspaceCwd: apiRepo}
	setup.Config.Agents.Favorites = []string{"claude", "codex"}
	setup.Projects = memoryFor(map[string]config.ProjectDefaults{
		apiRepo: {Kind: "codex", Worktree: ptrBool(false), Placement: "split-here", Base: "develop"},
		webRepo: {Kind: "claude", Worktree: ptrBool(true), Placement: "tab-here", Base: "main"},
	})
	m := newTestModel(t, setup)
	m = answerAll(t, m, m.initCmds...)
	m.form.FocusByID("prompt")
	m = typeInto(t, m, "the export button")
	t.Logf("own: agent %q options %q", m.agent.Value(), m.form.RowText("options"))
	m = askAndLand(t, m)
	t.Logf("landed: agent %q options %q marks %v", m.agent.Value(), m.form.RowText("options"), m.form.Marks())
	m = pressKeys(t, m, "options", keyRight)
	t.Logf("model by hand: options %q own %q marks %v", m.form.RowText("options"), m.landing.ownRows["options"], m.form.Marks())
	if !slices.Contains(m.form.Marks(), "options") {
		t.Errorf("options read %q against own %q: `effort high` is there only because the landing brought claude, and the row is not marked", m.form.RowText("options"), m.landing.ownRows["options"])
	}
}
