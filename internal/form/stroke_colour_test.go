package form

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ZviBaratz/herdr-draft/internal/theme"
)

// stroke_colour_test.go holds Overlay0 to strokes (#306). Its only floor is
// the rule's 1.6:1, so a word drawn in it can be unreadable: nord drew the
// issue list's identifiers at 1.69:1. A word that is not the main one belongs
// in DimText, whose floor is 3:1 on every ground.
//
// Two tests, because each sees what the other cannot. The frames show what is
// drawn, but only the columns and states some fixture fills. The source shows
// every place that names the colour, but not what a cell holds. Neither lists the columns that hold
// words, so a new column needs no entry here to be noticed.

// isStrokeGlyph reports whether r is a line or a block rather than text:
// Unicode's Box Drawing and Block Elements, which hold every rule, bar and
// scrollbar glyph the form draws.
func isStrokeGlyph(r rune) bool {
	const firstBoxDrawing, lastBlockElement = '─', '▟'
	return r >= firstBoxDrawing && r <= lastBlockElement
}

// glyphsDrawnIn returns the glyphs of one rendered line whose foreground is
// rgb (rgbKey's spelling). Spaces are left out: a space shows no foreground.
func glyphsDrawnIn(line, rgb string) string {
	var drawn strings.Builder
	foregrounds := foregroundPerCell(line)
	cell := 0
	// By whole characters, which is how foregroundPerCell counts cells. The
	// runes of a flag or a joined emoji add up to more cells than it takes.
	for rest := ansi.Strip(line); rest != ""; {
		character, width := ansi.FirstGraphemeCluster(rest, ansi.GraphemeWidth)
		if character != " " && width > 0 && foregrounds[cell] == rgb {
			drawn.WriteString(character)
		}
		cell += width
		rest = rest[len(character):]
	}
	return drawn.String()
}

// A character made of several runes takes the cells it is drawn in, so the
// glyphs after it keep their own colour.
func TestGlyphsDrawnInCountsWholeCharacters(t *testing.T) {
	palette := theme.Default()
	draw := func(c theme.Color, text string) string { return lipgloss.NewStyle().Foreground(c).Render(text) }
	for name, character := range map[string]string{
		"a flag":               string([]rune{0x1f1ee, 0x1f1f1}),
		"a joined emoji":       string([]rune{0x1f469, 0x200d, 0x1f467}),
		"a skin tone":          string([]rune{0x1f44d, 0x1f3fd}),
		"a variation selector": string([]rune{0x26a0, 0xfe0f}),
		"a wide letter":        string(rune(0x65e5)),
	} {
		line := draw(palette.Text, character) + draw(palette.Overlay0, "──") + draw(palette.Text, "word")
		if got := glyphsDrawnIn(line, rgbKey(palette.Overlay0)); got != "──" {
			t.Errorf("after %s: the glyphs in Overlay0 are %q, want %q", name, got, "──")
		}
	}
}

// TestFrames_DrawNoWordInTheStrokeColour reads every golden frame of this
// package and of internal/app. The terminal theme's two frames pass unread:
// its Overlay0 is an ANSI index that DimText shares, and neither frame draws
// them apart.
func TestFrames_DrawNoWordInTheStrokeColour(t *testing.T) {
	palette := theme.Default()
	strokeColour := rgbKey(palette.Overlay0)
	for name, other := range map[string]theme.Color{
		"Text": palette.Text, "DimText": palette.DimText, "Accent": palette.Accent, "Branch": palette.Branch,
		"Success": palette.Success, "Warning": palette.Warning, "Danger": palette.Danger, "Border": palette.Border,
	} {
		if rgbKey(other) == strokeColour {
			t.Fatalf("setup: %s has Overlay0's value, so a frame cannot tell them apart", name)
		}
	}

	strokesSeen := ""
	for _, dir := range []string{"testdata/frames", "../app/testdata/frames"} {
		paths, err := filepath.Glob(filepath.Join(dir, "*.txt"))
		if err != nil || len(paths) == 0 {
			t.Fatalf("no frames in %s (%v)", dir, err)
		}
		for _, path := range paths {
			frame, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			for i, line := range strings.Split(string(frame), "\n") {
				drawn := glyphsDrawnIn(line, strokeColour)
				strokesSeen += drawn
				if text := strings.Map(dropStrokeGlyph, drawn); text != "" {
					t.Errorf("%s line %d draws %q in Overlay0, which has no floor for text; use widgets.ToneDim: %q",
						path, i+1, text, ansi.Strip(line))
				}
			}
		}
	}
	for _, stroke := range []string{"─", gaugeEmptyBlock, gaugeFilledBlock} {
		if !strings.Contains(strokesSeen, stroke) {
			t.Errorf("no frame draws %q in Overlay0, so this test may be reading the wrong colour", stroke)
		}
	}
}

// dropStrokeGlyph is the strings.Map function that removes strokes.
func dropStrokeGlyph(r rune) rune {
	if isStrokeGlyph(r) {
		return -1
	}
	return r
}

// TestStrokeColourIsNamedByStrokesAlone finds every place outside the tests
// that reads Overlay0, or the tone that resolves to it, by name, and compares
// them with the strokes the form draws and what internal/theme does with each
// of its fields. A new one fails here whether or not a frame draws it.
func TestStrokeColourIsNamedByStrokesAlone(t *testing.T) {
	want := map[string]int{
		"dividerLine: Overlay0":      1, // the rules
		"scrollbarCell: Overlay0":    1, // the thumb
		"accountColumns: ToneStroke": 1, // the gauges
		"color: ToneStroke":          1, // Tone's own mapping, to
		"color: Overlay0":            1, // this field
		"applyOverrideKey: Overlay0": 1, // [palette]'s key
		"toOverrides: Overlay0":      2, // herdr's own key: is it set, and its value
		"fields: Overlay0":           1, // the host-colours walk over the palette
	}
	got := map[string]int{}
	for _, root := range []string{"..", "../../cmd"} {
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			return countStrokeColourUses(path, got)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if maps.Equal(got, want) {
		return
	}
	places := maps.Clone(want)
	maps.Copy(places, got)
	for _, place := range slices.Sorted(maps.Keys(places)) {
		if got[place] != want[place] {
			t.Errorf("%s is named %d times, want %d", place, got[place], want[place])
		}
	}
	t.Error("Overlay0 is for strokes. A column, a badge or any other word wants widgets.ToneDim (DimText). " +
		"For a new rule, bar or scrollbar, or a function that was renamed or split, change the list in this test.")
}

// countStrokeColourUses adds to uses each place in the file at path that names
// the stroke colour, keyed by the function it is in, or by the file when it is
// in none. What only declares or fills in the name is left out: the tone's
// constant, a struct's field, and the key of a struct literal, which is how
// internal/theme's table gives each theme its value.
func countStrokeColourUses(path string, uses map[string]int) error {
	const field, tone = "Overlay0", "ToneStroke"
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
	if err != nil {
		return err
	}
	for _, decl := range file.Decls {
		where := path
		if function, ok := decl.(*ast.FuncDecl); ok {
			where = function.Name.Name
		}
		notAUse := map[*ast.Ident]bool{}
		// Inspect visits a node before its children, so a declared name is in
		// notAUse by the time the walk reaches it.
		ast.Inspect(decl, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.ValueSpec:
				for _, name := range n.Names {
					notAUse[name] = true
				}
			case *ast.Field:
				for _, name := range n.Names {
					notAUse[name] = true
				}
			case *ast.KeyValueExpr:
				// The field alone: a map keyed by the tone does use it.
				if key, ok := n.Key.(*ast.Ident); ok && key.Name == field {
					notAUse[key] = true
				}
			case *ast.Ident:
				if (n.Name == field || n.Name == tone) && !notAUse[n] {
					uses[where+": "+n.Name]++
				}
			}
			return true
		})
	}
	return nil
}
