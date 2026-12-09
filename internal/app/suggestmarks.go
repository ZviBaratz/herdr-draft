package app

import (
	"strings"

	"github.com/ZviBaratz/herdr-draft/internal/form"
)

// The mark (suggest spec §9.4): `✦` on every row that reads differently
// after a landing than in the user's own form, and `⌃G undo` among the
// prompt's hints while ⌃G undoes.
//
// A row is marked when two things hold. It reads differently from how it
// read in the user's own form when the suggestion landed (landing.ownRows),
// which keeps the mark off a row the landing changed nothing in, such as an
// agent row whose new project launches the same agent. And something the
// landing changed is still in it (landingOwnsRow), which takes the mark off
// once the user has made all of it theirs: changing the effort leaves `✦` on
// an options row whose model is still the suggestion's.

// accountChoiceSeparator joins the parts of accountChoice.
const accountChoiceSeparator = "|"

// showSuggestion pushes the marks and the prompt's ⌃G hint into the form. It
// runs after every update, so that whatever moved a value, the rows say so.
func (m *Model) showSuggestion() {
	if !m.suggestConfigured() {
		return
	}
	m.form.SetMarks(m.suggestionMarks())
	// While a create is held ⌃G only says `waiting to create` (§9.6).
	undoes := m.landing.active && !m.ask.active && !m.createHeld() && m.prompt.Value() == m.ask.landedPrompt
	m.form.SetSuggestUndoes(undoes)
}

// suggestionMarks are the IDs of the rows that carry the mark.
func (m Model) suggestionMarks() []string {
	if !m.landing.active {
		return nil
	}
	var marked []string
	for _, id := range m.form.SectionIDs() {
		if m.landingOwnsRow(id) && m.rowReadsDifferently(id) {
			marked = append(marked, id)
		}
	}
	return marked
}

// rowReadsDifferently reports whether the row id reads otherwise than in the
// user's own form. The account row is compared by the account it names: a
// usage figure that moved is not a change, and a picker that has not
// answered yet names none (suggest spec §9.4).
func (m Model) rowReadsDifferently(id string) bool {
	now, own := m.rowReading(id), m.landing.ownRows[id]
	if id == accountRowID {
		return accountReadsDifferently(now, own)
	}
	return now != own
}

// rowReading is what the row id says, for comparing with the user's own
// form. The title and project rows draw their input in place of their value
// while focused, so they are read by value: focus must not move a mark.
func (m Model) rowReading(id string) string {
	switch id {
	case "title":
		return m.title.Value()
	case "dir":
		return m.dir.Value()
	}
	return m.form.RowText(id)
}

// accountReadsDifferently reports whether the account row now names another
// account than own did. A bare `auto` names none: a picker that had not
// answered, then or now, leaves nothing to compare.
func accountReadsDifferently(now, own string) bool {
	named, ownNamed := accountNamed(now), accountNamed(own)
	if named == form.AccountAutoLabel || ownNamed == form.AccountAutoLabel {
		return false
	}
	return named != ownNamed
}

// accountRowID is the account row's section ID.
const accountRowID = "account"

// accountNamed is the head of an account row: the account it names, before
// its plan and windows.
func accountNamed(row string) string {
	head, _, _ := strings.Cut(row, " · ")
	return head
}

// landingOwnsRow reports whether something the landing changed is still in
// the row id: a value still the suggestion's, or one a row follows from. A
// row follows from the project when undo would move the project away; the
// placement also follows the worktree toggle (a worktree gets its own
// space), and the account the options, which the picker is asked with.
func (m Model) landingOwnsRow(id string) bool {
	followsProject := m.undoMovesProject()
	// A project changes the options only through the agent kind it brings,
	// so they follow it while that kind is on the row and the agent is not
	// the user's. They are the suggestion's only while the agent is the kind
	// they were suggested for.
	optionsFollowProject := followsProject && !m.agentTouched && m.agent.Value() != m.landing.own.agentKind
	optionsSuggested := m.agent.Value() == m.landing.optionsKind && len(m.suggestedOptions()) > 0
	switch id {
	case "title":
		return m.landing.titleSuggested
	case "dir":
		return followsProject
	case "worktree":
		branchFromTitle := m.landing.titleSuggested && !m.worktree.BranchTouched()
		return followsProject || m.worktreeIsSuggested() || branchFromTitle
	case "options":
		return optionsSuggested || optionsFollowProject
	case "agent":
		return followsProject && !m.agentTouched
	case "placement":
		return (followsProject || m.worktreeIsSuggested()) && !m.landing.placementChangedSince
	case "machine":
		return followsProject && !m.mach.touched
	case accountRowID:
		follows := followsProject || optionsSuggested
		return follows && m.accountChoice() == m.landing.accountChoice
	}
	return false
}

// accountChoice is what the account row is set to, as opposed to what it
// shows: a pin, or the picker. A choice that differs from the landed one is
// the user's.
func (m Model) accountChoice() string {
	if m.account == nil {
		return ""
	}
	auto := ""
	if m.account.IsAuto() {
		auto = form.AccountAutoLabel
	}
	return m.account.Pin() + accountChoiceSeparator + auto
}

// pickerAsk is what the account picker is asked with besides the project:
// the agent kind and the session's model and effort, and the machine, which
// decides whether the picker is asked at all (another machine uses its own
// login, machine spec §6.3) and so what the row says.
func (m Model) pickerAsk() string {
	model, effort := m.pickerSession()
	return strings.Join([]string{m.agent.Value(), model, effort, m.machineLabel()}, accountChoiceSeparator)
}

// captureOwnRows reads every row of the user's own form, before a landing
// moves anything.
//
// On top of an earlier suggestion whose undo moved the project back, the
// account row still names the account of that suggestion's project: the
// picker answers for the project put back only later. With the choice and
// what the picker is asked with unchanged since, the earlier reading stands
// in (accountRowLags). Otherwise, under `auto`, no reading of the user's own
// project exists, so it is recorded as naming none and never compared: the
// row then misses a mark it may deserve rather than take one it does not.
// Knowing would take the picker's answer for a project nobody is on.
func (m Model) captureOwnRows(replaced map[string]string, projectPutBack, accountRowLags bool) map[string]string {
	rows := map[string]string{}
	for _, id := range m.form.SectionIDs() {
		rows[id] = m.rowReading(id)
	}
	switch {
	case accountRowLags:
		if own, ok := replaced[accountRowID]; ok {
			rows[accountRowID] = own
		}
	case projectPutBack && m.account != nil && m.account.IsAuto():
		rows[accountRowID] = form.AccountAutoLabel
	}
	return rows
}
