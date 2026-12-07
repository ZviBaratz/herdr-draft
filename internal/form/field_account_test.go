package form

import (
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ZviBaratz/herdr-draft/internal/clauth"
	"github.com/ZviBaratz/herdr-draft/internal/form/widgets"
	"github.com/ZviBaratz/herdr-draft/internal/theme"
)

// sampleNow is the wall clock every account fixture is measured against
// (v3 spec §10.2's reset times are relative, and internal/form takes its
// clock from the caller -- AccountField.SetProfiles). A FIXED instant,
// never time.Now: a golden frame reading `in 2h11m` has to be the same
// bytes tomorrow.
func sampleNow() time.Time {
	return time.Date(2026, 9, 2, 12, 0, 0, 0, time.UTC)
}

// resetIn is a *time.Time d from sampleNow, for a window that reports one.
func resetIn(d time.Duration) *time.Time {
	t := sampleNow().Add(d)
	return &t
}

func sampleStatus() clauth.Status {
	return clauth.Status{
		Schema:        1,
		ActiveProfile: "alpha",
		Profiles: []clauth.Profile{
			{
				Name: "alpha", Active: true, Tier: "Team", AuthStatus: "ok",
				Windows: []clauth.Window{
					{Label: "5h", UtilizationPct: 12, ResetsAt: resetIn(2*time.Hour + 11*time.Minute)},
					{Label: "7d", UtilizationPct: 40},
				},
			},
			{
				// `broken`, the one auth_status that means the credential
				// cannot be used at all, and so the one the danger-colored
				// `sign in again` belongs to (#243). It carried `expired`
				// until then, which turned out to be a token between
				// refreshes -- warned about, never refused -- and is
				// fixtured on its own in TestAccountBadgeIsTonedByAuthVerdict
				// and TestAccountField_RowVocabulary rather than here, so
				// the seven frames built over this status keep pinning the
				// state that actually blocks a submit.
				Name: "beta", Active: false, Tier: "Max 20x", AuthStatus: clauth.AuthBroken,
				Windows: []clauth.Window{{Label: "5h", UtilizationPct: 0, ResetsAt: resetIn(45 * time.Minute)}},
			},
			{
				Name: "gamma", Active: false, Tier: "Team", AuthStatus: "ok",
				Windows: []clauth.Window{{Label: "5h", UtilizationPct: 100, ResetsAt: resetIn(time.Hour + 40*time.Minute)}},
			},
		},
	}
}

func TestAccountField_IDAndDefaultInert(t *testing.T) {
	f := NewAccountField(theme.Default())
	if f.ID() != "account" {
		t.Errorf("ID() = %q, want %q", f.ID(), "account")
	}
	if f.Enabled() {
		t.Errorf("Enabled() = true on a fresh field, want false (inert until SetAgentIsClaude, same conservative default as WorktreeField.Enabled)")
	}
	if got := f.Pin(); got != "" {
		t.Errorf("Pin() on a fresh field = %q, want \"\" (active)", got)
	}
}

// TestAccountField_InertFlipsWithAgentKind pins the brief's own literal
// requirement: "account inert flips with agent kind".
func TestAccountField_InertFlipsWithAgentKind(t *testing.T) {
	f := NewAccountField(theme.Default())
	f.SetProfiles(sampleStatus(), sampleNow())

	f.SetAgentIsClaude(false)
	if f.Enabled() {
		t.Errorf("Enabled() = true after SetAgentIsClaude(false), want false")
	}
	inertFrame := fieldText(f, 60)
	if !strings.Contains(inertFrame, accountInertPlaceholder) {
		t.Errorf("View(60) while inert = %q, want it to contain %q", inertFrame, accountInertPlaceholder)
	}

	f.SetAgentIsClaude(true)
	if !f.Enabled() {
		t.Errorf("Enabled() = false after SetAgentIsClaude(true), want true")
	}
	claudeFrame := fieldText(f, 60)
	if strings.Contains(claudeFrame, accountInertPlaceholder) {
		t.Errorf("View(60) after re-enabling still contains the inert placeholder: %q", claudeFrame)
	}

	f.SetAgentIsClaude(false)
	if f.Enabled() {
		t.Errorf("Enabled() = true after flipping back to false, want false")
	}
}

// TestAccountField_InertIgnoresInputEvenWhenFocused is #182. The row is
// inert while the agent is not claude, but a click still focuses it
// (form.go's FocusByID ignores Enabled), and from there the arrows browsed
// and Enter pinned -- a pin app.accountPin then drops for the non-claude
// kind, so the row let you do something that did nothing. PlacementField
// and OptionsField already ignore input while inert; this is the same rule.
func TestAccountField_InertIgnoresInputEvenWhenFocused(t *testing.T) {
	f := NewAccountField(theme.Default())
	f.SetProfiles(sampleStatus(), sampleNow())
	f.SetAgentIsClaude(false)
	f.Focus()

	before, _ := f.picker.Selected()
	f.Update(key(tea.KeyDown, 0))
	f.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	if after, _ := f.picker.Selected(); after.ID != before.ID {
		t.Errorf("cursor moved from %q to %q on an inert row -- browsing a list that does not apply", before.ID, after.ID)
	}

	// Enter needs its own guard, because the cursor can already be off the
	// pin when the row goes inert: browse while the agent is claude, then
	// switch the agent away. SetAgentIsClaude leaves the cursor where it is.
	g := NewAccountField(theme.Default())
	g.SetProfiles(sampleStatus(), sampleNow())
	g.SetAgentIsClaude(true)
	browseTo(g, 1)
	g.SetAgentIsClaude(false)
	g.Focus()
	if g.Complete() {
		t.Error("Complete() = true on an inert row, want false so Enter advances instead of pinning")
	}
	if got := g.Pin(); got != "" {
		t.Errorf("Pin() = %q after Enter on an inert row, want \"\"", got)
	}
}

// TestAccountField_UnavailableIgnoresInput is the other inert state, and the
// one where the guard matters most. A clauth that failed at open leaves the
// row unavailable, and a later reload on account focus loads profiles
// without clearing that (app's handleClauthResult). The panel draws no list,
// but the picker behind it was live: ↓ ↓ ↵ committed a profile nobody could
// see, and for a claude agent that pin launches. Enabled() covers this state
// and agentIsClaude alone does not, which is what this test holds.
func TestAccountField_UnavailableIgnoresInput(t *testing.T) {
	f := NewAccountField(theme.Default())
	f.SetUnavailable("exit status 1: clauth crashed")
	f.SetAgentIsClaude(true)
	f.SetProfiles(sampleStatus(), sampleNow())
	f.Focus()

	before, _ := f.picker.Selected()
	f.Update(key(tea.KeyDown, 0))
	f.Update(key(tea.KeyDown, 0))
	if after, _ := f.picker.Selected(); after.ID != before.ID {
		t.Errorf("cursor moved from %q to %q under a list that is not drawn", before.ID, after.ID)
	}
	if f.Complete() {
		t.Error("Complete() = true with clauth unavailable, want false -- it would pin a profile nobody saw")
	}
	if got := f.Pin(); got != "" {
		t.Errorf("Pin() = %q with clauth unavailable, want \"\" -- the agent is claude, so this pin would launch", got)
	}
}

// TestAccountField_InertOffersNothingToChoose: an inert row does not look
// like a chooser. Its panel draws no list -- no cursor, no ✓, no click zone
// on a row that ignores clicks, and no legend saying the pin is what the
// session launches under -- and its footer does not advertise ↑↓ and ↵,
// which it ignores. PlacementField and OptionsField already behave this way
// while inert.
func TestAccountField_InertOffersNothingToChoose(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(*AccountField)
		says  string
	}{
		{"not claude", func(f *AccountField) { f.SetAgentIsClaude(false) }, "switch the agent to claude to pin an account"},
		{"clauth unavailable", func(f *AccountField) {
			f.SetAgentIsClaude(true)
			f.SetUnavailable("exit status 1: clauth crashed")
		}, "exit status 1: clauth crashed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := NewAccountField(theme.Default())
			f.SetProfiles(sampleStatus(), sampleNow())
			f.SetNotes([]string{"[clauth] launcher is not on PATH"})
			tc.setup(f)

			panel := ansi.Strip(f.Panel(80, 6))
			if !strings.Contains(panel, tc.says) {
				t.Errorf("panel does not say %q:\n%s", tc.says, panel)
			}
			// The list's rows, its legend, the count beside it, and the notes
			// about how accounts launch: all of it describes a chooser that is
			// not there.
			for _, row := range []string{"alpha", "beta", accountActiveLabel, "launches under", accountCountMany, "launcher"} {
				if strings.Contains(panel, row) {
					t.Errorf("inert panel still draws %q:\n%s", row, panel)
				}
			}
			if got := f.PanelRows(); got != 1 {
				t.Errorf("PanelRows() = %d, want 1 -- the one sentence", got)
			}

			footer := ansi.Strip(fieldFrame(theme.Default(), f).ViewAt(80, 24))
			if strings.Contains(footer, "↵ pin") || strings.Contains(footer, "browse") {
				t.Errorf("footer advertises keys the inert row ignores:\n%s", footer)
			}
			if !strings.Contains(footer, "nothing to set here") {
				t.Errorf("footer does not say there is nothing to set:\n%s", footer)
			}
		})
	}
}

// browseTo walks the account cursor down n rows WITHOUT committing --
// the gesture that used to pin an account by accident (v3 spec §10.3) and
// now does not.
func browseTo(f *AccountField, downs int) {
	for i := 0; i < downs; i++ {
		f.Update(key(tea.KeyDown, 0))
	}
}

// TestAccountField_BrowsingDoesNotPin is v3 spec §10.3, and it is a
// CORRECTNESS test rather than a cosmetic one: Pin() feeds
// plan.Input.AccountPin, so before this the session really did launch
// under `clauth <whatever row the cursor was resting on>`. Tabbing onto
// this row and pressing Down once was enough.
func TestAccountField_BrowsingDoesNotPin(t *testing.T) {
	f := NewAccountField(theme.Default())
	f.SetAgentIsClaude(true)
	f.SetProfiles(sampleStatus(), sampleNow())

	browseTo(f, 1) // active -> alpha, cursor only
	if got := f.Pin(); got != "" {
		t.Fatalf("Pin() after one Down = %q, want \"\" -- moving the cursor is browsing, not choosing", got)
	}
	browseTo(f, 3) // ... and off the end, still nothing committed
	if got := f.Pin(); got != "" {
		t.Fatalf("Pin() after walking the whole list = %q, want \"\"", got)
	}
}

// TestAccountField_EnterCommitsThePin is the other half: the deliberate
// gesture works, it is reversible in the same place, and a second press
// reports false so form.go's handleKey falls through to a plain advance.
func TestAccountField_EnterCommitsThePin(t *testing.T) {
	f := NewAccountField(theme.Default())
	f.SetAgentIsClaude(true)
	f.SetProfiles(sampleStatus(), sampleNow())

	browseTo(f, 1)
	if !f.Complete() {
		t.Fatal("Complete() on a row that is not the pin = false, want true (it moved the pin)")
	}
	if got := f.Pin(); got != "alpha" {
		t.Fatalf("Pin() after committing = %q, want %q", got, "alpha")
	}
	if f.Complete() {
		t.Error("a second Complete() on the same row = true, want false so the key advances instead")
	}

	browseTo(f, 1)
	if !f.Complete() {
		t.Fatal("Complete() after moving on = false, want true")
	}
	if got := f.Pin(); got != "beta" {
		t.Fatalf("Pin() after committing the next row = %q, want %q", got, "beta")
	}

	// Committing on the `active` sentinel REMOVES the pin: the same
	// gesture in the same place, which is why it is a row and not a key.
	f.Update(key(tea.KeyUp, 0))
	f.Update(key(tea.KeyUp, 0))
	if !f.Complete() {
		t.Fatal("Complete() back on the active row = false, want true")
	}
	if got := f.Pin(); got != "" {
		t.Fatalf("Pin() after committing the active row = %q, want \"\"", got)
	}
}

// TestAccountField_CommittingMarksTheRowWithoutMovingTheCursor pins what
// the ✓ is for. commitPin re-feeds the picker at the SAME version, so the
// mark moves and the cursor does not.
func TestAccountField_CommittingMarksTheRowWithoutMovingTheCursor(t *testing.T) {
	f := NewAccountField(theme.Default())
	f.SetAgentIsClaude(true)
	f.SetProfiles(sampleStatus(), sampleNow())

	browseTo(f, 2) // active -> alpha -> beta
	f.Complete()
	sel, ok := f.picker.Selected()
	if !ok || sel.ID != "beta" {
		t.Fatalf("cursor after committing = %+v, want it still on beta", sel)
	}
	if !sel.Current {
		t.Error("the committed row is not marked Current, so nothing on screen says which profile is pinned")
	}

	browseTo(f, 1) // beta -> gamma, browsing again
	if sel, _ := f.picker.Selected(); sel.Current {
		t.Error("the row under the cursor is marked Current after merely browsing to it")
	}
}

// TestAccountField_SetPin pins the new config-default pre-selection
// setter (Task 20b, spec §12's `[clauth] default`): a real profile name
// moves the pin; "" and the config's own "active" sentinel are both
// no-ops; an unknown name is also a no-op (never guess).
func TestAccountField_SetPin(t *testing.T) {
	f := NewAccountField(theme.Default())
	f.SetAgentIsClaude(true)
	f.SetProfiles(sampleStatus(), sampleNow())

	f.SetPin("")
	if got := f.Pin(); got != "" {
		t.Fatalf("Pin() after SetPin(\"\") = %q, want \"\" (no-op)", got)
	}
	f.SetPin("active")
	if got := f.Pin(); got != "" {
		t.Fatalf("Pin() after SetPin(\"active\") = %q, want \"\" (no-op)", got)
	}
	f.SetPin("does-not-exist")
	if got := f.Pin(); got != "" {
		t.Fatalf("Pin() after SetPin(\"does-not-exist\") = %q, want \"\" (no-op, never guess)", got)
	}

	f.SetPin("beta")
	if got := f.Pin(); got != "beta" {
		t.Fatalf("Pin() after SetPin(\"beta\") = %q, want %q", got, "beta")
	}
}

// TestAccountField_SetVerdict pins the new submit-time blocking verdict
// (fix round 1: an auth-blocked submit previously surfaced no NEW
// message at all -- only the picker row's own pre-existing marker, which
// was already visible before the blocked Create press, making the block
// look like it silently did nothing). The verdict must render on the
// hint row while it still matches the CURRENT pin, and stop rendering
// the moment the pin moves away -- the same staleness-by-comparison
// discipline TitleField.SetVerdict already uses, with no separate Clear
// call.
func TestAccountField_SetVerdict(t *testing.T) {
	f := NewAccountField(theme.Default())
	f.SetAgentIsClaude(true)
	f.SetProfiles(sampleStatus(), sampleNow())
	f.SetPin("beta")

	// The pre-existing `auth failed` badge on beta's own row is not the
	// verdict and never was; what must be absent is the verdict TEXT.
	frame := fieldText(f, 60)
	if strings.Contains(frame, "blocked") {
		t.Fatalf("View(60) before SetVerdict already shows a verdict: %q", frame)
	}

	f.SetVerdict(f.Pin(), "blocked — auth: expired")
	frame = fieldText(f, 60)
	if !strings.Contains(frame, "blocked — auth: expired") {
		t.Fatalf("View(60) after SetVerdict = %q, want it to contain the verdict text", frame)
	}

	// Moving the pin away must silently drop the now-stale verdict.
	f.SetPin("gamma")
	frame = fieldText(f, 60)
	if strings.Contains(frame, "blocked — auth: expired") {
		t.Fatalf("View(60) after moving the pin away still shows the stale verdict: %q", frame)
	}
}

// TestAccountField_SetProfilesRefreshPreservesPinByName mirrors
// field_worktree.go's identical same-version-refresh test: a later
// SetProfiles call (e.g. a re-poll on account focus, spec §8) must not
// silently bounce the user's pin back to "active".
func TestAccountField_SetProfilesRefreshPreservesPinByName(t *testing.T) {
	f := NewAccountField(theme.Default())
	f.SetAgentIsClaude(true)
	f.SetProfiles(sampleStatus(), sampleNow())
	browseTo(f, 2)
	f.Complete()
	if got := f.Pin(); got != "beta" {
		t.Fatalf("setup: Pin() = %q, want %q", got, "beta")
	}

	// A re-poll with reordered profiles.
	refreshed := sampleStatus()
	refreshed.Profiles[0], refreshed.Profiles[1] = refreshed.Profiles[1], refreshed.Profiles[0]
	f.SetProfiles(refreshed, sampleNow())

	if got := f.Pin(); got != "beta" {
		t.Errorf("Pin() after a reordering SetProfiles refresh = %q, want %q (preserved by name)", got, "beta")
	}
}

// TestAccountField_DegradedRendersNameOnly pins spec §11's own contract: a
// schema clauth.ParseStatus does not know must degrade every row beyond
// Name.
func TestAccountField_DegradedRendersNameOnly(t *testing.T) {
	f := NewAccountField(theme.Default())
	f.SetAgentIsClaude(true)
	status := sampleStatus()
	status.Degraded = true
	f.SetProfiles(status, sampleNow())

	frame := fieldText(f, 60)
	// The needle has to move with sampleStatus: it names what the auth
	// state RENDERS as, so a fixture change that silently emptied it would
	// leave this assertion testing nothing.
	if strings.Contains(frame, "Team") || strings.Contains(frame, accountWarnAuthFailed) {
		t.Errorf("View(60) while degraded = %q, want no tier/auth_status text", frame)
	}
	if !strings.Contains(frame, "alpha") {
		t.Errorf("View(60) while degraded = %q, want the profile name still shown", frame)
	}
}

// TestAccountField_WarnsOnAuthFailedAndRateLimited pins spec §6 field 7's
// "visibly marked" contract for both conditions the brief names.
func TestAccountField_WarnsOnAuthFailedAndRateLimited(t *testing.T) {
	f := NewAccountField(theme.Default())
	f.SetAgentIsClaude(true)
	f.SetProfiles(sampleStatus(), sampleNow())

	frame := fieldText(f, 60)
	if !strings.Contains(frame, accountWarnAuthFailed) {
		t.Errorf("View(60) = %q, want it to contain the auth-failed marker for beta", frame)
	}
	if !strings.Contains(frame, accountWarnRateLimited) {
		t.Errorf("View(60) = %q, want it to contain the rate-limited marker for gamma", frame)
	}
}

// TestAccountBadgeIsTonedByAuthVerdict asserts the auth vocabulary and its
// tone as a MAPPING, the way TestAccountAutoBadgeIsTonedByState asserts the
// auto row's, and for the same reason: a frame pins whichever states its
// fixture happens to hold, and says nothing about which tone each state
// should have.
//
// The mapping is #243's whole point. `expired` is an OAuth token past its
// expiry whose refresh has not run -- the launch hands its refresh token
// straight to `claude` -- so it is Warning and says the word clauth itself
// uses. `broken` is a credential rejected as revoked, so it keeps Danger
// and the remedy that is actually the remedy.
//
// The last three rows are the ones that keep `broken` from creeping back
// into meaning "not ok". `expiring` is schema 1's spelling of `expired`,
// which this plugin's documented clauth floor still writes; `unknown` is a
// codex profile with no usage cache, which joined the set additively under
// schema 2; and `revoked` stands for the next such arrival. Painting any of
// them red would be a false alarm, and two of the three are not hypothetical.
func TestAccountBadgeIsTonedByAuthVerdict(t *testing.T) {
	for _, tc := range []struct {
		name      string
		status    string
		wantBadge string
		wantTone  widgets.Tone
	}{
		{"ok", clauth.AuthOK, "", widgets.ToneWarning},
		{"absent", "", "", widgets.ToneWarning},
		{"expired", clauth.AuthExpired, accountWarnAuthExpired, widgets.ToneWarning},
		{"broken", clauth.AuthBroken, accountWarnAuthFailed, widgets.ToneDanger},
		{"expiring", clauth.AuthExpiring, accountWarnAuthExpired, widgets.ToneWarning},
		{"unknown", clauth.AuthUnknown, "", widgets.ToneWarning},
		{"unrecognized", "revoked", "revoked", widgets.ToneWarning},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := NewAccountField(theme.Default())
			f.SetAgentIsClaude(true)
			f.SetProfiles(clauth.Status{Profiles: []clauth.Profile{
				{Name: "solo", Tier: "Team", AuthStatus: tc.status,
					Windows: []clauth.Window{{Label: "5h", UtilizationPct: 12}}},
			}}, sampleNow())

			item := f.profileItem(f.status.Profiles[0], accountListWhole)
			if item.Badge != tc.wantBadge {
				t.Fatalf("auth_status %q rendered badge %q, want %q", tc.status, item.Badge, tc.wantBadge)
			}
			if tc.wantBadge == "" {
				return
			}
			if item.BadgeTone != tc.wantTone {
				t.Errorf("auth_status %q rendered badge tone %v, want %v", tc.status, item.BadgeTone, tc.wantTone)
			}
		})
	}
}

// TestUnrecognizedAuthWordIsCapped: the badge column is sized over every
// row, so an unfamiliar value -- whose length nothing in this package
// controls -- must not be able to widen it past what `rate limited` already
// costs, which is what every account frame is laid out around.
func TestUnrecognizedAuthWordIsCapped(t *testing.T) {
	long := strings.Repeat("x", 80)
	if got := unrecognizedAuthWord(long); len(got) != len(accountWarnRateLimited) {
		t.Errorf("a %d-character value rendered %d cells, want at most %d", len(long), len(got), len(accountWarnRateLimited))
	}
	if got := unrecognizedAuthWord("revoked"); got != "revoked" {
		t.Errorf("a short value was altered: %q", got)
	}
}

// TestAccountBadgePrefersTheActionableWarning pins the three-way precedence
// accountWarning now has to make, and which did not exist while every
// non-"ok" status was a failure: dead beats a spent window, and a spent
// window beats `expired`.
//
// The middle case is the one worth the test. A profile both expired and at
// 98% used to show the auth word unconditionally, because auth was checked
// first and every non-"ok" value was the same kind of bad. Now the auth
// half of that pair fixes itself and the window does not, so hiding the
// rate limit behind it would hide the only half the user can act on.
func TestAccountBadgePrefersTheActionableWarning(t *testing.T) {
	spent := []clauth.Window{{Label: "5h", UtilizationPct: 98}}
	for _, tc := range []struct {
		name   string
		status string
		want   string
	}{
		{"broken beats a spent window", clauth.AuthBroken, accountWarnAuthFailed},
		{"a spent window beats expired", clauth.AuthExpired, accountWarnRateLimited},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := NewAccountField(theme.Default())
			f.SetAgentIsClaude(true)
			f.SetProfiles(clauth.Status{Profiles: []clauth.Profile{
				{Name: "solo", Tier: "Team", AuthStatus: tc.status, Windows: spent},
			}}, sampleNow())

			if got := f.profileItem(f.status.Profiles[0], accountListWhole).Badge; got != tc.want {
				t.Errorf("badge for %q at 98%% = %q, want %q", tc.status, got, tc.want)
			}
		})
	}
}

// TestAccountField_HealthyProfileCarriesNoWarning is the negative case:
// alpha (auth ok, well under 100%) must not be marked.
func TestAccountField_HealthyProfileCarriesNoWarning(t *testing.T) {
	f := NewAccountField(theme.Default())
	status := clauth.Status{Profiles: []clauth.Profile{
		{Name: "solo", Tier: "Team", AuthStatus: "ok", Windows: []clauth.Window{{Label: "5h", UtilizationPct: 12}}},
	}}
	f.SetAgentIsClaude(true)
	f.SetProfiles(status, sampleNow())

	frame := fieldText(f, 60)
	if strings.Contains(frame, accountWarnAuthFailed) || strings.Contains(frame, accountWarnRateLimited) {
		t.Errorf("View(60) = %q, want no warning markers for a healthy profile", frame)
	}
	if !strings.Contains(frame, "5h 12%") {
		t.Errorf("View(60) = %q, want the 5h utilization shown", frame)
	}
}

// TestAccountField_EmptyProfileNameSkipped pins the review fix directly:
// a profile with an empty Name must not become its own row -- clauth's
// Profile.Name is unvalidated external JSON (internal/clauth/status.go's
// ParseStatus enforces neither non-emptiness nor uniqueness), and an
// empty-ID row would otherwise be indistinguishable from the "active"
// sentinel at the Pin() boundary ("" == no pin).
func TestAccountField_EmptyProfileNameSkipped(t *testing.T) {
	f := NewAccountField(theme.Default())
	f.SetAgentIsClaude(true)
	f.SetProfiles(clauth.Status{Profiles: []clauth.Profile{
		{Name: "", Tier: "Team", AuthStatus: "ok"},
		{Name: "real", Tier: "Team", AuthStatus: "ok"},
	}}, sampleNow())

	browseTo(f, 1) // active -> the only real row (empty-name profile skipped)
	f.Complete()
	if got := f.Pin(); got != "real" {
		t.Fatalf("Pin() after one Down = %q, want %q (the empty-name profile must not occupy a row)", got, "real")
	}

	// A further Down must clamp on the same last real row -- if the
	// empty-name profile had produced its own row, this would instead
	// leave the cursor on it and the commit below would pin "".
	browseTo(f, 1)
	f.Complete()
	if got := f.Pin(); got != "real" {
		t.Fatalf("Pin() after a second (clamped) Down = %q, want %q", got, "real")
	}
}

// TestAccountField_DuplicateProfileNamesDeduped pins the review fix's
// other half: two profiles sharing a Name must yield exactly one row
// (first-seen wins, mirroring field_worktree.go's identical seen-map
// guard for base refs), so widgets.Picker's own first-match-wins ID
// lookup never has two rows to disambiguate between.
func TestAccountField_DuplicateProfileNamesDeduped(t *testing.T) {
	f := NewAccountField(theme.Default())
	f.SetAgentIsClaude(true)
	f.SetProfiles(clauth.Status{Profiles: []clauth.Profile{
		{Name: "dup", Tier: "Team", AuthStatus: "ok"},
		{Name: "dup", Tier: "Max 20x", AuthStatus: "expired"}, // same name -- must not add a second row
		{Name: "unique", Tier: "Team", AuthStatus: "ok"},
	}}, sampleNow())

	browseTo(f, 1) // active -> dup (first-seen wins)
	f.Complete()
	if got := f.Pin(); got != "dup" {
		t.Fatalf("Pin() after one Down = %q, want %q", got, "dup")
	}
	f.Update(key(tea.KeyDown, 0)) // dup -> unique (the second "dup" must not have its own row)
	f.Complete()
	if got := f.Pin(); got != "unique" {
		t.Fatalf("Pin() after two Downs = %q, want %q (a duplicate name must yield exactly one row)", got, "unique")
	}
	// Clamped: a third Down must stay on "unique", confirming there is no
	// hidden extra row for the second "dup" profile.
	f.Update(key(tea.KeyDown, 0))
	if got := f.Pin(); got != "unique" {
		t.Fatalf("Pin() after three (clamped) Downs = %q, want %q", got, "unique")
	}
}

func TestAccountField_NoPanicOnDegenerateWidth(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("AccountField panicked: %v", r)
		}
	}()
	f := NewAccountField(theme.Default())
	_ = f.Row(0)
	_ = f.Panel(0, f.PanelRows())
	_ = f.Row(-3)
	_ = f.Panel(-3, f.PanelRows())
}

func TestAccountField_NoPanicBeforeSetProfiles(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("AccountField panicked before SetProfiles: %v", r)
		}
	}()
	f := NewAccountField(theme.Default())
	f.SetAgentIsClaude(true)
	_ = f.Row(60)
	_ = f.Panel(60, f.PanelRows())
	f.Update(key(tea.KeyDown, 0))
	f.Update(key(tea.KeyUp, 0))
	_ = f.Pin()
}

// TestAccountResetText pins the panel's reset cell. The zero-padding is
// the load-bearing part: `2h5m` and `2h11m` are different widths, and a
// column that changes width re-lays the whole table on a list that
// re-renders every keystroke.
func TestAccountResetText(t *testing.T) {
	now := sampleNow()
	cases := []struct {
		name string
		in   time.Duration
		want string
	}{
		// The day tier, which the live panel is what asked for: clauth's
		// second window is SEVEN days, so `in 110h07m` was an ordinary
		// reading rather than a corner.
		{"days and hours", 4*24*time.Hour + 14*time.Hour, "in 4d14h"},
		{"exactly a day", 24 * time.Hour, "in 1d00h"},
		{"one minute short of a day stays in hours", 24*time.Hour - time.Minute, "in 23h59m"},
		{"a full seven-day window", 7 * 24 * time.Hour, "in 7d00h"},

		{"hours and minutes", 2*time.Hour + 11*time.Minute, "in 2h11m"},
		{"minutes are zero padded past the first hour", 2*time.Hour + 5*time.Minute, "in 2h05m"},
		{"exactly an hour", time.Hour, "in 1h00m"},
		{"under an hour", 45 * time.Minute, "in 45m"},
		{"a single minute", time.Minute, "in 1m"},

		// clauth's feed can be minutes behind the clock, and a negative
		// countdown says nothing a reader can use.
		{"already due", 0, "due"},
		{"overdue", -30 * time.Minute, "due"},
		// Rounded to the minute, so the last half-minute reads `due`
		// rather than `in 0m`.
		{"under half a minute", 20 * time.Second, "due"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := accountResetText(now.Add(c.in), now); got != c.want {
				t.Errorf("accountResetText(now+%v, now) = %q, want %q", c.in, got, c.want)
			}
		})
	}

	// The padding's real promise, swept rather than sampled: the LOWER
	// unit is always two digits, so `2h5m` never appears beside `2h11m`
	// and the readings sort by eye.
	//
	// It is not that every reading is the same width -- `in 10h00m` is a
	// cell wider than `in 2h47m`, and a seven-day window reaches both.
	// The column absorbs that, because it is measured over the whole
	// filtered set: the widths differ per PROFILE, which is stable, not
	// per keystroke.
	lower := regexp.MustCompile(`^in \d+[dh]\d\d[hm]$`)
	for m := 60; m < 9*24*60; m++ {
		got := accountResetText(now.Add(time.Duration(m)*time.Minute), now)
		if !lower.MatchString(got) {
			t.Fatalf("at %d minutes the reset cell = %q, want a two-digit lower unit", m, got)
		}
	}
}

// TestAccountField_LiveProfileIsMarked is the question the author asked
// that the screen could not answer: *what is the active account*. clauth
// reports it, the app has always read it as a lookup key, and nothing
// ever displayed it (v3 spec §10.2).
func TestAccountField_LiveProfileIsMarked(t *testing.T) {
	f := NewAccountField(theme.Default())
	f.SetAgentIsClaude(true)
	f.SetProfiles(sampleStatus(), sampleNow()) // ActiveProfile: "alpha"

	panel := ansi.Strip(f.Panel(101, f.PanelRows()))
	if !strings.Contains(panel, "alpha "+accountLiveGlyph) {
		t.Errorf("panel does not mark the live profile:\n%s", panel)
	}
	for _, other := range []string{"beta " + accountLiveGlyph, "gamma " + accountLiveGlyph} {
		if strings.Contains(panel, other) {
			t.Errorf("panel marks %q as live too:\n%s", other, panel)
		}
	}
	if !strings.Contains(panel, accountLiveLegend) {
		t.Errorf("panel does not explain the glyph it just drew:\n%s", panel)
	}

	// With no live profile among the rows there is no glyph to explain,
	// so the line goes back to saying what the `active` row means.
	orphaned := sampleStatus()
	orphaned.ActiveProfile = "vanished"
	f.SetProfiles(orphaned, sampleNow())
	panel = ansi.Strip(f.Panel(101, f.PanelRows()))
	if strings.Contains(panel, accountLiveGlyph) {
		t.Errorf("panel draws the live glyph with no live profile on it:\n%s", panel)
	}
	if !strings.Contains(panel, accountActiveHint) {
		t.Errorf("panel explains a glyph that is not there instead of the `active` row:\n%s", panel)
	}
}

// TestAccountField_PanelDropsTheResetColumnRatherThanEliding pins the
// widths on either side of PickerColumn.DropBelow. Before it, a narrow
// terminal ended every profile row in a lone `…` where `in 2h11m` should be:
// three cells spent saying nothing.
func TestAccountField_PanelDropsTheResetColumnRatherThanEliding(t *testing.T) {
	// Every figure still fits here, and accountResetMinCells more do not.
	const tooNarrowForTheReset = 58
	f := NewAccountField(theme.Default())
	f.SetAgentIsClaude(true)
	f.SetProfiles(sampleStatus(), sampleNow())

	wide := ansi.Strip(f.Panel(101, f.PanelRows()))
	if !strings.Contains(wide, "in 2h11m") {
		t.Errorf("the shipped width does not carry the reset column:\n%s", wide)
	}

	narrow := ansi.Strip(f.Panel(tooNarrowForTheReset, f.PanelRows()))
	if strings.Contains(narrow, "in 2h") {
		t.Errorf("%d cells fits the reset column after all -- this test no longer covers the drop:\n%s", tooNarrowForTheReset, narrow)
	}
	if strings.Contains(narrow, "…") {
		t.Errorf("a column was elided to nothing instead of being dropped:\n%s", narrow)
	}
	// The columns the reset time made room for are all still whole.
	for _, want := range []string{"Max 20x", "5h 12%", "7d 40%"} {
		if !strings.Contains(narrow, want) {
			t.Errorf("dropping the reset column cost %q too:\n%s", want, narrow)
		}
	}

	// One cell more and the reset time is cut, not dropped.
	cut := ansi.Strip(f.Panel(tooNarrowForTheReset+1, f.PanelRows()))
	if !strings.Contains(cut, "in 2h…") {
		t.Errorf("at %d the reset time is not cut to accountResetMinCells:\n%s", tooNarrowForTheReset+1, cut)
	}
}

// pct is one utilisation percentage as AccountPickerPreview carries it --
// a pointer, because 0% and "not reported" are opposite facts.
func pct(v float64) *float64 { return &v }

// accountFieldWithPicker is the account field as it stands on a machine that
// has configured AND probed an account picker: two profiles, claude selected,
// the auto row present.
func accountFieldWithPicker(t *testing.T) *AccountField {
	t.Helper()
	f := NewAccountField(theme.Default())
	f.SetAgentIsClaude(true)
	f.SetProfiles(clauth.Status{Schema: 1, ActiveProfile: "alpha-1", Profiles: []clauth.Profile{
		{Name: "alpha-1", Tier: "Max", AuthStatus: "ok"},
		{Name: "alpha-2", Tier: "Max", AuthStatus: "ok"},
	}}, sampleNow())
	f.SetPickerAvailable(true)
	return f
}

// With no picker there is no auto row at all -- the normal case for everyone
// who has not configured one, and the state every existing frame pins.
func TestAccountNoAutoRowWithoutAPicker(t *testing.T) {
	f := NewAccountField(theme.Default())
	f.SetAgentIsClaude(true)
	if f.IsAuto() {
		t.Fatal("IsAuto() must be false with no picker configured")
	}
	if strings.Contains(ansi.Strip(f.Panel(80, 10)), AccountAutoLabel) {
		t.Fatalf("panel should carry no auto row:\n%s", ansi.Strip(f.Panel(80, 10)))
	}
}

// With a picker, auto is the first row AND the resting selection: the user
// configured a picker in order to be picked for.
func TestAccountAutoIsFirstAndCurrentWhenAPickerExists(t *testing.T) {
	f := accountFieldWithPicker(t)
	if !f.IsAuto() {
		t.Fatal("IsAuto() must be true when a picker exists and nothing else is pinned")
	}
	if f.Pin() != "" {
		t.Fatalf("Pin() = %q; auto is not itself a pin -- the app resolves it", f.Pin())
	}
	panel := ansi.Strip(f.Panel(80, 10))
	autoAt := strings.Index(panel, AccountAutoLabel)
	activeAt := strings.Index(panel, accountActiveLabel)
	if autoAt < 0 || activeAt < 0 || autoAt > activeAt {
		t.Fatalf("auto must be the first row:\n%s", panel)
	}
}

// A configured [clauth] default beats auto: naming a profile is a stronger
// statement than configuring a picker, and SetPin is what carries it.
func TestAccountSetPinBeatsAuto(t *testing.T) {
	f := accountFieldWithPicker(t)
	f.SetPin("alpha-2")
	if f.IsAuto() {
		t.Fatal("a named pin must clear auto")
	}
	if f.Pin() != "alpha-2" {
		t.Fatalf("Pin() = %q", f.Pin())
	}
}

func TestAccountAutoRowShowsThePickersAnswer(t *testing.T) {
	f := accountFieldWithPicker(t)
	f.SetPickerPreview(AccountPickerPreview{Profile: "alpha-1", Tier: "Max", FiveHourPct: pct(3), WeeklyPct: pct(11)})
	row := ansi.Strip(f.Row(72))
	for _, want := range []string{"auto", "alpha-1", "5h 3%", "7d 11%"} {
		if !strings.Contains(row, want) {
			t.Fatalf("row %q should contain %q", row, want)
		}
	}
}

// The auto row marks a window at the warn threshold exactly as a named row
// does (#384). It used to draw every figure in plain text, so the picker's
// `7d 100%` read like `7d 3%`.
func TestAccountAutoRowWarnsAtTheThreshold(t *testing.T) {
	warned := ansiColor(theme.Default().Warning)

	for _, c := range []struct {
		pct  float64
		warn bool
	}{{3, false}, {94, false}, {95, true}, {100, true}} {
		f := accountFieldWithPicker(t)
		f.SetPickerPreview(AccountPickerPreview{Profile: "alpha-1", Tier: "Max", WeeklyPct: pct(c.pct)})

		if got := strings.Contains(f.Row(72), warned); got != c.warn {
			t.Errorf("at %.0f%% the auto row carries the warning color = %v, want %v (threshold is %.0f)",
				c.pct, got, c.warn, accountWarnThreshold)
		}
	}
}

// The session model's own window follows the shared ones, under the picker's
// label: an account at 65% of its week can be at 100% for one model.
func TestAccountAutoRowShowsTheModelsOwnWindow(t *testing.T) {
	f := accountFieldWithPicker(t)
	f.SetPickerPreview(AccountPickerPreview{
		Profile: "alpha-1", Tier: "Max", WeeklyPct: pct(65),
		ModelWindowLabel: "7d fable", ModelWindowPct: pct(100),
	})

	if got, want := rowText(f.Row(72)), "auto → alpha-1 · Max · 7d 65% · 7d fable 100%"; got != want {
		t.Errorf("Row = %q, want %q", got, want)
	}
	if !strings.Contains(f.Row(72), ansiColor(theme.Default().Warning)) {
		t.Error("a spent model window does not carry the warning color; the shared window at 65% cannot supply it")
	}
}

// A pick the picker made with a reservation says so on the row, in the
// picker's own word and in the warning color.
func TestAccountAutoRowNamesAPickThatIsNotOrdinary(t *testing.T) {
	f := accountFieldWithPicker(t)
	f.SetPickerPreview(AccountPickerPreview{Profile: "alpha-0", Tier: "Max", WeeklyPct: pct(40), PickClass: "unknown"})

	if got, want := rowText(f.Row(72)), "auto → alpha-0 · Max · 7d 40% · unknown"; got != want {
		t.Errorf("Row = %q, want %q", got, want)
	}
	if !strings.Contains(f.Row(72), ansiColor(theme.Default().Warning)) {
		t.Error("the class does not carry the warning color; the window at 40% cannot supply it")
	}
}

// A row too narrow for everything drops what only informs before what warns
// (#384). It used to fall back to one plain run the moment the parts alone
// were as wide as the row, and the first fix for that kept the parts in
// order and cut the end: at 64 columns the row read `… · Max 20x · 5h 40% …`
// and the spent windows were the part that went.
func TestAccountAutoRowKeepsWhatWarnsWhenItDoesNotFit(t *testing.T) {
	f := accountFieldWithPicker(t)
	f.SetPickerPreview(AccountPickerPreview{
		Profile: "a-long-profile-name-7", Tier: "Max 20x", FiveHourPct: pct(40), WeeklyPct: pct(100),
		ModelWindowLabel: "7d fable", ModelWindowPct: pct(100), PickClass: "weekly-spent",
	})

	// The value column of a 64-column popup.
	const narrow = 49
	row := f.Row(narrow)
	got := rowText(row)

	for _, warning := range []string{"7d 100%", "7d fable 100%"} {
		if !strings.Contains(got, warning) {
			t.Errorf("Row = %q, want it to keep %q", got, warning)
		}
	}
	for _, informing := range []string{"Max 20x", "5h 40%"} {
		if strings.Contains(got, informing) {
			t.Errorf("Row = %q, want %q dropped before anything that warns", got, informing)
		}
	}
	if !strings.HasPrefix(got, "auto → a-lo") {
		t.Errorf("Row = %q, want it still to start naming the account", got)
	}
	// The class warns too, so it is cut at the row's end and not dropped
	// with the plan.
	if !strings.Contains(got, "weekly") {
		t.Errorf("Row = %q, want the class kept as far as it fits", got)
	}
	if !strings.Contains(row, ansiColor(theme.Default().Warning)) {
		t.Errorf("the narrow row carries no warning color: %q", got)
	}
	if width := lipgloss.Width(row); width != narrow {
		t.Errorf("Row is %d cells wide, want %d", width, narrow)
	}
}

// The same rule on a hand-pinned profile's row: the dead credential is the
// part a narrow row keeps.
func TestAccountField_NarrowRowKeepsTheAuthWord(t *testing.T) {
	f := NewAccountField(theme.Default())
	f.SetAgentIsClaude(true)
	f.SetProfiles(sampleStatus(), sampleNow())
	f.SetPin("beta") // auth_status "broken"

	if got, want := rowText(f.Row(22)), "beta · sign in again"; got != want {
		t.Errorf("Row = %q, want %q", got, want)
	}
}

// The head gives up cells before any part is dropped: a row twenty cells
// short of everything still shows everything, with the account's name cut.
func TestAccountAutoRowCutsTheNameBeforeItDropsAPart(t *testing.T) {
	f := accountFieldWithPicker(t)
	f.SetPickerPreview(AccountPickerPreview{
		Profile: "a-long-profile-name-7", Tier: "Max 20x", FiveHourPct: pct(40), WeeklyPct: pct(100),
		ModelWindowLabel: "7d fable", ModelWindowPct: pct(100), PickClass: "weekly-spent",
	})

	const want = "auto → a-long-profil… · Max 20x · 5h 40% · 7d 100% · 7d fable 100% · weekly-spent"
	if got := rowText(f.Row(lipgloss.Width(want))); got != want {
		t.Errorf("Row = %q, want %q", got, want)
	}
}

// An auth state is a part that warns, whichever of the three it is: on a
// row with room for the name and little else it is what remains, in its own
// color, and is not dropped with the plan and the windows.
func TestAccountField_VeryNarrowRowKeepsTheAuthStateInItsColor(t *testing.T) {
	palette := theme.Default()
	for _, tc := range []struct {
		name       string
		authStatus string
		wantColor  theme.Color
	}{
		{"a dead credential", clauth.AuthBroken, palette.Danger},
		{"a token between refreshes", clauth.AuthExpired, palette.Warning},
		{"a state clauth added since", "quarantined", palette.Warning},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status := sampleStatus()
			status.Profiles[1].AuthStatus = tc.authStatus
			f := NewAccountField(palette)
			f.SetAgentIsClaude(true)
			f.SetProfiles(status, sampleNow())
			f.SetPin("beta")

			row := f.Row(12)

			if !strings.Contains(row, ansiColor(tc.wantColor)) {
				t.Errorf("Row = %q carries nothing in the auth state's color", rowText(row))
			}
			if got := rowText(row); !strings.HasPrefix(got, "beta · ") {
				t.Errorf("Row = %q, want the name and then the auth state", got)
			}
		})
	}
}

// With nothing left to drop, the parts that warn are drawn in order until
// the cells run out, each in its own color, and the row ends in the ellipsis.
func TestAccountAutoRowCutsTheEndWhenEvenTheWarningsDoNotFit(t *testing.T) {
	f := accountFieldWithPicker(t)
	f.SetPickerPreview(AccountPickerPreview{
		Profile: "a-long-profile-name-7", WeeklyPct: pct(100),
		ModelWindowLabel: "7d fable", ModelWindowPct: pct(100), PickClass: "weekly-spent",
	})

	const veryNarrow = 30
	row := f.Row(veryNarrow)
	got := rowText(row)

	if !strings.Contains(got, "7d 100%") || !strings.HasSuffix(got, widgets.Ellipsis) {
		t.Errorf("Row = %q, want the first warning whole and the row ending in %q", got, widgets.Ellipsis)
	}
	if !strings.Contains(row, ansiColor(theme.Default().Warning)) {
		t.Errorf("the very narrow row carries no warning color: %q", got)
	}
	if width := lipgloss.Width(row); width != veryNarrow {
		t.Errorf("Row is %d cells wide, want %d", width, veryNarrow)
	}
}

// A picker's class is a word. One that sends a sentence gets a word's room
// on the row, so it cannot push the figures off it.
func TestAccountAutoRowGivesAClassAWordsRoom(t *testing.T) {
	sentence := "this account was chosen because nothing else in the pool could be read at all"
	f := accountFieldWithPicker(t)
	f.SetPickerPreview(AccountPickerPreview{Profile: "alpha-0", Tier: "Max", WeeklyPct: pct(40), PickClass: sentence})

	// Wide enough for the whole sentence, so the cut is the class's own
	// and not the row running out.
	const wide = 200
	want := "auto → alpha-0 · Max · 7d 40% · this account was chosen" + widgets.Ellipsis

	if got := rowText(f.Row(wide)); got != want {
		t.Errorf("Row = %q, want %q", got, want)
	}
}

// A window the picker did not label is still a window: the figure is drawn,
// and marked, with whatever label it has.
func TestAccountAutoRowShowsAnUnlabelledModelWindow(t *testing.T) {
	f := accountFieldWithPicker(t)
	f.SetPickerPreview(AccountPickerPreview{Profile: "alpha-0", Tier: "Max", WeeklyPct: pct(40), ModelWindowPct: pct(100)})

	if got, want := rowText(f.Row(72)), "auto → alpha-0 · Max · 7d 40% · 100%"; got != want {
		t.Errorf("Row = %q, want %q", got, want)
	}
	if !strings.Contains(f.Row(72), ansiColor(theme.Default().Warning)) {
		t.Error("a spent window with no label does not carry the warning color")
	}
}

// A row with no room for the reason still says there is one: it ends in the
// ellipsis at every width. Without that it read `auto`, which is what an idle
// picker reads as.
func TestAccountAutoRowRefusalWithNoRoomForTheReasonEndsInTheEllipsis(t *testing.T) {
	f := accountFieldWithPicker(t)
	f.SetPickerPreview(AccountPickerPreview{Refusal: longRefusal})

	for width, want := range map[int]string{1: "…", 5: "auto…", 7: "auto ·…", 8: "auto · …"} {
		if got := rowText(f.Row(width)); got != want {
			t.Errorf("Row(%d) = %q, want %q", width, got, want)
		}
		if got := lipgloss.Width(f.Row(width)); got != width {
			t.Errorf("Row(%d) is %d cells wide", width, got)
		}
	}
}

// A row narrower than its own head is the head cut with the ellipsis, as it
// was before the parts could be dropped: the head's floor is a floor on what
// it gives up to the parts, never on the row.
func TestAccountAutoRowNarrowerThanItsHeadEndsInTheEllipsis(t *testing.T) {
	f := accountFieldWithPicker(t)
	f.SetPickerPreview(AccountPickerPreview{
		Profile: "a-long-profile-name-7", Tier: "Max 20x", WeeklyPct: pct(100), PickClass: "weekly-spent",
	})

	if got, want := rowText(f.Row(8)), "auto → …"; got != want {
		t.Errorf("Row(8) = %q, want %q", got, want)
	}
}

// The same for a pick with nothing wrong with it (#389). The sweep below
// only judges rows that leave out a part that warns, so without this a change
// that cut the head to the row only when a part was kept went unnoticed.
func TestAccountAutoRowOfAnOrdinaryPickNarrowerThanItsHead(t *testing.T) {
	f := accountFieldWithPicker(t)
	f.SetPickerPreview(AccountPickerPreview{Profile: "a-long-profile-name-7", Tier: "Max", WeeklyPct: pct(11)})

	if got, want := rowText(f.Row(8)), "auto → …"; got != want {
		t.Errorf("Row(8) = %q, want %q", got, want)
	}
}

// A row marks what it left out once (#389). With the head already cut and
// one cell over, the next part was cut into that cell and the row read
// `auto → a-ve……`. With two to four cells over it ended ` ·…`, a separator
// with nothing behind it.
func TestAccountRowMarksACutOnce(t *testing.T) {
	t.Run("the head is already cut", func(t *testing.T) {
		f := accountFieldWithPicker(t)
		f.SetPickerPreview(AccountPickerPreview{Profile: "a-very-long-profile-name", WeeklyPct: pct(100)})

		if got, want := rowText(f.Row(13)), "auto → a-ve…"; got != want {
			t.Errorf("Row(13) = %q, want %q", got, want)
		}
	})

	t.Run("too few cells for any of the next part", func(t *testing.T) {
		f := NewAccountField(theme.Default())
		f.SetAgentIsClaude(true)
		f.SetProfiles(clauth.Status{Schema: 1, ActiveProfile: "alpha", Profiles: []clauth.Profile{
			{Name: "alpha", Tier: "Team", AuthStatus: "ok"},
			{Name: "beta", Tier: "Max", AuthStatus: clauth.AuthBroken, Windows: []clauth.Window{
				{Label: "5h", UtilizationPct: 100}, {Label: "7d", UtilizationPct: 100},
			}},
		}}, sampleNow())
		f.SetPin("beta")

		// 24 cells of windows, then 2, 3 and 4 cells over: not room for the
		// separator, a cell of `sign in again` and the ellipsis.
		for _, width := range []int{26, 27, 28} {
			if got, want := rowText(f.Row(width)), "beta · 5h 100% · 7d 100%…"; got != want {
				t.Errorf("Row(%d) = %q, want %q", width, got, want)
			}
		}
		// Five over is room for one cell of it.
		if got, want := rowText(f.Row(29)), "beta · 5h 100% · 7d 100% · s…"; got != want {
			t.Errorf("Row(29) = %q, want %q", got, want)
		}
	})
}

// When the parts that are drawn end exactly at the row's edge and a part
// that warns is left over, the row still says so: the last part drawn gives
// its last cell to the ellipsis. Ending flush read as a row that had nothing
// more to say.
func TestAccountRowMarksAWarningItHadNoRoomFor(t *testing.T) {
	t.Run("a hand-pinned profile", func(t *testing.T) {
		f := NewAccountField(theme.Default())
		f.SetAgentIsClaude(true)
		f.SetProfiles(clauth.Status{Schema: 1, ActiveProfile: "alpha", Profiles: []clauth.Profile{
			{Name: "alpha", Tier: "Team", AuthStatus: "ok"},
			{Name: "beta", Tier: "Max", AuthStatus: clauth.AuthBroken, Windows: []clauth.Window{
				{Label: "5h", UtilizationPct: 100}, {Label: "7d", UtilizationPct: 100},
			}},
		}}, sampleNow())
		f.SetPin("beta")

		// `beta · 5h 100% · 7d 100%` is 24 cells: flush, with `sign in again` over.
		if got, want := rowText(f.Row(24)), "beta · 5h 100% · 7d 100…"; got != want {
			t.Errorf("Row(24) = %q, want %q", got, want)
		}
		// One cell more, and the mark takes that cell: the last window is whole.
		if got, want := rowText(f.Row(25)), "beta · 5h 100% · 7d 100%…"; got != want {
			t.Errorf("Row(25) = %q, want %q", got, want)
		}
	})

	t.Run("an auto pick", func(t *testing.T) {
		f := accountFieldWithPicker(t)
		f.SetPickerPreview(AccountPickerPreview{
			Profile: "a-long-profile-name-7", WeeklyPct: pct(100),
			ModelWindowLabel: "7d fable", ModelWindowPct: pct(100), PickClass: "weekly-spent",
		})

		// `auto → a-lo… · 7d 100% · 7d fable 100%` is 38 cells, with the class over.
		if got, want := rowText(f.Row(38)), "auto → a-lo… · 7d 100% · 7d fable 100…"; got != want {
			t.Errorf("Row(38) = %q, want %q", got, want)
		}
	})
}

// At every width a stack row is exactly as wide as it was asked to be, and
// one that leaves out a part that warns ends in the ellipsis. The widths that
// went wrong in review were 1, 8, 22, 24 and 38: each is a place where two of
// the row's rules meet, and no fixture had stood on any of them.
func TestAccountRowAtEveryWidth(t *testing.T) {
	type fixture struct {
		name     string
		field    func() *AccountField
		warnings []string
	}
	pinned := func(authStatus string) func() *AccountField {
		return func() *AccountField {
			f := NewAccountField(theme.Default())
			f.SetAgentIsClaude(true)
			f.SetProfiles(clauth.Status{Schema: 1, ActiveProfile: "alpha", Profiles: []clauth.Profile{
				{Name: "alpha", Tier: "Team", AuthStatus: "ok"},
				{Name: "beta", Tier: "Max 20x", AuthStatus: authStatus, Windows: []clauth.Window{
					{Label: "5h", UtilizationPct: 40}, {Label: "7d", UtilizationPct: 100},
				}},
			}}, sampleNow())
			f.SetPin("beta")
			return f
		}
	}
	fixtures := []fixture{
		{"an auto pick with every reservation", func() *AccountField {
			f := accountFieldWithPicker(t)
			f.SetPickerPreview(AccountPickerPreview{
				Profile: "a-long-profile-name-7", Tier: "Max 20x", FiveHourPct: pct(40), WeeklyPct: pct(100),
				ModelWindowLabel: "7d fable", ModelWindowPct: pct(100), PickClass: "weekly-spent",
			})
			return f
		}, []string{"7d 100%", "7d fable 100%", "weekly-spent"}},
		{"a pinned profile, a spent week", pinned("ok"), []string{"7d 100%"}},
		{"a pinned profile, a dead credential", pinned(clauth.AuthBroken), []string{"7d 100%", accountRowAuthFailed}},
		{"a pinned profile, an expired token", pinned(clauth.AuthExpired), []string{"7d 100%", accountRowAuthExpired}},
		{"a refusal", func() *AccountField {
			f := accountFieldWithPicker(t)
			f.SetPickerPreview(AccountPickerPreview{Refusal: longRefusal})
			return f
		}, []string{longRefusal}},
	}

	for _, fx := range fixtures {
		t.Run(fx.name, func(t *testing.T) {
			for width := 1; width <= 110; width++ {
				row := fx.field().Row(width)
				text := rowText(row)

				if got := lipgloss.Width(row); got != width {
					t.Errorf("Row(%d) is %d cells wide: %q", width, got, text)
				}
				saysEveryWarning := true
				for _, warning := range fx.warnings {
					saysEveryWarning = saysEveryWarning && strings.Contains(text, warning)
				}
				if !saysEveryWarning && !strings.HasSuffix(text, widgets.Ellipsis) {
					t.Errorf("Row(%d) = %q leaves out a part that warns and does not end in %q",
						width, text, widgets.Ellipsis)
				}
			}
		})
	}
}

// The 95% line is inclusive wherever a pick is judged against it, not only
// where a figure is coloured.
func TestAccountAutoPickAtExactlyTheThresholdNeedsAttention(t *testing.T) {
	for _, tc := range []struct {
		name    string
		preview AccountPickerPreview
	}{
		{"a shared window", AccountPickerPreview{Profile: "alpha-0", WeeklyPct: pct(accountWarnThreshold)}},
		{"the model's window", AccountPickerPreview{
			Profile: "alpha-0", ModelWindowLabel: "7d fable", ModelWindowPct: pct(accountWarnThreshold),
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := accountFieldWithPicker(t)
			f.SetPickerPreview(tc.preview)

			if got := f.autoItem(accountListWhole).BadgeTone; got != widgets.ToneWarning {
				t.Errorf("badge tone = %v at exactly %.0f%%, want %v", got, accountWarnThreshold, widgets.ToneWarning)
			}
		})
	}

	f := accountFieldWithPicker(t)
	f.SetPickerPreview(AccountPickerPreview{
		Profile: "alpha-0", ModelWindowLabel: "7d fable", ModelWindowPct: pct(accountWarnThreshold),
	})
	if got, want := f.pickNote(), "alpha-0 · 7d fable 95%"; got != want {
		t.Errorf("pickNote() = %q at exactly the threshold, want %q", got, want)
	}
}

// A refusal is the state this row exists to make visible. It must say what the
// picker said, not "unavailable".
func TestAccountAutoRowShowsARefusal(t *testing.T) {
	f := accountFieldWithPicker(t)
	f.SetPickerPreview(AccountPickerPreview{Refusal: "pool exhausted (resets 22:49)"})
	if got := ansi.Strip(f.Row(72)); !strings.Contains(got, "pool exhausted (resets 22:49)") {
		t.Fatalf("row %q should carry the picker's own reason", got)
	}
}

// longRefusal is a refusal the length a real picker writes: one sentence
// naming the pool, the wall and the reset. The fixtures' "pool exhausted" is
// fourteen cells, and a row that survives fourteen says nothing about this.
const longRefusal = "every member of pool 'alpha' is walled for fable: its 7d fable window or its whole week " +
	"is spent with no spend headroom (earliest reset Fri 04 Dec 03:00, on alpha-0)"

// oneLineRefusal is a refusal that just fits one line of the popup: the
// length at which, as the auto row's badge, it left the list a single cell
// per column. Measured on the real form under a pty at 101 columns.
const oneLineRefusal = "every member of pool 'alpha' is walled for fable (earliest reset Fri 03:00, on alpha-0)"

// A refusal sends the person to this list to pin an account by hand, so the
// refusal must not be what makes the list unreadable (#384). The reason used
// to be the auto row's badge, and every row is held clear of the widest
// badge. A sentence that fit squeezed each profile's name and gauges down to
// `…`; one that did not fit took the badge column away, reason and all.
func TestAccountAutoRefusalLeavesTheListReadable(t *testing.T) {
	for name, refusal := range map[string]string{"fits one line": oneLineRefusal, "longer than a line": longRefusal} {
		t.Run(name, func(t *testing.T) {
			f := NewAccountField(theme.Default())
			f.SetAgentIsClaude(true)
			f.SetProfiles(sampleStatus(), sampleNow())
			f.SetPickerAvailable(true)
			f.SetPickerPreview(AccountPickerPreview{Refusal: refusal})

			panel := ansi.Strip(f.Panel(101, 14))

			// alpha's own row, whole, and the two names the refusal does not
			// itself contain.
			for _, cell := range []string{"beta", "gamma", "Team", "5h 12%", "7d 40%", "in 2h11m"} {
				if !strings.Contains(panel, cell) {
					t.Errorf("the panel no longer shows %q under this refusal:\n%s", cell, panel)
				}
			}
			if got := f.autoItem(accountListWhole).Badge; got != accountAutoRefusedBadge {
				t.Errorf("auto badge = %q, want the short %q", got, accountAutoRefusedBadge)
			}
		})
	}
}

// On the one-line row a reason that does not fit says that it was cut. It was
// measured against the whole row and not against what `auto · ` leaves of
// it, so it ran off the edge with no mark that anything was missing.
func TestAccountAutoRowMarksACutRefusal(t *testing.T) {
	f := accountFieldWithPicker(t)
	f.SetPickerPreview(AccountPickerPreview{Refusal: longRefusal})

	if got := rowText(f.Row(72)); !strings.HasSuffix(got, widgets.Ellipsis) {
		t.Errorf("Row = %q, want it to end in %q", got, widgets.Ellipsis)
	}
}

// ... and the whole reason is still on the panel, on as many lines as it
// takes: the reset time and the account at its end are the part to act on.
func TestAccountPanelShowsALongRefusalInFull(t *testing.T) {
	f := accountFieldWithPicker(t)
	f.SetPickerPreview(AccountPickerPreview{Refusal: longRefusal})

	panelWords := strings.Join(strings.Fields(ansi.Strip(f.Panel(101, 12))), " ")

	if !strings.Contains(panelWords, longRefusal) {
		t.Errorf("the panel does not carry the refusal in full:\n%s", ansi.Strip(f.Panel(101, 12)))
	}
}

// A reason that would take more lines than the panel gives it is cut at the
// last of them, with the ellipsis: a paragraph from a picker must not be what
// pushes the list off the panel.
func TestAccountPanelCutsARefusalThatRunsPastItsLines(t *testing.T) {
	paragraph := strings.TrimSpace(strings.Repeat(longRefusal+" ", 3)) + " THE-LAST-WORD"
	f := accountFieldWithPicker(t)
	f.SetPickerPreview(AccountPickerPreview{Refusal: paragraph})

	var refusalLines []string
	for _, line := range strings.Split(ansi.Strip(f.Panel(101, accountPanelMaxRows)), "\n") {
		if strings.Contains(line, "pool 'alpha'") || strings.Contains(line, "spend headroom") {
			refusalLines = append(refusalLines, strings.TrimSpace(line))
		}
	}

	// Three, as docs/account-picker.md says: a literal, so that the constant
	// cannot move without the document.
	if len(refusalLines) != 3 {
		t.Fatalf("the panel drew the refusal on %d lines, want 3:\n%s",
			len(refusalLines), strings.Join(refusalLines, "\n"))
	}
	if last := refusalLines[len(refusalLines)-1]; !strings.HasSuffix(last, widgets.Ellipsis) {
		t.Errorf("the last line %q does not say the reason was cut", last)
	}
	if strings.Contains(strings.Join(refusalLines, " "), "THE-LAST-WORD") {
		t.Error("the panel drew the end of a reason that runs past its lines")
	}
}

// The line a long reason is cut at stays within the wrap (#389). It was
// filled to the wrap and then given ` …`, so it could be two cells wider
// than every other line, and a window just wide enough for the others
// clipped it.
func TestAccountPanelKeepsACutRefusalLineWithinItsWrap(t *testing.T) {
	// Ten-cell words: eight fill 87 of the 88 cells, so the mark has no room
	// left on the line.
	paragraph := strings.TrimSpace(strings.Repeat("abcdefghij ", 40))
	f := accountFieldWithPicker(t)
	f.SetPickerPreview(AccountPickerPreview{Refusal: paragraph})

	lines := f.refusalNotes()
	lastLine := lines[len(lines)-1]

	if got := lipgloss.Width(lastLine); got > accountRefusalWrapCells {
		t.Errorf("the cut line is %d cells wide, want at most %d: %q", got, accountRefusalWrapCells, lastLine)
	}
	if !strings.HasSuffix(lastLine, widgets.Ellipsis) {
		t.Errorf("the cut line %q does not say the reason was cut", lastLine)
	}
}

// A picker's reason is prose, not a command line: a lone backtick in it is
// a character like any other. The form's own wrap keeps a backticked span
// whole, and an unbalanced one swallowed the rest of the reason into a single
// word that was then clipped.
func TestAccountPanelWrapsARefusalWithALoneBacktick(t *testing.T) {
	const reason = "no member of pool `alpha' could be used for the model this session runs: " +
		"each is past its weekly line, and the earliest reset is Friday at three in the morning"
	f := accountFieldWithPicker(t)
	f.SetPickerPreview(AccountPickerPreview{Refusal: reason})

	panelWords := strings.Join(strings.Fields(ansi.Strip(f.Panel(101, 12))), " ")

	if !strings.Contains(panelWords, reason) {
		t.Errorf("the panel does not carry the refusal in full:\n%s", ansi.Strip(f.Panel(101, 12)))
	}
}

// The panel books a row for every line of the reason, or the form would draw
// the list over them.
func TestAccountPanelRowsCountARefusalsLines(t *testing.T) {
	f := accountFieldWithPicker(t)
	rowsWithoutARefusal := f.PanelRows()

	f.SetPickerPreview(AccountPickerPreview{Refusal: longRefusal})

	wantRows := rowsWithoutARefusal + len(fillLines(strings.Fields(longRefusal), accountRefusalWrapCells))
	if got := f.PanelRows(); got != wantRows {
		t.Errorf("PanelRows() = %d under a refusal, want %d", got, wantRows)
	}
}

func TestAccountAutoRowSaysItIsAsking(t *testing.T) {
	f := accountFieldWithPicker(t)
	f.SetPickerPreview(AccountPickerPreview{Pending: true})
	if got := ansi.Strip(f.Row(72)); !strings.Contains(got, accountAutoPending) {
		t.Fatalf("row %q should say the picker is being asked", got)
	}
}

// Row(w) must not consult the window height -- the contract that makes "row i
// is always at row i" hold. Same shape as field_rows_test.go's own two-height
// comparison, restated here for the states only this file builds.
func TestAccountAutoRowIsWidthOnly(t *testing.T) {
	for _, p := range []AccountPickerPreview{
		{Pending: true},
		{Profile: "alpha-1", Tier: "Max", FiveHourPct: pct(3)},
		{Refusal: "pool exhausted"},
	} {
		f := accountFieldWithPicker(t)
		f.SetPickerPreview(p)
		_ = f.Panel(80, 6)
		first := f.Row(72)
		_ = f.Panel(80, 24)
		if second := f.Row(72); first != second {
			t.Fatalf("Row changed with panel height:\n %q\n %q", first, second)
		}
	}
}

// The auto row's badge is toned by STATE. All three states shipped as
// ToneWarning -- Palette.Warning, documented as "rate-limited and degraded
// states" -- so a successful pick and a refusal were painted identically,
// flattening exactly the distinction this row is for.
//
// The auto frames do carry colour and so moved when this was fixed, but they
// pin the three states only as a side effect of whatever the fixtures happen
// to exercise, and they say nothing about WHICH tone each state should have.
// This asserts the mapping itself, in the terms the palette documents it in.
func TestAccountAutoBadgeIsTonedByState(t *testing.T) {
	for _, tc := range []struct {
		name    string
		preview AccountPickerPreview
		want    widgets.Tone
	}{
		{"picked", AccountPickerPreview{Profile: "alpha-1"}, widgets.ToneSuccess},
		{"refused", AccountPickerPreview{Refusal: "pool exhausted"}, widgets.ToneWarning},
		{"pending", AccountPickerPreview{Pending: true}, widgets.ToneMuted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := accountFieldWithPicker(t)
			f.SetPickerPreview(tc.preview)
			item := f.autoItem(accountListWhole)
			if item.Badge == "" {
				t.Fatalf("the %s state rendered no badge at all", tc.name)
			}
			if item.BadgeTone != tc.want {
				t.Fatalf("%s badge tone = %v, want %v", tc.name, item.BadgeTone, tc.want)
			}
		})
	}
}

// In the panel's list a pick that is not ordinary is toned as a warning
// (#384). A pick was Success whatever the picker said about it. The badge
// itself stays `→ <profile>`: it is the list's widest-badge column, and what
// the columns cannot show goes beneath the list (pickNote).
func TestAccountAutoBadgeWarnsAboutAPickThatIsNotOrdinary(t *testing.T) {
	for _, tc := range []struct {
		name    string
		preview AccountPickerPreview
	}{
		{"a class other than ordinary", AccountPickerPreview{Profile: "alpha-0", PickClass: "unknown"}},
		{"a spent shared window", AccountPickerPreview{Profile: "alpha-0", WeeklyPct: pct(100)}},
		{"a spent model window", AccountPickerPreview{
			Profile: "alpha-0", WeeklyPct: pct(65), ModelWindowLabel: "7d fable", ModelWindowPct: pct(100),
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := accountFieldWithPicker(t)
			f.SetPickerPreview(tc.preview)

			item := f.autoItem(accountListWhole)

			if item.BadgeTone != widgets.ToneWarning {
				t.Errorf("badge tone = %v, want %v", item.BadgeTone, widgets.ToneWarning)
			}
			if item.Badge != "→ alpha-0" {
				t.Errorf("badge = %q, want %q", item.Badge, "→ alpha-0")
			}
		})
	}
}

// The class and a spent model window have no column in the list, so the
// panel says them on a line beneath it.
func TestAccountPanelNamesWhatTheListCannotShowAboutThePick(t *testing.T) {
	for _, tc := range []struct {
		name     string
		preview  AccountPickerPreview
		wantNote string
	}{
		{"a class", AccountPickerPreview{Profile: "alpha-0", PickClass: "unknown"}, "alpha-0 · unknown"},
		{"a spent model window", AccountPickerPreview{
			Profile: "alpha-0", ModelWindowLabel: "7d fable", ModelWindowPct: pct(100),
		}, "alpha-0 · 7d fable 100%"},
		{"both", AccountPickerPreview{
			Profile: "alpha-0", PickClass: "weekly-spent", ModelWindowLabel: "7d fable", ModelWindowPct: pct(100),
		}, "alpha-0 · weekly-spent · 7d fable 100%"},
		// A model window with room left is on the row above and is not
		// news here: only the class is.
		{"a class beside a model window with room", AccountPickerPreview{
			Profile: "alpha-0", PickClass: "unknown", ModelWindowLabel: "7d fable", ModelWindowPct: pct(40),
		}, "alpha-0 · unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := accountFieldWithPicker(t)
			f.SetPickerPreview(tc.preview)

			if got := f.pickNote(); got != tc.wantNote {
				t.Errorf("pickNote() = %q, want %q", got, tc.wantNote)
			}
			if panel := ansi.Strip(f.Panel(101, 12)); !strings.Contains(panel, tc.wantNote) {
				t.Errorf("panel should carry %q:\n%s", tc.wantNote, panel)
			}
		})
	}
}

// ... and says nothing there about a pick the list shows whole: a spent
// shared window has its own gauge on the auto row.
func TestAccountPanelAddsNoPickNoteForASpentSharedWindow(t *testing.T) {
	f := accountFieldWithPicker(t)
	f.SetPickerPreview(AccountPickerPreview{Profile: "alpha-0", WeeklyPct: pct(100)})

	if got := f.pickNote(); got != "" {
		t.Errorf("pickNote() = %q, want none", got)
	}
}

// A pick with every reservation at once, on a long profile name, must leave
// the list as readable as a refusal does: its badge is the list's widest.
func TestAccountAutoPickWithReservationsLeavesTheListReadable(t *testing.T) {
	f := NewAccountField(theme.Default())
	f.SetAgentIsClaude(true)
	f.SetProfiles(sampleStatus(), sampleNow())
	f.SetPickerAvailable(true)
	f.SetPickerPreview(AccountPickerPreview{
		Profile: "a-long-profile-name-7", Tier: "Max 20x", FiveHourPct: pct(40), WeeklyPct: pct(100),
		ModelWindowLabel: "7d fable", ModelWindowPct: pct(100), PickClass: "weekly-spent",
	})

	panel := ansi.Strip(f.Panel(101, 14))

	// alpha's own row, whole, down to its reset time in the last column.
	for _, cell := range []string{"Team", "5h 12%", "7d 40%", "in 2h11m"} {
		if !strings.Contains(panel, cell) {
			t.Errorf("the panel no longer shows %q under this pick:\n%s", cell, panel)
		}
	}
}

// With no auto row there is nothing for a refusal to be about: a picker that
// failed its probe is reported by the app's own standing note, and drawing
// the same sentence again beneath the list said it twice.
func TestAccountPanelDrawsNoRefusalWithoutAnAutoRow(t *testing.T) {
	f := accountFieldWithPicker(t)
	f.SetPickerPreview(AccountPickerPreview{Refusal: longRefusal})
	f.SetPickerAvailable(false)

	if got := f.refusalNotes(); got != nil {
		t.Errorf("refusalNotes() = %q with no auto row, want none", got)
	}
}

// The picker's reason for its pick comes before its warnings: the reason is
// about the account, the warnings may be about anything.
func TestAccountPanelPutsThePickReasonBeforeTheWarnings(t *testing.T) {
	f := accountFieldWithPicker(t)
	f.SetPickerPreview(AccountPickerPreview{
		Profile: "alpha-0", PickClass: "fallback", PickReason: "no pool member was usable",
		Warnings: []string{"machine under load"},
	})

	panel := ansi.Strip(f.Panel(101, 12))

	reasonAt, warningAt := strings.Index(panel, "no pool member was usable"), strings.Index(panel, "machine under load")
	if reasonAt < 0 || warningAt < 0 || reasonAt > warningAt {
		t.Errorf("the reason (at %d) should come before the warning (at %d):\n%s", reasonAt, warningAt, panel)
	}
}

// The picker's reason for a pick it made is a line on the panel, where its
// warnings already are.
func TestAccountPanelCarriesThePickersReasonForItsPick(t *testing.T) {
	const reason = "no pool member was usable, so this is the active account"
	f := accountFieldWithPicker(t)
	f.SetPickerPreview(AccountPickerPreview{Profile: "alpha-0", PickClass: "fallback", PickReason: reason})

	if panel := ansi.Strip(f.Panel(80, 10)); !strings.Contains(panel, reason) {
		t.Errorf("panel should carry the picker's reason:\n%s", panel)
	}
}

// TestAccountField_NotesOutliveThePinAndTheVerdict pins #123's account half. A
// config.toml key that was ignored is a standing fact about the FILE, and it
// has to stay on screen whichever profile is pinned. SetVerdict's staleness
// guard is exactly wrong for that: a verdict keyed on one pin stops rendering
// the moment the pin moves, and `[clauth] launcher` is only ever used when a
// profile IS pinned -- so a verdict keyed on the unpinned "" would be hidden in
// precisely the case the warning is about.
func TestAccountField_NotesOutliveThePinAndTheVerdict(t *testing.T) {
	const note = "ignoring [clauth] launcher: it contains {account} 0 times, want exactly 1"
	f := NewAccountField(theme.Default())
	f.SetAgentIsClaude(true)
	f.SetProfiles(sampleStatus(), sampleNow())
	f.SetPin("alpha")

	rowBefore, bare := f.Row(80), f.PanelRows()
	f.SetNotes([]string{note})

	if got := f.PanelRows(); got != bare+1 {
		t.Fatalf("PanelRows() with a note = %d, want %d (the note is booked, not taken from the list)", got, bare+1)
	}
	if got := f.Row(80); got != rowBefore {
		t.Errorf("Row(80) changed when a note was set -- rows stay quiet:\n before: %q\n  after: %q", rowText(rowBefore), rowText(got))
	}
	if text := fieldText(f, 80); !strings.Contains(text, note) {
		t.Fatalf("the panel does not carry the note:\n%s", text)
	}

	const verdict = "sign in again  clauth reports broken"
	f.SetPin("gamma")
	f.SetVerdict("gamma", verdict)
	text := fieldText(f, 80)
	for _, want := range []string{note, verdict} {
		if !strings.Contains(text, want) {
			t.Errorf("after a pin change and a verdict, the panel lost %q:\n%s", want, text)
		}
	}
}

// TestAccountField_NotesYieldToTheCursorRow: this panel exists to choose an
// account, so at v2 spec §9's three-row floor a report keeps its first line
// and the list keeps its cursor row -- the rule DirField.notesShown already
// follows for a repository's refused keys. An unreadable clauth draws neither:
// the row is inert and its reason is the whole panel.
func TestAccountField_NotesYieldToTheCursorRow(t *testing.T) {
	f := NewAccountField(theme.Default())
	f.SetAgentIsClaude(true)
	f.SetProfiles(sampleStatus(), sampleNow())
	// The cursor goes to the LAST profile, so "kept the cursor row" and "kept
	// the first row" are different claims and only one of them passes.
	f.SetPin("gamma")
	f.SetNotes([]string{"first note", "second note"})

	floor := ansi.Strip(f.Panel(80, panelFloor))
	lines := strings.Split(floor, "\n")
	if len(lines) != panelFloor {
		t.Fatalf("Panel at the floor drew %d lines, want %d:\n%s", len(lines), panelFloor, floor)
	}
	if !strings.Contains(lines[0], "gamma") {
		t.Errorf("floor line 0 = %q, want the list's cursor row (gamma) kept", lines[0])
	}
	if !strings.Contains(floor, "first note") || strings.Contains(floor, "second note") {
		t.Errorf("Panel at the floor = %q, want the first note and not the second", floor)
	}

	f.SetUnavailable("exit status 1")
	if got := f.PanelRows(); got != 1 {
		t.Errorf("PanelRows() while unavailable = %d, want 1", got)
	}
	if got := ansi.Strip(f.Panel(80, panelFloor)); strings.Contains(got, "first note") {
		t.Errorf("an unavailable account panel drew a note:\n%s", got)
	}
}

// --- the picker's machine figures and warnings (#165) ----------------------

// panelText is the whole focused panel, uncoloured, at the height the field
// asks for.
func accountPanelText(f *AccountField) string {
	return ansi.Strip(f.Panel(80, f.PanelRows()))
}

// The protocol has carried `machine` and `warnings` since the picker was
// specified, and the popup decoded both and drew neither: a person deciding
// whether to start one more session could only learn the box was loaded when
// the picker refused outright.
func TestAccountPanelShowsThePickersMachineFigures(t *testing.T) {
	f := accountFieldWithPicker(t)
	f.SetPickerPreview(AccountPickerPreview{
		Profile: "alpha-1", Load1: pct(4.37), NCPU: pct(8), SwapUsedPct: pct(32),
	})
	got := accountPanelText(f)
	for _, want := range []string{"load 4.4 on 8 cpus", "swap 32%"} {
		if !strings.Contains(got, want) {
			t.Errorf("panel should contain %q:\n%s", want, got)
		}
	}
}

// An unmeasured figure reads as unmeasured and a measured zero as zero: the
// protocol allows null for every field, and "0% swap" about a box whose swap
// nobody measured would be a false reassurance.
func TestAccountPanelSaysWhichMachineFiguresAreUnmeasured(t *testing.T) {
	f := accountFieldWithPicker(t)
	f.SetPickerPreview(AccountPickerPreview{Profile: "alpha-1", SwapUsedPct: pct(0)})
	got := accountPanelText(f)
	for _, want := range []string{"load unmeasured", "swap 0%"} {
		if !strings.Contains(got, want) {
			t.Errorf("panel should contain %q:\n%s", want, got)
		}
	}
}

// A picker that reports no machine at all adds no line: a row of three
// "unmeasured" is noise about a picker that simply does not do this.
func TestAccountPanelOmitsTheMachineLineWhenNothingWasReported(t *testing.T) {
	f := accountFieldWithPicker(t)
	before := f.PanelRows()
	f.SetPickerPreview(AccountPickerPreview{Profile: "alpha-1"})
	if got := accountPanelText(f); strings.Contains(got, accountMachineLabel) {
		t.Fatalf("no machine figures, but the panel has a machine line:\n%s", got)
	}
	if f.PanelRows() != before {
		t.Fatalf("PanelRows = %d, want %d: nothing was added", f.PanelRows(), before)
	}
}

func TestAccountPanelShowsThePickersWarnings(t *testing.T) {
	f := accountFieldWithPicker(t)
	before := f.PanelRows()
	f.SetPickerPreview(AccountPickerPreview{
		Profile: "alpha-1", Load1: pct(1), Warnings: []string{"alpha-1 resets in 12m"},
	})
	if got := accountPanelText(f); !strings.Contains(got, "alpha-1 resets in 12m") {
		t.Fatalf("panel should carry the picker's warning:\n%s", got)
	}
	if want := before + 2; f.PanelRows() != want {
		t.Fatalf("PanelRows = %d, want %d: one warning and one machine line", f.PanelRows(), want)
	}
}

// A project change sends the preview back to pending for the length of one
// picker call. The machine did not change in that time, so its line must not
// blink out and back.
func TestAccountPanelKeepsTheMachineLineWhileAsking(t *testing.T) {
	f := accountFieldWithPicker(t)
	f.SetPickerPreview(AccountPickerPreview{Profile: "alpha-1", Load1: pct(2), NCPU: pct(8), Warnings: []string{"alpha-1 resets in 12m"}})
	answered := f.PanelRows()
	f.SetPickerPreview(AccountPickerPreview{Pending: true})
	got := accountPanelText(f)
	for _, want := range []string{"load 2.0 on 8 cpus", "alpha-1 resets in 12m"} {
		if !strings.Contains(got, want) {
			t.Errorf("panel should still contain %q while pending:\n%s", want, got)
		}
	}
	if f.PanelRows() != answered {
		t.Errorf("PanelRows = %d while pending, want %d: the panel must not change height", f.PanelRows(), answered)
	}
}

// The cpu count is shown whenever the picker measured it, whatever became of
// the load beside it: a measured figure is never dropped. With no count, the
// load stands alone rather than claiming an "unmeasured" cpu count the line
// has no other use for.
func TestAccountPanelShowsTheCPUCountIndependentlyOfTheLoad(t *testing.T) {
	for _, tc := range []struct {
		name    string
		preview AccountPickerPreview
		want    string
		notWant string
	}{
		{"load unmeasured, cpus measured", AccountPickerPreview{Profile: "a", NCPU: pct(8)}, "load unmeasured on 8 cpus", ""},
		{"load measured, cpus unmeasured", AccountPickerPreview{Profile: "a", Load1: pct(4.37)}, "load 4.4 · swap unmeasured", "cpu"},
		{"one cpu", AccountPickerPreview{Profile: "a", Load1: pct(0.5), NCPU: pct(1)}, "load 0.5 on 1 cpu ·", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := accountFieldWithPicker(t)
			f.SetPickerPreview(tc.preview)
			line := machineLine(f.preview)
			if !strings.Contains(line, tc.want) {
				t.Errorf("machine line %q should contain %q", line, tc.want)
			}
			if tc.notWant != "" && strings.Contains(line, tc.notWant) {
				t.Errorf("machine line %q should not contain %q", line, tc.notWant)
			}
		})
	}
}

// A refusal replaces the figures rather than keeping stale ones beside a
// reason that may be about them.
func TestAccountPanelDropsTheMachineLineOnARefusal(t *testing.T) {
	f := accountFieldWithPicker(t)
	f.SetPickerPreview(AccountPickerPreview{Profile: "alpha-1", Load1: pct(2)})
	f.SetPickerPreview(AccountPickerPreview{Refusal: "pool exhausted"})
	if got := accountPanelText(f); strings.Contains(got, accountMachineLabel) {
		t.Fatalf("a refusal must not keep the previous machine line:\n%s", got)
	}
}

// TestAccountField_RetryOnFocus is the row's half of #200's ring
// exception. The row asks for a stop in exactly one state: inert because
// clauth failed, with the agent kind that could use it. It is deliberately
// silent for the OTHER inert state -- a non-claude agent has nothing to
// retry and nothing to pin, so a stop there would be a row you tab onto to
// be told it does not apply to you.
func TestAccountField_RetryOnFocus(t *testing.T) {
	f := NewAccountField(theme.Default())
	f.SetAgentIsClaude(true)
	f.SetProfiles(sampleStatus(), sampleNow())
	if f.RetryOnFocus() {
		t.Error("RetryOnFocus() = true on a working row, want false -- Enabled() already makes it a stop")
	}

	f.SetUnavailable("exit status 1: clauth crashed")
	if !f.RetryOnFocus() {
		t.Error("RetryOnFocus() = false while clauth is unavailable, want true -- focusing the row is what reloads clauth")
	}

	f.SetAgentIsClaude(false)
	if f.RetryOnFocus() {
		t.Error("RetryOnFocus() = true with a non-claude agent, want false -- nothing there to pin even once clauth answers")
	}

	f.SetAgentIsClaude(true)
	f.SetUnavailable("")
	if f.RetryOnFocus() {
		t.Error("RetryOnFocus() = true after the reason cleared, want false")
	}
}
