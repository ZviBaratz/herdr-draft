package widgets

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ZviBaratz/herdr-draft/internal/theme"
)

// endOfTextMarker stands in for the space bubbles draws at the start of each
// row past the text, which is what tells an empty row OF the text (a blank
// line, or the cursor's row under a line that fills the width) from a row
// after it. No text below contains it.
const endOfTextMarker = '~'

// firstRowPastTheText is the index of the first row View draws after the
// text's last, which is the number of rows it drew text on, or -1 when the
// text reaches the bottom of the rows given.
func firstRowPastTheText(text string, width, rows int) int {
	p := NewPromptArea(theme.Default())
	p.ta.EndOfBufferCharacter = endOfTextMarker
	p.SetValue(text)
	p.SetRows(rows)
	for i, row := range strings.Split(ansi.Strip(p.View(width)), "\n") {
		if strings.HasPrefix(row, string(endOfTextMarker)) {
			return i
		}
	}
	return -1
}

// TestPromptArea_WrappedRowsIsWhatViewDraws holds the count to the screen over
// every width a panel can have, for the texts a lookalike wrapping function
// would get wrong. The widths are exhaustive because a disagreement shows at
// the one width where a word meets the edge.
func TestPromptArea_WrappedRowsIsWhatViewDraws(t *testing.T) {
	const (
		widestPanel   = 100
		exactFitCells = 40
	)
	for _, tc := range []struct{ name, text string }{
		{"empty", ""},
		{"one word", "word"},
		{"prose", strings.Repeat("the callback sets a cookie ", 8) + "twice"},
		{"a word longer than any width", strings.Repeat("x", 2*widestPanel+7)},
		{"long words among short ones", "see " + strings.Repeat("path/", 25) + " and " + strings.Repeat("y", 63) + " too"},
		{"wide characters", strings.Repeat("漢字", 40)},
		{"wide characters among narrow", strings.Repeat("a漢 字b ", 25)},
		{"emoji", strings.Repeat("ship it 🚀🚀 ", 12)},
		{"combining marks", strings.Repeat("cafe\u0301 ", 20)},
		{"trailing spaces", "fix it" + strings.Repeat(" ", 45)},
		{"only spaces", strings.Repeat(" ", 90)},
		{"runs of spaces", strings.Repeat("a      b ", 15)},
		{"ends exactly at the edge", strings.Repeat("z", exactFitCells)},
		{"words ending exactly at the edge", strings.Repeat("seven77 ", exactFitCells/8) + "seven77 "},
		{"a tab", "a\tb" + strings.Repeat("\tc", 12)},
		{"blank lines", "first\n\n\nlast\n"},
		{"several paragraphs", strings.Repeat(strings.Repeat("word ", 20)+"\n\n", 3)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for width := 1; width <= widestPanel; width++ {
				p := NewPromptArea(theme.Default())
				p.SetValue(tc.text)
				counted := p.WrappedRows(width)
				// One row more than the count: the text ends right above it,
				// or the count is wrong in one direction or the other.
				if drawn := firstRowPastTheText(tc.text, width, counted+1); drawn != counted {
					t.Errorf("WrappedRows(%d) = %d, but View, given a row more, draws the text's end at row %d (-1: not at all)", width, counted, drawn)
				}
			}
		})
	}
}

// TestPromptArea_WrappedRowsAtNoWidth is the degenerate half: View draws
// nothing there, and a caller still has to be told a height.
func TestPromptArea_WrappedRowsAtNoWidth(t *testing.T) {
	p := NewPromptArea(theme.Default())
	p.SetValue("some text")
	for _, width := range []int{0, -3} {
		if got := p.WrappedRows(width); got != PromptAreaMinRows {
			t.Errorf("WrappedRows(%d) = %d, want %d", width, got, PromptAreaMinRows)
		}
	}
}

// TestPromptArea_WrappedRowsLeavesTheScrollAlone pins that counting is only
// counting. The form counts before every draw, so a count that moved the
// viewport would undo the user's scrolling on every frame.
func TestPromptArea_WrappedRowsLeavesTheScrollAlone(t *testing.T) {
	const width, rows = 20, 3
	p := NewPromptArea(theme.Default())
	p.Focus()
	p.SetRows(rows)
	p.View(width)
	p.Update(tea.PasteMsg{Content: "one\ntwo\nthree\nfour\nfive\nsix"})
	p.View(width)
	p.ScrollUp() // the cursor leaves the last row; the view has no need to move
	before := p.View(width)
	if offset := p.ta.ScrollYOffset(); offset != 3 {
		t.Fatalf("test setup: the view is scrolled by %d rows, want 3", offset)
	}

	p.WrappedRows(width)
	p.WrappedRows(width / 2)

	if after := p.View(width); after != before {
		t.Errorf("counting moved the view.\nbefore:\n%s\nafter:\n%s", ansi.Strip(before), ansi.Strip(after))
	}
}

// TestPromptArea_GrowingShowsTheRowsScrolledOffAbove pins layOut's scroll
// back up at each height a pasted text can be given: every row it has room
// for is on screen, down to the last, and it scrolls by exactly the rest.
func TestPromptArea_GrowingShowsTheRowsScrolledOffAbove(t *testing.T) {
	const width, textRows = 20, 6
	for _, tc := range []struct{ rows, wantOffset int }{
		{2, 4}, {4, 2}, {5, 1}, {6, 0}, {7, 0}, {12, 0},
	} {
		p := NewPromptArea(theme.Default())
		p.Focus()
		p.SetRows(1)
		p.View(width)
		p.Update(tea.PasteMsg{Content: "one\ntwo\nthree\nfour\nfive\nsix"})
		if offset := p.ta.ScrollYOffset(); offset != textRows-1 {
			t.Fatalf("test setup: the paste left the view scrolled by %d rows, want %d", offset, textRows-1)
		}

		p.SetRows(tc.rows)
		view := ansi.Strip(p.View(width))

		if got := p.ta.ScrollYOffset(); got != tc.wantOffset {
			t.Errorf("at %d rows the view is scrolled by %d rows, want %d:\n%s", tc.rows, got, tc.wantOffset, view)
		}
		if !strings.Contains(view, "six") {
			t.Errorf("at %d rows the last line, where the cursor is, is not on screen:\n%s", tc.rows, view)
		}
	}
}

// TestPromptArea_ViewLeavesTheLineLimitAlone pins that layOut borrows
// DynamicHeight for one call. Left on, MaxHeight would be the rows on screen,
// and Update refuses its own newline key at that many lines.
func TestPromptArea_ViewLeavesTheLineLimitAlone(t *testing.T) {
	const rows = 2
	p := NewPromptArea(theme.Default())
	p.Focus()
	p.SetRows(rows)
	p.SetValue("one\ntwo")
	p.View(20)

	p.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	if got, want := p.Value(), "one\ntwo\n"; got != want {
		t.Errorf("Value() = %q after a newline past the visible rows, want %q", got, want)
	}
}
