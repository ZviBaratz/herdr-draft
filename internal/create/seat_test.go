package create

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ZviBaratz/herdr-draft/internal/agentopts"
	"github.com/ZviBaratz/herdr-draft/internal/clauth"
	"github.com/ZviBaratz/herdr-draft/internal/picker"
)

// fableInsidePick is a picker's answer for a seat that shows fable inside
// its plan limits: an eligible pick with fable's own window running and
// part used.
func fableInsidePick() picker.Result {
	return picker.Result{
		Profile: "alpha-1", ConfigDir: "/dirs/alpha-1", Class: picker.ClassEligible,
		Usage: picker.Usage{
			FiveHour: fptr(10), Weekly: fptr(20),
			ModelWindow: &picker.ModelWindow{Label: "7d fable", Utilization: fptr(40), State: picker.WindowLive},
		},
	}
}

// opusPick is a picker's ordinary answer for an opus session: another
// account, with room on the windows every model shares.
func opusPick() picker.Result {
	return picker.Result{
		Profile: "alpha-2", ConfigDir: "/dirs/alpha-2", Class: picker.ClassEligible,
		Usage: picker.Usage{FiveHour: fptr(10), Weekly: fptr(20)},
	}
}

// pickerByModel is a picker that answers from the model it was told:
// forFable for a fable session, opusPick for any other.
func pickerByModel(forFable func() (picker.Result, error)) *fakePicker {
	return &fakePicker{answer: func(opts picker.Options) (picker.Result, error) {
		if opts.Model == "fable" {
			return forFable()
		}
		return opusPick(), nil
	}}
}

// realPicks is the calls a picker got that were not dry runs: the ones that
// write its ledger.
func realPicks(p *fakePicker) []picker.Options {
	var spent []picker.Options
	for _, call := range p.calls {
		if !call.DryRun {
			spent = append(spent, call)
		}
	}
	return spent
}

// decodeJSONReport is a create's --json.
func decodeJSONReport(t *testing.T, h *harness) jsonReport {
	t.Helper()
	var out jsonReport
	if err := json.Unmarshal([]byte(h.stdout.String()), &out); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, h.stdout)
	}
	return out
}

// wantFallback asserts a report says the session fell back from fable to
// opus at xhigh, and why.
func wantFallback(t *testing.T, out jsonReport, reasonPart string) {
	t.Helper()
	if got := out.LaunchOptions["model"]; got != "opus" {
		t.Errorf("launch model = %q, want opus", got)
	}
	if got := out.LaunchOptions["effort"]; got != "xhigh" {
		t.Errorf("launch effort = %q, want xhigh", got)
	}
	if out.Policy == nil || out.Policy.Fallback == nil {
		t.Fatalf("policy = %+v, want a fallback", out.Policy)
	}
	fallback := *out.Policy.Fallback
	if fallback.From != "fable" || fallback.Model != "opus" || fallback.Effort != "xhigh" {
		t.Errorf("policy.fallback = %+v, want fable to opus at xhigh", fallback)
	}
	if !strings.Contains(fallback.Reason, reasonPart) {
		t.Errorf("policy.fallback.reason = %q, want it to contain %q", fallback.Reason, reasonPart)
	}
	wantProvenance(t, out, "policy", "policy", "policy")
}

// Policy spec §6, with a picker choosing the seat: every way the picker's
// answer for a fable session falls short of positive evidence starts opus
// at xhigh on the seat the picker chooses for opus, and spends one pick,
// told opus.
func TestSeat_FableFallsBackOnThePickersAnswer(t *testing.T) {
	for _, tc := range []struct {
		name       string
		forFable   func() (picker.Result, error)
		reasonPart string
	}{
		{"the picker refuses", func() (picker.Result, error) {
			return picker.Result{}, &picker.RefusalError{Code: picker.ExitExhausted, Reason: "fable week spent everywhere"}
		}, "the account picker refused a fable session: fable week spent everywhere"},
		{"the pick is not called eligible", func() (picker.Result, error) {
			pick := fableInsidePick()
			pick.Class = "weekly-spent"
			return pick, nil
		}, "chose alpha-1 as weekly-spent, not as eligible"},
		{"no window for fable", func() (picker.Result, error) {
			pick := fableInsidePick()
			pick.Usage.ModelWindow = nil
			return pick, nil
		}, "alpha-1 reports no usage window for fable"},
		{"a window with no figure", func() (picker.Result, error) {
			pick := fableInsidePick()
			pick.Usage.ModelWindow.Utilization = nil
			return pick, nil
		}, "alpha-1 reports no usage window for fable"},
		{"a window that has reset", func() (picker.Result, error) {
			pick := fableInsidePick()
			pick.Usage.ModelWindow.State = "lapsed"
			return pick, nil
		}, "alpha-1's 7d fable window is not the one now running"},
		{"a window at 100%", func() (picker.Result, error) {
			pick := fableInsidePick()
			pick.Usage.ModelWindow.Utilization = fptr(100)
			return pick, nil
		}, "alpha-1's 7d fable window is 100% used"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			p := pickerByModel(tc.forFable)
			h.deps.Picker = p

			out := classReport(t, h, "--class", "critical")

			wantFallback(t, out, tc.reasonPart)
			if out.Account != "alpha-2" {
				t.Errorf("account = %q, want alpha-2, the picker's pick for opus", out.Account)
			}
			spent := realPicks(p)
			if len(spent) != 1 || spent[0].Model != "opus" || spent[0].Effort != "xhigh" {
				t.Errorf("real picks = %+v, want one, told opus at xhigh", spent)
			}
			if !strings.Contains(h.stderr.String(), "class critical: starting opus at xhigh in place of fable: ") {
				t.Errorf("stderr does not say the session fell back:\n%s", h.stderr)
			}
		})
	}
}

// A seat that shows fable inside plan limits keeps the class's own model
// and effort, and the report carries no fallback.
func TestSeat_FableStaysOnPositiveEvidence(t *testing.T) {
	h := newHarness(t)
	p := pickerByModel(func() (picker.Result, error) { return fableInsidePick(), nil })
	h.deps.Picker = p

	out := classReport(t, h, "--class", "critical")

	if want := (agentopts.Values{"model": "fable", "effort": "high", "permission_mode": "auto"}); !reflect.DeepEqual(out.LaunchOptions, want) {
		t.Errorf("launch_options = %v, want %v", out.LaunchOptions, want)
	}
	if out.Policy == nil || out.Policy.Fallback != nil {
		t.Errorf("policy = %+v, want no fallback", out.Policy)
	}
	if out.Account != "alpha-1" {
		t.Errorf("account = %q, want alpha-1", out.Account)
	}
	// The seat is judged on a dry run first, then picked once for real.
	if len(p.calls) != 2 || !p.calls[0].DryRun || p.calls[1].DryRun {
		t.Errorf("picker calls = %+v, want a dry run and then one real pick", p.calls)
	}
	if !p.calls[0].Strict || p.calls[0].Model != "fable" || p.calls[0].Effort != "high" {
		t.Errorf("the dry run was told %+v, want strict, fable at high", p.calls[0])
	}
}

// seatStatus is clauth's status for the pinned-seat cases: alpha-1 shows
// fable inside its limits, and each other profile is one way of not showing
// it. The harness's clock reads 2026-09-02.
func seatStatus() clauth.Status {
	resetsLater := time.Date(2026, 9, 5, 0, 0, 0, 0, time.UTC)
	resetAlready := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	shared := []clauth.Window{
		{Label: "5h", UtilizationPct: 10, ResetsAt: &resetsLater},
		{Label: "7d", UtilizationPct: 20, ResetsAt: &resetsLater},
	}
	withFableWindow := func(window clauth.Window) []clauth.Window {
		return append(append([]clauth.Window{}, shared...), window)
	}
	return clauth.Status{Schema: 1, ActiveProfile: "alpha-1", Profiles: []clauth.Profile{
		{Name: "alpha-1", Active: true, AuthStatus: "ok", Windows: withFableWindow(clauth.Window{Label: "7d fable", UtilizationPct: 40, ResetsAt: &resetsLater})},
		{Name: "unused", AuthStatus: "ok", Windows: withFableWindow(clauth.Window{Label: "7d fable", UtilizationPct: 0})},
		{Name: "no-fable", AuthStatus: "ok", Windows: shared},
		{Name: "spent", AuthStatus: "ok", Windows: withFableWindow(clauth.Window{Label: "7d fable", UtilizationPct: 100, ResetsAt: &resetsLater})},
		{Name: "lapsed", AuthStatus: "ok", Windows: withFableWindow(clauth.Window{Label: "7d fable", UtilizationPct: 40, ResetsAt: &resetAlready})},
		{Name: "no-usage", AuthStatus: "ok"},
	}}
}

// Policy spec §6, with the account pinned: clauth's status is the evidence,
// and unknown is not inside.
func TestSeat_PinnedAccountIsJudgedOnClauth(t *testing.T) {
	for _, tc := range []struct {
		account    string
		fallsBack  bool
		reasonPart string
	}{
		{"alpha-1", false, ""},
		// A week nothing has been used in has no reset time, and is current.
		{"unused", false, ""},
		{"no-fable", true, "no-fable reports no usage window for fable"},
		{"spent", true, "spent's 7d fable window is 100% used"},
		{"lapsed", true, "lapsed's 7d fable window is not the one now running"},
		{"no-usage", true, "no-usage reports no usage window for fable"},
		{"unlisted", true, "unlisted reports no usage window for fable"},
	} {
		t.Run(tc.account, func(t *testing.T) {
			h := newHarness(t)
			h.deps.Clauth = &fakeClauth{status: seatStatus()}
			// Configured, and never asked: the account is pinned.
			p := &fakePicker{res: opusPick()}
			h.deps.Picker = p

			out := classReport(t, h, "--class", "critical", "--account", tc.account)

			if len(p.calls) != 0 {
				t.Errorf("the picker was asked %d times for a pinned account", len(p.calls))
			}
			if !tc.fallsBack {
				if out.LaunchOptions["model"] != "fable" || out.Policy.Fallback != nil {
					t.Errorf("launch model = %q, fallback = %+v; want fable and none", out.LaunchOptions["model"], out.Policy.Fallback)
				}
				return
			}
			wantFallback(t, out, tc.reasonPart)
		})
	}
}

// With no reading at all, a pinned fable class falls back, and stderr says
// the windows were not checked.
func TestSeat_NoUsageReadingFallsBack(t *testing.T) {
	h := newHarness(t)
	out := classReport(t, h, "--class", "critical", "--account", "alpha-1")

	wantFallback(t, out, "alpha-1 reports no usage window for fable")
	if !strings.Contains(h.stderr.String(), "class critical: usage windows not checked: ") {
		t.Errorf("stderr does not say the windows were not checked:\n%s", h.stderr)
	}
}

// An unpinned session's seat is not known before launch: with no picker to
// ask, and for an explicit `--account active`, a fable class falls back.
func TestSeat_UnpinnedSeatIsUnknown(t *testing.T) {
	t.Run("no picker configured", func(t *testing.T) {
		h := newHarness(t)
		h.deps.Clauth = &fakeClauth{status: seatStatus()}
		out := classReport(t, h, "--class", "critical")
		wantFallback(t, out, "no account is pinned")
		if out.Account != "" {
			t.Errorf("account = %q, want none pinned", out.Account)
		}
	})
	t.Run("--account active beside a picker", func(t *testing.T) {
		h := newHarness(t)
		h.deps.Clauth = &fakeClauth{status: seatStatus()}
		p := &fakePicker{res: fableInsidePick()}
		h.deps.Picker = p
		out := classReport(t, h, "--class", "critical", "--account", "active")
		wantFallback(t, out, "no account is pinned")
		if len(p.calls) != 0 {
			t.Errorf("the picker was asked %d times for --account active", len(p.calls))
		}
	})
}

// A `[clauth] default` that names a profile is kept: the class does not
// replace it with the picker, and that profile is the seat.
func TestSeat_ConfiguredDefaultAccountIsKept(t *testing.T) {
	h := newHarness(t)
	writeConfig(t, h.env.ConfigDir, "[clauth]\ndefault = \"spent\"\n")
	h.deps.Clauth = &fakeClauth{status: seatStatus()}
	p := &fakePicker{res: fableInsidePick()}
	h.deps.Picker = p

	out := classReport(t, h, "--class", "critical")

	if out.Account != "spent" || len(p.calls) != 0 {
		t.Errorf("account = %q after %d picker calls, want spent and none", out.Account, len(p.calls))
	}
	wantFallback(t, out, "spent's 7d fable window is 100% used")
}

// On another machine a session uses that machine's own login, so a fable
// class always falls back there, and no picker is asked.
func TestSeat_AnotherMachineAlwaysFallsBack(t *testing.T) {
	h, _ := machineHarness(t)
	p := &fakePicker{res: fableInsidePick()}
	h.deps.Picker = p

	// --no-worktree, as every create on another machine in this package: a
	// worktree there is cut after a fetch over ssh, which nothing here fakes.
	if code := h.run("--title", "t", "--no-worktree", "--class", "critical", "--json"); code != ExitOK {
		t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitOK, h.stderr)
	}
	wantFallback(t, decodeJSONReport(t, h), "a session on dev (EC2) uses that machine's own login")
	if len(p.calls) != 0 {
		t.Errorf("the picker was asked %d times for a session on another machine", len(p.calls))
	}
}

// The rule covers the model the session would launch with, whoever named
// it: a --model fable beside a class falls back too, and an --effort beside
// the class is kept.
func TestSeat_CoversAModelFlagAndKeepsAnEffortFlag(t *testing.T) {
	h := newHarness(t)
	out := classReport(t, h, "--class", "routine", "--model", "fable")
	wantFallback(t, out, "no account is pinned")

	h = newHarness(t)
	out = classReport(t, h, "--class", "critical", "--effort", "medium")
	if out.LaunchOptions["model"] != "opus" || out.LaunchOptions["effort"] != "medium" {
		t.Errorf("launch_options = %v, want opus at the medium the flag asked for", out.LaunchOptions)
	}
	if out.Policy.Fallback == nil || out.Policy.Fallback.Effort != "medium" {
		t.Errorf("policy.fallback = %+v, want effort medium", out.Policy.Fallback)
	}
	wantProvenance(t, out, "policy", "flag", "policy")
}

// A create with no class is untouched: fable launches wherever it is asked
// for, and the picker is asked once, for real.
func TestSeat_NoClassNoRule(t *testing.T) {
	h := newHarness(t)
	p := &fakePicker{res: opusPick()}
	h.deps.Picker = p
	code := h.run("--title", "t", "--no-worktree", "--json", "--model", "fable", "--account", "auto")
	if code != ExitOK {
		t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitOK, h.stderr)
	}
	out := decodeJSONReport(t, h)
	if out.LaunchOptions["model"] != "fable" || out.Policy != nil {
		t.Errorf("launch model = %q, policy = %+v; want fable and no policy", out.LaunchOptions["model"], out.Policy)
	}
	if len(p.calls) != 1 || p.calls[0].DryRun {
		t.Errorf("picker calls = %+v, want one real pick", p.calls)
	}
}

// exceptionCase is one way an exception fires for `create --class routine`.
type exceptionCase struct {
	name string
	// setup prepares the harness, and returns the picker when the case has
	// one.
	setup func(t *testing.T) (*harness, *fakePicker)
	args  []string
	// exception is the exception's name, and reasonPart what stderr says.
	exception  string
	reasonPart string
	// acceptValue is what the refusal prints after --accept, and what the
	// repeated command passes: a window's names its account.
	acceptValue string
}

// weeklyAt is a picker that answers every session with alpha-1 at the given
// weekly utilization.
func weeklyAt(utilizationPct float64) *fakePicker {
	pick := opusPick()
	pick.Profile, pick.ConfigDir = "alpha-1", "/dirs/alpha-1"
	pick.Usage.Weekly = fptr(utilizationPct)
	return &fakePicker{res: pick}
}

func exceptionCases() []exceptionCase {
	return []exceptionCase{
		{
			name: "a window at 96% on the picker's pick",
			setup: func(t *testing.T) (*harness, *fakePicker) {
				h := newHarness(t)
				p := weeklyAt(96)
				h.deps.Picker = p
				return h, p
			},
			args:      []string{"--no-worktree"},
			exception: "window", reasonPart: "alpha-1's 7d window is 96% used", acceptValue: "window=alpha-1",
		},
		{
			name: "a window at 96% on a pinned account",
			setup: func(t *testing.T) (*harness, *fakePicker) {
				h := newHarness(t)
				h.deps.Clauth = &fakeClauth{status: usageStatus()}
				return h, nil
			},
			args:      []string{"--no-worktree", "--account", "alpha-1"},
			exception: "window", reasonPart: "alpha-1's 7d window is 96% used", acceptValue: "window=alpha-1",
		},
		{
			name: "a pick the picker did not call eligible",
			setup: func(t *testing.T) (*harness, *fakePicker) {
				h := newHarness(t)
				pick := opusPick()
				pick.Class, pick.Reason = "fallback", "no pool member was usable"
				p := &fakePicker{res: pick}
				h.deps.Picker = p
				return h, p
			},
			args:      []string{"--no-worktree"},
			exception: "window", reasonPart: "chose alpha-2 as fallback, not as eligible (no pool member was usable)", acceptValue: "window=alpha-2",
		},
		{
			name: "a machine other than the configured one",
			setup: func(t *testing.T) (*harness, *fakePicker) {
				h, _ := machineHarness(t)
				return h, nil
			},
			args:      []string{"--no-worktree", "--machine", "local"},
			exception: "machine", reasonPart: "--machine names local, and config.toml resolves dev (EC2) for this project", acceptValue: "machine",
		},
		{
			name: "a leftover extra argument",
			setup: func(t *testing.T) (*harness, *fakePicker) {
				h := newHarness(t)
				writeConfig(t, h.env.ConfigDir, "[agents.extra_args]\nclaude = [\"--model\", \"opus[1m]\", \"--dangerously-skip-permissions\"]\n")
				return h, nil
			},
			args:      []string{"--no-worktree"},
			exception: "extra-args", reasonPart: "[agents.extra_args] also passes the agent --dangerously-skip-permissions", acceptValue: "extra-args",
		},
	}
}

// Policy spec §7: each exception refuses a create and its dry run alike
// with exit 6, the reason on stderr, nothing on stdout and nothing created,
// and no pick spent. The same command with --accept goes ahead and reports
// what it accepted.
func TestException_RefusesUntilAccepted(t *testing.T) {
	for _, tc := range exceptionCases() {
		for _, dryRun := range []bool{false, true} {
			mode := "create"
			args := append([]string{"--title", "t", "--class", "routine", "--json"}, tc.args...)
			if dryRun {
				mode = "dry run"
				args = append(args, "--dry-run")
			}
			t.Run(tc.name+", "+mode, func(t *testing.T) {
				h, p := tc.setup(t)
				if code := h.run(args...); code != ExitException {
					t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitException, h.stderr)
				}
				stderr := h.stderr.String()
				if !strings.Contains(stderr, "exception "+tc.exception+": ") || !strings.Contains(stderr, tc.reasonPart) {
					t.Errorf("stderr does not name the exception and its reason (%q):\n%s", tc.reasonPart, stderr)
				}
				if !strings.HasSuffix(strings.TrimSpace(stderr), "repeat the command with --accept "+tc.acceptValue) {
					t.Errorf("stderr does not end by saying how to go ahead (--accept %s):\n%s", tc.acceptValue, stderr)
				}
				if h.stdout.Len() != 0 {
					t.Errorf("stdout = %q, want nothing", h.stdout)
				}
				if h.createdAnything() {
					t.Errorf("a refused create made something: %v", h.runner.calls)
				}
				if p != nil && len(realPicks(p)) != 0 {
					t.Errorf("a refused create spent a pick: %+v", p.calls)
				}

				accepting, p := tc.setup(t)
				if code := accepting.run(append(args, "--accept", tc.acceptValue)...); code != ExitOK {
					t.Fatalf("with --accept %s: exit = %d, want %d\nstderr: %s", tc.acceptValue, code, ExitOK, accepting.stderr)
				}
				out := decodeJSONReport(t, accepting)
				if out.Policy == nil || len(out.Policy.Exceptions) != 1 || out.Policy.Exceptions[0].Name != tc.exception {
					t.Fatalf("policy = %+v, want the one accepted exception %s", out.Policy, tc.exception)
				}
				if !strings.Contains(out.Policy.Exceptions[0].Reason, tc.reasonPart) {
					t.Errorf("policy.exceptions[0].reason = %q, want it to contain %q", out.Policy.Exceptions[0].Reason, tc.reasonPart)
				}
				if accepting.createdAnything() == dryRun {
					t.Errorf("created anything = %v for a %s", accepting.createdAnything(), mode)
				}
				if p != nil && len(realPicks(p)) == 1 == dryRun {
					t.Errorf("real picks = %d for a %s", len(realPicks(p)), mode)
				}
			})
		}
	}
}

// The window exception starts at 95%: a window below it refuses nothing.
func TestException_WindowBelowTheThresholdIsNoException(t *testing.T) {
	h := newHarness(t)
	h.deps.Picker = weeklyAt(94)
	out := classReport(t, h, "--class", "routine")
	if len(out.Policy.Exceptions) != 0 {
		t.Errorf("policy.exceptions = %+v, want none at 94%%", out.Policy.Exceptions)
	}
}

// A fable class whose own window is nearly out is still inside plan limits,
// so it stays on fable, and the window is an exception.
func TestException_AModelWindowNearlyOut(t *testing.T) {
	h := newHarness(t)
	h.deps.Picker = pickerByModel(func() (picker.Result, error) {
		pick := fableInsidePick()
		pick.Usage.ModelWindow.Utilization = fptr(96)
		return pick, nil
	})
	if code := h.run("--title", "t", "--no-worktree", "--class", "critical"); code != ExitException {
		t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitException, h.stderr)
	}
	if !strings.Contains(h.stderr.String(), "exception window: alpha-1's 7d fable window is 96% used") {
		t.Errorf("stderr does not name fable's own window:\n%s", h.stderr)
	}
}

// Naming the configured machine, by any of its names, is no exception.
func TestException_TheConfiguredMachineIsNoException(t *testing.T) {
	for _, selector := range []string{"dev", "dev (EC2)", "af09"} {
		h, _ := machineHarness(t)
		code := h.run("--title", "t", "--no-worktree", "--class", "routine", "--machine", selector, "--dry-run")
		if code != ExitOK {
			t.Errorf("--machine %q: exit = %d, want %d\nstderr: %s", selector, code, ExitOK, h.stderr)
		}
	}
}

// Every exception that fired is printed in one refusal, and each needs its
// own acceptance, in one --accept or two. With one of two accepted, only the
// other is named as an exception, and the value to repeat with is still the
// whole one: the yes already given, then the one still needed.
func TestException_SeveralAtOnce(t *testing.T) {
	newBoth := func(t *testing.T) *harness {
		h := newHarness(t)
		writeConfig(t, h.env.ConfigDir, "[agents.extra_args]\nclaude = [\"--verbose\"]\n")
		h.deps.Picker = weeklyAt(96)
		return h
	}
	base := []string{"--title", "t", "--no-worktree", "--class", "routine"}

	h := newBoth(t)
	if code := h.run(base...); code != ExitException {
		t.Fatalf("exit = %d, want %d", code, ExitException)
	}
	for _, want := range []string{"exception window: ", "exception extra-args: ", "--accept window=alpha-1,extra-args"} {
		if !strings.Contains(h.stderr.String(), want) {
			t.Errorf("stderr lacks %q:\n%s", want, h.stderr)
		}
	}

	h = newBoth(t)
	if code := h.run(append(base, "--accept", "window=alpha-1")...); code != ExitException {
		t.Fatalf("with one of two accepted: exit = %d, want %d", code, ExitException)
	}
	stderrWithOneAccepted := strings.TrimSpace(h.stderr.String())
	if strings.Contains(stderrWithOneAccepted, "exception window: ") || !strings.Contains(stderrWithOneAccepted, "exception extra-args: ") {
		t.Errorf("stderr should name only the exception still refused:\n%s", stderrWithOneAccepted)
	}
	if !strings.HasSuffix(stderrWithOneAccepted, "--accept window=alpha-1,extra-args") {
		t.Errorf("stderr should end with the whole value to repeat with, the yes already given first:\n%s", stderrWithOneAccepted)
	}

	for _, accept := range [][]string{{"--accept", "window=alpha-1,extra-args"}, {"--accept", "window=alpha-1", "--accept", "extra-args"}} {
		h = newBoth(t)
		if code := h.run(append(base, accept...)...); code != ExitOK {
			t.Errorf("%v: exit = %d, want %d\nstderr: %s", accept, code, ExitOK, h.stderr)
		}
	}
}

// --accept takes only the three names, an account beside `window` alone,
// and only beside a class.
func TestException_AcceptIsValidated(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--class", "routine", "--accept", "windows"}, `unknown --accept "windows": the exceptions are window, machine, extra-args`},
		{[]string{"--class", "routine", "--accept", "window,"}, `unknown --accept ""`},
		{[]string{"--class", "routine", "--accept", "machine=dev"}, "--accept machine names no account"},
		{[]string{"--class", "routine", "--accept", "window="}, "names no account: write it as window=ACCOUNT"},
		{[]string{"--accept", "window"}, "--accept goes with --class"},
	} {
		h := newHarness(t)
		if code := h.run(append([]string{"--title", "t", "--no-worktree"}, tc.args...)...); code != ExitUsage {
			t.Errorf("%v: exit = %d, want %d", tc.args, code, ExitUsage)
		}
		if !strings.Contains(h.stderr.String(), tc.want) {
			t.Errorf("%v: stderr lacks %q:\n%s", tc.args, tc.want, h.stderr)
		}
	}
}

// A picker that refuses the model the session launches with refuses the
// create as it always has: exit 2, and not an exception.
func TestException_APickerRefusalIsNotOne(t *testing.T) {
	h := newHarness(t)
	h.deps.Picker = &fakePicker{err: &picker.RefusalError{Code: picker.ExitExhausted, Reason: "pool exhausted"}}
	if code := h.run("--title", "t", "--no-worktree", "--class", "critical"); code != ExitUsage {
		t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitUsage, h.stderr)
	}
	if !strings.Contains(h.stderr.String(), "pool exhausted") || h.createdAnything() {
		t.Errorf("want the picker's reason and nothing created:\n%s", h.stderr)
	}
}

// The real pick is judged again. dryThenReal answers the dry runs with one
// seat and the real pick with another.
func dryThenReal(dry, spent picker.Result) *fakePicker {
	return &fakePicker{answer: func(opts picker.Options) (picker.Result, error) {
		if opts.DryRun {
			return dry, nil
		}
		return spent, nil
	}}
}

// A real pick that lands on a seat without the evidence falls back on that
// seat, with no second pick.
func TestSeat_TheRealPickIsJudgedAgain(t *testing.T) {
	h := newHarness(t)
	spentSeat := fableInsidePick()
	spentSeat.Profile, spentSeat.ConfigDir = "alpha-3", "/dirs/alpha-3"
	spentSeat.Usage.ModelWindow.Utilization = fptr(100)
	p := dryThenReal(fableInsidePick(), spentSeat)
	h.deps.Picker = p

	out := classReport(t, h, "--class", "critical")

	wantFallback(t, out, "alpha-3's 7d fable window is 100% used")
	if out.Account != "alpha-3" || len(realPicks(p)) != 1 {
		t.Errorf("account = %q after %d real picks, want alpha-3 and one", out.Account, len(realPicks(p)))
	}
}

// A window exception that appears only on the real pick still refuses, and
// says the pick is spent.
func TestException_OnTheRealPickSaysThePickIsSpent(t *testing.T) {
	h := newHarness(t)
	fullSeat := opusPick()
	fullSeat.Usage.Weekly = fptr(97)
	h.deps.Picker = dryThenReal(opusPick(), fullSeat)

	if code := h.run("--title", "t", "--no-worktree", "--class", "routine"); code != ExitException {
		t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitException, h.stderr)
	}
	stderr := h.stderr.String()
	if !strings.Contains(stderr, "exception window: alpha-2's 7d window is 97% used") || !strings.Contains(stderr, "the account picker's pick of alpha-2 is spent") {
		t.Errorf("stderr does not name the window and the spent pick:\n%s", stderr)
	}
	if h.createdAnything() {
		t.Errorf("a refused create made something: %v", h.runner.calls)
	}
}

// weeklyOn is a picker's ordinary answer for profile with its shared week at
// the given utilization.
func weeklyOn(profile string, utilizationPct float64) picker.Result {
	pick := opusPick()
	pick.Profile, pick.ConfigDir = profile, "/dirs/"+profile
	pick.Usage.Weekly = fptr(utilizationPct)
	return pick
}

// A refusal keeps a yes already given to another exception: with
// `extra-args` accepted and a window refused, the value to repeat with
// names both, so nothing a person said yes to is dropped by copying it.
func TestException_RefusalPrintsWhatWasAcceptedBesideWhatIsRefused(t *testing.T) {
	h := newHarness(t)
	writeConfig(t, h.env.ConfigDir, "[agents.extra_args]\nclaude = [\"--dangerously-skip-permissions\"]\n")
	h.deps.Picker = weeklyAt(96)

	code := h.run("--title", "t", "--no-worktree", "--class", "routine", "--accept", "extra-args", "--dry-run")

	if code != ExitException {
		t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitException, h.stderr)
	}
	const wholeValueToRepeatWith = "repeat the command with --accept extra-args,window=alpha-1"
	if stderr := strings.TrimSpace(h.stderr.String()); !strings.HasSuffix(stderr, wholeValueToRepeatWith) {
		t.Errorf("stderr does not end with %q:\n%s", wholeValueToRepeatWith, stderr)
	}
}

// What --json reports as accepted is about the account the session bills.
// When the real pick lands on another account than the dry run named, the
// dry run's window is not what a person's yes let through.
func TestException_AcceptedWindowIsTheBilledAccounts(t *testing.T) {
	t.Run("both accounts are nearly out, and a yes was given about each", func(t *testing.T) {
		h := newHarness(t)
		h.deps.Picker = dryThenReal(weeklyOn("alpha-1", 96), weeklyOn("alpha-2", 97))

		out := classReport(t, h, "--class", "routine", "--accept", "window=alpha-1,window=alpha-2")

		if out.Account != "alpha-2" || len(out.Policy.Exceptions) != 1 {
			t.Fatalf("account = %q, policy.exceptions = %+v; want alpha-2 and one exception", out.Account, out.Policy.Exceptions)
		}
		accepted := out.Policy.Exceptions[0]
		if want := "alpha-2's 7d window is 97% used"; !strings.Contains(accepted.Reason, want) || accepted.Account != "alpha-2" {
			t.Errorf("policy.exceptions[0] = %+v, want alpha-2's window (%q)", accepted, want)
		}
	})
	t.Run("only the dry run's account is nearly out", func(t *testing.T) {
		h := newHarness(t)
		h.deps.Picker = dryThenReal(weeklyOn("alpha-1", 96), weeklyOn("alpha-2", 20))

		out := classReport(t, h, "--class", "routine", "--accept", "window=alpha-1")

		if out.Account != "alpha-2" || len(out.Policy.Exceptions) != 0 {
			t.Errorf("account = %q, policy.exceptions = %+v; want alpha-2 and no exception", out.Account, out.Policy.Exceptions)
		}
	})
}

// A yes covers the account it was asked about (#431, row 3cr's finding 2).
// The dry run refused on alpha-1's window, a person said yes to that, and
// the real pick lands on alpha-2, whose own window is nearly out: the create
// refuses again, about alpha-2, and says the pick is spent. Before, the
// name alone matched, and the session started on an account nobody was
// asked about. What it prints to repeat with keeps the first yes beside the
// new one: the picker can hand out alpha-1 again, and a value that named
// alpha-2 alone would bring the first refusal back.
func TestException_AYesAboutOneAccountDoesNotCoverAnother(t *testing.T) {
	h := newHarness(t)
	h.deps.Picker = dryThenReal(weeklyOn("alpha-1", 96), weeklyOn("alpha-2", 97))

	code := h.run("--title", "t", "--no-worktree", "--class", "routine", "--accept", "window=alpha-1")

	if code != ExitException {
		t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitException, h.stderr)
	}
	stderr := h.stderr.String()
	for _, want := range []string{
		"exception window: alpha-2's 7d window is 97% used",
		"the account picker's pick of alpha-2 is spent",
	} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr lacks %q:\n%s", want, stderr)
		}
	}
	const wholeValueToRepeatWith = "repeat the command with --accept window=alpha-1,window=alpha-2"
	if !strings.HasSuffix(strings.TrimSpace(stderr), wholeValueToRepeatWith) {
		t.Errorf("stderr does not end with the first yes beside the new one (%q):\n%s", wholeValueToRepeatWith, stderr)
	}
	if h.createdAnything() {
		t.Errorf("a refused create made something: %v", h.runner.calls)
	}
}

// Where the account picker chooses the account, a yes that names none would
// cover whichever account it hands out, so it is a usage error, refused
// before the picker is asked anything. With the account pinned there is one
// account it can be about, and it stands.
func TestException_AYesNamesItsAccountWhereThePickerChooses(t *testing.T) {
	// The dry run refuses as the create does, or its exit 0 would no longer
	// mean the create goes ahead.
	for _, extraArgs := range [][]string{nil, {"--dry-run"}} {
		t.Run(fmt.Sprintf("the picker chooses %v", extraArgs), func(t *testing.T) {
			h := newHarness(t)
			p := weeklyAt(96)
			h.deps.Picker = p
			args := append([]string{"--title", "t", "--no-worktree", "--class", "routine", "--accept", "window"}, extraArgs...)

			code := h.run(args...)

			if code != ExitUsage {
				t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitUsage, h.stderr)
			}
			if want := "--accept window=ACCOUNT"; !strings.Contains(h.stderr.String(), want) {
				t.Errorf("stderr does not say how to write it (%q):\n%s", want, h.stderr)
			}
			if len(p.calls) != 0 || h.createdAnything() {
				t.Errorf("a usage error asked the picker %d times, created anything = %v", len(p.calls), h.createdAnything())
			}
		})
	}
	t.Run("the account is pinned", func(t *testing.T) {
		h := newHarness(t)
		h.deps.Clauth = &fakeClauth{status: usageStatus()}

		out := classReport(t, h, "--class", "routine", "--account", "alpha-1", "--accept", "window")

		if len(out.Policy.Exceptions) != 1 || out.Policy.Exceptions[0].Account != "alpha-1" {
			t.Errorf("policy.exceptions = %+v, want alpha-1's accepted window", out.Policy.Exceptions)
		}
		// docs/create.md names the key, and a caller reads it by that name.
		const documentedAccountKey = `"account": "alpha-1"`
		_, acceptedExceptions, hasExceptions := strings.Cut(h.stdout.String(), `"exceptions"`)
		if !hasExceptions || !strings.Contains(acceptedExceptions, documentedAccountKey) {
			t.Errorf("--json's accepted exception does not name its account as %s:\n%s", documentedAccountKey, acceptedExceptions)
		}
	})
}

// A Fable window at 99.9% is room left to the seat rule, so no line about it
// may read as spent (row 3cr's finding 7): the session starts on Fable
// beside a reason that says 99%.
func TestException_ANearlyFullWindowDoesNotReadAsSpent(t *testing.T) {
	h := newHarness(t)
	h.deps.Picker = pickerByModel(func() (picker.Result, error) {
		pick := fableInsidePick()
		pick.Usage.ModelWindow.Utilization = fptr(99.9)
		return pick, nil
	})

	out := classReport(t, h, "--class", "critical", "--accept", "window=alpha-1")

	if out.Policy.Fallback != nil || out.LaunchOptions["model"] != "fable" {
		t.Fatalf("launch_options = %v, fallback = %+v; want fable with no fallback at 99.9%%", out.LaunchOptions, out.Policy.Fallback)
	}
	const wantReason = "alpha-1's 7d fable window is 99% used"
	if len(out.Policy.Exceptions) != 1 || out.Policy.Exceptions[0].Reason != wantReason {
		t.Errorf("policy.exceptions = %+v, want the one reason %q", out.Policy.Exceptions, wantReason)
	}
	if stderr := h.stderr.String(); strings.Contains(stderr, "100% used") || !strings.Contains(stderr, wantReason) {
		t.Errorf("stderr reads the window as spent, or does not name it:\n%s", stderr)
	}
}
