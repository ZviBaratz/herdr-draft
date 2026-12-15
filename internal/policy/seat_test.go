package policy

import (
	"strings"
	"testing"
)

// Policy spec §6: the one built-in fallback, value for value, and which
// models it marks.
func TestFallbackFor(t *testing.T) {
	wantFallback := Fallback{Family: "fable", Model: "opus", Effort: "xhigh"}
	for _, markedModel := range []string{"fable", "Fable", "claude-fable-5-2", "fable[1m]"} {
		fallback, marked := FallbackFor(markedModel)
		if !marked || fallback != wantFallback {
			t.Errorf("FallbackFor(%q) = %+v, %v; want %+v, true", markedModel, fallback, marked, wantFallback)
		}
	}
	for _, unmarkedModel := range []string{"opus", "sonnet", "haiku", "claude-opus-5[1m]", "fablex", ""} {
		if fallback, marked := FallbackFor(unmarkedModel); marked {
			t.Errorf("FallbackFor(%q) = %+v, true; want no fallback", unmarkedModel, fallback)
		}
	}
}

// The fallback must not be a marked model itself, or a session could fall
// back onto another model the seat does not show inside plan limits.
func TestFallbacksDoNotChain(t *testing.T) {
	for _, fallback := range builtinFallbacks {
		if _, marked := FallbackFor(fallback.Model); marked {
			t.Errorf("%s falls back to %s, which is marked too", fallback.Family, fallback.Model)
		}
	}
}

// insideSeat is a seat with every piece of positive evidence the rule asks
// for; each case below takes one piece away.
func insideSeat() Seat {
	return Seat{
		Account:     "alpha-1",
		ModelWindow: &ModelWindow{Label: "7d fable", UtilizationPct: 40, IsCurrent: true},
	}
}

// Policy spec §6: a marked model is inside on positive evidence only, and
// every way the evidence can be missing says which one it was.
func TestSeatInside(t *testing.T) {
	if inside, whyNot := insideSeat().Inside("fable"); !inside || whyNot != "" {
		t.Fatalf("the seat with every piece of evidence: inside = %v, %q; want true", inside, whyNot)
	}

	for _, tc := range []struct {
		name       string
		change     func(*Seat)
		wantReason string
	}{
		{"nothing known", func(s *Seat) { *s = Seat{} }, "no account is pinned"},
		{"another machine", func(s *Seat) { s.OtherMachine = "dev" }, "a session on dev uses that machine's own login"},
		{"the picker refused", func(s *Seat) { s.PickRefusal = "pool exhausted" }, "the account picker refused a fable session: pool exhausted"},
		{"no account", func(s *Seat) { s.Account = "" }, "no account is pinned"},
		{"a pick with a reservation", func(s *Seat) { s.PickReservation = "weekly-spent" }, "chose alpha-1 as weekly-spent, not as eligible"},
		{"no window for the model", func(s *Seat) { s.ModelWindow = nil }, "alpha-1 reports no usage window for fable"},
		{"a window that has reset", func(s *Seat) { s.ModelWindow.IsCurrent = false }, "alpha-1's 7d fable window is not the one now running"},
		{"a window at 100%", func(s *Seat) { s.ModelWindow.UtilizationPct = 100 }, "alpha-1's 7d fable window is 100% used"},
		{"a window past 100%", func(s *Seat) { s.ModelWindow.UtilizationPct = 104 }, "alpha-1's 7d fable window is 104% used"},
		{"an unlabelled window at 100%", func(s *Seat) { s.ModelWindow.Label, s.ModelWindow.UtilizationPct = "", 100 }, "alpha-1's model window is 100% used"},
		{"a stale reading", func(s *Seat) { s.ModelWindow.IsStale = true }, "the reading of alpha-1's 7d fable window is stale"},
		// A stale figure is a floor, so one at the bound still shows the window used up.
		{"a stale reading of a window at 100%", func(s *Seat) { s.ModelWindow.IsStale, s.ModelWindow.UtilizationPct = true, 100 }, "alpha-1's 7d fable window is 100% used"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			seat := insideSeat()
			tc.change(&seat)
			inside, whyNot := seat.Inside("fable")
			if inside {
				t.Fatal("inside = true, want false")
			}
			if !strings.Contains(whyNot, tc.wantReason) {
				t.Errorf("reason = %q, want it to contain %q", whyNot, tc.wantReason)
			}
		})
	}
}

// The bound is 100, not the 95 a window warns at: 99.9% used is still inside.
func TestSeatInside_JustBelowFull(t *testing.T) {
	seat := insideSeat()
	seat.ModelWindow.UtilizationPct = 99.9
	if inside, whyNot := seat.Inside("fable"); !inside {
		t.Errorf("a window at 99.9%%: inside = false (%s), want true", whyNot)
	}
}

// A window below 100% never prints as "100% used": the seat rule counts it
// as room left, and the two must not contradict each other in one report.
func TestWholePercent_NeverSaysFullBelowFull(t *testing.T) {
	for _, tc := range []struct {
		utilizationPct float64
		want           string
	}{
		{96, "96%"}, {96.4, "96%"}, {96.6, "97%"},
		{99.4, "99%"}, {99.5, "99%"}, {99.9, "99%"},
		{100, "100%"}, {100.2, "100%"},
	} {
		if got := WholePercent(tc.utilizationPct); got != tc.want {
			t.Errorf("WholePercent(%v) = %q, want %q", tc.utilizationPct, got, tc.want)
		}
	}
}
