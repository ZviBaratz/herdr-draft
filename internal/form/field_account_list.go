package form

import (
	"github.com/charmbracelet/x/ansi"

	"github.com/ZviBaratz/herdr-draft/internal/form/widgets"
)

// accountListContent is which of its optional parts the account list draws:
// the parts a list too narrow for everything gives up (#396). It is one
// answer for every entry, so the columns line up and both gauges always have
// the same width.
type accountListContent struct {
	// gaugeCells is the width of each shared window's gauge, 0 for none.
	gaugeCells int
	// modelWindow is whether the session model's own window has a column.
	modelWindow bool
	// reset is whether the reset time has one.
	reset bool
}

// accountListWhole is the list with nothing given up.
var accountListWhole = accountListContent{gaugeCells: gaugeWidth, modelWindow: true, reset: true}

// accountGaugeWidths is the widths a gauge is drawn at, widest first. Past
// the last there is no gauge at all: each figure carries its own label
// (`5h 12%`), so it can stand without one, where a gauge without its figure
// is a fraction of nothing (#69).
var accountGaugeWidths = []int{gaugeWidth, gaugeShortWidth}

// listContentFor is the most the list can draw in a width by rows render.
// Width is given up in this order (#396): both gauges shorten, both gauges
// go, the reset time goes, and then the model's window, whole. A cut
// `7d fab…` would hide the one figure that column is there for.
//
// Where the model's window does not fit even without those, the list is
// fitted again as one that has no such column, so the room it could not use
// goes back to the reset time and the gauges. That matters for a long label:
// an account picker's own name for the window can be wider than all of them.
//
// The choice is made here and not in widgets.Picker, which shrinks or drops
// one column at a time and cannot say that two shorten together. What is left
// to the picker is cutting the reset time to the room there is, down to
// accountResetMinCells, and shrinking the other columns of a list too narrow
// even for its figures.
//
// It measures by feeding the picker each candidate (itemsToFit), so the
// caller feeds the answer afterwards.
func (f *AccountField) listContentFor(width, rows int) accountListContent {
	fits := func(content accountListContent) bool {
		f.picker.SetItems(accountListVersion, f.itemsToFit(content))
		return f.picker.FitsWhole(width, rows)
	}
	for _, drawsModelWindow := range []bool{true, false} {
		for _, gaugeCells := range accountGaugeWidths {
			content := accountListContent{gaugeCells: gaugeCells, modelWindow: drawsModelWindow, reset: true}
			if fits(content) {
				return content
			}
		}
		// No gauges. If the figures fit, the reset time goes back in for the
		// picker to draw whole, cut or drop in the room beside them.
		if fits(accountListContent{modelWindow: drawsModelWindow}) {
			return accountListContent{modelWindow: drawsModelWindow, reset: true}
		}
	}
	return accountListContent{}
}

// itemsToFit is the entries the list is measured with: the ones it draws,
// with the auto entry's badge at least as wide as a pick of the longest
// profile name would make it.
//
// The room is kept before the picker has answered, and whichever profile it
// names, because every row is held clear of the widest badge. Fitted to the
// badge of the moment, the list gave up gauges when the answer came, and the
// figures slid sideways under the reader's eye (#396). The cost is gauges
// shorter than they need to be when the picked name is not the longest. A
// refusal keeps no room: no name is coming, and its reason appears beneath
// the list, which changes the panel anyway.
func (f *AccountField) itemsToFit(content accountListContent) []widgets.PickerItem {
	items := f.buildItems(content)
	if f.preview.Refusal != "" {
		return items
	}
	for i := range items {
		if items[i].ID != accountAutoID {
			continue
		}
		for _, profile := range f.status.Profiles {
			badge := autoPickBadge(profile.Name)
			if ansi.StringWidth(badge) > ansi.StringWidth(items[i].Badge) {
				items[i].Badge = badge
			}
		}
	}
	return items
}

// accountListVersion is the version every feed of the picker carries. It is
// held FIXED, so every call after the first is a same-version refresh and
// preserves the cursor by row ID (widgets.Picker.SetItems' own contract).
// That is what spec §8's "clauth profiles ... form-open + on account focus"
// polling needs -- a re-poll must not bounce the user's cursor back to the
// top -- and what lets commitPin repaint the marks, and a render refit the
// columns, without moving anything.
const accountListVersion = 0

// feedList re-feeds the picker from the field's CURRENT state, drawing
// content.
func (f *AccountField) feedList(content accountListContent) {
	f.picker.SetItems(accountListVersion, f.buildItems(content))
}
