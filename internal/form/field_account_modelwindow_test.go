package form

import (
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ZviBaratz/herdr-draft/internal/clauth"
	"github.com/ZviBaratz/herdr-draft/internal/theme"
)

// fableWindowLabel is the session model's own window in these fixtures, as
// clauth spells it.
const fableWindowLabel = "7d fable"

// modelWindowStatus is a Fable session's account list (#385): three
// profiles that each report a `7d fable` window beside the shared two, and
// the live one is spent for Fable while its shared week reads 65%.
func modelWindowStatus() clauth.Status {
	return clauth.Status{
		Schema:        2,
		ActiveProfile: "alpha-1",
		Profiles: []clauth.Profile{
			{Name: "alpha-1", Active: true, Tier: "Max 20x", AuthStatus: clauth.AuthOK, Windows: []clauth.Window{
				{Label: "5h", UtilizationPct: 12, ResetsAt: resetIn(2*time.Hour + 11*time.Minute)},
				{Label: "7d", UtilizationPct: 65},
				{Label: fableWindowLabel, UtilizationPct: 100},
			}},
			{Name: "alpha-2", Tier: "Max 20x", AuthStatus: clauth.AuthOK, Windows: []clauth.Window{
				{Label: "5h", UtilizationPct: 3, ResetsAt: resetIn(4*time.Hour + 2*time.Minute)},
				{Label: "7d", UtilizationPct: 40},
				{Label: fableWindowLabel, UtilizationPct: 38},
			}},
			{Name: "beta-1", Tier: "Max 5x", AuthStatus: clauth.AuthOK, Windows: []clauth.Window{
				{Label: "5h", UtilizationPct: 71, ResetsAt: resetIn(40 * time.Minute)},
				{Label: "7d", UtilizationPct: 88},
				{Label: fableWindowLabel, UtilizationPct: 91},
			}},
		},
	}
}

// modelWindowStatusDimForAnyModel is modelWindowStatus with alpha-1's shared
// week spent as well, so that its entry is dim whether or not the session
// names the Fable window (#398). A test that compares the two lists byte for
// byte then sees only what the window's column does.
func modelWindowStatusDimForAnyModel() clauth.Status {
	status := modelWindowStatus()
	status.Profiles[0].Windows[1].UtilizationPct = 100
	return status
}

// withoutWindow is status with every window labelled label taken out: the
// account list as it reads for a session that has no window of its own.
func withoutWindow(status clauth.Status, label string) clauth.Status {
	trimmed := status
	trimmed.Profiles = nil
	for _, profile := range status.Profiles {
		var kept []clauth.Window
		for _, window := range profile.Windows {
			if window.Label != label {
				kept = append(kept, window)
			}
		}
		profile.Windows = kept
		trimmed.Profiles = append(trimmed.Profiles, profile)
	}
	return trimmed
}

// accountFieldOver is an enabled account field over status, told sessionWindow
// as the session model's own window ("" for none).
func accountFieldOver(status clauth.Status, sessionWindow string) *AccountField {
	f := NewAccountField(theme.Default())
	f.SetAgentIsClaude(true)
	f.SetProfiles(status, sampleNow())
	f.SetSessionModelWindow(sessionWindow)
	return f
}

// panelLineOf is the panel line that names profile, or "" when none does.
func panelLineOf(panel, profile string) string {
	for line := range strings.SplitSeq(panel, "\n") {
		if strings.Contains(line, " "+profile+" ") {
			return line
		}
	}
	return ""
}

// The list carries the session model's own window for every profile, as a
// figure after the shared week's (#385): a profile can read `7d 65%` while
// the window that decides whether a Fable session runs is at 100%.
func TestAccountPanelShowsTheSessionModelsWindow(t *testing.T) {
	f := accountFieldOver(modelWindowStatus(), fableWindowLabel)
	panel := ansi.Strip(f.Panel(101, f.PanelRows()))

	for profile, want := range map[string]string{
		"alpha-1": "7d fable 100%",
		"alpha-2": "7d fable 38%",
		"beta-1":  "7d fable 91%",
	} {
		line := panelLineOf(panel, profile)
		weekAt, windowAt := strings.Index(line, "7d "), strings.Index(line, want)
		if windowAt < 0 {
			t.Errorf("%s's line does not carry %q:\n%s", profile, want, panel)
			continue
		}
		if weekAt < 0 || weekAt >= windowAt {
			t.Errorf("%s's model window is not after its shared week: %q", profile, line)
		}
	}
}

// A profile that does not report the window while the others do gets an
// empty cell, the way a missing `5h` is drawn, and never a 0%: an unmeasured
// window is not an empty one.
func TestAccountPanelLeavesTheModelWindowEmptyForAProfileWithoutIt(t *testing.T) {
	status := modelWindowStatus()
	status.Profiles[2] = withoutWindow(clauth.Status{Profiles: status.Profiles[2:3]}, fableWindowLabel).Profiles[0]
	f := accountFieldOver(status, fableWindowLabel)
	panel := ansi.Strip(f.Panel(101, f.PanelRows()))

	if line := panelLineOf(panel, "beta-1"); strings.Contains(line, "fable") {
		t.Errorf("beta-1 reports no Fable window, and its line names one: %q", line)
	}
	if line := panelLineOf(panel, "alpha-2"); !strings.Contains(line, "7d fable 38%") {
		t.Errorf("one profile without the window took it from the others: %q", line)
	}
}

// With no window named for the session -- no model on the launch, or a model
// with none of its own -- the list and the row read exactly as they would if
// clauth had never reported a per-model window. A label no profile reports
// is the same: nothing to draw.
//
// No window here is at the threshold. The `rate limited` badge counts every
// window a profile reports, whichever model it belongs to, and that is not
// something #385 changes; a spent Fable window would mark alpha-1 on one side
// of this comparison and not the other.
func TestAccountListWithoutTheSessionModelsWindowIsUnchanged(t *testing.T) {
	status := modelWindowStatus()
	status.Profiles[0].Windows[2].UtilizationPct = 60
	without := accountFieldOver(withoutWindow(status, fableWindowLabel), "")
	for _, sessionWindow := range []string{"", "7d sonnet"} {
		f := accountFieldOver(status, sessionWindow)
		for _, width := range []int{80, 101} {
			if got, want := f.Panel(width, f.PanelRows()), without.Panel(width, without.PanelRows()); got != want {
				t.Errorf("session window %q, panel at %d differs from a list with no per-model window:\n%s\nwant:\n%s",
					sessionWindow, width, ansi.Strip(got), ansi.Strip(want))
			}
			if got, want := f.Row(width), without.Row(width); got != want {
				t.Errorf("session window %q, row at %d = %q, want %q", sessionWindow, width, ansi.Strip(got), ansi.Strip(want))
			}
		}
	}
}

// The figure is drawn whole or not at all. Cut, `7d fab…` says nothing, and
// it would hide the one number the column exists to show. And when it is
// not drawn, the list has the columns it would have without it: the room the
// figure could not use goes back to the columns it was taken from. The colours
// are compared too, which works because alpha-1 is dim on both sides here. An
// account spent for that model alone would be dim on one side only (#398).
func TestAccountPanelDrawsTheModelWindowWholeOrNotAtAll(t *testing.T) {
	f := accountFieldOver(modelWindowStatusDimForAnyModel(), fableWindowLabel)
	without := accountFieldOver(modelWindowStatusDimForAnyModel(), "")
	wholeFigures := []string{"7d fable 100%", "7d fable 38%", "7d fable 91%"}

	drawnAtSomeWidth, droppedAtSomeWidth := false, false
	for width := 40; width <= 110; width++ {
		panel := f.Panel(width, f.PanelRows())
		plain := ansi.Strip(panel)
		if strings.Contains(plain, wholeFigures[0]) {
			drawnAtSomeWidth = true
			for _, figure := range wholeFigures[1:] {
				if !strings.Contains(plain, figure) {
					t.Errorf("at %d the column is drawn and %q is not whole:\n%s", width, figure, plain)
				}
			}
			continue
		}
		droppedAtSomeWidth = true
		if want := without.Panel(width, without.PanelRows()); panel != want {
			t.Errorf("at %d the figure is not drawn, and the list is not the one without it:\n%s\nwant:\n%s",
				width, plain, ansi.Strip(want))
		}
	}
	// Both halves have to be reached, or the loop proved only one of them.
	if !drawnAtSomeWidth || !droppedAtSomeWidth {
		t.Fatalf("drawn at some width: %v, dropped at some width: %v; the widths no longer cross the boundary",
			drawnAtSomeWidth, droppedAtSomeWidth)
	}
}

// The one-line row carries the same figure, after the shared week, in the
// warning colour at the threshold -- the shape the auto row already draws
// for the picker's model window.
func TestAccountRowShowsTheSessionModelsWindow(t *testing.T) {
	f := accountFieldOver(modelWindowStatus(), fableWindowLabel) // nothing pinned: the live alpha-1
	if got, want := rowText(f.Row(101)), "active · Max 20x · 5h 12% · 7d 65% · 7d fable 100%"; got != want {
		t.Errorf("Row(101) = %q, want %q", got, want)
	}
	spent := lipgloss.NewStyle().Foreground(theme.Default().Warning).Render("7d fable 100%")
	if !strings.Contains(f.Row(101), spent) {
		t.Errorf("a spent model window is not in the warning colour: %q", f.Row(101))
	}

	f.SetPin("alpha-2")
	if got, want := rowText(f.Row(101)), "alpha-2 · Max 20x · 5h 3% · 7d 40% · 7d fable 38%"; got != want {
		t.Errorf("pinned Row(101) = %q, want %q", got, want)
	}
	healthy := lipgloss.NewStyle().Foreground(theme.Default().Text).Render("7d fable 38%")
	if !strings.Contains(f.Row(101), healthy) {
		t.Errorf("a model window below the threshold is not in the text colour: %q", f.Row(101))
	}
}

// A narrow row keeps a spent model window over the parts that only inform,
// as it keeps a spent shared one: it is the part that says what is wrong.
func TestAccountNarrowRowKeepsASpentModelWindow(t *testing.T) {
	f := accountFieldOver(modelWindowStatus(), fableWindowLabel)
	got := ansi.Strip(f.Row(32))
	if !strings.Contains(got, "7d fable 100%") {
		t.Errorf("Row(32) = %q, which dropped the spent model window", got)
	}
	if strings.Contains(got, "Max 20x") {
		t.Errorf("Row(32) = %q, which kept the plan over room for the warning", got)
	}
}

// The auto entry fills the column from the picker's own answer, as its other
// cells are filled, and only while the column is shown: the list does not
// grow a column for one row. The picker's label and figure both differ from
// clauth's for the same profile here, so neither can stand in for the other.
func TestAccountAutoItemFillsTheModelWindowColumnFromThePicker(t *testing.T) {
	const widthWithRoomForEveryColumn = 120
	preview := AccountPickerPreview{
		Profile: "alpha-2", Tier: "Max 20x", FiveHourPct: pct(3), WeeklyPct: pct(40),
		ModelWindowLabel: "7d fable 5", ModelWindowPct: pct(41),
	}
	for _, tc := range []struct {
		sessionWindow string
		wantFigure    bool
	}{{fableWindowLabel, true}, {"", false}} {
		f := accountFieldOver(modelWindowStatus(), tc.sessionWindow)
		f.SetPickerAvailable(true)
		f.SetPickerPreview(preview)
		panel := ansi.Strip(f.Panel(widthWithRoomForEveryColumn, f.PanelRows()))
		autoLine := panelLineOf(panel, AccountAutoLabel)
		if got := strings.Contains(autoLine, "7d fable 5 41%"); got != tc.wantFigure {
			t.Errorf("session window %q: auto line carries the picker's model window = %v, want %v: %q",
				tc.sessionWindow, got, tc.wantFigure, autoLine)
		}
	}
}

// The line under the list still names a spent window the picker reported when
// the list has a column for it: a list too narrow for that column drops it, and
// the line is then the only place in the panel that says so.
func TestAccountPickNoteNamesASpentModelWindowBesideTheColumn(t *testing.T) {
	const tooNarrowForTheColumn = 60
	f := accountFieldOver(modelWindowStatus(), fableWindowLabel)
	f.SetPickerAvailable(true)
	f.SetPickerPreview(AccountPickerPreview{
		Profile: "alpha-1", Tier: "Max 20x", FiveHourPct: pct(12), WeeklyPct: pct(65),
		ModelWindowLabel: fableWindowLabel, ModelWindowPct: pct(100),
	})
	panel := ansi.Strip(f.Panel(tooNarrowForTheColumn, f.PanelRows()))
	if line := panelLineOf(panel, "beta-1"); strings.Contains(line, "fable") {
		t.Fatalf("setup: the column is drawn at %d, so this does not test a dropped one: %q", tooNarrowForTheColumn, line)
	}
	if want := "alpha-1 · 7d fable 100%"; !strings.Contains(panel, want) {
		t.Errorf("the panel at %d does not say %q anywhere:\n%s", tooNarrowForTheColumn, want, panel)
	}
}

// The reset column stays on the shared windows. It carries no label, so a
// model window's reset there would read as the 5-hour window's.
func TestAccountResetColumnIgnoresTheModelWindow(t *testing.T) {
	status := modelWindowStatus()
	for i := range status.Profiles {
		windows := status.Profiles[i].Windows
		windows[0].ResetsAt = nil
		windows[2].ResetsAt = resetIn(3 * time.Hour)
	}
	f := accountFieldOver(status, fableWindowLabel)
	panel := ansi.Strip(f.Panel(101, f.PanelRows()))
	if line := panelLineOf(panel, "alpha-2"); !strings.Contains(line, "7d fable 38%") || strings.Contains(line, " in ") {
		t.Errorf("alpha-2's line = %q, want its model window and no reset time", line)
	}
}
