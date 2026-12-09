package app

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/ZviBaratz/herdr-draft/internal/config"
	"github.com/ZviBaratz/herdr-draft/internal/form"
	"github.com/ZviBaratz/herdr-draft/internal/suggest"
)

// These pin #421's suggestion log (suggest spec §11's #421 note): an entry
// for every ask, written at its start and at its end, which a create from its
// answer finishes.

// keyToRows is how long the clock says an answer took to land, in the tests
// that pin the time.
const keyToRows = 2210 * time.Millisecond

// loggedAsks is the suggestion log in m's state directory.
func loggedAsks(m Model) []config.LoggedAsk {
	return config.LoadSuggestionLog(m.stateDir)
}

// onlyEntry fails the test unless the log holds exactly one entry.
func onlyEntry(t *testing.T, asks []config.LoggedAsk) config.LoggedAsk {
	t.Helper()
	if len(asks) != 1 {
		t.Fatalf("the log holds %d entries, want 1: %+v", len(asks), asks)
	}
	return asks[0]
}

// awaitLogged waits for a write running in the background to leave the log
// holding isWritten.
func awaitLogged(t *testing.T, m Model, isWritten func([]config.LoggedAsk) bool) []config.LoggedAsk {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if asks := loggedAsks(m); isWritten(asks) {
			return asks
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("the log never got there: %+v", loggedAsks(m))
	return nil
}

// created creates with the form as it stands, as a successful submit does.
func created(t *testing.T, m Model) {
	t.Helper()
	m.submitInput = m.buildPlanInput()
	m.persistStateCmd()()
}

// valueOf is what p points at, or "<none>".
func valueOf(p *string) string {
	if p == nil {
		return "<none>"
	}
	return *p
}

func TestLog_ALandedAskRecordsItsTimeAnswerAndWhatItApplied(t *testing.T) {
	withReason := planWeb
	withReason.Reason = "the export button is in the web app"
	m := suggestingForm(t, &fakeSuggest{answers: []suggest.Answer{withReason}})
	now := testClockNow
	m.deps.Clock.Now = func() time.Time { return now }
	m, askCmd := askNow(t, m)
	answer := answerOf(t, askCmd)
	now = now.Add(keyToRows)
	m = update(t, m, answer)

	entry := onlyEntry(t, loggedAsks(m))
	if entry.Outcome != config.AskLanded || entry.ElapsedMS == nil || *entry.ElapsedMS != keyToRows.Milliseconds() {
		t.Fatalf("outcome %q, elapsed %v: want landed after %v", entry.Outcome, entry.ElapsedMS, keyToRows)
	}
	if !entry.At.Equal(testClockNow) || entry.PromptStart != "the export button" || entry.Popup == "" {
		t.Errorf("at %v, prompt %q, popup %q: want the ask's own", entry.At, entry.PromptStart, entry.Popup)
	}
	if entry.Answered == nil || *entry.Answered != (config.LoggedAnswer{Project: webRepo, Title: "Export button", PlanFirst: true, Reason: withReason.Reason}) {
		t.Errorf("answered = %+v, want the answer as written", entry.Answered)
	}
	if valueOf(entry.Applied.Project) != webRepo || valueOf(entry.Applied.Title) != "Export button" || valueOf(entry.Applied.PermissionMode) != "plan" {
		t.Errorf("applied project %q, title %q, mode %q: want what landed",
			valueOf(entry.Applied.Project), valueOf(entry.Applied.Title), valueOf(entry.Applied.PermissionMode))
	}
	if entry.Created.Project != nil || entry.ProjectVerdict != "" || entry.IsSuperseded {
		t.Errorf("an entry with no create holds %+v, verdict %q, superseded %v", entry.Created, entry.ProjectVerdict, entry.IsSuperseded)
	}
}

// The entry is written when the ask starts, so that an ask the popup closes
// on is on record, and esc writes nothing after it.
func TestLog_AnAskIsOnRecordFromItsStartAndEscLeavesItThere(t *testing.T) {
	fake := holdingSuggest(planWeb)
	m := suggestingForm(t, fake)
	m, askCmd := askNow(t, m)
	answered := answerInBackground(t, askCmd)
	entry := onlyEntry(t, awaitLogged(t, m, func(asks []config.LoggedAsk) bool { return len(asks) == 1 }))
	if entry.Outcome != config.AskAsking || entry.ElapsedMS != nil {
		t.Fatalf("outcome %q, elapsed %v: want asking, with no time yet", entry.Outcome, entry.ElapsedMS)
	}

	next, cmd := m.Update(form.CancelMsg{})
	if _, quits := cmd().(tea.QuitMsg); !quits {
		t.Fatal("esc's only command is no longer the quit")
	}
	m = next.(Model)
	m.deps.Lifetime.Shutdown(time.Second)
	fake.awaitCallEnded(t)
	awaitAnswer(t, answered)
	if entry := onlyEntry(t, loggedAsks(m)); entry.Outcome != config.AskAsking {
		t.Errorf("after esc the entry reads %q, want it left as the start wrote it", entry.Outcome)
	}
}

func TestLog_EachWayOutIsRecorded(t *testing.T) {
	tests := []struct {
		name  string
		leave func(t *testing.T, m Model) (tea.Model, tea.Cmd)
		want  config.AskOutcome
	}{
		{"⌃G stops it", func(t *testing.T, m Model) (tea.Model, tea.Cmd) {
			return m.Update(form.SuggestKeyMsg{})
		}, config.AskStopped},
		{"⌃R ⌃R drops it", func(t *testing.T, m Model) (tea.Model, tea.Cmd) {
			return m.Update(form.ClearRequestedMsg{})
		}, config.AskDropped},
		{"a create drops it", func(t *testing.T, m Model) (tea.Model, tea.Cmd) {
			m.form.FocusByID("title")
			m = typeInto(t, m, "my title")
			return m.Update(form.SubmitMsg{})
		}, config.AskDropped},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := holdingSuggest(planWeb)
			m := suggestingForm(t, fake)
			m, askCmd := askNow(t, m)
			answered := answerInBackground(t, askCmd)
			awaitLogged(t, m, func(asks []config.LoggedAsk) bool { return len(asks) == 1 })

			next, cmd := tt.leave(t, m)
			fake.awaitCallEnded(t)
			awaitAnswer(t, answered)
			// Only the write: the rest is the create's or the rebuild's.
			runLogWrite(t, cmd)
			entry := onlyEntry(t, loggedAsks(next.(Model)))
			if entry.Outcome != tt.want || entry.ElapsedMS == nil {
				t.Errorf("outcome %q, elapsed %v: want %q, with its time", entry.Outcome, entry.ElapsedMS, tt.want)
			}
		})
	}
}

// runLogWrite runs the log's write in cmd, which Update puts last, and none
// of the rest. A ⌃R ⌃R hands it out from the rebuilt form's own Update,
// whose commands come last in its batch, so the last is followed down.
func runLogWrite(t *testing.T, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		t.Fatal("no command, so no write")
	}
	for {
		batch, ok := cmd().(tea.BatchMsg)
		if !ok {
			return
		}
		cmd = batch[len(batch)-1]
	}
}

func TestLog_AFailedAskKeepsItsReasonOnOneLine(t *testing.T) {
	m := suggestingForm(t, &fakeSuggest{err: errors.New("the model\n  is out")})
	m, askCmd := askNow(t, m)
	m = update(t, m, answerOf(t, askCmd))

	entry := onlyEntry(t, loggedAsks(m))
	if entry.Outcome != config.AskFailed || entry.Error != "the model is out" || entry.Answered != nil {
		t.Errorf("outcome %q, error %q, answered %+v: want failed, with the reason and no answer", entry.Outcome, entry.Error, entry.Answered)
	}
}

// An answer the check refused is still what the model said, and the one
// thing the record of corrections cannot show.
func TestLog_ARefusedAnswerIsKept(t *testing.T) {
	m := suggestingForm(t, &fakeSuggest{answers: []suggest.Answer{{Project: "/elsewhere", Title: "x"}}})
	m, askCmd := askNow(t, m)
	m = update(t, m, answerOf(t, askCmd))

	entry := onlyEntry(t, loggedAsks(m))
	if entry.Outcome != config.AskFailed || entry.Answered == nil || entry.Answered.Project != "/elsewhere" {
		t.Errorf("outcome %q, answered %+v: want failed, with the unlisted project it named", entry.Outcome, entry.Answered)
	}
	if !strings.Contains(entry.Error, suggest.ErrUnlistedProject.Error()) {
		t.Errorf("error = %q, want the check's reason", entry.Error)
	}
}

// A refusal by the settings happens before the ask counts as out, and is a
// failed ask all the same.
func TestLog_ARefusalByTheSettingsIsAFailedAsk(t *testing.T) {
	m := suggestingForm(t, &fakeSuggest{answers: []suggest.Answer{planWeb}})
	m.cfg.Suggest.Command = []string{"./relative-suggester"}
	m = update(t, m, form.SuggestKeyMsg{})

	entry := onlyEntry(t, loggedAsks(m))
	if entry.Outcome != config.AskFailed || entry.Error == "" || entry.ElapsedMS == nil {
		t.Errorf("outcome %q, error %q, elapsed %v: want a failure with its reason and time", entry.Outcome, entry.Error, entry.ElapsedMS)
	}
}

func TestLog_ACreateAsSuggestedFinishesTheEntry(t *testing.T) {
	m := suggestingForm(t, &fakeSuggest{answers: []suggest.Answer{planWeb}})
	m, askCmd := askNow(t, m)
	m = update(t, m, answerOf(t, askCmd))
	created(t, m)

	entry := onlyEntry(t, loggedAsks(m))
	if entry.ProjectVerdict != config.ProjectSuggested {
		t.Errorf("verdict = %q, want suggested", entry.ProjectVerdict)
	}
	if valueOf(entry.Created.Project) != webRepo || valueOf(entry.Created.Title) != "Export button" || valueOf(entry.Created.PermissionMode) != "plan" {
		t.Errorf("created project %q, title %q, mode %q: want the form as created",
			valueOf(entry.Created.Project), valueOf(entry.Created.Title), valueOf(entry.Created.PermissionMode))
	}
	if entry.Created.Worktree == nil {
		t.Error("created has no worktree toggle")
	}
	if len(config.LoadCorrections(m.stateDir)) != 0 {
		t.Error("a create as suggested was recorded as a correction")
	}
}

// Only the last answer is what a create was made from. The one before it is
// on record, superseded.
func TestLog_ACreateFinishesOnlyTheLastAnswer(t *testing.T) {
	second := suggest.Answer{Project: apiRepo, Title: "Second"}
	m := suggestingForm(t, &fakeSuggest{answers: []suggest.Answer{planWeb, second}})
	m, askCmd := askNow(t, m)
	m = update(t, m, answerOf(t, askCmd))
	m.form.FocusByID("prompt")
	m = typeInto(t, m, " again") // So that ⌃G asks, rather than undoes.
	m, askCmd = askNow(t, m)
	m = update(t, m, answerOf(t, askCmd))
	created(t, m)

	asks := loggedAsks(m)
	if len(asks) != 2 {
		t.Fatalf("the log holds %d entries, want 2: %+v", len(asks), asks)
	}
	if !asks[0].IsSuperseded || asks[0].Created.Project != nil || asks[0].ProjectVerdict != "" {
		t.Errorf("the first answer: superseded %v, created %q, verdict %q: want superseded alone",
			asks[0].IsSuperseded, valueOf(asks[0].Created.Project), asks[0].ProjectVerdict)
	}
	if asks[1].IsSuperseded || valueOf(asks[1].Created.Title) != "Second" || asks[1].ProjectVerdict != config.ProjectSuggested {
		t.Errorf("the last answer: superseded %v, created title %q, verdict %q: want it finished by the create",
			asks[1].IsSuperseded, valueOf(asks[1].Created.Title), asks[1].ProjectVerdict)
	}
	if asks[0].Popup != asks[1].Popup {
		t.Error("two asks of one popup carry two popups")
	}
}

func TestLog_TheProjectVerdict(t *testing.T) {
	tests := []struct {
		name   string
		answer suggest.Answer
		// before runs ahead of the ask, and after between the landing and
		// the create.
		before, after func(t *testing.T, m Model) Model
		want          config.ProjectVerdict
	}{
		{"created where it named", planWeb, nil, nil, config.ProjectSuggested},
		{"named the project already on the row", suggest.Answer{Project: apiRepo, Title: "x"}, nil, nil, config.ProjectSuggested},
		{"named none", suggest.Answer{Title: "x"}, nil, nil, config.ProjectBlank},
		{"undone, so created elsewhere", planWeb, nil, func(t *testing.T, m Model) Model {
			next, cmd := askNow(t, m) // The prompt is the one asked about: ⌃G undoes.
			m = answerAll(t, next, cmd)
			if m.dir.Value() != apiRepo {
				t.Fatalf("the undo left the project on %q", m.dir.Value())
			}
			return m
		}, config.ProjectElsewhere},
		{"the project was chosen by hand", planWeb, func(t *testing.T, m Model) Model {
			checks := chooseProject(t, &m, webRepo)
			return answerAll(t, m, checks...)
		}, nil, config.ProjectByHand},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := suggestingForm(t, &fakeSuggest{answers: []suggest.Answer{tt.answer}})
			if tt.before != nil {
				m = tt.before(t, m)
			}
			m, askCmd := askNow(t, m)
			m = update(t, m, answerOf(t, askCmd))
			if tt.after != nil {
				m = tt.after(t, m)
			}
			created(t, m)
			if entry := onlyEntry(t, loggedAsks(m)); entry.ProjectVerdict != tt.want {
				t.Errorf("verdict = %q, want %q (created in %q)", entry.ProjectVerdict, tt.want, valueOf(entry.Created.Project))
			}
		})
	}
}

// ⌃R ⌃R takes the answer off the form, so a create after it was not made
// from it.
func TestLog_AClearSupersedesTheAnswerOnTheForm(t *testing.T) {
	m := suggestingForm(t, &fakeSuggest{answers: []suggest.Answer{planWeb}})
	m, askCmd := askNow(t, m)
	m = update(t, m, answerOf(t, askCmd))
	next, cmd := m.Update(form.ClearRequestedMsg{})
	m = next.(Model)
	runLogWrite(t, cmd)
	if entry := onlyEntry(t, loggedAsks(m)); !entry.IsSuperseded {
		t.Fatal("⌃R ⌃R left the answer on record as the one on the form")
	}

	m.form.FocusByID("title")
	m = typeInto(t, m, "my title")
	created(t, m)
	if entry := onlyEntry(t, loggedAsks(m)); entry.Created.Project != nil || entry.ProjectVerdict != "" {
		t.Errorf("a create after ⌃R ⌃R finished the cleared answer's entry: %+v, verdict %q", entry.Created, entry.ProjectVerdict)
	}
}

// The entries are never written through: a write handed out earlier keeps
// what it was given while the form goes on changing them.
func TestLog_AWriteHandedOutKeepsItsOwnEntries(t *testing.T) {
	var log suggestionLog
	log.open(testClockNow, "first")
	write := log.write(t.TempDir())
	handedOut := log.asks
	log.close(testClockNow.Add(time.Second), config.AskStopped, nil)
	if write == nil || handedOut[0].Outcome != config.AskAsking || log.asks[0].Outcome != config.AskStopped {
		t.Errorf("the handed-out entry reads %q after the form's reads %q", handedOut[0].Outcome, log.asks[0].Outcome)
	}
	if again := log.write(""); again != nil {
		t.Error("a log with no state directory handed out a write")
	}
	if log.revision == log.handedOut {
		t.Error("an unwritten change counts as written")
	}
}

// --- review 1 of #421 -------------------------------------------------------

// An ask that `on_tab` replaces is recorded as replaced, with its time.
func TestLog_AnAskOnTabReplacedIsRecorded(t *testing.T) {
	fake := holdingSuggest(planWeb, planWeb)
	setup := testSetup{Suggest: fake}
	setup.Config.Suggest.Configured = true
	setup.Config.Suggest.OnTab = true
	m := apiFormWith(t, setup)
	m.form.FocusByID("prompt")
	m = typeInto(t, m, "first prompt")
	next, cmd := m.Update(key(tea.KeyTab, 0))
	m = next.(Model)
	answered := answerInBackground(t, cmd)
	m.form.FocusByID("prompt")
	m = typeInto(t, m, " edited")
	next, cmd = m.Update(key(tea.KeyTab, 0))
	m = next.(Model)
	fake.awaitCallEnded(t)
	awaitAnswer(t, answered)
	runLogWrite(t, cmd)

	asks := loggedAsks(m)
	if len(asks) != 2 || asks[0].Outcome != config.AskReplaced || asks[0].ElapsedMS == nil || asks[1].Outcome != config.AskAsking {
		t.Errorf("entries = %+v, want the first replaced with its time, and the second asking", asks)
	}
	close(fake.hold)
}

// An issue that replaced the prompt drops the ask about the old one.
func TestLog_AnIssueThatReplacesThePromptDropsTheAsk(t *testing.T) {
	setup := testSetup{Suggest: &fakeSuggest{answers: []suggest.Answer{planWeb}}}
	setup.Config.Suggest.Configured = true
	m := apiFormWith(t, setup)
	issues := frameIssues()
	m = update(t, m, form.IssueChosenMsg{Issue: &issues[0]})
	m, _ = askNow(t, m)
	m = update(t, m, form.IssueChosenMsg{Issue: &issues[1]})

	if entry := onlyEntry(t, loggedAsks(m)); entry.Outcome != config.AskDropped || entry.ElapsedMS == nil {
		t.Errorf("outcome %q, elapsed %v: want dropped, with its time", entry.Outcome, entry.ElapsedMS)
	}
}

// An answer that waited for the row's own check is timed to its landing, not
// to its arrival. The project was chosen during the wait, so no answer could
// move it.
func TestLog_AnAnswerThatWaitedIsTimedToItsLanding(t *testing.T) {
	stay := suggest.Answer{Title: "Export button", PlanFirst: true}
	m := suggestingForm(t, &fakeSuggest{answers: []suggest.Answer{stay}})
	now := testClockNow
	m.deps.Clock.Now = func() time.Time { return now }
	m, askCmd := askNow(t, m)
	checks := chooseProject(t, &m, webRepo)
	now = now.Add(time.Second)
	next, landing := m.Update(answerOf(t, askCmd))
	m = next.(Model)
	if m.ask.pendingWait != waitsForRowCheck {
		t.Fatal("setup: the answer did not wait for the row's check")
	}
	now = now.Add(1500 * time.Millisecond)
	m = answerAll(t, m, append(checks, landing)...)

	entry := onlyEntry(t, loggedAsks(m))
	if entry.Outcome != config.AskLanded || entry.ElapsedMS == nil || *entry.ElapsedMS != 2500 {
		t.Errorf("outcome %q, elapsed %v: want landed after 2500 ms", entry.Outcome, entry.ElapsedMS)
	}
	created(t, m)
	if entry := onlyEntry(t, loggedAsks(m)); entry.ProjectVerdict != config.ProjectByHand {
		t.Errorf("verdict = %q, want by_hand", entry.ProjectVerdict)
	}
}

// An answer that waited, and whose wait ran out, is a failure that keeps the
// answer, written after the tick that ended it.
func TestLog_AnAnswerWhoseWaitRanOutKeepsTheAnswer(t *testing.T) {
	m := suggestingForm(t, &fakeSuggest{answers: []suggest.Answer{{Title: "Export button"}}})
	now := testClockNow
	m.deps.Clock.Now = func() time.Time { return now }
	m, askCmd := askNow(t, m)
	chooseProject(t, &m, webRepo)
	m = update(t, m, answerOf(t, askCmd))
	now = now.Add(suggest.Limit)
	next, cmd := m.Update(askTickMsg{version: m.ask.version})
	m = next.(Model)
	runLogWrite(t, cmd)

	entry := onlyEntry(t, loggedAsks(m))
	if entry.Outcome != config.AskFailed || entry.Answered == nil || entry.ElapsedMS == nil || *entry.ElapsedMS != suggest.Limit.Milliseconds() {
		t.Errorf("outcome %q, answered %+v, elapsed %v: want failed at the limit, with the answer", entry.Outcome, entry.Answered, entry.ElapsedMS)
	}
}

// An answer that changed nothing is recorded as unchanged and applies
// nothing. It is still the newer word on the prompt, and a later answer
// supersedes it.
func TestLog_AnUnchangedAnswerIsRecordedAndSuperseded(t *testing.T) {
	m := suggestingForm(t, &fakeSuggest{answers: []suggest.Answer{{Project: apiRepo, Title: "x"}, planWeb}})
	m.form.FocusByID("title")
	m = typeInto(t, m, "mine")
	m.form.FocusByID("prompt")
	m, askCmd := askNow(t, m)
	m = update(t, m, answerOf(t, askCmd))
	entry := onlyEntry(t, loggedAsks(m))
	if entry.Outcome != config.AskUnchanged || entry.Applied.Project != nil || entry.Applied.Title != nil {
		t.Fatalf("outcome %q, applied %+v: want unchanged, applying nothing", entry.Outcome, entry.Applied)
	}

	m = typeInto(t, m, " again")
	m, askCmd = askNow(t, m)
	m = update(t, m, answerOf(t, askCmd))
	if asks := loggedAsks(m); len(asks) != 2 || !asks[0].IsSuperseded || asks[1].Outcome != config.AskLanded {
		t.Errorf("entries = %+v, want the unchanged one superseded by the landing", asks)
	}
}

// A project chosen by hand is not the answer's to name, so an answer that
// named none for it is by_hand rather than blank.
func TestLog_ABlankAnswerForAProjectChosenByHandIsByHand(t *testing.T) {
	m := suggestingForm(t, &fakeSuggest{answers: []suggest.Answer{{Title: "x"}}})
	checks := chooseProject(t, &m, webRepo)
	m = answerAll(t, m, checks...)
	m.form.FocusByID("prompt")
	m, askCmd := askNow(t, m)
	m = update(t, m, answerOf(t, askCmd))
	created(t, m)

	if entry := onlyEntry(t, loggedAsks(m)); entry.ProjectVerdict != config.ProjectByHand {
		t.Errorf("verdict = %q, want by_hand", entry.ProjectVerdict)
	}
}

// The create's write is the popup's last word: a write the Model hands out
// later, landing first, does not keep it from finishing the entry.
func TestLog_TheCreatesWriteIsFinal(t *testing.T) {
	m := suggestingForm(t, &fakeSuggest{answers: []suggest.Answer{planWeb}})
	m, askCmd := askNow(t, m)
	m = update(t, m, answerOf(t, askCmd))
	finish := m.suggestionLog.createdWrite(m.stateDir, m.buildPlanInput(), m.rowProject())
	m.suggestionLog.open(testClockNow, "a later ask")
	later := m.suggestionLog.write(m.stateDir)
	later()
	finish()

	if asks := loggedAsks(m); len(asks) != 1 || asks[0].ProjectVerdict != config.ProjectSuggested {
		t.Errorf("entries = %+v, want the create's write kept", asks)
	}
}
