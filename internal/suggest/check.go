package suggest

import (
	"path/filepath"
	"slices"

	"github.com/ZviBaratz/herdr-draft/internal/agentopts"
	"github.com/ZviBaratz/herdr-draft/internal/clauth"
	"github.com/ZviBaratz/herdr-draft/internal/pathx"
	"github.com/ZviBaratz/herdr-draft/internal/plan"
)

// permissionModeOption is agentopts' name for the permission mode, and the
// modes §7.3 gives a meaning to. TestPermissionModesAreDeclared holds them to
// agentopts' own declaration.
const (
	permissionModeOption = "permission_mode"

	planMode        = "plan"
	acceptEditsMode = "acceptEdits"
	autoMode        = "auto"
)

// Place is a directory and, when it is inside a linked git worktree, the
// repository that worktree belongs to. A suggestion treats the two as one
// project (suggest spec §7.1), so a popup opened from a worktree's space
// keeps that checkout when the model names its repository.
type Place struct {
	// Path is the directory's canonical path (pathx.CanonicalKey).
	Path string
	// LinkedFrom is the canonical path of the repository's primary checkout,
	// or "" when Path is not in a linked worktree.
	LinkedFrom string
}

// isNamedBy reports whether path names this place: the directory itself, or
// the repository it is a linked worktree of.
func (p Place) isNamedBy(path string) bool {
	return path != "" && (path == p.Path || path == p.LinkedFrom)
}

// repository is the path two places of one project share: the repository of
// a linked worktree, and the directory itself otherwise.
func (p Place) repository() string {
	if p.LinkedFrom != "" {
		return p.LinkedFrom
	}
	return p.Path
}

// CanonicalProject is the path an answer named, in the spelling the
// question's projects are compared by, or "" when it named none. It reads the
// disk to resolve symlinks, so a caller does it before CheckProject rather
// than in it, and bounds it: the model chose the path, and it may be on a
// mount that does not answer.
//
// A relative path is returned as it is, and so is on no list: resolving it
// would make the answer's meaning depend on where the popup was started.
func CanonicalProject(answer Answer) string {
	if answer.Project == "" || !filepath.IsAbs(pathx.ExpandTilde(answer.Project)) {
		return answer.Project
	}
	return pathx.CanonicalKey(answer.Project)
}

// ProjectFacts is what CheckProject decides from.
type ProjectFacts struct {
	// Named is CanonicalProject of the answer.
	Named string
	// IsChosenByHand is whether the user chose the project themselves, at the
	// moment of asking this function (suggest spec §10.1).
	IsChosenByHand bool
	// Own is the project of the user's own form: the form without any
	// suggestion on it (suggest spec §6.1).
	Own Place
	// Listed is the question's projects.
	Listed []Project
}

// CheckProject decides what an answer does to the project row (suggest spec
// §7.1). It returns the listed path the row should move to, "" when the
// project stays the user's own, and ErrUnlistedProject when the whole
// suggestion fails.
//
// A path it returns still has to pass the check a project chosen by hand
// gets, and this has to be asked again in the landing, since the user can
// choose a project while that check is out.
func CheckProject(facts ProjectFacts) (moveTo string, err error) {
	if facts.IsChosenByHand || facts.Named == "" || facts.Own.isNamedBy(facts.Named) {
		return "", nil
	}
	isListed := slices.ContainsFunc(facts.Listed, func(project Project) bool {
		return project.Path == facts.Named
	})
	if !isListed {
		return "", ErrUnlistedProject
	}
	return facts.Named, nil
}

// ByHand says which values the user changed themselves (suggest spec §10.1).
// The project's own flag is in ProjectFacts.
type ByHand struct {
	Title          bool
	Worktree       bool
	Model          bool
	Effort         bool
	PermissionMode bool
}

// Asked is what the question was about, as it was when it was asked.
type Asked struct {
	// Project is the user's own project then.
	Project Place
	// AgentKind is the agent the options were offered for.
	AgentKind string
}

// Landing is the form at the moment the answer lands, after the project row
// has moved and that project's own defaults have been applied. With an
// earlier suggestion on screen it is the user's own form, which a landing
// goes back to first (suggest spec §9.3).
type Landing struct {
	// Project is where the session will be.
	Project Place
	// IsGitRepository is whether that project is one.
	IsGitRepository bool
	// AgentKind is the agent row's kind. A project's memory can bring another
	// one than was asked about.
	AgentKind string
	// Options is what the options row holds, and ExtraArgs is
	// [agents.extra_args] for AgentKind. Together they say what the session
	// would launch with.
	Options   agentopts.Values
	ExtraArgs []string
	// ByHand is read at the landing and not at the question: a value changed
	// while the model was thinking is the user's too.
	ByHand ByHand
}

// Values is what an answer may change besides the project. The zero value
// changes nothing.
type Values struct {
	// Title is the new title, or "" to leave it.
	Title string
	// Worktree is the new state of the toggle, or nil to leave it.
	Worktree *bool
	// Options holds the options to set and no others, so an option missing
	// here is left as it is. Its permission mode, when it has one, is plan.
	// nil when there are none.
	Options agentopts.Values
}

// CheckValues decides which of an answer's values reach the form (suggest
// spec §7.2 and §7.3). named is CanonicalProject of the answer. A value it
// leaves out leaves its row as it was, without a message.
func CheckValues(answer Answer, named string, asked Asked, landing Landing) Values {
	return Values{
		Title:    checkTitle(answer, landing),
		Worktree: checkWorktree(answer, named, asked, landing),
		Options:  checkOptions(answer, asked, landing),
	}
}

// checkTitle is the title to set, cleaned and cut as the title row would, or
// "". visibleLine goes first, because a person's title may hold invisible
// characters and a model's may not: one of those alone would pass for a title,
// and a direction override would reorder the row.
func checkTitle(answer Answer, landing Landing) string {
	if landing.ByHand.Title {
		return ""
	}
	return plan.CutTitle(plan.SanitizeTitle(visibleLine(answer.Title)))
}

// checkWorktree is the worktree choice to apply, or nil.
//
// The choice belongs to the project it was made for: the one the answer
// names, or the one asked about when it names none. If the user moved the
// project while the model was thinking, the toggle is left to the new
// project's own default.
func checkWorktree(answer Answer, named string, asked Asked, landing Landing) *bool {
	if answer.Worktree == nil || landing.ByHand.Worktree || !landing.IsGitRepository {
		return nil
	}
	madeFor := Place{Path: named}
	if named == "" || asked.Project.isNamedBy(named) {
		madeFor = asked.Project
	}
	if madeFor.repository() != landing.Project.repository() {
		return nil
	}
	worktree := *answer.Worktree
	return &worktree
}

// checkOptions is the options to set, or nil. They are applied only to the
// agent kind they were asked for.
func checkOptions(answer Answer, asked Asked, landing Landing) agentopts.Values {
	if landing.AgentKind != asked.AgentKind {
		return nil
	}
	offers := OffersFor(landing.AgentKind)
	launchesWith := agentopts.Effective(landing.AgentKind, landing.ExtraArgs, landing.Options)
	options := agentopts.Values{}

	keepsDefaultModel := clauth.IsModelOfFamily(launchesWith[agentopts.ModelOption], answer.Model)
	if !landing.ByHand.Model && slices.Contains(offers.Model, answer.Model) && !keepsDefaultModel {
		options[agentopts.ModelOption] = answer.Model
	}
	if !landing.ByHand.Effort && slices.Contains(offers.Effort, answer.Effort) {
		options[agentopts.EffortOption] = answer.Effort
	}
	if answer.PlanFirst && !landing.ByHand.PermissionMode && offersPlanMode(landing.AgentKind) &&
		planModeMayReplace(launchesWith[permissionModeOption]) {
		options[permissionModeOption] = planMode
	}

	if len(options) == 0 {
		return nil
	}
	return options
}

// offersPlanMode reports whether kind declares a plan mode at all.
func offersPlanMode(kind string) bool {
	_, err := agentopts.Normalize(kind, permissionModeOption, planMode)
	return err == nil
}

// planModeMayReplace reports whether plan mode may take the place of the mode
// a session would launch with, "" being none herdr-draft knows of (suggest
// spec §7.3).
//
// It names the modes plan may replace, and not the ones it may not, so a mode
// this does not know is left alone. `manual` is the reason: approving a plan
// can move a session on to a looser mode than that. The same holds for two
// values only [agents.extra_args] can pass, `default` (the older name of
// `manual`) and `dontAsk`.
func planModeMayReplace(mode string) bool {
	return mode == "" || mode == autoMode || mode == acceptEditsMode
}
