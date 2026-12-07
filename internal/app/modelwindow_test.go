package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ZviBaratz/herdr-draft/internal/agentopts"
	"github.com/ZviBaratz/herdr-draft/internal/clauth"
	"github.com/ZviBaratz/herdr-draft/internal/config"
	"github.com/ZviBaratz/herdr-draft/internal/herdrc"
	"github.com/ZviBaratz/herdr-draft/internal/theme"
)

// spentFableFigure is what the account row says for the live profile of
// fableWindowStatus once the session's model is known to be fable.
const spentFableFigure = "7d fable 100%"

// fableWindowStatus is two profiles that each report a `7d fable` window,
// the live one spent there while its shared week reads 65% (#385).
func fableWindowStatus() clauth.Status {
	return clauth.Status{Schema: 2, ActiveProfile: "alpha-1", Profiles: []clauth.Profile{
		{Name: "alpha-1", Tier: "Max", AuthStatus: clauth.AuthOK, Windows: []clauth.Window{
			{Label: "7d", UtilizationPct: 65}, {Label: "7d fable", UtilizationPct: 100},
		}},
		{Name: "alpha-2", Tier: "Max", AuthStatus: clauth.AuthOK, Windows: []clauth.Window{
			{Label: "7d", UtilizationPct: 40}, {Label: "7d fable", UtilizationPct: 38},
		}},
	}}
}

// fableSessionConfig is a config whose options row launches claude on fable.
func fableSessionConfig() config.Config {
	return config.Config{Agents: config.AgentsConfig{
		Options: map[string]agentopts.Values{"claude": {agentopts.ModelOption: "fable"}},
	}}
}

// accountRowText is the account row as drawn at the popup's width, plain.
func accountRowText(m Model) string {
	return ansi.Strip(m.account.Row(framePopupW))
}

// The app names the session model's window to the account row when the form
// opens, from the model the launch carries and the profiles clauth reported.
func TestAccountRowOpensWithTheSessionModelsWindow(t *testing.T) {
	m := newTestModel(t, testSetup{
		Clauth:       &fakeClauth{status: fableWindowStatus()},
		ClauthStatus: fableWindowStatus(),
		Config:       fableSessionConfig(),
	})
	if row := accountRowText(m); !strings.Contains(row, spentFableFigure) {
		t.Errorf("account row = %q, want it to carry %q", row, spentFableFigure)
	}
}

// The window follows the model: choosing fable on the options row adds it,
// as choosing a model already asks the picker again (#374).
func TestChangingTheModelNamesItsWindow(t *testing.T) {
	m := newTestModel(t, testSetup{
		Clauth:       &fakeClauth{status: fableWindowStatus()},
		ClauthStatus: fableWindowStatus(),
	})
	if row := accountRowText(m); strings.Contains(row, "fable") {
		t.Fatalf("with no model on the launch the account row = %q, want no model window", row)
	}

	m.form.FocusByID("options")
	next, _ := m.Update(key(tea.KeyRight, 0)) // model: inherit -> fable
	m = next.(Model)
	if model, _ := m.pickerSession(); model != "fable" {
		t.Fatalf("setup: the session's model is %q after one step right, want fable", model)
	}
	if row := accountRowText(m); !strings.Contains(row, spentFableFigure) {
		t.Errorf("after choosing fable the account row = %q, want it to carry %q", row, spentFableFigure)
	}
}

// A reload of a live row re-reads which window applies: the profiles it
// brings may be the first to report one.
func TestAReloadNamesTheSessionModelsWindow(t *testing.T) {
	m := newTestModel(t, testSetup{
		Clauth:       &fakeClauth{status: twoProfileStatus()},
		ClauthStatus: twoProfileStatus(),
		Config:       fableSessionConfig(),
	})
	m, _ = m.handleClauthResult(clauthResultMsg{version: m.reqs.clauth, status: fableWindowStatus()})
	if row := accountRowText(m); !strings.Contains(row, spentFableFigure) {
		t.Errorf("after a reload that reports the window the account row = %q, want %q", row, spentFableFigure)
	}
}

// A row that opened unavailable and recovered is the row open would have
// built (#200), the model's window included.
func TestARecoveredRowNamesTheSessionModelsWindow(t *testing.T) {
	setup := unavailableAccountSetup(&fakeClauth{status: fableWindowStatus()})
	setup.Config.Agents.Options = fableSessionConfig().Agents.Options
	m := resolveDirCheck(t, newTestModel(t, setup))

	m, res := clickAccountRow(t, m)
	next, _ := m.Update(res)
	m = next.(Model)
	if row := accountRowText(m); !strings.Contains(row, spentFableFigure) {
		t.Errorf("the recovered account row = %q, want %q", row, spentFableFigure)
	}
}

// A project's own defaults can change the agent kind, and with it the model,
// without a key being pressed: the project's remembered kind lands with the
// dir check (v2 spec §10). The row is told then, not on the next keystroke
// (independent review of #385, which found the figure arriving one routed
// message late).
func TestAProjectsRememberedKindNamesItsModelsWindow(t *testing.T) {
	cfg := fableSessionConfig()
	cfg.Agents.Favorites = []string{"claude", "codex"}
	m := newTestModel(t, testSetup{
		Ctx:          herdrc.Context{WorkspaceCwd: "/repo-a"},
		Clauth:       &fakeClauth{status: fableWindowStatus()},
		ClauthStatus: fableWindowStatus(),
		Config:       cfg,
		State:        config.State{LastKind: "codex"},
		Projects:     memoryFor(map[string]config.ProjectDefaults{"/repo-a": {Kind: "claude"}}),
	})
	if got := m.agent.Value(); got != "codex" {
		t.Fatalf("setup: the form opened on %q, want the last-used codex", got)
	}
	m = pumpAsync(t, m, m.initCmds)
	if got := m.agent.Value(); got != "claude" {
		t.Fatalf("setup: after the dir check the agent is %q, want the project's claude", got)
	}
	if row := accountRowText(m); !strings.Contains(row, spentFableFigure) {
		t.Errorf("after the project's own kind applied the account row = %q, want %q", row, spentFableFigure)
	}
}

// A window named for one model goes when the model does: back to claude's
// own settings, the row is the one a session with no model gets.
func TestChangingTheModelBackTakesItsWindowAway(t *testing.T) {
	m := newTestModel(t, testSetup{
		Clauth:       &fakeClauth{status: fableWindowStatus()},
		ClauthStatus: fableWindowStatus(),
	})
	m.form.FocusByID("options")
	press := func(k tea.KeyPressMsg) {
		next, _ := m.Update(k)
		m = next.(Model)
	}
	press(key(tea.KeyRight, 0)) // inherit -> fable
	if row := accountRowText(m); !strings.Contains(row, spentFableFigure) {
		t.Fatalf("setup: after choosing fable the account row = %q", row)
	}
	press(key(tea.KeyLeft, 0)) // fable -> inherit
	if model, _ := m.pickerSession(); model != "" {
		t.Fatalf("setup: the session's model is %q after stepping back, want none", model)
	}
	if row := accountRowText(m); strings.Contains(row, "fable") {
		t.Errorf("after going back to no model the account row = %q, want no model window", row)
	}
}

// A reload whose profiles no longer report the window takes it away.
func TestAReloadThatStopsReportingTheWindowTakesItAway(t *testing.T) {
	m := newTestModel(t, testSetup{
		Clauth:       &fakeClauth{status: fableWindowStatus()},
		ClauthStatus: fableWindowStatus(),
		Config:       fableSessionConfig(),
	})
	if row := accountRowText(m); !strings.Contains(row, spentFableFigure) {
		t.Fatalf("setup: the account row opened as %q", row)
	}
	m, _ = m.handleClauthResult(clauthResultMsg{version: m.reqs.clauth, status: twoProfileStatus()})
	if row := accountRowText(m); strings.Contains(row, "fable") {
		t.Errorf("after a reload with no Fable window the account row = %q, want none", row)
	}
}

// A model the launch carries from [agents.extra_args] counts like one chosen
// on the options row, full id included: it is what the session runs on.
func TestAModelFromExtraArgsNamesItsWindow(t *testing.T) {
	m := newTestModel(t, testSetup{
		Clauth:       &fakeClauth{status: fableWindowStatus()},
		ClauthStatus: fableWindowStatus(),
		Config: config.Config{Agents: config.AgentsConfig{
			ExtraArgs: map[string][]string{"claude": {"--model", "claude-fable-5-2"}},
		}},
	})
	if row := accountRowText(m); !strings.Contains(row, spentFableFigure) {
		t.Errorf("with --model in extra_args the account row = %q, want %q", row, spentFableFigure)
	}
}

// Choosing a model whose window is spent dims that account in the list, and
// going back makes it bright again (#398).
func TestChangingTheModelDimsTheAccountItCannotRunOn(t *testing.T) {
	m := newTestModel(t, testSetup{
		Clauth:       &fakeClauth{status: fableWindowStatus()},
		ClauthStatus: fableWindowStatus(),
	})
	const spentProfile = "alpha-1"
	palette := theme.Default()
	assertSpentProfileIn := func(when, colorName string, color theme.Color) {
		t.Helper()
		opening, _, _ := strings.Cut(lipgloss.NewStyle().Foreground(color).Render("\x00"), "\x00")
		if panel := m.account.Panel(framePopupW, m.account.PanelRows()); !strings.Contains(panel, opening+spentProfile) {
			t.Errorf("%s, %s is not drawn in %s: %q", when, spentProfile, colorName, panel)
		}
	}
	press := func(k tea.KeyPressMsg) {
		next, _ := m.Update(k)
		m = next.(Model)
	}

	assertSpentProfileIn("with no model", "Text", palette.Text)
	m.form.FocusByID("options")
	press(key(tea.KeyRight, 0)) // inherit -> fable
	assertSpentProfileIn("on fable", "DimText", palette.DimText)
	press(key(tea.KeyLeft, 0)) // fable -> inherit
	assertSpentProfileIn("back on no model", "Text", palette.Text)
}
