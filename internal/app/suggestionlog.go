package app

import (
	"math"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/ZviBaratz/herdr-draft/internal/agentopts"
	"github.com/ZviBaratz/herdr-draft/internal/config"
	"github.com/ZviBaratz/herdr-draft/internal/form"
	"github.com/ZviBaratz/herdr-draft/internal/plan"
	"github.com/ZviBaratz/herdr-draft/internal/suggest"
)

// The suggestion log (suggest spec §11's #421 note): an entry for every ask,
// written to suggestion-log.json when the ask starts and again when it ends,
// and finished by a create from its answer. The record of corrections is
// corrections.go's, and this file only reads what it keeps.
//
// The entries are kept on the Model and written whole after any message that
// changed them (Update), so that each place an ask ends need only say how it
// ended. The create's own write is in persistStateCmd, since the popup closes
// once that has run.

// suggestionLog is this popup's entries, and what a create needs to finish
// the entry of the answer it was created from.
//
// Its slice is replaced, never written through, since the Model is a value
// and an older copy of it may still hold the same array.
type suggestionLog struct {
	// writer is the popup's own, made at its first ask.
	writer *config.SuggestionLogWriter
	asks   []config.LoggedAsk

	// isOpen is an entry whose ask has not ended, at openIndex, asked at
	// openedAt.
	isOpen    bool
	openIndex int
	openedAt  time.Time

	// hasApplied is an answer on record as applied (Model.applied), at
	// appliedIndex, which named answeredProject.
	hasApplied      bool
	appliedIndex    int
	answeredProject answeredProject

	// revision counts the changes to asks, and handedOut is the last one a
	// write was made for.
	revision  int
	handedOut int
}

// answeredProject is what a create's project is compared with: verdict
// when the landing already decided it, and otherwise the project the answer
// named, as rowProject spells it.
type answeredProject struct {
	verdict    config.ProjectVerdict
	rowProject string
}

// verdictFor is where a session created in createdProject was created,
// against the project the answer named.
func (p answeredProject) verdictFor(createdProject string) config.ProjectVerdict {
	switch {
	case p.verdict != "":
		return p.verdict
	case createdProject == p.rowProject:
		return config.ProjectSuggested
	default:
		return config.ProjectElsewhere
	}
}

// change replaces the entry at index with what edit makes of a copy of it.
func (l *suggestionLog) change(index int, edit func(*config.LoggedAsk)) {
	l.asks = slices.Clone(l.asks)
	edit(&l.asks[index])
	l.revision++
}

// open starts the entry of an ask about prompt, made at.
func (l *suggestionLog) open(at time.Time, prompt string) {
	if l.writer == nil {
		l.writer = config.NewSuggestionLogWriter()
	}
	l.asks = append(slices.Clone(l.asks), config.LoggedAsk{
		At:          at.UTC(),
		PromptStart: config.PromptStart(prompt),
		Outcome:     config.AskAsking,
	})
	l.isOpen, l.openIndex, l.openedAt = true, len(l.asks)-1, at
	l.revision++
}

// close ends the open entry, if there is one, with outcome at, and reason
// for a failed one.
func (l *suggestionLog) close(at time.Time, outcome config.AskOutcome, reason error) {
	if !l.isOpen {
		return
	}
	elapsedMS := at.Sub(l.openedAt).Milliseconds()
	l.change(l.openIndex, func(entry *config.LoggedAsk) {
		entry.Outcome, entry.ElapsedMS = outcome, &elapsedMS
		if reason != nil {
			entry.Error = config.AskReason(reason.Error())
		}
	})
	l.isOpen = false
}

// noteAnswer keeps the answer the open ask got, before the check decides
// whether it lands.
func (l *suggestionLog) noteAnswer(answer suggest.Answer) {
	if !l.isOpen {
		return
	}
	answered := &config.LoggedAnswer{
		Project:   answer.Project,
		Title:     answer.Title,
		Worktree:  answer.Worktree,
		Model:     answer.Model,
		Effort:    answer.Effort,
		PlanFirst: answer.PlanFirst,
		Reason:    answer.Reason,
	}
	l.change(l.openIndex, func(entry *config.LoggedAsk) { entry.Answered = answered })
}

// noteLanding records that the open ask's answer reached the rows, applying
// applied, and that it is now the one a create is compared with. Every
// earlier answer is then off the form.
func (l *suggestionLog) noteLanding(applied appliedSuggestion, project answeredProject) {
	if !l.isOpen {
		return
	}
	l.supersedeAllBut(l.openIndex)
	l.change(l.openIndex, func(entry *config.LoggedAsk) { entry.Applied = loggedApplied(applied) })
	l.hasApplied, l.appliedIndex, l.answeredProject = true, l.openIndex, project
}

// supersedeAllBut marks every answer that reached the rows superseded, but
// the one at kept (-1 for none).
func (l *suggestionLog) supersedeAllBut(kept int) {
	for index, entry := range l.asks {
		reachedRows := entry.Outcome == config.AskLanded || entry.Outcome == config.AskUnchanged
		if index != kept && reachedRows && !entry.IsSuperseded {
			l.change(index, func(entry *config.LoggedAsk) { entry.IsSuperseded = true })
		}
	}
}

// cleared is the log a ⌃R ⌃R rebuild starts with: its entries, with the
// answer that was on the form superseded, as the rebuilt form starts without
// one (Model.applied).
func (l suggestionLog) cleared() suggestionLog {
	l.supersedeAllBut(-1)
	l.hasApplied = false
	return l
}

// write is the Cmd that writes the entries as they now are to stateDir, or
// nil when they have not changed since the last one.
func (l *suggestionLog) write(stateDir string) tea.Cmd {
	if l.writer == nil || stateDir == "" || l.revision == l.handedOut {
		return nil
	}
	l.handedOut = l.revision
	writer, revision, asks := l.writer, l.revision, l.asks
	return func() tea.Msg {
		_ = writer.Save(stateDir, revision, asks)
		return nil
	}
}

// finalRevision is the revision a create's write carries: the popup's last
// word on its entries. It runs on a copy of the log, so the Model's own
// revision does not move, and a revision one past it could meet a later
// write of the Model's carrying the same number, of which Save keeps only the
// first to land.
const finalRevision = math.MaxInt

// createdWrite is the write that finishes the entry of the answer a create
// was compared with: what created made in createdProject (a rowProject), and
// where that was against what the answer named. nil with no such answer.
// Called on a value, the Model keeps its entries as they were, and
// finalRevision keeps any write it hands out later from undoing this one.
// It also refuses every such write whole, so it ends the popup's log. That
// holds because a popup that has started a create never goes back to its
// form (Model.submitting is never cleared): a change that let it go on
// would need its later asks to come after this write instead.
func (l suggestionLog) createdWrite(stateDir string, created plan.Input, createdProject string) func() {
	if !l.hasApplied || stateDir == "" {
		return nil
	}
	made := loggedCreated(created, createdProject)
	verdict := l.answeredProject.verdictFor(createdProject)
	l.change(l.appliedIndex, func(entry *config.LoggedAsk) {
		entry.Created, entry.ProjectVerdict = made, verdict
	})
	writer, asks := l.writer, l.asks
	return func() { _ = writer.Save(stateDir, finalRevision, asks) }
}

// loggedApplied is applied under the answer's names.
func loggedApplied(applied appliedSuggestion) config.LoggedValues {
	var values config.LoggedValues
	if applied.project != nil {
		values.Project = config.StringValue(applied.project.suggested)
	}
	if applied.title != nil {
		values.Title = config.StringValue(*applied.title)
	}
	if applied.worktree != nil {
		worktree := *applied.worktree
		values.Worktree = &worktree
	}
	setLoggedOptions(&values, applied.options)
	return values
}

// loggedCreated is what created made in createdProject, under the answer's
// names.
func loggedCreated(created plan.Input, createdProject string) config.LoggedValues {
	worktree := created.UseWorktree
	values := config.LoggedValues{
		Project:  config.StringValue(createdProject),
		Title:    config.StringValue(created.Title),
		Worktree: &worktree,
	}
	setLoggedOptions(&values, created.AgentOptions)
	return values
}

// setLoggedOptions puts the options an answer can suggest into values. An
// option with no value is one the session goes without.
func setLoggedOptions(values *config.LoggedValues, options map[string]string) {
	for name, value := range options {
		if value == "" {
			continue
		}
		switch name {
		case agentopts.ModelOption:
			values.Model = config.StringValue(value)
		case agentopts.EffortOption:
			values.Effort = config.StringValue(value)
		case permissionModeOption:
			values.PermissionMode = config.StringValue(value)
		}
	}
}

// writeSuggestionLog is the Cmd that writes the log after msg changed it, or
// nil. Never after esc: tea.Batch runs a write beside the quit, which may
// end the process halfway through it, so an ask esc ends keeps the entry its
// start wrote, which reads `asking`, as an ask the popup closed on any other
// way does.
func (m *Model) writeSuggestionLog(msg tea.Msg) tea.Cmd {
	if _, quits := msg.(form.CancelMsg); quits {
		return nil
	}
	return m.suggestionLog.write(m.stateDir)
}

// answeredProjectOf is what s, which has just reached the rows, named for a
// project. It is decided here rather than at the create because only here is
// the row known to hold the project the answer named, when it named one.
func (m Model) answeredProjectOf(s suggestion) answeredProject {
	switch {
	case m.projectByHand():
		return answeredProject{verdict: config.ProjectByHand}
	case s.asked == nil || s.asked.named == "":
		return answeredProject{verdict: config.ProjectBlank}
	default:
		return answeredProject{rowProject: m.rowProject()}
	}
}
