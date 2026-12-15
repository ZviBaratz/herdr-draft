package policy

import (
	"reflect"
	"testing"

	"github.com/ZviBaratz/herdr-draft/internal/agentopts"
)

// Policy spec §3: the built-in table, value for value. A change here is a
// change to what every caller of --class launches, so it is pinned whole.
func TestBuiltinTableIsTheSpecs(t *testing.T) {
	want := map[string]agentopts.Values{
		"coordinator": {"model": "fable", "effort": "high", "permission_mode": "auto"},
		"design":      {"model": "fable", "effort": "xhigh", "permission_mode": "auto"},
		"critical":    {"model": "fable", "effort": "high", "permission_mode": "auto"},
		"routine":     {"model": "opus", "effort": "high", "permission_mode": "auto"},
		"reviewer":    {"model": "fable", "effort": "xhigh", "permission_mode": "auto"},
		"mechanical":  {"model": "sonnet", "effort": "medium", "permission_mode": "auto"},
	}
	table := Builtin()
	if got := table.Names(); len(got) != len(want) {
		t.Fatalf("Names() = %v, want the %d classes of the spec", got, len(want))
	}
	for name, options := range want {
		class, ok := table.Class(name)
		if !ok {
			t.Errorf("the built-in table has no %q", name)
			continue
		}
		if !reflect.DeepEqual(class.Options, options) {
			t.Errorf("%s = %v, want %v", name, class.Options, options)
		}
		if class.Source != SourceBuiltin {
			t.Errorf("%s source = %q, want %q", name, class.Source, SourceBuiltin)
		}
	}
}

// Every built-in value must be one agentopts accepts for the kind a class
// is for: plan.Build validates the options it is handed, so a typo here
// would refuse every create of that class.
func TestBuiltinValuesAreValidOptions(t *testing.T) {
	table := Builtin()
	for _, name := range table.Names() {
		class, _ := table.Class(name)
		if err := agentopts.Validate(AgentKind, class.Options); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Policy spec §4: an override changes the options it names and no other, a
// "" drops one, and a name the built-in table lacks is a new class.
func TestNewTable_OverridesReCutAndAdd(t *testing.T) {
	table := NewTable(map[string]agentopts.Values{
		"routine": {"effort": "medium"},
		"design":  {"permission_mode": ""},
		"spike":   {"model": "haiku"},
	})

	routine, _ := table.Class("routine")
	wantRoutine := agentopts.Values{"model": "opus", "effort": "medium", "permission_mode": "auto"}
	if !reflect.DeepEqual(routine.Options, wantRoutine) || routine.Source != SourceConfig {
		t.Errorf("routine = %v from %q, want %v from %q", routine.Options, routine.Source, wantRoutine, SourceConfig)
	}

	design, _ := table.Class("design")
	if _, set := design.Options["permission_mode"]; set {
		t.Errorf("design still sets a permission mode after an empty override: %v", design.Options)
	}

	spike, ok := table.Class("spike")
	if !ok || !reflect.DeepEqual(spike.Options, agentopts.Values{"model": "haiku"}) || spike.Source != SourceConfig {
		t.Errorf("spike = %v, %v from %q, want a new class holding only its model", spike.Options, ok, spike.Source)
	}

	critical, _ := table.Class("critical")
	if critical.Source != SourceBuiltin {
		t.Errorf("a class no override names reports source %q", critical.Source)
	}
	if _, ok := table.Class("nope"); ok {
		t.Error("an unknown class was found")
	}
}

// The built-in values are shared state: a caller that edits what Class
// returned, or an override, must not change the next table.
func TestTablesDoNotShareOptions(t *testing.T) {
	class, _ := Builtin().Class("routine")
	class.Options["model"] = "changed"
	NewTable(map[string]agentopts.Values{"critical": {"model": "opus"}})

	routine, _ := Builtin().Class("routine")
	critical, _ := Builtin().Class("critical")
	if routine.Options["model"] != "opus" || critical.Options["model"] != "fable" {
		t.Errorf("the built-in table changed: routine %v, critical %v", routine.Options, critical.Options)
	}
}

func TestValidClassName(t *testing.T) {
	for name, want := range map[string]bool{
		"routine": true, "main-merge": true, "r2": true,
		"": false, "Routine": false, "-x": false, "2fast": false, "a b": false, "a.b": false,
	} {
		if got := ValidClassName(name); got != want {
			t.Errorf("ValidClassName(%q) = %v, want %v", name, got, want)
		}
	}
}

// The permission ceiling beside a class compares modes by this order, and
// holds only what it can show: unknown is not within.
func TestIsWithinCeiling(t *testing.T) {
	for _, tc := range []struct {
		mode, ceilingMode string
		want              bool
	}{
		{"acceptEdits", "plan", false},
		{"acceptEdits", "manual", false},
		{"auto", "acceptEdits", false},
		{"auto", "plan", false},
		{"plan", "auto", true},
		{"acceptEdits", "auto", true},
		{"auto", "auto", true},
		// Neither of the two lets an agent act unasked.
		{"manual", "plan", true},
		{"plan", "manual", true},
		// A mode with no rank, and no mode at all, are not shown to be
		// within any ceiling, the highest included.
		{"bypassPermissions", "auto", false},
		{"", "auto", false},
		{"plan", "", false},
	} {
		if got := IsWithinCeiling(tc.mode, tc.ceilingMode); got != tc.want {
			t.Errorf("IsWithinCeiling(%q, %q) = %v, want %v", tc.mode, tc.ceilingMode, got, tc.want)
		}
	}
}
