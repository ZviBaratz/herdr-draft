package form

import (
	"testing"
	"time"

	"github.com/ZviBaratz/herdr-draft/internal/clauth"
)

// resetCellOf is the list's reset cell, its last, for status' only profile.
func resetCellOf(f *AccountField) string {
	cells := f.profileItem(f.status.Profiles[0], accountListWhole).Cells
	return cells[len(cells)-1]
}

// A row marked `rate limited` counts down only for the window that is in its
// way (#399): the countdown's own window has to be the only one at or past the
// threshold. A row with any other mark, or none, keeps its countdown.
func TestAccountResetCountsDownOnlyForTheWindowInTheWay(t *testing.T) {
	const (
		fiveHourReset = "in 2h11m"
		weeklyReset   = "in 4d14h"
		justUnder     = accountWarnThreshold - 1
	)
	fiveHour := func(utilizationPct float64) clauth.Window {
		return clauth.Window{Label: "5h", UtilizationPct: utilizationPct, ResetsAt: resetIn(2*time.Hour + 11*time.Minute)}
	}
	weekly := func(utilizationPct float64) clauth.Window {
		return clauth.Window{Label: "7d", UtilizationPct: utilizationPct, ResetsAt: resetIn(4*24*time.Hour + 14*time.Hour)}
	}
	fable := func(utilizationPct float64) clauth.Window {
		return clauth.Window{Label: fableWindowLabel, UtilizationPct: utilizationPct, ResetsAt: resetIn(3 * time.Hour)}
	}
	withoutReset := func(window clauth.Window) clauth.Window {
		window.ResetsAt = nil
		return window
	}

	for _, tc := range []struct {
		name       string
		authStatus string
		windows    []clauth.Window
		wantBadge  string
		wantReset  string
	}{
		{"nothing spent", clauth.AuthOK,
			[]clauth.Window{fiveHour(justUnder), weekly(justUnder), fable(justUnder)}, "", fiveHourReset},
		{"the five-hour window alone", clauth.AuthOK,
			[]clauth.Window{fiveHour(accountWarnThreshold), weekly(justUnder), fable(justUnder)}, accountWarnRateLimited, fiveHourReset},
		{"the weekly window alone", clauth.AuthOK,
			[]clauth.Window{fiveHour(12), weekly(accountWarnThreshold)}, accountWarnRateLimited, ""},
		{"a model's window alone", clauth.AuthOK,
			[]clauth.Window{fiveHour(12), weekly(65), fable(accountWarnThreshold)}, accountWarnRateLimited, ""},
		{"the five-hour and the weekly window", clauth.AuthOK,
			[]clauth.Window{fiveHour(100), weekly(100)}, accountWarnRateLimited, ""},
		{"the five-hour window and a model's", clauth.AuthOK,
			[]clauth.Window{fiveHour(100), weekly(65), fable(100)}, accountWarnRateLimited, ""},
		{"the weekly window, which the countdown belongs to", clauth.AuthOK,
			[]clauth.Window{withoutReset(fiveHour(0)), weekly(100)}, accountWarnRateLimited, weeklyReset},
		{"a five-hour window with no reset, beside the weekly countdown", clauth.AuthOK,
			[]clauth.Window{withoutReset(fiveHour(100)), weekly(40)}, accountWarnRateLimited, ""},
		{"expired and spent, which is marked rate limited", clauth.AuthExpired,
			[]clauth.Window{fiveHour(12), weekly(100)}, accountWarnRateLimited, ""},
		{"an unfamiliar auth state and spent, which is marked rate limited", "quarantined",
			[]clauth.Window{fiveHour(12), weekly(100)}, accountWarnRateLimited, ""},
		{"expired and not spent", clauth.AuthExpired,
			[]clauth.Window{fiveHour(12), weekly(40)}, accountWarnAuthExpired, fiveHourReset},
		{"auth failed and spent, which is not", clauth.AuthBroken,
			[]clauth.Window{fiveHour(100), weekly(100)}, accountWarnAuthFailed, fiveHourReset},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status := clauth.Status{Schema: 2, Profiles: []clauth.Profile{
				{Name: "alpha-1", Tier: "Max 20x", AuthStatus: tc.authStatus, Windows: tc.windows},
			}}
			// No window is named for the session, so the list draws no
			// model's window; one that is spent counts all the same.
			f := accountFieldOver(status, "")
			if got := f.profileItem(status.Profiles[0], accountListWhole).Badge; got != tc.wantBadge {
				t.Errorf("badge = %q, want %q", got, tc.wantBadge)
			}
			if got := resetCellOf(f); got != tc.wantReset {
				t.Errorf("reset cell = %q, want %q", got, tc.wantReset)
			}
		})
	}
}
