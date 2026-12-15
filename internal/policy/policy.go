// Package policy is the spawn policy's class table (policy spec §3): a
// named class of work, and the session options a session of that class
// starts with. `create --class NAME` reads it, so a caller that knows what
// kind of work it is handing over names the kind and chooses nothing else.
//
// The built-in table is the one the spec records; config.toml's `[policy]`
// re-cuts a class or adds one (policy spec §4). seat.go is the rule that
// keeps a class from spending usage credits (§6), and exceptions.go the
// three things a class does not decide (§7).
//
// Pure: no I/O, and it imports only agentopts and clauth, neither of which
// imports anything from this module, so internal/config can validate against
// it and internal/create can resolve from it. From clauth it takes two pure
// things: how a model's name is matched to its family, and the figure a
// window counts as nearly out at.
package policy

import (
	"maps"
	"regexp"
	"sort"

	"github.com/ZviBaratz/herdr-draft/internal/agentopts"
)

// AgentKind is the agent kind a class's options are for. A class is a set of
// session options, and claude is the only kind that declares any
// (agentopts), so a class asked for beside another kind is refused rather
// than applied to nothing.
const AgentKind = "claude"

// PermissionModeOption names the third option a class sets. agentopts
// exports names for the model and the effort only, because those are the two
// an account picker is told.
const PermissionModeOption = "permission_mode"

// Source says where a class's values came from, in the words `create
// --json` prints under policy.source.
type Source string

const (
	// SourceBuiltin is a class exactly as this package declares it.
	SourceBuiltin Source = "built-in"
	// SourceConfig is a class config.toml's [policy] added or changed.
	SourceConfig Source = "config.toml"
)

// classAutoMode is the permission mode every built-in class starts in
// (policy spec §3): work handed to a class is specified work in its own
// worktree. A caller running under a less permissive mode passes its own
// --permission-mode, which wins over the class.
const classAutoMode = "auto"

// builtinClasses is the table policy spec §3 records. The model is the
// alias, never a full id, so the table does not go stale with a release.
var builtinClasses = map[string]agentopts.Values{
	"coordinator": classOptions("fable", "high"),
	"design":      classOptions("fable", "xhigh"),
	"critical":    classOptions("fable", "high"),
	"routine":     classOptions("opus", "high"),
	"reviewer":    classOptions("fable", "xhigh"),
	"mechanical":  classOptions("sonnet", "medium"),
}

// classOptions is one built-in class's options: the model and effort the
// spec gives it, in classAutoMode.
func classOptions(model, effort string) agentopts.Values {
	return agentopts.Values{
		agentopts.ModelOption:  model,
		agentopts.EffortOption: effort,
		PermissionModeOption:   classAutoMode,
	}
}

// permissivenessOf orders the permission modes a class may hold by how much
// the agent does without asking. `plan` and `manual` share the lowest rank:
// neither lets the agent act unasked, so neither raises the other.
var permissivenessOf = map[string]int{
	"plan":        0,
	"manual":      0,
	"acceptEdits": 1,
	classAutoMode: 2,
}

// IsWithinCeiling reports whether the permission mode `mode` is shown to let
// an agent do no more unasked than `ceilingMode`. It is true on positive
// evidence only: a mode this package does not rank, and no mode at all, are
// not shown to be within anything, so a caller holding a ceiling refuses
// them.
func IsWithinCeiling(mode, ceilingMode string) bool {
	modeRank, isModeRanked := permissivenessOf[mode]
	ceilingRank, isCeilingRanked := permissivenessOf[ceilingMode]
	return isModeRanked && isCeilingRanked && modeRank <= ceilingRank
}

// classNamePattern is what a class may be called. A name reaches a command
// line (`--class NAME`), a TOML table header and a JSON report, so it is a
// plain lowercase word.
var classNamePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// ClassNameRule is classNamePattern, said for a person.
const ClassNameRule = "a class name is a lowercase letter followed by lowercase letters, digits or -, at most 32 characters"

// ValidClassName reports whether name may name a class.
func ValidClassName(name string) bool { return classNamePattern.MatchString(name) }

// Class is one class of the table, resolved.
type Class struct {
	// Name is the class's name, as --class takes it.
	Name string
	// Options are the session options a session of this class starts with,
	// each a canonical agentopts value for AgentKind. An option the class
	// leaves alone is absent.
	Options agentopts.Values
	// Source is where the values came from.
	Source Source
}

// Table is the class table one create resolves against: the built-in
// classes with config.toml's changes applied.
type Table struct {
	classes map[string]Class
}

// Builtin is the table with no configuration applied.
func Builtin() Table { return NewTable(nil) }

// NewTable is the built-in table with overrides applied (policy spec §4).
// overrides is config.toml's [policy.class.<name>] tables, already validated
// (config.PolicyConfig.Classes): a class the built-in table has is re-cut
// option by option, so naming one option changes that option alone, and a
// class it does not have is added as written. An override value of "" drops
// the option from the class, which is how a config says "leave this one to
// the session's other defaults".
func NewTable(overrides map[string]agentopts.Values) Table {
	classes := make(map[string]Class, len(builtinClasses)+len(overrides))
	for name, options := range builtinClasses {
		classes[name] = Class{Name: name, Options: copyValues(options), Source: SourceBuiltin}
	}
	for name, changed := range overrides {
		class := classes[name]
		class.Name = name
		class.Source = SourceConfig
		if class.Options == nil {
			class.Options = agentopts.Values{}
		}
		for option, value := range changed {
			if value == "" {
				delete(class.Options, option)
				continue
			}
			class.Options[option] = value
		}
		classes[name] = class
	}
	return Table{classes: classes}
}

// Class finds one class by name. The returned options are a copy.
func (t Table) Class(name string) (Class, bool) {
	class, ok := t.classes[name]
	if !ok {
		return Class{}, false
	}
	class.Options = copyValues(class.Options)
	return class, true
}

// Names is every class the table holds, in name order, for a refusal that
// lists what --class accepts.
func (t Table) Names() []string {
	names := make([]string, 0, len(t.classes))
	for name := range t.classes {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// copyValues is a copy of values the caller may change.
func copyValues(values agentopts.Values) agentopts.Values {
	out := make(agentopts.Values, len(values))
	maps.Copy(out, values)
	return out
}
