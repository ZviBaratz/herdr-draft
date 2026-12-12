package create

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ZviBaratz/herdr-draft/internal/clauth"
)

// feedResetsAt is the reset time every window in pinnedSeatFeed carries:
// after the harness's clock, which reads 2026-09-02, so each window is the
// one now running.
const feedResetsAt = "2026-09-05T00:00:00+00:00"

// What clauth's feed says about a profile's reading, as the keys it writes
// (https://github.com/uwuclxdy/clauth/blob/v0.15.2/wiki/Daemon.md#L153):
// one it trusts, and one it does not, here because its usage fetch is stuck.
const (
	freshReadingKeys = `"fetch_status": "Fresh", "stale": false`
	staleReadingKeys = `"fetch_status": "RateLimited", "stale": true`
)

// pinnedSeatFeed is clauth's status for one profile, alpha-1, parsed from
// the feed as clauth writes it: the week every model shares, fable's own
// week, and readingKeys, the profile's other keys as raw JSON. Parsed rather
// than built, so a key this build does not read is dropped here exactly as
// it is in production.
func pinnedSeatFeed(t *testing.T, weeklyUtilizationPct, fableUtilizationPct float64, readingKeys string) clauth.Status {
	t.Helper()
	feed := fmt.Sprintf(`{
  "schema": 2,
  "active_profile": "alpha-1",
  "profiles": [{
    "name": "alpha-1", "active": true, "auth_status": "ok", %s,
    "windows": [
      {"label": "7d", "utilization_pct": %v, "resets_at": %q},
      {"label": "7d fable", "utilization_pct": %v, "resets_at": %q}
    ]
  }]
}`, readingKeys, weeklyUtilizationPct, feedResetsAt, fableUtilizationPct, feedResetsAt)
	status, err := clauth.ParseStatus([]byte(feed))
	if err != nil {
		t.Fatalf("the feed does not parse: %v\n%s", err, feed)
	}
	if status.Degraded {
		t.Fatalf("the feed parsed as degraded:\n%s", feed)
	}
	return status
}

// Policy spec §6: unknown is not inside. A reading clauth marks stale is one
// it no longer trusts, so the room it shows on fable's week is not evidence:
// the week may have been used up since. The same figures on a fresh reading
// keep the session on fable, so the stale mark is the only reason it falls
// back.
func TestSeat_AStaleReadingIsNotEvidence(t *testing.T) {
	t.Run("fresh", func(t *testing.T) {
		h := newHarness(t)
		h.deps.Clauth = &fakeClauth{status: pinnedSeatFeed(t, 20, 40, freshReadingKeys)}
		out := classReport(t, h, "--class", "critical", "--account", "alpha-1")
		if out.LaunchOptions["model"] != "fable" || out.Policy.Fallback != nil {
			t.Errorf("launch model = %q, fallback = %+v; want fable and none", out.LaunchOptions["model"], out.Policy.Fallback)
		}
		if strings.Contains(h.stderr.String(), "may be out of date") {
			t.Errorf("stderr calls a fresh reading out of date:\n%s", h.stderr)
		}
	})
	t.Run("stale", func(t *testing.T) {
		h := newHarness(t)
		h.deps.Clauth = &fakeClauth{status: pinnedSeatFeed(t, 20, 40, staleReadingKeys)}
		out := classReport(t, h, "--class", "critical", "--account", "alpha-1")
		wantFallback(t, out, "the reading of alpha-1's 7d fable window is stale")
		if want := "class critical: usage windows may be out of date: clauth marks its reading of alpha-1 as stale"; !strings.Contains(h.stderr.String(), want) {
			t.Errorf("stderr lacks %q:\n%s", want, h.stderr)
		}
	})
}

// Usage only grows inside a window, so a stale figure is a floor: a week it
// shows nearly out is at least that far gone now. The window exception still
// fires on one, and still says the reading is stale.
func TestException_AStaleReadingStillShowsAWindowNearlyOut(t *testing.T) {
	h := newHarness(t)
	h.deps.Clauth = &fakeClauth{status: pinnedSeatFeed(t, 96, 40, staleReadingKeys)}

	if code := h.run("--title", "t", "--no-worktree", "--class", "routine", "--account", "alpha-1"); code != ExitException {
		t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitException, h.stderr)
	}
	for _, want := range []string{"exception window: alpha-1's 7d window is 96% used", "usage windows may be out of date: "} {
		if !strings.Contains(h.stderr.String(), want) {
			t.Errorf("stderr lacks %q:\n%s", want, h.stderr)
		}
	}
}

// A degraded status carries fields this build has not checked, so nothing
// past a profile's name is read from it: a fable class falls back although
// the status shows fable's week with room, and stderr says the windows were
// not checked.
func TestSeat_ADegradedStatusIsNoReading(t *testing.T) {
	h := newHarness(t)
	status := seatStatus()
	status.Schema, status.Degraded = 99, true
	h.deps.Clauth = &fakeClauth{status: status}

	out := classReport(t, h, "--class", "critical", "--account", "alpha-1")

	wantFallback(t, out, "alpha-1 reports no usage window for fable")
	if want := "class critical: usage windows not checked: clauth's status is degraded"; !strings.Contains(h.stderr.String(), want) {
		t.Errorf("stderr lacks %q:\n%s", want, h.stderr)
	}
}

// A pinned account's window whose reset time has passed kept the figure it
// ended on, which says nothing about the window now running: it is no window
// exception, however full it ended.
func TestException_APinnedWindowPastItsResetIsNotCounted(t *testing.T) {
	h := newHarness(t)
	resetAlready := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	resetsLater := time.Date(2026, 9, 5, 0, 0, 0, 0, time.UTC)
	h.deps.Clauth = &fakeClauth{status: clauth.Status{Schema: 1, ActiveProfile: "alpha-1", Profiles: []clauth.Profile{
		{Name: "alpha-1", Active: true, AuthStatus: "ok", Windows: []clauth.Window{
			{Label: "5h", UtilizationPct: 10, ResetsAt: &resetsLater},
			{Label: "7d", UtilizationPct: 96, ResetsAt: &resetAlready},
		}},
	}}}

	out := classReport(t, h, "--class", "routine", "--account", "alpha-1")

	if len(out.Policy.Exceptions) != 0 {
		t.Errorf("policy.exceptions = %+v, want none for a window that has reset", out.Policy.Exceptions)
	}
}

// A known limit, pinned so that it is visible: for a pinned account the only
// evidence is clauth's feed, and the feed publishes nothing about an
// account's spend cap (https://github.com/uwuclxdy/clauth/issues/93). So a
// seat whose cap is spent, with room on fable's own week, reads as inside
// and stays on fable.
//
// The figures are one real seat's on 2026-12-12: cap spent and enabled, the
// shared week at 56%, fable's at 47%. The `spend` key is written the way
// clauth's own usage cache holds it, which is where the feed would take it
// from. What a fable session on such a seat then meets is not known here.
// When the feed publishes the cap and the seat rule reads it, this is the
// test to rewrite.
func TestSeat_KnownLimit_APinnedSeatDoesNotReadTheSpendCap(t *testing.T) {
	h := newHarness(t)
	spentCapKeys := freshReadingKeys + `, "spend": {"enabled": true, "percent": 100.0}`
	h.deps.Clauth = &fakeClauth{status: pinnedSeatFeed(t, 56, 47, spentCapKeys)}

	out := classReport(t, h, "--class", "critical", "--account", "alpha-1")

	if out.LaunchOptions["model"] != "fable" || out.Policy.Fallback != nil {
		t.Errorf("launch model = %q, fallback = %+v; want fable and none: the cap is not read", out.LaunchOptions["model"], out.Policy.Fallback)
	}
}
