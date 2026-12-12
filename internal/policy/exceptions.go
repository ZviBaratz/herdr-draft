// exceptions.go is the three things a class does not decide (policy spec
// §7). `create --class` refuses on one by itself, and a caller that asked a
// person and got a yes repeats the command with `--accept NAME`.
package policy

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ZviBaratz/herdr-draft/internal/clauth"
)

// The exceptions' names, as --accept takes them and a refusal prints them.
const (
	// ExceptionWindow is a usage window that limits the session's model at
	// or above WindowExceptionPct, or a pick the picker did not call
	// eligible.
	ExceptionWindow = "window"
	// ExceptionMachine is a --machine other than the one config.toml
	// resolves for the project.
	ExceptionMachine = "machine"
	// ExceptionExtraArgs is an [agents.extra_args] argument that reaches the
	// agent beside the session's options.
	ExceptionExtraArgs = "extra-args"
)

// WindowExceptionPct is the utilization at or above which a window fires
// ExceptionWindow: the figure the popup marks a window at, so a person is
// given one number for "nearly out".
const WindowExceptionPct = clauth.WarnThreshold

// ExceptionNames is every exception's name, in the order the spec lists
// them.
func ExceptionNames() []string {
	return []string{ExceptionWindow, ExceptionMachine, ExceptionExtraArgs}
}

// IsException reports whether name names an exception.
func IsException(name string) bool { return slices.Contains(ExceptionNames(), name) }

// Exception is one exception that fired, and why, in words for a person
// deciding whether to accept it.
type Exception struct {
	Name   string
	Reason string
}

// UsageWindow is one usage window that limits the session's model on the
// seat it would bill: a window every model shares, or the model's own.
type UsageWindow struct {
	Label          string
	UtilizationPct float64
}

// WindowException fires for a seat with a limiting window at or above
// WindowExceptionPct, or one the account picker chose with a reservation.
// account names the seat; limiting is its current windows that limit the
// session's model; reservation is the picker's class for a pick it did not
// call eligible, "" otherwise, and reservationReason its explanation.
func WindowException(account string, limiting []UsageWindow, reservation, reservationReason string) (Exception, bool) {
	var reasons []string
	if reservation != "" {
		reservationSentence := fmt.Sprintf("the account picker chose %s as %s, not as eligible", account, reservation)
		if reservationReason != "" {
			reservationSentence += " (" + reservationReason + ")"
		}
		reasons = append(reasons, reservationSentence)
	}
	for _, window := range limiting {
		if window.UtilizationPct >= WindowExceptionPct {
			reasons = append(reasons, fmt.Sprintf("%s's %s is %s used", account, windowName(window.Label), wholePercent(window.UtilizationPct)))
		}
	}
	if len(reasons) == 0 {
		return Exception{}, false
	}
	return Exception{Name: ExceptionWindow, Reason: strings.Join(reasons, "; ")}, true
}

// MachineRef is one machine as ExceptionMachine compares it: ID is what
// makes two selectors the same machine, Label what a person calls it.
type MachineRef struct {
	ID    string
	Label string
}

// MachineException fires when --machine named a machine other than the one
// config.toml resolves for the project. It is the caller's to call only when
// the flag was given: asked is the flag's machine, configured the one the
// configuration alone resolves.
func MachineException(asked, configured MachineRef) (Exception, bool) {
	if asked.ID == configured.ID {
		return Exception{}, false
	}
	reason := fmt.Sprintf("--machine names %s, and config.toml resolves %s for this project", asked.Label, configured.Label)
	return Exception{Name: ExceptionMachine, Reason: reason}, true
}

// ExtraArgsException fires when [agents.extra_args] passes the agent any
// argument beside the session's options. leftover is those arguments
// (agentopts.Leftover). Every one counts, and not a list of flags known to
// widen permissions, because such a list goes stale with the agent's
// releases.
func ExtraArgsException(leftover []string) (Exception, bool) {
	if len(leftover) == 0 {
		return Exception{}, false
	}
	reason := "[agents.extra_args] also passes the agent " + strings.Join(leftover, " ")
	return Exception{Name: ExceptionExtraArgs, Reason: reason}, true
}

// SplitAccepted divides the exceptions that fired into those the caller did
// not accept, which refuse the create, and those it did.
func SplitAccepted(fired []Exception, acceptedNames []string) (refused, accepted []Exception) {
	for _, exception := range fired {
		if slices.Contains(acceptedNames, exception.Name) {
			accepted = append(accepted, exception)
			continue
		}
		refused = append(refused, exception)
	}
	return refused, accepted
}
