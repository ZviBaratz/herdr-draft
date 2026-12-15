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
	// Fallback is the seat rule's fallback (policy spec §6), absent when the
	// session launches with the model it was asked for.
	Fallback *jsonFallback `json:"fallback,omitempty"`
	// Exceptions are the exceptions that fired and --accept named (§7),
	// absent when none did. One that was not accepted is never here: it
	// refuses the create, and a refusal prints nothing on stdout.
	Exceptions []jsonException `json:"exceptions,omitempty"`
}

// jsonFallback is jsonPolicy.Fallback: the model the session would have
// launched with, the model and effort it launches with in its place, and
// why the seat did not show the first inside plan limits. Effort is absent
// when an --effort inherit beside the class left the session with none.
type jsonFallback struct {
	From   string `json:"from"`
	Model  string `json:"model"`
	Effort string `json:"effort,omitempty"`
	Reason string `json:"reason"`
}

// jsonException is one of jsonPolicy.Exceptions: the exception's name, why
// it fired, and for a window the account it is about.
type jsonException struct {
	Name    string `json:"name"`
	Reason  string `json:"reason"`
	Account string `json:"account,omitempty"`
}

// jsonPolicyFor is class as --json reports it, with what the policy did to
// this create, and nil for no class.
func jsonPolicyFor(class *policy.Class, fallback *policyFallback, accepted []policy.Exception) *jsonPolicy {
	if class == nil {
		return nil
	}
	out := &jsonPolicy{Class: class.Name, Source: string(class.Source)}
	if fallback != nil {
		out.Fallback = &jsonFallback{From: fallback.fromModel, Model: fallback.model, Effort: fallback.effort, Reason: fallback.reason}
	}
	for _, exception := range accepted {
		out.Exceptions = append(out.Exceptions, jsonException{Name: exception.Name, Reason: exception.Reason, Account: exception.Account})
	}
	return out
}
