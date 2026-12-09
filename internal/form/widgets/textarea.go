// PromptArea is an independent implementation, written directly against
// charm.land/bubbles/v2's textarea package (its exported API and doc
// comments, read from the actual module source -- v2.1.1 when this was
// written, re-read at v2.2.1 under
// $GOPATH/pkg/mod/charm.land/bubbles/v2@v2.2.1/textarea/textarea.go) and
// spec §6 item 8 -- it is NOT derived from atrium
// (github.com/ZviBaratz/atrium). Atrium's own textInput.go
// (ui/overlay/textInput.go), the file that would be the natural porting
// source for a prompt/title text widget, is explicitly NOT on the audited
// clean-file list (spec §14: only 118 of 172 surviving lines are
// Zvi-authored; 54 are third-party) and was never opened while writing
// this file, per the task-15 brief's provenance guardrail. Only
// textInput_keys.go (ported into ../keys.go, a different package) was read
// from Atrium for this task.
//
// PromptArea wraps a single bubbles/v2 textarea.Model: a fixed-height (4
// rows preferred, 1 row floor -- PromptAreaPreferredRows/PromptAreaMinRows,
// spec §6 item 8), width-laddered-placeholder text field. Like Picker and
// ChipRow (picker.go, chiprow.go), it owns its business state (the
// textarea's content, cursor, and focus) but takes width fresh on every
// View call rather than caching it -- the same "no global renderer state"
// convention, and colors come from an injected theme.Palette rather than
// any hardcoded style, for the same reason those two widgets do it (see
// the package doc).
//
// Grammar boundary: this file has no opinion on what a keypress *means* --
// that is ../keys.go's job (MapKey). PromptArea only exposes the primitives
// a caller needs to act on a KeyAction once decided: Update forwards
// anything the grammar layer reports as ActionNone (not part of the
// grammar) straight to the wrapped textarea.Model's own editing behavior
// (typing, arrow movement, word-delete, ...), and InsertNewline is the
// explicit hook for ActionNewline (⌃J/⇧↵/⌥↵ in the prompt zone). This
// split matters concretely for Enter: bubbles/v2 textarea's own
// DefaultKeyMap binds a bare "enter" (and "ctrl+m") to InsertNewline
// (verified directly against DefaultKeyMap in the vendored source, not
// assumed) -- so a caller MUST route every keypress through MapKey first
// and never forward a raw Enter to Update, or the grammar's "bare Enter in
// the prompt zone advances" rule (spec §6) would be silently defeated by
// the widget swallowing it as a newline first. See
// TestPromptArea_RawUpdateEnterInsertsNewline for a pinned demonstration.
package widgets

import (
	"image/color"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/ZviBaratz/herdr-draft/internal/theme"
)

const (
	// PromptAreaPreferredRows is PromptArea's preferred height (spec §6
	// item 8: "optional textarea (4 rows preferred, 1 floor)"). A freshly
	// constructed PromptArea starts at this height; task 16's form
	// degradation ladder may shrink it via SetRows as the popup gets
	// tight on vertical space.
	PromptAreaPreferredRows = 4
	// PromptAreaMinRows is the shortest height SetRows will ever apply --
	// the prompt field is optional and may shrink, but per spec §6 it is
	// never fully hidden the way a field whose precondition goes false
	// mid-session goes present-but-inert instead of absent.
	PromptAreaMinRows = 1
)

// PromptArea is herdr-draft's prompt textarea field (spec §6 item 8),
// wrapping charm.land/bubbles/v2's textarea.Model. Unlike Picker/ChipRow,
// it has no stored palette field: their styles are recomputed from it on
// every View call, but PromptArea's palette-derived textarea.Styles are
// baked into ta once at construction (see NewPromptArea/paletteStyles) and
// read back out of ta itself thereafter, so there is nothing left in this
// struct that would ever consult a stored palette again.
//
// That is what makes this widget's SetPalette (#347) different in kind from
// Picker's and ChipRow's, which is worth knowing before reading it: theirs
// store a new palette for the next View to recompute from, and nothing
// more. This one has to re-bake, because ta already holds styles built from
// the old palette and no later View will rebuild them. It is also the
// reason the setter cannot be complete on its own -- the fill is the
// caller's (SetFill), so a caller repainting this widget does both, exactly
// as it did at construction.
type PromptArea struct {
	ta   textarea.Model
	rows int

	// ladder holds the placeholder candidates SetPlaceholderLadder was
	// last given, ordered by nothing in particular -- selectPlaceholder
	// picks the widest-fitting one by measured width on every View call,
	// not by ladder order, so a caller does not have to pre-sort it (see
	// selectPlaceholder's doc).
	ladder []string

	// fill is the background View paints across each of its rows, or nil
	// for the unfilled block this widget rendered before v3 spec §8.7.
	// It is nil by default and set only through SetFill; see SetFill for
	// why the opt-in is the point.
	fill color.Color
}

// NewPromptArea returns an empty, blurred PromptArea at
// PromptAreaPreferredRows, styled from palette. Colors are applied once
// here, matching Picker/ChipRow's injected-palette idiom.
//
// Until #347 this doc said no SetPalette setter existed on any of the three
// widgets, and that a form wanting to react to a palette change "would need
// to reconstruct the widget". All three have one now, and
// reconstruction is what it exists to avoid: a PromptArea holds the prompt
// the user has typed. Spec §16 item 8 -- reading herdr THEME changes live
// -- is untouched by it and still out of scope; what changed is that the
// startup palette can now arrive a few milliseconds after the widget does.
func NewPromptArea(palette theme.Palette) *PromptArea {
	ta := newUndecoratedTextarea()
	ta.SetStyles(paletteStyles(palette))
	ta.SetHeight(PromptAreaPreferredRows)
	disableSelection(&ta.KeyMap)

	return &PromptArea{
		ta:   ta,
		rows: PromptAreaPreferredRows,
	}
}

// newUndecoratedTextarea returns a textarea that gives its text every cell
// of the width it is set to. NewPromptArea draws with one and WrappedRows
// measures with another, so the two cannot wrap at different widths.
func newUndecoratedTextarea() textarea.Model {
	ta := textarea.New()
	// No left-hand prompt glyph and no line-number gutter: both consume
	// width computed into textarea's own reservedInner (see SetWidth in
	// the vendored source), which would make the width this widget's
	// caller passes to View not match the width available for placeholder
	// text 1:1. Zeroing both keeps View(width)'s effective typing/
	// placeholder width equal to width itself, so selectPlaceholder's
	// lipgloss.Width(candidate) <= width comparison is exact rather than
	// needing to replicate bubbles' own reserved-width arithmetic here.
	ta.Prompt = ""
	ta.ShowLineNumbers = false
	return ta
}

// disableSelection switches off the text selection bubbles v2.2.0 added to
// textarea's DefaultKeyMap (charmbracelet/bubbles#1029): ⇧ with an arrow,
// ⌃⇧ or ⌥⇧ with ←/→, ⌥⇧F and ⌥⇧B, ⌃G to select everything and ⌃⇧C to copy.
// paletteStyles sets no Selection style, so a selection draws exactly like
// the text around it, and it hides the cursor for as long as it lasts,
// because bubbles draws a selected span in place of the cursor -- yet the
// next key typed, pasted or deleted replaces all of it. Measured on v2.2.1
// with this widget's own styles: ⌃G and then one letter left the prompt
// holding that letter alone, and ⇧↑ and then ⌫ deleted a line, with nothing
// on screen to say either was about to happen.
//
// Disabled, every one of those chords falls through to the textarea's
// default case, which inserts the key's text and so does nothing for a
// chord that carries none -- what each of them did on v2.1.1, which bound
// none of them. Turning selection on is a feature and not part of a
// dependency bump: it needs a Selection style drawn from the palette, with a
// measured contrast floor against the ground it sits on
// (internal/theme/contrast_test.go), and an answer for the cursor it hides.
//
// ⌃G has a second reason to stay off: the form's key grammar binds it to
// asking for a suggestion (suggest spec §9.2, keys.go's MapKey), and it is
// free in every row only because this switches select-all off. Turning
// selection back on would take ⌃G from the prompt, the row it is pressed in
// most.
//
// The word motions v2.2.0 bound in the same release stay on: ⌃←/⌃→ move by
// a word and ⌃⌫/⌃⌦ delete one, the same four chords the title row's
// textinput binds.
func disableSelection(km *textarea.KeyMap) {
	for _, b := range []*key.Binding{
		&km.SelectCharacterForward,
		&km.SelectCharacterBackward,
		&km.SelectWordForward,
		&km.SelectWordBackward,
		&km.SelectLineUp,
		&km.SelectLineDown,
		&km.SelectAll,
		&km.CopySelection,
	} {
		b.SetEnabled(false)
	}
}

// paletteStyles builds a textarea.Styles from palette: Text uses
// palette.Text focused / palette.DimText blurred (dimming on blur mirrors
// bubbles' own DefaultStyles convention), Placeholder is always
// palette.DimText and italic, and the cursor uses palette.Accent. No style
// here sets Background or Width/Height -- backgrounds are the form root's
// job to paint across the whole popup (task 16's brief step 1: "panel bg
// painted explicitly across the full popup area"), and since v3 spec §8.7
// SetFill's, which View applies over the finished block rather than per
// span. §8.7 additionally asks for a Background on CursorLine and
// EndOfBuffer here, to stop bubbles' distinct cursor-line style reading as
// a stripe across that fill. It is not needed and was not added: these
// styles set a Foreground only, so they emit no background code of their
// own and PaintLine's reasserted fill stays in force across every row --
// asserted row by row in the form package's
// TestPromptArea_FillCoversEveryRowIncludingTheCursorLine, which is where a
// future bubbles release that starts emitting one will be caught.
//
// Foreground-only also matches Picker/
// ChipRow's own styles (see picker.go/chiprow.go), and
// bubbles' own StyleState.computedText()/computedPlaceholder()/etc. append
// Inline(true) unconditionally (verified in the vendored source) regardless
// of what a caller-supplied Style sets, so the Task 14 word-wrap-before-
// truncate footgun (widthStyle's doc comment in picker.go) cannot recur
// through a custom Width set here even if one were added later.
func paletteStyles(palette theme.Palette) textarea.Styles {
	placeholder := lipgloss.NewStyle().Foreground(palette.DimText).Italic(true)
	endOfBuffer := lipgloss.NewStyle().Foreground(palette.DimText)

	return textarea.Styles{
		Focused: textarea.StyleState{
			Base:        lipgloss.NewStyle(),
			CursorLine:  lipgloss.NewStyle().Foreground(palette.Text),
			EndOfBuffer: endOfBuffer,
			Placeholder: placeholder,
			Text:        lipgloss.NewStyle().Foreground(palette.Text),
		},
		Blurred: textarea.StyleState{
			Base:        lipgloss.NewStyle(),
			CursorLine:  lipgloss.NewStyle().Foreground(palette.DimText),
			EndOfBuffer: endOfBuffer,
			Placeholder: placeholder,
			Text:        lipgloss.NewStyle().Foreground(palette.DimText),
		},
		Cursor: textarea.CursorStyle{
			Color:      palette.Accent,
			Shape:      tea.CursorBlock,
			Blink:      true,
			BlinkSpeed: 500 * time.Millisecond,
		},
	}
}

// SetFill turns on v3 spec §8.7's input fill, painting bg across every one
// of View's rows so an empty prompt is a visible affordance rather than a
// stretch of panel. Pass theme.Palette.InputFill of the background this
// widget is composed onto -- PanelBG, for the only caller there is.
//
// It is an opt-in rather than a constructor argument, and that is §8.7's own
// call: a filled block four rows tall is visually a great deal heavier than
// a filled line one row tall, so the decision belongs where a reader can see
// it being made rather than inside NewPromptArea where it would arrive as a
// side effect of construction. A PromptArea nobody calls this on renders
// byte-for-byte what it rendered before.
//
// bg == lipgloss.NoColor{} is accepted and paints nothing: PaintLine
// declines that sentinel, so the `terminal` theme's prompt keeps the host
// terminal's own background. nil is the "never opted in" state.
func (p *PromptArea) SetFill(bg color.Color) {
	p.fill = bg
}

// SetPalette re-bakes the textarea's styles from palette. The fill is NOT
// re-derived here: it is the caller's choice of ground (see SetFill), so a
// caller repainting this widget sets both, the same pair it set at
// construction.
func (p *PromptArea) SetPalette(palette theme.Palette) {
	p.ta.SetStyles(paletteStyles(palette))
}

// SetRows sets the textarea's height, flooring at PromptAreaMinRows -- the
// hook task 16's constant-height section budget / degradation ladder
// drives as the popup's available height changes. Never call this with a
// value below PromptAreaMinRows expecting it to stick; it is silently
// raised to the floor instead of panicking or collapsing to zero rows.
func (p *PromptArea) SetRows(rows int) {
	if rows < PromptAreaMinRows {
		rows = PromptAreaMinRows
	}
	p.rows = rows
	p.ta.SetHeight(rows)
}

// SetPlaceholderLadder stores ladder, a set of placeholder strings of
// varying descriptiveness (spec §6 item 8's example: from "Optional --
// sent to the agent once it starts (Enter or Tab to skip)" down to bare
// "Optional"). The actual choice of which one to display happens lazily
// inside View, since width is only ever known there (see the package doc);
// SetPlaceholderLadder itself does no rendering.
func (p *PromptArea) SetPlaceholderLadder(ladder []string) {
	p.ladder = ladder
}

// selectPlaceholder returns the entry in ladder with the greatest rendered
// width that is still <= width, so the caller sees the most descriptive
// placeholder the available space can hold. It does not assume ladder is
// pre-sorted by length in either direction -- every candidate's width is
// measured and compared directly -- so a caller may list entries in
// whatever order reads best in its own source. When nothing fits (width is
// narrower than even the shortest candidate), it falls back to the
// narrowest entry rather than the first or the widest: spec §6's own ladder
// example ends in a bare "Optional" specifically so there is always a
// last-resort entry meant to fit almost any width the form would actually
// budget for this field, and showing the narrowest available text
// overflows the least when even that does not fit. An empty ladder returns
// "".
func selectPlaceholder(ladder []string, width int) string {
	if len(ladder) == 0 {
		return ""
	}

	narrowest := ladder[0]
	narrowestWidth := lipgloss.Width(narrowest)

	var bestFit string
	bestFitWidth := -1 // -1: no candidate has fit yet.

	for _, candidate := range ladder {
		w := lipgloss.Width(candidate)
		if w < narrowestWidth {
			narrowest, narrowestWidth = candidate, w
		}
		if w <= width && w > bestFitWidth {
			bestFit, bestFitWidth = candidate, w
		}
	}

	if bestFitWidth == -1 {
		return narrowest
	}
	return bestFit
}

// View renders the textarea into exactly p.rows lines (PromptAreaPreferredRows
// by default, or whatever SetRows last set), width cells wide. width <= 0
// renders p.rows empty lines rather than panicking or leaving content
// unclipped -- matching Picker.View/ChipRow.View's degenerate-dimension
// contract (see widthStyle's doc comment in picker.go). SetWidth/SetHeight
// are applied fresh on every call (no cached width field), the same
// per-call-dimensions convention Picker and ChipRow use; bubbles' own
// textarea.Model.View already produces a fixed p.rows-line block regardless
// of content length (it pads short content with blank end-of-buffer rows
// and windows longer content through its internal viewport, both verified
// in the vendored source's view()/View() -- see the package doc), so unlike
// Picker/ChipRow this widget does not need its own width/MaxWidth/Inline
// wrapper on top: see paletteStyles' doc comment for why that footgun does
// not apply here.
//
// Once SetFill has been called, each of those lines goes through PaintLine,
// which carries that wrapper anyway -- so a filled block IS clipped and
// padded to exactly width, and an unfilled one is returned untouched, the
// byte-for-byte block this function produced before v3 spec §8.7. The paint
// is per LINE rather than over the joined block because PaintLine reasserts
// the fill after every embedded reset and pads to width, neither of which
// survives a newline.
func (p *PromptArea) View(width int) string {
	if width <= 0 {
		return strings.Join(make([]string, p.rows), "\n")
	}

	p.layOut(width)
	p.ta.Placeholder = selectPlaceholder(p.ladder, width)

	rendered := p.ta.View()
	if p.fill == nil {
		return rendered
	}
	lines := strings.Split(rendered, "\n")
	for i, line := range lines {
		lines[i] = PaintLine(line, width, p.fill)
	}
	return strings.Join(lines, "\n")
}

// layOut gives the textarea its width and its p.rows height, and scrolls it
// back up when it is further down than its text needs, so that no row is
// hidden above while the rows below the text are blank.
//
// It gets there because Update runs at the height of the LAST View. A pasted
// paragraph is inserted into the few rows the panel had for an empty prompt,
// the textarea scrolls down to its cursor, and the caller's SetRows makes
// room for all of it afterwards (#150). Growing the textarea alone does not
// undo the scroll: bubbles pads its content with a screenful of blank rows,
// so to its viewport the old offset is still a valid one.
//
// DynamicHeight is the one exported thing that does. With its minimum and its
// maximum both p.rows it leaves the height alone, and it still caps the
// offset at the text's own last row and then scrolls to the cursor. It is on
// for this call only, because MaxHeight means something else to Update: it is
// also the number of lines past which the textarea's own newline key stops
// working.
func (p *PromptArea) layOut(width int) {
	dynamicHeight, minHeight, maxHeight := p.ta.DynamicHeight, p.ta.MinHeight, p.ta.MaxHeight
	p.ta.DynamicHeight, p.ta.MinHeight, p.ta.MaxHeight = true, p.rows, p.rows
	p.ta.SetWidth(width)
	p.ta.DynamicHeight, p.ta.MinHeight, p.ta.MaxHeight = dynamicHeight, minHeight, maxHeight
}

// WrappedRows is how many rows the text takes when View draws it at width,
// before any scrolling: every logical line's soft-wrapped rows added up,
// including the empty row the textarea opens for its cursor under a line
// that exactly fills the width. An empty text is one row, and so is any text
// at a width View draws nothing at.
//
// The count is the textarea's own. bubbles does not export its wrapping, but
// a textarea with DynamicHeight on sets its height to exactly this number, so
// a second one is given the text and asked. Two things that look simpler are
// wrong. A wrapping function written here would agree with bubbles' at most
// widths and not at all of them. And asking p.ta itself would scroll it:
// DynamicHeight moves the viewport, and nothing exported moves it back.
//
// The second textarea is made for each call rather than kept, because bubbles
// remembers the wrapping of every text a textarea has held, up to ten
// thousand of them, and only a focused Update lowers that limit. A kept one
// would hold a copy of the prompt for every key typed into it.
func (p *PromptArea) WrappedRows(width int) int {
	if width <= 0 {
		return PromptAreaMinRows
	}
	measured := newUndecoratedTextarea()
	measured.DynamicHeight = true
	measured.MaxHeight = 0 // no limit
	measured.SetWidth(width)
	measured.SetValue(p.ta.Value())
	return measured.Height()
}

// Value returns the textarea's current text.
func (p *PromptArea) Value() string {
	return p.ta.Value()
}

// SetValue replaces the textarea's text, e.g. to seed the prompt from a
// Linear issue template (spec §10) or restore a draft.
func (p *PromptArea) SetValue(s string) {
	p.ta.SetValue(s)
}

// InsertNewline inserts a literal newline at the cursor without going
// through Update -- the hook a caller invokes when keys.go's MapKey
// reports ActionNewline (⌃J/⇧↵/⌥↵ in the prompt zone). It bypasses Update
// deliberately: a caller must never forward the originating keypress to
// Update instead (see the package doc's Grammar boundary section for why
// that would be wrong for a bare Enter specifically).
func (p *PromptArea) InsertNewline() {
	p.ta.InsertRune('\n')
}

// ScrollUp moves the cursor up one visual line -- task 21's mouse-wheel
// scroll (wheel up over the focused prompt), delegating to bubbles/v2's
// own textarea.Model.CursorUp (verified exported in the vendored v2.2.1
// source: moves the cursor one visual line up, which also scrolls the
// wrapped textarea's own internal viewport once the cursor leaves the
// visible window -- there is no separate "scroll without moving the
// cursor" primitive on bubbles' own Model, so this, like InsertNewline
// above, bypasses Update rather than synthesizing a keypress).
func (p *PromptArea) ScrollUp() {
	p.ta.CursorUp()
}

// ScrollDown is ScrollUp's opposite (wheel down), delegating to bubbles/
// v2's own textarea.Model.CursorDown.
func (p *PromptArea) ScrollDown() {
	p.ta.CursorDown()
}

// Focus gives the textarea input focus (a blinking cursor, and Update
// starts accepting keystrokes instead of ignoring them) and returns the
// tea.Cmd that starts the cursor's blink loop -- bubbles' own Model.Focus
// contract, passed through unchanged. Unlike Picker/ChipRow (which own no
// bubbletea.Program-visible command at all), PromptArea wraps a widget that
// does, so the caller (task 16's focus ring, moving focus onto this zone)
// needs to fold this into whatever tea.Cmd its own Update returns -- a
// dropped blink command would still function correctly, just render a
// static cursor instead of a blinking one until the next keystroke's own
// Update call incidentally restarts it.
func (p *PromptArea) Focus() tea.Cmd {
	return p.ta.Focus()
}

// Blur removes input focus.
func (p *PromptArea) Blur() {
	p.ta.Blur()
}

// Focused reports whether the textarea currently has input focus.
func (p *PromptArea) Focused() bool {
	return p.ta.Focused()
}

// Update forwards msg to the wrapped textarea.Model, returning whatever
// tea.Cmd it produces (e.g. the cursor blink tick). Callers must only pass
// messages keys.go's MapKey has already classified as ActionNone (not part
// of the form grammar) or as a genuine bubbletea.Model.Update message class
// like tea.PasteMsg the grammar layer never intercepts -- see the package
// doc's Grammar boundary section.
func (p *PromptArea) Update(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	p.ta, cmd = p.ta.Update(msg)
	return cmd
}
