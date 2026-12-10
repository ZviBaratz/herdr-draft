package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/ZviBaratz/herdr-draft/internal/agentopts"
	"github.com/ZviBaratz/herdr-draft/internal/config"
	"github.com/ZviBaratz/herdr-draft/internal/form"
	"github.com/ZviBaratz/herdr-draft/internal/suggest"
)

// Asking for a suggestion, waiting for it and handing its answer to
// landSuggestion (suggest spec §9.1, §9.2, §9.3, §9.5 to §9.8). Where the
// values go once they land is suggestion.go's; this file decides when an
// answer may land at all, and what the footer says meanwhile.
//
// The line after a landing is suggestline.go's, and the marks are
// suggestmarks.go's.

// suggestTickInterval is how often the waiting footer counts a second.
const suggestTickInterval = time.Second

// justSuggestedGuard is how long after a landing the first create is refused
// (suggest spec §9.6): the key was pressed for the screen before it.
const justSuggestedGuard = 500 * time.Millisecond

// The footer's words for a suggestion (suggest spec §9.2, §9.6, §9.7).
const (
	waitingLineFormat     = "suggesting… %ds · ⌃G stop"
	noPromptLine          = "type a prompt first"
	waitingToCreateLine   = "waiting to create"
	justSuggestedLine     = "just suggested: press again"
	noTitleWhileAskedLine = "title required: the suggestion brings one"
	changesNothingLine    = "nothing to change"
	failedLinePrefix      = "no suggestion: "
)

// errProjectNotADirectory is a suggested project whose check found nothing
// there.
var errProjectNotADirectory = errors.New("the project it named is not a directory")

// suggestSource is internal/suggest's side that reads the disk or starts a
// process. suggestPackage is the package itself; tests hand in a fake.
type suggestSource interface {
	LoadMap(configDir string) (suggest.Map, error)
	ListProjects(ctx context.Context, sources suggest.Sources, worktrees suggest.WorktreeResolver) ([]suggest.Project, error)
	ResolvePlace(ctx context.Context, path string, worktrees suggest.WorktreeResolver) suggest.Place
	CanonicalProject(answer suggest.Answer) string
	// New is the suggester cfg asks for. accountConfigDir is the account
	// directory the picker gave `account_dir`, and "" without one
	// (suggestaccount.go).
	New(cfg config.Config, stateDir, accountConfigDir string) (suggest.Suggester, error)
}

// suggestPackage is suggestSource over internal/suggest.
type suggestPackage struct{}

func (suggestPackage) LoadMap(configDir string) (suggest.Map, error) {
	return suggest.LoadMap(configDir)
}

func (suggestPackage) ListProjects(ctx context.Context, sources suggest.Sources, worktrees suggest.WorktreeResolver) ([]suggest.Project, error) {
	return suggest.ListProjects(ctx, sources, worktrees)
}

func (suggestPackage) ResolvePlace(ctx context.Context, path string, worktrees suggest.WorktreeResolver) suggest.Place {
	return suggest.ResolvePlace(ctx, path, worktrees)
}

func (suggestPackage) CanonicalProject(answer suggest.Answer) string {
	return suggest.CanonicalProject(answer)
}

func (suggestPackage) New(cfg config.Config, stateDir, accountConfigDir string) (suggest.Suggester, error) {
	return suggest.New(cfg, stateDir, accountConfigDir)
}

// footerLine is what the footer's left says about suggesting, and how long
// it stays (suggest spec §9.5, §9.7).
type footerLine int

const (
	// lineNone leaves the footer to the focused row's hints.
	lineNone footerLine = iota
	// lineWaiting is the wait's counter, which only the ask itself ends.
	lineWaiting
	// lineUntilNextKey is a failure or a refusal, gone at the next key.
	lineUntilNextKey
	// lineLanded is what a landing did, gone when the focus moves or the
	// user changes a row (suggest spec §9.5).
	lineLanded
)

// askState is the suggestion being asked for, from the key to the landing,
// and the footer line about suggesting.
type askState struct {
	// active is an ask that is out: the call is running, or its answer waits
	// for a project's check (pending).
	active bool
	// version is reqs.suggest when it was asked.
	version int
	// stop kills the call. Called when the ask ends in any way.
	stop context.CancelFunc
	// startedAt is when it was asked, for the counter and for the limit
	// that also bounds a pending answer.
	startedAt time.Time
	// prompt is the prompt it is about.
	prompt string
	// pending is an answer that may land only once a project's own check
	// has answered (suggestionAwaitsProjectCheck,
	// suggestionNeedsOwnProjectChecked).
	pending *suggestion
	// pendingWait is which check pending waits for.
	pendingWait pendingWait
	// awaitsAccount is an ask whose call has not started, because the
	// account that pays for it has not been picked yet (suggestaccount.go).
	// request is what the call will be asked with once it has.
	awaitsAccount bool
	request       askRequest

	// lastAskedPrompt is the prompt of the last ask, for `on_tab`, which asks
	// only about a prompt that has changed since (suggest spec §9.2).
	lastAskedPrompt string
	// landedPrompt is the prompt the suggestion on the form was asked about.
	// ⌃G undoes that suggestion only while the prompt still reads so
	// (suggest spec §9.5).
	landedPrompt string
	// landedAt is when a suggestion last landed, zero once a create has
	// been tried since (suggest spec §9.6).
	landedAt time.Time

	line footerLine
}

// pendingWait is the check an answer that could not land yet waits for.
type pendingWait int

const (
	// waitsForRowCheck is the project row's own check, which handleDirResult
	// lands (suggestionAwaitsProjectCheck).
	waitsForRowCheck pendingWait = iota + 1
	// waitsForOwnCheck is the check of the user's own project that the
	// answer itself asked for (suggestionNeedsOwnProjectChecked), which
	// handleAskOwnChecked lands.
	waitsForOwnCheck
)

// askRequest is everything an ask's goroutine reads, taken on the update
// loop when the key is pressed.
type askRequest struct {
	version   int
	configDir string
	stateDir  string
	cfg       config.Config

	prompt      string
	own         ownValues
	set         suggest.SetByHand
	openSpaces  []string
	remembered  config.Projects
	projectKept bool // the project is the user's own choice (suggest spec §10.1)
	// ownProjectKey is the projects.json key of own.project, as the form
	// knew it when the key was pressed.
	ownProjectKey string
	// accountConfigDir is the picked account's directory with `account_dir`
	// set, and "" without it (suggestaccount.go).
	accountConfigDir string
}

// askAnsweredMsg is an ask's answer: the model's, checked as far as it can be
// before the landing, or the reason there is none.
type askAnsweredMsg struct {
	version int
	err     error

	answer suggest.Answer
	named  string
	asked  suggest.Asked
	// mapFound is whether there was a project map, which the line after a
	// landing that names no project says (suggest spec §9.5).
	mapFound bool
	// askedProject and askedKey are the question's project, as the row
	// spelled it and by its projects.json key: the project an answer that
	// names none, or names it, is about. Read from the question rather than
	// the form, since the user can move the row while the model thinks, and
	// a worktree choice made for one project is applied in no other (§7.2).
	askedProject string
	askedKey     string
	// moveTo is the listed project the row is to move to, "" when it stays.
	// projectErr is CheckProject's refusal, which does not count when the
	// user has made the project their own by the time the answer lands.
	moveTo     string
	projectErr error
	// check is moveTo's own check, the same one a project chosen by hand
	// gets (suggest spec §9.3). nil when the project stays.
	check *dirResultMsg
	// accountConfigDir is the account the call was paid with, "" for none,
	// and isCallFailure says the program reported the call failed
	// (suggest.CallFailure): the account is then picked again
	// (suggestaccount.go).
	accountConfigDir string
	isCallFailure    bool
}

// askTickMsg is the waiting footer's second.
type askTickMsg struct{ version int }

// askOwnCheckedMsg is the check of the user's own project that a pending
// answer needs (suggestionNeedsOwnProjectChecked).
type askOwnCheckedMsg struct {
	version int
	check   dirResultMsg
}

// suggestConfigured reports whether the popup suggests at all: the
// `[suggest]` table is the switch (suggest spec §4). Without it ⌃G does
// nothing and no frame moves.
func (m Model) suggestConfigured() bool { return m.cfg.Suggest.Configured }

// initialFocus is the row the popup opens on: the prompt with a `[suggest]`
// table, since a suggestion is asked about the prompt (suggest spec §9.1),
// and the title otherwise (v2 spec §8).
func initialFocus(cfg config.Config) string {
	if cfg.Suggest.Configured {
		return "prompt"
	}
	return "title"
}

// createHeld reports whether a create is held for a check or out on its
// round trip, when nothing may land (suggest spec §9.6).
func (m Model) createHeld() bool {
	return m.submitHeld || m.submitResolving || m.submitting
}

// setLine puts text on the footer's left for as long as kind says, cut at
// its end when the window is too narrow for it.
func (m *Model) setLine(kind footerLine, text string) {
	m.setStatus(kind, form.StatusLine(text))
}

// setStatus puts status on the footer's left for as long as kind says.
func (m *Model) setStatus(kind footerLine, status form.FooterStatus) {
	m.ask.line = kind
	m.form.SetFooterStatus(status)
}

// clearLine gives the footer back to the focused row's hints.
func (m *Model) clearLine() { m.setLine(lineNone, "") }

// waitingLine is the counter's text after elapsed.
func waitingLine(elapsed time.Duration) string {
	return fmt.Sprintf(waitingLineFormat, int(elapsed/time.Second))
}

// --- the key (suggest spec §9.2, §9.5) --------------------------------------

// handleSuggestKey is ⌃G: it stops an ask that is out, undoes a suggestion
// that is on the form while the prompt is what it was asked about, and asks
// otherwise.
func (m Model) handleSuggestKey() (Model, tea.Cmd) {
	if !m.suggestConfigured() {
		return m, nil
	}
	if m.ask.active {
		m.endAsk(config.AskStopped)
		m.clearLine()
		return m, nil
	}
	if m.createHeld() {
		m.setLine(lineUntilNextKey, waitingToCreateLine)
		return m, nil
	}
	if m.landing.active && m.prompt.Value() == m.ask.landedPrompt {
		m.clearLine()
		// An undo needs no guard against a create (suggest spec §9.6).
		m.ask.landedAt = time.Time{}
		return m.undoSuggestion()
	}
	return m.startAsk()
}

// promptTabbed is ⇥ out of the prompt with `on_tab` (suggest spec §9.2):
// focus has already moved on, and this asks too when the prompt is not empty,
// has changed since the last ask, and no create is held.
func (m Model) promptTabbed() (Model, tea.Cmd) {
	prompt := m.prompt.Value()
	if !m.cfg.Suggest.OnTab || m.createHeld() || isBlankTitle(prompt) || prompt == m.ask.lastAskedPrompt {
		return m, nil
	}
	return m.startAsk()
}

// startAsk asks about the prompt on screen, replacing any ask still out.
func (m Model) startAsk() (Model, tea.Cmd) {
	prompt := m.prompt.Value()
	if isBlankTitle(prompt) {
		m.setLine(lineUntilNextKey, noPromptLine)
		return m, nil
	}
	m.endAsk(config.AskReplaced)
	// Recorded from here, so that a refusal by the settings is an ask that
	// failed (suggestionlog.go).
	m.suggestionLog.open(m.deps.Clock.now(), prompt)
	// Before anything runs: a combination of settings that refuses every
	// suggestion spends no pick (suggest spec §4).
	if err := suggest.CheckSettings(m.cfg); err != nil {
		return m.failAsk(err)
	}
	m.reqs.suggest++
	request := m.askRequest(prompt)
	m.ask.active = true
	m.ask.version = request.version
	m.ask.startedAt = m.deps.Clock.now()
	m.ask.prompt = prompt
	m.ask.pending, m.ask.pendingWait = nil, 0
	m.ask.lastAskedPrompt = prompt
	m.setLine(lineWaiting, waitingLine(0))
	tick := m.askTick(request.version)
	if m.cfg.Suggest.AccountDir == "" {
		m, call := m.launchAsk(request)
		return m, tea.Batch(call, tick)
	}
	m.ask.awaitsAccount, m.ask.request = true, request
	m, account := m.continueAccountWait()
	return m, tea.Batch(account, tick)
}

// launchAsk starts the call for request, with what is left of the limit.
//
// The context is begun here rather than in the Cmd, unlike the checks: the
// ask's stop has to exist the moment the call is started, so that a ⌃G, a
// create or a clear before bubbletea runs the Cmd still kills the call. A
// quit in that window waits out Shutdown's grace instead. The suggested
// project's check inside runAsk is bounded by its own budget and is not
// stopped by ⌃G; the model, which costs, is.
func (m Model) launchAsk(request askRequest) (Model, tea.Cmd) {
	remaining := m.askLimit() - m.deps.Clock.now().Sub(m.ask.startedAt)
	if remaining <= 0 {
		return m.failAsk(suggest.ErrNoAnswer)
	}
	ctx, release := m.deps.Lifetime.Begin()
	ctx, stop := context.WithCancel(ctx)
	m.ask.stop = stop
	m.ask.awaitsAccount, m.ask.request = false, askRequest{}
	return m, m.askCmd(ctx, release, request, remaining)
}

// askRequest takes what the question is built from: the user's own form,
// never one an earlier answer put on screen (suggest spec §6.1).
func (m Model) askRequest(prompt string) askRequest {
	own := m.ownValues()
	request := askRequest{
		version:     m.reqs.suggest,
		configDir:   m.configDir,
		stateDir:    m.stateDir,
		cfg:         m.cfg,
		prompt:      prompt,
		own:         own,
		set:         m.setByHand(own),
		remembered:  m.projects,
		projectKept: m.projectByHand(),

		ownProjectKey: m.ownProjectKey(),
	}
	for _, ws := range m.workspaces {
		if ws.Worktree == nil {
			continue
		}
		space := ws.Worktree.RepoRoot
		if space == "" {
			space = ws.Worktree.CheckoutPath
		}
		if space != "" {
			request.openSpaces = append(request.openSpaces, space)
		}
	}
	return request
}

// setByHand is what the user changed themselves, which the question tells
// the model it may not change (suggest spec §6.1, §10.1). The project is
// filled in by the ask, in the spelling the list uses.
func (m Model) setByHand(own ownValues) suggest.SetByHand {
	var set suggest.SetByHand
	if m.titleByHand() {
		set.Title = m.title.Value()
	}
	if m.worktreeTouched && !m.worktreeIsSuggested() {
		on := m.worktree.On()
		set.Worktree = &on
	}
	touched := func(name string) string {
		if m.options.Touched(own.agentKind, name) {
			return own.options[name]
		}
		return ""
	}
	set.Model = touched(agentopts.ModelOption)
	set.Effort = touched(agentopts.EffortOption)
	set.PermissionMode = touched(permissionModeOption)
	return set
}

// permissionModeOption is the mode's name in agentopts' declaration, which
// exports no constant for it.
const permissionModeOption = "permission_mode"

// askCmd runs the ask under one bound for all of it: the map, the list, the
// model and the suggested project's check (suggest spec §6.3). limit is what
// is left of it once the account has been picked. The bound is
// on the answer, as awaitCheck's is, because reading the map and the list
// stats directories the model or the user named, and a stalled mount ignores
// a context.
func (m Model) askCmd(ctx context.Context, release func(), request askRequest, limit time.Duration) tea.Cmd {
	source := m.suggestSource()
	git := m.deps.Git
	checkProject := func(path string) dirResultMsg { return m.projectCheck(unissuedRequest(path))() }
	return func() tea.Msg {
		answered, ok := AwaitCheck(ctx, release, limit, func(ctx context.Context) askAnsweredMsg {
			return runAsk(ctx, request, source, git, checkProject)
		})
		if !ok {
			return askAnsweredMsg{version: request.version, err: suggest.ErrNoAnswer}
		}
		return answered
	}
}

// askLimit is how long one ask may take: suggest.Limit, or a test's
// shorter askDeadline.
func (m Model) askLimit() time.Duration {
	if m.askDeadline > 0 {
		return m.askDeadline
	}
	return suggest.Limit
}

// unissuedRequest is a check request for path that no counter has issued: a
// suggested project's check is not the row's (projectCheck).
func unissuedRequest(path string) request { return request{key: path} }

// suggestSource is Deps.Suggest, or the package itself.
func (m Model) suggestSource() suggestSource {
	if m.deps.Suggest != nil {
		return m.deps.Suggest
	}
	return suggestPackage{}
}

// runAsk is one ask, from the map to the suggested project's check. Every
// error is a reason that reads after "no suggestion: ".
func runAsk(ctx context.Context, request askRequest, source suggestSource, worktrees suggest.WorktreeResolver, checkProject func(string) dirResultMsg) askAnsweredMsg {
	msg := askAnsweredMsg{version: request.version, askedProject: request.own.project, askedKey: request.ownProjectKey}
	projectMap, err := source.LoadMap(request.configDir)
	if err != nil {
		msg.err = err
		return msg
	}
	projects, err := source.ListProjects(ctx, suggest.Sources{
		Map:        projectMap,
		Remembered: request.remembered,
		Own:        request.own.project,
		OpenSpaces: request.openSpaces,
	}, worktrees)
	if err != nil {
		msg.err = err
		return msg
	}
	ownPlace := source.ResolvePlace(ctx, request.own.project, worktrees)
	set := request.set
	if request.projectKept {
		set.Project = ownPlace.Path
	}
	question := suggest.NewQuestion(suggest.OwnForm{
		Prompt:    request.prompt,
		Project:   ownPlace.Path,
		AgentKind: request.own.agentKind,
		Set:       set,
	}, projectMap, projects)

	msg.accountConfigDir = request.accountConfigDir
	suggester, err := source.New(request.cfg, request.stateDir, request.accountConfigDir)
	if err != nil {
		msg.err = err
		return msg
	}
	answer, err := suggester.Suggest(ctx, question)
	if err != nil {
		// Only a failure the program reported itself can be the account's,
		// such as a spent limit. One that could not start it, an answer
		// that is not JSON, and a call stopped or out of time cannot.
		var failure *suggest.CallFailure
		msg.err, msg.isCallFailure = err, errors.As(err, &failure)
		return msg
	}
	msg.answer = answer
	msg.mapFound = projectMap.IsFound
	msg.named = source.CanonicalProject(answer)
	msg.asked = suggest.Asked{Project: ownPlace, AgentKind: request.own.agentKind}
	msg.moveTo, msg.projectErr = suggest.CheckProject(suggest.ProjectFacts{
		Named:          msg.named,
		IsChosenByHand: request.projectKept,
		Own:            ownPlace,
		Listed:         projects,
	})
	if msg.moveTo != "" {
		check := checkProject(msg.moveTo)
		msg.check = &check
	}
	return msg
}

// askTick counts the wait's next second.
func (m Model) askTick(version int) tea.Cmd {
	clock := m.deps.Clock
	return func() tea.Msg {
		clock.sleep(suggestTickInterval)
		return askTickMsg{version: version}
	}
}

// handleAskTick updates the counter, and ends an ask that has waited past
// the limit for its project's check or for its account.
func (m Model) handleAskTick(msg askTickMsg) (Model, tea.Cmd) {
	if !m.ask.active || msg.version != m.ask.version {
		return m, nil
	}
	elapsed := m.deps.Clock.now().Sub(m.ask.startedAt)
	if (m.ask.pending != nil || m.ask.awaitsAccount) && elapsed >= m.askLimit() {
		return m.failAsk(suggest.ErrNoAnswer)
	}
	m.setLine(lineWaiting, waitingLine(elapsed))
	return m, m.askTick(msg.version)
}

// endAsk ends the ask that is out, if any: its process is killed, and its
// answer can no longer land, since the version moves on. Dropped, stopped
// and replaced all come here (suggest spec §9.2), and outcome says which, for
// the suggestion log (suggestionlog.go).
func (m *Model) endAsk(outcome config.AskOutcome) {
	if !m.ask.active {
		return
	}
	m.suggestionLog.close(m.deps.Clock.now(), outcome, nil)
	if m.ask.stop != nil {
		m.ask.stop()
	}
	m.ask.active = false
	m.ask.stop = nil
	m.ask.pending, m.ask.pendingWait = nil, 0
	m.ask.awaitsAccount, m.ask.request = false, askRequest{}
	m.reqs.suggest++
}

// failAsk ends the ask, and the footer says why until the next key. No row
// changes, and a failure never blocks a create (suggest spec §9.7).
//
// The log's entry is ended here rather than in endAsk, since a refusal by
// the settings fails an ask that endAsk does not count as out.
func (m Model) failAsk(reason error) (Model, tea.Cmd) {
	m.suggestionLog.close(m.deps.Clock.now(), config.AskFailed, reason)
	m.endAsk(config.AskFailed)
	m.setLine(lineUntilNextKey, failedLinePrefix+oneLine(reason.Error()))
	return m, nil
}

// oneLine is text on one line, for the footer.
func oneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// --- the answer (suggest spec §9.3) -----------------------------------------

// handleAskAnswered lands an answer that is still the one asked for.
func (m Model) handleAskAnswered(msg askAnsweredMsg) (Model, tea.Cmd) {
	// Ahead of the version: a failed call is evidence about its account
	// whichever ask made it.
	m.forgetFailedAccount(msg)
	if !m.ask.active || msg.version != m.ask.version {
		return m, nil
	}
	if msg.err != nil {
		return m.failAsk(msg.err)
	}
	m.suggestionLog.noteAnswer(msg.answer)
	if m.projectByHand() {
		// Asked again at the landing: the user may have chosen a project
		// while the model was thinking (suggest spec §7.1).
		msg.moveTo, msg.check, msg.projectErr = "", nil, nil
	}
	if msg.projectErr != nil {
		return m.failAsk(msg.projectErr)
	}
	s := suggestion{
		project:    msg.askedProject,
		projectKey: msg.askedKey,
		place:      msg.asked.Project,
		asked:      &askedAnswer{answer: msg.answer, named: msg.named, asked: msg.asked, mapFound: msg.mapFound},
	}
	if msg.check != nil {
		s.project, s.projectKey, s.check = msg.moveTo, msg.check.memoryKey, msg.check
		s.place = suggest.Place{Path: msg.moveTo}
	}
	return m.landAsked(s)
}

// ownProjectKey is the projects.json key of the user's own project, while the
// form knows it.
//
// "" when it is not known: until a project's own check has answered,
// projectKey still names the project before it, and a key that named another
// project would let that project take this one's worktree choice.
func (m Model) ownProjectKey() string {
	if m.undoMovesProject() {
		if !m.landing.own.projectAnswered {
			return ""
		}
		return m.landing.own.projectKey
	}
	if !m.projectAnswered() {
		return ""
	}
	return m.projectKey
}

// landAsked lands s, or keeps it until the check it needs has answered.
func (m Model) landAsked(s suggestion) (Model, tea.Cmd) {
	if m.createHeld() {
		// Nothing lands while a create is held or resolving (suggest spec
		// §9.6). A create drops the ask when its key is pressed, so this is
		// the guard behind that rule rather than a path anything takes.
		m.endAsk(config.AskDropped)
		return m, nil
	}
	// Read before the landing: the rows are shared with the model it returns.
	rowBefore := m.dir.Value()
	next, cmd, outcome := m.landSuggestion(s)
	switch outcome {
	case suggestionLanded:
		next.ask.landedPrompt = next.ask.prompt
		next.ask.landedAt = next.deps.Clock.now()
		next.suggestionLog.noteLanding(next.applied, next.answeredProjectOf(s))
		next.endAsk(config.AskLanded)
		next.setStatus(lineLanded, next.landedLine(s, rowBefore))
		return next, cmd
	case suggestionChangesNothing:
		next.suggestionLog.noteLanding(next.applied, next.answeredProjectOf(s))
		next.endAsk(config.AskUnchanged)
		next.setLine(lineUntilNextKey, changesNothingLine)
		return next, cmd
	case suggestionAwaitsProjectCheck:
		m.ask.pending, m.ask.pendingWait = &s, waitsForRowCheck
		return m, nil
	case suggestionNeedsOwnProjectChecked:
		m.ask.pending, m.ask.pendingWait = &s, waitsForOwnCheck
		return m, m.checkOwnProject(m.landing.own.project)
	default: // suggestionProjectUnusable
		reason := errProjectNotADirectory
		if s.check != nil && s.check.timedOut {
			reason = suggest.ErrNoAnswer
		}
		return m.failAsk(reason)
	}
}

// checkOwnProject checks the user's own project for a pending answer that
// takes the row back to it, after an earlier landing retired its first check
// before it answered.
func (m Model) checkOwnProject(project string) tea.Cmd {
	version := m.ask.version
	check := m.projectCheck(unissuedRequest(project))
	return func() tea.Msg { return askOwnCheckedMsg{version: version, check: check()} }
}

// handleAskOwnChecked lands the pending answer with its own project's check.
func (m Model) handleAskOwnChecked(msg askOwnCheckedMsg) (Model, tea.Cmd) {
	if !m.ask.active || msg.version != m.ask.version || m.ask.pendingWait != waitsForOwnCheck {
		return m, nil
	}
	s := *m.ask.pending
	m.ask.pending, m.ask.pendingWait = nil, 0
	// Should the user have chosen a project themselves meanwhile,
	// landSuggestion moves nothing and leaves this check unread, and the
	// answer waits for the row's own check instead (waitsForRowCheck).
	check := msg.check
	s.check = &check
	return m.landAsked(s)
}

// landPending lands an answer that waited for the project row's own check,
// once that check has answered. It runs after every dirResultMsg, a stale one
// included, so it asks whether the row's check is still out rather than
// whether one answered.
func (m Model) landPending() (Model, tea.Cmd) {
	if !m.ask.active || m.ask.pendingWait != waitsForRowCheck || m.dirCheckPending() {
		return m, nil
	}
	s := *m.ask.pending
	m.ask.pending, m.ask.pendingWait = nil, 0
	return m.landAsked(s)
}

// --- creating (suggest spec §9.6) -------------------------------------------

// guardCreate is what a create does to a suggestion before it goes ahead,
// and whether it is refused here. It holds for ⌃S, ↵ and the button alike,
// since all three are form.SubmitMsg.
func (m Model) guardCreate() (Model, tea.Cmd, bool) {
	if m.ask.active && isBlankTitle(m.title.Value()) {
		// The state the popup opens in: the answer brings the title. Refused
		// before any check it would be held for, and the ask goes on.
		m.title.SetVerdict(m.title.Value(), noTitleWhileAskedLine, form.VerdictRefusal)
		return m, nil, true
	}
	// Dropped the moment the key is pressed, whether the create then goes
	// ahead, is held or is refused: a held create must never pick up an
	// answer that arrived after the key.
	if m.ask.active {
		m.endAsk(config.AskDropped)
		m.clearLine()
	}
	landedAt := m.ask.landedAt
	m.ask.landedAt = time.Time{}
	if !landedAt.IsZero() && m.deps.Clock.now().Sub(landedAt) < justSuggestedGuard {
		m.setLine(lineUntilNextKey, justSuggestedLine)
		return m, nil, true
	}
	return m, nil, false
}

// --- what else ends an ask (suggest spec §9.2, §9.8) ------------------------

// lineBefore is what noteLineAfter compares the form with: the focus, the
// prompt and, while the landed line is up and the message is the user's,
// how every row reads.
type lineBefore struct {
	focus  string
	prompt string
	rows   string
}

// noteLineBefore takes lineBefore before msg reaches the form.
func (m Model) noteLineBefore(msg tea.Msg) lineBefore {
	before := lineBefore{focus: m.form.FocusedID(), prompt: m.prompt.Value()}
	if m.ask.line == lineLanded && isUserInput(msg) {
		before.rows = m.rowsReading()
	}
	return before
}

// noteLineAfter ends a line that lasts until the next key, and the landed
// line once the focus has moved or the user changed a row (suggest spec
// §9.5). The prompt is compared by value as well as by its row, since a
// prompt longer than its row can change where the row does not show it: an
// edited prompt is one ⌃G asks about rather than undoes, which the line would
// misstate. A row that changes by itself, as the account row does when the
// picker answers, comes in a message of its own and does not count.
func (m *Model) noteLineAfter(isKey bool, before lineBefore) {
	switch m.ask.line {
	case lineUntilNextKey:
		if isKey {
			m.clearLine()
		}
	case lineLanded:
		rowChanged := before.rows != "" && m.rowsReading() != before.rows
		if m.form.FocusedID() != before.focus || m.prompt.Value() != before.prompt || rowChanged {
			m.clearLine()
		}
	}
}

// isUserInput reports whether msg is the user's: a key, a paste, or a click
// or wheel of the mouse. Motion changes no row.
func isUserInput(msg tea.Msg) bool {
	switch msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg, tea.MouseClickMsg, tea.MouseReleaseMsg, tea.MouseWheelMsg:
		return true
	}
	return false
}

// rowsReading is how every row reads, in one string.
func (m Model) rowsReading() string {
	var rows strings.Builder
	for _, id := range m.form.SectionIDs() {
		rows.WriteString(m.form.RowText(id))
		rows.WriteByte('\n')
	}
	return rows.String()
}

// dropAskForIssue drops the ask when a chosen issue replaced the prompt, which
// read promptBefore until then: the answer would be about another text
// (suggest spec §9.2). An issue that leaves a prompt the user typed alone
// leaves the ask alone too.
//
// It also ends the landed line: choosing an issue changes a row, and a
// prompt it replaced is one ⌃G asks about rather than undoes (suggest spec
// §9.5).
func (m *Model) dropAskForIssue(promptBefore string) {
	if m.ask.line == lineLanded {
		m.clearLine()
	}
	if m.ask.active && m.prompt.Value() != promptBefore {
		m.endAsk(config.AskDropped)
		m.clearLine()
	}
}
