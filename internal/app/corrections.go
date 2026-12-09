package app

import (
	"maps"
	"time"

	"github.com/ZviBaratz/herdr-draft/internal/agentopts"
	"github.com/ZviBaratz/herdr-draft/internal/config"
	"github.com/ZviBaratz/herdr-draft/internal/pathx"
	"github.com/ZviBaratz/herdr-draft/internal/plan"
)

// The record of corrections (suggest spec §11). After a successful create,
// what the last answer APPLIED is compared with what was created, and any
// value that differs goes to suggestions.json, where the map-projects skill
// reads it. Applied, not answered: a value the check dropped, or one that was
// on the form already, was never the suggestion's on screen, and recording
// it would teach the skill something the user did not say.

// appliedSuggestion is what the last answer put on the form. Unlike landing,
// an undo leaves it, since an undone suggestion counts as each of its values
// changed back. A nil field is a value the answer did not apply.
type appliedSuggestion struct {
	// promptStart is the start of the prompt the answer was asked about.
	promptStart string
	project     *appliedProject
	title       *string
	worktree    *bool
	// options are the applied options of optionsKind, by the name
	// internal/agentopts declares them under.
	optionsKind string
	options     map[string]string
}

// appliedProject is the project an answer put on the row, or, when it named
// none, the project the row stayed on: a create elsewhere then records ""
// as the suggestion (decision 15), the most useful correction there is.
type appliedProject struct {
	suggested string
	// landedOn is the row's project after the landing, as a create names it
	// (plan.Input.ProjectDir).
	landedOn string
}

// appliedBy is what s has just put on the form, read from the landing it left
// (landSuggestion). A suggestion that changed nothing can still have named no
// project for a form whose project was not chosen by hand.
func (m Model) appliedBy(s suggestion) appliedSuggestion {
	applied := appliedSuggestion{promptStart: config.PromptStart(m.ask.prompt)}
	onRow := pathx.ExpandTilde(m.dir.Value())
	switch {
	case m.landing.active && m.dir.Value() != m.landing.own.project:
		applied.project = &appliedProject{suggested: onRow, landedOn: onRow}
	case s.asked != nil && s.asked.named == "" && !m.projectByHand():
		applied.project = &appliedProject{landedOn: onRow}
	}
	if !m.landing.active {
		return applied
	}
	if m.landing.titleSuggested {
		title := m.landing.title
		applied.title = &title
	}
	if m.landing.worktreeApplied {
		on := m.worktree.On()
		applied.worktree = &on
	}
	if len(m.landing.replacedOptions) > 0 {
		current := m.options.ValuesOf(m.landing.optionsKind)
		applied.optionsKind = m.landing.optionsKind
		applied.options = map[string]string{}
		for name := range maps.Keys(m.landing.replacedOptions) {
			applied.options[name] = current[name]
		}
	}
	return applied
}

// correction is the entry a create made with created adds to the record, and
// whether it adds one: only when some applied value differs from the
// created one. Options are compared only while the agent kind is the one
// they were suggested for; another kind's options were never on screen.
func (a appliedSuggestion) correction(created plan.Input, at time.Time) (config.Correction, bool) {
	var suggested, made config.CorrectionValues
	if a.project != nil && created.ProjectDir != a.project.landedOn {
		suggested.Project, made.Project = config.StringValue(a.project.suggested), config.StringValue(created.ProjectDir)
	}
	if a.title != nil && created.Title != *a.title {
		suggested.Title, made.Title = config.StringValue(*a.title), config.StringValue(created.Title)
	}
	if a.worktree != nil && created.UseWorktree != *a.worktree {
		madeWorktree := created.UseWorktree
		suggested.Worktree, made.Worktree = a.worktree, &madeWorktree
	}
	if created.AgentKind == a.optionsKind {
		for name, value := range a.options {
			createdValue := created.AgentOptions[name]
			if createdValue == value {
				continue
			}
			suggestedField, madeField := optionField(&suggested, name), optionField(&made, name)
			if suggestedField == nil {
				continue
			}
			*suggestedField, *madeField = config.StringValue(value), config.StringValue(createdValue)
		}
	}
	if suggested.IsEmpty() {
		return config.Correction{}, false
	}
	return config.Correction{
		At:          at.UTC().Truncate(time.Second),
		PromptStart: a.promptStart,
		Suggested:   suggested,
		Created:     made,
	}, true
}

// optionField is the field of values that holds the option named name, or
// nil for an option an answer cannot suggest.
func optionField(values *config.CorrectionValues, name string) **string {
	switch name {
	case agentopts.ModelOption:
		return &values.Model
	case agentopts.EffortOption:
		return &values.Effort
	case permissionModeOption:
		return &values.PermissionMode
	}
	return nil
}
