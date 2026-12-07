package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ZviBaratz/herdr-draft/internal/clauth"
	"github.com/ZviBaratz/herdr-draft/internal/config"
	"github.com/ZviBaratz/herdr-draft/internal/form"
	"github.com/ZviBaratz/herdr-draft/internal/herdrc"
	"github.com/ZviBaratz/herdr-draft/internal/linear"
	"github.com/ZviBaratz/herdr-draft/internal/plan"
)

// This file exists because internal/form's own eleven golden frames all
// render a form with ONE section in it. Every one of them therefore passed
// while the REAL, assembled form -- ten field Sections plus the Create
// button, which only internal/app ever builds -- did not fit any popup a
// normal terminal produces: measured before the fix, the Prompt field's own
// label first appeared at a window height of 43 rows and the footer at 48,
// against the 38 interior rows herdr's `height = "80%"` popup gives on a
// 50-row terminal. At 80x24 with Prompt focused, the string "Prompt:"
// rendered nowhere at all: the user typed into a field that was not on
// screen.
//
// The frames and assertions below are deliberately in THIS package, not in
// internal/form: the assembled section list, its order, and which fields
// are present at all are app-layer facts (New's own construction, spec §6),
// and internal/form cannot import internal/app to reach them.

// updateAppFrames regenerates the golden frames under testdata/frames
// instead of comparing against them, mirroring internal/form's own
// harness contract ("run with -update to regenerate"). It is a separate
// flag variable from that package's own, since flag names are per-binary
// and these are two different test binaries.
var updateAppFrames = flag.Bool("update", false, "regenerate golden frames")

// assertAppFrame mirrors internal/form's own assertFrame, rendering
// through the app Model's nested form.Model at an explicit size.
func assertAppFrame(t *testing.T, name string, m Model, w, h int) {
	t.Helper()
	got := m.form.ViewAt(w, h)
	path := filepath.Join("testdata", "frames", name+".txt")
	if *updateAppFrames {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
		}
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

// assertAppSubmitFrame is assertAppFrame's counterpart for the SUBMIT
// view, which m.form does not contain -- it replaces the form on screen
// once a submit starts, so a frame of it has to be taken off
// m.submitView.
//
// It exists for the same reason this whole file does, one screen later.
// internal/form's own failure frames build a SubmitView directly and hand
// it invented step details ("agent_pane_busy after 5s"), which pins the
// LAYOUT but says nothing about the strings a real pipeline produces: the
// text in those fixtures could not drift, because nothing generates it.
// A frame taken here runs plan.Execute for real against a fake Runner, so
// the words in it are the words internal/plan actually emits and a change
// to either layer moves the fixture.
func assertAppSubmitFrame(t *testing.T, name string, m Model, w, h int) {
	t.Helper()
	if m.submitView == nil {
		t.Fatalf("frame %s: submitView is nil -- the model never entered the submit pipeline", name)
	}
	got := m.submitView.ViewAt(w, h)
	path := filepath.Join("testdata", "frames", name+".txt")
	if *updateAppFrames {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
		}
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

// frameIssues is the assigned-issue fixture the full-config frames render
// the Issue picker over -- deliberately more issues than any allocation
// will show, so a shrunk picker is visibly a WINDOW onto a longer list.
func frameIssues() []linear.Issue {
	return []linear.Issue{
		{Identifier: "ENG-101", Title: "Fix login redirect loop", BranchName: "zvi/eng-101-login", StateName: "In Progress"},
		{Identifier: "ENG-102", Title: "Add dark mode toggle", BranchName: "zvi/eng-102-dark-mode", StateName: "Todo"},
		{Identifier: "ENG-103", Title: "Refactor auth middleware", BranchName: "zvi/eng-103-auth", StateName: "Todo"},
		{Identifier: "ENG-104", Title: "Cache workspace lookups", BranchName: "zvi/eng-104-cache", StateName: "Todo"},
	}
}

// frameWorkspaces is the session list v3 spec §9's resting panel draws,
// and it is deliberately more than one workspace: the invoking one is
// dropped by titleSessions (it is on screen behind the popup already), so
// a single-workspace fixture renders an EMPTY panel and pins nothing
// about the feature that exists to fill it.
//
// The four cover what varies: herdr's three agent-status words, a
// workspace with no worktree context at all (herdr omits the key), one
// whose label is the collision target the title fixtures type, and pane
// counts on both sides of the singular/plural boundary.
func frameWorkspaces() []herdrc.WorkspaceInfo {
	return []herdrc.WorkspaceInfo{
		{WorkspaceID: "ws-1", Label: "herdr-draft", AgentStatus: "working", PaneCount: 1,
			Worktree: &herdrc.ContextWorktree{RepoName: "herdr-draft"}},
		{WorkspaceID: "ws-2", Label: "report-studio", AgentStatus: "idle", PaneCount: 4,
			Worktree: &herdrc.ContextWorktree{RepoName: "quantivly"}},
		{WorkspaceID: "ws-3", Label: "qspace-tls", AgentStatus: "blocked", PaneCount: 1,
			Worktree: &herdrc.ContextWorktree{RepoName: "quantivly"}},
		{WorkspaceID: "ws-4", Label: "scratch", AgentStatus: "idle", PaneCount: 2},
	}
}

// frameClauthStatus is the two-profile clauth fixture the full-config
// frames render the Account field over (spec §6 field 7 renders the field
// only at >= 2 profiles).
// frameResetIn is a *time.Time d after testClockNow, for a window that
// reports one.
func frameResetIn(d time.Duration) *time.Time {
	t := testClockNow.Add(d)
	return &t
}

func frameClauthStatus() clauth.Status {
	return clauth.Status{
		Schema:        1,
		ActiveProfile: "personal",
		Profiles: []clauth.Profile{
			{Name: "personal", Active: true, Tier: "max", AuthStatus: "ok",
				Windows: []clauth.Window{
					{Label: "5h", UtilizationPct: 12, ResetsAt: frameResetIn(2*time.Hour + 11*time.Minute)},
					{Label: "7d", UtilizationPct: 40},
				}},
			{Name: "work", Tier: "team", AuthStatus: "ok",
				Windows: []clauth.Window{
					{Label: "5h", UtilizationPct: 71, ResetsAt: frameResetIn(40 * time.Minute)},
					{Label: "7d", UtilizationPct: 63},
				}},
		},
	}
}

// newAssembledModel builds the REAL form the plugin runs: every Section
// internal/app's own New assembles for the given configuration, driven far
// enough through the app layer's async plumbing (the directory check) that
// the worktree zones are live rather than stuck in their conservative
// not-a-git-repo default.
//
// full selects the widest configuration spec §6 describes -- Linear
// configured (so the Issue field is rendered) and two clauth profiles (so
// the Account field is) -- versus the minimal one, where both static
// preconditions fail and neither field is constructed at all.
func newAssembledModel(t *testing.T, full bool) Model {
	t.Helper()
	return resolveDirCheck(t, newTestModel(t, frameSetup(full)))
}

// frameSetup is newAssembledModel's own input, split out so a frame that
// needs one thing different (a longer issue queue, say) can vary it
// without restating the other six fields and drifting from every frame
// beside it.
func frameSetup(full bool) testSetup {
	setup := testSetup{
		Ctx: herdrc.Context{
			WorkspaceID:   "ws-1",
			WorkspaceCwd:  "/home/zvi/Projects/herdr-draft",
			FocusedPaneID: "pane-1",
		},
		Config: config.Config{
			BranchPrefix: "zvi/",
			Agents:       config.AgentsConfig{Favorites: []string{"claude", "codex"}},
		},
		Workspaces: frameWorkspaces(),
	}
	if full {
		setup.Linear = &fakeLinear{issues: frameIssues()}
		setup.LinearCache = frameIssues()
		setup.Clauth = &fakeClauth{status: frameClauthStatus()}
		setup.ClauthStatus = frameClauthStatus()
	}
	return setup
}

// resolveDirCheck answers the directory check the real form-open would:
// without it WorktreeField stays inert on its deliberately conservative
// "not a git repo until told otherwise" default (SetGitTarget's own doc
// comment), which is not the state a user opening this popup in a repo
// sees.
func resolveDirCheck(t *testing.T, m Model) Model {
	t.Helper()
	next, _ := m.handleDirResult(dirResultMsg{
		req:       request{version: m.reqs.dir, key: m.dir.Value()},
		dirExists: true,
		isGitRepo: true,
	})
	return next
}

// sectionMarkers maps every Section ID New can assemble to a literal
// string that must appear in the render whenever that section holds focus.
// In v2 that is simply each field's own row label (v2 spec §6's table) --
// v1 needed a per-field rule here because three of its sections were bare
// chip rows with no label at all.
//
// It lost "branch" and "base" with the worktree collapse. "create" is
// the one section that renders on the FOOTER rather than in the stack,
// and since #281 its button has no single literal at all -- the legend
// names the key that creates from the zone in view, `↵ create` in three
// of them and `⌃S create` in the other seven. createButtonMarker
// answers for it; the map is the nine stack rows.
var sectionMarkers = map[string]string{
	"machine":   "machine",
	"issue":     "issue",
	"dir":       "project",
	"title":     "title",
	"worktree":  "worktree",
	"placement": "placement",
	"agent":     "agent",
	"options":   "options",
	"account":   "account",
	"prompt":    "prompt",
}

// createButtonMarker is the text the primary footer button is wearing
// while focusedID holds focus -- sectionMarkers' missing tenth entry,
// which has to be computed because #281 made the legend per-zone.
//
// It mirrors internal/form's enterSubmits rather than importing it (the
// rule is unexported, and this package asserts on rendered frames, not
// on the form's internals). That duplication is deliberate and bounded:
// what this test is for is spec §6 field 9's "never clipped", and the
// face is only how it recognises the button. The RULE is pinned where it
// lives, by internal/form's TestFooterButton_NamesAKeyThatActuallyCreates,
// which reads the glyph back off the rendered button and asks MapKey
// whether that key really submits.
func createButtonMarker(m Model, focusedID string) string {
	switch focusedID {
	case "create", "prompt":
		return "↵ create"
	case "title":
		if strings.TrimSpace(m.title.Value()) == "" {
			// No key creates from an empty title, so the button names
			// none (form.go's createKey).
			return "create"
		}
		return "↵ create"
	}
	return "⌃S create"
}

// carriesCreateButton reports whether frame's footer ENDS with want --
// the primary button, which spreadLine keeps flush right beside cancel.
//
// Position matters rather than mere presence, and only since the button
// gained a glyph-less face: "create" on its own also appears inside two
// rungs ("name it to create", "⌃S create now"), so a frame whose button
// had been clipped away entirely would still contain the word. Peeling
// cancel off the right and trimming the gap lands on the button itself.
func carriesCreateButton(frame, want string) bool {
	for _, line := range strings.Split(frame, "\n") {
		tail := strings.TrimRight(line, " ")
		tail = strings.TrimRight(strings.TrimSuffix(tail, "esc cancel"), " ")
		if strings.HasSuffix(tail, want) {
			return true
		}
	}
	return false
}

// TestAssembledForm_FocusedSectionVisibleAt80x24 is the assertion whose
// absence let C1 ship: for EVERY section in the ring, focusing it and
// rendering the real assembled form at 80x24 must show that section. This
// is the regression that mattered -- with Prompt focused, "Prompt:"
// appeared nowhere in the rendered frame at all.
//
// Both footer buttons are checked on the same renders, since spec §6
// field 9 ("never clipped") and v2 spec §4's `↵ create · esc cancel`
// pair are what a degradation ladder must never spend, whichever field
// happens to hold focus. The key ladder beside them is contextual by
// design (v2 spec §3 rule 4) and has no fixed text to assert here --
// internal/form's TestFooterRungs_PerZone pins that, per zone.
func TestAssembledForm_FocusedSectionVisibleAt80x24(t *testing.T) {
	for _, full := range []bool{true, false} {
		name := "minimal-config"
		if full {
			name = "full-config"
		}
		t.Run(name, func(t *testing.T) {
			m := newAssembledModel(t, full)
			ids := m.form.SectionIDs()
			// v2's stack is eight rows plus the Create section on the
			// footer; the minimal configuration omits issue and account
			// entirely (v2 spec §6.1's "absent by design"), leaving six
			// rows and Create. This is a floor guard against a section
			// silently vanishing -- TestNew_SectionOrder pins the exact
			// list, and its order, for both configurations.
			if len(ids) < 7 {
				t.Fatalf("assembled form has %d sections (%v), want the full v2 spec §6 field list", len(ids), ids)
			}

			for _, id := range ids {
				marker, ok := sectionMarkers[id]
				if !ok && id != "create" {
					t.Fatalf("section %q has no marker in sectionMarkers -- add one when adding a field", id)
				}
				m.form.FocusByID(id)
				frame := ansi.Strip(m.form.ViewAt(80, 24))

				if ok && !strings.Contains(frame, marker) {
					t.Errorf("with %q focused, the render at 80x24 does not contain %q:\n%s", id, marker, frame)
				}
				if button := createButtonMarker(m, id); !carriesCreateButton(frame, button) {
					t.Errorf("with %q focused, the render at 80x24 lost the %q button:\n%s", id, button, frame)
				}
				if !strings.Contains(frame, "esc cancel") {
					t.Errorf("with %q focused, the render at 80x24 lost the cancel button:\n%s", id, frame)
				}
			}
		})
	}
}

// TestAssembledForm_EveryGlyphHasAPaletteForeground is #319's measurement
// made a test. The defect was found by driving the form under a pty,
// tabbing through every focus stop, and recording each cell drawn in the
// host terminal's default foreground: nine runs, one per stop, and every
// one of them the footer's key ladder. Such a cell is legible only while
// the terminal and the theme agree on polarity, and no stripped frame can
// show it, so no frame did.
//
// Every stop, on the opening form and on a filled one, because what is on
// screen -- the ladder above all -- differs by zone and by whether a title
// has been typed.
func TestAssembledForm_EveryGlyphHasAPaletteForeground(t *testing.T) {
	for _, filled := range []bool{false, true} {
		m := newAssembledModel(t, true)
		if filled {
			m = fillFrameModel(m, true)
		} else {
			m.worktree.SetOn(true)
			m.worktree.SetHeadBranch("main")
			m.worktree.SetBaseItems(1, []string{"main", "release/1.4"})
			m.reactToChanges()
		}
		for _, id := range m.form.SectionIDs() {
			m.form.FocusByID(id)
			for i, line := range strings.Split(m.form.ViewAt(framePopupW, framePopupH), "\n") {
				if bare := textInTheTerminalsForeground(line); bare != "" {
					t.Errorf("filled=%v, %q focused: line %d draws %q in the terminal's own foreground: %q",
						filled, id, i, bare, ansi.Strip(line))
				}
			}
		}
	}
}

// sgrSequence matches one SGR escape and captures its parameters. Anything
// else in the stream is not SGR and moves no colour.
var sgrSequence = regexp.MustCompile(`\x1b\[([0-9;]*)m`)

// textInTheTerminalsForeground returns the glyphs of one rendered line
// that carry no foreground at all, joined, or "" when every one of them
// has a colour of its own. Spaces are skipped: a space shows no foreground.
//
// The parameters are walked in order rather than searched, because
// lipgloss packs a foreground and a background into one sequence
// (`1;38;2;24;24;37;48;2;137;180;250`), and a background's channels must
// not be read as a foreground's.
func textInTheTerminalsForeground(line string) string {
	var bare strings.Builder
	coloured := false
	keep := func(s string) {
		if coloured {
			return
		}
		for _, r := range ansi.Strip(s) {
			if r != ' ' {
				bare.WriteRune(r)
			}
		}
	}
	rest := line
	for {
		loc := sgrSequence.FindStringSubmatchIndex(rest)
		if loc == nil {
			break
		}
		keep(rest[:loc[0]])
		params := strings.Split(rest[loc[2]:loc[3]], ";")
		for i := 0; i < len(params); i++ {
			switch params[i] {
			case "", "0", "39":
				coloured = false
			case "38", "48":
				switch {
				case i+4 < len(params) && params[i+1] == "2":
					coloured = coloured || params[i] == "38"
					i += 4
				case i+2 < len(params) && params[i+1] == "5":
					coloured = coloured || params[i] == "38"
					i += 2
				}
			}
		}
		rest = rest[loc[1]:]
	}
	keep(rest)
	return bare.String()
}

// TestAssembledForm_EverySectionVisibleDownToItsFloor walks the whole
// range of window heights herdr's own popup can produce (a "80%"-height
// popup on terminals from 24 to 60 rows, plus everything below that down
// to a degenerate 8) and asserts the invariant the fix is built on: at
// EVERY height, every section still renders at least its own header row,
// so no field ever silently disappears from the form.
//
// It also reports (via t.Log, not an assertion -- it is a measurement, not
// a contract) the smallest height at which the full form still shows every
// section, which is the number the fix report quotes.
func TestAssembledForm_EverySectionVisibleDownToItsFloor(t *testing.T) {
	m := newAssembledModel(t, true)
	ids := m.form.SectionIDs()

	smallestFit := 0
	for h := 60; h >= 8; h-- {
		fits := true
		for _, id := range ids {
			m.form.FocusByID(id)
			frame := ansi.Strip(m.form.ViewAt(80, h))
			button := createButtonMarker(m, id)
			if !carriesCreateButton(frame, button) {
				t.Errorf("at 80x%d with %q focused, the %q button was clipped", h, id, button)
			}
			if marker, ok := sectionMarkers[id]; ok && !strings.Contains(frame, marker) {
				t.Errorf("at 80x%d, the FOCUSED section %q is not rendered", h, id)
			}
			for _, other := range ids {
				if marker, ok := sectionMarkers[other]; ok {
					if !strings.Contains(frame, marker) {
						fits = false
					}
				} else if !carriesCreateButton(frame, button) {
					fits = false
				}
			}
		}
		if fits {
			smallestFit = h
		}
	}

	if smallestFit == 0 {
		t.Fatalf("the full form never showed every section at any height between 8 and 60")
	}
	t.Logf("full assembled form shows every section at 80x%d and taller", smallestFit)
}

// framePopupW / framePopupH are the pane the manifest's fixed-cell popup
// produces: `width = 104` / `height = 32` minus herdr's own chrome, which
// is `outer - 3` columns and `outer - 2` rows (v3 spec §6.1,
// `herdr:src/popup_size.rs:73-85`). It is THE size this form ships at,
// and every frame not deliberately testing a clamp renders here.
const (
	framePopupW = 101
	framePopupH = 30
)

// frameSizes is every pane size this form is pinned at: the shipped popup,
// the two a small terminal clamps it to, and the oversized one whose only
// job is the pads and the footer's reach (v3 spec §12).
//
// It exists so a state can be pinned across the whole DEGRADATION axis
// with one loop instead of one call. §12 asks for exactly that on the
// opening state, whose single-size coverage it names as the same trap that
// let v2's opening-state defect through fifteen green commits.
var frameSizes = []struct{ w, h int }{
	{framePopupW, framePopupH},
	{77, 22},
	{57, 18},
	{150, 44},
}

// filledFrameModel is the fully typed-in state the frames below render:
// a title, a branch, a resolved base list and a prompt.
//
// The reaction path runs for real rather than being hand-simulated: it is
// what tells Placement whether a worktree is on (placement spec §14: the
// row goes inert under one), the header's context line AND the title
// panel's resting note, so the frame
// shows what a running form shows rather than a hand-assembled subset of
// it. The Cmds it schedules are debounces nothing in these tests ever
// fires.
func filledFrameModel(t *testing.T, full, worktree bool) Model {
	t.Helper()
	return fillFrameModel(newAssembledModel(t, full), worktree)
}

// fillFrameModel types filledFrameModel's state into a form that is already
// assembled, for a frame whose Setup differs from frameSetup's in something
// only New can apply -- a config warning, say -- and that would otherwise
// have to restate this whole state and drift from the frames beside it.
func fillFrameModel(m Model, worktree bool) Model {
	m.title.SetTitle("fix login redirect loop", false)
	m.worktree.SetOn(worktree)
	m.worktree.SetBranch("zvi/fix-login-redirect-loop", false)
	m.worktree.SetHeadBranch("main")
	m.worktree.SetBaseItems(1, []string{"main", "release/1.4"})
	m.prompt.SetValue("Work on ENG-101: Fix login redirect loop", false)
	m.reactToChanges()
	return m
}

// TestAssembledForm_Frames pins the real assembled form at the shipped
// pane size, for both the widest configuration (Linear plus two clauth
// profiles) and the minimal one, with focus on the Prompt field -- the
// field C1's own worst case made invisible, and the reason these frames
// exist at all.
//
// The two configurations deliberately differ in more than which fields
// exist: the full one has the worktree toggle ON (Branch and Base live,
// Placement inert and naming the worktree's own space -- placement spec
// §14), the minimal one has it off (Branch and Base carry their distinct
// inert placeholders, Placement live and naming its chip). Between them the two frames cover
// Branch and Base's live AND inert rendering under a real budget
// allocation.
func TestAssembledForm_Frames(t *testing.T) {
	for _, tc := range []struct {
		name     string
		full     bool
		worktree bool
	}{
		{"full", true, true},
		{"minimal", false, false},
	} {
		m := filledFrameModel(t, tc.full, tc.worktree)
		m.form.FocusByID("prompt")
		assertAppFrame(t, fmt.Sprintf("assembled-%s-%dx%d", tc.name, framePopupW, framePopupH), m, framePopupW, framePopupH)
	}
}

// longParagraphPrompt is a prompt with no line break in it: eight rows of text
// at the popup's width and eleven at 80 columns.
const longParagraphPrompt = "After signing in, some users are sent back to the login page instead of the page they asked for. " +
	"It happens when the session cookie is set on the callback response and the browser follows the redirect before it has stored the cookie, " +
	"so the next request arrives without a session and the middleware sends it to the login page again. " +
	"Start with the callback handler, and check the cookie's SameSite and Secure attributes against what the proxy in front of it forwards. " +
	"Then look at the middleware: it should tell a request with no session from one whose session is still being written. " +
	"Write a test that fails today, with a client that follows the redirect at once, before you change either of them. " +
	"Leave the token refresh alone; it has its own issue."

// TestAssembledForm_LongParagraphPrompt pins #150 with the whole row stack
// above the panel: a pasted paragraph is shown whole where the panel has the
// rows for it, as at the popup's size, and fills the panel and scrolls to the
// cursor where it does not, as at 80x24.
func TestAssembledForm_LongParagraphPrompt(t *testing.T) {
	for _, size := range []struct{ w, h int }{{framePopupW, framePopupH}, {80, 24}} {
		m := filledFrameModel(t, true, true)
		m.prompt.SetValue("", false)
		m.form.FocusByID("prompt")
		m.form.ViewAt(size.w, size.h) // the paste lands in a panel already drawn
		updated, _ := m.Update(tea.PasteMsg{Content: longParagraphPrompt})
		m = updated.(Model)
		assertAppFrame(t, fmt.Sprintf("prompt-long-paragraph-%dx%d", size.w, size.h), m, size.w, size.h)
	}
}

// TestAssembledForm_Oversized is the ONE deliberately oversized frame
// (v3 spec §12). No terminal produces it -- the popup is a fixed 104x32
// and herdr clamps it downward, never up -- and that is the point: its
// job is to pin what the layout does with room to spare, the footer's
// full-width reach and (after the vertical work) the pads.
func TestAssembledForm_Oversized(t *testing.T) {
	m := filledFrameModel(t, true, true)
	m.form.FocusByID("prompt")
	assertAppFrame(t, "assembled-full-150x44", m, 150, 44)
}

// TestAssembledForm_OpeningState pins the frame every user sees FIRST:
// the fully configured form the instant it opens, before a single
// keystroke -- no title, no prompt, focus on the title row (v2 spec §8),
// the worktree on and its base list resolved.
//
// Nothing covered this. Every other frame in this file types a title and
// a prompt first, internal/form's own fixtures each assemble ONE field,
// and `empty-80x24` over there is an issue-picker fixture with two
// sections in it. So the one state guaranteed to be rendered on every
// single popup open was the one state with no frame -- which is how the
// worktree row shipped reading `on · branch name ← main`, the branch
// editor's placeholder standing in for a branch nobody had named yet.
// Found by running the binary, not by any test.
//
// The worktree toggle, head branch and base list are set by hand for the
// same reason the frames below set them: they arrive from the app layer's
// debounced async checks, which no test ever fires. What is deliberately
// NOT set is anything the user would have had to type.
//
// It loops over SIZES, which v3 spec §12 requires and the single-size
// version did not: "opening-state x degradation is a product of two axes
// and one cell of it is covered". The same trap that let the worktree
// defect through is set one axis over -- and it is not hypothetical, since
// the opening state is now the state carrying v3 spec §9's session list,
// whose rows are the first thing a short window gives up.
func TestAssembledForm_OpeningState(t *testing.T) {
	for _, sz := range frameSizes {
		m := newAssembledModel(t, true)
		m.worktree.SetOn(true)
		m.worktree.SetHeadBranch("main")
		m.worktree.SetBaseItems(1, []string{"main", "release/1.4"})
		m.reactToChanges()
		m.form.FocusByID("title")

		assertAppFrame(t, fmt.Sprintf("assembled-opening-%dx%d", sz.w, sz.h), m, sz.w, sz.h)
	}
}

// TestAssembledForm_WhileTheProjectCheckIsOut pins #202's two new project
// rows: one whose check is still out, and one whose check never answered.
//
// They are the only states this row has that are not a verdict about the
// path, and they exist because a submit waits for that check (#195) with
// nothing on screen to say so -- on a stalled mount ⌃S looked like a dead
// key. Frames, because "anything drawn needs a golden frame" and because
// the settled rows beside them must not move to make room: every other
// frame in this file lands the check first (resolveDirCheck), and a
// regeneration that touched one of those would be the change worth
// catching.
//
// The focused row is the project's own, which is where the refusal puts
// it and so where the user reads the word.
func TestAssembledForm_WhileTheProjectCheckIsOut(t *testing.T) {
	for _, tc := range []struct {
		name string
		// land is the answer to deliver, or nil to leave the check out.
		land  *dirResultMsg
		focus string
	}{
		// The genuine first paint of every popup: New schedules the
		// check, so the row reads `checking…` with the TITLE focused and
		// the project row unfocused, which is a different render of that
		// row (focused, it draws its input instead of the path). Nothing
		// pinned it, and an unfixtured opening state is this repository's
		// own war story.
		{"opening-checking", nil, "title"},
		{"checking", nil, "dir"},
		// Note what the worktree row says one line below `check timed
		// out`: `not a git repository`. The timeout path deliberately
		// applies nothing, so that row is still on SetGitTarget's
		// conservative "not a repo until told otherwise" default -- the
		// safe answer while nothing is known, and the same one every form
		// shows before its first check lands. The frame pins the pair so
		// a change that starts asserting something else has to say so.
		{"check-timed-out", &dirResultMsg{timedOut: true}, "dir"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// NOT newAssembledModel: that one lands the check, which is
			// the whole of what these frames are about not having
			// happened.
			m := newTestModel(t, frameSetup(true))
			if tc.land != nil {
				land := *tc.land
				land.req = request{version: m.reqs.dir, key: m.dir.Value()}
				next, _ := m.handleDirResult(land)
				m = next
			}
			m.form.FocusByID(tc.focus)

			assertAppFrame(t, fmt.Sprintf("assembled-%s-%dx%d", tc.name, framePopupW, framePopupH), m, framePopupW, framePopupH)
		})
	}
}

// TestAssembledForm_WhenTheOtherChecksTimeOut pins the two panels the
// remaining unknowns speak on. They are panel lines rather than row markers
// by design (v2 spec §6 keeps verdicts off the rows), so the frame is taken
// with the row focused, which is where the refusal puts the user.
//
// A review found the reason these are worth bytes rather than a
// strings.Contains: the worktree line has two sources, and the base LIST
// check used to clear it out from under the unknown, leaving ⌃S refused
// with nothing on screen behind it.
func TestAssembledForm_WhenTheOtherChecksTimeOut(t *testing.T) {
	t.Run("base", func(t *testing.T) {
		m := fillFrameModel(newAssembledModel(t, true), true)
		m.resolved.BaseRef = "release/1.2"
		m.worktree.OfferBase("release/1.2")
		m.worktree.SetBase("release/1.2")
		m.reqs.baseSettle++
		next, _ := m.handleBaseSettled(baseSettledMsg{version: m.reqs.baseSettle, timedOut: true})
		m = next
		m.form.FocusByID("worktree")

		assertAppFrame(t, fmt.Sprintf("assembled-base-unchecked-%dx%d", framePopupW, framePopupH), m, framePopupW, framePopupH)
	})

	t.Run("title", func(t *testing.T) {
		m := fillFrameModel(newAssembledModel(t, true), true)
		next, _ := m.handleTitleResult(titleResultMsg{
			req:      request{version: m.reqs.title, key: m.title.Value()},
			branch:   m.worktree.Branch(),
			timedOut: true,
		})
		m = next
		m.form.FocusByID("title")

		assertAppFrame(t, fmt.Sprintf("assembled-title-unchecked-%dx%d", framePopupW, framePopupH), m, framePopupW, framePopupH)
	})
}

// TestAssembledForm_TitleRequired is #308's refusal as a new user meets it:
// ⌃S on the opening form with no title typed, sent from another row. The
// refusal moves focus to the title, so the panel it opens is the one saying
// why, and the frame is what pins that line in Warning -- noteLine's tone,
// the worktree panel's `branch name required` -- rather than in the dim
// hint tier `branch will be <slug>` is drawn in, where it sat until #308.
// Its sibling tone, the unknown, is pinned by assembled-title-unchecked.
func TestAssembledForm_TitleRequired(t *testing.T) {
	m := newAssembledModel(t, true)
	m.worktree.SetOn(true)
	m.worktree.SetHeadBranch("main")
	m.worktree.SetBaseItems(1, []string{"main", "release/1.4"})
	m.reactToChanges()
	// The opening form's title check is out, and a submit waits for it
	// (#137). Land its answer -- nothing in use, for an empty title -- so
	// the ⌃S below reaches the validation rather than a hold.
	next, _ := m.handleTitleResult(titleResultMsg{
		req:    request{version: m.reqs.title, key: m.title.Value()},
		branch: m.worktree.Branch(),
	})
	m = next
	m.form.FocusByID("prompt")

	updated, _ := m.Update(form.SubmitMsg{})
	m = updated.(Model)
	if m.submitHeld || m.submitting {
		t.Fatalf("test setup: the submit was held (%v) or started (%v) instead of refused", m.submitHeld, m.submitting)
	}
	if got := m.form.FocusedID(); got != "title" {
		t.Fatalf("focus ended on %q, want the title row, which says what is missing", got)
	}

	assertAppFrame(t, fmt.Sprintf("assembled-title-required-%dx%d", framePopupW, framePopupH), m, framePopupW, framePopupH)
}

// TestAssembledForm_OpenedFromALane pins the popup opened in a linked
// worktree's own space -- a lane, where the spawn skill's agents and their
// owners work (#171). It opens on the lane's checkout, which is what
// `create` run there defaults to, and the worktree row names the lane's
// branch as what the new one is cut from. The project panel is focused
// because it carries the other half: the repository root, the default
// before #171, as the next candidate.
//
// The dir check's answer and the base list are applied by hand, for the
// opening-state frame's reason.
func TestAssembledForm_OpenedFromALane(t *testing.T) {
	const lane = "/home/zvi/.herdr/worktrees/herdr-draft/zvi-fix-login"
	setup := frameSetup(true)
	setup.Ctx.WorkspaceCwd = lane
	setup.Ctx.Worktree = &herdrc.ContextWorktree{
		RepoName: "herdr-draft", RepoRoot: "/home/zvi/Projects/herdr-draft",
		CheckoutPath: lane, IsLinkedWorktree: true,
	}
	m := resolveDirCheck(t, newTestModel(t, setup))
	m.worktree.SetOn(true)
	m.worktree.SetHeadBranch("zvi/fix-login")
	m.worktree.SetBaseItems(1, []string{"zvi/fix-login", "main"})
	m.reactToChanges()
	m.form.FocusByID("dir")

	assertAppFrame(t, "assembled-lane-project-101x30", m, framePopupW, framePopupH)
}

// TestAssembledForm_TitleCollision is the half of v3 spec §9's panel that
// is not just a list: a title matching an existing session's label marks
// that session's row.
//
// The app already computed this fact -- async.go's workspaceLabelTaken,
// off the same workspace list -- and only ever surfaced it as a verdict
// AFTER the collision, on the title the user had already finished typing.
// The mark shows it coming, and shows WHICH session it is with, which a
// verdict never could. The comparison is workspaceLabelTaken's own, so
// the two cannot disagree about what a collision is.
func TestAssembledForm_TitleCollision(t *testing.T) {
	m := newAssembledModel(t, true)
	m.worktree.SetOn(true)
	m.worktree.SetHeadBranch("main")
	m.worktree.SetBaseItems(1, []string{"main", "release/1.4"})
	m.form.FocusByID("title")
	for _, r := range "qspace-tls" {
		next, _ := m.Update(rn(r))
		m = next.(Model)
	}
	m.reactToChanges()

	assertAppFrame(t, "assembled-collision-101x30", m, framePopupW, framePopupH)
}

// scrollingIssues is a queue longer than v3 spec §7.2's panelCapRows, so
// the issue panel is CLIPPED by the cap rather than by its own
// issuePanelMaxRows -- which is the whole point of the cap and the state
// §12 asks for by name. Twenty is enough to put the thumb clear of both
// ends of the track once the cursor is walked down.
func scrollingIssues() []linear.Issue {
	out := make([]linear.Issue, 20)
	for i := range out {
		out[i] = linear.Issue{
			Identifier: fmt.Sprintf("ENG-%d", 200+i),
			Title:      fmt.Sprintf("queued work item %d", i),
			StateName:  "Todo",
		}
	}
	return out
}

// TestAssembledForm_CappedPanelScrolls is §12's second uncovered state: a
// panel whose content outgrows the capped region, on the ASSEMBLED form.
//
// internal/form's own issue-scroll fixture cannot stand in for it. That
// one renders a synthetic single-section form, where the region is
// whatever height the test asks for; here the region is exactly
// panelCapRows because nine stack rows and six chrome lines are also on
// screen, which is the only arithmetic that ships. It is also the one
// frame that shows the scrollbar and the nine row-stack rows at once.
func TestAssembledForm_CappedPanelScrolls(t *testing.T) {
	setup := frameSetup(true)
	setup.Linear = &fakeLinear{issues: scrollingIssues()}
	setup.LinearCache = scrollingIssues()
	m := resolveDirCheck(t, newTestModel(t, setup))
	m.form.FocusByID("issue")
	for i := 0; i < 12; i++ {
		next, _ := m.Update(key(tea.KeyDown, 0))
		m = next.(Model)
	}

	assertAppFrame(t, "assembled-scroll-101x30", m, framePopupW, framePopupH)
}

// TestAssembledForm_LadderBoundaries pins the two rungs of v3 spec §7.1
// that a height table can state but no frame showed: rule 3 appearing
// (h=16 vs 17) and the pads appearing (h=29 vs 30).
//
// rowlayout_test.go already asserts both as arithmetic. These exist
// because the arithmetic being right is not the same claim as the FRAME
// being right -- §7.3's own worked table says everything below the whole
// frame is byte-identical to v2, and nothing until now could have caught
// it if it were not. Each pair is one row apart, so a diff between the two
// files is exactly the rung. The first pair was 15 vs 16 over eight rows;
// the agent-options spec's ninth row moved it up one (§7.4).
func TestAssembledForm_LadderBoundaries(t *testing.T) {
	for _, h := range []int{16, 17, 29, 30} {
		m := filledFrameModel(t, true, true)
		m.form.FocusByID("title")
		assertAppFrame(t, fmt.Sprintf("assembled-ladder-%dx%d", framePopupW, h), m, framePopupW, h)
	}
}

// TestAssembledForm_ClampedToASmallTerminal pins the two sizes a small
// terminal actually produces, and replaces the 64x19 frame that used to
// stand for "the popup floor". herdr resolves the manifest's fixed cells
// with `.min(area.width)` / `.min(area.height)`, so a terminal smaller
// than 104x32 gets a full-screen popup rather than an overflow (v3 spec
// §6.1): 80x24 hands the form 77x22, and 60x20 hands it 57x18. 64x19
// corresponds to nothing a user can now produce.
//
// These are deliberately SEPARATE from the frames above rather than more
// sizes on the same loop: those render with the prompt focused (the field
// v1's allocator made invisible, which is why they exist), while a size
// under pressure should show the form as it actually opens -- focused on
// the title, v2 spec §8's opening state.
func TestAssembledForm_ClampedToASmallTerminal(t *testing.T) {
	for _, size := range []struct{ w, h int }{{77, 22}, {57, 18}} {
		m := filledFrameModel(t, true, true)
		m.form.FocusByID("title")
		assertAppFrame(t, fmt.Sprintf("assembled-full-%dx%d", size.w, size.h), m, size.w, size.h)
	}
}

// TestAssembledForm_PlacementWithTheRepositorysSpace pins the state the
// worktree review measured on a real herdr and no frame had: the
// repository's own space is open, so the resolver offers and selects
// `tab in <space>` (#128). Without a worktree that is the row. With one,
// the session runs in the worktree's own space (placement spec §14), so
// the same selection must NOT show -- before §14 this was the default path
// that left an empty nested space behind.
//
// The space and its selection are applied by hand, as the resolver would
// apply them, for the reason the opening-state frame sets its async results
// by hand: which workspace plan.FindSpace matches depends on the project
// path, and that goes through the real home directory.
func TestAssembledForm_PlacementWithTheRepositorysSpace(t *testing.T) {
	for _, tc := range []struct {
		name       string
		worktreeOn bool
	}{
		{"assembled-placement-repo-space-101x30", false},
		{"assembled-placement-repo-space-worktree-101x30", true},
	} {
		m := filledFrameModel(t, true, tc.worktreeOn)
		m.placement.SetSpace("herdr-draft")
		m.placement.SetValue(plan.PlacementTabIn)
		m.reactToChanges()
		// FocusByID, not Tab: under a worktree the row is not a ring stop,
		// and a click is how it would be focused.
		m.form.FocusByID("placement")
		assertAppFrame(t, tc.name, m, framePopupW, framePopupH)
	}
}

// TestAssembledForm_LinearRefreshFailed pins the two states this
// repository's golden suite had no fixture for, and whose absence is what
// let the defect ship.
//
// The "empty" case is the defect itself. With no cache to fall back on the
// panel used to read "no assigned issues" -- a statement about the user's
// Linear queue, made when no successful look at the queue had happened. A
// revoked or mistyped API key was byte-identical to genuinely having
// nothing assigned, and a frame showing that would have looked entirely
// plausible to whoever reviewed it.
//
// The "stale" case is what the fix must NOT break: a previous list is
// still on screen, still pickable, with the reason on the status line
// beside its count. Reporting the failure by marking the field inert would
// have thrown that list away, which is why a failed refresh does not reuse
// SetUnavailable.
//
// Both also pin the flattening. The 401's body is indented JSON with
// newlines in it; a status line containing a newline would push the panel
// past the height it was asked for, so an error message would break the
// layout it was trying to explain.
//
// Focus is on the issue row because a panel renders only for the focused
// section, and the panel is where the reason belongs -- v2 spec §6 keeps
// verdicts out of rows.
func TestAssembledForm_LinearRefreshFailed(t *testing.T) {
	const authErr = "linear assigned issues: unexpected status 401: {\n  \"error\": \"authentication required\"\n}"

	for _, tc := range []struct {
		name  string
		cache bool
	}{
		{"empty", false},
		{"stale", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newAssembledModel(t, true)
			if !tc.cache {
				// newAssembledModel seeds a queue; drop it, so this is the
				// first-run case where the fetch is the only source there
				// has ever been.
				m.issueItemsVersion++
				m.issue.SetIssues(m.issueItemsVersion, nil)
			}
			m2, _ := m.handleLinearResult(linearResultMsg{err: errors.New(authErr)})
			m = m2
			m.form.FocusByID("issue")
			m.reactToChanges()

			assertAppFrame(t, "assembled-linear-refresh-"+tc.name+"-101x30", m, framePopupW, framePopupH)
		})
	}
}

// TestAssembledForm_ClauthUnreadable pins the state that had no rendering
// at all before: clauth installed, and unreadable.
//
// It used to produce no account row, which is byte-identical to what a
// user with no clauth installed sees — so a crashed clauth, unparseable
// JSON, a missing binary and a single-profile setup were one indistinct
// outcome, with the error discarded at the point of failure.
//
// The frame is worth having rather than just the unit assertions because
// the row is INERT: it renders and is skipped by the focus ring, which
// means it occupies a stack row while never being focusable, and that
// interaction with the fixed row order is exactly what a byte-exact frame
// checks and a `strings.Contains` does not.
func TestAssembledForm_ClauthUnreadable(t *testing.T) {
	setup := frameSetup(true)
	setup.ClauthStatus = clauth.Status{}
	setup.ClauthUnavailable = "exit status 1: could not read ~/.clauth/state"

	m := resolveDirCheck(t, newTestModel(t, setup))
	m.form.FocusByID("agent")
	m.reactToChanges()

	assertAppFrame(t, "assembled-clauth-unreadable-101x30", m, framePopupW, framePopupH)
}

// TestAssembledForm_ConfigWarnings pins #123's two new states, one per row the
// warnings land on, at the size the popup ships. Before them the popup had no
// rendering of any of config.Load's four warnings -- not a state a frame could
// have caught, but one a frame now keeps from coming back.
//
// The words come out of config.Load rather than a fixture string, so a
// reworded warning moves the frame and a reviewer reads the sentence at the
// width a user will. Only the fields each warning lives on are copied across:
// the rest of a loaded Config carries the OS username as its branch prefix, and
// a golden frame has to be the same bytes on every machine.
func TestAssembledForm_ConfigWarnings(t *testing.T) {
	t.Run("clauth", func(t *testing.T) {
		// A pinned default, wrapper mode and a malformed launcher: both
		// launcher warnings at once, in the state where a launcher is used.
		loaded := loadConfigBody(t, "[clauth]\ndefault = \"work\"\nlaunch = \"wrapper\"\nlauncher = [\"claude-as\"]\n")
		setup := frameSetup(true)
		setup.Config.Clauth = loaded.Clauth
		setup.Config.ClauthLaunchWarning = loaded.ClauthLaunchWarning

		m := resolveDirCheck(t, newTestModel(t, setup))
		m.form.FocusByID("account")
		m.reactToChanges()

		assertAppFrame(t, "assembled-config-warnings-clauth-101x30", m, framePopupW, framePopupH)
	})

	t.Run("branch-prefix", func(t *testing.T) {
		loaded := loadConfigBody(t, "branch_prefix = \"-x\"\n")
		setup := frameSetup(true)
		// The warning's tail names the prefix Load fell back to, which is the
		// OS user's own; frameSetup's prefix stands in for it. The check below
		// is what stops a reworded tail from quietly putting a username in the
		// golden bytes instead.
		want := fmt.Sprintf("using %q", setup.Config.BranchPrefix)
		setup.Config.BranchPrefixWarning = strings.Replace(loaded.BranchPrefixWarning,
			fmt.Sprintf("using %q", loaded.BranchPrefix), want, 1)
		if !strings.HasSuffix(setup.Config.BranchPrefixWarning, want) {
			t.Fatalf("BranchPrefixWarning = %q, want it to end %s", setup.Config.BranchPrefixWarning, want)
		}

		// Worktree on, with filledFrameModel's title and branch typed in,
		// because that is the state a prefix is for: the branch part above the
		// note carries the fallback prefix the note names.
		m := fillFrameModel(resolveDirCheck(t, newTestModel(t, setup)), true)
		m.form.FocusByID("worktree")
		m.reactToChanges()

		assertAppFrame(t, "assembled-config-warnings-branch-prefix-101x30", m, framePopupW, framePopupH)
	})
}

// TestAssembledForm_RememberedBase pins #194's two new states of the
// worktree panel, reached through the real dir check and the real background
// check rather than by poking the field: a remembered base that no longer
// resolves, dropped to the HEAD row with the note saying so, and one the
// branch list does not name but git resolves, offered right after the HEAD
// row. The fixture's list is the two branches every other frame shows, so
// the offered row is visibly not one of them. The third is #354's: a base
// that resolves and stands, but is the local branch, behind origin's copy
// -- which the list therefore offers directly under it (#361).
func TestAssembledForm_RememberedBase(t *testing.T) {
	const cwd = "/home/zvi/Projects/herdr-draft"
	for _, tc := range []struct {
		name, base string
		refs       []string
	}{
		{"dropped", "gone-branch", []string{"main", "release/1.4"}},
		{"offered", "release/1.2", []string{"main", "release/1.4"}},
		{"behind", "main", []string{"main", "origin/main", "release/1.4"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			git := newFakeGit()
			git.listBranchesResult = tc.refs
			git.currentBranchResult = "main"
			git.commits = map[string]string{cwd + " release/1.2": "3d4e5f6", cwd + " main": "0a1b2c3"}
			git.behind = map[string]fakeBehind{cwd + " main": {"origin/main", 38}}
			setup := frameSetup(false)
			setup.Git = git
			setup.Projects = memoryFor(map[string]config.ProjectDefaults{
				cwd: {Worktree: ptrBool(true), Base: tc.base},
			})
			m := newTestModel(t, setup)
			m = pumpAsync(t, m, m.initCmds)
			m.title.SetTitle("fix login redirect loop", false)
			m.form.FocusByID("worktree")
			m.reactToChanges()

			assertAppFrame(t, fmt.Sprintf("assembled-base-%s-%dx%d", tc.name, framePopupW, framePopupH), m, framePopupW, framePopupH)
		})
	}
}

// TestAssembledForm_PickerUnavailable pins a state no frame had: a picker was
// named in config.toml and failed its probe, so the account row has no auto
// row and has to say why. The default is pinned because that is the case the
// reason used to vanish in -- it rode on a verdict keyed on the unpinned "".
func TestAssembledForm_PickerUnavailable(t *testing.T) {
	setup := frameSetup(true)
	setup.PickerUnavailable = pickerProbeReason
	setup.Config.Clauth.Default = "work"

	m := resolveDirCheck(t, newTestModel(t, setup))
	m.form.FocusByID("account")
	m.reactToChanges()

	assertAppFrame(t, "assembled-picker-unavailable-101x30", m, framePopupW, framePopupH)
}

// --- #293: the loading opening state, and every row that says so ----------

// loadingFrameSetup is the popup as the person #293 is about actually
// opens it: an `op read` credential helper, so the key lands after the
// draw; a clauth daemon that is not running, so its status file is stale
// and the CLI is being asked; and a configured picker whose probe rides on
// the opening preview.
//
// frameSetup(true) is the base, so this is the SAME fully-configured form
// every frame beside it renders -- only the three reads are still out.
// Deps.Linear is cleared because the key has not resolved yet; the cache
// stays, because #292's whole point is that it is pickable meanwhile.
func loadingFrameSetup() testSetup {
	setup := frameSetup(true)
	setup.Linear = nil
	setup.LinearResolving = true
	setup.ClauthStatus = clauth.Status{}
	setup.ClauthLoading = true
	setup.Picker = &fakePicker{}
	setup.PickerProbePending = true
	setup.Config.Clauth.Picker = "acct-pick"
	return setup
}

// TestAssembledForm_OpeningLoadingState is TestAssembledForm_OpeningState's
// counterpart for the first frame #293 created: the form drawn before any
// of its three slow reads has answered.
//
// It loops over the same sizes for the same reason that one does (v3 spec
// §12): opening-state × degradation is a product of two axes, and this is
// the state every user with a credential helper sees on every open. The
// `issue` row reads `none` over its cached list, the `account` row reads
// `loading…`, and the panels say what is being waited for.
func TestAssembledForm_OpeningLoadingState(t *testing.T) {
	for _, sz := range frameSizes {
		m := resolveDirCheck(t, newTestModel(t, loadingFrameSetup()))
		m.worktree.SetOn(true)
		m.worktree.SetHeadBranch("main")
		m.worktree.SetBaseItems(1, []string{"main", "release/1.4"})
		m.reactToChanges()
		m.form.FocusByID("title")

		assertAppFrame(t, fmt.Sprintf("assembled-opening-loading-%dx%d", sz.w, sz.h), m, sz.w, sz.h)
	}
}

// The issue panel while the key is out, with and without a cache -- the two
// rows draw-first spec §6's table separates, and the whole of what a person
// with an `op read` helper is looking at while they go and approve it.
func TestAssembledForm_IssueWhileTheKeyIsOut(t *testing.T) {
	for _, tc := range []struct {
		name  string
		cache bool
	}{
		{"waiting", true},
		{"waiting-empty", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setup := loadingFrameSetup()
			if !tc.cache {
				setup.LinearCache = nil
			}
			m := resolveDirCheck(t, newTestModel(t, setup))
			m.form.FocusByID("issue")
			m.reactToChanges()

			assertAppFrame(t, "assembled-issue-"+tc.name+"-101x30", m, framePopupW, framePopupH)
		})
	}
}

// A FIRST run: the key resolved before the draw, there is no cache, and the
// opening fetch is still out. Ruling 10 is what this frame is for -- the
// panel used to say `no assigned issues`, which describes the user's Linear
// queue and is false, because nobody had looked at the queue yet.
func TestAssembledForm_IssueWhileTheFirstFetchIsOut(t *testing.T) {
	setup := frameSetup(true)
	setup.LinearCache = nil
	m := resolveDirCheck(t, newTestModel(t, setup))
	m.form.FocusByID("issue")
	m.reactToChanges()

	assertAppFrame(t, "assembled-issue-fetching-empty-101x30", m, framePopupW, framePopupH)
}

// #292: the key FAILED and the cached list is still pickable, with the
// reason where a failed refresh's already goes. Before this the same state
// was an inert `unavailable` row and the list was discarded.
func TestAssembledForm_LinearKeyFailedOverACache(t *testing.T) {
	m := resolveDirCheck(t, newTestModel(t, loadingFrameSetup()))
	next, _ := m.Update(linearKeyMsg{err: errors.New("resolve linear api key: pass: linear-api-key is not in the password store")})
	m = next.(Model)
	m.form.FocusByID("issue")
	m.reactToChanges()

	assertAppFrame(t, "assembled-linear-key-failed-cached-101x30", m, framePopupW, framePopupH)
}

// The account row loading, focused. It is reached through FocusByID because
// the ring skips it (ruling 8) -- which is the point: this is a panel no
// keystroke can open, so a frame is the only way anyone reads it.
func TestAssembledForm_AccountLoading(t *testing.T) {
	m := resolveDirCheck(t, newTestModel(t, loadingFrameSetup()))
	m.form.FocusByID("account")
	m.reactToChanges()

	assertAppFrame(t, "assembled-account-loading-101x30", m, framePopupW, framePopupH)
}

// §7.3's refusal on a loading row: the one panel whose ORDER is new. The
// refusal takes the status line ahead of `reading clauth profiles…`, and
// the panel still draws no list.
func TestAssembledForm_AccountLoadingRefused(t *testing.T) {
	setup := loadingFrameSetup()
	m := resolveDirCheck(t, newTestModel(t, setup))
	m.title.SetTitle("Fix pagination", false)
	m.prompt.SetValue("do it", false)

	// One ⌃S and one spent budget reach it, through BOTH holds in order:
	// the clauth hold goes first and proceeds (§7.2), recording `auto`
	// because a picker is configured; the probe hold is then reached with
	// the budget already spent, and refuses (§7.3).
	m = spendTheAccountBudget(t, m)
	if m.submitting {
		t.Fatal("the fixture launched instead of refusing")
	}
	m.reactToChanges()

	assertAppFrame(t, "assembled-account-loading-refused-101x30", m, framePopupW, framePopupH)
}

// --- #90: the screen a blocked first-run trust prompt produces -------------

// TestAssembledSubmit_BlockedStartFrame is the state #90 made routine and
// nothing pinned: herdr 0.9.0 detects Claude Code's first-run trust prompt,
// reports the agent `blocked`, and `agent start` refuses -- so on 0.9.0
// every submit into a fresh worktree stopped at step 2, on a session that
// was running fine and one keystroke from ready.
//
// Since #115 the popup WAITS through that instead, so this is no longer the
// ordinary outcome: it is what a `trust_wait_ms = 0` opt-out gets, which
// the fixture reaches by leaving the config's budget unset. The screen is
// still worth pinning -- it is the shape every launch failure takes, and
// the neighbouring unanswered-dialog frame is the same screen arrived at
// the other way.
//
// The frame is the point. It is easy to assert that an error string
// contains the right words and still ship a screen where the popup has
// truncated every one of them away, which is the failure mode this
// project's own frame convention exists for. Driving the real pipeline
// means the words here came out of internal/plan, so a reworded
// explainBlockedStart moves this fixture and a reviewer sees the sentence
// a user will actually read, at the width they will read it.
func TestAssembledSubmit_BlockedStartFrame(t *testing.T) {
	runner := &submitFakeRunner{
		topo:   herdrc.CreatedTopology{WorkspaceID: "ws-1", PaneID: "pane-1"},
		failAt: "AgentStart",
		failErr: codedErr{msg: "herdr agent start fix-login-redirect-loop --kind claude: exit status 1: " +
			`{"error":{"code":"agent_not_ready","message":"agent fix-login-redirect-loop is blocked during startup and is not ready for prompts"},"id":"cli:agent:start"}`, code: herdrc.ErrAgentNotReady},
		readText: "Quick safety check: Is this a project you created or one you trust?\n\n" +
			"❯ No, exit\n  Yes, I trust this folder\n\nEnter to confirm · Esc to cancel\n",
	}
	m := newSubmitTestModel(t, runner, testSetup{Ctx: herdrc.Context{WorkspaceCwd: "/repo"}})
	m = settle(t, m)
	m.title.SetTitle("Fix login redirect loop", false)
	m.prompt.SetValue("Work on ENG-101: Fix login redirect loop\n\nhttps://linear.app/x/ENG-101", true)

	next, cmd := m.Update(form.SubmitMsg{})
	m = next.(Model)
	m, _, done := drainSubmitProgress(t, m, cmd)
	if want := stepRowIndex(t, m.submitSteps, "claude"); done.result.FailedIndex != want {
		t.Fatalf("FailedIndex = %d, want %d (the agent start op): %+v", done.result.FailedIndex, want, done.result)
	}

	m, cleanCmd := m.handleSubmitDone(done)
	if cleanCmd == nil {
		t.Fatal("handleSubmitDone returned no cmd, want the CleanCheck and prompt-save batch")
	}
	// Drive the keep-or-clean gate so the frame is the settled screen rather
	// than one caught mid-flight.
	m, _ = m.handleCleanCheckResult(cleanCheckMsg{
		result:   done.result,
		decision: plan.CleanCheck(context.Background(), m.submitInput, done.result),
	})
	// The recovery path is supplied rather than taken from the real save:
	// t.TempDir's name carries the test's own run-specific suffix, which
	// would make the golden bytes different on every run. That the app
	// actually saves it, and where, is pinned by
	// TestSubmit_UnsentPromptIsSavedForManualPaste; this frame is about
	// what the popup does with a path once it has one.
	m.submitView.SetUnsentPrompt("/state/herdr/zvibaratz.draft/unsent-prompt.txt", nil)

	// Both widths, and the pair is the point. 80x24 is the pessimistic
	// case -- a small terminal, where herdr clamps the popup to the
	// screen -- and its row truncates this instruction mid-word, so the
	// explanation repeats it whole (#395). 101x30 is
	// what the popup ACTUALLY ships at (framePopupW/H: the manifest's
	// 104x32 minus herdr's chrome), and until now no failure screen was
	// pinned there at all, while every form state was. A failed step's
	// message truncated to the popup's column is the one thing only the
	// popup shows, so the width it ships at is the width that most needs
	// a fixture: it is where a reviewer can see whether the half the user
	// ACTS on survives.
	assertAppSubmitFrame(t, "submit-blocked-start-80x24", m, 80, 24)
	assertAppSubmitFrame(t, fmt.Sprintf("submit-blocked-start-%dx%d", framePopupW, framePopupH),
		m, framePopupW, framePopupH)
}

// TestAssembledSubmit_WrongBranchFrame is the screen #198's check adds: herdr
// made the worktree and reported success, and its reply names a branch
// other than the one the form asked for -- git 2.53's answer to a base that
// names a branch only a remote has by its bare name. The base list no
// longer offers such a name, so the popup reaches this only some other way,
// and the frame is what it shows when it does: the step that failed, both
// branches, and the keep-or-remove gate over a checkout that exists.
//
// The gate's decision is the one plan.CleanCheck reaches for this failure
// in a real repository (TestCleanKeepsABranchTheCreateDidNotAskFor): allowed,
// keeping the branch git made. Computing it here would ask git about
// /repo, which is no repository on the machine running the test.
func TestAssembledSubmit_WrongBranchFrame(t *testing.T) {
	runner := &submitFakeRunner{topo: herdrc.CreatedTopology{
		WorkspaceID: "ws-1", TabID: "tab-1", PaneID: "pane-1",
		CheckoutPath: "/worktrees/repo/zvi-fix-login-redirect-loop", Branch: "develop",
	}}
	m := newSubmitTestModel(t, runner, testSetup{Ctx: herdrc.Context{WorkspaceCwd: "/repo"}})
	m = settle(t, m)
	m.title.SetTitle("Fix login redirect loop", false)
	m.worktree.SetGitTarget(true)
	m.worktree.SetOn(true)
	m.worktree.SetBranch("zvi/fix-login-redirect-loop", false)

	next, cmd := m.Update(form.SubmitMsg{})
	m = next.(Model)
	m, _, done := drainSubmitProgress(t, m, cmd)
	if want := stepRowIndex(t, m.submitSteps, "worktree"); done.result.FailedIndex != want {
		t.Fatalf("FailedIndex = %d, want %d (the worktree op): %+v", done.result.FailedIndex, want, done.result)
	}

	m, _ = m.handleSubmitDone(done)
	m, _ = m.handleCleanCheckResult(cleanCheckMsg{
		result:   done.result,
		decision: plan.CleanDecision{Allowed: true, Branch: plan.BranchKept},
	})

	assertAppSubmitFrame(t, "submit-wrong-branch-80x24", m, 80, 24)
	assertAppSubmitFrame(t, fmt.Sprintf("submit-wrong-branch-%dx%d", framePopupW, framePopupH),
		m, framePopupW, framePopupH)
}

// TestAssembledSubmit_EnvrcNoteFrame is the one line the worktree row adds
// about the new checkout's .envrc, caught while the agent is still starting
// -- the moment a user reads it, since a successful popup closes without
// waiting for it. The case shown is the one that asks something of them:
// a checkout whose .envrc is not the main clone's, left blocked.
//
// The words come out of the real pipeline, so it needs a direnv on PATH:
// any will do, since the script stops at the comparison -- /repo is no
// repository here, and has no .envrc to be the same as.
func TestAssembledSubmit_EnvrcNoteFrame(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "direnv"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	checkout := t.TempDir()
	if err := os.WriteFile(filepath.Join(checkout, ".envrc"), []byte("export CHANGED=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runner := &submitFakeRunner{topo: herdrc.CreatedTopology{
		WorkspaceID: "ws-1", TabID: "tab-1", PaneID: "pane-1",
		CheckoutPath: checkout, Branch: "zvi/fix-login-redirect-loop",
	}}
	m := newSubmitTestModel(t, runner, testSetup{Ctx: herdrc.Context{WorkspaceCwd: "/repo"}})
	m = settle(t, m)
	m.title.SetTitle("Fix login redirect loop", false)
	m.worktree.SetGitTarget(true)
	m.worktree.SetOn(true)
	m.worktree.SetBranch("zvi/fix-login-redirect-loop", false)

	next, cmd := m.Update(form.SubmitMsg{})
	m = next.(Model)
	worktreeRow := stepRowIndex(t, m.submitSteps, "worktree")
	m, resume := drainSubmitProgressUntil(t, m, cmd, func(p plan.Progress) bool {
		return p.Index == worktreeRow && p.State == plan.StepDone
	})

	assertAppSubmitFrame(t, "submit-envrc-note-80x24", m, 80, 24)
	assertAppSubmitFrame(t, fmt.Sprintf("submit-envrc-note-%dx%d", framePopupW, framePopupH),
		m, framePopupW, framePopupH)

	m, _, done := drainSubmitProgress(t, m, resume)
	if done.result.FailedIndex != -1 {
		t.Fatalf("FailedIndex = %d, want -1: a blocked .envrc fails nothing: %+v", done.result.FailedIndex, done.result)
	}
}

// TestAssembledSubmit_WaitingOnTheDialogFrame is the screen #115 adds, and
// it is the one screen in the pipeline that a user can sit and look at for
// minutes: the launch found Claude Code on its first-run trust prompt, so
// the popup has stopped and is waiting for them to answer it in the pane.
//
// Driven through the real plan.Execute against a fake Runner, like the
// blocked-start frame beside it, so the words in the fixture are the words
// internal/plan and internal/form actually emit. Pinned at BOTH widths for
// the reason #112 established: 80x24 is the pessimistic small terminal and
// 101x30 is what the popup ACTUALLY ships at, and the instruction is the
// half the user acts on -- if it truncates mid-word at either, this fixture
// is where a reviewer sees it.
func TestAssembledSubmit_WaitingOnTheDialogFrame(t *testing.T) {
	runner := &submitFakeRunner{
		topo:   herdrc.CreatedTopology{WorkspaceID: "ws-1", PaneID: "pane-1"},
		failAt: "AgentStart",
		failErr: codedErr{msg: "herdr agent start fix-login-redirect-loop --kind claude: exit status 1: " +
			`{"error":{"code":"agent_not_ready","message":"agent fix-login-redirect-loop is blocked during startup and is not ready for prompts"},"id":"cli:agent:start"}`, code: herdrc.ErrAgentNotReady},
		readText: "Quick safety check: Is this a project you created or one you trust?\n\n" +
			"❯ No, exit\n  Yes, I trust this folder\n\nEnter to confirm · Esc to cancel\n",
		dialogClears: true,
	}
	cfg := config.Config{Timeouts: config.TimeoutsConfig{TrustWaitMS: 300000}}
	m := newSubmitTestModel(t, runner, testSetup{Ctx: herdrc.Context{WorkspaceCwd: "/repo"}, Config: cfg})
	m = settle(t, m)
	m.title.SetTitle("Fix login redirect loop", false)
	m.prompt.SetValue("Work on ENG-101: Fix login redirect loop\n\nhttps://linear.app/x/ENG-101", true)

	next, cmd := m.Update(form.SubmitMsg{})
	m = next.(Model)
	m, resume := drainSubmitProgressUntil(t, m, cmd, func(p plan.Progress) bool {
		return p.State == plan.StepWaiting
	})

	assertAppSubmitFrame(t, "submit-waiting-on-dialog-80x24", m, 80, 24)
	assertAppSubmitFrame(t, fmt.Sprintf("submit-waiting-on-dialog-%dx%d", framePopupW, framePopupH),
		m, framePopupW, framePopupH)

	// Draining the rest is not tidiness: it is the assertion that this
	// screen is a WAIT and not a failure. The dialog clears, the pipeline
	// carries on by itself, and the prompt the user composed goes out.
	m, _, done := drainSubmitProgress(t, m, resume)
	if done.result.FailedIndex != -1 {
		t.Fatalf("FailedIndex = %d, want -1: the wait must resolve into a normal submit: %+v",
			done.result.FailedIndex, done.result)
	}
	if done.result.PromptText != "" {
		t.Errorf("PromptText = %q, want empty -- nothing left for the user to paste", done.result.PromptText)
	}
}

// TestAssembledSubmit_UnansweredDialogFrame is #115's fallback, and the
// screen a user gets by walking away: the popup waited the whole
// trust_wait_ms and the dialog is still up, so the run lands on exactly the
// failure it used to land on immediately -- the stack, the reason, the
// saved prompt, the keep-or-remove gate.
//
// It is a DIFFERENT screen from submit-blocked-start beside it, which is
// why it gets its own fixture rather than being assumed identical: the
// error the row carries is now the wait's ("timed out after 5m0s"), not
// herdr's `agent start` envelope, because by then the interesting fact is
// that five minutes passed unanswered.
func TestAssembledSubmit_UnansweredDialogFrame(t *testing.T) {
	runner := &submitFakeRunner{
		topo:   herdrc.CreatedTopology{WorkspaceID: "ws-1", PaneID: "pane-1"},
		failAt: "AgentStart",
		failErr: codedErr{msg: "herdr agent start fix-login-redirect-loop --kind claude: exit status 1: " +
			`{"error":{"code":"agent_not_ready","message":"agent fix-login-redirect-loop is blocked during startup and is not ready for prompts"},"id":"cli:agent:start"}`, code: herdrc.ErrAgentNotReady},
		awaitErr: fmt.Errorf("await detection for pane pane-1: timed out after 5m0s: %w", herdrc.ErrAgentBlocked),
		readText: "Quick safety check: Is this a project you created or one you trust?\n\n" +
			"❯ No, exit\n  Yes, I trust this folder\n\nEnter to confirm · Esc to cancel\n",
	}
	cfg := config.Config{Timeouts: config.TimeoutsConfig{TrustWaitMS: 300000}}
	m := newSubmitTestModel(t, runner, testSetup{Ctx: herdrc.Context{WorkspaceCwd: "/repo"}, Config: cfg})
	m = settle(t, m)
	m.title.SetTitle("Fix login redirect loop", false)
	m.prompt.SetValue("Work on ENG-101: Fix login redirect loop\n\nhttps://linear.app/x/ENG-101", true)

	next, cmd := m.Update(form.SubmitMsg{})
	m = next.(Model)
	m, _, done := drainSubmitProgress(t, m, cmd)
	if want := stepRowIndex(t, m.submitSteps, "claude"); done.result.FailedIndex != want {
		t.Fatalf("FailedIndex = %d, want %d (the launch step): %+v", done.result.FailedIndex, want, done.result)
	}

	m, cleanCmd := m.handleSubmitDone(done)
	if cleanCmd == nil {
		t.Fatal("handleSubmitDone returned no cmd, want the CleanCheck and prompt-save batch")
	}
	m, _ = m.handleCleanCheckResult(cleanCheckMsg{
		result:   done.result,
		decision: plan.CleanCheck(context.Background(), m.submitInput, done.result),
	})
	// Supplied rather than taken from the real save, for the same reason
	// the blocked-start frame supplies it: t.TempDir's name is
	// run-specific and would move the golden bytes every run.
	m.submitView.SetUnsentPrompt("/state/herdr/zvibaratz.draft/unsent-prompt.txt", nil)

	assertAppSubmitFrame(t, "submit-dialog-unanswered-80x24", m, 80, 24)
	assertAppSubmitFrame(t, fmt.Sprintf("submit-dialog-unanswered-%dx%d", framePopupW, framePopupH),
		m, framePopupW, framePopupH)
}

// TestAssembledSubmit_WaitingOnThePromptDialogFrame is the SAME wait, one
// step further down, and it is the one a user actually meets: live on herdr
// 0.9.0 `agent start` usually returns ok with the trust dialog still up, so
// the launch row goes green and the refusal comes from promptIfReady's own
// guard (docs/manual-smoke.md, 2026-09-09).
//
// Worth its own fixture rather than assumed identical to the launch-step
// one: the row that carries `…` is a different row, the rows above it are
// all green, and the footer instruction has to still be there. If a reviewer
// only ever sees the launch-step frame they have not seen the screen that
// actually ships.
func TestAssembledSubmit_WaitingOnThePromptDialogFrame(t *testing.T) {
	runner := &submitFakeRunner{
		topo: herdrc.CreatedTopology{WorkspaceID: "ws-1", PaneID: "pane-1"},
		readText: "Quick safety check: Is this a project you created or one you trust?\n\n" +
			"❯ No, exit\n  Yes, I trust this folder\n\nEnter to confirm · Esc to cancel\n",
		readClearsAfter: 1,
	}
	cfg := config.Config{Timeouts: config.TimeoutsConfig{TrustWaitMS: 300000}}
	m := newSubmitTestModel(t, runner, testSetup{Ctx: herdrc.Context{WorkspaceCwd: "/repo"}, Config: cfg})
	m = settle(t, m)
	m.title.SetTitle("Fix login redirect loop", false)
	m.prompt.SetValue("Work on ENG-101: Fix login redirect loop\n\nhttps://linear.app/x/ENG-101", true)

	next, cmd := m.Update(form.SubmitMsg{})
	m = next.(Model)
	m, resume := drainSubmitProgressUntil(t, m, cmd, func(p plan.Progress) bool {
		return p.State == plan.StepWaiting
	})

	assertAppSubmitFrame(t, "submit-waiting-on-prompt-dialog-80x24", m, 80, 24)
	assertAppSubmitFrame(t, fmt.Sprintf("submit-waiting-on-prompt-dialog-%dx%d", framePopupW, framePopupH),
		m, framePopupW, framePopupH)

	m, _, done := drainSubmitProgress(t, m, resume)
	if done.result.FailedIndex != -1 {
		t.Fatalf("FailedIndex = %d, want -1: the wait must resolve into a delivered prompt: %+v",
			done.result.FailedIndex, done.result)
	}
	if done.result.PromptText != "" {
		t.Errorf("PromptText = %q, want empty -- nothing left for the user to paste", done.result.PromptText)
	}
}

// TestAssembledSubmit_PromptKilledTheAgentFrame is the screen #116 makes
// exist, and the one the defect it fixes did not have.
//
// Everything above the failing row is green -- the worktree, the launch,
// and `agent prompt --wait` itself, which returned ok while the prompt's
// trailing Enter was answering a dialog that painted between the guard's
// read and the send. Before the post-send check there was no screen at
// all: the popup persisted its state and closed over a dead agent, and the
// user's only evidence was a pane they had no reason to look at.
//
// Pinned at both widths for #112's reason, and this message is the one
// that most needs it: it is the longest of the three the prompt step can
// produce, so it is where head-keeping truncation (v2 spec §7) is most
// likely to cut something the user needs. The clause that has to survive
// on the row is the first one -- that the agent stopped answering AS the
// prompt was sent, which is the fact that sends them to the pane. The rest
// is repeated under the rule (#395).
//
// Since #154 the screen also refuses the removal it used to offer. herdr
// had typed the prompt and its Enter into the pane, and "exited" is
// inferred from reads that failed, so delivery is unconfirmed. The
// recovery line says so, and the remove line says why it is unavailable.
func TestAssembledSubmit_PromptKilledTheAgentFrame(t *testing.T) {
	runner := &submitFakeRunner{
		topo: herdrc.CreatedTopology{WorkspaceID: "ws-1", PaneID: "pane-1"},
		postPromptErr: errors.New("herdr agent read pane-1 --source detection --format text: " +
			"exit status 1: no agent detected in pane pane-1"),
	}
	m := newSubmitTestModel(t, runner, testSetup{Ctx: herdrc.Context{WorkspaceCwd: "/repo"}})
	m = settle(t, m)
	m.title.SetTitle("Fix login redirect loop", false)
	m.prompt.SetValue("Work on ENG-101: Fix login redirect loop\n\nhttps://linear.app/x/ENG-101", true)

	next, cmd := m.Update(form.SubmitMsg{})
	m = next.(Model)
	m, _, done := drainSubmitProgress(t, m, cmd)
	if want := stepRowIndex(t, m.submitSteps, "prompt"); done.result.FailedIndex != want {
		t.Fatalf("FailedIndex = %d, want %d (the prompt op): %+v", done.result.FailedIndex, want, done.result)
	}
	if done.result.PromptText == "" {
		t.Fatal("PromptText is empty, want the composed prompt back for a manual paste")
	}

	m, cleanCmd := m.handleSubmitDone(done)
	if cleanCmd == nil {
		t.Fatal("handleSubmitDone returned no cmd, want the CleanCheck and prompt-save batch")
	}
	m, _ = m.handleCleanCheckResult(cleanCheckMsg{
		result:   done.result,
		decision: plan.CleanCheck(context.Background(), m.submitInput, done.result),
	})
	// Supplied rather than taken from the real save, for the same reason
	// the blocked-start frame supplies it: t.TempDir's name is
	// run-specific and would move the golden bytes every run.
	m.submitView.SetUnsentPrompt("/state/herdr/zvibaratz.draft/unsent-prompt.txt", nil)

	assertAppSubmitFrame(t, "submit-prompt-killed-agent-80x24", m, 80, 24)
	assertAppSubmitFrame(t, fmt.Sprintf("submit-prompt-killed-agent-%dx%d", framePopupW, framePopupH),
		m, framePopupW, framePopupH)
}

// TestAssembledSubmit_PromptSwallowedFrame is the killed-agent frame's
// sibling: the same race, with an Enter that chose something that did not
// exit, so the pane after the send is still on a dialog and none of the
// prompt is on it.
//
// No frame pinned this screen until #154 changed it. It used to say "prompt
// not sent" and offer `c remove it`, after herdr had typed the text and an
// Enter into the pane. The screen now has to say three things: answer the
// dialog (the row), delivery is unconfirmed so read before pasting (the
// recovery line), and why remove is unavailable, naming the dialog.
func TestAssembledSubmit_PromptSwallowedFrame(t *testing.T) {
	runner := &submitFakeRunner{
		topo: herdrc.CreatedTopology{WorkspaceID: "ws-1", PaneID: "pane-1"},
		postPromptText: "Quick safety check: Is this a project you created or one you trust?\n\n" +
			"❯ No, exit\n  Yes, I trust this folder\n\nEnter to confirm · Esc to cancel\n",
	}
	m := newSubmitTestModel(t, runner, testSetup{Ctx: herdrc.Context{WorkspaceCwd: "/repo"}})
	m = settle(t, m)
	m.title.SetTitle("Fix login redirect loop", false)
	m.prompt.SetValue("Work on ENG-101: Fix login redirect loop\n\nhttps://linear.app/x/ENG-101", true)

	next, cmd := m.Update(form.SubmitMsg{})
	m = next.(Model)
	m, _, done := drainSubmitProgress(t, m, cmd)
	if want := stepRowIndex(t, m.submitSteps, "prompt"); done.result.FailedIndex != want {
		t.Fatalf("FailedIndex = %d, want %d (the prompt op): %+v", done.result.FailedIndex, want, done.result)
	}
	if !done.result.PromptUnconfirmed {
		t.Fatal("PromptUnconfirmed = false, want true -- herdr accepted the send (#154)")
	}

	m, cleanCmd := m.handleSubmitDone(done)
	if cleanCmd == nil {
		t.Fatal("handleSubmitDone returned no cmd, want the CleanCheck and prompt-save batch")
	}
	m, _ = m.handleCleanCheckResult(cleanCheckMsg{
		result:   done.result,
		decision: plan.CleanCheck(context.Background(), m.submitInput, done.result),
	})
	m.submitView.SetUnsentPrompt("/state/herdr/zvibaratz.draft/unsent-prompt.txt", nil)

	// The popup herdr leaves on a 60x20 terminal: both reasons whole (#395),
	// with the second rule given up for the last line of them.
	assertAppSubmitFrame(t, "submit-prompt-swallowed-57x18", m, 57, 18)
	assertAppSubmitFrame(t, "submit-prompt-swallowed-80x24", m, 80, 24)
	assertAppSubmitFrame(t, fmt.Sprintf("submit-prompt-swallowed-%dx%d", framePopupW, framePopupH),
		m, framePopupW, framePopupH)
}

// stepRowIndex is the index of the submit row labelled label -- the step a
// frame test expects the run to stop on, found by what the row IS rather
// than by where it happened to sit when the test was written. A plan that
// gains an op ahead of it (the tab rename did, until placement spec §15.5
// took it out again) moves the number and not the row.
func stepRowIndex(t *testing.T, steps []form.Step, label string) int {
	t.Helper()
	for i, s := range steps {
		if s.Label == label {
			return i
		}
	}
	t.Fatalf("no %q row in %+v", label, steps)
	return -1
}

// TestAssembledForm_TheBasePartTeachesItsCommitKey pins the footer of the
// one part no frame covered: the base list, with the part cursor on it.
//
// It is worth bytes because the rung is the whole of how #269's key is
// discoverable. ↵ commits the row under the cursor, which at the top of a
// HELD list is the only way to choose it at all -- every arrow and every
// wheel click there is clamped, and #256 will not count a keystroke the
// user could not see land. A key nothing advertises is a key nobody
// presses, so a footer that stops saying it is the defect, not a detail.
//
// Both states, because the rung is conditional and a frame of one proves
// nothing about the other: before a pick (↵ acts, and says so) and after
// one (↵ has nothing to commit and falls through to a plain advance, so
// the footer must stop promising it).
//
// These two frames are also where #281 is visible closing. Until then
// the "before" one read `↵ use HEAD … ↵ create` -- the same glyph
// twice on one line, meaning commit-this-row on the left and create-the-
// session on the right, with the right-hand one false. The button now
// says `⌃S create` here, which is the key that really does create from
// this row, so the ↵ on the line is unambiguous and belongs to the base
// list alone.
func TestAssembledForm_TheBasePartTeachesItsCommitKey(t *testing.T) {
	// A held ref over an empty list: the picker is the single HEAD row,
	// which is the state #269 is about.
	base := func(t *testing.T) Model {
		t.Helper()
		m := fillFrameModel(newAssembledModel(t, true), true)
		m.worktree.SetBaseItems(2, nil)
		m.worktree.SetBase("origin/remote-only")
		m.form.FocusByID("worktree")
		for range 2 { // chips -> branch -> base
			next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
			m = next.(Model)
		}
		return m
	}

	t.Run("before the pick", func(t *testing.T) {
		m := base(t)
		assertAppFrame(t, fmt.Sprintf("assembled-base-part-%dx%d", framePopupW, framePopupH), m, framePopupW, framePopupH)
	})

	t.Run("after the pick", func(t *testing.T) {
		m := base(t)
		next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		m = next.(Model)
		if !m.worktree.BasePicked() {
			t.Fatalf("setup: ↵ did not commit the row")
		}
		assertAppFrame(t, fmt.Sprintf("assembled-base-part-picked-%dx%d", framePopupW, framePopupH), m, framePopupW, framePopupH)
	})
}
