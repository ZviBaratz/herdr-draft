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
	// resetOfAlpha2 is alpha-2's whole reset time in modelWindowStatus, and
	// the width of the reset column. alpha-1 draws none: it is marked `rate
	// limited` for its Fable window (#399).
	resetOfAlpha2 = "in 4h02m"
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

// shapeOf reads the first profile's line, which carries every column but the
// reset time, and that one from the second profile's.
func shapeOf(t *testing.T, f *AccountField, width int) listShape {
	t.Helper()
	firstProfileRow := 1 // under `active`
	if f.pickerAvailable {
		firstProfileRow++ // and `auto`
	}
	rows := accountPanelRows(f, width)
	line := rows[firstProfileRow]
	shape := listShape{
		modelWindow: strings.Contains(line, "7d fable 100%"),
		reset:       strings.Contains(rows[firstProfileRow+1], resetOfAlpha2),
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
			"   ! alpha-1 ●  Max 20x  █░░░░  5h 12%  ███░░  7d 65%  7d fable 100%                    rate limited",
			"     alpha-2    Max 20x  ░░░░░  5h 3%   ██░░░  7d 40%  7d fable 38%   in 4h02m",
			"     beta-1     Max 5x   ████░  5h 71%  ████░  7d 88%  7d fable 91%   in 40m",
		}},
		{smallPanelWidth, []string{
			"   ! alpha-1 ●  Max 20x  5h 12%  7d 65%  7d fable 100%             rate limited",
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
		resetTime         = 8  // `in 4h02m`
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
// column takes the widest. Where that column fits beside no badge the auto
// entry can have, the room goes back to the gauges too, and not only to the
// reset time. Where a narrower badge would leave room for it, the gauges stay
// out: TestAccountPanelDrawsALongModelWindowBeforeThePickerIsAsked.
func TestAccountPanelGivesGaugesBackTheRoomOfAModelWindowItDropped(t *testing.T) {
	const longPickerLabel = "7d the picker's own long name for the window of this model"
	withFigure := accountFieldOver(modelWindowStatusDimForAnyModel(), fableWindowLabel)
	without := accountFieldOver(modelWindowStatusDimForAnyModel(), "")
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
	if !strings.Contains(plain, resetOfAlpha2) {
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

// figureColumns is the cell the first three profiles' `5h` and `7d` figures
// start in, or -1 for one that is not drawn. Three are on screen however many
// the list scrolls through.
func figureColumns(f *AccountField, width int) []int {
	const entriesAboveProfiles, profilesRead = 2, 3 // `auto` and `active`
	var columns []int
	rows := accountPanelRows(f, width)[entriesAboveProfiles:]
	for i := range profilesRead {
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
// place, and a longer name cuts more. The longest name is each profile's in
// turn, beside two of four cells, so the room kept has to count all of them.
func TestAccountPanelFiguresStayPutWhenThePickerAnswers(t *testing.T) {
	for longNamed, place := range []string{"first", "middle", "last"} {
		t.Run("the long name "+place, func(t *testing.T) {
			testFiguresStayPutWhenThePickerAnswers(t, longNamed)
		})
	}
}

// testFiguresStayPutWhenThePickerAnswers is the test above with the long name
// on the profile at index longNamed.
func testFiguresStayPutWhenThePickerAnswers(t *testing.T, longNamed int) {
	t.Helper()
	const shortestName, longestName = 4, 22
	shortNames := []string{"west", "main", "east"}
	for _, width := range []int{popupPanelWidth, smallPanelWidth} {
		for _, sessionWindow := range []string{fableWindowLabel, ""} {
			for _, isRateLimited := range []bool{true, false} {
				for nameCells := shortestName; nameCells <= longestName; nameCells++ {
					status := modelWindowStatusNamed(nameCells)
					for i := range status.Profiles {
						if i != longNamed {
							status.Profiles[i].Name = shortNames[i]
						}
					}
					status.ActiveProfile = status.Profiles[longNamed].Name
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

// Nor do they move in a list whose names are all shorter than the pending
// badge's own text.
func TestAccountPanelFiguresStayPutBesideVeryShortNames(t *testing.T) {
	const longestName = 4
	for _, width := range []int{popupPanelWidth, smallPanelWidth} {
		for _, sessionWindow := range []string{fableWindowLabel, ""} {
			for _, profileCount := range []int{3, 6, 7} {
				for nameCells := 1; nameCells <= longestName; nameCells++ {
					status := modelWindowStatusNamed(nameCells)
					status.Profiles[0].Windows[2].UtilizationPct = 60 // nobody rate limited
					for i := len(status.Profiles); i < profileCount; i++ {
						added := status.Profiles[1]
						added.Name = strings.Repeat("m", nameCells-1) + fmt.Sprint(i+1)
						status.Profiles = append(status.Profiles, added)
					}
					f := accountFieldOver(status, sessionWindow)
					f.SetPickerAvailable(true)
					notAsked := figureColumns(f, width)
					for state, preview := range map[string]AccountPickerPreview{
						"pending": {Pending: true},
						"picked":  {Profile: status.Profiles[1].Name, FiveHourPct: pct(3), WeeklyPct: pct(40)},
					} {
						f.SetPickerPreview(preview)
						if got := figureColumns(f, width); !slices.Equal(got, notAsked) {
							t.Errorf("width %d, window %q, %d names of %d cells, %s: figures at %v, want %v",
								width, sessionWindow, profileCount, nameCells, state, got, notAsked)
						}
					}
				}
			}
		}
	}
}

// longNamedStatus is three profiles of which only the last has a long name,
// of longestCells; a pick of the first draws a much shorter badge.
func longNamedStatus(longestCells int) clauth.Status {
	status := modelWindowStatusNamed(longestCells)
	status.Profiles[0].Name, status.Profiles[1].Name = "east", "west"
	status.ActiveProfile = status.Profiles[2].Name
	return status
}

// The room kept for the longest name is measured and never drawn: the badge
// says what the picker said, and names no account it did not pick.
func TestAccountPanelDrawsTheBadgeThePickerGaveAndNotTheLongest(t *testing.T) {
	const longestName = 12
	f := accountFieldOver(longNamedStatus(longestName), fableWindowLabel)
	f.SetPickerAvailable(true)
	for _, width := range []int{popupPanelWidth, smallPanelWidth} {
		for _, tc := range []struct {
			preview AccountPickerPreview
			want    string
		}{
			{AccountPickerPreview{}, "auto picker"},
			{AccountPickerPreview{Pending: true}, "auto picker asking…"},
			{AccountPickerPreview{Profile: "west"}, "auto picker → west"},
		} {
			f.SetPickerPreview(tc.preview)
			autoLine := strings.TrimSpace(strings.TrimLeft(accountPanelRows(f, width)[0], " ▸✓"))
			if got := strings.Join(strings.Fields(autoLine), " "); got != tc.want {
				t.Errorf("width %d, %+v: the auto entry reads %q, want %q", width, tc.preview, got, tc.want)
			}
		}
	}
}

// The room kept for the longest name costs gauges and no column: the model's
// window and the reset time are drawn wherever they fit beside the badge that
// is drawn. #396's table therefore holds with a picker too, 18 cells at 80
// columns included.
func TestAccountPanelKeptRoomCostsNoColumn(t *testing.T) {
	// Wide enough that the list could trade the column for gauges, and fits
	// beside `rate limited` but not beside a pick of the longest name.
	const longWindowLabel = "7d fable, weekly allowance"
	const rateLimitedRow = 2 // the first profile's, under `auto` and `active`
	for _, tc := range []struct {
		width, longestName int
		sessionWindow      string
		wantRow            int
		want               string
	}{
		{smallPanelWidth, 18, fableWindowLabel, rateLimitedRow, "7d fable 100%"},
		{smallPanelWidth, 22, "", rateLimitedRow + 1, resetOfAlpha2},
		{popupPanelWidth, 18, longWindowLabel, rateLimitedRow, longWindowLabel + " 100%"},
	} {
		status := longNamedStatus(tc.longestName)
		if tc.sessionWindow != "" {
			for i := range status.Profiles {
				status.Profiles[i].Windows[2].Label = tc.sessionWindow
			}
		}
		f := accountFieldOver(status, tc.sessionWindow)
		f.SetPickerAvailable(true)
		notAsked := figureColumns(f, tc.width)
		for _, preview := range []AccountPickerPreview{
			{Pending: true},
			{Profile: "west", FiveHourPct: pct(3), WeeklyPct: pct(40)},
		} {
			f.SetPickerPreview(preview)
			rows := accountPanelRows(f, tc.width)
			if !strings.Contains(rows[tc.wantRow], tc.want) || !strings.Contains(rows[rateLimitedRow], accountWarnRateLimited) {
				t.Errorf("width %d, longest name %d, %+v: want %q on row %d of a list with a `rate limited` badge:\n%s",
					tc.width, tc.longestName, preview, tc.want, tc.wantRow, strings.Join(rows, "\n"))
			}
		}
		// The longest name's own badge may take the column, and moves nothing.
		f.SetPickerPreview(AccountPickerPreview{Profile: status.Profiles[2].Name, FiveHourPct: pct(3), WeeklyPct: pct(40)})
		if got := figureColumns(f, tc.width); !slices.Equal(got, notAsked) {
			t.Errorf("width %d, longest name %d picked: figures at %v, want %v", tc.width, tc.longestName, got, notAsked)
		}
	}
}

// The picker can name an account clauth does not list, with a longer name
// than any it does. The gauges are fitted to that badge too, so it costs
// gauge cells and cuts no figure or reset time.
func TestAccountPanelFitsTheBadgeOfAnAccountClauthDoesNotList(t *testing.T) {
	const unlistedProfile = "an-account-only-the-picker-knows"
	f := accountFieldOver(modelWindowStatus(), "")
	f.SetPickerAvailable(true)
	if shape := shapeOf(t, f, popupPanelWidth); shape.gaugeCells != gaugeWidth {
		t.Fatalf("setup: %+v before the picker is asked, want whole gauges for the badge to take", shape)
	}
	f.SetPickerPreview(AccountPickerPreview{Profile: unlistedProfile, FiveHourPct: pct(3), WeeklyPct: pct(40)})
	rows := accountPanelRows(f, popupPanelWidth)
	if !strings.HasSuffix(rows[0], autoPickBadge(unlistedProfile)) {
		t.Errorf("the auto entry does not name the pick: %q", rows[0])
	}
	if want := (listShape{gaugeCells: gaugeShortWidth, reset: true}); shapeOf(t, f, popupPanelWidth) != want {
		t.Errorf("the list is %+v, want %+v:\n%s", shapeOf(t, f, popupPanelWidth), want, strings.Join(rows, "\n"))
	}
	for _, figure := range []string{"5h 12%", "7d 65%"} {
		if !strings.Contains(rows[2], figure) {
			t.Errorf("%q is cut: %q", figure, rows[2])
		}
	}
}

// Before the picker is asked the auto entry has no badge, and a long window
// label may fit only then. It is drawn there, with no gauges. The pending
// badge then takes the column out, and the gauges still stay out, so the
// figures do not move.
func TestAccountPanelDrawsALongModelWindowBeforeThePickerIsAsked(t *testing.T) {
	// The popup's list has 61 cells beside its other figures. Two are the
	// column's gap, and the pending badge takes nine with its own. This label
	// and its figure take 55, which is between the two.
	const labelCells = 51
	longWindowLabel := fableWindowLabel + strings.Repeat("e", labelCells-len(fableWindowLabel))
	status := modelWindowStatus()
	status.Profiles[0].Windows[2].UtilizationPct = 60 // nobody rate limited
	for i := range status.Profiles {
		status.Profiles[i].Windows[2].Label = longWindowLabel
	}
	f := accountFieldOver(status, longWindowLabel)
	f.SetPickerAvailable(true)
	notAsked := figureColumns(f, popupPanelWidth)
	for _, tc := range []struct {
		preview         AccountPickerPreview
		wantModelWindow bool
	}{{AccountPickerPreview{}, true}, {AccountPickerPreview{Pending: true}, false}} {
		f.SetPickerPreview(tc.preview)
		line := accountPanelRows(f, popupPanelWidth)[2]
		if got := strings.Contains(line, longWindowLabel+" 60%"); got != tc.wantModelWindow {
			t.Errorf("pending %v: model's window drawn = %v, want %v: %q", tc.preview.Pending, got, tc.wantModelWindow, line)
		}
		if gauges := gaugesIn(line); len(gauges) != 0 {
			t.Errorf("pending %v: gauges %q, want none: %q", tc.preview.Pending, gauges, line)
		}
		if got := figureColumns(f, popupPanelWidth); !slices.Equal(got, notAsked) {
			t.Errorf("pending %v: figures at %v, want %v", tc.preview.Pending, got, notAsked)
		}
	}
}
