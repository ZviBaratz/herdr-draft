package form

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ZviBaratz/herdr-draft/internal/form/widgets"
	"github.com/ZviBaratz/herdr-draft/internal/theme"
)

// update regenerates the golden frames under testdata/frames instead of
// comparing against them -- the brief's own harness contract ("run with
// -update to regenerate").
var update = flag.Bool("update", false, "regenerate golden frames")

// assertFrame is the brief's own golden-frame harness (task-16-brief.md
// step 2), adapted to this package's own "internal test package, not an
// external _test package" convention (every existing test file in
// internal/form and internal/form/widgets -- keys_test.go, picker_test.go,
// chiprow_test.go, textarea_test.go -- is `package form`/`package
// widgets`, never `..._test`; the brief's own snippet writes `m
// form.Model` because it's illustrating the shape from outside the
// package, which this file, being inside it, spells as plain `Model`).
func assertFrame(t *testing.T, name string, m Model, w, h int) {
	t.Helper()
	got := m.ViewAt(w, h)
	path := filepath.Join("testdata", "frames", name+".txt")
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil || string(want) != got {
		t.Errorf("frame %s mismatch (run with -update to regenerate)\n%s", name, got)
	}
}

// stubSection is a minimal, fully configurable Section test double. It
// also spies on Focus/Blur/Update call counts so focus-ring and
// grammar-wiring tests can assert on behavior, not just rendered output.
type stubSection struct {
	id      string
	enabled bool

	label      string
	value      string
	panelLines []string

	focused     bool
	focusCalls  int
	blurCalls   int
	updateCalls int
	updateMsgs  []tea.Msg
}

func newStub(id string) *stubSection {
	return &stubSection{
		id:      id,
		enabled: true,
		label:   id,
		value:   id + " value",
	}
}

// withPanel gives the stub a panel n lines tall, each line naming its
// own index so a test can tell real panel content from the blank fill
// the form adds under it.
func (s *stubSection) withPanel(n int) *stubSection {
	s.panelLines = make([]string, n)
	for i := range s.panelLines {
		s.panelLines[i] = fmt.Sprintf("%s panel %d", s.id, i)
	}
	return s
}

func (s *stubSection) ID() string    { return s.id }
func (s *stubSection) Enabled() bool { return s.enabled }
func (s *stubSection) Label() string { return s.label }

// Row deliberately consults nothing but the width it is handed -- not
// the window height, not its own focus state. That is the contract
// TestRowStack_RowsRenderIdenticallyAtEveryHeight enforces from the
// outside.
func (s *stubSection) Row(w int) string { return fitLine(s.value, w) }

// Panel calls fitBlock directly. It used to go through a layout.go
// helper, sectionLines, whose only caller was this line -- a v1
// compose-path survivor that #16 item 3 removed rather than leave a
// production file holding a function only a stub used.
func (s *stubSection) Panel(w, h int) string {
	return fitBlock(strings.Join(s.panelLines, "\n"), h, w)
}

func (s *stubSection) PanelRows() int { return len(s.panelLines) }

func (s *stubSection) Focus() tea.Cmd {
	s.focused = true
	s.focusCalls++
	return nil
}

func (s *stubSection) Blur() {
	s.focused = false
	s.blurCalls++
}

func (s *stubSection) Update(msg tea.Msg) tea.Cmd {
	s.updateCalls++
	s.updateMsgs = append(s.updateMsgs, msg)
	return nil
}

// titledStub layers titleValuer onto a stubSection, for zoneFor's
// TitleEmpty wiring.
type titledStub struct {
	stubSection
	value string
}

func (t *titledStub) Value() string { return t.value }

// hintingStub layers footerHinter (form.go) onto a stubSection, for the
// contextual footer.
type hintingStub struct {
	stubSection
	rungs []string
}

func (s *hintingStub) FooterRungs() []string { return s.rungs }

// --- focus ring: wrap + skip disabled -----------------------------------

// TestModel_FocusRingSkipsDisabledAndWraps is task-16 brief step 3's
// literal requirement: "focus ring wraps and skips disabled." Three
// caller sections (a enabled, b DISABLED, c enabled) plus New's own
// always-enabled internal "create" section give a four-stop ring
// [a, b, c, create]. Advancing from a must land on c (skipping disabled
// b); advancing again reaches create; advancing a third time must wrap
// all the way back to a (skipping b again, from the other direction).
// Shift+Tab (Back) is checked to wrap and skip symmetrically.
func TestModel_FocusRingSkipsDisabledAndWraps(t *testing.T) {
	a := newStub("a")
	b := newStub("b")
	b.enabled = false
	c := newStub("c")

	m := New(Setup{Palette: theme.Default(), Sections: []Section{a, b, c}})
	if _, cmd := m.Update(nil); cmd != nil {
		t.Fatalf("Update(nil) returned a non-nil cmd: %v", cmd)
	}
	if cmd := m.Init(); cmd != nil {
		// createSection.Focus and stubSection.Focus both return nil, so
		// Init should too, but don't assume -- fail loudly if that ever
		// changes silently.
		t.Fatalf("Init() returned a non-nil cmd: %v", cmd)
	}

	current := func() string { return m.ring.current().ID() }

	if got := current(); got != "a" {
		t.Fatalf("initial focus = %q, want %q", got, "a")
	}
	if !a.focused {
		t.Fatalf("a.focused = false after Init")
	}

	step := func(msg tea.KeyPressMsg) {
		t.Helper()
		next, _ := m.Update(msg)
		m = next.(Model)
	}

	step(keyTab)
	if got := current(); got != "c" {
		t.Fatalf("after 1 Tab from a: focus = %q, want %q (b is disabled)", got, "c")
	}
	if b.focusCalls != 0 {
		t.Fatalf("disabled section b was Focus()ed %d times, want 0", b.focusCalls)
	}
	if !c.focused || a.focused {
		t.Fatalf("focus state after 1 Tab: a.focused=%v c.focused=%v, want a=false c=true", a.focused, c.focused)
	}

	step(keyTab)
	if got := current(); got != "create" {
		t.Fatalf("after 2 Tabs from a: focus = %q, want %q", got, "create")
	}

	step(keyTab)
	if got := current(); got != "a" {
		t.Fatalf("after 3 Tabs from a: focus = %q, want %q (wraps, skipping disabled b)", got, "a")
	}
	if b.focusCalls != 0 {
		t.Fatalf("disabled section b was Focus()ed %d times across a full wrap, want 0", b.focusCalls)
	}

	// Shift+Tab (Back) from a must wrap the OTHER way, straight to
	// create, skipping disabled b in the backward direction too.
	step(keyShiftTab)
	if got := current(); got != "create" {
		t.Fatalf("after Shift+Tab from a: focus = %q, want %q (wraps backward, skipping disabled b)", got, "create")
	}
}

// retryStub is a stub section that is disabled but still asks for a ring
// stop -- the shape AccountField takes while clauth is unavailable (#200):
// focusing it is what retries the integration that failed, so a ring that
// skips it leaves the retry reachable by mouse alone.
type retryStub struct {
	*stubSection
	retry bool
}

func (s *retryStub) RetryOnFocus() bool { return s.retry }

// TestModel_ARetryOnFocusSectionIsAStopWhileDisabled pins the exception
// nextEnabled makes for #200, and pins it at the mechanism: a disabled
// section is skipped, unless it asks for the stop.
//
// Both halves are asserted. "The ring reaches it" alone would also pass
// for a ring that had stopped honouring Enabled() at all, which is the
// rule #191 rests on.
func TestModel_ARetryOnFocusSectionIsAStopWhileDisabled(t *testing.T) {
	for _, tc := range []struct {
		name  string
		retry bool
		want  string
	}{
		{"asks for the stop", true, "middle"},
		{"does not", false, "create"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := newStub("before")
			middle := &retryStub{stubSection: newStub("middle"), retry: tc.retry}
			middle.enabled = false

			m := New(Setup{Palette: theme.Default(), Sections: []Section{before, middle}})
			if cmd := m.Init(); cmd != nil {
				t.Fatalf("Init() returned a non-nil cmd: %v", cmd)
			}
			if got := m.FocusedID(); got != "before" {
				t.Fatalf("initial focus = %q, want %q", got, "before")
			}

			next, _ := m.Update(keyTab)
			m = next.(Model)
			if got := m.FocusedID(); got != tc.want {
				t.Errorf("retry=%v: focus after one Tab = %q, want %q", tc.retry, got, tc.want)
			}
		})
	}
}

// TestNewFocusRing_DoesNotOpenOnARetryOnlySection: a section that only
// wants the stop so focusing it can retry something is not where the form
// should OPEN. The ring's resting index stays Enabled()-only, so the first
// thing a user sees is a row they can use.
func TestNewFocusRing_DoesNotOpenOnARetryOnlySection(t *testing.T) {
	first := &retryStub{stubSection: newStub("first"), retry: true}
	first.enabled = false
	second := newStub("second")

	r := newFocusRing([]Section{first, second})
	if got := r.current().ID(); got != "second" {
		t.Errorf("a fresh ring opened on %q, want %q -- a retry-only section is a stop, not a resting place", got, "second")
	}
}

// TestModel_PlacementIsAStopOnlyWithoutAWorktree pins placement spec §14
// at the mechanism, not a rendering of it: nextEnabled (focus.go) gates
// every ring stop on Section.Enabled(), so under a worktree Tab must walk
// past the placement row entirely -- there is nothing on it to choose. A
// golden frame cannot pin this; it records what a state looks like once
// focus is already there, not whether the ring's key-driven walk reaches
// it. Both states are asserted, because "skipped with a worktree" alone
// would also pass for a field the ring never reaches at all.
func TestModel_PlacementIsAStopOnlyWithoutAWorktree(t *testing.T) {
	for _, tc := range []struct {
		name       string
		worktreeOn bool
		want       string
	}{
		{"worktree off", false, "placement"},
		{"worktree on", true, "create"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := newStub("before")
			placement := NewPlacementField(theme.Default())
			placement.SetWorktreeOn(tc.worktreeOn)

			m := New(Setup{Palette: theme.Default(), Sections: []Section{before, placement}})
			if cmd := m.Init(); cmd != nil {
				t.Fatalf("Init() returned a non-nil cmd: %v", cmd)
			}
			if got := m.FocusedID(); got != "before" {
				t.Fatalf("initial focus = %q, want %q", got, "before")
			}

			next, _ := m.Update(keyTab)
			m = next.(Model)
			if got := m.FocusedID(); got != tc.want {
				t.Errorf("worktreeOn=%v: focus after one Tab from %q = %q, want %q", tc.worktreeOn, "before", got, tc.want)
			}
		})
	}
}

// TestModel_FocusedID pins FocusedID (added in Task 20 for the app layer's
// own "clauth: load ... on account focus" reaction, see its own doc
// comment): it must track the ring's own current section across Tab moves,
// and degrade to "" for an unconstructed zero-value Model.
func TestModel_FocusedID(t *testing.T) {
	var zero Model
	if got := zero.FocusedID(); got != "" {
		t.Fatalf("zero-value Model.FocusedID() = %q, want \"\"", got)
	}

	a := newStub("a")
	c := newStub("c")
	m := New(Setup{Palette: theme.Default(), Sections: []Section{a, c}})
	m.Init()

	if got := m.FocusedID(); got != "a" {
		t.Fatalf("FocusedID() after Init = %q, want %q", got, "a")
	}

	next, _ := m.Update(keyTab)
	m = next.(Model)
	if got := m.FocusedID(); got != "c" {
		t.Fatalf("FocusedID() after 1 Tab = %q, want %q", got, "c")
	}

	next, _ = m.Update(keyTab)
	m = next.(Model)
	if got := m.FocusedID(); got != "create" {
		t.Fatalf("FocusedID() after 2 Tabs = %q, want %q", got, "create")
	}
}

// TestModel_SectionIDs pins SectionIDs' own reason for existing (Task 20
// fix round 1): unlike Tab-driven navigation, it must include a DISABLED
// section too, at its real construction position -- a plain Tab-walk would
// silently skip it (focus.go's nextEnabled), which is exactly the gap that
// let a real construction-order regression slip past an earlier version of
// this test suite undetected.
func TestModel_SectionIDs(t *testing.T) {
	var zero Model
	if got := zero.SectionIDs(); got != nil {
		t.Fatalf("zero-value Model.SectionIDs() = %v, want nil", got)
	}

	a := newStub("a")
	b := newStub("b")
	b.enabled = false
	c := newStub("c")
	m := New(Setup{Palette: theme.Default(), Sections: []Section{a, b, c}})

	got := m.SectionIDs()
	want := []string{"a", "b", "c", "create"}
	if len(got) != len(want) {
		t.Fatalf("SectionIDs() = %v, want %v", got, want)
	}
	for i, id := range want {
		if got[i] != id {
			t.Fatalf("SectionIDs()[%d] = %q, want %q (full: %v)", i, got[i], id, got)
		}
	}
}

// TestModel_FocusByID pins FocusByID (added in Task 20b for the app
// layer's own submit-time validation, spec §9: "a failing submit
// re-focuses Title" -- see focus.go's own already-existing focusByID doc
// comment, which named exactly this use case before this public entry
// point existed): it must move the ring directly to the named section
// (skipping the wrap/skip-disabled walk Tab uses), work even when that
// section is currently DISABLED (focusByID's own documented contract,
// unlike Tab navigation), and degrade to a nil Cmd for both an unknown id
// and a zero-value Model.
func TestModel_FocusByID(t *testing.T) {
	var zero Model
	if cmd := zero.FocusByID("a"); cmd != nil {
		t.Fatalf("zero-value Model.FocusByID(\"a\") returned a non-nil Cmd, want nil")
	}

	a := newStub("a")
	b := newStub("b")
	b.enabled = false
	c := newStub("c")
	m := New(Setup{Palette: theme.Default(), Sections: []Section{a, b, c}})
	m.Init()

	if got := m.FocusedID(); got != "a" {
		t.Fatalf("FocusedID() after Init = %q, want %q", got, "a")
	}

	m.FocusByID("c")
	if got := m.FocusedID(); got != "c" {
		t.Fatalf("FocusedID() after FocusByID(\"c\") = %q, want %q", got, "c")
	}

	// Unlike Tab, FocusByID reaches a DISABLED section directly.
	m.FocusByID("b")
	if got := m.FocusedID(); got != "b" {
		t.Fatalf("FocusedID() after FocusByID(\"b\") (disabled) = %q, want %q", got, "b")
	}

	if cmd := m.FocusByID("no-such-id"); cmd != nil {
		t.Fatalf("FocusByID(\"no-such-id\") returned a non-nil Cmd, want nil")
	}
	if got := m.FocusedID(); got != "b" {
		t.Fatalf("FocusedID() after an unknown FocusByID = %q, want unchanged %q", got, "b")
	}
}

// --- MapKey wiring: Submit/Cancel/Clear/ActionNone forwarding ----------

// TestModel_CtrlSSubmitsFromAnyZone checks handleKey's ActionSubmit wiring:
// Ctrl+S must produce a tea.Cmd whose invocation yields SubmitMsg{},
// regardless of which section (including a non-title, non-create one) is
// currently focused -- keys.go's MapKey documents Ctrl+S as
// submit-from-anywhere.
func TestModel_CtrlSSubmitsFromAnyZone(t *testing.T) {
	a := newStub("a")
	m := New(Setup{Palette: theme.Default(), Sections: []Section{a}})
	m.Init()

	_, cmd := m.Update(keyCtrlS)
	if cmd == nil {
		t.Fatalf("Ctrl+S produced a nil cmd")
	}
	if _, ok := cmd().(SubmitMsg); !ok {
		t.Fatalf("Ctrl+S cmd's message = %#v, want SubmitMsg{}", cmd())
	}
}

// TestModel_EnterSubmitsFromTheTitleAndThePrompt pins v2 spec §8's
// fast path end to end, through the real Sections rather than through
// MapKey alone: a non-empty title and the prompt both CREATE on Enter,
// and the prompt's newline keys still insert newlines instead.
//
// The prompt half is the change §8 makes ("↵ from the prompt submits
// rather than advancing. Nothing used it for a newline; ⌃J, ⇧↵ and ⌥↵
// keep that job") and the half the companion view plan's footer table
// got wrong; the title half is unchanged and here to keep the pair
// asserted together, since "open, type a title, Enter" and "type the
// prompt, Enter" are one contract from the user's side.
func TestModel_EnterSubmitsFromTheTitleAndThePrompt(t *testing.T) {
	palette := theme.Default()
	title := NewTitleField(palette)
	title.SetTitle("fix login redirect loop", false)
	prompt := NewPromptField(palette)

	m := New(Setup{Palette: palette, Sections: []Section{title, prompt}, InitialFocusID: "title"})
	m.Init()

	_, cmd := m.Update(keyEnter)
	if cmd == nil {
		t.Fatalf("Enter on a non-empty title produced a nil cmd")
	}
	if _, ok := cmd().(SubmitMsg); !ok {
		t.Fatalf("Enter on a non-empty title = %#v, want SubmitMsg{}", cmd())
	}

	if c := m.FocusByID("prompt"); c != nil {
		c()
	}
	_, cmd = m.Update(keyEnter)
	if cmd == nil {
		t.Fatalf("Enter in the prompt produced a nil cmd")
	}
	if _, ok := cmd().(SubmitMsg); !ok {
		t.Fatalf("Enter in the prompt = %#v, want SubmitMsg{}", cmd())
	}
	if got := prompt.Value(); got != "" {
		t.Fatalf("prompt value after Enter = %q, want Enter to submit rather than type", got)
	}

	// ...and the three newline keys still are newline keys.
	for _, k := range []tea.KeyPressMsg{keyCtrlJ, keyShiftEnter, keyAltEnter} {
		before := prompt.Value()
		_, cmd = m.Update(k)
		if cmd != nil {
			if _, ok := cmd().(SubmitMsg); ok {
				t.Fatalf("%s in the prompt submitted; it must insert a newline", k.String())
			}
		}
		if prompt.Value() == before {
			t.Fatalf("%s in the prompt left the value at %q, want a newline inserted", k.String(), before)
		}
	}
}

// TestModel_EscCancels checks handleKey's ActionCancel wiring.
func TestModel_EscCancels(t *testing.T) {
	m := New(Setup{Palette: theme.Default(), Sections: []Section{newStub("a")}})
	m.Init()

	_, cmd := m.Update(keyEsc)
	if cmd == nil {
		t.Fatalf("Esc produced a nil cmd")
	}
	if _, ok := cmd().(CancelMsg); !ok {
		t.Fatalf("Esc cmd's message = %#v, want CancelMsg{}", cmd())
	}
}

// TestModel_CtrlRCtrlRClears checks the double-tap clear gesture end to
// end: the first Ctrl+R only arms it (no ClearRequestedMsg yet, and the
// footer's rendered hint switches from "⌃R clear" to "⌃R again" --
// asserted directly on the unexported clearArmed field, same
// same-package white-box convention keys_test.go itself uses), the
// second, consecutive Ctrl+R fires it.
func TestModel_CtrlRCtrlRClears(t *testing.T) {
	m := New(Setup{Palette: theme.Default(), Sections: []Section{newStub("a")}})
	m.Init()

	next, cmd := m.Update(keyCtrlR)
	m = next.(Model)
	if cmd != nil {
		t.Fatalf("first Ctrl+R produced a non-nil cmd (should only arm): %v", cmd())
	}
	if !m.clearArmed {
		t.Fatalf("m.clearArmed = false after first Ctrl+R, want true")
	}

	next, cmd = m.Update(keyCtrlR)
	m = next.(Model)
	if cmd == nil {
		t.Fatalf("second consecutive Ctrl+R produced a nil cmd")
	}
	if _, ok := cmd().(ClearRequestedMsg); !ok {
		t.Fatalf("second Ctrl+R cmd's message = %#v, want ClearRequestedMsg{}", cmd())
	}
	if m.clearArmed {
		t.Fatalf("m.clearArmed = true after the clear fired, want false (MapKey disarms on every keypress but a first Ctrl+R)")
	}
}

// TestModel_UnclassifiedKeyForwardsToFocusedSection checks ActionNone's
// forwarding path: a keypress MapKey's grammar doesn't classify (a plain
// rune) must reach the focused section's own Update, and only that one.
func TestModel_UnclassifiedKeyForwardsToFocusedSection(t *testing.T) {
	a, b := newStub("a"), newStub("b")
	m := New(Setup{Palette: theme.Default(), Sections: []Section{a, b}})
	m.Init()

	m.Update(keyX)

	if a.updateCalls != 1 {
		t.Fatalf("focused section a.updateCalls = %d, want 1", a.updateCalls)
	}
	if b.updateCalls != 0 {
		t.Fatalf("unfocused section b.updateCalls = %d, want 0", b.updateCalls)
	}
}

// --- zoneFor -------------------------------------------------------------

func TestZoneFor(t *testing.T) {
	cases := []struct {
		name string
		s    Section
		want ZoneKind
	}{
		{"nil section", nil, ZonePlacement},
		{"canonical dir", newStub("dir"), ZoneDir},
		{"canonical prompt", newStub("prompt"), ZonePrompt},
		{"canonical create", newStub("create"), ZoneCreate},
		{"unknown ID falls back to a plain zone", newStub("widget-x"), ZonePlacement},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := zoneFor(c.s).Kind; got != c.want {
				t.Errorf("zoneFor(%v).Kind = %v, want %v", c.name, got, c.want)
			}
		})
	}
}

// TestZoneFor_EveryRealFieldHasItsOwnZone guards the hole zoneKindByID's
// fallback leaves open: an ID it does not know silently becomes
// ZonePlacement, which is the right answer for a test stub and a wrong,
// SILENT one for a real field. The worktree collapse removed two entries
// from that map, so this is the assertion that says nothing fell through
// with them.
func TestZoneFor_EveryRealFieldHasItsOwnZone(t *testing.T) {
	palette := theme.Default()
	want := map[string]ZoneKind{
		"issue":     ZoneIssue,
		"title":     ZoneTitle,
		"prompt":    ZonePrompt,
		"dir":       ZoneDir,
		"worktree":  ZoneWorktree,
		"placement": ZonePlacement,
		"agent":     ZoneAgent,
		"account":   ZoneAccount,
	}
	fields := []Section{
		NewIssueField(palette), NewTitleField(palette), NewPromptField(palette),
		NewDirField(palette), NewWorktreeField(palette), NewPlacementField(palette),
		NewAgentField(palette), NewAccountField(palette),
	}
	for _, f := range fields {
		expected, known := want[f.ID()]
		if !known {
			t.Fatalf("field %q is not in this test's own table -- add it when adding a field", f.ID())
		}
		if got := zoneFor(f).Kind; got != expected {
			t.Errorf("zoneFor(%q).Kind = %v, want %v", f.ID(), got, expected)
		}
	}
}

func TestZoneFor_TitleEmpty(t *testing.T) {
	empty := &titledStub{stubSection: *newStub("title"), value: "  "}
	filled := &titledStub{stubSection: *newStub("title"), value: "hello"}
	noValuer := newStub("title") // ID "title" but no Value() method.

	if !zoneFor(empty).TitleEmpty {
		t.Errorf("zoneFor(blank Value()).TitleEmpty = false, want true")
	}
	if zoneFor(filled).TitleEmpty {
		t.Errorf("zoneFor(non-blank Value()).TitleEmpty = true, want false")
	}
	if !zoneFor(noValuer).TitleEmpty {
		t.Errorf("zoneFor(no titleValuer).TitleEmpty = false, want true (conservative default)")
	}
}

// --- constant-height invariant -------------------------------------------

// TestModel_ConstantHeightAcrossFocusMoves pins what survives of spec §6's
// "constant-height sections for a given window size": at a FIXED (w, h),
// moving focus never changes the composed render's own line count -- it is
// always exactly h, so nothing above or below the form shifts as the user
// Tabs.
//
// TestRowStack_RowsNeverMoveAcrossFocus is the sharper claim this one
// could not make in v1, where a shared height budget refilled the focused
// section and reflowed the whole form.
func TestModel_ConstantHeightAcrossFocusMoves(t *testing.T) {
	m := New(Setup{Palette: theme.Default(), Sections: []Section{newStub("a"), newStub("b")}})
	m.Init()

	before := strings.Count(m.ViewAt(80, 24), "\n")

	next, _ := m.Update(keyTab)
	m = next.(Model)
	next, _ = m.Update(keyTab)
	m = next.(Model)

	after := strings.Count(m.ViewAt(80, 24), "\n")

	if before != after {
		t.Fatalf("composed line count changed as focus moved: before=%d after=%d", before, after)
	}
}

// --- zero-value Model safety ----------------------------------------------

// TestZeroValueModel_DoesNotPanic pins this project's "no panics in
// production code" rule against a zero-value Model (`var m Model`, or any
// Model obtained some way other than New): Model's own doc comment says
// construction via New is required, but a caller that gets this wrong
// must still fail safely, not crash. Every entry point
// (Init/Update/View/ViewAt) is exercised, including four different
// message kinds through Update -- a window resize (the one message a
// zero-value Model must still record, since width/height are plain
// fields, not ring-derived), a key press (would otherwise reach
// handleKey's zoneFor/MapKey/ring dispatch), a paste, and a message class
// Update's switch never classifies at all -- inside a single deferred
// recover, so a regression's failure names which call panicked rather
// than just "test crashed."
func TestZeroValueModel_DoesNotPanic(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("zero-value Model panicked: %v", r)
		}
	}()

	var m Model

	if cmd := m.Init(); cmd != nil {
		t.Errorf("Init() on a zero-value Model returned a non-nil cmd")
	}

	next, cmd := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = next.(Model)
	if cmd != nil {
		t.Errorf("Update(WindowSizeMsg) on a zero-value Model returned a non-nil cmd")
	}
	if m.width != 80 || m.height != 24 {
		t.Errorf("Update(WindowSizeMsg) on a zero-value Model left width=%d height=%d, want 80x24 (width/height are plain fields, not ring-derived)", m.width, m.height)
	}

	next, cmd = m.Update(keyTab)
	m = next.(Model)
	if cmd != nil {
		t.Errorf("Update(a KeyPressMsg) on a zero-value Model returned a non-nil cmd")
	}

	next, cmd = m.Update(tea.PasteMsg{Content: "pasted text"})
	m = next.(Model)
	if cmd != nil {
		t.Errorf("Update(PasteMsg) on a zero-value Model returned a non-nil cmd")
	}

	next, cmd = m.Update(struct{ unclassified bool }{})
	m = next.(Model)
	if cmd != nil {
		t.Errorf("Update(an unclassified msg) on a zero-value Model returned a non-nil cmd")
	}

	if v := m.View(); v.Content != "" {
		t.Errorf("View() on a zero-value Model = %q, want empty content", v.Content)
	}

	if got := m.ViewAt(80, 24); got != "" {
		t.Errorf("ViewAt(80, 24) on a zero-value Model = %q, want \"\"", got)
	}
}

// --- golden frames ---------------------------------------------------------

// pickerSection and chipRowSection wrap this package's own real widgets
// (internal/form/widgets, Task 14) rather than fabricated placeholder
// content, so the golden frames below exercise -- and the paintLine
// background-painting fix in sizes.go is stress-tested against -- actual
// multi-span styled output (Picker's cursor-row accent highlighting and
// its "✓" Marker convention, ChipRow's cursor highlighting), not just
// plain unstyled stub text.
//
// Both render a one-line value row and put their widget in the panel,
// exactly as a real field does.
type pickerSection struct {
	id      string
	picker  *widgets.Picker
	enabled bool
	rows    int
}

func (s *pickerSection) ID() string             { return s.id }
func (s *pickerSection) Enabled() bool          { return s.enabled }
func (s *pickerSection) Focus() tea.Cmd         { return nil }
func (s *pickerSection) Blur()                  {}
func (s *pickerSection) Update(tea.Msg) tea.Cmd { return nil }
func (s *pickerSection) Height(int) int         { return s.rows }
func (s *pickerSection) MinHeight() int         { return 1 }
func (s *pickerSection) View(inner, h int) string {
	return s.picker.View(inner, h)
}
func (s *pickerSection) Label() string { return s.id }
func (s *pickerSection) Row(w int) string {
	if sel, ok := s.picker.Selected(); ok && len(sel.Cells) > 0 {
		return fitLine(sel.Cells[0], w)
	}
	return fitLine("none", w)
}
func (s *pickerSection) Panel(w, h int) string {
	return panelBlock(w, h, panelPickerLines(s.picker, w, h, "row:"+s.id+":", theme.Default())...)
}
func (s *pickerSection) PanelRows() int { return capRows(s.picker.FilteredLen(), s.rows) }

// chipRowSection always reserves the hint line regardless of whether the
// currently selected chip carries one -- the "field wrappers must always
// reserve the hint line" rule this task's own brief calls out
// (widgets.ChipRow.View's line count is otherwise hint-dependent; see
// chiprow.go's own doc comment), so Height stays a true constant.
type chipRowSection struct {
	id      string
	row     *widgets.ChipRow
	enabled bool
}

func (s *chipRowSection) ID() string             { return s.id }
func (s *chipRowSection) Enabled() bool          { return s.enabled }
func (s *chipRowSection) Focus() tea.Cmd         { return nil }
func (s *chipRowSection) Blur()                  {}
func (s *chipRowSection) Update(tea.Msg) tea.Cmd { return nil }
func (s *chipRowSection) Height(int) int         { return 2 }
func (s *chipRowSection) MinHeight() int         { return 1 }
func (s *chipRowSection) View(inner, h int) string {
	v := s.row.View(inner)
	if !strings.Contains(v, "\n") {
		pad := inner
		if pad < 0 {
			pad = 0
		}
		v += "\n" + strings.Repeat(" ", pad)
	}
	return fitBlock(v, h, inner)
}
func (s *chipRowSection) Label() string    { return s.id }
func (s *chipRowSection) Row(w int) string { return fitLine(s.row.Selected().Label, w) }
func (s *chipRowSection) PanelRows() int   { return 1 }
func (s *chipRowSection) Panel(w, h int) string {
	v := s.row.MarkedView(panelInner(w), "chip:"+s.id+":")
	if idx := strings.IndexByte(v, '\n'); idx >= 0 {
		v = v[:idx]
	}
	return panelBlock(w, h, panelMarked(v, false, theme.Default()))
}

// buildEmptyForm returns a form with two representative-but-still-stub
// Sections (an "issue"-shaped Picker, an "agent"-shaped ChipRow) in their
// default state, for the golden frames task-16 brief step 3 requires:
// one at an ordinary size and one with room to spare.
func buildEmptyForm(palette theme.Palette) Model {
	issue := widgets.NewPicker(palette)
	issue.SetColumns(widgets.PickerColumn{Tone: widgets.ToneDim}, widgets.PickerColumn{Flex: true})
	// Current, not a "✓" Marker: v3 spec §8.2 gives the current-value
	// glyph to Current and reserves Marker for the attention "!", so a
	// literal check mark here would now collide with the glyph the picker
	// draws itself.
	issue.SetItems(1, []widgets.PickerItem{
		{ID: "eng-100", Cells: []string{"ENG-100", "Fix login bug"}, Badge: "In Progress", BadgeTone: widgets.ToneDim},
		{ID: "eng-101", Cells: []string{"ENG-101", "Add dark mode"}, Badge: "Todo", BadgeTone: widgets.ToneDim, Current: true},
		{ID: "eng-102", Cells: []string{"ENG-102", "Refactor auth"}, Badge: "Todo", BadgeTone: widgets.ToneDim},
	})

	agent := widgets.NewChipRow(palette)
	agent.SetChips([]widgets.Chip{
		{ID: "claude", Label: "claude"},
		{ID: "codex", Label: "codex", FocusHint: "full access mode"},
	})

	m := New(Setup{
		Palette: palette,
		Sections: []Section{
			&pickerSection{id: "issue", picker: issue, enabled: true, rows: 3},
			&chipRowSection{id: "agent", row: agent, enabled: true},
		},
		Name: "new session",
	})
	m.SetContext("herdr-draft · main")
	m.Init()
	return m
}

func TestFrames_Empty(t *testing.T) {
	palette := theme.Default()
	assertFrame(t, "empty-80x24", buildEmptyForm(palette), 80, 24)
	// 150x44 rather than the retired 120x40 -- v3 spec §12; the oversized
	// frame's job is the layout with room to spare, and 120x40 is not a
	// size herdr's fixed-cell popup can produce.
	assertFrame(t, "empty-150x44", buildEmptyForm(palette), 150, 44)
}

// buildManySections returns a form with n stub row Sections, each asking
// for a panel `panelRows` tall -- more stack rows and more panel than a
// short window can hold at once, so v2's own degradation ladder
// (rowlayout.go's layoutFrame plus compose's stackWindow scroll) is
// actually forced to engage rather than never triggered.
func buildManySections(palette theme.Palette, n, panelRows int) Model {
	sections := make([]Section, 0, n)
	for i := 0; i < n; i++ {
		sections = append(sections, newStub(fmt.Sprintf("field-%d", i)).withPanel(panelRows))
	}
	m := New(Setup{Palette: palette, Sections: sections, Name: "new session"})
	m.Init()
	return m
}

// TestDegradation_FooterAndFocusedRowSurvive is v2's replacement for
// v1's "degradation at 80x20 keeps the Create button visible": the
// promise is the same one (spec §6 field 9, v2 spec §9's "the footer and
// its buttons are never dropped"), asserted at the two sizes below the
// popup floor where v2's ladder is doing real work -- 64x12, where the
// header and both rules are gone and the panel sits on its three-row
// floor, and 40x8, where the row stack itself has started scrolling.
//
// Six stub fields with four-row panels is deliberately more than either
// height can show, so a passing result is evidence the ladder ran, not
// that it was never needed.
func TestDegradation_FooterAndFocusedRowSurvive(t *testing.T) {
	palette := theme.Default()
	m := buildManySections(palette, 6, 4)

	assertFrame(t, "degraded-64x12", m, 64, 12)
	assertFrame(t, "degraded-40x8", m, 40, 8)

	for _, size := range []struct{ w, h int }{{64, 12}, {40, 8}} {
		lines := strings.Split(m.ViewAt(size.w, size.h), "\n")
		if len(lines) != size.h {
			t.Fatalf("ViewAt(%d, %d) produced %d rows, want exactly %d", size.w, size.h, len(lines), size.h)
		}
		last := ansi.Strip(lines[len(lines)-1])
		if !strings.Contains(last, stubCreateButton) {
			t.Fatalf("at %dx%d the last row does not carry the Create button: %q", size.w, size.h, last)
		}
		if !strings.Contains(ansi.Strip(strings.Join(lines, "\n")), "field-0 value") {
			t.Fatalf("at %dx%d the focused row is not visible:\n%s", size.w, size.h, strings.Join(lines, "\n"))
		}
	}
}

// --- the row stack -----------------------------------------------------

// buildRowForm returns a form over the named stub sections, each with a
// three-line panel unless a test replaces it.
func buildRowForm(palette theme.Palette, ids ...string) (Model, []*stubSection) {
	stubs := make([]*stubSection, 0, len(ids))
	sections := make([]Section, 0, len(ids))
	for _, id := range ids {
		s := newStub(id).withPanel(3)
		stubs = append(stubs, s)
		sections = append(sections, s)
	}
	m := New(Setup{Palette: palette, Sections: sections, Name: "new session"})
	m.Init()
	return m, stubs
}

func viewLines(m Model, w, h int) []string {
	return strings.Split(m.ViewAt(w, h), "\n")
}

func strippedLines(m Model, w, h int) []string {
	lines := viewLines(m, w, h)
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = ansi.Strip(l)
	}
	return out
}

// firstStackRow and footerRow are the two y coordinates the tests below
// need, DERIVED from the frame rather than counted by hand. Both stopped
// being constants when v3 spec §7 gave the frame its two margins: the
// header no longer sits on line 0 and the footer no longer sits on line
// h-1, at any height with room to spare.
//
// Deriving them is not a cosmetic tidy. Two of the callers
// (TestRowStack_RowsRenderIdenticallyAtEveryHeight and
// TestFieldRow_IsIdenticalAtEveryWindowHeight) are the mechanical
// enforcement of Section.Row's "takes no height by design" contract --
// they render the same rows at two very different heights and compare the
// BYTES. Re-pinning them to whatever offsets the new frame happens to
// produce would have been the easy fix and the wrong one; the offsets are
// exactly what differs between the two heights, so they have to come from
// the frame while the row content stays the thing under test.
//
// The order they encode is composeRows': PadTop, Header, Rule1, rows,
// Rule2, Region, Rule3, Footer, PadBottom.
func firstStackRow(f frame) int {
	y := f.PadTop
	if f.Header {
		y++
	}
	if f.Rule1 {
		y++
	}
	return y
}

func footerRow(f frame, h int) int {
	return h - 1 - f.PadBottom
}

// TestRowStack_FrameMatchesLayoutFrame pins composeRows against
// rowlayout.go: the render is exactly h lines, the three rules land where
// layoutFrame says, and no blank chrome row creeps in between the header
// and the stack.
//
// "No blank row" is now a claim about the MIDDLE of the frame only. v3
// spec §7.1 put a blank margin at each end, so the assertions below are
// anchored to firstStackRow/footerRow rather than to line 0 and line h-1,
// and the margins are separately asserted to be blank. What v2 spec §9
// forbade -- a reserved spacer a short window pays for out of the panel --
// is still forbidden and is pinned by
// TestLayoutFrame_PadsOnlyOnceTheRegionIsFull, not here.
func TestRowStack_FrameMatchesLayoutFrame(t *testing.T) {
	m, stubs := buildRowForm(theme.Default(), "a", "b", "c", "d")
	const w, h = 80, 24

	f := layoutFrame(h, len(stubs))
	lines := strippedLines(m, w, h)
	if len(lines) != h {
		t.Fatalf("ViewAt(%d, %d) produced %d lines, want %d", w, h, len(lines), h)
	}

	top := firstStackRow(f)
	if hdr := top - 2; !strings.Contains(lines[hdr], "new session") {
		t.Errorf("line %d is not the header: %q", hdr, lines[hdr])
	}
	if r1 := top - 1; !isRuleLine(lines[r1]) {
		t.Errorf("line %d is not rule 1: %q", r1, lines[r1])
	}
	for i, s := range stubs {
		if !strings.Contains(lines[top+i], s.label) || !strings.Contains(lines[top+i], s.value) {
			t.Errorf("stack line %d = %q, want the %q row", top+i, lines[top+i], s.id)
		}
	}
	if rule2 := top + f.Rows; !isRuleLine(lines[rule2]) {
		t.Errorf("line %d is not rule 2: %q", rule2, lines[rule2])
	}
	// v3 spec §7.4's rule 3 closes the card, directly above the footer.
	if rule3 := footerRow(f, h) - 1; !isRuleLine(lines[rule3]) {
		t.Errorf("line %d is not rule 3: %q", rule3, lines[rule3])
	}
	if ftr := footerRow(f, h); !strings.Contains(lines[ftr], stubCreateButton) {
		t.Errorf("line %d is not the footer: %q", ftr, lines[ftr])
	}
	// The margins are blank, and there is nothing below the bottom one.
	for i := 0; i < f.PadTop; i++ {
		if strings.TrimSpace(lines[i]) != "" {
			t.Errorf("top margin line %d is not blank: %q", i, lines[i])
		}
	}
	for i := footerRow(f, h) + 1; i < h; i++ {
		if strings.TrimSpace(lines[i]) != "" {
			t.Errorf("bottom margin line %d is not blank: %q", i, lines[i])
		}
	}
}

// isRuleLine reports whether an ANSI-stripped line is one of the form's
// two horizontal rules: nothing but the rule glyph, once padding is
// discounted.
func isRuleLine(s string) bool {
	s = strings.TrimSpace(s)
	return s != "" && strings.Trim(s, "─") == ""
}

// TestRowStack_RowsNeverMoveAcrossFocus is the test v1 never had, and
// the defect v2 exists to remove: at a fixed (w, h), everything above
// the panel -- header, rule, every stack row, the second rule -- must be
// byte-identical whatever holds focus. v1 refilled the focused section
// from a shared height budget, so moving focus reflowed the whole form;
// v2 sends every spare row to the panel instead (rowlayout.go's
// layoutFrame).
//
// The comparison strips ANSI and blanks each stack row's two-cell
// gutter, because those are exactly the two things v3 spec §5.4 lets
// focus change: two colors (the full-width ActiveRowBG fill and the
// value's bold) and one glyph (the accent bar). Blanking the gutter
// rather than exempting the row is what keeps the bar honest -- a bar
// that ever rendered wider than gutterWidth would shift the label and
// still fail here.
func TestRowStack_RowsNeverMoveAcrossFocus(t *testing.T) {
	palette := theme.Default()
	m, stubs := buildRowForm(palette, "a", "b", "c", "d")
	const w, h = 80, 24

	f := layoutFrame(h, len(stubs))
	firstRow := firstStackRow(f)   // under the margin, header and rule 1
	above := firstRow + f.Rows + 1 // ... through rule 2

	padLeft, _ := contentBox(w)
	blankGutter := func(lines []string) []string {
		out := append([]string(nil), lines...)
		for i := firstRow; i < firstRow+f.Rows; i++ {
			r := []rune(out[i])
			for c := padLeft; c < padLeft+gutterWidth && c < len(r); c++ {
				r[c] = ' '
			}
			out[i] = string(r)
		}
		return out
	}

	want := blankGutter(strippedLines(m, w, h)[:above])
	for step := 0; step < len(stubs)+1; step++ {
		next, _ := m.Update(keyTab)
		m = next.(Model)
		got := blankGutter(strippedLines(m, w, h)[:above])
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("line %d moved after %d Tab(s) (focus is now %q):\n before: %q\n  after: %q",
					i, step+1, m.FocusedID(), want[i], got[i])
			}
		}
	}
}

// TestRowStack_RowsRenderIdenticallyAtEveryHeight is the mechanical
// enforcement of Section.Row's "takes no height by design" contract.
// A doc comment saying a method must not consult the window height is a
// comment; rendering the same row at two very different heights and
// comparing the bytes is the contract.
func TestRowStack_RowsRenderIdenticallyAtEveryHeight(t *testing.T) {
	m, stubs := buildRowForm(theme.Default(), "a", "b", "c", "d")
	const w = 80

	// At h = 8 the frame affords no header and no rules (layoutFrame),
	// so the stack starts on line 0; at h = 60 it starts under the top
	// margin, the header and its rule. Both offsets are DERIVED -- the
	// margin's size is exactly the sort of thing this test must not be
	// pinned to, since the rows' own bytes are what is under test.
	short := layoutFrame(8, len(stubs))
	tall := layoutFrame(60, len(stubs))
	if short.Header || short.Rule1 || !tall.Header || !tall.Rule1 {
		t.Fatalf("this test needs h=8 to drop the chrome and h=60 to keep it; got %+v and %+v", short, tall)
	}
	if short.Rows != len(stubs) || tall.Rows != len(stubs) {
		t.Fatalf("both heights must show the whole stack; got %d and %d rows", short.Rows, tall.Rows)
	}
	shortTop, tallTop := firstStackRow(short), firstStackRow(tall)
	if shortTop == tallTop {
		t.Fatalf("the two heights must put the stack at DIFFERENT offsets for this to test anything; both start at %d", shortTop)
	}

	atShort := viewLines(m, w, 8)
	atTall := viewLines(m, w, 60)
	for i := range stubs {
		if atShort[shortTop+i] != atTall[tallTop+i] {
			t.Errorf("row %d (%q) rendered differently at h=8 and h=60:\n h=8:  %q\n h=60: %q",
				i, stubs[i].id, atShort[shortTop+i], atTall[tallTop+i])
		}
	}
}

// TestRowStack_FocusedRowAndFooterSurviveEveryHeight pins v2 spec §9's
// two promises at the bottom of the ladder: the footer (and therefore
// Create) is never dropped, and the row stack scrolls to keep the
// FOCUSED row visible rather than clipping it. Focus is parked on the
// last stack row, the first one a naive top-down clip would lose.
//
// "Never dropped" is no longer the same statement as "on the last line":
// v3 spec §7 puts a margin under the footer at any height with room to
// spare, so the footer's y is derived from the frame. What is asserted
// below the footer is that the margin is BLANK -- the promise this test
// really carries is that nothing outranks the footer, not that the frame
// ends there.
func TestRowStack_FocusedRowAndFooterSurviveEveryHeight(t *testing.T) {
	palette := theme.Default()
	m, stubs := buildRowForm(palette, "a", "b", "c", "d", "e", "f", "g", "h")
	focused := stubs[len(stubs)-1]
	if cmd := m.FocusByID(focused.id); cmd != nil {
		cmd()
	}

	const w = 80
	for h := 40; h >= 1; h-- {
		lines := strippedLines(m, w, h)
		if len(lines) != h {
			t.Fatalf("ViewAt(%d, %d) produced %d lines, want %d", w, h, len(lines), h)
		}
		ftr := footerRow(layoutFrame(h, len(stubs)), h)
		if !strings.Contains(lines[ftr], stubCreateButton) {
			t.Fatalf("at h=%d line %d does not carry the Create button: %q", h, ftr, lines[ftr])
		}
		for i := ftr + 1; i < h; i++ {
			if strings.TrimSpace(lines[i]) != "" {
				t.Fatalf("at h=%d line %d is below the footer and not blank margin: %q", h, i, lines[i])
			}
		}
		if h == 1 {
			continue // the footer is the only line there is
		}
		found := false
		for _, l := range lines {
			if strings.Contains(l, focused.value) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("at h=%d the focused row (%q) is not visible:\n%s", h, focused.id, strings.Join(lines, "\n"))
		}
	}
}

// TestRowStack_SmallPanelDoesNotMoveTheFooter pins the asymmetry
// layoutFrame's step 7 buys: a field with one line to show is handed one
// line and the FORM blank-fills the rest of the region. If the region
// shrank to fit instead, the rule and the footer would jump every time
// focus landed on a quiet field.
func TestRowStack_SmallPanelDoesNotMoveTheFooter(t *testing.T) {
	palette := theme.Default()
	big := newStub("big").withPanel(12)
	small := newStub("small").withPanel(1)
	none := newStub("none") // PanelRows() == 0
	m := New(Setup{Palette: palette, Sections: []Section{big, small, none}, Name: "new session"})
	m.Init()

	const w, h = 80, 24
	f := layoutFrame(h, 3)
	rule2 := firstStackRow(f) + f.Rows
	ftr := footerRow(f, h)

	for _, s := range []*stubSection{big, small, none} {
		if cmd := m.FocusByID(s.id); cmd != nil {
			cmd()
		}
		lines := strippedLines(m, w, h)
		if !isRuleLine(lines[rule2]) {
			t.Fatalf("with %q focused, line %d is not rule 2: %q", s.id, rule2, lines[rule2])
		}
		if !strings.Contains(lines[ftr], stubCreateButton) {
			t.Fatalf("with %q focused, line %d is not the footer: %q", s.id, ftr, lines[ftr])
		}
		// The region is blank-filled below whatever the field had to
		// show, never collapsed. It ends at rule 3, one line above the
		// footer (v3 spec §7.4).
		for i := rule2 + 1 + s.PanelRows(); i < ftr-1; i++ {
			if strings.TrimSpace(lines[i]) != "" {
				t.Fatalf("with %q focused (%d panel rows), region line %d should be blank fill: %q",
					s.id, s.PanelRows(), i, lines[i])
			}
		}
		if !isRuleLine(lines[ftr-1]) {
			t.Fatalf("with %q focused, line %d is not rule 3 closing the card: %q", s.id, ftr-1, lines[ftr-1])
		}
		if s.PanelRows() > 0 && !strings.Contains(lines[rule2+1], s.id+" panel 0") {
			t.Fatalf("with %q focused, the panel's first line is %q", s.id, lines[rule2+1])
		}
	}
}

// TestRowStack_FocusCarriesThreeSignals pins v3 spec §5.4, and is v2's
// own TestRowStack_FocusIsAFullWidthFill grown rather than replaced: the
// full-width ActiveRowBG fill is still required, it is simply no longer
// the only thing marking the focused row. All three signals -- the fill,
// the accent bar in the gutter, and bold over the value -- are asserted
// present on the focused row and absent from every other one, because the
// defect v3 exists to fix was one signal that turned out to be
// imperceptible, and a suite that checks any one of the three in
// isolation could watch the other two rot.
//
// The fill half is really a test that composeRows routes the focused row
// through paintLine with the right color (paintLine is what makes a
// background survive the styled spans inside a row), and the bold half is
// the same statement about boldSpan.
func TestRowStack_FocusCarriesThreeSignals(t *testing.T) {
	palette := theme.Default()
	m, stubs := buildRowForm(palette, "a", "b", "c")
	const w, h = 80, 24
	padLeft, inner := contentBox(w)
	labelW, _ := labelCol(inner)
	top := firstStackRow(layoutFrame(h, len(stubs)))

	fill := ansi.Style{}.BackgroundColor(palette.ActiveRowBG).String()
	panelBG := ansi.Style{}.BackgroundColor(palette.PanelBG).String()
	if fill == panelBG {
		t.Fatalf("this test needs ActiveRowBG and PanelBG to differ in the default palette")
	}
	bold := ansi.Style{}.Bold().String()
	accent := ansi.Style{}.ForegroundColor(palette.Accent).String()

	for want, s := range stubs {
		if cmd := m.FocusByID(s.id); cmd != nil {
			cmd()
		}
		lines := viewLines(m, w, h)
		for i := range stubs {
			row, focused := lines[top+i], i == want

			if got := strings.Contains(row, fill); got != focused {
				t.Errorf("with %q focused, row %d carries the ActiveRowBG fill = %v, want %v", s.id, i, got, focused)
			}
			// The bar sits in the row's own gutter, which starts where
			// the content box does -- derived rather than assumed, so
			// this still holds when the box's left padding moves.
			gutter := []rune(ansi.Strip(row))[padLeft : padLeft+gutterWidth]
			if got := string(gutter) == focusBarGlyph+" "; got != focused {
				t.Errorf("with %q focused, row %d's gutter is %q, want the accent bar = %v", s.id, i, string(gutter), focused)
			}
			if got := strings.Contains(row, accent); got != focused {
				t.Errorf("with %q focused, row %d carries the accent foreground = %v, want %v", s.id, i, got, focused)
			}
			// Bold, and bold on the VALUE rather than the whole row:
			// the label column is scenery and stays dim.
			if got := strings.Contains(row, bold); got != focused {
				t.Errorf("with %q focused, row %d carries bold = %v, want %v", s.id, i, got, focused)
			}
			if valueAt := padLeft + gutterWidth + labelW; focused {
				at := ansi.StringWidth(ansi.Strip(row[:strings.Index(row, bold)]))
				if at != valueAt {
					t.Errorf("with %q focused, bold starts at column %d, want the value column at %d", s.id, at, valueAt)
				}
			}
		}
		// Full width, not just the content box.
		if got := ansi.StringWidth(lines[top+want]); got != w {
			t.Errorf("the focused row is %d cells wide, want the full %d", got, w)
		}
	}
}

// TestRowStack_HeaderCarriesNameAndContext pins v2 spec §4's header --
// and, with it, that SetContext takes a POINTER receiver. Every other
// Model mutator gets away with a value receiver because it writes
// through *focusRing; a plain string field written through a value
// receiver compiles just as happily and is silently dropped, so the only
// way to catch it is to set the context and then look for it on screen.
func TestRowStack_HeaderCarriesNameAndContext(t *testing.T) {
	m, _ := buildRowForm(theme.Default(), "a", "b")
	m.SetContext("herdr-draft · main")

	// Two rows above it (v3 spec §7): the top margin, then the header
	// itself -- so the header's y is firstStackRow minus rule 1 and
	// itself, not 0.
	header := strippedLines(m, 80, 24)[firstStackRow(layoutFrame(24, 2))-2]
	if !strings.Contains(header, "new session") {
		t.Errorf("header %q does not carry Setup.Name", header)
	}
	if !strings.Contains(header, "herdr-draft · main") {
		t.Errorf("header %q does not carry SetContext's text (a value receiver would drop it)", header)
	}
	if trimmed := strings.TrimRight(header, " "); !strings.HasSuffix(trimmed, "herdr-draft · main") {
		t.Errorf("header %q does not right-align the context", header)
	}
	if idx := strings.Index(header, "new session"); idx > strings.Index(header, "herdr-draft") {
		t.Errorf("header %q puts the name to the right of the context", header)
	}
}

// TestModel_InitialFocusID pins v2 spec §8's "focus opens on title, not
// on the first enabled section", plus both fallbacks.
func TestModel_InitialFocusID(t *testing.T) {
	palette := theme.Default()
	build := func(initial string) Model {
		m := New(Setup{Palette: palette, Sections: []Section{
			newStub("a"), newStub("b"), newStub("c"),
		}, InitialFocusID: initial})
		m.Init()
		return m
	}

	if got := build("c").FocusedID(); got != "c" {
		t.Errorf("InitialFocusID \"c\": FocusedID() = %q, want %q", got, "c")
	}
	if got := build("").FocusedID(); got != "a" {
		t.Errorf("InitialFocusID \"\": FocusedID() = %q, want the first enabled section %q", got, "a")
	}
	if got := build("no-such-id").FocusedID(); got != "a" {
		t.Errorf("InitialFocusID \"no-such-id\": FocusedID() = %q, want the first enabled section %q", got, "a")
	}

	// Unlike Tab navigation, and like FocusByID, a named section is
	// reached even when it is disabled.
	disabled := newStub("b")
	disabled.enabled = false
	m := New(Setup{Palette: palette, Sections: []Section{newStub("a"), disabled}, InitialFocusID: "b"})
	m.Init()
	if got := m.FocusedID(); got != "b" {
		t.Errorf("InitialFocusID on a disabled section: FocusedID() = %q, want %q", got, "b")
	}
}

// TestRowStack_FooterIsContextual pins v2 spec §3 rule 4's footer: the
// focused field's own rungs first, then the constant tail. A section
// implementing footerHinter speaks for itself; anything else falls back
// to footer.go's per-zone table, keyed off the same zoneFor the key
// grammar uses.
func TestRowStack_FooterIsContextual(t *testing.T) {
	palette := theme.Default()
	hinting := &hintingStub{rungs: []string{"⇥ do the thing"}}
	hinting.stubSection = *newStub("prompt")
	plain := newStub("placement").withPanel(2)

	m := New(Setup{Palette: palette, Sections: []Section{hinting, plain}, Name: "new session"})
	m.Init()

	const w, h = 120, 24
	ftr := footerRow(layoutFrame(h, 2), h)
	footer := func() string { return strippedLines(m, w, h)[ftr] }

	if cmd := m.FocusByID("prompt"); cmd != nil {
		cmd()
	}
	if got := footer(); !strings.Contains(got, "⇥ do the thing") {
		t.Errorf("footer with a footerHinter focused = %q, want it to carry the section's own rung", got)
	}
	if got := footer(); !strings.Contains(got, "⌃R clear") {
		t.Errorf("footer = %q, want the constant tail appended", got)
	}
	if got := footer(); !strings.Contains(got, "esc cancel") {
		t.Errorf("footer = %q, want v2 spec §4's cancel button beside Create", got)
	}

	if cmd := m.FocusByID("placement"); cmd != nil {
		cmd()
	}
	if got := footer(); !strings.Contains(got, "←→ choose") {
		t.Errorf("footer with the placement zone focused = %q, want the zone table's rung", got)
	}

	// The Create button is never traded away for hint text, whatever
	// the width.
	for _, width := range []int{120, 80, 64, 40, 24, 12} {
		line := ansi.Strip(strings.Split(m.ViewAt(width, h), "\n")[ftr])
		if !strings.Contains(line, stubCreateButton) {
			t.Errorf("at w=%d the footer lost the Create button: %q", width, line)
		}
	}
}

// TestRenderFooter_ExactFitKeepsCancel pins the boundary v3 spec §7.5
// names: renderFooter's cancel test is `<=`, so a pair of buttons that
// fits the line EXACTLY is drawn, and only one column less drops cancel.
// v2 tested `<` and lost the button on the width where it fitted, which
// contradicted its own documented priority (key ladder first, then
// cancel, create last).
//
// It is a direct call rather than a width in one of the loops above
// because the branch is not reachable through a real frame at any width
// a user can produce: v3 spec §6.2's box is edge-to-edge, so boxWidth is
// w-2, and the exact fit lands on a 26- or 27-column terminal.
// Unreachable through the front door is exactly the condition under
// which a branch quietly stops being covered.
//
// BOTH button faces, because #281 gave the primary two of them and they
// are different widths: `⌃S create` is one cell wider than `↵ create`
// (createButtonFace), so each face has its own exact fit and pinning one
// says nothing about the other. `exact` is measured from the face rather
// than written down, so the boundary follows the button instead of
// needing an edit whenever it moves.
func TestRenderFooter_ExactFitKeepsCancel(t *testing.T) {
	palette := theme.Default()
	for _, zone := range []FocusZone{
		{Kind: ZoneCreate},    // ↵ create, the narrower face
		{Kind: ZonePlacement}, /* ⌃S create, the wider one */
	} {
		exact := lipgloss.Width(createButton(palette, zone)) + footerButtonGap + lipgloss.Width(cancelButton(palette))
		face, _ := createButtonFace(palette, zone)

		for _, c := range []struct {
			width      int
			wantCancel bool
		}{
			{exact + 1, true},
			{exact, true},
			{exact - 1, false},
		} {
			line := ansi.Strip(widgets.Zones.Scan(renderFooter(c.width, zone, nil, FooterStatus{}, palette)))
			if got := strings.Contains(line, "esc cancel"); got != c.wantCancel {
				t.Errorf("renderFooter(%d, %v) carries cancel = %v, want %v: %q", c.width, zone.Kind, got, c.wantCancel, line)
			}
			if !strings.Contains(line, strings.TrimSpace(face)) {
				t.Errorf("renderFooter(%d, %v) lost the Create button: %q", c.width, zone.Kind, line)
			}
		}
	}
}

// TestFooter_HintIsDrawnInDimText is #319. The key ladder was the one text
// on the form with no foreground: renderFooter handed it on bare, and the
// line's paint sets a background and nothing else, so it came out in the
// host terminal's default foreground. A stripped frame cannot show that,
// and the setup every golden frame implies -- a dark theme in a dark
// terminal -- happens to be legible; a light theme in a dark terminal drew
// it as low as 1.04:1.
//
// It pins the tier and not merely "some colour": DimText is the one with a
// floor on PanelBG (#299), and the one the submit view's footer draws its
// step counter in. Every cell of the hint rather than its first, because a
// span that loses its colour after an inner reset is the hazard
// widgets.PaintLine exists for. The line goes through the same paint
// composeRows gives it, one palette of each polarity (the defect was a
// polarity mismatch), and every zone, since each draws its own ladder.
func TestFooter_HintIsDrawnInDimText(t *testing.T) {
	for _, name := range []string{"catppuccin", "solarized-light"} {
		palette, ok := theme.Builtin(name)
		if !ok {
			t.Fatalf("theme.Builtin(%q) is not a known builtin", name)
		}
		dim := rgbKey(palette.DimText)
		for _, zone := range everyFocusableZone() {
			for _, width := range []int{150, 101, 57} {
				line := widgets.Zones.Scan(paintLine(renderFooter(width, zone, footerRungs(zone, false), FooterStatus{}, palette), width, palette.PanelBG))
				// The ladder ends where the gap before the buttons begins:
				// no rung carries two spaces in a row.
				hint, _, found := strings.Cut(ansi.Strip(line), strings.Repeat(" ", footerButtonGap))
				if !found || strings.TrimSpace(hint) == "" {
					t.Fatalf("%s, zone %+v, w=%d: no key ladder on the line to measure: %q", name, zone, width, ansi.Strip(line))
				}
				fg := foregroundPerCell(line)
				cell := 0
				for _, r := range hint {
					if r != ' ' && fg[cell] != dim {
						t.Errorf("%s, zone %+v, w=%d: %q in the hint %q is drawn in %q, want DimText %s (\"\" is the terminal's own foreground, #319)",
							name, zone, width, r, hint, fg[cell], dim)
						break
					}
					cell += ansi.StringWidth(string(r))
				}
			}
		}
	}
}

// TestFooterRungs_PerZone pins footer.go's own per-zone table against the
// zones the key grammar actually defines (v2 spec §3 rule 4, and the plan's
// rung table): every zone a real field maps onto teaches something, and
// the ONE zone whose hint depends on state rather than kind -- Title --
// says what Enter will really do.
//
// The Title pair is the reason this test exists at all: v1's footer said
// "↵ advance" from every zone, including a filled Title where Enter
// submits the form. FocusZone.TitleEmpty was already computed for the
// grammar; the footer simply never read it.
//
// The map is every zone a real section can reach EXCEPT ZoneTitle, which
// is asserted below the loop in both its states. ZoneOptions was missing
// from it for no recorded reason until #289 -- so the zone's rung, and
// the ↵/⌃S ownership rule the loop enforces since #281, were asserted
// for nine zones out of ten. Nothing else here distinguishes it; it is
// in the map because a table that answers for every member of a closed
// set is cheaper to trust than one that answers for most of them, which
// is the same reason zoneRungs itself still carries ZoneBranch and
// ZoneBase.
func TestFooterRungs_PerZone(t *testing.T) {
	want := map[ZoneKind]string{
		ZoneIssue:     "type to filter",
		ZoneDir:       "⇥ complete",
		ZonePrompt:    "⌃J newline · ⌃X keep or reap",
		ZoneWorktree:  "↑↓ part",
		ZonePlacement: "←→ choose",
		ZoneAgent:     "←→ favorites",
		ZoneOptions:   "↑↓ option",
		ZoneAccount:   "↑↓ browse",
		ZoneCreate:    "⇧⇥ back",
	}
	for kind, substr := range want {
		rungs := footerRungs(FocusZone{Kind: kind}, false)
		if len(rungs) == 0 {
			t.Errorf("zone %v has no footer rungs at all", kind)
			continue
		}
		if !strings.Contains(rungs[0], substr) {
			t.Errorf("zone %v's widest rung = %q, want it to teach %q", kind, rungs[0], substr)
		}
		if !strings.Contains(rungs[0], "⌃R clear") {
			t.Errorf("zone %v's widest rung = %q, want the constant tail appended", kind, rungs[0])
		}
		// The footer's own buttons say esc and ONE create key, and no
		// rung may say the same thing again: at 64 columns the
		// pre-polish ladder plus the button spelled "create" three times
		// on one line.
		//
		// ↵ is now a RULE rather than a waiver (#281). It used to be a
		// flat ban with ZoneAccount hand-waved through, because v3 spec
		// §10.3 made pinning a deliberate commit on ↵ and a gesture
		// nobody can discover is no better than the defect it replaced --
		// and the cost, recorded in this very comment, was that ↵ then
		// appeared twice on that line meaning two different things. The
		// button no longer claims ↵ in a zone that has taken it
		// (form.go's createKey), so the question is not "which zone is
		// excused" but "does the button still own ↵ here": a rung may
		// name it exactly when enterSubmits is false. The list grew a
		// second member for the same reason -- a rung must not restate
		// ⌃S where the button is wearing it.
		dups := []string{"esc cancel", "Esc"}
		if enterSubmits(FocusZone{Kind: kind}) {
			dups = append(dups, "↵")
		} else {
			dups = append(dups, "⌃S")
		}
		for _, dup := range dups {
			if strings.Contains(rungs[0], dup) {
				t.Errorf("zone %v's widest rung = %q, want it NOT to repeat the button's %q", kind, rungs[0], dup)
			}
		}
	}

	// The Title zone is the one exception, and only while EMPTY: Enter
	// does not create there, so the rung has to correct the button.
	filled := footerRungs(FocusZone{Kind: ZoneTitle, TitleEmpty: false}, false)[0]
	if !strings.Contains(filled, "⌃S create now") {
		t.Errorf("a non-empty title's rung = %q, want v2 spec §4's own mockup text", filled)
	}
	if strings.Contains(filled, "↵") {
		t.Errorf("a non-empty title's rung = %q, want ↵ left to the button that carries it", filled)
	}
	empty := footerRungs(FocusZone{Kind: ZoneTitle, TitleEmpty: true}, false)[0]
	if strings.Contains(empty, "create now") || !strings.Contains(empty, "name it to create") {
		t.Errorf("an empty title's rung = %q, want it to say there is nothing to create yet", empty)
	}

	// ⌃R's two states reach every zone through the same tail.
	if armed := footerRungs(FocusZone{Kind: ZoneAgent}, true)[0]; !strings.Contains(armed, "⌃R again") {
		t.Errorf("armed rung = %q, want the ⌃R⌃R gesture's second state", armed)
	}
}

// TestFooterRungs_AZoneHintNeverLosesToTheConstantTail pins the ordering
// property crossRungs and fitFooter exist for: whatever the width, the
// footer keeps teaching the FOCUSED FIELD and gives up the constants
// instead (v2 spec §3 rule 4). Both halves of that have been wrong at
// some point -- a bare constant tail out-measuring a crossing, and then
// a narrower crossing out-measuring a wider lead standing alone -- which
// is why the assertion runs down a ladder of widths rather than at one.
//
// It runs every zone, which is the whole point of a property (#289 item
// 2): until then it ran ZoneTitle with a filled title and nothing else,
// so it was the test that should have caught #281's ladder movement and
// did not -- the movement was found by measuring by hand instead.
//
// The property is POSITIVE, and stating it the obvious way makes the
// test fail on correct behaviour. "A lead always wins" is false: below
// the narrowest lead a zone owns, NOTHING of that zone fits, and falling
// to the constant tail is the right answer rather than an inversion.
// Written naively -- the first branch at every width -- this test reports
// EVERY zone's own floor as a defect: measured, 10 of the 11 entries
// everyFocusableZone returns, all but ZoneAccount, whose "↵ pin" is a
// cell narrower than the floor itself and so never reaches it. The band
// is widest where the zone's narrowest lead is longest, which is the
// title in both states (10 widths), and #281's six floor losses are not
// the whole of it or even most of it. So the rule is "WHEN a lead fits, a
// lead wins", and the second branch is what says the floor is a floor: no
// rung of the zone's own fits in that many cells, so the line is the
// narrowest constant and carries nothing else.
//
// One thing it cannot catch, by construction: `floor` is read from
// tailRungs, so a tailRungs that LOSES its floor moves this test's
// expectation with it and passes. The six narrow frames and
// TestFooter_TheFloorIsACliffAtTheMeasuredWidth are what hold that,
// because a fixture is bytes and cannot follow.
//
// The two branches meet at each zone's narrowest lead, computed from
// zoneRungs rather than written down, so a reworded rung moves the
// boundary with it and no literal here goes stale.
func TestFooterRungs_AZoneHintNeverLosesToTheConstantTail(t *testing.T) {
	floor := tailRungs(false)[len(tailRungs(false))-1]
	for _, zone := range everyFocusableZone() {
		rungs := footerRungs(zone, false)
		narrowestLead := narrowestRung(zoneRungs(zone))
		for width := 60; width >= lipgloss.Width(floor); width-- {
			got := fitFooter(rungs, width)
			switch {
			case width >= lipgloss.Width(narrowestLead):
				if !teachesTheZone(zone, got) {
					t.Errorf("zone %+v at width %d = %q, want it to still teach the focused field -- %q fits",
						zone, width, got, narrowestLead)
				}
			case got != floor:
				t.Errorf("zone %+v at width %d = %q, want the constant tail's floor %q -- no rung of its own fits in %d cells",
					zone, width, got, floor, width)
			}
		}
	}

	rungs := footerRungs(FocusZone{Kind: ZoneTitle, TitleEmpty: false}, false)

	// The tail is what goes first, and it goes before the lead is
	// abbreviated: 37 cells is the space a 64-column popup leaves beside
	// the two buttons, and it holds v2 spec §4's own title rung (32) but
	// not that rung plus any tail.
	if got := fitFooter(rungs, 37); got != "⌃S create now · ⇥ for the prompt" {
		t.Errorf("at the 64-column popup's 37 cells the footer = %q, want the whole zone rung and no tail", got)
	}
}

// TestRowStack_ClickOnAFieldRowFocusesIt pins the renamed per-row zone
// (field:<id>, see form.go's zone-scheme doc comment): a click anywhere
// on a stack row focuses that field AND is forwarded to it, exactly as
// v1's section:<id> click did.
func TestRowStack_ClickOnAFieldRowFocusesIt(t *testing.T) {
	m, stubs := buildRowForm(theme.Default(), "click-a", "click-b")
	target := stubs[1]

	_ = m.ViewAt(80, 24)
	syncZones()

	zi := widgets.Zones.Get(zoneFieldPrefix + target.id)
	if zi.IsZero() {
		t.Fatalf("zone %q never resolved after ViewAt(80, 24)'s own Scan", zoneFieldPrefix+target.id)
	}

	before := target.updateCalls
	next, _ := m.Update(clickAt(zi.StartX, zi.StartY))
	m = next.(Model)

	if got := m.FocusedID(); got != target.id {
		t.Errorf("FocusedID() after clicking %q's row = %q, want %q", target.id, got, target.id)
	}
	if target.updateCalls == before {
		t.Errorf("the raw click was not forwarded to the clicked section")
	}
}

// TestRowStack_ClickInThePanelDoesNotMoveFocus pins the one genuinely
// new click branch: the panel belongs to the focused field by
// construction, so a click inside it is forwarded to that field WITHOUT
// re-running the focus fan-out. Re-focusing mid-click is what would stop
// the chip and picker-row zones nested inside a panel from resolving.
func TestRowStack_ClickInThePanelDoesNotMoveFocus(t *testing.T) {
	m, stubs := buildRowForm(theme.Default(), "panel-a", "panel-b")
	focused := stubs[0]

	_ = m.ViewAt(80, 24)
	syncZones()

	zi := widgets.Zones.Get(zonePanel)
	if zi.IsZero() {
		t.Fatalf("zone %q never resolved after ViewAt(80, 24)'s own Scan", zonePanel)
	}

	before := focused.updateCalls
	blurs := focused.blurCalls
	next, _ := m.Update(clickAt(zi.StartX, zi.StartY))
	m = next.(Model)

	if got := m.FocusedID(); got != focused.id {
		t.Errorf("FocusedID() after a click in the panel = %q, want it unchanged at %q", got, focused.id)
	}
	if focused.blurCalls != blurs {
		t.Errorf("the focused section was Blur()ed by a click in its own panel (%d -> %d)", blurs, focused.blurCalls)
	}
	if focused.updateCalls == before {
		t.Errorf("the raw click was not forwarded to the focused section")
	}
}

// TestHandleKey_CtrlXTogglesTheReapWithoutTyping is the toggler capability's
// dispatch (reap spec §5.2): ⌃X flips the chips, and never reaches the
// textarea as input.
func TestHandleKey_CtrlXTogglesTheReapWithoutTyping(t *testing.T) {
	f := NewPromptField(theme.Default())
	f.SetValue("fix it", false)
	m := fieldFrame(theme.Default(), f)

	next, _ := m.Update(key('x', tea.ModCtrl))
	m = next.(Model)
	if !f.MarkReady() {
		t.Fatal("MarkReady() = false after ⌃X, want reap")
	}
	if got := f.Value(); got != "fix it" {
		t.Errorf("Value() = %q after ⌃X, want the text untouched", got)
	}

	next, _ = m.Update(key('x', tea.ModCtrl))
	_ = next.(Model)
	if f.MarkReady() {
		t.Error("MarkReady() = true after a second ⌃X, want keep again")
	}
}

// stubCreateButton is the primary footer button's face on any frame
// driven by STUB sections, which is most of the layout tests in this
// file and in sizes_test.go.
//
// Since #281 the button names the key that creates from the zone in
// view, so there is no one literal to look for. zoneFor maps an ID
// outside zoneKindByID -- every stub's -- onto ZonePlacement (form.go),
// where ↵ advances rather than creating, so these frames all wear the
// ⌃S face. A test that starts driving a REAL section has to ask
// createKey for the face instead of reaching for this.
const stubCreateButton = "⌃S create"

// everyFocusableZone is every FocusZone a real section can put the form
// in: zoneKindByID's values (the closed set form.go documents), with
// ZoneTitle expanded into the two states its own zone carries.
//
// ZoneBranch and ZoneBase are deliberately absent. They survive in
// keys.go's vocabulary with no section mapped onto them (the v2 worktree
// collapse), so zoneFor can never yield one and no footer line can be
// rendered for one -- iterating them would be testing a screen that
// cannot exist.
func everyFocusableZone() []FocusZone {
	seen := map[ZoneKind]bool{}
	zones := []FocusZone{
		{Kind: ZoneTitle, TitleEmpty: true},
		{Kind: ZoneTitle, TitleEmpty: false},
	}
	seen[ZoneTitle] = true
	for _, kind := range zoneKindByID {
		if seen[kind] {
			continue
		}
		seen[kind] = true
		zones = append(zones, FocusZone{Kind: kind})
	}
	sort.Slice(zones, func(i, j int) bool {
		if zones[i].Kind != zones[j].Kind {
			return zones[i].Kind < zones[j].Kind
		}
		return zones[i].TitleEmpty && !zones[j].TitleEmpty
	})
	return zones
}

// buttonFaceOf returns the primary button's rendered text from a footer
// line -- "↵ create", "⌃S create" or, where no key creates, "create".
//
// It reads from the RIGHT rather than searching for "create", because
// two of the rungs contain that word too ("name it to create",
// "⌃S create now") and the glyph-less face has nothing but spaces in
// front of it to tell them apart. The buttons are flush right
// (spreadLine), so peeling cancel off the end and trimming the gap lands
// exactly on the create button -- which also makes this assert the
// button is where it belongs, not merely somewhere on the line.
func buttonFaceOf(t *testing.T, line string) string {
	t.Helper()
	tail := strings.TrimRight(line, " ")
	tail = strings.TrimRight(strings.TrimSuffix(tail, "esc cancel"), " ")
	if !strings.HasSuffix(tail, "create") {
		t.Fatalf("the footer does not end with the create button: %q", line)
	}
	rest := strings.TrimRight(strings.TrimSuffix(tail, "create"), " ")
	for _, glyph := range []string{"↵", "⌃S"} {
		if strings.HasSuffix(rest, glyph) {
			return glyph + " create"
		}
	}
	return "create"
}

// TestFooterButton_NamesAKeyThatActuallyCreates is #281's fix stated
// against the GRAMMAR rather than against a string: whatever key glyph
// the primary button wears in a zone, MapKey must turn that key into
// ActionSubmit from that same zone.
//
// This is the assertion worth having, and "the line never shows ↵ twice"
// (below) is not a substitute for it. That one holds by construction the
// moment enterSubmits stops claiming ZoneAccount and ZoneWorktree, and
// would go on holding if enterSubmits were wrong about ZonePrompt,
// ZoneCreate or ZoneTitle in either direction -- none of those zones'
// rungs mention ↵ at all, so there is nothing for a second ↵ to collide
// with. Reading the glyph back off the rendered button and asking the
// grammar about it is what fails loudly when the two drift.
func TestFooterButton_NamesAKeyThatActuallyCreates(t *testing.T) {
	palette := theme.Default()
	keys := map[string]tea.KeyPressMsg{"↵": keyEnter, "⌃S": keyCtrlS}

	for _, zone := range everyFocusableZone() {
		line := ansi.Strip(widgets.Zones.Scan(renderFooter(120, zone, footerRungs(zone, false), FooterStatus{}, palette)))
		face := buttonFaceOf(t, line)

		// An EMPTY title is the one row where no key creates, so the
		// button names none. ↵ advances there, and ⌃S reaches a
		// submit that is refused -- which is a fact about
		// internal/app's checkSubmitValidation, not about this
		// package's grammar, so MapKey cannot be asked about it and
		// this case is named rather than derived. The app side pins
		// the refusal itself:
		// TestSubmit_CtrlSFromAnEmptyTitleCreatesNothing.
		if zone.Kind == ZoneTitle && zone.TitleEmpty {
			if face != "create" {
				t.Errorf("an empty title's button = %q, want no key glyph at all: %q", face, line)
			}
			continue
		}

		glyph := strings.TrimSuffix(face, " create")
		msg, known := keys[glyph]
		if !known {
			t.Errorf("zone %+v: the button wears %q, which is not a key this form maps: %q", zone, glyph, line)
			continue
		}
		if got, _ := MapKey(msg, zone, false); got != ActionSubmit {
			t.Errorf("zone %+v: the button says %q creates, but MapKey(%s) = %v: %q", zone, glyph, glyph, got, line)
		}

		// And the glyph is ↵ exactly where ↵ creates, which is the
		// half the check above cannot make. ⌃S submits from every zone
		// (MapKey's ctrl+s case sits above every zone test), so a button
		// that said `⌃S create` on all ten rows would satisfy it while
		// being strictly worse than what shipped: the prompt is a
		// TEXTAREA whose bare ↵ submits, and the button is the only
		// thing on screen that warns about it.
		enter, _ := MapKey(keyEnter, zone, false)
		if wantEnter := enter == ActionSubmit; wantEnter != (glyph == "↵") {
			t.Errorf("zone %+v: the button wears %q, but ↵ creating here = %v: %q", zone, glyph, wantEnter, line)
		}
	}
}

// TestFooter_NeverAdvertisesEnterTwice is #281 itself, as an invariant:
// the footer's two halves are read at once, so the key glyph the BUTTON
// is wearing may appear on the line once or not at all -- never twice
// meaning two different things.
//
// Before the fix the base part rendered `↵ use HEAD … ↵ create` and the
// account row `↵ pin … ↵ create` (v3 spec §10.3, #269), and the rule in
// footer.go's zoneRungs named one exception where three situations
// needed it.
//
// It counts whichever glyph createKey chose rather than ↵ specifically,
// because the fix made ⌃S a button glyph too and therefore made
// "⌃S said twice meaning two things" newly possible -- a ⌃S rung on a
// footerHinter override would collide exactly as `↵ pin` did, and
// TestFooterRungs_PerZone cannot see it (that one reads rungs[0] from
// the zone TABLE, so no override reaches it). Counting the button's own
// glyph closes both, and keeps closing whatever a third face would open.
//
// The WorktreeField goes through its real parts and base-list states
// rather than the zone table, because that is where its ↵ rungs actually
// come from (field_worktree.go's FooterRungs, not zoneRungs).
func TestFooter_NeverAdvertisesEnterTwice(t *testing.T) {
	palette := theme.Default()
	count := func(t *testing.T, zone FocusZone, rungs []string, width int, what string) {
		t.Helper()
		line := ansi.Strip(widgets.Zones.Scan(renderFooter(width, zone, rungs, FooterStatus{}, palette)))
		glyph := createKey(zone)
		if glyph == "" {
			// An empty title's button names no key, so there is no
			// glyph for a rung to collide with. Counting "" would
			// match at every position in the line.
			return
		}
		if n := strings.Count(line, glyph); n > 1 {
			t.Errorf("%s at w=%d says %s %d times: %q", what, width, glyph, n, line)
		}
	}

	for _, width := range []int{150, 101, 77, 57} {
		for _, zone := range everyFocusableZone() {
			count(t, zone, footerRungs(zone, false), width, fmt.Sprintf("zone %+v", zone))
			count(t, zone, footerRungs(zone, true), width, fmt.Sprintf("zone %+v armed", zone))
		}

		zone := FocusZone{Kind: ZoneWorktree}
		for _, c := range worktreeFooterStates(t) {
			count(t, zone, crossRungs(c.rungs, tailRungs(false)), width, "the worktree row, "+c.what)
		}
	}
}

// worktreeFooterStates drives a real WorktreeField through every state
// whose FooterRungs differ, so the invariant above covers the field that
// owns the collision #269 added -- three of these say ↵ and the rest
// deliberately do not.
//
// Two pieces of setup are load-bearing and both were missing first time
// round, with the test still green and exercising nothing. SetOn(true):
// with the worktree off, FooterRungs short-circuits to "←→ turn it on"
// and every state below collapses onto that one rung. Real refs: with an
// empty list the base cursor cannot leave the HEAD row, so every
// off-the-top branch is unreachable.
//
// Note how the cursor gets off the top, because there are two ways and
// only one of them reaches the "↵ keep this base" rung. An ARROW sets
// basePicked on its way past (moveBaseCursor), so an arrowed row is
// already decided and ↵ has nothing left to commit. SetBase is the app
// putting a remembered ref under the cursor without the user having
// touched it (#262's second path) -- which is exactly the state #269's
// key exists for.
func worktreeFooterStates(t *testing.T) []struct {
	what  string
	rungs []string
} {
	t.Helper()
	var out []struct {
		what  string
		rungs []string
	}
	add := func(what string, w *WorktreeField) {
		out = append(out, struct {
			what  string
			rungs []string
		}{what, w.FooterRungs()})
	}

	base := func(part worktreePart) *WorktreeField {
		w := NewWorktreeField(theme.Default())
		w.SetGitTarget(true)
		w.SetOn(true)
		w.SetBaseItems(2, []string{"main", "origin/main"})
		w.Focus()
		w.setPart(part)
		return w
	}
	// The app applied a remembered base the list names: off the top, and
	// nobody has decided anything yet.
	remembered := func() *WorktreeField {
		w := base(partBase)
		w.SetBase("main")
		if w.baseAtTop() {
			t.Fatalf("setup: SetBase left the cursor on the HEAD row")
		}
		if w.BasePicked() {
			t.Fatalf("setup: SetBase counted as the user picking")
		}
		return w
	}

	add("the chips part", base(partChips))
	add("the branch part", base(partBranch))
	add("the base part, at the top, nothing picked", base(partBase))

	pickedTop := base(partBase)
	if !pickedTop.Complete() {
		t.Fatalf("setup: \u21b5 did not commit the HEAD row")
	}
	add("the base part, at the top, picked", pickedTop)

	add("the base part, off the top, nothing picked", remembered())

	pickedOff := remembered()
	if !pickedOff.Complete() {
		t.Fatalf("setup: \u21b5 did not commit the row under the cursor")
	}
	add("the base part, off the top, picked", pickedOff)

	arrowed := base(partBase)
	arrowed.moveBaseCursor(arrowed.base.CursorNext)
	if !arrowed.BasePicked() {
		t.Fatalf("setup: the arrow never moved the base cursor")
	}
	add("the base part, arrowed off the top", arrowed)

	refusedTop := base(partBase)
	refusedTop.SetBaseStatus("pick a base", true)
	add("the base part, at the top, under a refusal", refusedTop)

	refusedOff := remembered()
	refusedOff.SetBaseStatus("pick a base", true)
	add("the base part, off the top, under a refusal", refusedOff)

	off := NewWorktreeField(theme.Default())
	off.SetGitTarget(false)
	add("not a git repository", off)

	return out
}

// TestSecondaryButtonFillIsFlooredAgainstThePanel is #149's other half, and
// it exists for the reason the picker's twin in widgets does: on catppuccin
// -- theme.Default(), and what every golden frame in this repository
// renders on -- Surface is 1.40:1 against PanelBG and SurfaceFill returns it
// untouched, so all three of these call sites could be reverted to a flat
// palette.Surface with the whole suite still green.
//
// rose-pine is the theme #149 was filed on: Surface #1f1d2e on a #191724
// panel is 1.07:1, and these buttons read as plain text with a label and no
// face. All three secondary faces are asserted rather than just the cancel
// button the issue names, because submitButton's own doc promises it wears
// "exactly the face the Create button does one screen earlier" -- a promise
// that is only kept if the two move together.
func TestSecondaryButtonFillIsFlooredAgainstThePanel(t *testing.T) {
	palette, ok := theme.Builtin("rose-pine")
	if !ok {
		t.Fatal("theme.Builtin(\"rose-pine\") is not a known builtin")
	}
	fill := palette.SurfaceFill(palette.PanelBG)
	if ansiBackground(fill) == ansiBackground(palette.Surface) {
		t.Fatalf("rose-pine's Surface %v already clears the floor against its panel -- this fixture needs a theme where the two differ", palette.Surface)
	}

	for _, tc := range []struct {
		name     string
		rendered string
	}{
		{"the form's cancel button", cancelButton(palette)},
		{"the submit view's secondary button", submitButton("↵", "keep", buttonSecondary, palette)},
		{"the submit view's disabled button", submitButton("", "remove", buttonDisabled, palette)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Per CELL rather than by substring: a button emits its
			// foreground and its background in one SGR run, so the
			// standalone background sequence ansiBackground renders is
			// never present even when the fill is right.
			cells := backgroundPerCell(tc.rendered)
			if len(cells) == 0 {
				t.Fatalf("%s rendered no cells: %q", tc.name, tc.rendered)
			}
			for i, got := range cells {
				if got == rgbKey(palette.Surface) {
					t.Fatalf("%s is filled with a flat Surface %v, which is 1.07:1 on this theme's panel -- a button with no face (#149):\n%q", tc.name, palette.Surface, tc.rendered)
				}
				if got != rgbKey(fill) {
					t.Fatalf("cell %d of %s is %q, want the floored fill %q:\n%q", i, tc.name, got, rgbKey(fill), tc.rendered)
				}
			}
		})
	}
}

// teachesTheZone reports whether line still leads with something the
// zone itself teaches. A PREFIX rather than a substring: crossRungs
// builds every rung as lead + " · " + tail, so a lead that has been
// traded away cannot be hiding further along the line, and a tail that
// happened to contain one would not count anyway.
func teachesTheZone(zone FocusZone, line string) bool {
	for _, lead := range zoneRungs(zone) {
		if strings.HasPrefix(line, lead) {
			return true
		}
	}
	return false
}

// narrowestRung is the least a caller can spend and still get one of
// these rungs. Over zoneRungs it is the last thing the zone has to say,
// so its width is where the footer is allowed -- required -- to fall to
// the constant tail.
//
// Computed rather than assumed to be the last entry: the ladders are
// written widest-first by convention, and a property test that trusts a
// convention it does not assert is a property test with a hole in it.
func narrowestRung(rungs []string) string {
	narrowest := ""
	for i, r := range rungs {
		if i == 0 || lipgloss.Width(r) < lipgloss.Width(narrowest) {
			narrowest = r
		}
	}
	return narrowest
}
