// seat.go is the seat rule (policy spec §6): a model that is inside an
// account's plan limits on some seats and bills usage credits on others
// starts only on positive evidence that this seat is one of the first kind,
// and otherwise the session starts on the model's fallback. No question is
// asked, and unknown is not inside.
package policy

import (
	"fmt"
	"math"

	"github.com/ZviBaratz/herdr-draft/internal/clauth"
)

// Fallback is a marked model and what a session starts on in its place when
// the seat does not show the model inside plan limits.
type Fallback struct {
	// Family is the marked model, as the alias its family goes by: a full
	// id of the family is marked too (clauth.IsModelOfFamily).
	Family string
	// Model and Effort are what the session starts with instead.
	Model  string
	Effort string
}

// builtinFallbacks is the one the spec records (policy spec §6): Fable to
// Opus at xhigh.
var builtinFallbacks = []Fallback{
	{Family: "fable", Model: "opus", Effort: "xhigh"},
}

// FallbackFor is the fallback of the model a session would launch with, and
// false for a model the policy does not mark. model is an alias or a full
// id, as a session's --model takes it.
func FallbackFor(model string) (Fallback, bool) {
	for _, fallback := range builtinFallbacks {
		if clauth.IsModelOfFamily(model, fallback.Family) {
			return fallback, true
		}
	}
	return Fallback{}, false
}

// fullyUsedPct is the utilization at which a model's own window has nothing
// left inside plan limits.
const fullyUsedPct = 100.0

// ModelWindow is a seat's usage window for one model alone, as whoever read
// the seat reported it.
type ModelWindow struct {
	// Label is the reporter's own name for the window, such as `7d fable`.
	Label string
	// UtilizationPct is how much of the window is used.
	UtilizationPct float64
	// IsCurrent is whether the figure describes the window now running. A
	// window that has reset keeps the figure it ended on.
	IsCurrent bool
	// IsStale is whether the reporter no longer trusts the figure: it was
	// read too long ago, or could not be read again. Usage only grows inside
	// a window, so a stale figure is a floor: it can show a window used up,
	// and never one with room.
	IsStale bool
}

// Seat is what is known, before launch, about the account a session would
// bill. The zero value is a seat nothing is known about.
type Seat struct {
	// Account names the account, "" when none is pinned or picked: an
	// unpinned session's account is not known before launch.
	Account string
	// OtherMachine is the label of the machine the session runs on when that
	// is not this one, "" otherwise. A session there uses that machine's own
	// login, which nothing here can read.
	OtherMachine string
	// PickRefusal is the account picker's reason for refusing to pick for
	// this model, "" when it picked or was not asked.
	PickRefusal string
	// PickReservation is the class of a pick the picker made with a
	// reservation, "" for one it called eligible and for a seat no picker
	// chose.
	PickReservation string
	// ModelWindow is the seat's window for the session's model alone, nil
	// when it reports none.
	ModelWindow *ModelWindow
}

// Inside reports whether the seat shows model inside its plan limits, and
// when it does not, why, in words for a report. It is true on positive
// evidence only (policy spec §6): a known account on this machine, a pick
// the picker called eligible when a picker chose it, and the model's own
// window, current, below fullyUsedPct, and read recently enough that its
// reporter still trusts the figure.
func (s Seat) Inside(model string) (bool, string) {
	switch {
	case s.OtherMachine != "":
		return false, fmt.Sprintf("a session on %s uses that machine's own login, whose limits cannot be read here", s.OtherMachine)
	case s.PickRefusal != "":
		return false, fmt.Sprintf("the account picker refused a %s session: %s", model, s.PickRefusal)
	case s.Account == "":
		return false, "no account is pinned, so the seat is not known before launch"
	case s.PickReservation != "":
		return false, fmt.Sprintf("the account picker chose %s as %s, not as eligible", s.Account, s.PickReservation)
	case s.ModelWindow == nil:
		return false, fmt.Sprintf("%s reports no usage window for %s", s.Account, model)
	case !s.ModelWindow.IsCurrent:
		return false, fmt.Sprintf("%s's %s is not the one now running", s.Account, windowName(s.ModelWindow.Label))
	case s.ModelWindow.UtilizationPct >= fullyUsedPct:
		return false, fmt.Sprintf("%s's %s is %s used", s.Account, windowName(s.ModelWindow.Label), WholePercent(s.ModelWindow.UtilizationPct))
	case s.ModelWindow.IsStale:
		// Checked after the bound above: a stale figure at or past it still
		// shows a window used up, which is the stronger thing to say.
		return false, fmt.Sprintf("the reading of %s's %s is stale, so it does not show room", s.Account, windowName(s.ModelWindow.Label))
	}
	return true, ""
}

// windowName is a window as a sentence names it: its label and the word, or
// "model window" for one its reporter gave no label.
func windowName(label string) string {
	if label == "" {
		return "model window"
	}
	return label + " window"
}

// highestPercentBelowFull is what a window that is nearly, and not quite,
// used up prints as.
const highestPercentBelowFull = 99

// WholePercent is a utilization as a report prints it, such as "96%". A
// figure below fullyUsedPct never prints as "100%": the seat rule counts
// 99.9% as room left, and a reason that read as spent beside a session that
// started on the model would contradict it.
func WholePercent(utilizationPct float64) string {
	rounded := int(math.Round(utilizationPct))
	if utilizationPct < fullyUsedPct && rounded > highestPercentBelowFull {
		rounded = highestPercentBelowFull
	}
	return fmt.Sprintf("%d%%", rounded)
}
