package app

import (
	"maps"
	"path/filepath"
	"strings"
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
	// worktree is the applied toggle, and worktreeProject the project it was
	// applied in. A toggle is a choice about one project: once the form is on
	// another, the toggle there is that project's default, which nobody
	// corrected (suggest spec §10.2). So a project change ends it
	// (applyProjectDefaults), as it ends the suggested toggle, and coming back
	// does not revive it: the default is applied again on the way in.
	worktree        *bool
	worktreeProject string
	// options are the applied options of optionsKind, by the name
	// internal/agentopts declares them under.
	optionsKind string
	options     map[string]string
}

// appliedProject is the project an answer put on the row, or, when it named
// none, the project the row stayed on: a create elsewhere then records ""
// as the suggestion (decision 15), the most useful correction there is.
// Both are rowProject values.
type appliedProject struct {
	suggested string
	landedOn  string
}

// rowProject is how the record names the project on the row: its path, or,
// for a linked checkout, the repository it is a checkout of. That is how the
// suggester tells projects apart (suggest.Place): a linked checkout and its
// repository are one project (suggest spec §7.1), and recording the
// checkout's path would teach the map a lane that is in no map. It is not the
// projects.json key, which is the repository root for any subdirectory and
// would merge two mapped subdirectories of one repository (review 2 of #420).
//
// m.linked names the primary checkout for any path in a repository, so the
// path is taken for a linked checkout only when it lies outside that checkout,
// as a worktree herdr makes does. A subdirectory keeps its own path. A linked
// checkout made inside its own repository's directory keeps its own path too,
// which costs the record one entry that names a lane. And the link counts
// only when it was found for the path on the row: until that path's own check
// answers, m.linked describes the project before it.
func (m Model) rowProject() string {
	dir := pathx.ExpandTilde(m.dir.Value())
	root := m.linked.root
	isElsewhere := root != "" && !strings.HasPrefix(dir+string(filepath.Separator), root+string(filepath.Separator))
	if isElsewhere && m.linked.dir == m.dir.Value() {
		return root
	}
	return dir
}

// appliedBy is what s has just put on the form, read from the landing it left
// (landSuggestion). A suggestion that changed nothing can still have named no
// project for a form whose project was not chosen by hand.
func (m Model) appliedBy(s suggestion) appliedSuggestion {
	applied := appliedSuggestion{promptStart: config.PromptStart(m.ask.prompt)}
	onRow := m.rowProject()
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
		applied.worktree, applied.worktreeProject = &on, onRow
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

// correction is the entry a create made with created, in createdProject (a
// rowProject), adds to the record, and whether it adds one: only when
// some applied value differs from the created one. The worktree is compared
// only in the project it was applied in, and the options only while the agent
// kind is the one they were suggested for: elsewhere neither was on screen.
func (a appliedSuggestion) correction(created plan.Input, createdProject string, at time.Time) (config.Correction, bool) {
	var suggested, made config.CorrectionValues
	if a.project != nil && createdProject != a.project.landedOn {
		suggested.Project, made.Project = config.StringValue(a.project.suggested), config.StringValue(createdProject)
	}
	if a.title != nil && created.Title != *a.title {
		suggested.Title, made.Title = config.StringValue(*a.title), config.StringValue(created.Title)
	}
	if a.worktree != nil && createdProject == a.worktreeProject && created.UseWorktree != *a.worktree {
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
