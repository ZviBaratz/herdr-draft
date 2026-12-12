// policy.go loads config.toml's `[policy]` table: the user's own changes to
// the spawn policy's class table (policy spec §4).
package config

import (
	"fmt"

	"github.com/ZviBaratz/herdr-draft/internal/agentopts"
	"github.com/ZviBaratz/herdr-draft/internal/policy"
)

// policyClassKey is the one key `[policy]` holds today: a table per class,
// `[policy.class.<name>]`.
const policyClassKey = "class"

// PolicyConfig is the optional `[policy]` table (policy spec §4).
//
// It is config.toml's alone. A repository's `.herdr-draft.toml` may not set
// it (repoDeniedKeys): a class decides the model, the effort and the
// permission mode of a session, and a file that arrives with `git clone`
// does not choose those.
type PolicyConfig struct {
	// Classes is `[policy.class.<name>]`, class name to the options that
	// table sets, each through agentopts.Normalize for policy.AgentKind. A
	// value of "" is an option the table wrote as `inherit`: policy.NewTable
	// drops it from the class. nil when the file sets none.
	Classes map[string]agentopts.Values
	// Warnings is every entry of `[policy]` Load refused, worded, in
	// file-independent order: classes by name, keys by name. `create`
	// prints them, as it prints Agents.OptionWarnings: a class that silently
	// did not apply is a session nobody can explain.
	Warnings []string
}

// loadPolicy validates `[policy]` as decoded through `any`, returning what
// survived and a warning for everything that did not.
//
// Decoded through `any` for loadAgentOptions' reason: a value of the wrong
// type degrades with a reason, and costs only itself. The rest of its
// class, and every other class, still apply.
func loadPolicy(raw any) PolicyConfig {
	if raw == nil {
		return PolicyConfig{}
	}
	table, ok := raw.(map[string]any)
	if !ok {
		return PolicyConfig{Warnings: []string{fmt.Sprintf(
			"ignoring policy = %v: expected a table, [policy.class.<name>]", raw)}}
	}
	var loaded PolicyConfig
	for _, key := range sortedKeys(table) {
		if key != policyClassKey {
			loaded.Warnings = append(loaded.Warnings, fmt.Sprintf(
				"ignoring [policy] %s: the table holds classes only, [policy.class.<name>]", key))
			continue
		}
		classes, ok := table[key].(map[string]any)
		if !ok {
			loaded.Warnings = append(loaded.Warnings, fmt.Sprintf(
				"ignoring [policy] class = %v: expected a table per class, [policy.class.<name>]", table[key]))
			continue
		}
		loadPolicyClasses(classes, &loaded)
	}
	return loaded
}

// loadPolicyClasses validates every `[policy.class.<name>]` table into
// loaded.
func loadPolicyClasses(classes map[string]any, loaded *PolicyConfig) {
	for _, name := range sortedKeys(classes) {
		if !policy.ValidClassName(name) {
			loaded.Warnings = append(loaded.Warnings, fmt.Sprintf(
				"ignoring [policy.class.%s]: %s", name, policy.ClassNameRule))
			continue
		}
		options, ok := classes[name].(map[string]any)
		if !ok {
			loaded.Warnings = append(loaded.Warnings, fmt.Sprintf(
				"ignoring [policy.class] %s: expected a table, [policy.class.%s]", name, name))
			continue
		}
		for _, option := range sortedKeys(options) {
			written, ok := options[option].(string)
			if !ok {
				loaded.Warnings = append(loaded.Warnings, fmt.Sprintf(
					"ignoring [policy.class.%s] %s: expected a string, got %v", name, option, options[option]))
				continue
			}
			value, err := agentopts.Normalize(policy.AgentKind, option, written)
			if err != nil {
				loaded.Warnings = append(loaded.Warnings, fmt.Sprintf(
					"ignoring [policy.class.%s] %s = %q: %v", name, option, written, err))
				continue
			}
			if loaded.Classes == nil {
				loaded.Classes = map[string]agentopts.Values{}
			}
			if loaded.Classes[name] == nil {
				loaded.Classes[name] = agentopts.Values{}
			}
			// "" (inherit) is kept: it is how a class drops an option the
			// built-in table sets.
			loaded.Classes[name][option] = value
		}
	}
}
