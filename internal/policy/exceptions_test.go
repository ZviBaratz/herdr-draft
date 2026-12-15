package policy

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

// Policy spec §7: the three names, in the spec's order.
func TestExceptionNames(t *testing.T) {
	want := []string{"window", "machine", "extra-args"}
	if got := ExceptionNames(); !reflect.DeepEqual(got, want) {
		t.Errorf("ExceptionNames() = %v, want %v", got, want)
	}
	for _, name := range want {
		if !IsException(name) {
			t.Errorf("IsException(%q) = false", name)
		}
	}
	for _, name := range []string{"", "Window", "extra_args", "windows"} {
		if IsException(name) {
			t.Errorf("IsException(%q) = true", name)
		}
	}
}

// The window exception fires at 95% and not below it.
func TestWindowException_Threshold(t *testing.T) {
	for _, tc := range []struct {
		utilizationPct float64
		wantFires      bool
	}{
		{94, false}, {94.9, false}, {95, true}, {96, true}, {100, true},
	} {
		limiting := []UsageWindow{{Label: "5h", UtilizationPct: 10}, {Label: "7d", UtilizationPct: tc.utilizationPct}}
		exception, fires := WindowException("alpha-1", limiting, "", "")
		if fires != tc.wantFires {
			t.Errorf("a 7d window at %v%%: fires = %v, want %v", tc.utilizationPct, fires, tc.wantFires)
		}
		if fires && exception.Name != ExceptionWindow {
			t.Errorf("exception name = %q, want %q", exception.Name, ExceptionWindow)
		}
	}
}

func TestWindowException_Reasons(t *testing.T) {
	limiting := []UsageWindow{{Label: "5h", UtilizationPct: 12}, {Label: "7d", UtilizationPct: 96}, {Label: "7d opus", UtilizationPct: 99.6}}
	exception, fires := WindowException("alpha-1", limiting, "", "")
	if !fires {
		t.Fatal("fires = false, want true")
	}
	// 99.6% is not spent, so it does not read "100% used".
	wantReason := "alpha-1's 7d window is 96% used; alpha-1's 7d opus window is 99% used"
	if exception.Reason != wantReason {
		t.Errorf("reason = %q, want %q", exception.Reason, wantReason)
	}
	if exception.Account != "alpha-1" {
		t.Errorf("account = %q, want alpha-1: a yes to a window is about its account", exception.Account)
	}

	// A pick the picker did not call eligible fires with every window low.
	exception, fires = WindowException("alpha-0", []UsageWindow{{Label: "5h", UtilizationPct: 3}}, "fallback", "no pool member was usable")
	if !fires {
		t.Fatal("a pick with a reservation: fires = false, want true")
	}
	if want := "the account picker chose alpha-0 as fallback, not as eligible (no pool member was usable)"; exception.Reason != want {
		t.Errorf("reason = %q, want %q", exception.Reason, want)
	}

	if _, fires := WindowException("alpha-1", nil, "", ""); fires {
		t.Error("no window and no reservation: fires = true, want false")
	}
}

func TestMachineException(t *testing.T) {
	local := MachineRef{ID: "local", Label: "local"}
	dev := MachineRef{ID: "m-1", Label: "dev"}
	if _, fires := MachineException(dev, dev); fires {
		t.Error("the configured machine: fires = true, want false")
	}
	// The same machine under another name is the same machine.
	if _, fires := MachineException(MachineRef{ID: "m-1", Label: "dev-box"}, dev); fires {
		t.Error("the configured machine by another label: fires = true, want false")
	}
	exception, fires := MachineException(local, dev)
	if !fires || exception.Name != ExceptionMachine {
		t.Fatalf("local where config resolves dev: %+v, %v; want the machine exception", exception, fires)
	}
	if !strings.Contains(exception.Reason, "--machine names local") || !strings.Contains(exception.Reason, "resolves dev") {
		t.Errorf("reason = %q, want it to name both machines", exception.Reason)
	}
}

func TestExtraArgsException(t *testing.T) {
	if _, fires := ExtraArgsException(nil); fires {
		t.Error("nothing left over: fires = true, want false")
	}
	exception, fires := ExtraArgsException([]string{"--dangerously-skip-permissions", "--add-dir", "/tmp"})
	if !fires || exception.Name != ExceptionExtraArgs {
		t.Fatalf("leftover arguments: %+v, %v; want the extra-args exception", exception, fires)
	}
	if want := "[agents.extra_args] also passes the agent --dangerously-skip-permissions --add-dir /tmp"; exception.Reason != want {
		t.Errorf("reason = %q, want %q", exception.Reason, want)
	}
}

func TestSplitAccepted(t *testing.T) {
	fired := []Exception{{Name: ExceptionWindow, Reason: "w"}, {Name: ExceptionExtraArgs, Reason: "e"}}

	refused, accepted := SplitAccepted(fired, nil)
	if !reflect.DeepEqual(refused, fired) || accepted != nil {
		t.Errorf("nothing accepted: refused %v, accepted %v", refused, accepted)
	}

	refused, accepted = SplitAccepted(fired, []Acceptance{{Name: ExceptionWindow}, {Name: ExceptionMachine}})
	if !reflect.DeepEqual(refused, fired[1:]) || !reflect.DeepEqual(accepted, fired[:1]) {
		t.Errorf("window accepted: refused %v, accepted %v", refused, accepted)
	}

	refused, _ = SplitAccepted(fired, []Acceptance{{Name: ExceptionWindow}, {Name: ExceptionExtraArgs}})
	if refused != nil {
		t.Errorf("both accepted: refused %v, want none", refused)
	}
}

// A yes that named an account lets that account's window through and no
// other account's: the person was asked about one.
func TestSplitAccepted_AYesIsAboutOneAccountsWindow(t *testing.T) {
	windowOf := func(account string) Exception {
		return Exception{Name: ExceptionWindow, Reason: "w", Account: account}
	}
	yesAboutBeta := []Acceptance{{Name: ExceptionWindow, Account: "beta-2"}}

	if refused, _ := SplitAccepted([]Exception{windowOf("beta-2")}, yesAboutBeta); refused != nil {
		t.Errorf("the account the yes named: refused %v, want none", refused)
	}
	if refused, accepted := SplitAccepted([]Exception{windowOf("gamma-3")}, yesAboutBeta); len(refused) != 1 || accepted != nil {
		t.Errorf("another account's window: refused %v, accepted %v; want it refused", refused, accepted)
	}
	// The account is matched whole: beta-2 is not beta-20, nor beta.
	for _, nameSharingAPrefix := range []string{"beta-20", "beta"} {
		if refused, accepted := SplitAccepted([]Exception{windowOf(nameSharingAPrefix)}, yesAboutBeta); len(refused) != 1 || accepted != nil {
			t.Errorf("%s's window on a yes about beta-2: refused %v, accepted %v; want it refused", nameSharingAPrefix, refused, accepted)
		}
	}
	// Two yeses, each about its own account, cover both.
	bothYeses := append(yesAboutBeta, Acceptance{Name: ExceptionWindow, Account: "gamma-3"})
	if refused, _ := SplitAccepted([]Exception{windowOf("gamma-3")}, bothYeses); refused != nil {
		t.Errorf("a second yes about gamma-3: refused %v, want none", refused)
	}
}

func TestParseAcceptance(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  Acceptance
	}{
		{"window", Acceptance{Name: ExceptionWindow}},
		{"window=alpha-1", Acceptance{Name: ExceptionWindow, Account: "alpha-1"}},
		{"machine", Acceptance{Name: ExceptionMachine}},
		{"extra-args", Acceptance{Name: ExceptionExtraArgs}},
	} {
		got, err := ParseAcceptance(tc.value)
		if err != nil || got != tc.want {
			t.Errorf("ParseAcceptance(%q) = %+v, %v; want %+v", tc.value, got, err, tc.want)
		}
	}
	for _, tc := range []struct{ value, wantInError string }{
		{"windows", `unknown --accept "windows": the exceptions are window, machine, extra-args`},
		{"", `unknown --accept ""`},
		{"machine=dev", "--accept machine names no account"},
		{"window=", "names no account: write it as window=ACCOUNT"},
	} {
		_, err := ParseAcceptance(tc.value)
		if err == nil || !strings.Contains(err.Error(), tc.wantInError) {
			t.Errorf("ParseAcceptance(%q): error = %v, want it to contain %q", tc.value, err, tc.wantInError)
		}
	}
}

// What a refusal prints is what the next command passes, so a window's
// value names its account.
func TestException_AcceptValue(t *testing.T) {
	for _, tc := range []struct {
		exception Exception
		want      string
	}{
		{Exception{Name: ExceptionWindow, Account: "alpha-1"}, "window=alpha-1"},
		{Exception{Name: ExceptionWindow}, "window"},
		{Exception{Name: ExceptionMachine}, "machine"},
		{Exception{Name: ExceptionExtraArgs}, "extra-args"},
	} {
		if got := tc.exception.AcceptValue(); got != tc.want {
			t.Errorf("AcceptValue(%+v) = %q, want %q", tc.exception, got, tc.want)
		}
		// The printed value reads back as a yes that covers the exception.
		acceptance, err := ParseAcceptance(tc.want)
		if err != nil || !acceptance.covers(tc.exception) {
			t.Errorf("ParseAcceptance(%q) = %+v, %v; want a yes that covers %+v", tc.want, acceptance, err, tc.exception)
		}
	}
}

// A refusal after a yes prints the whole value to repeat with: every yes
// already given, then what is refused now. Printing the new one alone left
// a reader to guess whether it joins the first or replaces it (#431, row
// 3f's tabletop), and replacing it brings the first refusal back.
func TestAcceptValuesToRepeatWith(t *testing.T) {
	windowOf := func(account string) Exception {
		return Exception{Name: ExceptionWindow, Account: account}
	}
	for _, tc := range []struct {
		name         string
		alreadyGiven []Acceptance
		refused      []Exception
		want         []string
	}{
		{
			name:    "a first refusal names what it refused",
			refused: []Exception{windowOf("alpha-1"), {Name: ExceptionExtraArgs}},
			want:    []string{"window=alpha-1", "extra-args"},
		},
		{
			name:         "a second account's window joins the first",
			alreadyGiven: []Acceptance{{Name: ExceptionWindow, Account: "alpha-1"}},
			refused:      []Exception{windowOf("alpha-2")},
			want:         []string{"window=alpha-1", "window=alpha-2"},
		},
		{
			name:         "a yes to another exception is kept",
			alreadyGiven: []Acceptance{{Name: ExceptionExtraArgs}},
			refused:      []Exception{windowOf("alpha-1")},
			want:         []string{"extra-args", "window=alpha-1"},
		},
		{
			name: "a yes given twice is printed once",
			alreadyGiven: []Acceptance{
				{Name: ExceptionWindow, Account: "alpha-1"},
				{Name: ExceptionWindow, Account: "alpha-1"},
			},
			refused: []Exception{windowOf("alpha-2")},
			want:    []string{"window=alpha-1", "window=alpha-2"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := AcceptValuesToRepeatWith(tc.alreadyGiven, tc.refused)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("AcceptValuesToRepeatWith = %q, want %q", got, tc.want)
			}
			// What is printed, passed back, accepts everything refused.
			acceptances := make([]Acceptance, 0, len(got))
			for _, value := range got {
				acceptance, err := ParseAcceptance(value)
				if err != nil {
					t.Fatalf("ParseAcceptance(%q): %v", value, err)
				}
				acceptances = append(acceptances, acceptance)
			}
			if stillRefused, _ := SplitAccepted(tc.refused, acceptances); len(stillRefused) != 0 {
				t.Errorf("the printed value %q still leaves %+v refused", got, stillRefused)
			}
		})
	}
}
