package form

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ZviBaratz/herdr-draft/internal/theme"
)

// The popup's own size and the 80x24 terminal, the two #150 was chosen at.
const (
	popupWidth     = 101
	popupHeight    = 30
	terminalWidth  = 80
	terminalHeight = 24
)

// numberedWords is one paragraph, with no line break in it, whose every word
// is different, so a test can name the word that is missing from a screen.
func numberedWords(count int) []string {
	words := make([]string, count)
	for i := range words {
		words[i] = fmt.Sprintf("word%03d", i+1)
	}
	return words
}

// missingWords is the words that are not on screen.
func missingWords(screen string, words []string) []string {
	var missing []string
	for _, word := range words {
		if !strings.Contains(screen, word) {
			missing = append(missing, word)
		}
	}
	return missing
}

// wordsInNineRows wraps to nine rows at the popup's width: eight-cell words,
// twelve to a 97-cell row. Nine is past the five text rows the panel's floor
// gives and inside the thirteen its region has.
const wordsInNineRows = 9 * 12

// TestPromptPanel_ShowsALongParagraphWhole is #150: a prompt that is one
// paragraph has no line breaks to count however long it is, so a panel sized
// by line breaks stayed at its floor and scrolled the text above rows it left
// blank.
//
// The 80-column size is what holds the form to asking PanelRowsAt. There the
// paragraph takes twelve rows, two more than the panel would give it if
// the form asked the width-free PanelRows, and at the popup's width the two
// answers are the same.
func TestPromptPanel_ShowsALongParagraphWhole(t *testing.T) {
	for _, size := range []struct{ w, h int }{{popupWidth, popupHeight}, {terminalWidth, terminalHeight}} {
		t.Run(fmt.Sprintf("%dx%d", size.w, size.h), func(t *testing.T) {
			words := numberedWords(wordsInNineRows)
			f := NewPromptField(theme.Default())
			f.SetValue(strings.Join(words, " "), false)
			m := fieldFrame(theme.Default(), f)

			screen := ansi.Strip(m.ViewAt(size.w, size.h))
			if missing := missingWords(screen, words); len(missing) > 0 {
				t.Errorf("%d of %d words are not on screen, from %s to %s, though the panel has the rows:\n%s",
					len(missing), len(words), missing[0], missing[len(missing)-1], screen)
			}
		})
	}
}

// widthRecordingSection is a widthSizedPanel that remembers the width of each
// question the form asked it.
type widthRecordingSection struct {
	*stubSection
	countedAt, drawnAt []int
}

func (s *widthRecordingSection) PanelRowsAt(w int) int {
	s.countedAt = append(s.countedAt, w)
	return s.PanelRows()
}

func (s *widthRecordingSection) Panel(w, h int) string {
	s.drawnAt = append(s.drawnAt, w)
	return s.stubSection.Panel(w, h)
}

// TestRenderPanelRegion_CountsAtTheWidthItDrawsAt holds the form to one width
// for both questions. The prompt usually does not show a count made a cell
// off: ordinary text then wraps to the same rows or to one more, which its
// spare row takes up. Long words can make it more than one.
func TestRenderPanelRegion_CountsAtTheWidthItDrawsAt(t *testing.T) {
	for _, size := range []struct{ w, h int }{{popupWidth, popupHeight}, {terminalWidth, terminalHeight}} {
		s := &widthRecordingSection{stubSection: newStub("prompt")}
		s.panelLines = []string{"one line of panel"}
		fieldFrame(theme.Default(), s).ViewAt(size.w, size.h)

		if len(s.countedAt) != 1 || len(s.drawnAt) != 1 {
			t.Fatalf("%dx%d: counted at widths %v and drew at widths %v, want one of each for one draw", size.w, size.h, s.countedAt, s.drawnAt)
		}
		if s.countedAt[0] != s.drawnAt[0] {
			t.Errorf("%dx%d: counted the panel's rows at width %d and drew it at %d", size.w, size.h, s.countedAt[0], s.drawnAt[0])
		}
	}
}

// TestPromptPanel_ShowsAPastedParagraphWhole is the same paragraph arriving
// the way a user's does. A paste is handled at the height the panel had
// BEFORE it, so the textarea scrolls to its cursor first and the panel grows
// second; unless that scroll is undone the tall panel shows the paragraph's
// last rows over blank ones.
func TestPromptPanel_ShowsAPastedParagraphWhole(t *testing.T) {
	words := numberedWords(wordsInNineRows)
	m := fieldFrame(theme.Default(), NewPromptField(theme.Default()))
	m.ViewAt(popupWidth, popupHeight)

	next, _ := m.Update(tea.PasteMsg{Content: strings.Join(words, " ")})
	m = next.(Model)

	screen := ansi.Strip(m.ViewAt(popupWidth, popupHeight))
	if missing := missingWords(screen, words); len(missing) > 0 {
		t.Errorf("%d of %d words are not on screen after the paste, from %s to %s:\n%s",
			len(missing), len(words), missing[0], missing[len(missing)-1], screen)
	}
}

// TestPromptField_PanelRowsAtLeavesOneRowUnderTheText holds the height the
// field asks for to the panel it then draws, at every width from a narrow
// terminal's to one past promptPanelMaxWidth: the last line of the text is on
// the last row but one. A count made at any width but Panel's own would put
// it elsewhere.
//
// The text ends in a short line of its own because a paragraph that fills its
// last row is followed by an empty one for the cursor, which on this screen
// looks like the spare row.
func TestPromptField_PanelRowsAtLeavesOneRowUnderTheText(t *testing.T) {
	const lastLine = "end"
	f := NewPromptField(theme.Default())
	f.SetValue(strings.Join(numberedWords(70), " ")+"\n"+lastLine, false)

	for w := 45; w <= gutterWidth+promptPanelMaxWidth+60; w++ {
		rows := f.PanelRowsAt(w)
		if rows <= promptPanelMinRows || rows >= promptPanelMaxRows {
			t.Fatalf("test setup: PanelRowsAt(%d) = %d is at a bound, so it says nothing about the text", w, rows)
		}
		lastTextRow := rows - 1 - promptPanelSpareRows
		lines := strings.Split(f.Panel(w, rows), "\n")
		if got := panelLineText(lines[lastTextRow]); got != lastLine {
			t.Errorf("Panel(%d, %d) row %d = %q, want %q, the last line of the text", w, rows, lastTextRow, got, lastLine)
		}
	}
}

// TestPromptPanel_HeightDoesNotFollowTheCursor walks the cursor over a
// wrapped prompt and back, and asks for the same height at every step.
func TestPromptPanel_HeightDoesNotFollowTheCursor(t *testing.T) {
	f := NewPromptField(theme.Default())
	f.SetValue(strings.Join(numberedWords(wordsInNineRows), " "), false)
	m := fieldFrame(theme.Default(), f)
	m.ViewAt(popupWidth, popupHeight)
	want := f.PanelRowsAt(popupWidth)

	walk := []tea.KeyPressMsg{
		{Code: tea.KeyUp}, {Code: tea.KeyUp}, {Code: tea.KeyHome}, {Code: tea.KeyLeft},
		{Code: tea.KeyDown}, {Code: tea.KeyEnd}, {Code: tea.KeyRight},
	}
	for _, k := range walk {
		next, _ := m.Update(k)
		m = next.(Model)
		m.ViewAt(popupWidth, popupHeight)
		if got := f.PanelRowsAt(popupWidth); got != want {
			t.Fatalf("PanelRowsAt(%d) = %d after %s, want the %d it was", popupWidth, got, k.String(), want)
		}
	}
}

// TestPromptPanel_TypingMovesNothingAroundThePanel adds to a paragraph one
// word at a time, from an empty prompt to one that scrolls, at both sizes. The
// rows outside the panel hold still (panelCapRows' comment in rowlayout.go
// says why), and the word just added is always on screen.
func TestPromptPanel_TypingMovesNothingAroundThePanel(t *testing.T) {
	for _, size := range []struct{ w, h int }{{popupWidth, popupHeight}, {terminalWidth, terminalHeight}} {
		t.Run(fmt.Sprintf("%dx%d", size.w, size.h), func(t *testing.T) {
			f := NewPromptField(theme.Default())
			m := fieldFrame(theme.Default(), f)
			fixed := ruleAndFooterRows(m.ViewAt(size.w, size.h))

			for _, word := range numberedWords(220) {
				next, _ := m.Update(tea.PasteMsg{Content: word + " "})
				m = next.(Model)
				screen := ansi.Strip(m.ViewAt(size.w, size.h))
				if got := ruleAndFooterRows(screen); got != fixed {
					t.Fatalf("after %s the rules, chips and footer are on rows %s, want %s:\n%s", word, got, fixed, screen)
				}
				if !strings.Contains(screen, word) {
					t.Fatalf("%s was just added and is not on screen:\n%s", word, screen)
				}
			}
			if got := f.PanelRowsAt(size.w); got != promptPanelMaxRows {
				t.Fatalf("test setup: the prompt ended %d rows tall, want it past every region, at %d", got, promptPanelMaxRows)
			}
		})
	}
}

// ruleAndFooterRows names the screen rows of everything that frames the
// prompt's text: the three rules, the keep · reap line and the footer.
func ruleAndFooterRows(screen string) string {
	var rows []string
	for i, line := range strings.Split(ansi.Strip(screen), "\n") {
		switch {
		case strings.Contains(line, "────"):
			rows = append(rows, fmt.Sprintf("rule:%d", i))
		case strings.Contains(line, "keep · reap"):
			rows = append(rows, fmt.Sprintf("chips:%d", i))
		case strings.Contains(line, "esc cancel"):
			rows = append(rows, fmt.Sprintf("footer:%d", i))
		}
	}
	return strings.Join(rows, " ")
}
