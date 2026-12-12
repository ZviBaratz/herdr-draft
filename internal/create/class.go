// class.go is --class: a class of the spawn policy's table, which supplies
// the session options the caller did not name (policy spec §5).
//
// It has no form control behind it, and that is not a precedent for a flag
// that changes what the plan builds. A class adds nothing to plan.Input: it
// resolves to the three session options the form's `options` row already
// offers, so a session it creates is one the form could have built, which
// equivalence_test.go checks. A person at the form picks those three by
// hand; the class exists for a caller with nobody at the keyboard.
package create

import (
	"fmt"
	"strings"

	"github.com/ZviBaratz/herdr-draft/internal/config"
	"github.com/ZviBaratz/herdr-draft/internal/policy"
)

// requestedClass is the class --class named, resolved against the built-in
// table and config.toml's [policy], or nil when the flag was not given.
//
// Both refusals are usage errors. An unknown class has no values to apply,
// so it is never guessed at: the refusal lists the classes the table holds.
// A kind other than policy.AgentKind declares no session options, and a
// class applied to nothing is a script that believes it chose a model.
func requestedClass(req request, cfg config.Config, kind string) (*policy.Class, error) {
	if !req.set["class"] {
		return nil, nil
	}
	name := strings.TrimSpace(req.class)
	if kind != policy.AgentKind {
		return nil, fmt.Errorf("--class does not apply to agent kind %s: a class sets %s's session options", kind, policy.AgentKind)
	}
	table := policy.NewTable(cfg.Policy.Classes)
	class, known := table.Class(name)
	if !known {
		knownClasses := strings.Join(table.Names(), ", ")
		return nil, fmt.Errorf("unknown --class %q: the policy's classes are %s; config.toml's [policy.class.<name>] adds one", name, knownClasses)
	}
	return &class, nil
}

// jsonPolicy is --json's policy: the class a create was asked for, and
// where its values came from (policy.Source). Absent when no --class was
// given. Which options the class actually decided is provenance's to say:
// an option flag given beside the class reads "flag" there, not "policy".
type jsonPolicy struct {
	Class  string `json:"class"`
	Source string `json:"source"`
}

// jsonPolicyFor is class as --json reports it, nil for no class.
func jsonPolicyFor(class *policy.Class) *jsonPolicy {
	if class == nil {
		return nil
	}
	return &jsonPolicy{Class: class.Name, Source: string(class.Source)}
}
