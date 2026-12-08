package form

import (
	"maps"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/ZviBaratz/herdr-draft/internal/theme"
)

// These pin the setters a suggestion needs, and the "changed by hand" each
// field reports beside them (#417, suggest spec §10.1).

func TestDirField_SetValue(t *testing.T) {
	d := NewDirField(theme.Default())
	d.SetCandidates(1, []string{"/a", "/b", "/c"})

	if !d.SetValue("/b") || d.Value() != "/b" {
		t.Errorf("SetValue(/b) left the row on %q", d.Value())
	}
	if d.SetValue("/elsewhere") || d.Value() != "/b" {
		t.Errorf("a path nobody offered moved the row to %q", d.Value())
	}
	if d.Moved() {
		t.Error("the app's own moves were reported as the user's")
	}
}

func TestDirField_MovedIsTheUsersOwnInput(t *testing.T) {
	tests := []struct {
		name  string
		input func(*DirField)
		want  bool
	}{
		{"an arrow that moves", func(d *DirField) { d.Update(tea.KeyPressMsg{Code: tea.KeyDown}) }, true},
		{"an arrow clamped at the top", func(d *DirField) { d.Update(tea.KeyPressMsg{Code: tea.KeyUp}) }, false},
		{"the wheel", func(d *DirField) { d.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown}) }, true},
		{"typing that moves the selection", func(d *DirField) { typeInto(d, "proj/two") }, true},
		{"typing that does not", func(d *DirField) { typeInto(d, "proj") }, false},
		{"a path completed with ⇥", func(d *DirField) {
			typeInto(d, "/proj/t")
			d.SetValue("/proj/t")
			d.moved = false // Typing it moved the row. The completion is the subject.
			if !d.Complete() {
				panic("setup: there was nothing to complete")
			}
		}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := NewDirField(theme.Default())
			d.SetCandidates(1, []string{"/proj/one", "/proj/two"})
			d.Focus()
			tc.input(d)
			if got := d.Moved(); got != tc.want {
				t.Errorf("Moved() = %v on %q, want %v", got, d.Value(), tc.want)
			}
		})
	}
}

func TestOptionsField_SetValue(t *testing.T) {
	f := newClaudeOptions(t, map[string]string{"model": "opus[1m]"})
	set := func(name, value string) bool {
		_, held := f.SetValue("claude", name, value)
		return held
	}
	if !set("model", "sonnet") || !set("effort", "high") {
		t.Fatal("an offered value was refused")
	}
	if want := map[string]string{"model": "sonnet", "effort": "high"}; !maps.Equal(f.Values(), want) {
		t.Errorf("Values() = %v, want %v", f.Values(), want)
	}
	// Back to what config.toml seeded: a name behind `other`, and no flag.
	if !set("model", "opus[1m]") || !set("effort", "") {
		t.Fatal("the seeded values were refused")
	}
	if want := map[string]string{"model": "opus[1m]"}; !maps.Equal(f.Values(), want) {
		t.Errorf("Values() = %v, want the seed %v", f.Values(), want)
	}
	if set("effort", "enormous") || set("no such option", "high") {
		t.Error("a value the option cannot hold was reported as held")
	}
	if f.Touched("claude", "model") || f.Touched("claude", "effort") {
		t.Error("the app's own choices were reported as the user's")
	}
}

// TestOptionsField_SetValueReachesAKindOffScreen: a choice made for claude is
// taken back while the row shows codex.
func TestOptionsField_SetValueReachesAKindOffScreen(t *testing.T) {
	f := newClaudeOptions(t, nil)
	f.SetValue("claude", "model", "opus")
	f.SetKind("codex", KindOptions{})
	if _, held := f.SetValue("claude", "model", ""); !held {
		t.Fatal("claude's model could not be set while codex is on screen")
	}
	if got := f.ValuesOf("claude"); len(got) != 0 {
		t.Errorf("claude's options = %v, want none", got)
	}
	if got := f.ValuesOf("a kind never shown"); got != nil {
		t.Errorf("a kind this popup has not shown has options %v", got)
	}
}

// TestOptionsField_SetValueKeepsTheCursorsPart: closing the model's name part
// renumbers the parts under it, and the next ←→ must still reach the option
// the user was on.
func TestOptionsField_SetValueKeepsTheCursorsPart(t *testing.T) {
	tests := []struct {
		name  string
		downs int
		want  optionsPart
	}{
		{"on the effort, below the part that closes", 2, optionsPart{line: 1}},
		{"on the name part that closes", 1, optionsPart{line: 0}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := newClaudeOptions(t, map[string]string{"model": "opus[1m]"})
			f.Focus()
			for range tc.downs {
				f.Update(tea.KeyPressMsg{Code: tea.KeyDown})
			}
			f.SetValue("claude", "model", "sonnet")
			if got, _ := f.current(); got != tc.want {
				t.Errorf("the cursor is on %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestOptionsField_TouchedIsPerOption(t *testing.T) {
	down, right := tea.KeyPressMsg{Code: tea.KeyDown}, tea.KeyPressMsg{Code: tea.KeyRight}
	tests := []struct {
		name string
		keys []tea.KeyPressMsg
		want string
	}{
		{"the cursor alone", []tea.KeyPressMsg{down, down}, ""},
		{"the model", []tea.KeyPressMsg{right}, "model"},
		{"the model, and back", []tea.KeyPressMsg{right, {Code: tea.KeyLeft}}, "model"},
		// Left of the no-flag chip is `other`, which sends nothing while its
		// name is empty: a choice no diff of the values could see.
		{"the model, to an empty other", []tea.KeyPressMsg{{Code: tea.KeyLeft}}, "model"},
		{"the effort", []tea.KeyPressMsg{down, right}, "effort"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := newClaudeOptions(t, nil)
			f.Focus()
			for _, k := range tc.keys {
				f.Update(k)
			}
			for _, name := range []string{"model", "effort"} {
				if got := f.Touched("claude", name); got != (name == tc.want) {
					t.Errorf("Touched(%s) = %v", name, got)
				}
			}
		})
	}
}

// TestTitleField_PutBack: undo gives back the text and whether it had been
// typed in, so a seed is refused afterwards exactly when it was before.
func TestTitleField_PutBack(t *testing.T) {
	for _, touched := range []bool{true, false} {
		f := NewTitleField(theme.Default())
		f.SetTitle("a suggestion", false)
		f.PutBack("", touched)
		if f.Value() != "" || f.Touched() != touched {
			t.Errorf("PutBack left %q, touched %v; want an empty title, touched %v", f.Value(), f.Touched(), touched)
		}
	}
}

// TestTitleField_SetTitleMarksACollision: the mark follows the title whoever
// set it, and goes with it.
func TestTitleField_SetTitleMarksACollision(t *testing.T) {
	f := NewTitleField(theme.Default())
	f.SetSessions(sampleSessions())
	f.SetTitle(sampleSessions()[0].Label, false)
	if got := markedSessionRows(f); len(got) != 1 {
		t.Errorf("%d sessions are marked for a title one of them has, want 1", len(got))
	}
	f.PutBack("", false)
	if got := markedSessionRows(f); len(got) != 0 {
		t.Errorf("%v is still marked after the title went", got)
	}
}

// TestWorktreeField_RestoreBase covers a round trip through another project's
// base, from each state the base part can be in.
func TestWorktreeField_RestoreBase(t *testing.T) {
	tests := []struct {
		name  string
		setUp func(*WorktreeField)
	}{
		{"nothing known", func(*WorktreeField) {}},
		{"HEAD of a listed project", func(w *WorktreeField) { w.SetBaseItems(1, []string{"main", "develop"}) }},
		{"a listed base", func(w *WorktreeField) {
			w.SetBaseItems(1, []string{"main", "develop"})
			w.SetBase("develop")
		}},
		{"an offered base", func(w *WorktreeField) {
			w.SetBaseItems(1, []string{"main"})
			w.OfferBase("v1.0")
			w.SetBase("v1.0")
		}},
		{"a base held for its list", func(w *WorktreeField) { w.SetBase("release") }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := NewWorktreeField(theme.Default())
			w.SetGitTarget(true)
			turnOn(w)
			w.SetHeadBranch("trunk")
			tc.setUp(w)
			state, row, panel := w.BaseState(), w.Row(60), w.Panel(60, 12)
			base, requested := w.Base(), w.RequestedBase()

			w.RestoreBase(2, BaseState{})
			if w.Base() != "" || w.RequestedBase() != "" || w.HeadBranch() != "" || w.base.Len() != 1 {
				t.Fatalf("the zero state left base %q, held %q, head %q and %d rows", w.Base(), w.RequestedBase(), w.HeadBranch(), w.base.Len())
			}
			w.SetBaseItems(3, []string{"one", "two", "three"})
			w.SetBase("not listed here")

			w.RestoreBase(4, state)
			if w.Base() != base || w.RequestedBase() != requested {
				t.Errorf("base %q, requested %q; want %q and %q", w.Base(), w.RequestedBase(), base, requested)
			}
			if w.Row(60) != row || w.Panel(60, 12) != panel {
				t.Error("the restored row and panel do not read as they did")
			}
			if w.BasePicked() {
				t.Error("a restored base was reported as the user's pick")
			}
		})
	}
}
