package clauth

import (
	"slices"
	"testing"
	"time"
)

// statusWithLabels is a status whose profiles each report the windows named
// by one slice of labels, at an arbitrary figure: the matcher reads labels
// alone.
func statusWithLabels(profileLabels ...[]string) Status {
	status := Status{Schema: 2}
	for _, labels := range profileLabels {
		var windows []Window
		for _, label := range labels {
			windows = append(windows, Window{Label: label, UtilizationPct: 50})
		}
		status.Profiles = append(status.Profiles, Profile{Name: "p", Windows: windows})
	}
	return status
}

// TestModelWindowLabel is the rule #385 shows the session model's own
// window by: the label whose first word after `7d ` is a whole word of the
// model, when exactly one label across the profiles is that, and "" in
// every case it cannot tell.
func TestModelWindowLabel(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status Status
		model  string
		want   string
	}{
		{"an alias", statusWithLabels([]string{"5h", "7d", "7d fable"}), "fable", "7d fable"},
		{"a full model id", statusWithLabels([]string{"7d", "7d fable"}), "claude-fable-5-2", "7d fable"},
		{"a context suffix", statusWithLabels([]string{"7d", "7d opus"}), "opus[1m]", "7d opus"},
		{"a full id with a context suffix", statusWithLabels([]string{"7d opus"}), "claude-opus-5[1m]", "7d opus"},
		{"a label with a version after the name", statusWithLabels([]string{"7d sonnet 5"}), "sonnet", "7d sonnet 5"},
		{"clauth's documented capitalised spelling", statusWithLabels([]string{"7d Opus"}), "opus", "7d Opus"},
		{"a model typed in capitals", statusWithLabels([]string{"7d fable"}), "Fable", "7d fable"},
		{"a window only some profiles report", statusWithLabels([]string{"7d"}, []string{"7d", "7d fable"}), "fable", "7d fable"},
		{"the same window on every profile", statusWithLabels([]string{"7d fable"}, []string{"7d fable"}), "fable", "7d fable"},

		{"no model on the launch", statusWithLabels([]string{"7d fable"}), "", ""},
		{"a model with no window of its own", statusWithLabels([]string{"5h", "7d", "7d fable"}), "sonnet", ""},
		{"a word that only starts with the name", statusWithLabels([]string{"7d fable"}), "fablex", ""},
		{"a name that only starts with the word", statusWithLabels([]string{"7d fablex"}), "fable", ""},
		{"another model's label with this model's version", statusWithLabels([]string{"7d opus 5"}), "claude-sonnet-5", ""},
		{"the shared week", statusWithLabels([]string{"7d"}), "7d", ""},
		{"a five-hour window", statusWithLabels([]string{"5h fable"}), "fable", ""},
		{"the vendor word every id starts with", statusWithLabels([]string{"7d claude"}), "claude-fable-5-2", ""},
		{"two labels for one model", statusWithLabels([]string{"7d opus", "7d opus 4"}), "opus", ""},
		{"two labels across profiles", statusWithLabels([]string{"7d opus"}, []string{"7d opus 4"}), "opus", ""},
		{"a degraded status", Status{Degraded: true, Profiles: statusWithLabels([]string{"7d fable"}).Profiles}, "fable", ""},
		{"no profiles", Status{Schema: 2}, "fable", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ModelWindowLabel(tc.status, tc.model); got != tc.want {
				t.Errorf("ModelWindowLabel(%q) = %q, want %q", tc.model, got, tc.want)
			}
		})
	}
}

func TestIsModelOfFamily(t *testing.T) {
	for _, tc := range []struct {
		model, family string
		want          bool
	}{
		{"opus", "opus", true},
		{"opus[1m]", "opus", true},
		{"claude-opus-5[1m]", "opus", true},
		{"Claude-Opus-5", "opus", true},
		{"claude-opus-5", "Opus", true},
		{"claude-sonnet-5", "opus", false},
		{"opusplan", "opus", false},
		{"opus", "opusplan", false},
		{"claude-opus-5", "claude", false},
		{"", "opus", false},
		{"opus", "", false},
		{"", "", false},
	} {
		if got := IsModelOfFamily(tc.model, tc.family); got != tc.want {
			t.Errorf("IsModelOfFamily(%q, %q) = %v, want %v", tc.model, tc.family, got, tc.want)
		}
	}
}

func TestWindowIsCurrentAt(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	past, future := now.Add(-time.Minute), now.Add(time.Minute)
	for _, tc := range []struct {
		name     string
		resetsAt *time.Time
		want     bool
	}{
		{"no reset time", nil, true},
		{"resets later", &future, true},
		{"reset already", &past, false},
		{"resets now", &now, false},
	} {
		if got := (Window{Label: "7d fable", ResetsAt: tc.resetsAt}).IsCurrentAt(now); got != tc.want {
			t.Errorf("%s: IsCurrentAt = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestModelWindowOf(t *testing.T) {
	profile := Profile{Name: "alpha-1", Windows: []Window{
		{Label: "5h", UtilizationPct: 1}, {Label: "7d", UtilizationPct: 2},
		{Label: "7d fable", UtilizationPct: 3}, {Label: "7d Opus", UtilizationPct: 4},
	}}
	for model, wantLabel := range map[string]string{"fable": "7d fable", "claude-fable-5-2": "7d fable", "opus[1m]": "7d Opus"} {
		window, found := ModelWindowOf(profile, model)
		if !found || window.Label != wantLabel {
			t.Errorf("ModelWindowOf(%q) = %+v, %v; want %q", model, window, found, wantLabel)
		}
	}
	for _, model := range []string{"sonnet", "", "7d"} {
		if window, found := ModelWindowOf(profile, model); found {
			t.Errorf("ModelWindowOf(%q) = %+v, true; want none", model, window)
		}
	}
	ambiguous := Profile{Windows: []Window{{Label: "7d opus"}, {Label: "7d opus 4"}}}
	if window, found := ModelWindowOf(ambiguous, "opus"); found {
		t.Errorf("two labels for one model: %+v, true; want none", window)
	}
}

func TestWindowsLimiting(t *testing.T) {
	profile := Profile{Windows: []Window{{Label: "5h"}, {Label: "7d"}, {Label: "7d fable"}, {Label: "7d opus"}}}
	labelsFor := func(model string) []string {
		var labels []string
		for _, window := range WindowsLimiting(profile, model) {
			labels = append(labels, window.Label)
		}
		return labels
	}
	for model, want := range map[string][]string{
		"fable":  {"5h", "7d", "7d fable"},
		"opus":   {"5h", "7d", "7d opus"},
		"sonnet": {"5h", "7d"},
		"":       {"5h", "7d"},
	} {
		if got := labelsFor(model); !slices.Equal(got, want) {
			t.Errorf("WindowsLimiting(%q) = %v, want %v", model, got, want)
		}
	}
}
