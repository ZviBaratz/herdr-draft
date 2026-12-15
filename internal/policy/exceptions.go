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
	// Account is the account a window exception is about, "" for the other
	// exceptions and for a window on a seat nobody could name.
	Account string
}

// acceptanceAccountSeparator divides an exception's name from the account a
// yes was about, in one --accept value: `window=alpha-1`.
const acceptanceAccountSeparator = "="

// Acceptance is one exception a person said yes to, as --accept names it.
type Acceptance struct {
	// Name is the exception's name.
	Name string
	// Account is the account the yes was about, "" for a yes that named
	// none. Only a window exception is about an account.
	Account string
}

// ParseAcceptance reads one --accept value: an exception's name, or
// `window=ACCOUNT` for a yes about one account's window. An account is
// refused beside any other name, since no other exception is about one.
func ParseAcceptance(value string) (Acceptance, error) {
	name, account, hasAccount := strings.Cut(value, acceptanceAccountSeparator)
	if !IsException(name) {
		knownExceptions := strings.Join(ExceptionNames(), ", ")
		return Acceptance{}, fmt.Errorf("unknown --accept %q: the exceptions are %s", value, knownExceptions)
	}
	if !hasAccount {
		return Acceptance{Name: name}, nil
	}
	if name != ExceptionWindow {
		return Acceptance{}, fmt.Errorf("--accept %s names no account: only %s is about one, as %s", name, ExceptionWindow, windowOfAccount("ACCOUNT"))
	}
	if account == "" {
		return Acceptance{}, fmt.Errorf("--accept %q names no account: write it as %s", value, windowOfAccount("ACCOUNT"))
	}
	return Acceptance{Name: name, Account: account}, nil
}

// windowOfAccount is the --accept value for a yes about account's window.
func windowOfAccount(account string) string {
	return ExceptionWindow + acceptanceAccountSeparator + account
}

// AcceptValue is the --accept value that accepts this exception and no
// other: a window exception's names its account, so a yes about one
// account's window does not let another account's through.
func (e Exception) AcceptValue() string {
	if e.Name == ExceptionWindow && e.Account != "" {
		return windowOfAccount(e.Account)
	}
	return e.Name
}

// value is the --accept value that says this yes again.
func (a Acceptance) value() string {
	if a.Account != "" {
		return windowOfAccount(a.Account)
	}
	return a.Name
}

// AcceptValuesToRepeatWith is every --accept value the command a refusal
// asks for must carry: each yes already given, once and in the order given,
// then each exception refused now. A refusal that printed the new values
// alone left its reader to guess whether they join the earlier ones or
// replace them, and an account picker can hand out the first account again.
func AcceptValuesToRepeatWith(alreadyGiven []Acceptance, refused []Exception) []string {
	values := make([]string, 0, len(alreadyGiven)+len(refused))
	for _, acceptance := range alreadyGiven {
		if given := acceptance.value(); !slices.Contains(values, given) {
			values = append(values, given)
		}
	}
	for _, exception := range refused {
		if needed := exception.AcceptValue(); !slices.Contains(values, needed) {
			values = append(values, needed)
		}
	}
	return values
}

// covers reports whether this yes is about exception: the same name, and
// the same account when the yes named one.
func (a Acceptance) covers(exception Exception) bool {
	if a.Name != exception.Name {
		return false
	}
	return a.Account == "" || a.Account == exception.Account
}

// AcceptsAnyAccountsWindow reports whether accepted holds a yes to a window
// that names no account. Where an account picker chooses the session's
// account, such a yes would cover whichever account the picker hands out.
func AcceptsAnyAccountsWindow(accepted []Acceptance) bool {
	return slices.ContainsFunc(accepted, func(acceptance Acceptance) bool {
		return acceptance.Name == ExceptionWindow && acceptance.Account == ""
	})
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
			reasons = append(reasons, fmt.Sprintf("%s's %s is %s used", account, windowName(window.Label), WholePercent(window.UtilizationPct)))
		}
	}
	if len(reasons) == 0 {
		return Exception{}, false
	}
	return Exception{Name: ExceptionWindow, Reason: strings.Join(reasons, "; "), Account: account}, true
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
// not accept, which refuse the create, and those it did. A yes that named
// an account accepts that account's window and no other.
func SplitAccepted(fired []Exception, acceptances []Acceptance) (refused, accepted []Exception) {
	for _, exception := range fired {
		isAccepted := slices.ContainsFunc(acceptances, func(acceptance Acceptance) bool {
			return acceptance.covers(exception)
		})
		if isAccepted {
			accepted = append(accepted, exception)
			continue
		}
		refused = append(refused, exception)
	}
	return refused, accepted
}
