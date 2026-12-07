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
// Where the model's window does not fit even without those, the room it could
// not use goes back to the reset time, and to the gauges too if it fits
// beside no badge the auto entry can have. That matters for a long label: an
// account picker's own name for the window can be wider than all of them.
//
// With an account picker the GAUGES are chosen for every badge the auto entry
// may come to have, because they are what moves the figures: fitted to the
// badge of the moment, the list gave up gauges when the answer came, and the
// figures slid sideways under the reader's eye (#396). The model's window and
// the reset time stand to the right of the figures and move nothing, so they
// are fitted to the badge that is drawn. The cost is therefore gauges alone,
// shorter than they need to be or absent, while the badge drawn is not the
// widest. With a very long window label they can be absent beside any badge,
// the widest included: where the drawn badge takes the model's window out and
// a narrower one would not, the gauges stay out as well. See autoBadgeRange.
//
// The choice is made here and not in widgets.Picker, which shrinks or drops
// one column at a time and cannot say that two shorten together. What is left
// to the picker is cutting the reset time to the room there is, down to
// accountResetMinCells, and shrinking the other columns of a list too narrow
// even for its figures.
//
// It measures by feeding the picker each candidate, under badges it must not
// show, so the caller feeds the answer afterwards (feedList).
func (f *AccountField) listContentFor(width, rows int) accountListContent {
	fits := func(content accountListContent, autoBadge string) bool {
		f.picker.SetItems(accountListVersion, withAutoBadge(f.buildItems(content), autoBadge))
		return f.picker.FitsWhole(width, rows)
	}
	drawnBadge := f.autoItem(accountListWhole).Badge
	narrowestBadge, widestBadge := f.autoBadgeRange(drawnBadge)

	// Gauges share the row with the model's window if any badge leaves room
	// for it: they may not appear only once a wide badge has taken it out.
	modelWindowCanFit := fits(accountListContent{modelWindow: true}, narrowestBadge)
	for _, gaugeCells := range accountGaugeWidths {
		content := accountListContent{gaugeCells: gaugeCells, modelWindow: modelWindowCanFit, reset: true}
		if fits(content, widestBadge) {
			return content
		}
	}
	for _, drawsModelWindow := range []bool{true, false} {
		// No gauges. If the figures fit, the reset time goes back in for the
		// picker to draw whole, cut or drop in the room beside them.
		if fits(accountListContent{modelWindow: drawsModelWindow}, drawnBadge) {
			return accountListContent{modelWindow: drawsModelWindow, reset: true}
		}
	}
	return accountListContent{}
}

// autoBadgeRange is the narrowest and the widest badge the auto entry has
// from before the picker is asked until it has answered: none at all, and the
// longest of the pending badge, a pick of any profile, and drawnBadge, which
// may name an account clauth does not list.
//
// After a refusal both are drawnBadge: no name is coming, and the reason
// appears beneath the list, which changes the panel anyway.
func (f *AccountField) autoBadgeRange(drawnBadge string) (narrowest, widest string) {
	if f.preview.Refusal != "" {
		return drawnBadge, drawnBadge
	}
	widest = drawnBadge
	candidates := []string{accountAutoPendingBadge}
	for _, profile := range f.status.Profiles {
		candidates = append(candidates, autoPickBadge(profile.Name))
	}
	for _, badge := range candidates {
		if ansi.StringWidth(badge) > ansi.StringWidth(widest) {
			widest = badge
		}
	}
	return "", widest
}

// withAutoBadge is items with badge on the auto entry, for measuring. A list
// with no auto entry is returned as it is.
func withAutoBadge(items []widgets.PickerItem, badge string) []widgets.PickerItem {
	for i := range items {
		if items[i].ID == accountAutoID {
			items[i].Badge = badge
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
