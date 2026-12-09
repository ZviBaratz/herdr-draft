package form

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
)

func TestRereview_FitStatusBoundaries(t *testing.T) {
	moved := FooterStatus{
		Rungs: []string{"✦ moved to ~/src/billing-web · ⌃G undo", "✦ moved to …/billing-web · ⌃G undo", "✦ …/billing-web · ⌃G undo"},
		Tail:  "…/billing-web · ⌃G undo",
	}
	stays := FooterStatus{Rungs: []string{"✦ stays in ~/src/acme-api · ⌃G undo", "✦ stays in …/acme-api · ⌃G undo"}, Tail: " · ⌃G undo"}
	for _, s := range []FooterStatus{moved, stays, {Rungs: []string{"nothing to change"}}} {
		tw := lipgloss.Width(s.Tail)
		for _, w := range []int{-3, 0, 1, 2, tw - 1, tw, tw + 1, tw + 2, lipgloss.Width(s.Rungs[len(s.Rungs)-1]) - 1, lipgloss.Width(s.Rungs[len(s.Rungs)-1])} {
			got := fitStatus(s, w)
			gw := lipgloss.Width(got)
			t.Logf("tail %d w=%3d -> %2d %q", tw, w, gw, got)
			if w >= 0 && gw > w {
				t.Errorf("w=%d: %q is %d cells", w, got, gw)
			}
		}
	}
}

func TestRereview_OneCellOverTheTailDrawsTwoEllipses(t *testing.T) {
	moved := FooterStatus{
		Rungs: []string{"✦ moved to …/billing-web · ⌃G undo", "✦ …/billing-web · ⌃G undo"},
		Tail:  "…/billing-web · ⌃G undo",
	}
	if got := fitStatus(moved, lipgloss.Width(moved.Tail)+1); strings.HasPrefix(got, "……") {
		t.Errorf("one cell wider than the tail: %q", got)
	}
}
