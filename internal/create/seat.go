// seat.go is what `create --class` does beyond setting three options: the
// seat rule (policy spec §6) and the exceptions (§7).
//
// It is the last pre-flight step, where the account pick is, because it
// reads the seat the session would bill: the picker's dry run for an `auto`
// account, clauth's status for a pinned one. The rules themselves are
// internal/policy's, and pure; this file gathers what they are given and
// acts on what they say. Nothing here adds a field to plan.Input: a fallback
// rewrites two session options the form's `options` row offers.
package create

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os/exec"
	"strings"

	"github.com/ZviBaratz/herdr-draft/internal/agentopts"
	"github.com/ZviBaratz/herdr-draft/internal/clauth"
	"github.com/ZviBaratz/herdr-draft/internal/config"
	"github.com/ZviBaratz/herdr-draft/internal/defaults"
	"github.com/ZviBaratz/herdr-draft/internal/machine"
	"github.com/ZviBaratz/herdr-draft/internal/picker"
	"github.com/ZviBaratz/herdr-draft/internal/plan"
	"github.com/ZviBaratz/herdr-draft/internal/policy"
)

// policyFallback is a fallback the seat rule applied: the model the session
// would have launched with, what it launches with instead, and why.
type policyFallback struct {
	fromModel string
	model     string
	effort    string
	reason    string
}

// seatReading is one look at the seat a session would bill, before launch.
type seatReading struct {
	// seat is what the seat rule judges.
	seat policy.Seat
	// account names the account whose windows limiting holds. It can differ
	// from seat.Account: an unpinned session's seat is not known, and the
	// windows read for it are those of clauth's active profile.
	account string
	// limiting is the account's current windows that limit the session's
	// model, for the window exception.
	limiting []policy.UsageWindow
	// reservationReason is the picker's explanation of a pick it made with a
	// reservation.
	reservationReason string
	// unreadReason says why no usage could be read, "" when some was.
	unreadReason string
	// staleReason says why the windows read are the last figures known and
	// not current ones, "" when whoever reported them still trusts them.
	staleReason string
	// pick is the picker's answer when a picker chose the seat, and refusal
	// its refusal when it would not pick.
	pick    *picker.Result
	refusal *picker.RefusalError
}

// classAccountPin is the account pin of a create that named a class
// (policy spec §6). A class with nothing else pinning its account asks the
// configured picker, as `--account auto` does: an unpinned session's seat is
// not known before launch, so there would be nothing to apply the seat rule
// to. An --account flag, a `[clauth] default` that names a profile, clauth
// switched off and a missing picker each leave pin as it is.
func classAccountPin(req request, cfg config.Config, pin string, deps Deps) string {
	if !req.set["class"] || req.set["account"] || pin != "" {
		return pin
	}
	if cfg.Clauth.Enabled != nil && !*cfg.Clauth.Enabled {
		return pin
	}
	if accountPicker(cfg, deps) == nil {
		return pin
	}
	return clauthAuto
}

// machineRefOf is choice as the machine exception compares it.
func machineRefOf(choice machine.Choice) policy.MachineRef {
	if !choice.Remote() {
		return policy.MachineRef{ID: config.LocalMachine, Label: config.LocalMachine}
	}
	return policy.MachineRef{ID: choice.Info.ID, Label: choice.Label()}
}

// configuredMachineRef is the machine config.toml alone resolves for the
// project, which the machine exception compares --machine against. A
// selector that resolves to no saved machine is a machine of its own, so
// that any --machine differs from it.
func configuredMachineRef(ctx context.Context, cfg config.Config, t tiers, deps Deps) policy.MachineRef {
	selector, _, _ := defaults.Machine(cfg, t.projectKey)
	if selector == config.LocalMachine {
		return machineRefOf(machine.Choice{Selector: selector})
	}
	unresolved := policy.MachineRef{ID: "unresolved " + selector, Label: selector}
	saved, err := deps.Runner.MachineList(ctx)
	if err != nil {
		return unresolved
	}
	choice, err := machine.SelectOffered(saved, cfg.Machine.Offered(), selector)
	if err != nil {
		return unresolved
	}
	return machineRefOf(choice)
}

// errAcceptNamesNoAccount refuses `--accept window` where the account picker
// chooses the session's account.
var errAcceptNamesNoAccount = errors.New("--accept window names no account, and the account picker chooses this session's: " +
	"a yes is about one account's window, so write it as the refusal printed it, --accept window=ACCOUNT")

// applyClassPolicy is the seat rule and the exceptions for a create that
// named a class, and then the account pick. It returns false, with the exit
// code, when the create stops here.
//
// The order is the spec's. The seat is read without spending anything: an
// `auto` account's on the picker's dry run. A marked model the seat does not
// show inside plan limits is swapped for its fallback, and the seat is read
// again for the model the session will now launch with. Then every exception
// that fired and was not accepted refuses the create together, so one
// question to a person covers them. Only a create nothing is left to refuse
// makes the real pick, which writes the picker's ledger.
//
// An `auto` account is also checked for folder trust on each of the two
// picks, since only a pick names it (trust.go).
//
// The real pick is judged again, because the picker may answer differently
// the second time. A marked model falls back on the seat it picked, with no
// second pick. A window exception that appears only then still refuses, and
// says the pick is spent: the protocol has no verb for handing one back. So
// does the window of another account than a yes named (`--accept
// window=ACCOUNT`): a person was asked about one account's window, and the
// picker may hand out another's.
func applyClassPolicy(ctx context.Context, resolved *resolution, req request, deps Deps, cl *clauthOnce, trust *trustCheck) (int, bool) {
	stderr := deps.stderr()
	in := resolved.input
	accountSource := accountPicker(resolved.tiers.cfg, deps)
	acceptances := req.acceptances()
	// A yes is about one account's window, and here the picker chooses the
	// account, twice: a yes that names none would cover whichever it hands
	// out. Refused before anything is read, as the usage error it is.
	if in.AccountPin == clauthAuto && policy.AcceptsAnyAccountsWindow(acceptances) {
		return refuse(stderr, errAcceptNamesNoAccount), false
	}

	reading, err := readSeat(ctx, *resolved, in, accountSource, deps, cl)
	if err != nil {
		return refuse(stderr, err), false
	}
	if fallback := fallbackOnSeat(in, reading.seat); fallback != nil {
		in, resolved.fallback = withFallback(in, *fallback, req, resolved.provenance)
		reading, err = readSeat(ctx, *resolved, in, accountSource, deps, cl)
		if err != nil {
			return refuse(stderr, err), false
		}
	}
	// A picker that will not pick for the model the session launches with
	// refuses the create, as it does for `--account auto` without a class.
	if reading.refusal != nil {
		return refuse(stderr, reading.refusal), false
	}
	// The account the dry run named is checked for folder trust while
	// nothing is spent (trust.go). A named account was checked before this.
	if reading.pick != nil {
		if err := trust.refusalFor(ctx, reading.pick.Profile, false); err != nil {
			return refuse(stderr, err), false
		}
	}
	if reading.unreadReason != "" {
		fmt.Fprintf(stderr, "herdr-draft create: class %s: usage windows not checked: %s\n", resolved.class.Name, reading.unreadReason)
	}
	if reading.staleReason != "" {
		fmt.Fprintf(stderr, "herdr-draft create: class %s: usage windows may be out of date: %s\n", resolved.class.Name, reading.staleReason)
	}

	fired := firedExceptions(*resolved, req, in, reading)
	refused, accepted := policy.SplitAccepted(fired, acceptances)
	if len(refused) > 0 {
		return refuseExceptions(stderr, refused, acceptances, ""), false
	}
	resolved.accepted = accepted

	if in.AccountPin == clauthAuto {
		pick := *reading.pick
		if !req.dryRun {
			pick, err = pickAccount(ctx, in, accountSource, false)
			if err != nil {
				return refuse(stderr, err), false
			}
			// The real pick may name another account than the dry run did.
			if err := trust.refusalFor(ctx, pick.Profile, true); err != nil {
				return refuse(stderr, err), false
			}
			spentReading := readingOfPick(pick)
			if resolved.fallback == nil {
				if fallback := fallbackOnSeat(in, spentReading.seat); fallback != nil {
					in, resolved.fallback = withFallback(in, *fallback, req, resolved.provenance)
					// The window the picker reported is the marked model's,
					// and no longer the session's.
					spentReading.limiting = sharedWindowsOf(pick)
				}
			}
			var windowOnPick *policy.Exception
			if windowException, fires := windowExceptionOf(spentReading); fires {
				refusedNow, _ := policy.SplitAccepted([]policy.Exception{windowException}, acceptances)
				if len(refusedNow) > 0 {
					return refuseExceptions(stderr, refusedNow, acceptances, pick.Profile), false
				}
				windowOnPick = &windowException
			}
			resolved.accepted = withWindowExceptionOfPick(resolved.accepted, windowOnPick)
		}
		in.AccountPin = pick.Profile
		in.AccountConfigDir = pick.ConfigDir
		notes := notesFor(pick)
		for _, line := range notes.stderrLines {
			fmt.Fprintf(stderr, "herdr-draft create: account picker: %s\n", onOneLine(line))
		}
		resolved.pick = notes.reservation
	}
	if fallback := resolved.fallback; fallback != nil {
		startingOn := fallback.model
		if fallback.effort != "" {
			startingOn += " at " + fallback.effort
		}
		fmt.Fprintf(stderr, "herdr-draft create: class %s: starting %s in place of %s: %s\n",
			resolved.class.Name, startingOn, fallback.fromModel, fallback.reason)
	}
	resolved.input = in
	return ExitOK, true
}

// launchModel is the model the session would launch with: an option's, or
// what [agents.extra_args] passes for one left on inherit.
func launchModel(in plan.Input) string {
	return agentopts.Effective(in.AgentKind, in.ExtraArgs, in.AgentOptions)[agentopts.ModelOption]
}

// fallbackOnSeat is the fallback the seat rule applies to in on seat: nil
// for a model the policy does not mark, and for a marked one the seat shows
// inside plan limits.
func fallbackOnSeat(in plan.Input, seat policy.Seat) *policyFallback {
	model := launchModel(in)
	fallback, marked := policy.FallbackFor(model)
	if !marked {
		return nil
	}
	inside, whyNot := seat.Inside(model)
	if inside {
		return nil
	}
	return &policyFallback{fromModel: model, model: fallback.Model, effort: fallback.Effort, reason: whyNot}
}

// withFallback is in launching with fallback's model and effort, and prov
// saying the policy set them. An --effort flag given beside the class is
// kept, as a flag is over everything a class sets (policy spec §5); the
// model is replaced whoever named it, because the model is what the seat
// rule keeps from billing usage credits. The fallback comes back holding the
// effort the session launches with, "" when no flag of any source sets one.
func withFallback(in plan.Input, fallback policyFallback, req request, prov map[string]string) (plan.Input, *policyFallback) {
	options := maps.Clone(in.AgentOptions)
	if options == nil {
		options = agentopts.Values{}
	}
	options[agentopts.ModelOption] = fallback.model
	prov[defaults.FieldAgentOption(agentopts.ModelOption)] = provenancePolicy
	if !req.set[agentopts.FlagName(agentopts.EffortOption)] {
		options[agentopts.EffortOption] = fallback.effort
		prov[defaults.FieldAgentOption(agentopts.EffortOption)] = provenancePolicy
	}
	in.AgentOptions = options
	fallback.effort = agentopts.Effective(in.AgentKind, in.ExtraArgs, options)[agentopts.EffortOption]
	return in, &fallback
}

// readSeat reads the seat in would bill, spending nothing: another machine's
// is not readable, an `auto` account's is the picker's dry run, and any
// other is clauth's status. A picker's refusal is a reading, not an error:
// the seat rule falls back on one, and the caller refuses on the one that is
// left. Any other picker failure is an error.
func readSeat(ctx context.Context, resolved resolution, in plan.Input, accountSource picker.Source, deps Deps, cl *clauthOnce) (seatReading, error) {
	if in.Machine.Remote() {
		ownLogin := fmt.Sprintf("a session on %s uses that machine's own login", in.Machine.Label)
		return seatReading{seat: policy.Seat{OtherMachine: in.Machine.Label}, unreadReason: ownLogin}, nil
	}
	if in.AccountPin != clauthAuto {
		return readClauthSeat(ctx, resolved, in, deps, cl), nil
	}
	pick, err := pickAccount(ctx, in, accountSource, true)
	var refusal *picker.RefusalError
	if errors.As(err, &refusal) {
		return seatReading{seat: policy.Seat{PickRefusal: refusal.Short()}, refusal: refusal}, nil
	}
	if err != nil {
		return seatReading{}, err
	}
	return readingOfPick(pick), nil
}

// readingOfPick is the seat a picker's answer describes. The picker was told
// the session's model, so usage.model_window is that model's own window.
func readingOfPick(pick picker.Result) seatReading {
	reading := seatReading{
		seat:    policy.Seat{Account: pick.Profile},
		account: pick.Profile,
		pick:    &pick,
	}
	if reservation := reservationOf(pick); reservation != nil {
		reading.seat.PickReservation = reservation.Class
		reading.reservationReason = reservation.Reason
	}
	reading.limiting = sharedWindowsOf(pick)
	if window := pick.Usage.ModelWindow; window != nil && window.Utilization != nil {
		label := onOneLine(window.Label)
		reading.seat.ModelWindow = &policy.ModelWindow{Label: label, UtilizationPct: *window.Utilization, IsCurrent: window.IsCurrent()}
		if window.IsCurrent() {
			reading.limiting = append(reading.limiting, policy.UsageWindow{Label: label, UtilizationPct: *window.Utilization})
		}
	}
	if len(reading.limiting) == 0 {
		reading.unreadReason = fmt.Sprintf("the account picker reported no usage for %s", pick.Profile)
	}
	return reading
}

// The labels a picker's two shared windows go by here, which are clauth's
// own for the same windows.
const (
	fiveHourWindowLabel = "5h"
	weeklyWindowLabel   = "7d"
)

// sharedWindowsOf is the windows every model shares on the account a picker
// chose, each left out when the picker could not read it.
func sharedWindowsOf(pick picker.Result) []policy.UsageWindow {
	var shared []policy.UsageWindow
	if pick.Usage.FiveHour != nil {
		shared = append(shared, policy.UsageWindow{Label: fiveHourWindowLabel, UtilizationPct: *pick.Usage.FiveHour})
	}
	if pick.Usage.Weekly != nil {
		shared = append(shared, policy.UsageWindow{Label: weeklyWindowLabel, UtilizationPct: *pick.Usage.Weekly})
	}
	return shared
}

// readClauthSeat is the seat of a session whose account no picker chooses,
// from clauth's status: the pinned profile's windows, or with nothing pinned
// those of clauth's active profile, which is what a dry run's account_usage
// reports. An unpinned session's seat stays unknown to the seat rule, so
// only the window exception reads the active profile's windows.
//
// Every way the status cannot be read leaves a reason and no windows; a
// reading clauth marks stale leaves a reason and its windows. A
// read that failed is marked as said, so dryRunUsage does not print it
// again; clauth simply not being installed is not an error worth a line of
// its own, as it is not there (#88).
func readClauthSeat(ctx context.Context, resolved resolution, in plan.Input, deps Deps, cl *clauthOnce) seatReading {
	reading := seatReading{seat: policy.Seat{Account: in.AccountPin}, account: in.AccountPin}
	if deps.Clauth == nil || !clauthEnabled(resolved) {
		reading.unreadReason = "clauth is not in use"
		return reading
	}
	status, err := cl.get(ctx)
	switch {
	case errors.Is(err, exec.ErrNotFound):
		reading.unreadReason = "clauth is not installed"
		return reading
	case err != nil:
		reading.unreadReason = fmt.Sprintf("clauth's status could not be read: %v", err)
		cl.said = true
		return reading
	case status.Degraded:
		reading.unreadReason = fmt.Sprintf("clauth's status is degraded (%s)", degradedBecause(status))
		return reading
	}
	profileName := cmp.Or(in.AccountPin, status.ActiveProfile)
	profile, reported := profileNamed(status, profileName)
	if !reported || len(profile.Windows) == 0 {
		reading.unreadReason = fmt.Sprintf("clauth reports no usage for %s", cmp.Or(profileName, "the active account"))
		return reading
	}
	reading.account = profile.Name
	// A reading clauth no longer trusts still holds its last figures. They
	// stay, because a figure can only have grown since: the window exception
	// reads them as floors, and the seat rule takes none as showing room.
	if profile.Stale {
		reading.staleReason = fmt.Sprintf("clauth marks its reading of %s as stale", profile.Name)
	}

	now := deps.now()
	model := launchModel(in)
	if window, found := clauth.ModelWindowOf(profile, model); found {
		reading.seat.ModelWindow = &policy.ModelWindow{
			Label:          window.Label,
			UtilizationPct: window.UtilizationPct,
			IsCurrent:      window.IsCurrentAt(now),
			IsStale:        profile.Stale,
		}
	}
	for _, window := range clauth.WindowsLimiting(profile, model) {
		if window.IsCurrentAt(now) {
			reading.limiting = append(reading.limiting, policy.UsageWindow{Label: window.Label, UtilizationPct: window.UtilizationPct})
		}
	}
	return reading
}

// profileNamed is the profile clauth reports under name, and false when it
// reports none or name is empty.
func profileNamed(status clauth.Status, name string) (clauth.Profile, bool) {
	for _, profile := range status.Profiles {
		if name != "" && profile.Name == name {
			return profile, true
		}
	}
	return clauth.Profile{}, false
}

// windowExceptionOf is the window exception for one reading of the seat.
func windowExceptionOf(reading seatReading) (policy.Exception, bool) {
	return policy.WindowException(reading.account, reading.limiting, reading.seat.PickReservation, reading.reservationReason)
}

// firedExceptions is every exception that fires for this create (policy
// spec §7), in the spec's order.
func firedExceptions(resolved resolution, req request, in plan.Input, reading seatReading) []policy.Exception {
	var fired []policy.Exception
	if exception, fires := windowExceptionOf(reading); fires {
		fired = append(fired, exception)
	}
	if req.set["machine"] {
		if exception, fires := policy.MachineException(machineRefOf(resolved.machine), resolved.configuredMachine); fires {
			fired = append(fired, exception)
		}
	}
	leftover := agentopts.Leftover(in.AgentKind, in.ExtraArgs, in.AgentOptions)
	if exception, fires := policy.ExtraArgsException(leftover); fires {
		fired = append(fired, exception)
	}
	return fired
}

// withWindowExceptionOfPick is accepted with its window exception replaced
// by the one the real pick fired, windowOnPick, or dropped when that is nil.
// The dry run's was about the account the picker named then; what a person's
// yes let through is the window of the account the session bills. The window
// exception stays first, where the spec's order has it.
func withWindowExceptionOfPick(accepted []policy.Exception, windowOnPick *policy.Exception) []policy.Exception {
	onPick := make([]policy.Exception, 0, len(accepted)+1)
	if windowOnPick != nil {
		onPick = append(onPick, *windowOnPick)
	}
	for _, exception := range accepted {
		if exception.Name != policy.ExceptionWindow {
			onPick = append(onPick, exception)
		}
	}
	return onPick
}

// refuseExceptions prints why a create --class stopped on exceptions nobody
// accepted, and returns ExitException: one line an exception, then what to
// do. spentPick names the account of a pick already made when the exception
// appeared, "" when nothing was spent. The --accept it prints names a
// window's account (policy.Exception.AcceptValue), so the yes a person gives
// to this refusal covers the account this refusal named. It is the whole
// value to repeat with: alreadyAccepted, what --accept carried into this
// run, comes first, so copying it drops no earlier yes.
func refuseExceptions(stderr io.Writer, refused []policy.Exception, alreadyAccepted []policy.Acceptance, spentPick string) int {
	for _, exception := range refused {
		fmt.Fprintf(stderr, "herdr-draft create: exception %s: %s\n", exception.Name, exception.Reason)
	}
	acceptValues := policy.AcceptValuesToRepeatWith(alreadyAccepted, refused)
	nothingCreated := "nothing was created"
	if spentPick != "" {
		nothingCreated += ", and the account picker's pick of " + spentPick + " is spent"
	}
	acceptFlag := "--accept " + strings.Join(acceptValues, exceptionNameSeparator)
	fmt.Fprintf(stderr, "herdr-draft create: %s. A class does not decide this: ask a person, then repeat the command with %s\n", nothingCreated, acceptFlag)
	return ExitException
}
