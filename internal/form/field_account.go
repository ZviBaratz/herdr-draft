// field_account.go is written fresh for this task, built entirely on
// widgets.Picker (Task 14, ported from Atrium's own clean-listed
// ui/overlay/picker.go mixin) against internal/clauth's real Status/
// Profile/Window types -- NOT a port of Atrium's own accountPicker.go/
// accountSelection.go. Those two files are on the audited clean list
// (spec §14), but per this task's own explicit instruction they are
// deliberately never opened for this component: Atrium's account model is
// built around a POOL of interchangeable accounts with round-robin
// rotation across concurrent sessions, a shape clauth's own real
// Status/Profile feed (a small, named, user-picked set of auth profiles,
// no rotation concept at all -- internal/clauth/status.go) does not
// match. Building from the brief and clauth's actual types directly,
// rather than adapting a pool/rotation UI to a feed that has no pool to
// rotate, avoids importing a mismatched interaction model wholesale.
package form

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/ZviBaratz/herdr-draft/internal/clauth"
	"github.com/ZviBaratz/herdr-draft/internal/form/widgets"
	"github.com/ZviBaratz/herdr-draft/internal/theme"
)

// accountActiveID is the "active" row's internal widgets.PickerItem.ID --
// a leading-NUL sentinel that can never collide with a real clauth
// profile name (clauth profile names are plain user-chosen identifiers,
// e.g. "alpha", "work-2"; none begin with a NUL byte), matching
// field_issue.go's issueNoneID and field_worktree.go's baseHeadID
// sentinel discipline: widgets.Picker requires unique, non-empty IDs
// (Task 14's own carried fact), and Pin() translates this sentinel back
// to "" at the getter boundary, so the internal ID never leaks through
// the public getter -- mirroring baseHeadID's identical "" == default
// contract.
const accountActiveID = "\x00active"

// accountAutoID is the picker row's widgets.PickerItem.ID -- the same
// leading-NUL sentinel discipline accountActiveID documents, for the same
// reason: no clauth profile name can collide with it.
const accountAutoID = "\x00auto"

const (
	// AccountAutoLabel is the picker row's word. Exported because the app
	// layer names the same row in its own messages, and two spellings of one
	// row's name is one more than there should be.
	AccountAutoLabel = "auto"
	// accountAutoTierCell fills the PLAN column on the auto row: the row has
	// no plan of its own until the picker answers, and this says whose answer
	// is being shown.
	accountAutoTierCell = "picker"
	// accountAutoPending is what the row says between the project changing and
	// the picker answering. Not blank: a row that empties and refills reads as
	// a glitch, where a row that says it is asking reads as work.
	accountAutoPending = "asking the picker…"
	// accountAutoPendingBadge is the same state as the auto entry's badge in
	// the panel's list. Short for accountAutoRefusedBadge's reason: every row
	// is held clear of the widest badge, and accountAutoPending there is wider
	// than most answers. It shortened or dropped the gauges until the picker
	// answered, and the figures then slid sideways (#396). The row above the
	// list says the rest.
	accountAutoPendingBadge = "asking…"
	// accountAutoRefusedBadge is the auto row's badge in the panel's list
	// when the picker refused. One short word, because every row of the list
	// is held clear of the widest badge: the reason itself is a sentence, and
	// as the badge it squeezed each profile's name and gauges down to `…` in
	// the one list a refusal sends a person to (#384). The reason is drawn
	// beneath the list instead (refusalNotes).
	accountAutoRefusedBadge = "refused"
	// accountRefusalWrapCells is the width a refusal's reason is wrapped to
	// beneath the list, and accountRefusalMaxLines how many lines it may
	// take. A fixed width, not the panel's own: PanelRows books the lines and
	// is asked without a width. It is under the popup's inner width, so the
	// reason is whole there; a narrower window clips each line's end.
	accountRefusalWrapCells = 88
	accountRefusalMaxLines  = 3
	// accountPickClassMaxCells is the room a picker's class gets wherever it
	// is drawn. The protocol calls it a word; a picker that sends a sentence
	// there must not be able to push the figures off the row.
	accountPickClassMaxCells = 24
	// accountRowHeadMinCells is how few cells a stack row's head -- a profile
	// name, or `auto → <profile>` -- is cut to before the row starts dropping
	// parts. Enough to keep `auto → ` and the start of the account's name.
	accountRowHeadMinCells = 12
	// accountRowCutPartTextCells is how many cells, past its separator, a
	// part needs before it is cut into a row: one of its own text, and the
	// ellipsis. With fewer the row would end in a separator and nothing, so
	// it marks the cut instead (markRowCut).
	accountRowCutPartTextCells = 2
	// accountAutoArrow separates the row's own name from the profile the
	// picker would choose: `auto → alpha-1`. The picked profile is not the
	// row's VALUE (the value is "let the picker choose"), which is why it is
	// shown as a consequence rather than substituted for the name.
	accountAutoArrow = " → "
	// accountAutoLegend is the panel status line's explanation of the row, the
	// same shape accountActiveLegend has for the row below it.
	accountAutoLegend = AccountAutoLabel + "  let the account picker choose, per project"
)

const (
	// accountActiveLabel is the picker's own first row. Lowercase, and
	// therefore the same word accountRowActive puts in the row: the two
	// name one thing, and v1's capital was a leftover from a chip row that
	// read as a heading (v2 spec §3 rule 5).
	accountActiveLabel = "active"
	accountActiveHint  = "use whatever profile is live"
	// accountActiveLegend is how the two read on the panel's status line,
	// which is where the explanation lives from v3 on -- see panelStatus.
	// Two spaces and no dash, the same join unavailableReasonSep makes
	// for the row stack, spelled out here because this is a legend rather
	// than a state and its reason.
	accountActiveLegend = accountActiveLabel + "  " + accountActiveHint

	// accountLiveGlyph marks clauth's own ActiveProfile on the panel (v3
	// spec §10.2). It rides in the NAME cell rather than the two-cell mark
	// column because that column is already spoken for twice over -- `!`
	// for a warned profile and `✓` for the pinned one -- and because `●`
	// and `✓` name two different rows in general, which is the whole point
	// of showing both.
	accountLiveGlyph = "●"
	// accountLiveLegend and accountLiveLegendShort are the panel's status
	// line once a `●` is on screen, widest first (v3 spec §10.2's own
	// legend, and a fallback for a panel too narrow for it). panelStatus
	// picks the first that fits, the same first-fit ladder footer.go's
	// fitFooter uses on the line below.
	accountLiveLegend      = accountLiveGlyph + " live in clauth · the pinned profile is what this session launches under"
	accountLiveLegendShort = accountLiveGlyph + " live in clauth"

	// accountInertPlaceholder is SetAgentIsClaude(false)'s own
	// explanatory placeholder -- spec §6 field 7: "inert unless the
	// selected agent kind is claude (dynamic)". clauth only wraps Claude
	// launches (spec §11): pinning an account has nothing to apply to for
	// any other agent kind.
	accountInertPlaceholder = "account pinning only applies to claude"

	// accountInertPanelHint is the panel in the same state (#182). It
	// differs from the row on purpose, as placementInertPanelHint does: the
	// row states the consequence, and the panel, where the chooser would
	// be, says what gives the choice back.
	accountInertPanelHint = "switch the agent to claude to pin an account"

	// accountDegradedHint is shown on the always-reserved hint row when
	// the most recent SetProfiles carried a Degraded clauth.Status -- spec
	// §11: a schema clauth.ParseStatus does not know (1 and 2 since #238)
	// -> "degrade to name-only entries, never crash."
	accountDegradedHint = "clauth status degraded — showing names only"

	// accountWarnAuthFailed is the picker badge for a credential that
	// cannot be used: clauth's `broken`, and any value clauth has never
	// written (clauth.AuthUnrecognized -- marked like the dead one,
	// refused like neither).
	accountWarnAuthFailed = "auth failed"
	// accountWarnAuthExpired is the picker badge for clauth's `expired`:
	// an OAuth access token past its expiry whose refresh has not run yet
	// (#243). clauth's own word, because the alternatives all claim
	// something this form does not observe -- "refreshing" asserts a
	// refresh is pending, which clauth says may instead be blocked, and
	// "sign in again" names a remedy that is not the remedy.
	//
	// Seven cells. The badge column is a max over every row
	// (widgets/picker.go), today 12 for accountWarnRateLimited, so this
	// re-lays out nothing; a longer one would, and would re-elide the
	// 44-cell panel frame.
	accountWarnAuthExpired = "expired"
	accountWarnRateLimited = "rate limited"

	// accountWarnThreshold is the utilization percentage at or past which
	// a window counts as rate-limited: clauth.WarnThreshold, which says
	// why it is 95. The spawn skill states the same number (#215), and it
	// lives in internal/clauth so a test can hold the skill's prose to it.
	accountWarnThreshold = clauth.WarnThreshold

	// accountResetPrefix and accountResetDue open the panel's reset cell:
	// `in 2h11m` while the window still has time on it, `due` once it does
	// not. Relative rather than absolute (v3 spec §10.2) -- see
	// AccountField.now for how a package that performs no I/O gets a clock.
	accountResetPrefix = "in "
	accountResetDue    = "due"
)

// accountWindowLabels is the ORDERED list of the usage windows every
// session shares, which this field renders as a gauge and a figure each,
// most immediate first (v3 spec §10.1: "read windows by label from an
// ordered list rather than hard-coding 5h").
//
// clauth also reports a weekly window per model, such as "7d fable". Which
// of those applies depends on the session's model, so it is not in this
// list: the app layer names it (SetSessionModelWindow, #385), and the field
// draws it as a figure after these, with no gauge. At the popup's own width
// the list already shortens these two windows' gauges to fit that figure
// (listContentFor), so there is no room for a third.
// With no window named, the field draws only these two.
//
// A var rather than a const array because the row, the panel's cells and
// the panel's own COLUMN declaration all iterate it -- adding a window is
// meant to be one edit here, not four in step.
var accountWindowLabels = []string{"5h", "7d"}

// accountCellCount is how many cells an account list row has: the name, the
// plan, a gauge and a figure per shared window, the session model's window,
// and the reset time. The auto row and every profile row have all of them,
// so the columns measure across every row (autoItem). The `active` row has
// only the cell that names it, and so does a profile of a degraded status.
var accountCellCount = 4 + 2*len(accountWindowLabels)

const (
	// accountRowLabel is v2's row label (v2 spec §6).
	accountRowLabel = "account"
	// accountRowActive is what the unpinned row calls itself: not a
	// profile name but the standing instruction "use whatever profile is
	// live" (v2 spec §6's `active · max · 12%`).
	accountRowActive = "active"
	// accountRowSep separates the row's three parts.
	accountRowSep = " · "
	// accountRowAuthFailed is v2 spec §6's danger-colored state word,
	// replacing v1's bare "!" marker: "an auth failure reads `beta · max ·
	// sign in again` in the danger color". It is the DEAD credential's
	// word now, and ONLY that one's (#243) -- which is what makes it true:
	// `clauth login` is exactly what clears a `broken`, and is not known to
	// clear anything else, which is why an unfamiliar value gets clauth's
	// own word instead of this one.
	accountRowAuthFailed = "sign in again"
	// accountRowAuthExpired is the row's word for clauth's `expired`, in
	// Warning rather than Danger. Same word as the picker badge on
	// purpose: the row and the panel naming one state two ways is how a
	// reader learns to distrust both.
	accountRowAuthExpired = accountWarnAuthExpired
	// accountPanelMaxRows caps PanelRows -- a clauth profile set is small
	// and the panel should not claim more of the form than it can fill.
	accountPanelMaxRows = 8
	// accountMachineLabel leads the panel line carrying the picker's machine
	// figures (#165).
	accountMachineLabel = "machine"
	// accountPanelEmpty speaks in the field's own terms when clauth
	// reported no profiles at all (v2 spec §6.1's "nothing to choose").
	accountPanelEmpty = "no clauth profiles"
	// accountCountOne / accountCountMany are v3 spec §8.5's readout in
	// this field's own words. Nothing filters this list, so it is always
	// the plain count -- see filterCount for the field.
	accountCountOne  = "profile"
	accountCountMany = "profiles"
	// accountLoadingPanelHint is the panel while SetLoading(true) is on:
	// clauth's status file could not answer and its CLI is being asked
	// (draw-first spec §6). It names the read rather than the state, for
	// accountAutoPending's reason -- a row that says what it is doing
	// reads as work where a blank one reads as a glitch.
	accountLoadingPanelHint = "reading clauth profiles…"
)

// AccountField is the form's clauth account Section (spec §6 field 7): a
// picker over clauth.Status.Profiles, "active" pinned as row 0 (spec:
// "don't pin — use whatever profile is live"). Per the brief, this
// component ships v1's inline-marking-only posture: spec §16 non-goal 9
// defers the exhausted-confirm modal Atrium's own accountPicker gates on
// to future work -- AccountField only marks a rate-limited/auth-failed
// profile's row, it never blocks selecting one.
//
// Rendered only when the app layer constructs it at all (spec §6 field 7:
// "rendered only when clauth is configured and ≥2 profiles exist
// (static)" -- the same static-precondition-is-the-app-layer's-job
// posture field_issue.go's IssueField.Enabled documents for Linear).
// Enabled() instead reports the DYNAMIC half of that same spec sentence
// ("inert unless the selected agent kind is claude"), driven by
// SetAgentIsClaude.
//
// Since #293 the static half is only static when clauth's status file
// answered. A stale file leaves the row drawn and LOADING while the CLI is
// asked after the first frame (SetLoading, draw-first spec §3.2/§4.2), and
// fewer than two profiles then leave it in place with a reason rather than
// removing it -- a row that exists cannot be taken away once the form is
// on screen.
type AccountField struct {
	palette theme.Palette
	picker  *widgets.Picker
	focused bool

	agentIsClaude bool
	// remote is the label of the machine the session runs on, "" for this
	// one. Another machine uses its own login (machine spec §6.3), so no
	// account here applies there, and the row is inert.
	remote string

	// status is the most recent SetProfiles payload, retained whole. The
	// ROW needs its Profiles and ActiveProfile: with nothing pinned it
	// reads the LIVE profile's tier and utilization, which needs both the
	// profile records themselves and clauth's own answer to "which one is
	// active". v1 discarded both.
	//
	// Whole, rather than the three fields this used to split into, because
	// Degraded and the profile it qualifies must not be reachable
	// separately. clauth.Status.AuthOf is the only classifier this field
	// calls, and it applies the degraded guard itself -- which is what
	// makes it impossible to ask for a profile's auth state here without
	// asking on a status that may not mean it (#245, where the two readers
	// OUTSIDE this package did exactly that).
	status clauth.Status

	// now is the wall clock the panel's reset times are measured against
	// (v3 spec §10.2: "reset times are relative"). internal/form performs
	// no I/O, so it cannot read a clock of its own -- the app layer
	// supplies one alongside the status it came from, and clauth's own
	// reload on account focus (async.go's reloadClauthCmd) is what bounds
	// how stale it gets. The zero Time means "no clock supplied": the
	// reset column renders empty rather than counting down from year one.
	now time.Time

	// pinned is the profile this field would actually launch under -- ""
	// for the "active" sentinel, i.e. no pin at all. It is NOT the picker
	// cursor, and that distinction is the whole of v3 spec §10.3: before
	// it, Pin() returned wherever the cursor happened to be resting, so
	// tabbing onto this row and pressing Down once permanently pinned an
	// account and the session really did launch under it. Only commitPin
	// (Enter, or a click on a row) and SetPin write here.
	//
	// The shape is AgentField's lastConfirmed -- a stored value beside the
	// cursor, re-fed to the picker as PickerItem.Current so the panel says
	// which row it is (refreshItems). What differs is when it moves:
	// AgentField confirms on every cursor step because its two halves
	// (chips and list) are both selectors, where here a cursor step is
	// browsing and nothing more.
	pinned string

	// unavailable, when non-empty, is SetUnavailable's own reason: clauth
	// is installed but could not be read. See that setter.
	unavailable string

	// loading is SetLoading's own state: clauth's status file was stale and
	// the CLI has not answered yet (draw-first spec §4.2). Inert, like
	// unavailable, and for a sharper reason -- there is nothing to choose
	// between yet, and a choice made here would not survive, since the
	// only entry is `active`, committing it leaves the pin empty, and
	// SetPickerAvailable then makes `auto` the selection over that empty
	// pin when the profiles land.
	//
	// Unlike unavailable it is NOT a focus stop (RetryOnFocus): there is
	// nothing to retry, because the read is already out.
	loading bool

	// pickerRowsShown is how many profile rows the last Panel render
	// drew. widgets.Picker.SelectAt needs the SAME height MarkedView was
	// called with to map a click back to an item, and v2's panel height
	// varies with the window -- so the fixed v1 constant this used to
	// pass (accountPickerRows, 4, deleted with this field) picked the
	// wrong profile on any list the panel had scrolled.
	pickerRowsShown int

	// verdictKey/verdictText are SetVerdict's own staleness guard, the
	// same "clears the moment the underlying value changes" discipline
	// field_title.go's TitleField.verdictKey/field_dir.go's
	// DirField.validityPath document: panelStatus only shows
	// verdictText when verdictKey still equals the CURRENT Pin(), so a
	// verdict computed for a pin the user has since moved away from (Up/
	// Down, or a later SetPin) stops rendering on its own, with no
	// separate Clear call needed.
	verdictKey  string
	verdictText string

	// pickerAvailable is whether an account picker was configured and has
	// not failed its probe (app.Bootstrap sets it; app's own probe verdict
	// can clear it). False -- the normal case -- means the auto
	// row does not exist at all, not that it is disabled: a row offering a
	// feature nobody has set up is a row that has to explain itself forever.
	pickerAvailable bool

	// auto is whether the picker row is the committed selection. A THIRD state
	// beside pinned=="" (active) and pinned!="" (a named profile), because
	// "let something choose at submit time" is not a pin and must not be
	// mistaken for one: Pin() answers "" for it, and IsAuto() is what the app
	// layer branches on.
	auto bool

	// preview is the picker's last --dry-run answer for the current project,
	// pushed in by the app layer. internal/form runs no subprocesses; see
	// SetPickerPreview.
	preview AccountPickerPreview

	// notes is SetNotes' standing report about how accounts would be
	// launched: a picker that could not be trusted, and the [clauth] keys
	// config.Load refused. See SetNotes.
	notes []string

	// sessionModelWindow is the label of the usage window that applies to
	// the session's model alone, as clauth spells it (`7d fable`), or ""
	// when none does. See SetSessionModelWindow.
	sessionModelWindow string
}

// AccountPickerPreview is an account picker's last answer for the current
// project, as the account row needs it: already reduced to plain values, so
// this package needs to know nothing about the picker protocol, JSON, or
// subprocesses. The app layer pushes it in -- the same discipline SetProfiles
// follows for clauth's own feed.
//
// The zero value means "no answer yet and none pending", which is what the row
// shows before the first project has been resolved.
type AccountPickerPreview struct {
	// Profile is the profile the picker would choose; "" when it refused or
	// has not answered.
	Profile string
	// Tier is that profile's plan, e.g. "Max".
	Tier string
	// FiveHourPct and WeeklyPct are utilisation percentages, nil when the
	// picker reported none. Pointers for the reason picker.Usage documents:
	// 0% and "unknown" are opposite facts about an account.
	FiveHourPct, WeeklyPct *float64
	// Refusal is the picker's own one-line reason, already flattened, when it
	// refused.
	Refusal string
	// Pending is true while a call is in flight with no answer yet.
	Pending bool
	// Load1, NCPU and SwapUsedPct are the picker's view of the host it would
	// launch on (the protocol's `machine`), each nil when it did not measure
	// that figure (#165). Pointers for the same reason as FiveHourPct.
	Load1, NCPU, SwapUsedPct *float64
	// Warnings is the picker's own `warnings`, one line each.
	Warnings []string
	// PickClass is the picker's own word for a pick that is not an ordinary
	// one ("unknown", "weekly-spent", "fallback", ...), on one line; "" for
	// an ordinary pick (#384). The app layer decides which class is
	// ordinary, so this package still knows nothing of the protocol's
	// vocabulary.
	PickClass string
	// PickReason is the picker's reason for a pick it MADE, on one line,
	// where Refusal is its reason for one it did not make.
	PickReason string
	// ModelWindowLabel and ModelWindowPct are the usage window the picker
	// reports for the session's own model, under the picker's own label. The
	// percentage is nil, and the label empty, when it reported none: an
	// account can be healthy on FiveHourPct and WeeklyPct and spent for one
	// model.
	ModelWindowLabel string
	ModelWindowPct   *float64
}

// SetPickerAvailable records whether an account picker is configured and has
// not failed its probe. It adds or removes the auto row, and -- when it is
// the first thing to arrive and nothing else is pinned -- makes auto the
// resting selection: someone who configured a picker configured it to be
// used.
//
// Since #293 the probe's answer arrives AFTER the first frame, carried by
// the opening preview (draw-first spec §5.4), so this is now also the call
// that TAKES the auto row away: a named picker starts available, and a
// verdict that it does not implement the protocol removes the row it had
// already offered.
func (f *AccountField) SetPickerAvailable(available bool) {
	f.pickerAvailable = available
	if !available {
		f.auto = false
	} else if f.pinned == "" {
		f.auto = true
	}
	f.refreshItems()
}

// SetPickerPreview records the picker's latest answer for the current project.
// Purely presentational: the value this field COMMITS is still "auto", and
// what the picker will actually answer at submit time is a separate call the
// app layer makes then (a preview is a --dry-run, which by contract writes no
// ledger entry and builds no account directory).
//
// A pending preview keeps the previous answer's machine figures and warnings:
// it lasts one picker call, the host has not changed in that time, and lines
// that blinked out and back on every project change would be noise (#165). A
// refusal does not keep them, since its reason may be about exactly those
// figures.
func (f *AccountField) SetPickerPreview(p AccountPickerPreview) {
	if p.Pending {
		p.Load1, p.NCPU, p.SwapUsedPct = f.preview.Load1, f.preview.NCPU, f.preview.SwapUsedPct
		p.Warnings = f.preview.Warnings
	}
	f.preview = p
	f.refreshItems()
}

// SetSessionModelWindow names the usage window that applies to the session's
// model alone (#385), as clauth labels it, or "" when none does. The app layer
// decides which window that is (clauth.ModelWindowLabel), so this package
// knows nothing of clauth's label vocabulary beyond the label it is handed.
//
// The app layer calls it on every routed message, so an unchanged label
// rebuilds nothing.
func (f *AccountField) SetSessionModelWindow(label string) {
	if label == f.sessionModelWindow {
		return
	}
	f.sessionModelWindow = label
	f.refreshItems()
}

// IsAuto reports whether the picker row is the committed selection -- the
// third state beside Pin()=="" (active) and Pin()!="" (a named profile).
//
// Pin() deliberately answers "" here rather than the previewed profile. The
// preview is a --dry-run taken at some earlier moment against a possibly
// different project directory, and treating it as the pin would launch under
// an account nothing had committed to. The commit-time pick is the app layer's
// (app.Model.ResolveAccount).
func (f *AccountField) IsAuto() bool { return f.auto && f.pickerAvailable }

// NewAccountField returns an AccountField with only the "active" sentinel
// row (no profiles yet -- see SetProfiles), inert by default (agent kind
// unknown -- see SetAgentIsClaude's own doc comment for why this
// conservative default matches field_worktree.go's WorktreeField.Enabled
// convention), styled from palette.
func NewAccountField(palette theme.Palette) *AccountField {
	f := &AccountField{
		palette: palette,
		picker:  widgets.NewPicker(palette),
	}
	f.picker.SetColumns(accountColumns()...)
	f.refreshItems()
	return f
}

// SetPalette implements paletteSetter: repaint after the host terminal
// answered (host-colours spec §7.3, #347).
func (f *AccountField) SetPalette(p theme.Palette) {
	f.palette = p
	f.picker.SetPalette(p)
}

// accountColumns declares the panel table's columns (v3 spec §8.1/§10.2):
// the profile name, the plan, then a gauge and a labelled percentage per
// window in accountWindowLabels, then the session model's own window as a
// labelled percentage alone, then the reset time.
//
// What a list too narrow for all of them gives up, and in what order, is
// listContentFor's: the gauges, the reset time, the model's window. The
// model's window outlasts the reset because for a session that has one it
// says more: it decides whether the session runs at all, where the reset
// says when the five-hour window frees up.
//
// NOTHING flexes, which is a decision rather than an omission: the name is
// the only column a reader picks a row BY, so it must be the last to give
// up width, and the picker's fallback shrink order (right to left among
// the inflexible) is exactly that for the columns listContentFor leaves --
// the reset time goes first, then the longer shared window, and the name
// survives longest. Flexing the name -- tried, and it looks wrong at 40
// cells -- elides every profile name to "…" while "Max 20x" keeps every cell
// it asked for.
//
// The percentage cells carry their own window LABEL ("5h 12%") rather than
// relying on a heading row, because widgets.Picker has no heading row to
// rely on: v3 spec §10.2's mockup draws one, and the widget's public API
// offers no way to add it without measuring the columns from outside the
// picker. Self-labelling each cell is what keeps two anonymous bars from
// sitting side by side.
func accountColumns() []widgets.PickerColumn {
	cols := make([]widgets.PickerColumn, 0, accountCellCount)
	cols = append(cols,
		widgets.PickerColumn{},                        // profile name, plus ● when clauth calls it active
		widgets.PickerColumn{Tone: widgets.ToneMuted}, // plan/tier
	)
	for range accountWindowLabels {
		cols = append(cols,
			widgets.PickerColumn{Tone: widgets.ToneMuted}, // the gauge: texture, never the loudest thing on the row
			widgets.PickerColumn{},                        // `5h 12%` -- the number is what is read
		)
	}
	// `7d fable 38%`, empty on every row -- and so zero wide, gap and all --
	// unless the app named a window for the session's model and the list has
	// the room to draw it whole (listContentFor).
	cols = append(cols, widgets.PickerColumn{})
	// The reset time is the one column here the picker may drop, so the only
	// one that declares a DropBelow. Without one the shrink loop floored it
	// at a single cell in a narrow list, so every row ended in a lone `…` --
	// three cells spent saying nothing, which is exactly what v3 spec §8.1
	// refuses for the badge. Below accountResetMinCells it is dropped
	// outright instead.
	//
	// The gauges need none. By the time the picker has to take a cell from
	// any column, listContentFor has already taken both gauges out (#69).
	return append(cols, widgets.PickerColumn{Tone: widgets.ToneDim, DropBelow: accountResetMinCells})
}

// accountResetMinCells is the narrowest a reset cell can be and still
// say something: `in 45m`, the shortest text resetHint produces.
const accountResetMinCells = 6

// ID identifies this Section for form.go's zoneFor.
func (f *AccountField) ID() string { return "account" }

// SetUnavailable marks the field present-but-inert, showing reason instead
// of a profile list -- the same shape IssueField.SetUnavailable has, for
// the same reason spec §13 gives: a configured-but-BROKEN integration is a
// different state from an absent one, and must degrade "with a reason"
// rather than vanish.
//
// The distinction is sharper here than for Linear, because this row is
// already conditional on clauth being present with >= 2 profiles. A
// clauth that is not installed at all keeps producing NO ROW, which is
// correct and documented; this state is only reached when clauth is
// installed and answered with something unusable -- it crashed, or its
// JSON did not parse. Before this, all four of "not installed", "one
// profile", "crashed" and "unparseable" rendered identically: nothing at
// all, with the error discarded at the point of failure.
//
// Since #293 it carries one more answer, and it is the one that softened
// the ">= 2 profiles" gate above: a row already on screen because clauth's
// status file was stale cannot be taken away, so a CLI that then reports
// fewer than two profiles leaves the row here with a reason saying so
// (decision 2).
func (f *AccountField) SetUnavailable(reason string) { f.unavailable = reason }

// SetLoading marks the field present-but-inert while clauth's CLI is being
// asked for the profiles its status file could not supply (draw-first spec
// §4.2). The app layer clears it on every outcome of that read.
//
// It is a third state beside unavailable and live rather than a reuse of
// unavailable, which is decision 4's own reason turned one field over: an
// unavailable row is a verdict, and "we have not asked yet" is not one --
// a submit that could not tell the two apart would have to refuse both.
func (f *AccountField) SetLoading(loading bool) { f.loading = loading }

// Enabled reports the dynamic half of spec §6 field 7's precondition:
// present-but-inert (form.go's Section doc comment) whenever the
// currently selected agent kind is not claude -- see SetAgentIsClaude.
func (f *AccountField) Enabled() bool {
	return f.agentIsClaude && f.unavailable == "" && !f.loading && f.remote == ""
}

// SetRemote records the machine the session runs on by its label, "" for
// this one (machine spec §6.3).
func (f *AccountField) SetRemote(label string) { f.remote = label }

// RetryOnFocus asks the focus ring for a stop on a row Enabled() has just
// refused -- form.go's optional retryOnFocus interface, and the one state
// that uses it: inert because clauth failed, with claude selected.
//
// The row would otherwise be reachable by MOUSE ALONE (#200). Focusing it
// is what re-reads clauth (spec §8: "form-open + on account focus"),
// and a ring that skips every disabled section leaves that retry -- and
// the full reason, which only the panel shows once the row elides it --
// behind a click. This does not soften Enabled(): Update and Complete
// still refuse input (#191), the panel still draws no list, and the footer
// still says there is nothing to set here. It buys the stop and nothing
// else.
//
// Deliberately silent for the other two inert states. A non-claude agent
// has nothing to retry and nothing to pin, so a stop there would be a row
// you tab onto to be told it does not apply to you; a LOADING row has
// nothing to retry either, because the read it is waiting for is already
// out and a second one would only retire the first (ruling 8).
func (f *AccountField) RetryOnFocus() bool {
	return f.agentIsClaude && f.unavailable != "" && f.remote == ""
}

// Focus gives the field input focus. widgets.Picker has no Focus/Blur of
// its own (see its package doc); focused is tracked only for
// Section-interface completeness, matching field_worktree.go's
// worktreeBaseSection.
func (f *AccountField) Focus() tea.Cmd {
	f.focused = true
	return nil
}

// Blur removes input focus.
func (f *AccountField) Blur() { f.focused = false }

// Update moves the picker's cursor on Up/Down -- matching
// field_worktree.go's worktreeBaseSection.Update; every other message is
// ignored (no filter text, no chip navigation -- a clauth profile list is
// short enough that Up/Down alone is sufficient, per the type doc
// comment).
//
// MOVING THE CURSOR DOES NOT PIN (v3 spec §10.3). Up/Down and the wheel
// browse; only Complete (Enter, routed here as MapKey's ActionComplete)
// and a CLICK on a row commit. A click is treated as a commit and a wheel
// tick is not, deliberately: a click names one row the way Enter does,
// where the wheel is the mouse's own spelling of Up/Down.
//
// While inert it ignores everything (#182). The row can still be focused
// by a click (form.go's FocusByID ignores Enabled), and a keypress there
// must not quietly move a choice that does not apply -- the same rule
// PlacementField and OptionsField follow. Inert is Enabled's two states,
// and the guard has to be Enabled rather than agentIsClaude: while clauth
// is unavailable the panel draws no list, but a reload on account focus
// can still load profiles behind it, and a cursor moved or committed there
// is a choice nobody saw -- one that launches, since the agent is claude.
func (f *AccountField) Update(msg tea.Msg) tea.Cmd {
	if !f.Enabled() {
		return nil
	}
	if click, ok := msg.(tea.MouseClickMsg); ok {
		if f.pickerRowsShown > 0 {
			if _, ok := f.picker.SelectAt(click, f.pickerRowsShown, "row:"+f.ID()+":"); ok {
				f.commitPin()
			}
		}
		return nil
	}
	if wheel, ok := msg.(tea.MouseWheelMsg); ok {
		switch wheelDelta(wheel) {
		case -1:
			f.picker.CursorPrev()
		case 1:
			f.picker.CursorNext()
		}
		return nil
	}
	km, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	switch km.String() {
	case "up":
		f.picker.CursorPrev()
	case "down":
		f.picker.CursorNext()
	}
	return nil
}

// Complete implements form.go's optional `completer` for the account zone
// (v3 spec §10.3): Enter COMMITS the profile under the cursor as the pin,
// and the form's own handleKey keeps focus here when it reports true.
//
// Returning false when the pin did not actually move is what makes a
// second Enter advance to the next field, which is exactly MapKey's own
// contract for the action ("a zone whose widget has nothing to complete
// should treat this the same as ActionAdvance"). So Enter pins, and Enter
// again moves on.
//
// keys.go routes Enter here rather than Tab: Tab is how a user LEAVES a
// row, and a Tab that pinned whatever the cursor was resting on would
// reintroduce the exact defect §10.3 exists to remove. ZoneAccount is
// still not a `isPicker()` zone for that reason.
//
// While inert it reports false, so Enter advances instead of pinning a
// profile the agent kind cannot use (#182, and Update's own doc comment).
func (f *AccountField) Complete() bool {
	if !f.Enabled() {
		return false
	}
	return f.commitPin()
}

// commitPin makes the row under the cursor the field's pin, reporting
// whether that actually changed anything. The "active" sentinel commits as
// "" -- the getter-boundary translation Pin() documents -- so committing on
// it is how a pin is REMOVED, which is the same gesture in the same place
// as setting one.
func (f *AccountField) commitPin() bool {
	sel, ok := f.picker.Selected()
	if !ok {
		return false
	}
	// The auto sentinel is a THIRD state, not a pin: it commits to "let the
	// picker choose at submit time" and leaves f.pinned empty. Handled ahead
	// of the pin == f.pinned early return below, which would otherwise treat
	// moving from `active` to `auto` -- both of which have an empty pin -- as
	// no change at all, and leave the ✓ on the wrong row.
	if sel.ID == accountAutoID {
		if f.auto {
			return false
		}
		f.auto, f.pinned = true, ""
		f.refreshItems()
		return true
	}

	pin := sel.ID
	if pin == accountActiveID {
		pin = ""
	}
	if pin == f.pinned && !f.auto {
		return false
	}
	f.auto = false
	f.pinned = pin
	// Re-feed at the SAME version so the ✓ moves while the cursor stays
	// exactly where the user left it -- widgets.Picker.SetItems' own
	// same-version preserve-by-ID contract, and the same refresh
	// AgentField.refreshCurrent performs for the identical reason.
	f.refreshItems()
	return true
}

// SetAgentIsClaude records whether the form's currently selected agent
// kind is "claude" (spec §6 field 7's dynamic inert condition -- the app
// layer is expected to call this whenever AgentField.Value() changes, the
// same live-reactive wiring WorktreeField.SetGitTarget documents for a
// changing project directory). A freshly constructed AccountField defaults
// to inert (agentIsClaude == false) until the first call -- the same
// conservative "not usable until told otherwise" default
// field_worktree.go's WorktreeField.Enabled documents ("nothing here
// performs its own I/O to find out"), applied here to "which agent kind
// is currently selected" instead of "is the target a git repo."
func (f *AccountField) SetAgentIsClaude(isClaude bool) { f.agentIsClaude = isClaude }

// SetProfiles replaces the account picker's rows from status. Unlike
// field_dir.go's SetCandidates/field_worktree.go's SetBaseItems/
// field_issue.go's SetIssues, this setter's own signature (per the
// brief: `SetProfiles(clauth.Status)`, no caller-supplied version) carries
// no explicit staleness gate -- a deliberate difference from those three,
// not an oversight: this field's own internal widgets.Picker version is
// held FIXED across every call (see refreshItems), so every SetProfiles
// after the first is treated as a same-version refresh and preserves the
// current pin by profile name (widgets.Picker.SetItems' own same-version
// contract), the behavior spec §8's "clauth profiles ... form-open + on
// account focus" polling needs (a re-poll must not silently bounce a
// user's pin back to "active").
//
// status.ActiveProfile and status.Profiles are retained (see their own
// doc comment on the struct) rather than discarded as v1 discarded them:
// the unpinned row reads the LIVE profile's tier and utilization, and the
// panel marks it `●` (v3 spec §10.2) -- neither of which the picker's item
// set nor Pin() can answer.
//
// now is the wall clock the panel's reset times are measured against (v3
// spec §10.2). It rides alongside the status rather than being read here
// because internal/form performs no I/O at all; see AccountField.now.
func (f *AccountField) SetProfiles(status clauth.Status, now time.Time) {
	f.status = status
	f.status.Profiles = append([]clauth.Profile(nil), status.Profiles...)
	f.now = now
	f.refreshItems()
}

// refreshItems re-feeds the picker from the field's CURRENT state -- the
// "active" sentinel row plus one row per retained profile. Called at
// construction (so the field is never left with an empty picker before the
// first SetProfiles: Selected()/Pin() always have a row to answer from),
// by SetProfiles, and by commitPin, which needs only the ✓ to move.
//
// The list goes in whole, because no width is known here: Panel fits it to
// the one it is given (listContentFor).
func (f *AccountField) refreshItems() {
	f.feedList(accountListWhole)
}

// buildItems builds the account picker's full item list: the "active"
// sentinel row first, then one row per profile (name-only when the status
// was degraded -- spec §11: a schema clauth.ParseStatus does not know ->
// "degrade to name-only entries"). A profile with an empty Name, or a Name already seen, is
// skipped entirely -- clauth.Profile.Name is unvalidated external JSON
// (internal/clauth/status.go's ParseStatus enforces neither
// non-emptiness nor uniqueness), and widgets.PickerItem.ID is built
// directly from it (see profileItem), so an empty or duplicate name would
// otherwise either collide with the "active" sentinel's own "" ==
// no-pin contract (Pin() below) or make widgets.Picker's first-match-wins
// ID lookup pick an arbitrary one of the duplicates -- the same bug class
// field_worktree.go's refreshBaseItems guards against for base refs via
// an identical seen map, and field_issue.go's refreshItems guards against
// for issues with an empty Identifier.
func (f *AccountField) buildItems(content accountListContent) []widgets.PickerItem {
	items := make([]widgets.PickerItem, 0, len(f.status.Profiles)+2)
	if f.pickerAvailable {
		items = append(items, f.autoItem(content))
	}
	// The sentinel carries only the word: v3 spec §8.1 measures every
	// column over the whole set, so a sentence in cell 1 would set the
	// PLAN column's width for every profile row beneath it and blow the
	// table apart. Its explanation moved to the panel's own status line
	// (panelStatus), which the field already reserves and which is empty
	// in exactly the state the explanation is for -- the same place v3
	// spec §10.2 puts the panel's legend.
	//
	// Current on this row is not decoration: with no pin, "use whatever
	// profile is live" IS the field's value, and the ✓ is the only thing
	// that says so once the cursor has wandered off it (v3 spec §10.3).
	items = append(items, widgets.PickerItem{
		ID:      accountActiveID,
		Cells:   []string{accountActiveLabel},
		Current: !f.auto && f.pinned == "",
	})
	seen := map[string]bool{accountActiveID: true, accountAutoID: true}
	for _, p := range f.status.Profiles {
		if p.Name == "" || seen[p.Name] {
			continue
		}
		seen[p.Name] = true
		items = append(items, f.profileItem(p, content))
	}
	return items
}

// autoItem is the picker row, built with profileItem's exact cell layout so
// the table's columns measure across it -- name, plan, then a gauge and a
// labelled percentage per window, the session model's window, then the reset
// cell. A row with a different
// arity would set every column's width against a shape no other row has.
//
// All three of its states put their text in the BADGE and leave the name cell
// reading exactly `auto`, which is a decision the first draft got wrong: v3
// spec §8.1 measures every column over the whole set, so a name cell reading
// `auto → alpha-1` set the NAME column's width for every profile row beneath
// it and slid the entire table eight cells sideways the moment the picker
// answered. The one-line Row does spell the arrow out (autoRow) -- it has no
// column to disturb.
func (f *AccountField) autoItem(content accountListContent) widgets.PickerItem {
	badge, marker := "", ""
	// Toned per state, the way profileItem tones its own badge. All three
	// states used to share ToneWarning -- Palette.Warning, whose documented
	// meaning is "rate-limited and degraded states" -- so a SUCCESSFUL
	// `→ alpha-1` was painted in the same colour as a refusal, and this row
	// exists to draw exactly that distinction.
	//
	// This package's golden frames DO carry colour (they are captured with
	// escapes intact), so the two auto frames moved when this was fixed and
	// now pin it. That is the narrower lesson of the frames convention rather
	// than an exception to it: a frame records what a state renders as, so it
	// catches a tone that CHANGES and says nothing about whether the tone was
	// ever right -- all three states were wrong in the original fixtures, and
	// every one of them was green.
	tone := widgets.ToneMuted

	switch {
	case f.preview.Refusal != "":
		// Warning, not Danger: a refusal is the picker ANSWERING. Nothing is
		// broken, the pool is busy, and the manual rows below still work --
		// the same split profileItem draws between a rate limit and an auth
		// failure.
		//
		// The badge is one word and the reason is drawn beneath the list
		// (refusalNotes): see accountAutoRefusedBadge.
		badge, marker, tone = accountAutoRefusedBadge, markerWarning, widgets.ToneWarning
	case f.preview.Pending:
		// Muted: "asking…" is texture while a subprocess runs, not
		// a state anyone needs to act on.
		badge = accountAutoPendingBadge
	case f.preview.Profile != "":
		badge = autoPickBadge(f.preview.Profile)
		tone = widgets.ToneSuccess
		// Success is for a pick with nothing to say about it. One the picker
		// made with a reservation, or onto an account with a spent window, is
		// a warning and reads as one (#384). The badge keeps its text: it is
		// the list's widest-badge column, and what the columns cannot show is
		// said beneath the list (pickNote).
		if f.autoPickNeedsAttention() {
			marker, tone = markerWarning, widgets.ToneWarning
		}
	}

	cells := make([]string, 0, accountCellCount)
	cells = append(cells, AccountAutoLabel, accountAutoTierCell)
	for i, label := range accountWindowLabels {
		pct := f.autoWindowPct(i)
		if pct == nil {
			// Two empty cells rather than a placeholder, exactly as
			// profileItem does for a window clauth did not report.
			cells = append(cells, "", "")
			continue
		}
		cells = append(cells, gaugeBar(*pct/100, content.gaugeCells), accountWindowPercent(label, *pct))
	}
	modelWindow := ""
	if content.modelWindow {
		modelWindow = f.autoModelWindowCell()
	}

	return widgets.PickerItem{
		ID:        accountAutoID,
		Cells:     append(cells, modelWindow, ""),
		Badge:     badge,
		BadgeTone: tone,
		Marker:    marker,
		Current:   f.auto,
	}
}

// autoPickBadge is the auto entry's badge for a picked profile, `→ alpha-1`:
// accountAutoArrow without its leading pad, which the badge column supplies.
func autoPickBadge(profile string) string { return accountAutoArrow[1:] + profile }

// autoPickNeedsAttention reports whether the picked account is one to mark:
// the picker gave the pick a class of its own, or a window it reported --
// shared, or the session model's -- is at or past accountWarnThreshold.
func (f *AccountField) autoPickNeedsAttention() bool {
	if f.preview.PickClass != "" {
		return true
	}
	for i := range accountWindowLabels {
		if pct := f.autoWindowPct(i); pct != nil && *pct >= accountWarnThreshold {
			return true
		}
	}
	_, modelWindowPct, reported := f.autoModelWindow()
	return reported && modelWindowPct >= accountWarnThreshold
}

// pickNote is the line beneath the list for what its columns cannot show
// about the picked account: the picker's class, and the session model's
// window when that is a spent one. "" when there is neither. The shared
// windows are not repeated, since the auto row's own figures show them.
//
// The model's window is named here even when the list has a column for it
// (#385), because that column is left out where it does not fit and the
// auto entry fills it only when the app named a window too
// (autoModelWindowCell). This line is the one place a spent window the
// picker reported is said at every width.
//
// A line of its own and not the auto row's badge, where this was first put:
// every row of the list is held clear of the widest badge, and
// `→ <profile> · <class> · <window>` there cost each profile its gauges.
func (f *AccountField) pickNote() string {
	var said []string
	if class := f.pickClassShown(); class != "" {
		said = append(said, class)
	}
	if label, pct, reported := f.autoModelWindow(); reported && pct >= accountWarnThreshold {
		said = append(said, modelWindowText(label, pct))
	}
	if len(said) == 0 {
		return ""
	}
	return f.preview.Profile + accountRowSep + strings.Join(said, accountRowSep)
}

// pickClassShown is the picker's class as it is drawn, cut to a word's room.
func (f *AccountField) pickClassShown() string {
	return keepHead(f.preview.PickClass, accountPickClassMaxCells)
}

// modelWindowText is the session model's window as text, `7d fable 100%`.
// A window the picker gave no label is the figure alone.
func modelWindowText(label string, utilizationPct float64) string {
	return strings.TrimSpace(accountWindowPercent(label, utilizationPct))
}

// autoWindowPct maps an accountWindowLabels index onto the preview's own two
// percentages, or nil for a window the preview does not carry.
//
// Index-keyed rather than label-keyed because AccountPickerPreview models the
// picker protocol's `usage`, which names exactly two windows and does not
// promise they are spelled the way clauth spells its own. Adding a third
// window to accountWindowLabels therefore leaves this row's third pair empty
// rather than silently mislabelling one of these two.
func (f *AccountField) autoWindowPct(i int) *float64 {
	switch i {
	case 0:
		return f.preview.FiveHourPct
	case 1:
		return f.preview.WeeklyPct
	default:
		return nil
	}
}

// profileItem builds one profile's picker row (v3 spec §10.2): the name --
// carrying `●` when clauth reports it as the ACTIVE profile -- the plan,
// then a gauge and a labelled percentage per window in
// accountWindowLabels, then the session model's own window as a labelled
// percentage (#385), then how long until the first window in
// accountWindowLabels that reports a reset time resets, unless the row is
// marked `rate limited` for another window (resetHint). Name-only when the
// status was degraded (see buildItems).
//
// A profile accountWarning has anything to say about carries a warning
// Marker plus that warning as its badge -- spec §6 field 7:
// "Rate-limited or auth-failed profiles are selectable but visibly
// marked", and spec §16 non-goal 9: v1 stops at this inline marker, no
// blocking modal. The badge is toned by which condition fired, which the
// single `!` cannot say: a dead credential is Danger (it cannot be used
// at all) where a rate limit and clauth's `expired` are Warning (both
// pass, one later and one by itself) -- the same split rowParts draws the
// stack row's own state word with.
//
// An account that cannot run this session now is also drawn dim
// (cannotRunSessionNow), which not every marked one is.
//
// Every warning still takes the `!`, `expired` included, and v3 spec §8.2
// still gives the marker priority over `✓`. A pinned `expired` profile
// therefore gives up its currency glyph, exactly as a pinned rate-limited
// one has since v3 shipped; singling `expired` out would make one
// warning-grade state behave unlike the other.
//
// Current marks the PINNED profile and `●` marks the LIVE one, and they
// are two different rows in general -- which is the point of drawing both
// (v3 spec §10.3). Before Pin() became a deliberate commit they would have
// been the same row by construction, which is why AccountField was left
// out of §8.2's first Current pass.
func (f *AccountField) profileItem(p clauth.Profile, content accountListContent) widgets.PickerItem {
	current := p.Name == f.pinned
	if f.status.Degraded {
		return widgets.PickerItem{ID: p.Name, Cells: []string{p.Name}, Current: current}
	}

	// The tone travels WITH the text. Deriving it by comparing the text to
	// accountWarnAuthFailed defaulted everything else to ToneWarning, so a
	// third badge got the right tone by luck and would have got the wrong
	// one the first time the conditions were reordered.
	warning, tone := f.accountWarning(p)
	marker := ""
	if warning != "" {
		marker = markerWarning
	}

	name := p.Name
	if p.Name == f.status.ActiveProfile {
		name += " " + accountLiveGlyph
	}

	cells := make([]string, 0, accountCellCount)
	cells = append(cells, name, p.Tier)
	for _, label := range accountWindowLabels {
		w, ok := accountWindow(p, label)
		if !ok {
			// Two empty cells rather than a placeholder: a window NO
			// profile reports then measures zero and its columns vanish
			// entirely (widgets.rowLayout.left skips a zero-width column
			// and its gap), instead of two dead columns of "7d —".
			cells = append(cells, "", "")
			continue
		}
		cells = append(cells, gaugeBar(w.UtilizationPct/100, content.gaugeCells), accountWindowPercent(label, w.UtilizationPct))
	}
	// A part the list gives up is an empty cell on every entry, which makes
	// its column zero wide, gap and all.
	modelWindow, reset := "", ""
	if content.modelWindow {
		modelWindow = f.modelWindowCell(p)
	}
	if content.reset {
		reset = f.resetHint(p)
	}

	return widgets.PickerItem{
		ID:          p.Name,
		Cells:       append(cells, modelWindow, reset),
		Badge:       warning,
		BadgeTone:   tone,
		Marker:      marker,
		Current:     current,
		Discouraged: f.cannotRunSessionNow(p),
	}
}

// cannotRunSessionNow reports whether p is an account this session is unlikely
// to run on as things stand, which its list entry is drawn dim for (#398): its
// credential is dead, or a window the session uses is one that marks it `rate
// limited`. Those are the shared windows and the session model's own, the same
// ones autoPickNeedsAttention reads from the picker's answer.
//
// It is narrower than the mark. A window of another model marks the entry and
// does not dim it, because the account can still run this session. With no
// window known to be the session model's, no model's window dims an entry.
// Neither `expired` nor a state this form does not recognise dims one: the
// launch refreshes the first, and nothing is known about the second.
//
// The session decides, not the screen: the model's window counts also where
// the list has no room to draw it.
func (f *AccountField) cannotRunSessionNow(p clauth.Profile) bool {
	if f.status.AuthOf(p.Name) == clauth.AuthDead {
		return true
	}
	return slices.ContainsFunc(f.rateLimitingWindows(p), func(w clauth.Window) bool {
		isSessionModelWindow := f.sessionModelWindow != "" && w.Label == f.sessionModelWindow
		return isSessionModelWindow || slices.Contains(accountWindowLabels, w.Label)
	})
}

// accountWarning reports the profile's own warning text -- "" when no
// condition applies -- and the tone it is drawn in.
//
// Three conditions now share one badge, so their PRECEDENCE is a decision
// rather than a side effect of the order they were written in: a dead
// credential, then a spent window, then a token between refreshes. The
// middle rung is the one that moved. While every non-"ok" status was a
// failure, auth beat a window unconditionally and rightly; now that
// `expired` fixes itself and a spent window does not, a profile that is
// both would have hidden the only half the user can act on behind the half
// that needs nothing from them.
//
// The verdict comes off the retained STATUS rather than off p.AuthStatus,
// so a degraded feed answers "usable" here exactly as it does for the two
// readers outside this package (#245). The row and the picker item both
// short-circuit on Degraded before reaching this, so today that is belt
// and braces -- but it is the belt that the two other readers were missing.
func (f *AccountField) accountWarning(p clauth.Profile) (text string, tone widgets.Tone) {
	verdict := f.status.AuthOf(p.Name)
	if verdict == clauth.AuthDead {
		return accountWarnAuthFailed, widgets.ToneDanger
	}
	if len(f.rateLimitingWindows(p)) > 0 {
		return accountWarnRateLimited, widgets.ToneWarning
	}
	switch verdict {
	case clauth.AuthSelfHealing:
		return accountWarnAuthExpired, widgets.ToneWarning
	case clauth.AuthUnrecognized:
		return unrecognizedAuthWord(p.AuthStatus), widgets.ToneWarning
	}
	return "", widgets.ToneWarning
}

// rateLimitingWindows is the windows that mark p `rate limited`: every one
// clauth reports for it at or past accountWarnThreshold, whether or not the
// list draws it. A dead credential has none, because its mark is `auth failed`
// however full its windows are.
//
// The mark (accountWarning), the countdown beside it (resetHint) and the dim
// tone (cannotRunSessionNow) all read this list, so a row cannot be marked for
// a window its countdown ignores, or be dim for one it is not marked for.
func (f *AccountField) rateLimitingWindows(p clauth.Profile) []clauth.Window {
	if f.status.AuthOf(p.Name) == clauth.AuthDead {
		return nil
	}
	var limiting []clauth.Window
	for _, w := range p.Windows {
		if w.UtilizationPct >= accountWarnThreshold {
			limiting = append(limiting, w)
		}
	}
	return limiting
}

// unrecognizedAuthWord is what the badge and the row say for a value none
// of clauth's known ones: the value itself, in clauth's spelling, capped at
// the badge column's existing width.
//
// Its own word rather than a state this package invents, because there is
// no state to name -- and inventing "auth failed" for it was wrong twice
// over in the two cases that actually arrived (`expiring`, `unknown`),
// neither of which was a failure. A reader who can see the word can look it
// up; one shown a verdict nobody computed cannot.
//
// The cap is accountWarnRateLimited's width, which is the badge column's
// max today (widgets.Picker sizes that column over every row), so an
// unfamiliar value -- whose length nothing here controls -- cannot re-lay
// out the panel or re-elide the 44-cell frame. Bytes, not cells: clauth's
// values come from a `&'static str` match and are ASCII, and a cap that
// cut a multi-byte rune in half would be worse than a wide one.
func unrecognizedAuthWord(status string) string {
	if len(status) > len(accountWarnRateLimited) {
		return status[:len(accountWarnRateLimited)]
	}
	return status
}

// modelWindowCell is p's cell in the model window column: its window for
// the session's model, `7d fable 38%`, or "" when no window is named for the
// session or p does not report the one that is. Empty rather than `0%`, for
// the reason profileItem leaves a missing shared window empty.
func (f *AccountField) modelWindowCell(p clauth.Profile) string {
	w, reported := f.sessionModelWindowOf(p)
	if !reported {
		return ""
	}
	return accountWindowPercent(w.Label, w.UtilizationPct)
}

// sessionModelWindowOf is p's window for the session's model, and whether
// it reports one. A window is only looked for once the app has named one.
func (f *AccountField) sessionModelWindowOf(p clauth.Profile) (clauth.Window, bool) {
	if f.sessionModelWindow == "" {
		return clauth.Window{}, false
	}
	return accountWindow(p, f.sessionModelWindow)
}

// accountWindow returns the profile's window carrying label, or
// (zero, false) when clauth reported no such window -- an empty Windows
// slice is a real, observed clauth shape (see
// internal/clauth/status_test.go's stale-status-file fixture), and so is a
// profile that reports some of the three but not all.
func accountWindow(p clauth.Profile, label string) (clauth.Window, bool) {
	for _, w := range p.Windows {
		if w.Label == label {
			return w, true
		}
	}
	return clauth.Window{}, false
}

// accountWindowPercent renders one window the way BOTH surfaces write it:
// the window's own label and a whole number, `5h 12%`. The label rides in
// the cell because widgets.Picker has no heading row -- see
// accountColumns.
func accountWindowPercent(label string, pct float64) string {
	return fmt.Sprintf("%s %s", label, accountPercent(pct))
}

// resetHint renders how long until this profile's most immediate reported
// window resets, `in 2h11m` (v3 spec §10.2). "" when no window in
// accountWindowLabels reports a reset time at all -- clauth reports
// `"resets_at": null` for a window with none scheduled -- or when no clock
// was supplied (see AccountField.now).
//
// The FIRST window in accountWindowLabels that names one wins, i.e. the
// 5-hour window's, falling back to the weekly one: with a single unlabelled
// column the honest thing to show is the reset a user is actually waiting
// on, and that is the short window in every case where both are running.
//
// Except on a row marked `rate limited` (#399). There the countdown reads as
// when the account comes back, so it is drawn only when its own window is the
// only one in the way (rateLimitingWindows), and the cell is empty otherwise.
// It never moves to the window that is in the way: the column has no label, so
// that reset would be read as the 5-hour window's.
func (f *AccountField) resetHint(p clauth.Profile) string {
	if f.now.IsZero() {
		return ""
	}
	for _, label := range accountWindowLabels {
		w, ok := accountWindow(p, label)
		if !ok || w.ResetsAt == nil {
			continue
		}
		limiting := f.rateLimitingWindows(p)
		isOnlyOneInTheWay := len(limiting) == 1 && limiting[0].Label == label
		if len(limiting) > 0 && !isOnlyOneInTheWay {
			return ""
		}
		return accountResetText(*w.ResetsAt, f.now)
	}
	return ""
}

// accountResetText renders resetsAt relative to now: `in 4d14h`,
// `in 2h11m`, `in 45m`, or `due` for a window whose reset has already
// come round (clauth's feed can be a couple of minutes behind the clock,
// and a negative countdown says nothing a reader can use).
//
// The DAY tier is here because the live panel produced `in 110h07m` on
// the author's own account the first time this was run against real
// clauth data: accountWindowLabels' second entry is a SEVEN-DAY window,
// so a reset four days out is an ordinary reading and not a corner. Two
// significant units is the whole rule -- days and hours, or hours and
// minutes, or minutes -- because a third says nothing a reader waiting on
// a quota can act on.
//
// The lower unit is zero-padded so `2h05m` never appears beside `2h11m`
// and the readings sort by eye. It does NOT make every reading the same
// width -- `in 10h00m` is a cell wider than `in 2h47m` -- and it does not
// need to: the column is measured over the whole filtered set, so the
// widths differ per PROFILE, which is stable, rather than per keystroke.
func accountResetText(resetsAt, now time.Time) string {
	d := resetsAt.Sub(now).Round(time.Minute)
	if d <= 0 {
		return accountResetDue
	}
	if days := int(d / (24 * time.Hour)); days > 0 {
		return fmt.Sprintf("%s%dd%02dh", accountResetPrefix, days, int(d/time.Hour)%24)
	}
	if h := int(d / time.Hour); h > 0 {
		return fmt.Sprintf("%s%dh%02dm", accountResetPrefix, h, int(d/time.Minute)%60)
	}
	return fmt.Sprintf("%s%dm", accountResetPrefix, int(d/time.Minute))
}

// SetPin makes pin the field's committed pin and moves the picker's cursor
// onto it -- e.g. to apply spec §12's config.toml `[clauth] default` value
// at form construction. "" and "active" (the config's own documented
// sentinel for "don't pin -- use whatever profile is live") are both
// no-ops: an unpinned field is what a fresh one already is, so there is
// nothing to apply for either. A pin naming a profile not present in the
// current item set (e.g. a stale or typo'd config value) is also a no-op --
// never guess.
//
// It is the ONE writer of the pin besides commitPin, and deliberately so:
// this is a caller stating a value, where every user gesture that could be
// mistaken for browsing goes through commitPin instead (v3 spec §10.3).
//
// Added in Task 20b (the app layer) alongside PlacementField.SetValue --
// see field_title.go's SetTitle doc comment for the fuller writeup of
// this class of gap: a config-derived default value with no way to
// pre-select the field it configures.
func (f *AccountField) SetPin(pin string) {
	// "auto" joins the two no-op sentinels for the same reason they are here:
	// it is a config value naming a MODE, not a profile, and the mode is
	// already selected by SetPickerAvailable. Without this it would still
	// no-op -- SelectID finds no row called "auto", since the real id is
	// accountAutoID -- but by accident rather than by decision, and a reader
	// checking whether `[clauth] default = "auto"` works should not have to
	// derive the answer from a sentinel's byte value.
	if pin == "" || pin == "active" || pin == AccountAutoLabel {
		return
	}
	if !f.picker.SelectID(pin) {
		return
	}
	// Naming a profile is a stronger statement than configuring a picker, so
	// a `[clauth] default` that names one beats the auto row SetPickerAvailable
	// may have just selected. THIS line is that precedence, whichever order
	// the two setters are called in: SetPickerAvailable selects auto only
	// while nothing is pinned. (It used to say the caller's order was what
	// decided it, which was never true and is measured false -- see
	// internal/app's populateAccountRow.)
	f.auto = false
	f.pinned = pin
	f.refreshItems()
}

// SetVerdict records the app layer's own live-validation message for the
// pin (key, a profile name or "" for the "active" sentinel -- the same
// shape Pin() returns) that was current when it was computed: a short
// note shown on the always-reserved hint row, taking priority there over
// the degraded-status hint (View's own doc comment) -- e.g. spec §9's "a
// pinned account whose credential clauth reports dead blocks with an
// account verdict" (§9 as #243 amended it -- it read `auth_status != ok`,
// which was three states treated as one).
// A later call whose key no longer matches Pin() (the user has since
// moved to a different profile) is stored but never rendered -- see
// verdictKey's own doc comment; there is no separate Clear method,
// matching TitleField.SetVerdict's identical staleness-by-comparison
// design.
//
// Added in fix round 1 (Task 20b review): the auth-blocked case
// previously surfaced no NEW message at all -- only the picker row's own
// pre-existing "! auth failed" marker (Task 18), which was already
// visible before the blocked submit attempt, making a blocked Create
// press look like it silently did nothing.
func (f *AccountField) SetVerdict(key, text string) {
	f.verdictKey = key
	f.verdictText = text
}

// SetNotes records the app layer's standing report about how this row's
// accounts would be launched, one already-worded line each: why a picker
// named in config.toml is not in use, and each `[clauth]` key config.Load
// refused and replaced with a default (#123). nil -- the resting state --
// reserves no rows.
//
// Notes, not a verdict, and the difference is the design. A verdict is about
// one pin and stops rendering the moment the pin moves (verdictKey); these
// are standing facts about the configuration, true whichever row the ✓ is on.
// They matter most with a profile pinned, since only then is a launcher used
// -- which is exactly when a verdict keyed on the unpinned "" is filtered out
// as stale, and how a failed picker's reason used to disappear. These are the
// same kind of line DirField.SetNotes carries for a repository's refused keys,
// and noteLine draws both.
func (f *AccountField) SetNotes(notes []string) { f.notes = notes }

// Pin returns the profile the user has DELIBERATELY committed to, or ""
// when none is (spec: "don't pin — use whatever profile is live") -- the
// getter-boundary translation field_worktree.go's Base() documents for the
// identical baseHeadID sentinel shape.
//
// It is not the picker cursor, and v3 spec §10.3 is the whole reason: this
// value reaches plan.Input.AccountPin and the session really does launch
// under `clauth <it>`, so browsing the list with ↑↓ must not write it. See
// AccountField.pinned and commitPin.
func (f *AccountField) Pin() string { return f.pinned }

// --- the row and its panel ------------------------------------------------

// Label is v2's row label (v2 spec §6's field table).
func (f *AccountField) Label() string { return accountRowLabel }

// Row is v3 spec §10.1's `personal · Max 20x · 5h 0% · 7d 14%`: the pinned
// profile's name, or `active` and the LIVE profile's numbers when nothing
// is pinned, then its plan, then one part per window in
// accountWindowLabels. A window at or past accountWarnThreshold is drawn
// in Warning.
//
// v2 wrote `personal · Max 20x · ok` instead, because it showed the
// literal AuthStatus for a pinned profile and the utilization only for an
// unpinned one. That is backwards, and §10.1 says why: **`ok` is the state
// that needs no words.** So the auth status appears only when it is NOT
// "ok", and then as one of three things (#243): `sign in again` in Danger
// for a credential clauth reports dead, `expired` -- clauth's own word --
// in Warning for a token between refreshes, which the launch heals on its
// own, and any unfamiliar value in Warning spelled the way clauth spelled
// it. The numbers are shown either way; they are the reason anyone looks
// at this row.
//
// Inert (the selected agent kind is not claude) states why, dim. A
// degraded clauth status (a schema clauth.ParseStatus does not know)
// collapses the row to the name alone -- spec §11's "degrade to name-only
// entries" applies here exactly as it does to the picker's own rows, since
// tier, auth status and windows are all fields the degraded parse marks
// unreliable.
func (f *AccountField) Row(w int) string {
	if w < 1 {
		w = 1
	}
	text := lipgloss.NewStyle().Foreground(f.palette.Text)
	// First of all: on another machine no account here applies, so neither
	// clauth's state nor the agent kind is this row's news.
	if f.remote != "" {
		return fitLine(dimHint(f.palette).Render(keepHead(f.remote+"'s own login", w)), w)
	}
	// Ahead of the agent check: a clauth that cannot be read is worth
	// saying regardless of which agent is selected, and "this row is for
	// claude" would be a misleading thing to show for a row that is inert
	// for an entirely different reason.
	if f.unavailable != "" {
		reason := issueUnavailableLabel + unavailableReasonSep + f.unavailable
		return fitLine(dimHint(f.palette).Render(keepHead(reason, w)), w)
	}
	// Above the agent check for the reason the clauth check above it is:
	// loading is a fact about this row whatever agent is selected, and
	// "this row is for claude" would be a misleading thing to show for a
	// row that has not been read yet. Below it, because a clauth that
	// FAILED is the later, stronger fact.
	if f.loading {
		return fitLine(dimText(f.palette).Render(keepHead(rowLoadingLabel, w)), w)
	}
	if !f.agentIsClaude {
		return fitLine(dimHint(f.palette).Render(keepHead(accountInertPlaceholder, w)), w)
	}
	// Below the two guards above -- a clauth that cannot be read, and an agent
	// that is not claude, both of which outrank this row's own value for the
	// reasons their own comments give -- and above the pin/active branch,
	// because `auto` is neither.
	if f.IsAuto() {
		return fitLine(f.autoRow(w), w)
	}

	name := accountRowActive
	lookup := f.status.ActiveProfile
	if pin := f.Pin(); pin != "" {
		name, lookup = pin, pin
	}

	profile, known := f.profileByName(lookup)
	if !known || f.status.Degraded {
		return fitLine(text.Render(keepHead(name, w)), w)
	}

	return fitLine(f.rowWithParts(name, f.rowParts(profile), w), w)
}

// rowWithParts draws a stack row: head, then each part behind a separator,
// in the part's own color. It is the one layout a named profile's row and the
// auto row share (#384).
//
// While everything fits, the head -- a profile name, or `auto → <profile>` --
// is the half that gives up cells: the parts are short, and they are what the
// row is read for. It gives up cells down to accountRowHeadMinCells. Past
// that the row drops parts, and it drops the ones that only inform (the plan,
// a window with room) before any that warns, so a narrow row still says what
// is wrong. With nothing left to drop, the parts that warn are drawn in order
// until the cells run out. Every part that is drawn keeps its own color.
//
// A row that could not draw every part it kept ends in the ellipsis, once:
// inside the part that did not fit when at least one cell of its text does,
// and otherwise by markRowCut. Ending flush read as a row with nothing more
// to say.
//
// The row used to fall back to one plain run the moment the parts alone were
// as wide as the row: the narrower the window, the less it said was wrong.
func (f *AccountField) rowWithParts(head string, parts []accountRowPart, w int) string {
	text := lipgloss.NewStyle().Foreground(f.palette.Text)
	headMinCells := min(lipgloss.Width(head), accountRowHeadMinCells)
	shown := partsThatFit(parts, w-headMinCells)

	// The floor is on what the head gives up to the parts, never on the row:
	// a row narrower than the floor is the head, cut to the row.
	headCells := min(max(w-partsWidth(shown), headMinCells), w)
	drawn := []accountRowPart{{text: keepHead(head, headCells), style: text}}
	cellsLeft := w - lipgloss.Width(drawn[0].text)
	cutPartMinCells := lipgloss.Width(accountRowSep) + accountRowCutPartTextCells

	for _, part := range shown {
		separated := accountRowSep + part.text
		if lipgloss.Width(separated) <= cellsLeft {
			drawn = append(drawn,
				accountRowPart{text: accountRowSep, style: text},
				accountRowPart{text: part.text, style: part.style})
			cellsLeft -= lipgloss.Width(separated)
			continue
		}
		if cellsLeft >= cutPartMinCells {
			drawn = append(drawn, accountRowPart{text: keepHead(separated, cellsLeft), style: part.style})
		} else {
			drawn = markRowCut(drawn, cellsLeft, part.style)
		}
		break
	}

	var b strings.Builder
	for _, segment := range drawn {
		b.WriteString(segment.style.Render(segment.text))
	}
	return b.String()
}

// markRowCut ends a row that left a part out, when there is no room to show
// any of that part, and returns what is drawn. The mark is one ellipsis:
// none is added to a row that already ends in one, as a row with a cut head
// does. With a cell to spare it goes there, in the color of the part left
// out, so the mark of a warning still reads as one. With none it takes the
// last cell drawn.
func markRowCut(drawn []accountRowPart, cellsLeft int, leftOutStyle lipgloss.Style) []accountRowPart {
	lastDrawn := &drawn[len(drawn)-1]
	switch {
	case strings.HasSuffix(lastDrawn.text, widgets.Ellipsis):
		return drawn
	case cellsLeft > 0:
		return append(drawn, accountRowPart{text: widgets.Ellipsis, style: leftOutStyle})
	default:
		lastDrawn.text = withLastCellElided(lastDrawn.text)
		return drawn
	}
}

// withLastCellElided is text at its own width with the ellipsis in its last
// cell: how a row that ends flush says something after it was left out.
func withLastCellElided(text string) string {
	// One cell too many, cut back to the width it had.
	return keepHead(text+widgets.Ellipsis, lipgloss.Width(text))
}

// partsThatFit is parts with the ones that only inform dropped, first to
// last, until what is left takes at most cells. A part that warns is never
// dropped here; when those alone are too wide the caller cuts the row's end.
func partsThatFit(parts []accountRowPart, cells int) []accountRowPart {
	shown := slices.Clone(parts)
	for partsWidth(shown) > cells {
		firstInforming := slices.IndexFunc(shown, func(part accountRowPart) bool { return !part.warns })
		if firstInforming < 0 {
			break
		}
		shown = slices.Delete(shown, firstInforming, firstInforming+1)
	}
	return shown
}

// partsWidth is the cells parts take on a row, each behind its separator.
func partsWidth(parts []accountRowPart) int {
	cells := 0
	for _, part := range parts {
		cells += lipgloss.Width(accountRowSep) + lipgloss.Width(part.text)
	}
	return cells
}

// autoRow is the stack row for the picker selection: `auto → alpha-1 · Max ·
// 5h 3% · 7d 11%` once the picker has answered, `auto · pool exhausted
// (resets 22:49)` in Warning when it refused, `auto · asking the picker…`
// while a call is in flight.
//
// It builds its tail from f.preview alone and never from the retained
// status: the
// picker's answer is about a project directory, and the profile it names may
// not be one clauth currently reports (a picker is free to know about accounts
// this plugin's clauth feed does not).
func (f *AccountField) autoRow(w int) string {
	text := lipgloss.NewStyle().Foreground(f.palette.Text)
	warn := lipgloss.NewStyle().Foreground(f.palette.Warning)

	switch {
	case f.preview.Refusal != "":
		// The reason is cut to what the label leaves of the row, so a reason
		// that does not fit ends in the ellipsis. Cut to the whole row, it
		// ran off the edge with nothing to say any of it was missing.
		refusalLabel := AccountAutoLabel + accountRowSep
		reasonCells := w - lipgloss.Width(refusalLabel)
		if reasonCells < 1 {
			// No room for any of the reason. The label, cut together with
			// the reason it stands in front of, so that the row always ends
			// in the ellipsis: a bare `auto` is what a picker that has not
			// been asked reads as.
			return text.Render(keepHead(refusalLabel+f.preview.Refusal, w))
		}
		return text.Render(refusalLabel) + warn.Render(keepHead(f.preview.Refusal, reasonCells))
	case f.preview.Pending:
		return text.Render(keepHead(AccountAutoLabel+accountRowSep+accountAutoPending, w))
	case f.preview.Profile == "":
		return text.Render(keepHead(AccountAutoLabel, w))
	}

	head := AccountAutoLabel + accountAutoArrow + f.preview.Profile
	return f.rowWithParts(head, f.autoRowParts(), w)
}

// autoRowParts is the auto row's tail once the picker has picked: the plan,
// the shared windows it reported, the window of the session's own model, and
// -- only for a pick it made with a reservation -- its class, in Warning.
//
// The windows go through windowPart, so a spent one is marked exactly as it
// is on a named profile's row. Until #384 this row drew every figure in plain
// text and dropped the last two parts altogether: an account whose week was
// at 100% read `auto → alpha-0 · Max · 7d 100%` in the colour of a healthy
// one.
func (f *AccountField) autoRowParts() []accountRowPart {
	parts := make([]accountRowPart, 0, 4+len(accountWindowLabels))
	if f.preview.Tier != "" {
		parts = append(parts, accountRowPart{text: f.preview.Tier, style: lipgloss.NewStyle().Foreground(f.palette.Text)})
	}
	for i, label := range accountWindowLabels {
		if pct := f.autoWindowPct(i); pct != nil {
			parts = append(parts, f.windowPart(label, *pct))
		}
	}
	if label, pct, reported := f.autoModelWindow(); reported {
		parts = append(parts, f.windowPart(label, pct))
	}
	if class := f.pickClassShown(); class != "" {
		parts = append(parts, accountRowPart{
			text:  class,
			style: lipgloss.NewStyle().Foreground(f.palette.Warning),
			warns: true,
		})
	}
	return parts
}

// autoModelWindow is the window the picker reported for the session's own
// model. reported is false when it sent no figure. A figure with no label is
// still reported: a spent window nobody named is spent all the same.
func (f *AccountField) autoModelWindow() (label string, pct float64, reported bool) {
	if f.preview.ModelWindowPct == nil {
		return "", 0, false
	}
	return f.preview.ModelWindowLabel, *f.preview.ModelWindowPct, true
}

// autoModelWindowCell is the auto entry's cell in the model window column:
// the window the picker reported for the session's model, under the picker's
// own label. Empty while the column is not shown, so the list does not grow
// a column for this one row, and empty when the picker reported none.
func (f *AccountField) autoModelWindowCell() string {
	label, pct, reported := f.autoModelWindow()
	if f.sessionModelWindow == "" || !reported {
		return ""
	}
	return modelWindowText(label, pct)
}

// accountRowPart is one `·`-separated piece of the stack row past the
// profile name, with the color it is drawn in. A slice of these is what
// lets Row measure the whole tail before deciding how many cells the name
// may keep, without building the styled string twice.
type accountRowPart struct {
	text  string
	style lipgloss.Style
	// warns marks a part that says something is wrong -- a window at the
	// warn threshold, a class the picker gave a pick, an auth state -- as
	// against one that only informs. A row too narrow for every part drops
	// the informing ones first (rowWithParts).
	warns bool
}

// windowPart is one usage window as a row part: `<label> <pct>%`, in Warning
// at or past accountWarnThreshold. One rule, for a named profile's row and
// for the auto row alike.
func (f *AccountField) windowPart(label string, utilizationPct float64) accountRowPart {
	color := f.palette.Text
	atThreshold := utilizationPct >= accountWarnThreshold
	if atThreshold {
		color = f.palette.Warning
	}
	return accountRowPart{
		text:  modelWindowText(label, utilizationPct),
		style: lipgloss.NewStyle().Foreground(color),
		warns: atThreshold,
	}
}

// rowParts builds the row's tail (v3 spec §10.1): the plan, then one part
// per reported window in accountWindowLabels and one for the session model's
// own window when the app named one (#385), then -- only when it is not
// "ok" -- the auth status, in the three shapes accountWarning draws it in:
// `sign in again` in Danger for a dead credential, `expired` in Warning for
// a token between refreshes, and an unfamiliar value in Warning spelled the
// way clauth spelled it.
//
// A window at or past accountWarnThreshold is drawn in Warning, which is
// the surface the threshold change is most visible on: at v2's 100 a
// profile sitting at 98% read exactly like one sitting at 3%.
//
// Anything clauth did not report is simply absent rather than rendered as
// an em dash: v2 built this string by hand in two places with two
// different rules and left a dangling `· ` behind an empty AuthStatus
// (v3 spec §10.3's closing note). One builder, and a part that has nothing
// to say does not get a separator.
func (f *AccountField) rowParts(p clauth.Profile) []accountRowPart {
	plain := lipgloss.NewStyle().Foreground(f.palette.Text)
	parts := make([]accountRowPart, 0, 3+len(accountWindowLabels))
	if p.Tier != "" {
		parts = append(parts, accountRowPart{text: p.Tier, style: plain})
	}
	for _, label := range accountWindowLabels {
		w, ok := accountWindow(p, label)
		if !ok {
			continue
		}
		parts = append(parts, f.windowPart(label, w.UtilizationPct))
	}
	if w, reported := f.sessionModelWindowOf(p); reported {
		parts = append(parts, f.windowPart(w.Label, w.UtilizationPct))
	}
	switch f.status.AuthOf(p.Name) {
	case clauth.AuthSelfHealing:
		parts = append(parts, accountRowPart{
			text:  accountRowAuthExpired,
			style: lipgloss.NewStyle().Foreground(f.palette.Warning),
			warns: true,
		})
	case clauth.AuthUnrecognized:
		parts = append(parts, accountRowPart{
			text:  unrecognizedAuthWord(p.AuthStatus),
			style: lipgloss.NewStyle().Foreground(f.palette.Warning),
			warns: true,
		})
	case clauth.AuthDead:
		parts = append(parts, accountRowPart{
			text:  accountRowAuthFailed,
			style: lipgloss.NewStyle().Foreground(f.palette.Danger),
			warns: true,
		})
	}
	return parts
}

// profileByName finds the retained clauth.Profile called name. An empty
// name, or one clauth has never reported, is not known -- Row falls back
// to printing the name alone rather than inventing a tier for it.
func (f *AccountField) profileByName(name string) (clauth.Profile, bool) {
	if name == "" {
		return clauth.Profile{}, false
	}
	for _, p := range f.status.Profiles {
		if p.Name == name {
			return p, true
		}
	}
	return clauth.Profile{}, false
}

// accountPercent renders a utilization as both surfaces write it: a whole
// number and a percent sign, no window label.
func accountPercent(pct float64) string {
	return strconv.Itoa(int(math.Round(pct))) + "%"
}

// Panel is the profile picker, then any notes (SetNotes), then one status
// line, which carries -- in the same priority order v1 used -- a live
// verdict, then the degraded-status hint, then nothing. An inert field
// draws the status line alone: no list, whose rows would take no input,
// and no legend about a pin that would not launch (#182).
//
// The notes sit directly above the status line rather than against any row
// of the list: they are about how every account is launched, not about one.
func (f *AccountField) Panel(w, h int) string {
	if h < 1 {
		h = 1
	}
	notes := f.notesShown(h)
	lines := make([]string, 0, h)
	f.pickerRowsShown = 0
	if rows := h - 1 - len(notes); f.Enabled() && rows > 0 {
		f.pickerRowsShown = rows
		f.feedList(f.listContentFor(panelInner(w), rows))
		lines = append(lines, panelPickerLines(f.picker, w, rows, "row:"+f.ID()+":", f.palette)...)
	}
	for len(lines) < h-1-len(notes) {
		lines = append(lines, panelText("", w))
	}
	for _, n := range notes {
		if n.dim {
			lines = append(lines, panelText(dimHint(f.palette).Render(keepHead(n.text, panelInner(w))), w))
			continue
		}
		lines = append(lines, noteLine(n.text, w, f.palette))
	}
	lines = append(lines, panelStatusLine(f.panelStatus(panelInner(w)), f.filterCount(), w, f.palette))
	return panelBlock(w, h, lines...)
}

// notesShown is how many of the notes this panel height can afford, from the
// front. It keeps DirField.notesShown's rule: the status line and one list
// row -- the cursor's -- are spoken for first, because a report about how
// accounts are launched must never be the thing that empties the chooser. An
// inert field draws no list and no notes; its reason is the whole panel,
// and PanelRows books nothing more.
func (f *AccountField) notesShown(h int) []accountNote {
	if !f.Enabled() {
		return nil
	}
	notes := f.panelNotes()
	room := h - 2
	if room > len(notes) {
		room = len(notes)
	}
	if room < 0 {
		room = 0
	}
	return notes[:room]
}

// accountNote is one line of the panel's notes block: text, and whether it is
// informational (dim) rather than a warning.
type accountNote struct {
	text string
	dim  bool
}

// panelNotes is every line the notes block would draw, in the order a short
// panel gives them up from the back: SetNotes' reports about the config
// first, since they say an account may launch some other way than configured;
// then what the picker said about the account -- its reason for refusing, or
// for a pick it made, the pick's class and spent model window, and its
// reason for the pick (#384); then its own warnings; then its machine
// figures, which only inform (#165).
func (f *AccountField) panelNotes() []accountNote {
	refusalLines := f.refusalNotes()
	notes := make([]accountNote, 0, len(f.notes)+len(refusalLines)+len(f.preview.Warnings)+3)
	for _, n := range f.notes {
		notes = append(notes, accountNote{text: n})
	}
	for _, line := range refusalLines {
		notes = append(notes, accountNote{text: line})
	}
	if note := f.pickNote(); note != "" {
		notes = append(notes, accountNote{text: note})
	}
	if f.preview.PickReason != "" {
		notes = append(notes, accountNote{text: f.preview.PickReason})
	}
	for _, w := range f.preview.Warnings {
		notes = append(notes, accountNote{text: w})
	}
	if line := machineLine(f.preview); line != "" {
		notes = append(notes, accountNote{text: line, dim: true})
	}
	return notes
}

// refusalNotes is the picker's reason for refusing, as the lines the panel
// draws it on beneath the list: wrapped at spaces to accountRefusalWrapCells,
// and cut to accountRefusalMaxLines with an ellipsis when it runs longer. Nil
// when the picker did not refuse, and when there is no auto row for the
// refusal to be about: a picker that failed its probe is reported by the
// app's standing note (SetNotes), and this would say the same sentence twice.
//
// It is here and not in the auto row's badge because a refusal is the state
// that sends a person to the list to pin an account by hand, and the whole
// sentence is what they act on: which pool, which wall, and when it resets.
func (f *AccountField) refusalNotes() []string {
	if f.preview.Refusal == "" || !f.pickerAvailable {
		return nil
	}
	lines := fillLines(strings.Fields(f.preview.Refusal), accountRefusalWrapCells)
	if len(lines) > accountRefusalMaxLines {
		// The last line kept takes the start of the next one and is cut
		// back to the wrap, so it ends in the ellipsis and is never wider
		// than the lines above it. The next line's first word did not fit
		// on this one, so there is always something to cut.
		lastKept := lines[accountRefusalMaxLines-1] + " " + lines[accountRefusalMaxLines]
		lines = lines[:accountRefusalMaxLines]
		lines[accountRefusalMaxLines-1] = keepHead(lastKept, accountRefusalWrapCells)
	}
	return lines
}

// machineLine renders the picker's machine figures -- `machine  load 4.4 on 8
// cpus · swap 32%` -- or "" when it reported none of them. A load or swap
// figure it did not measure says so rather than reading as zero: the protocol
// allows null for every field, and "swap 0%" about a box nobody measured is a
// false reassurance.
func machineLine(p AccountPickerPreview) string {
	if p.Load1 == nil && p.NCPU == nil && p.SwapUsedPct == nil {
		return ""
	}
	load := "load unmeasured"
	if p.Load1 != nil {
		load = "load " + strconv.FormatFloat(*p.Load1, 'f', 1, 64)
	}
	// The cpu count qualifies the load, so it is shown whenever it was
	// measured -- even beside an unmeasured load -- and simply left off when
	// it was not, rather than spelled "unmeasured" a second time.
	if p.NCPU != nil {
		n := int(math.Round(*p.NCPU))
		unit := "cpus"
		if n == 1 {
			unit = "cpu"
		}
		load += " on " + strconv.Itoa(n) + " " + unit
	}
	swap := "swap unmeasured"
	if p.SwapUsedPct != nil {
		swap = "swap " + accountPercent(*p.SwapUsedPct)
	}
	return accountMachineLabel + "  " + load + " · " + swap
}

// filterCount is v3 spec §8.5's readout for this field. Nothing filters
// this list, so it is always the plain count and never a ratio; it is
// here because the panel caps at accountPanelMaxRows and can therefore
// scroll, and a scrollbar with no count says how far you are through a
// list of unstated length.
//
// It counts PROFILES, not picker rows: the `active` sentinel is a choice,
// not an account, so three profiles must not read `4 profiles`.
func (f *AccountField) filterCount() string {
	// An inert field draws no list at all, so a count beside the reason
	// would be describing rows that are not on screen.
	if !f.Enabled() {
		return ""
	}
	return filterCount(len(f.status.Profiles), len(f.status.Profiles), accountCountOne, accountCountMany)
}

// panelStatus renders the panel's last line at inner cells wide:
// SetVerdict's own live message (Danger) when it still applies to the
// current pin, the degraded-status hint (dim) when clauth's schema was
// unrecognized, the field's own empty-list sentence when there are no
// profiles at all, and otherwise the panel's legend.
//
// That last case used to be nothing at all, and the sentence used to be
// the sentinel row's own hint. v3 spec §8.1 measures a picker's columns
// over the whole set, so a row carrying prose sets the width of a column
// every other row has to live in -- and this line was reserved, empty,
// directly beneath it. It is the same move v3 spec §10.2 makes for the
// panel's `●` legend.
//
// The legend itself depends on whether a `●` is actually on screen (v3
// spec §10.2 writes it for the case where one is): with no live profile
// among the rows there is no glyph to explain, and the line goes back to
// saying what the `active` row means.
func (f *AccountField) panelStatus(inner int) string {
	switch {
	case f.remote != "":
		return dimHint(f.palette).Render("a session on " + f.remote + " uses that machine's own login")
	case f.unavailable != "":
		return dimHint(f.palette).Render(f.unavailable)
	case f.loading:
		// A submit refused for this row takes the line ahead of the phase
		// (draw-first spec §7.3): the phase is what is happening anyway,
		// and the refusal is the thing that just happened to the user.
		// SetVerdict's own staleness guard still applies -- a loading row's
		// Pin() is "", which is the key the refusal is recorded under.
		if f.verdictKey == f.Pin() && f.verdictText != "" {
			return lipgloss.NewStyle().Foreground(f.palette.Danger).Render(f.verdictText)
		}
		return dimHint(f.palette).Render(accountLoadingPanelHint)
	case !f.agentIsClaude:
		return dimHint(f.palette).Render(accountInertPanelHint)
	case f.verdictKey == f.Pin() && f.verdictText != "":
		return lipgloss.NewStyle().Foreground(f.palette.Danger).Render(f.verdictText)
	case f.status.Degraded:
		return dimHint(f.palette).Render(accountDegradedHint)
	case len(f.status.Profiles) == 0:
		return dimHint(f.palette).Render(accountPanelEmpty)
	default:
		return dimHint(f.palette).Render(f.panelLegend(inner))
	}
}

// panelLegend picks the widest legend that fits inner cells, first-fit
// down a two-rung ladder and then the `active` sentence -- the same
// degradation footer.go's fitFooter runs on the line below, spelled out
// here rather than shared because that one is crossed with a constant tail
// this line has no equivalent of.
func (f *AccountField) panelLegend(inner int) string {
	// The auto row's legend outranks the `●` one while auto is the selection:
	// it explains the row the ✓ is actually sitting on, which is what a legend
	// is for. It has no short rung -- there is no shorter honest way to say
	// what "auto" means -- so it falls straight through to accountActiveLegend
	// on a panel too narrow for it.
	if f.IsAuto() && lipgloss.Width(accountAutoLegend) <= inner {
		return accountAutoLegend
	}
	if _, live := f.profileByName(f.status.ActiveProfile); live {
		for _, rung := range []string{accountLiveLegend, accountLiveLegendShort} {
			if lipgloss.Width(rung) <= inner {
				return rung
			}
		}
	}
	return accountActiveLegend
}

// PanelRows is the "active" row, the "auto" row when a picker exists, one row
// per profile, one per note (SetNotes), and the status line, capped at
// accountPanelMaxRows -- notes inside the cap, as DirField books its own.
func (f *AccountField) PanelRows() int {
	// An inert field wants only the status line, which is all Panel draws
	// for it -- the same accounting IssueField.PanelRows does.
	if !f.Enabled() {
		return 1
	}
	rows := 2 + len(f.status.Profiles) + len(f.panelNotes())
	if f.pickerAvailable {
		rows++
	}
	return capRows(rows, accountPanelMaxRows)
}

// FooterRungs implements form.go's footerHinter for the state footer.go's
// per-zone table cannot see: an inert row ignores ↑↓ and ↵ (Update,
// Complete), so the table's "↑↓ browse · ↵ pin" would promise keys that do
// nothing. The sentence PlacementField and OptionsField use for the same
// state.
func (f *AccountField) FooterRungs() []string {
	if !f.Enabled() {
		return []string{"nothing to set here"}
	}
	return nil
}
