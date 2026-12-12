package config

import (
	"reflect"
	"strings"
	"testing"

	"github.com/ZviBaratz/herdr-draft/internal/agentopts"
)

// Policy spec §4: [policy.class.<name>] holds a class's options, validated
// against claude's declaration at load, with `inherit` kept as "" so the
// class table can drop an option the built-in class sets.
func TestLoad_PolicyClasses(t *testing.T) {
	cfg, err := Load(writeConfigBody(t, `
[policy.class.routine]
model = "claude-opus-5[1m]"
effort = "medium"

[policy.class.design]
permission_mode = "inherit"

[policy.class.spike]
model = "haiku"
`))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := map[string]agentopts.Values{
		"routine": {"model": "claude-opus-5[1m]", "effort": "medium"},
		"design":  {"permission_mode": ""},
		"spike":   {"model": "haiku"},
	}
	if !reflect.DeepEqual(cfg.Policy.Classes, want) {
		t.Fatalf("Classes = %v, want %v", cfg.Policy.Classes, want)
	}
	if len(cfg.Policy.Warnings) != 0 {
		t.Fatalf("unexpected warnings %q", cfg.Policy.Warnings)
	}
}

func TestLoad_PolicyAbsentIsEmpty(t *testing.T) {
	cfg, err := Load(writeConfigBody(t, "[agents]\nfavorites = [\"claude\"]\n"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Policy.Classes != nil || cfg.Policy.Warnings != nil {
		t.Fatalf("Policy = %+v, want nothing", cfg.Policy)
	}
}

// Every mistake costs only itself and is reported: a class that silently did
// not apply is a session nobody can explain.
func TestLoad_PolicyMistakesWarnAndTheRestApplies(t *testing.T) {
	cfg, err := Load(writeConfigBody(t, `
[policy]
fallback = "opus"

[policy.class]
flat = "opus"

[policy.class.Routine]
model = "opus"

[policy.class.routine]
model = "opus"
effort = "ultra"
permission_mode = "bypassPermissions"
turns = 5
context = "1m"
`))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if want := map[string]agentopts.Values{"routine": {"model": "opus"}}; !reflect.DeepEqual(cfg.Policy.Classes, want) {
		t.Errorf("Classes = %v, want %v", cfg.Policy.Classes, want)
	}
	warnings := strings.Join(cfg.Policy.Warnings, "\n")
	for _, want := range []string{
		"ignoring [policy] fallback: the table holds classes only",
		"ignoring [policy.class] flat: expected a table",
		"ignoring [policy.class.Routine]: a class name is a lowercase letter",
		`ignoring [policy.class.routine] effort = "ultra": expected one of`,
		`ignoring [policy.class.routine] permission_mode = "bypassPermissions": not offered`,
		"ignoring [policy.class.routine] turns: expected a string, got 5",
		`ignoring [policy.class.routine] context = "1m": claude declares no context option`,
	} {
		if !strings.Contains(warnings, want) {
			t.Errorf("no warning containing %q in:\n%s", want, warnings)
		}
	}
	if len(cfg.Policy.Warnings) != 7 {
		t.Errorf("%d warnings, want 7:\n%s", len(cfg.Policy.Warnings), warnings)
	}
}

func TestLoad_PolicyWrittenAsAValueWarns(t *testing.T) {
	cfg, err := Load(writeConfigBody(t, "policy = \"routine\"\n"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.Policy.Warnings) != 1 || !strings.Contains(cfg.Policy.Warnings[0], "ignoring policy = routine: expected a table") {
		t.Fatalf("Warnings = %q", cfg.Policy.Warnings)
	}
}

// A repository's .herdr-draft.toml may not set the policy, and says why.
func TestRepoConfigRefusesPolicy(t *testing.T) {
	d, ok := deniedFor("policy.class.routine.model")
	if !ok || d.key != "policy" {
		t.Fatalf("deniedFor = %+v, %v; want the policy entry", d, ok)
	}
}
