package app

import (
	"maps"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/ZviBaratz/herdr-draft/internal/agentopts"
	"github.com/ZviBaratz/herdr-draft/internal/config"
	"github.com/ZviBaratz/herdr-draft/internal/defaults"
	"github.com/ZviBaratz/herdr-draft/internal/form"
	"github.com/ZviBaratz/herdr-draft/internal/plan"
	"github.com/ZviBaratz/herdr-draft/internal/suggest"
)

// Landing a suggestion in the form and undoing it, in one update each
// (suggest spec §9.3, §9.5). This file moves values. Where they come from and
// the key that asks are suggestask.go's.
//
// Three words are used in the spec's sense throughout:
//
//   - YOUR OWN FORM is the form without a suggestion on it: what is on
//     screen or, with a suggestion there, what undoing it would leave.
//   - A value is CHANGED BY HAND when the user decided it. Neither a landing
//     nor an undo ever moves one.
//   - A value is SUGGESTED when a landing changed it and the user has not
//     changed it since. That is a state of its own rather than a touched
//     flag, because a touched flag is never cleared, and a suggestion that
//     set one could be neither undone nor replaced.

// suggestion is one answer's values, already checked against what may be
// suggested at all (suggest spec §7). What depends on the form as it stands
// when the answer lands is decided here.
type suggestion struct {
	// project is the project the answer is about: the one it names, or the
	// question's when it names none. projectKey is its projects.json key,
	// "" when not known. The worktree choice belongs to this project and is
	// applied in no other (§7.2).
	project    string
	projectKey string
	// check is the answered check of project (projectCheck), given when the
	// row is to move there, and nil when the project stays.
	check *dirResultMsg

	// title is the suggested title, "" for none.
	title string
	// worktree is the suggested toggle, nil for none.
	worktree *bool
	// options are the suggested options of optionsKind, by the name
	// internal/agentopts declares them under. They are applied to no other
	// agent kind.
	optionsKind string
	options     map[string]string

	// asked, when set, is the model's answer as it arrived, and the values
	// above are decided from it in the landing, once the project row has
	// moved: which options and mode may be suggested depends on what that
	// project launches with (suggest spec §7.2, §7.3). place is project's
	// Place, which the check compares the worktree choice by.
	asked *askedAnswer
	place suggest.Place
}

// askedAnswer is an answer and what it was asked about.
type askedAnswer struct {
	answer   suggest.Answer
	named    string
	asked    suggest.Asked
	mapFound bool
}

// suggestionOutcome is what landSuggestion did. Every outcome but the first
// leaves the form exactly as it was.
type suggestionOutcome int

const (
	// suggestionLanded is a suggestion now on the form, which undoSuggestion
	// takes off.
	suggestionLanded suggestionOutcome = iota
	// suggestionChangesNothing is one whose every value was already there,
	// the user's own or not applicable.
	suggestionChangesNothing
	// suggestionAwaitsProjectCheck is one that leaves the project alone
	// while that project's own check is still out. Land it again when the
	// check has answered (handleDirResult): retiring the check instead would
	// leave ⌃S waiting for an answer that never comes (#202).
	suggestionAwaitsProjectCheck
	// suggestionNeedsOwnProjectChecked is one that takes the row back to
	// the user's own project, whose check an earlier landing retired before
	// it answered. Check ownValues().project, and land again with the answer.
	suggestionNeedsOwnProjectChecked
	// suggestionProjectUnusable is one whose check found no such directory,
	// or never answered.
	suggestionProjectUnusable
)

// landing is the suggestion on the form: which values are still its own, and
// the form it replaced.
type landing struct {
	active bool
	own    ownForm

	// movedProject is whether the project row was moved. projectKey is the
	// projects.json key of the project the form was on once landed.
	movedProject bool
	projectKey   string

	// title is the title as landed. titleSuggested is cleared when the user
	// changes it, and worktreeSuggested when the form leaves the project the
	// toggle was suggested for; worktreeTouched ends the toggle's too.
	//
	// worktreeSuggested and projectKey outlast an undo that leaves the toggle
	// on (putBackOwnForm), so they can be set with no landing active.
	title             string
	titleSuggested    bool
	worktreeSuggested bool
	// worktreeApplied is whether this landing moved the toggle itself.
	// worktreeSuggested can be left over from an earlier undo, and the record
	// of corrections holds only what this landing applied (corrections.go).
	worktreeApplied bool
	// replacedOptions are the suggested options of optionsKind, by name,
	// with the value each replaced. OptionsField.Touched ends each one's.
	optionsKind     string
	replacedOptions map[string]string

	// ownRows are the rows of the user's own form as they read when it
	// landed, accountChoice the account row's choice once landed, and
	// decided by them (suggestmarks.go). ownPickerAsk is what the user's own
	// form asks the account picker with (pickerAsk).
	ownRows       map[string]string
	accountChoice string
	ownPickerAsk  string

	// What the user did since that no value or touched flag shows: an issue
	// can give a branch without a title, and a placement touched before the
	// landing can be lost to it, with the space it named.
	issueChosenSince      bool
	placementChangedSince bool
}

// ownForm is the user's own form as a landing found it: every value a
// landing can move, and the project's answered check with what was resolved
// from it, so that undo has nothing to wait for (suggest spec §9.5).
type ownForm struct {
	title        string
	titleTouched bool
	branch       string

	project           string
	projectCandidates []string
	// projectMoves, projectFilter and basePicks are as they stood, so that
	// what the user did to the project before the landing is not read as done
	// since.
	projectMoves  int
	projectFilter string
	basePicks     int
	// projectAnswered is whether the project's own check had answered. Without
	// an answer, what follows describes the project before it, and undo checks
	// this one again.
	projectAnswered bool
	dirInvalid      bool
	isGitRepo       bool
	linked          linkedProject
	projectKey      string
	repoConfig      config.RepoConfig
	resolved        defaults.Resolved
	clearedDir      string
	clearedKey      string
	machineKey      string

	worktreeOn        bool
	worktreeSuggested bool
	placement         plan.Placement
	agentKind         string

	base             form.BaseState
	baseListNote     string
	baseNote         string
	uncheckedBaseRef string
	behindKey        string
	behindNote       string
}

// ownValues is the part of the user's own form that a question to the
// suggester is built from (suggest spec §6.1).
type ownValues struct {
	project   string
	agentKind string
	options   map[string]string
}

// ownValues reads the user's own form: what is on screen, or what undoing
// the suggestion there would leave. Reading the rows instead would take one
// answer for the user's choice in the next question.
func (m Model) ownValues() ownValues {
	own := ownValues{project: m.dir.Value(), agentKind: m.agent.Value()}
	if m.undoMovesProject() {
		own.project = m.landing.own.project
		if !m.agentTouched {
			own.agentKind = m.landing.own.agentKind
		}
	}
	own.options = map[string]string{}
	maps.Copy(own.options, m.options.ValuesOf(own.agentKind))
	if own.agentKind != m.landing.optionsKind {
		return own
	}
	for name, replaced := range m.suggestedOptions() {
		if replaced == "" {
			delete(own.options, name)
			continue
		}
		own.options[name] = replaced
	}
	return own
}

// --- changed by hand, and suggested (suggest spec §10.1, §9.4) -------------

// projectByHand reports whether the project is the user's own choice, which
// no answer moves. A base counts because it belongs to its repository:
// moving the project under one the user picked would carry it into a
// repository that may not have it.
func (m Model) projectByHand() bool {
	return m.dir.Moved() || m.dir.Typed() != "" || m.baseTouched
}

// titleByHand reports whether the title is the user's own: there is one, and
// no landing wrote it. An emptied title is open to a suggestion again,
// although the field remembers that it was typed in.
func (m Model) titleByHand() bool {
	return !isBlankTitle(m.title.Value()) && !m.landing.titleSuggested
}

// worktreeIsSuggested reports whether the worktree toggle is still the
// suggestion's.
func (m Model) worktreeIsSuggested() bool {
	return m.landing.worktreeSuggested && !m.worktreeTouched
}

// suggestedOptions are the options that are still the suggestion's, by name,
// with the value each replaced.
func (m Model) suggestedOptions() map[string]string {
	still := map[string]string{}
	for name, replaced := range m.landing.replacedOptions {
		if !m.options.Touched(m.landing.optionsKind, name) {
			still[name] = replaced
		}
	}
	return still
}

// undoMovesProject reports whether undoing the suggestion would move the
// project row: a landing moved it, and the user has not made the project
// their own since.
func (m Model) undoMovesProject() bool {
	return m.landing.movedProject && !m.projectByHand()
}

// projectAnswered reports whether the check of the project on the row has
// answered. One that timed out has not (#202).
func (m Model) projectAnswered() bool { return !m.dirCheckPending() && !m.dirUnknown }

// projectMadeYours reports whether the user has made the project their own
// since the landing. The rows that follow from a project then stay with it
// (suggest spec §9.5), a suggested toggle included: a base is picked for the
// worktree it belongs to.
func (m Model) projectMadeYours() bool {
	own := m.landing.own
	filter := m.dir.Typed()
	return m.dir.Moves() > own.projectMoves || m.worktree.BasePicks() > own.basePicks ||
		(filter != "" && filter != own.projectFilter)
}

// --- landing (suggest spec §9.3) -------------------------------------------

// landSuggestion puts s into the form in one update: the project and
// everything that follows from it, then the title, the worktree toggle and
// the options on top, then the checks any such change schedules. On top of
// an earlier suggestion it starts from the user's own form, so that undo
// never returns to a suggestion.
//
// The order is forced. Until the project has moved the worktree toggle may
// be inert, because the old project is not a repository; and moving applies
// the new project's own default, over any toggle set before it.
//
// It does not look at whether a create is held or resolving. Nothing may
// land then (§9.6), and the caller is the one who knows.
func (m Model) landSuggestion(s suggestion) (Model, tea.Cmd, suggestionOutcome) {
	moves := s.check != nil && !m.projectByHand()
	if outcome, blocked := m.landingBlocked(s, moves); blocked {
		return m, nil, outcome
	}

	focusWasEnabled := m.form.FocusedEnabled()
	replacesLanding := m.landing.active
	replaced := m.landing
	projectReplaced, checks := m.putBackOwnForm()
	// The account row follows the picker, which answers for the project put
	// back only later: until then it reads as the replaced landing left it,
	// unless the user has since set the account, or changed what the picker
	// is asked with.
	ownPickerAsk := m.pickerAsk()
	accountRowLags := projectReplaced && m.accountChoice() == replaced.accountChoice &&
		ownPickerAsk == replaced.ownPickerAsk
	if moves && s.check.req.key == m.dir.Value() {
		// Back on the user's own project, which their own form answers for.
		// Only when its check never answered is this one needed. It is then
		// part of their own form, so it is applied before that form is kept.
		moves = false
		if !m.projectAnswered() {
			checks = m.moveProject(*s.check)
			projectReplaced = true
		}
	}
	// A landing that went back to the user's own project counts as one that
	// moved it, so that undoing it puts back the facts captured below, as
	// undoing any other landing does: a branch list that failed since would
	// otherwise stay failed (review 3 of #417, finding 1).
	next := landing{active: true, own: m.captureOwnForm(), movedProject: moves || projectReplaced}
	// The rows that follow from others (the placement from the worktree, an
	// inert row from the project) are settled first, as followRows would
	// settle them for the form undo leaves.
	m.syncDerivedInertness()
	next.ownRows = m.captureOwnRows(replaced.ownRows, projectReplaced, accountRowLags)
	if moves {
		checks = m.moveProject(*s.check)
		projectReplaced = true
	}
	next.projectKey = m.projectKey
	next.worktreeSuggested = m.worktreeIsSuggested() // Left on by an earlier undo.
	if s.asked != nil {
		s = m.withCheckedValues(s)
	}
	valueCmd, applied := m.applySuggestedValues(s, &next)
	if !projectReplaced && !applied && !replacesLanding {
		m.applied = m.appliedBy(s)
		return m, nil, suggestionChangesNothing
	}
	next.accountChoice = m.accountChoice()
	next.ownPickerAsk = ownPickerAsk
	m.landing = next
	m.applied = m.appliedBy(s)
	follow := m.followRows(projectReplaced, focusWasEnabled)
	return m, tea.Batch(checks, valueCmd, follow), suggestionLanded
}

// withCheckedValues is s with the values its answer may give the form as it
// now stands, the project row moved (suggest.CheckValues).
//
// Which project the worktree choice was made for is the one rule both sides
// state: CheckValues by Place, worktreeTakesSuggestion by the keys the form
// holds. The form's keys decide, since only they also know a project the
// user moved to during the wait, so the landing's Place is the answer's own
// exactly when worktreeTakesSuggestion would take it.
func (m Model) withCheckedValues(s suggestion) suggestion {
	kind := m.agent.Value()
	place := suggest.Place{Path: m.projectKey}
	if (s.projectKey != "" && s.projectKey == m.projectKey) || s.project == m.dir.Value() {
		place = s.place
	}
	values := suggest.CheckValues(s.asked.answer, s.asked.named, s.asked.asked, suggest.Landing{
		Project:         place,
		IsGitRepository: m.worktree.Enabled(),
		AgentKind:       kind,
		Options:         agentopts.Values(m.options.ValuesOf(kind)),
		ExtraArgs:       m.cfg.Agents.ExtraArgs[kind],
		ByHand: suggest.ByHand{
			Title:          m.titleByHand(),
			Worktree:       m.worktreeTouched,
			Model:          m.options.Touched(kind, agentopts.ModelOption),
			Effort:         m.options.Touched(kind, agentopts.EffortOption),
			PermissionMode: m.options.Touched(kind, permissionModeOption),
		},
	})
	s.title, s.worktree = values.Title, values.Worktree
	s.optionsKind, s.options = s.asked.asked.AgentKind, values.Options
	return s
}

// landingBlocked reports why s cannot land now, before anything is moved.
func (m Model) landingBlocked(s suggestion, moves bool) (suggestionOutcome, bool) {
	switch {
	case moves && (s.check.timedOut || !s.check.dirExists):
		return suggestionProjectUnusable, true
	case moves:
		return 0, false
	case m.undoMovesProject() && !m.landing.own.projectAnswered:
		return suggestionNeedsOwnProjectChecked, true
	case m.dirCheckPending():
		return suggestionAwaitsProjectCheck, true
	}
	return 0, false
}

// moveProject moves the project row to the checked project and applies the
// check's answer, exactly as handleDirResult applies one.
//
// The move IS that project's check. So it retires whatever check is still
// out, and followRows records the moved row as already seen: either one
// would run applyProjectDefaults a second time.
func (m *Model) moveProject(check dirResultMsg) tea.Cmd {
	m.offerProject(check.req.key)
	m.dir.SetValue(check.req.key)
	m.reqs.dir++
	m.dirLandedVersion = m.reqs.dir
	// The old project's branches and checked-out branch say nothing here.
	// Emptied before the new base is applied, so that SetBase holds that ref
	// for the new list rather than finding its namesake in the old one.
	m.restoreBase(form.BaseState{})
	m.baseListNote, m.uncheckedBaseRef = "", ""
	settle := m.applyProjectAnswer(check)
	// The line under the base is rewritten when the base moves, and the new
	// project's can have the same name.
	m.refreshBaseStatus()
	return settle
}

// offerProject adds path to the project row's candidates when no list
// supplied it: the map can name a directory that is in no open workspace and
// no recent session. Last, so the opening project keeps the first row.
func (m *Model) offerProject(path string) {
	if slices.Contains(m.projectCandidates, path) {
		return
	}
	m.projectCandidates = append(slices.Clone(m.projectCandidates), path)
	m.supplyDirCandidates(m.projectCandidates)
}

// applySuggestedValues applies the title, the toggle and the options that
// the form as it now stands allows (suggest spec §7.2), records them in l,
// and reports whether any of them changed a value. One that was there
// already is not the suggestion's: it is what the session would have had.
func (m *Model) applySuggestedValues(s suggestion, l *landing) (tea.Cmd, bool) {
	if !isBlankTitle(s.title) && !m.titleByHand() {
		m.title.SetTitle(s.title, false)
		l.titleSuggested = true
	}
	l.title = m.title.Value()

	movesWorktree := s.worktree != nil && *s.worktree != m.worktree.On() && m.worktreeTakesSuggestion(s)
	if movesWorktree {
		m.worktree.SetOn(*s.worktree)
		l.worktreeSuggested, l.worktreeApplied = true, true
	}

	optionsCmd := m.applySuggestedOptions(s, l)
	return optionsCmd, l.titleSuggested || movesWorktree || len(l.replacedOptions) > 0
}

// worktreeTakesSuggestion reports whether the toggle may take s's value: it
// is not the user's own, the project is a repository, and it is the project
// the choice was made for. A linked checkout and its repository share a key,
// and count as one project. A project whose check timed out is not known to
// be either.
func (m Model) worktreeTakesSuggestion(s suggestion) bool {
	if m.worktreeTouched || m.dirUnknown || !m.worktree.Enabled() {
		return false
	}
	sameRepository := s.projectKey != "" && s.projectKey == m.projectKey
	return sameRepository || s.project == m.dir.Value()
}

// applySuggestedOptions sets the options s brings, while the agent is still
// the kind they were asked for.
func (m *Model) applySuggestedOptions(s suggestion, l *landing) tea.Cmd {
	l.optionsKind = s.optionsKind
	l.replacedOptions = map[string]string{}
	if m.agent.Value() != s.optionsKind {
		return nil
	}
	var cmds []tea.Cmd
	current := m.options.ValuesOf(s.optionsKind)
	for name, value := range s.options {
		if value == "" || value == current[name] || m.options.Touched(s.optionsKind, name) {
			continue
		}
		cmd, held := m.options.SetValue(s.optionsKind, name, value)
		if !held {
			continue
		}
		l.replacedOptions[name] = current[name]
		cmds = append(cmds, cmd)
	}
	return tea.Batch(cmds...)
}

// --- undo (suggest spec §9.5) ----------------------------------------------

// undoSuggestion takes the suggestion off the form in one update. What the
// user changed since it landed stays, in any row, and the checks start again
// for the form that is left.
func (m Model) undoSuggestion() (Model, tea.Cmd) {
	if !m.landing.active {
		return m, nil
	}
	focusWasEnabled := m.form.FocusedEnabled()
	own := m.landing.own
	projectReplaced, checks := m.putBackOwnForm()
	if projectReplaced && !own.projectAnswered {
		checks = tea.Batch(checks, m.scheduleDirCheck(own.project))
	}
	return m, tea.Batch(checks, m.followRows(projectReplaced, focusWasEnabled))
}

// captureOwnForm records the form before a landing moves anything in it.
func (m Model) captureOwnForm() ownForm {
	return ownForm{
		title:        m.title.Value(),
		titleTouched: m.title.Touched(),
		branch:       m.worktree.Branch(),

		project:           m.dir.Value(),
		projectCandidates: m.projectCandidates,
		projectMoves:      m.dir.Moves(),
		projectFilter:     m.dir.Typed(),
		basePicks:         m.worktree.BasePicks(),
		projectAnswered:   m.projectAnswered(),
		dirInvalid:        m.dirInvalid,
		isGitRepo:         m.worktree.Enabled(),
		linked:            m.linked,
		projectKey:        m.projectKey,
		repoConfig:        m.repoConfig,
		resolved:          m.resolved,
		clearedDir:        m.clearedDir,
		clearedKey:        m.clearedKey,
		machineKey:        m.mach.key,

		worktreeOn:        m.worktree.On(),
		worktreeSuggested: m.worktreeIsSuggested(),
		placement:         m.placement.Value(),
		agentKind:         m.agent.Value(),

		base:             m.worktree.BaseState(),
		baseListNote:     m.baseListNote,
		baseNote:         m.baseNote,
		uncheckedBaseRef: m.uncheckedBaseRef,
		behindKey:        m.lastBehindKey,
		behindNote:       m.baseBehindNote,
	}
}

// putBackOwnForm takes the suggestion's values off the form, leaving every
// value the user has made their own, and reports whether the project was
// replaced. The Cmd checks the restored base; every other check is
// followRows', which the caller runs once it has finished moving values.
//
// The user's own project when its check never answered is left pending: the
// caller either schedules that check again or moves the row elsewhere.
func (m *Model) putBackOwnForm() (projectReplaced bool, baseCheck tea.Cmd) {
	if !m.landing.active {
		return false, nil
	}
	undone := m.landing
	projectReplaced = m.undoMovesProject()
	worktreeGoesBack := m.worktreeIsSuggested() && !projectReplaced && !m.projectMadeYours()
	options := m.suggestedOptions()
	// A suggested toggle that stays is still nobody's choice: a create does
	// not remember it (suggest spec §10.3), and it ends with its project.
	m.landing = landing{projectKey: undone.projectKey, worktreeSuggested: m.worktreeIsSuggested()}
	if projectReplaced || worktreeGoesBack {
		m.landing = landing{projectKey: undone.own.projectKey, worktreeSuggested: undone.own.worktreeSuggested}
	}

	if undone.titleSuggested {
		m.title.PutBack(undone.own.title, undone.own.titleTouched)
	}
	for name, replaced := range options {
		m.options.SetValue(undone.optionsKind, name, replaced)
	}
	if projectReplaced {
		baseCheck = m.putBackProject(undone)
	}
	if worktreeGoesBack {
		m.worktree.SetOn(undone.own.worktreeOn)
	}
	baseGaveUpSince := m.uncheckedBaseRef != "" && undone.own.uncheckedBaseRef == ""
	if baseGaveUpSince && !m.baseTouched {
		// A landing that went back to this project checked its base again. A
		// create is refused while that is unknown, and it was not before. Not
		// for a base the user picked, which scheduleBaseSettle does not check.
		m.uncheckedBaseRef = ""
		baseCheck = m.scheduleBaseSettle()
		m.refreshBaseStatus()
	}
	if undone.titleSuggested || projectReplaced {
		m.putBackBranch(undone)
	}
	if projectReplaced || worktreeGoesBack {
		// The base is the one the user had, so the line about it comes back
		// and stands until followRows' question is answered.
		m.lastBehindKey, m.baseBehindNote = undone.own.behindKey, undone.own.behindNote
	}
	return projectReplaced, baseCheck
}

// putBackProject puts the project row back, with its check's answer and the
// rows that follow from it. It runs no check: the answer is the one the
// landing kept.
func (m *Model) putBackProject(undone landing) tea.Cmd {
	own := undone.own
	m.projectCandidates = own.projectCandidates
	m.supplyDirCandidates(m.projectCandidates)
	m.dir.SetValue(own.project)
	if own.projectAnswered {
		m.dir.SetValidity(own.project, answeredValidity(!own.dirInvalid, own.isGitRepo))
	} else {
		// One past the landed version: unanswered is what it was.
		m.reqs.dir++
	}
	m.dirInvalid = own.dirInvalid
	m.linked = own.linked
	m.projectKey = own.projectKey
	m.repoConfig = own.repoConfig
	m.resolved = own.resolved
	m.clearedDir, m.clearedKey = own.clearedDir, own.clearedKey

	// The toggle before the git target: SetOn does nothing on an inert row,
	// and this may be about to make the row inert. A row that is inert now is
	// a plain directory's, where no landing moved the toggle.
	if !m.worktreeTouched {
		m.worktree.SetOn(own.worktreeOn)
	}
	m.worktree.SetGitTarget(own.isGitRepo)
	// Not placementTouched: moving the project withdraws the chip of the old
	// one's space, whoever chose it.
	m.placement.SetSpace(m.resolved.Space.Label)
	if !undone.placementChangedSince {
		m.placement.SetValue(own.placement)
	}
	if !m.agentTouched {
		m.agent.SetKind(own.agentKind)
	}
	if m.machine != nil {
		m.mach.key = own.machineKey
		m.applyMachineRule()
	}

	m.restoreBase(own.base)
	m.baseListNote, m.baseNote = own.baseListNote, own.baseNote
	m.uncheckedBaseRef = own.uncheckedBaseRef
	settle := m.scheduleBaseSettle()
	m.refreshBaseStatus()
	return settle
}

// putBackBranch follows a title or a project that undo has put back, the two
// things a branch is derived from: it gives back the branch that stood there,
// or derives one when the title has become the user's or an issue has brought
// its own. Seeded either way, so a branch the user typed stays.
//
// Two branches cannot be derived again, which is why one is kept.
// gitx.BranchSlug answers an empty title with a `session-…` name, where a
// form whose title has not been typed has no branch at all. And an issue that
// was chosen and then dropped leaves its branch on the row.
func (m *Model) putBackBranch(undone landing) {
	title := m.title.Value()
	if title == undone.own.title && !undone.issueChosenSince {
		m.worktree.SetBranch(undone.own.branch, true)
	} else {
		m.worktree.SetBranch(m.branchSuggestion(), true)
	}
	// Seen, so that reactToChanges does not derive a branch for it as well.
	m.lastTitle = title
}

// restoreBase hands the worktree row a whole base state under the next
// version of the counter its lists share.
func (m *Model) restoreBase(s form.BaseState) {
	m.baseItemsVersion++
	m.worktree.RestoreBase(m.baseItemsVersion, s)
}

// --- what follows either (suggest spec §9.3, step 3) -----------------------

// followRows schedules what a landing or an undo owes once every value is in
// place, and records those values as the app's own.
//
// projectReplaced is whether the project's facts were replaced, which can be
// true of a row that reads the same: a second answer naming the same project
// goes through the user's own.
func (m *Model) followRows(projectReplaced, focusWasEnabled bool) tea.Cmd {
	m.syncDerivedInertness()
	// Before anything diffs them: these are the app's moves, and
	// noteUserEdits would take them for the user's.
	m.snapshotAppliedDefaults()

	var cmds []tea.Cmd
	if focusWasEnabled && !m.form.FocusedEnabled() {
		cmds = append(cmds, m.form.FocusNext())
	}
	if projectReplaced {
		project := m.dir.Value()
		// Already answered, or scheduled by undoSuggestion: reactToChanges
		// must not see a moved row to check.
		m.lastDir = project
		cmds = append(cmds, m.scheduleBaseCheck(project), m.schedulePickerPreview(project))
	}
	// No real key is empty, so the duplicate check always starts again. Its
	// own diff cannot be relied on here: syncDerivedInertness above has
	// already resynced the toggle it compares.
	m.lastDupKey = ""
	// Forced for the same reason: after an undo the base reads as already
	// asked about, while the answer still out is about the undone one.
	cmds = append(cmds, m.scheduleBaseBehind(true))
	return tea.Batch(append(cmds, m.reactToChanges()...)...)
}
