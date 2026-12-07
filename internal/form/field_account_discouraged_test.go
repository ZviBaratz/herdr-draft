package form

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ZviBaratz/herdr-draft/internal/clauth"
	"github.com/ZviBaratz/herdr-draft/internal/theme"
)

// inColor is text as a list cell draws its start in color: the colour's
// escape, and then the text.
func inColor(color theme.Color, text string) string {
	opening, _, _ := strings.Cut(lipgloss.NewStyle().Foreground(color).Render("\x00"), "\x00")
	return opening + text
}

// rawPanelLineOf is the panel's line for profile with its colours.
func rawPanelLineOf(t *testing.T, f *AccountField, width int, profile string) string {
	t.Helper()
	for line := range strings.SplitSeq(f.Panel(width, f.PanelRows()), "\n") {
		if strings.Contains(ansi.Strip(line), " "+profile+" ") {
			return line
		}
	}
	t.Fatalf("no line for %s:\n%s", profile, ansi.Strip(f.Panel(width, f.PanelRows())))
	return ""
}

// assertDrawnIn fails unless line draws every one of texts in color.
func assertDrawnIn(t *testing.T, line, colorName string, color theme.Color, texts ...string) {
	t.Helper()
	for _, text := range texts {
		if !strings.Contains(line, inColor(color, text)) {
			t.Errorf("%q is not drawn in %s: %q", text, colorName, line)
		}
	}
}

// After a refused `auto` pick the list is where an account is chosen by hand,
// so an account that cannot run the session now is the quieter row (#398):
// its name and figures are dim. What says why keeps its colour. The plan and
// the gauges are the same on every row, so the name and the figures are what
// tells the two kinds apart (#306).
func TestAccountPanelDimsTheAccountsThatCannotRunNow(t *testing.T) {
	palette := theme.Default()
	f := accountFieldOver(sampleStatus(), "")
	f.SetPickerAvailable(true)
	f.SetPickerPreview(AccountPickerPreview{Refusal: "pool exhausted (resets 22:49)"})

	alpha := rawPanelLineOf(t, f, popupPanelWidth, "alpha")
	assertDrawnIn(t, alpha, "Text", palette.Text, "alpha ●", "5h 12%", "7d 40%")
	assertDrawnIn(t, alpha, "DimText", palette.DimText, "Team")
	assertDrawnIn(t, alpha, "Overlay0", palette.Overlay0, gaugeFilledBlock)

	beta := rawPanelLineOf(t, f, popupPanelWidth, "beta")
	assertDrawnIn(t, beta, "DimText", palette.DimText, "beta", "Max 20x", "5h 0%", "in 45m")
	assertDrawnIn(t, beta, "Overlay0", palette.Overlay0, gaugeEmptyBlock)
	assertDrawnIn(t, beta, "Warning", palette.Warning, markerWarning)
	assertDrawnIn(t, beta, "Danger", palette.Danger, accountWarnAuthFailed)

	gamma := rawPanelLineOf(t, f, popupPanelWidth, "gamma")
	assertDrawnIn(t, gamma, "DimText", palette.DimText, "gamma", "Team", "5h 100%", "in 1h40m")
	assertDrawnIn(t, gamma, "Overlay0", palette.Overlay0, gaugeFilledBlock)
	assertDrawnIn(t, gamma, "Warning", palette.Warning, markerWarning, accountWarnRateLimited)
}

// Which accounts are dim: a dead credential, and a window this session needs
// at or past the threshold. A spent window of another model marks the row and
// leaves it bright, because the account can still run this session.
func TestAccountIsDimOnlyForWhatStopsThisSession(t *testing.T) {
	const (
		opusWindowLabel = "7d opus"
		justUnder       = accountWarnThreshold - 1
	)
	windows := func(fiveHour, weekly, fable, opus float64) []clauth.Window {
		return []clauth.Window{
			{Label: "5h", UtilizationPct: fiveHour},
			{Label: "7d", UtilizationPct: weekly},
			{Label: fableWindowLabel, UtilizationPct: fable},
			{Label: opusWindowLabel, UtilizationPct: opus},
		}
	}
	for _, tc := range []struct {
		name          string
		authStatus    string
		windows       []clauth.Window
		sessionWindow string
		wantBadge     string
		wantDim       bool
	}{
		{"every window just under", clauth.AuthOK, windows(justUnder, justUnder, justUnder, justUnder), fableWindowLabel, "", false},
		{"the five-hour window", clauth.AuthOK, windows(accountWarnThreshold, 0, 0, 0), "", accountWarnRateLimited, true},
		{"the weekly window", clauth.AuthOK, windows(0, accountWarnThreshold, 0, 0), "", accountWarnRateLimited, true},
		{"the session model's window", clauth.AuthOK, windows(0, 0, accountWarnThreshold, 0), fableWindowLabel, accountWarnRateLimited, true},
		{"a model's window, the session naming none", clauth.AuthOK, windows(0, 0, 100, 0), "", accountWarnRateLimited, false},
		{"another model's window", clauth.AuthOK, windows(0, 0, 0, 100), fableWindowLabel, accountWarnRateLimited, false},
		{"another model's window and the weekly one", clauth.AuthOK, windows(0, 100, 0, 100), fableWindowLabel, accountWarnRateLimited, true},
		{"an unlabelled window, the session naming none", clauth.AuthOK,
			[]clauth.Window{{UtilizationPct: 100}}, "", accountWarnRateLimited, false},
		{"auth failed", clauth.AuthBroken, windows(0, 0, 0, 0), "", accountWarnAuthFailed, true},
		{"expired", clauth.AuthExpired, windows(0, 0, 0, 0), "", accountWarnAuthExpired, false},
		{"expired, and the weekly window", clauth.AuthExpired, windows(0, 100, 0, 0), "", accountWarnRateLimited, true},
		{"an unfamiliar auth state", "quarantined", windows(0, 0, 0, 0), "", "quarantined", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			palette := theme.Default()
			f := accountFieldOver(clauth.Status{Schema: 2, Profiles: []clauth.Profile{
				{Name: "alpha-1", Tier: "Max 20x", AuthStatus: tc.authStatus, Windows: tc.windows},
			}}, tc.sessionWindow)
			line := rawPanelLineOf(t, f, popupPanelWidth, "alpha-1")
			if tc.wantBadge != "" && !strings.HasSuffix(strings.TrimRight(ansi.Strip(line), " "), tc.wantBadge) {
				t.Errorf("the badge is not %q: %q", tc.wantBadge, ansi.Strip(line))
			}
			if tc.wantDim {
				assertDrawnIn(t, line, "DimText", palette.DimText, "alpha-1")
			} else {
				assertDrawnIn(t, line, "Text", palette.Text, "alpha-1")
			}
		})
	}
}

// A degraded status is drawn as names alone, so it dims none of them. The
// windows and auth states are still there to be read: clauth.ParseStatus keeps
// what it can parse of a schema it does not know.
func TestAccountDegradedStatusDimsNothing(t *testing.T) {
	palette := theme.Default()
	status := clauth.Status{Schema: 2, Profiles: []clauth.Profile{
		{Name: "dead-login", AuthStatus: clauth.AuthBroken},
		{Name: "spent-window", AuthStatus: clauth.AuthOK, Windows: []clauth.Window{{Label: "5h", UtilizationPct: 100}}},
	}}
	for _, tc := range []struct {
		degraded  bool
		colorName string
		color     theme.Color
	}{
		{false, "DimText", palette.DimText}, // the same two accounts, or the half below proves nothing
		{true, "Text", palette.Text},
	} {
		status.Degraded = tc.degraded
		f := accountFieldOver(status, "")
		for _, profile := range status.Profiles {
			assertDrawnIn(t, rawPanelLineOf(t, f, popupPanelWidth, profile.Name), tc.colorName, tc.color, profile.Name)
		}
	}
}

// The session's model decides, so changing it dims a row and makes it bright
// again. That holds where the list has no room to draw the model's window:
// the rule is about the session, not about the screen.
func TestAccountDimFollowsTheSessionsModel(t *testing.T) {
	const tooNarrowForTheModelWindow = 50
	palette := theme.Default()
	for _, width := range []int{popupPanelWidth, tooNarrowForTheModelWindow} {
		f := accountFieldOver(modelWindowStatus(), "")
		for _, tc := range []struct {
			sessionWindow string
			colorName     string
			color         theme.Color
		}{
			{"", "Text", palette.Text},
			{fableWindowLabel, "DimText", palette.DimText},
			{"7d opus", "Text", palette.Text},
			{fableWindowLabel, "DimText", palette.DimText},
			{"", "Text", palette.Text},
		} {
			f.SetSessionModelWindow(tc.sessionWindow)
			line := rawPanelLineOf(t, f, width, "alpha-1")
			if width == tooNarrowForTheModelWindow && strings.Contains(ansi.Strip(line), "fable") {
				t.Fatalf("setup: the model's window is drawn at %d: %q", width, ansi.Strip(line))
			}
			assertDrawnIn(t, line, tc.colorName, tc.color, "alpha-1")
		}
	}
}

// Dim is discouraged and not disabled: the cursor repaints the row bright,
// Enter pins it, and once the cursor has left it the pinned row is dim.
func TestAccountDimRowIsBrightUnderTheCursorAndCanBePinned(t *testing.T) {
	palette := theme.Default()
	f := accountFieldOver(modelWindowStatus(), fableWindowLabel)
	f.Focus()
	f.Update(key(tea.KeyDown, 0)) // active -> alpha-1

	underCursor := rawPanelLineOf(t, f, popupPanelWidth, "alpha-1")
	brightOpening, _, _ := strings.Cut(lipgloss.NewStyle().Foreground(palette.Text).Bold(true).Render("\x00"), "\x00")
	for _, text := range []string{"alpha-1", "5h 12%", "7d fable 100%"} {
		if !strings.Contains(underCursor, brightOpening+text) {
			t.Errorf("%q is not bright under the cursor: %q", text, underCursor)
		}
	}

	f.Complete()
	if got := f.Pin(); got != "alpha-1" {
		t.Errorf("Pin() = %q after Enter on a dim row, want alpha-1", got)
	}
	f.Update(key(tea.KeyDown, 0))
	assertDrawnIn(t, rawPanelLineOf(t, f, popupPanelWidth, "alpha-1"), "DimText", palette.DimText, "alpha-1", "5h 12%")
}

// The `auto` and `active` entries are never dim, also when the picker's own
// choice is marked and when the live profile is one that cannot run.
func TestAccountAutoAndActiveEntriesAreNeverDim(t *testing.T) {
	palette := theme.Default()
	f := accountFieldOver(modelWindowStatus(), fableWindowLabel)
	f.SetPickerAvailable(true)
	f.SetPickerPreview(AccountPickerPreview{
		Profile: "alpha-1", Tier: "Max 20x", FiveHourPct: pct(100), WeeklyPct: pct(100),
		ModelWindowLabel: fableWindowLabel, ModelWindowPct: pct(100),
	})
	f.Focus()
	f.Update(key(tea.KeyDown, 0))
	f.Update(key(tea.KeyDown, 0)) // off both entries, whichever it started on

	auto := rawPanelLineOf(t, f, popupPanelWidth, AccountAutoLabel)
	if !strings.Contains(auto, markerWarning) {
		t.Fatalf("setup: the auto entry is not marked: %q", ansi.Strip(auto))
	}
	assertDrawnIn(t, auto, "Text", palette.Text, AccountAutoLabel, "5h 100%", "7d 100%", "7d fable 100%")
	assertDrawnIn(t, rawPanelLineOf(t, f, popupPanelWidth, accountActiveLabel), "Text", palette.Text, accountActiveLabel)
}
