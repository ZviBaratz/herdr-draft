package form

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ZviBaratz/herdr-draft/internal/clauth"
)

const (
	// popupPanelWidth and smallPanelWidth are the width the form gives the
	// panel at 101x30, the popup's own size, and at 80x24: the window's less
	// a cell of padding on each side.
	popupPanelWidth = 99
	smallPanelWidth = 78
	// scrollbarThumbAtLineEnd is the scrollbar's thumb, which is drawn with
	// the gauges' own filled block.
	scrollbarThumbAtLineEnd = "█\n"
	// resetOfAlpha1 is alpha-1's whole reset time in modelWindowStatus.
	resetOfAlpha1 = "in 2h11m"
)

// modelWindowStatusNamed is modelWindowStatus with every profile's name
// padded to nameCells, so a test can widen the list one cell at a time.
func modelWindowStatusNamed(nameCells int) clauth.Status {
	status := modelWindowStatus()
	for i := range status.Profiles {
		number := fmt.Sprint(i + 1)
		status.Profiles[i].Name = strings.Repeat("n", nameCells-len(number)) + number
	}
	status.ActiveProfile = status.Profiles[0].Name
	return status
}

// accountPanelRows is the panel's plain lines, each without its trailing blanks.
func accountPanelRows(f *AccountField, width int) []string {
	rows := strings.Split(ansi.Strip(f.Panel(width, f.PanelRows())), "\n")
	for i := range rows {
		rows[i] = strings.TrimRight(rows[i], " ")
	}
	return rows
}

// gaugesIn is every gauge drawn on line, left to right.
func gaugesIn(line string) []string {
	return strings.FieldsFunc(line, func(r rune) bool {
		return !strings.ContainsRune(gaugeFilledBlock+gaugeEmptyBlock, r)
	})
}

// listShape is what one profile's line shows of the columns a narrow list
// gives up.
type listShape struct {
	gaugeCells  int
	modelWindow bool
	reset       bool
}

// shapeOf reads the first profile's line, which carries every column.
func shapeOf(t *testing.T, f *AccountField, width int) listShape {
	t.Helper()
	firstProfileRow := 1 // under `active`
	if f.pickerAvailable {
		firstProfileRow++ // and `auto`
	}
	line := accountPanelRows(f, width)[firstProfileRow]
	shape := listShape{
		modelWindow: strings.Contains(line, "7d fable 100%"),
		reset:       strings.Contains(line, resetOfAlpha1),
	}
	gauges := gaugesIn(line)
	if len(gauges) == 0 {
		return shape
	}
	if len(gauges) != len(accountWindowLabels) {
		t.Fatalf("at %d the line draws %d gauges, want %d or none: %q", width, len(gauges), len(accountWindowLabels), line)
	}
	for _, gauge := range gauges {
		if ansi.StringWidth(gauge) != ansi.StringWidth(gauges[0]) {
			t.Fatalf("at %d the gauges differ in width: %q", width, line)
		}
	}
	shape.gaugeCells = ansi.StringWidth(gauges[0])
	return shape
}

// A list that does not fit shortens its gauges before it gives up a figure
// or the reset time (#396): five cells at the popup's width, none at 80.
func TestAccountPanelShortensItsGaugesBeforeItDropsAFigure(t *testing.T) {
	for _, tc := range []struct {
		width int
		want  []string
	}{
		{popupPanelWidth, []string{
			"   ! alpha-1 ●  Max 20x  █░░░░  5h 12%  ███░░  7d 65%  7d fable 100%  in 2h11m          rate limited",
			"     alpha-2    Max 20x  ░░░░░  5h 3%   ██░░░  7d 40%  7d fable 38%   in 4h02m",
			"     beta-1     Max 5x   ████░  5h 71%  ████░  7d 88%  7d fable 91%   in 40m",
		}},
		{smallPanelWidth, []string{
			"   ! alpha-1 ●  Max 20x  5h 12%  7d 65%  7d fable 100%  in 2h11m   rate limited",
			"     alpha-2    Max 20x  5h 3%   7d 40%  7d fable 38%   in 4h02m",
			"     beta-1     Max 5x   5h 71%  7d 88%  7d fable 91%   in 40m",
		}},
	} {
		rows := accountPanelRows(accountFieldOver(modelWindowStatus(), fableWindowLabel), tc.width)
		for i, want := range tc.want {
			// The frame's left padding, so the lines read as #396 drew them.
			if got := " " + rows[i+1]; got != want {
				t.Errorf("at %d, profile %d:\n got %q\nwant %q", tc.width, i+1, got, want)
			}
		}
	}
}

// The longest name each arrangement holds, as #396 measured it, with the
// `rate limited` badge on the list. One cell more and the next one is drawn.
func TestAccountPanelArrangementByNameLength(t *testing.T) {
	for _, tc := range []struct {
		width, nameCells int
		want             listShape
	}{
		{popupPanelWidth, 5, listShape{gaugeCells: 10, modelWindow: true, reset: true}},
		{popupPanelWidth, 6, listShape{gaugeCells: 5, modelWindow: true, reset: true}},
		{popupPanelWidth, 15, listShape{gaugeCells: 5, modelWindow: true, reset: true}},
		{popupPanelWidth, 16, listShape{modelWindow: true, reset: true}},
		{smallPanelWidth, 8, listShape{modelWindow: true, reset: true}},
		{smallPanelWidth, 9, listShape{modelWindow: true}},
		{smallPanelWidth, 18, listShape{modelWindow: true}},
		{smallPanelWidth, 19, listShape{reset: true}},
	} {
		f := accountFieldOver(modelWindowStatusNamed(tc.nameCells), fableWindowLabel)
		if got := shapeOf(t, f, tc.width); got != tc.want {
			t.Errorf("at %d with names of %d cells: %+v, want %+v", tc.width, tc.nameCells, got, tc.want)
		}
	}
}

// Over every name length and width, with and without the model's window and
// an `auto` pick, the list gives width up in #396's order, worked out here
// from the columns' widths alone: ten-cell gauges, five-cell ones, none, and
// only then the reset time and the model's window. The pick is here for its
// badge, `→ <profile>`, which outgrows `rate limited` as the names do.
func TestAccountPanelGivesUpWidthInOrder(t *testing.T) {
	const (
		gutter, mark, gap = 2, 2, 2
		liveMark          = 2  // ` ●`
		tier              = 7  // `Max 20x`
		sharedFigure      = 6  // `5h 12%`
		modelWindow       = 13 // `7d fable 100%`
		resetTime         = 8  // `in 2h11m`
		rateLimited       = 12 // `rate limited`
		pickArrow         = 2  // `→ `
	)
	arrangementsSeen := map[listShape]bool{}
	for _, tc := range []struct {
		sessionWindow string
		autoPicked    bool
	}{{fableWindowLabel, false}, {"", false}, {fableWindowLabel, true}, {"", true}} {
		for nameCells := 4; nameCells <= 40; nameCells++ {
			f := accountFieldOver(modelWindowStatusNamed(nameCells), tc.sessionWindow)
			badge := rateLimited
			if tc.autoPicked {
				f.SetPickerAvailable(true)
				f.SetPickerPreview(AccountPickerPreview{
					Profile: f.status.Profiles[1].Name, Tier: "Max 20x", FiveHourPct: pct(3), WeeklyPct: pct(40),
				})
				badge = max(badge, pickArrow+nameCells)
			}
			figuresOnly := gutter + mark + nameCells + liveMark + gap + tier + 2*(gap+sharedFigure) + gap + badge
			for width := 30; width <= 150; width++ {
				room := width - figuresOnly
				want := wantedShape(room, tc.sessionWindow != "", gap+modelWindow, gap+resetTime)
				got := shapeOf(t, f, width)
				arrangementsSeen[got] = true
				if got != want {
					t.Fatalf("%+v, names of %d cells, width %d: %+v, want %+v\n%s",
						tc, nameCells, width, got, want, ansi.Strip(f.Panel(width, f.PanelRows())))
				}
			}
		}
	}
	// Ten cells, five, none, and no reset: each with the model's window
	// drawn and without it, or the sweep proved less than it says.
	const arrangements = 2 * 4
	if len(arrangementsSeen) != arrangements {
		t.Errorf("the sweep reached %d arrangements, want %d: %v", len(arrangementsSeen), arrangements, arrangementsSeen)
	}
}

// wantedShape is the arrangement #396 asks for when room cells are left over
// once the name, the plan, both figures and the badge are drawn.
func wantedShape(room int, namesModelWindow bool, modelWindowCells, resetCells int) listShape {
	const gaugeGap = 2
	if namesModelWindow {
		if room < modelWindowCells {
			return wantedShape(room, false, 0, resetCells)
		}
		room -= modelWindowCells
	}
	shape := listShape{modelWindow: namesModelWindow}
	if room < resetCells {
		return shape
	}
	shape.reset = true
	for _, gaugeCells := range []int{10, 5} {
		if room-resetCells >= 2*(gaugeCells+gaugeGap) {
			shape.gaugeCells = gaugeCells
			break
		}
	}
	return shape
}

// A gauge is never drawn without its figure, at any width (#69). The figure
// carries its own label, so it can stand without the gauge.
func TestAccountPanelNeverDrawsAGaugeWithoutItsFigure(t *testing.T) {
	for _, sessionWindow := range []string{fableWindowLabel, ""} {
		f := accountFieldOver(modelWindowStatus(), sessionWindow)
		for width := 10; width <= 130; width++ {
			line := accountPanelRows(f, width)[1]
			if len(gaugesIn(line)) == 0 {
				continue
			}
			for _, figure := range []string{"5h 12%", "7d 65%"} {
				if !strings.Contains(line, figure) {
					t.Errorf("at %d a gauge is drawn and %q is not: %q", width, figure, line)
				}
			}
		}
	}
}

// The picker names its own window, under a label of any length, and the
// column takes the widest. Where that column cannot be drawn, the room goes
// back to the gauges too, and not only to the reset time.
func TestAccountPanelGivesGaugesBackTheRoomOfAModelWindowItDropped(t *testing.T) {
	const longPickerLabel = "7d the picker's own long name for the window of this model"
	withFigure := accountFieldOver(modelWindowStatus(), fableWindowLabel)
	without := accountFieldOver(modelWindowStatus(), "")
	for _, f := range []*AccountField{withFigure, without} {
		f.SetPickerAvailable(true)
		f.SetPickerPreview(AccountPickerPreview{
			Profile: "alpha-2", Tier: "Max 20x", FiveHourPct: pct(3), WeeklyPct: pct(40),
			ModelWindowLabel: longPickerLabel, ModelWindowPct: pct(41),
		})
	}
	got := withFigure.Panel(popupPanelWidth, withFigure.PanelRows())
	if strings.Contains(ansi.Strip(got), "7d fable") {
		t.Fatalf("setup: the model window column fits after all:\n%s", ansi.Strip(got))
	}
	if want := without.Panel(popupPanelWidth, without.PanelRows()); got != want {
		t.Errorf("the list is not the one without the column it dropped:\n%s\nwant:\n%s", ansi.Strip(got), ansi.Strip(want))
	}
	if len(gaugesIn(ansi.Strip(got))) == 0 {
		t.Errorf("setup: no gauges are drawn, so this does not test them coming back:\n%s", ansi.Strip(got))
	}
}

// The scrollbar takes a cell of the list, so a list that fits by exactly one
// cell shortens its gauges when it starts to scroll, and cuts nothing.
func TestAccountPanelCountsTheScrollbarWhenItSizesTheGauges(t *testing.T) {
	const longestNameWithFiveCells = 15
	f := accountFieldOver(modelWindowStatusNamed(longestNameWithFiveCells), fableWindowLabel)
	// One row short of the list, so a count one row too high misses it.
	const rowsForThreeOfFourEntries = 4 // and the status line
	plain := ansi.Strip(f.Panel(popupPanelWidth, rowsForThreeOfFourEntries))
	withoutScrollbar := strings.ReplaceAll(plain, scrollbarThumbAtLineEnd, "\n")
	if len(gaugesIn(withoutScrollbar)) != 0 {
		t.Errorf("gauges are drawn in a list one cell too narrow for them:\n%s", plain)
	}
	if !strings.Contains(plain, resetOfAlpha1) {
		t.Errorf("the scrollbar's cell was taken from the reset time, not the gauges:\n%s", plain)
	}
}

// Rendering at another size changes only the gauges: the cursor stays on its
// entry, and a wide render after a narrow one is the wide one again.
func TestAccountPanelResizeKeepsTheCursorAndTheGauges(t *testing.T) {
	f := accountFieldOver(modelWindowStatus(), "")
	f.Focus()
	f.Update(key(tea.KeyDown, 0))
	f.Update(key(tea.KeyDown, 0)) // active -> alpha-1 -> alpha-2
	wide := f.Panel(popupPanelWidth, f.PanelRows())
	f.Panel(smallPanelWidth, f.PanelRows())
	f.Panel(40, f.PanelRows())
	if again := f.Panel(popupPanelWidth, f.PanelRows()); again != wide {
		t.Errorf("the list did not come back after a narrow render:\n%s\nwant:\n%s", ansi.Strip(again), ansi.Strip(wide))
	}
	f.Complete()
	if got := f.Pin(); got != "alpha-2" {
		t.Errorf("Pin() = %q after three renders, want alpha-2", got)
	}
}

// figureColumns is the cell each profile's `5h` and `7d` figures start in, or
// -1 for one that is not drawn.
func figureColumns(f *AccountField, width int) []int {
	const entriesAboveProfiles = 2 // `auto` and `active`
	var columns []int
	rows := accountPanelRows(f, width)[entriesAboveProfiles:]
	for i := range f.status.Profiles {
		for _, label := range accountWindowLabels {
			before, _, isDrawn := strings.Cut(rows[i], "  "+label+" ")
			column := -1
			if isDrawn {
				column = ansi.StringWidth(before)
			}
			columns = append(columns, column)
		}
	}
	return columns
}

// The figures stay where they are while the picker is asked and answers
// (#396), at both sizes and for every name length up to 22 cells. There, at
// 80 columns, the answer's own badge already cuts `7d 65%` to `7d 6…` in
// place, and a longer name cuts more. One profile's name is four cells, so an
// answer is also a short name beside longer ones.
func TestAccountPanelFiguresStayPutWhenThePickerAnswers(t *testing.T) {
	const (
		shortestName, longestName = 4, 22
		shortNameProfile          = 2
	)
	for _, width := range []int{popupPanelWidth, smallPanelWidth} {
		for _, sessionWindow := range []string{fableWindowLabel, ""} {
			for _, isRateLimited := range []bool{true, false} {
				for nameCells := shortestName; nameCells <= longestName; nameCells++ {
					status := modelWindowStatusNamed(nameCells)
					status.Profiles[shortNameProfile].Name = "west"
					if !isRateLimited {
						status.Profiles[0].Windows[2].UtilizationPct = 60
					}
					f := accountFieldOver(status, sessionWindow)
					f.SetPickerAvailable(true)
					notAsked := figureColumns(f, width)
					if slices.Contains(notAsked, -1) {
						t.Fatalf("setup: width %d, names of %d cells: a figure is not drawn: %v", width, nameCells, notAsked)
					}

					previews := map[string]AccountPickerPreview{"pending": {Pending: true}}
					for _, profile := range status.Profiles {
						previews["picked "+profile.Name] = AccountPickerPreview{
							Profile: profile.Name, Tier: "Max 20x", FiveHourPct: pct(3), WeeklyPct: pct(40),
						}
					}
					for state, preview := range previews {
						f.SetPickerPreview(preview)
						if got := figureColumns(f, width); !slices.Equal(got, notAsked) {
							t.Errorf("width %d, window %q, rate limited %v, names of %d cells, %s: figures at %v, want %v as before the picker was asked",
								width, sessionWindow, isRateLimited, nameCells, state, got, notAsked)
						}
					}
				}
			}
		}
	}
}

// A refusal names no profile, so the list does not keep room for one.
func TestAccountPanelKeepsNoRoomForAPickThePickerRefused(t *testing.T) {
	const nameCells = 10 // ten-cell gauges beside `refused`, five beside `→ <profile>`
	status := modelWindowStatusNamed(nameCells)
	status.Profiles[0].Windows[2].UtilizationPct = 60
	f := accountFieldOver(status, fableWindowLabel)
	f.SetPickerAvailable(true)
	for _, tc := range []struct {
		preview    AccountPickerPreview
		gaugeCells int
	}{
		{AccountPickerPreview{Pending: true}, gaugeShortWidth},
		{AccountPickerPreview{Refusal: "pool exhausted"}, gaugeWidth},
	} {
		f.SetPickerPreview(tc.preview)
		gauges := gaugesIn(accountPanelRows(f, popupPanelWidth)[2])
		if len(gauges) == 0 || ansi.StringWidth(gauges[0]) != tc.gaugeCells {
			t.Errorf("%+v: gauges %q, want %d cells each", tc.preview, gauges, tc.gaugeCells)
		}
	}
}
