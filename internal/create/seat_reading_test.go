package create

import (
	"fmt"
	"strings"
	"testing"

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
