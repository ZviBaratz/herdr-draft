package form

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
// every use, but not what a cell holds. Neither lists the columns that hold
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
	for _, r := range ansi.Strip(line) {
		width := ansi.StringWidth(string(r))
		if r != ' ' && width > 0 && foregrounds[cell] == rgb {
			drawn.WriteRune(r)
		}
		cell += width
	}
	return drawn.String()
}

// TestFrames_DrawNoWordInTheStrokeColour reads every golden frame of this
// package and of internal/app. The terminal theme's frames pass unread: its
// Overlay0 is an ANSI index that DimText shares, and no frame can tell the two
// apart.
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

// TestStrokeColourIsNamedByStrokesAlone finds every use of Overlay0 and of the
// tone that resolves to it, outside internal/theme and the tests, and compares
// them with the strokes the form draws. A new use fails here whether or not a
// frame draws it. If it is a rule, a bar or a scrollbar, add it. If it is a
// column or a badge that holds a word, it wants widgets.ToneDim.
func TestStrokeColourIsNamedByStrokesAlone(t *testing.T) {
	want := map[string]int{
		"dividerLine: Overlay0":      1, // the rules
		"scrollbarCell: Overlay0":    1, // the thumb
		"accountColumns: ToneStroke": 1, // the gauges
		"color: ToneStroke":          1, // Tone's own mapping, to
		"color: Overlay0":            1, // this field
	}
	got := map[string]int{}
	for _, root := range []string{"..", "../../cmd"} {
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() && entry.Name() == "theme" {
				return filepath.SkipDir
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
	if !maps.Equal(got, want) {
		t.Errorf("uses of the stroke colour, by function:\n got %v\nwant %v", got, want)
	}
}

// countStrokeColourUses adds path's uses of the stroke colour to uses, keyed
// by the function they are in. A use outside any function is keyed by the
// file. The tone's own declaration is not a use.
func countStrokeColourUses(path string, uses map[string]int) error {
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
	if err != nil {
		return err
	}
	for _, decl := range file.Decls {
		where := path
		switch d := decl.(type) {
		case *ast.FuncDecl:
			where = d.Name.Name
		case *ast.GenDecl:
			if d.Tok == token.CONST {
				continue
			}
		}
		ast.Inspect(decl, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && (id.Name == "Overlay0" || id.Name == "ToneStroke") {
				uses[where+": "+id.Name]++
			}
			return true
		})
	}
	return nil
}
