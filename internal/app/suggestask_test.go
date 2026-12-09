package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/ZviBaratz/herdr-draft/internal/config"
	"github.com/ZviBaratz/herdr-draft/internal/form"
	"github.com/ZviBaratz/herdr-draft/internal/herdrc"
	"github.com/ZviBaratz/herdr-draft/internal/suggest"
)

// These pin #418's first half: ⌃G asks, the form waits, and the answer lands
// or is dropped (suggest spec §9.1, §9.2, §9.3, §9.5 to §9.8).

// fakeSuggest is internal/suggest with no disk and no model: the listed
// projects, and one answer per ask, the last repeated.
type fakeSuggest struct {
	listed  []suggest.Project
	answers []suggest.Answer
	// projectMap is what LoadMap reads: none, unless a test gives one.
	projectMap suggest.Map
	err        error
	// hold makes an ask wait until it is closed or the ask's context ends.
	hold chan struct{}
	// stallList makes ListProjects wait for good, as a stalled mount would.
	stallList bool

	mu        sync.Mutex
	questions []suggest.Question
	// configDirs is the account directory each suggester was made with.
	configDirs []string
	// ended is told each ask its context ended, as it happens: the answer
	// can reach the form first, since only the answer is waited for.
	ended chan error
}

func (f *fakeSuggest) LoadMap(string) (suggest.Map, error) { return f.projectMap, nil }

func (f *fakeSuggest) ListProjects(context.Context, suggest.Sources, suggest.WorktreeResolver) ([]suggest.Project, error) {
	if f.stallList {
		select {} // Holds the goroutine for good; only the answer is bounded.
	}
	return f.listed, nil
}

func (f *fakeSuggest) ResolvePlace(_ context.Context, path string, _ suggest.WorktreeResolver) suggest.Place {
	return suggest.Place{Path: path}
}

func (f *fakeSuggest) CanonicalProject(answer suggest.Answer) string { return answer.Project }

func (f *fakeSuggest) New(_ config.Config, _, accountConfigDir string) (suggest.Suggester, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.configDirs = append(f.configDirs, accountConfigDir)
	return f, nil
}

func (f *fakeSuggest) Suggest(ctx context.Context, question suggest.Question) (suggest.Answer, error) {
	f.mu.Lock()
	f.questions = append(f.questions, question)
	asked := len(f.questions)
	f.mu.Unlock()
	if f.hold != nil {
		select {
		case <-f.hold:
		case <-ctx.Done():
			f.ended <- ctx.Err()
			return suggest.Answer{}, ctx.Err()
		}
	}
	if f.err != nil {
		return suggest.Answer{}, f.err
	}
	return f.answers[min(asked, len(f.answers))-1], nil
}

// holdingSuggest is a fake whose asks wait until their context ends.
func holdingSuggest(answers ...suggest.Answer) *fakeSuggest {
	return &fakeSuggest{answers: answers, hold: make(chan struct{}), ended: make(chan error, 4)}
}

// awaitCallEnded fails the test unless an ask's context ends.
func (f *fakeSuggest) awaitCallEnded(t *testing.T) {
	t.Helper()
	select {
	case <-f.ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the model call was not ended")
	}
}

// planWeb is an answer that moves to webRepo and asks to plan first.
var planWeb = suggest.Answer{Project: webRepo, Title: "Export button", PlanFirst: true}

// suggestingForm is apiForm with a `[suggest]` table and fake behind it,
// a prompt typed and the focus back on the prompt.
func suggestingForm(t *testing.T, fake *fakeSuggest) Model {
	t.Helper()
	if fake.listed == nil {
		fake.listed = []suggest.Project{{Path: apiRepo}, {Path: webRepo}}
	}
	setup := testSetup{Suggest: fake}
	setup.Config.Suggest.Configured = true
	m := apiFormWith(t, setup)
	m.form.FocusByID("prompt")
	return typeInto(t, m, "the export button")
}

// askNow presses ⌃G, and returns the ask's commands.
func askNow(t *testing.T, m Model) (Model, tea.Cmd) {
	t.Helper()
	next, cmd := m.Update(form.SuggestKeyMsg{})
	return next.(Model), cmd
}

// answerOf runs an ask's commands and returns its answer, leaving its counter.
func answerOf(t *testing.T, cmd tea.Cmd) askAnsweredMsg {
	t.Helper()
	queue := []tea.Cmd{cmd}
	for len(queue) > 0 {
		next := queue[0]
		queue = queue[1:]
		if next == nil {
			continue
		}
		switch msg := next().(type) {
		case tea.BatchMsg:
			queue = append(queue, msg...)
		case askAnsweredMsg:
			return msg
		}
	}
	t.Fatal("the commands held no answer")
	return askAnsweredMsg{}
}

// answerInBackground runs an ask's commands on their own goroutine, as
// bubbletea does, so the test can press keys while the model thinks.
func answerInBackground(t *testing.T, cmd tea.Cmd) <-chan askAnsweredMsg {
	t.Helper()
	answered := make(chan askAnsweredMsg, 1)
	go func() { answered <- answerOf(t, cmd) }()
	return answered
}

// update delivers msg and runs what it schedules, as answerAll does.
func update(t *testing.T, m Model, msg tea.Msg) Model {
	t.Helper()
	next, cmd := m.Update(msg)
	return answerAll(t, next.(Model), cmd)
}

// awaitAnswer waits for an answer running in the background.
func awaitAnswer(t *testing.T, answered <-chan askAnsweredMsg) askAnsweredMsg {
	t.Helper()
	select {
	case msg := <-answered:
		return msg
	case <-time.After(5 * time.Second):
		t.Fatal("the ask never answered")
		return askAnsweredMsg{}
	}
}

// mode is the permission mode on the options row.
func mode(m Model) string {
	return m.options.ValuesOf(m.agent.Value())[permissionModeOption]
}

// --- creating (suggest spec §9.6) -------------------------------------------

// heldOnAnotherProject is a suggesting form with a title typed and the
// project moved by hand, its check still out, so that a create holds.
func heldOnAnotherProject(t *testing.T, fake *fakeSuggest) (Model, []tea.Cmd) {
	t.Helper()
	m := suggestingForm(t, fake)
	m.form.FocusByID("title")
	m = typeInto(t, m, "my title")
	checks := chooseProject(t, &m, webRepo)
	if !m.dirCheckPending() {
		t.Fatal("setup: the project's check is not out")
	}
	return m, checks
}

func TestCreate_HeldThenSuggestNeverLands(t *testing.T) {
	fake := &fakeSuggest{answers: []suggest.Answer{planWeb}}
	m, checks := heldOnAnotherProject(t, fake)
	next, _ := m.Update(form.SubmitMsg{})
	m = next.(Model)
	if !m.submitHeld {
		t.Fatal("setup: the create is not held")
	}

	m, cmd := askNow(t, m)
	if cmd != nil || m.ask.active {
		t.Fatal("⌃G during a held create asked")
	}
	if got := m.form.FooterStatus(); got != waitingToCreateLine {
		t.Errorf("the footer says %q, want %q", got, waitingToCreateLine)
	}

	m = answerAll(t, m, checks...)
	if !m.submitting {
		t.Fatal("the held create did not go ahead once its check answered")
	}
	if m.submitInput.Title != "my title" || m.landing.active || mode(m) == "plan" {
		t.Errorf("the create took a suggested value: title %q, landing %v, mode %q", m.submitInput.Title, m.landing.active, mode(m))
	}
	if len(fake.questions) != 0 {
		t.Errorf("the model was asked %d times", len(fake.questions))
	}
}

func TestCreate_SuggestThenHeldNeverPicksUpTheAnswer(t *testing.T) {
	fake := holdingSuggest(planWeb)
	m, checks := heldOnAnotherProject(t, fake)
	m, askCmd := askNow(t, m)
	answered := answerInBackground(t, askCmd)

	next, _ := m.Update(form.SubmitMsg{})
	m = next.(Model)
	if !m.submitHeld {
		t.Fatal("setup: the create is not held")
	}
	if m.ask.active {
		t.Error("a create did not drop the ask")
	}
	late := awaitAnswer(t, answered)
	fake.awaitCallEnded(t)

	// Even an answer that got through before the kill lands nowhere.
	late.err = nil
	late.answer = planWeb
	m = update(t, m, late)
	m = answerAll(t, m, checks...)
	if !m.submitting {
		t.Fatal("the held create did not go ahead once its check answered")
	}
	if m.submitInput.Title != "my title" || m.landing.active || mode(m) == "plan" {
		t.Errorf("the create took a suggested value: title %q, landing %v, mode %q", m.submitInput.Title, m.landing.active, mode(m))
	}
}

func TestCreate_WithNoTitleIsRefusedAndTheSuggestionGoesOn(t *testing.T) {
	fake := &fakeSuggest{answers: []suggest.Answer{planWeb}}
	m := suggestingForm(t, fake)
	m, askCmd := askNow(t, m)

	next, _ := m.Update(form.SubmitMsg{})
	m = next.(Model)
	if m.submitHeld || m.submitting || !m.ask.active {
		t.Fatalf("with no title: held %v, submitting %v, still asking %v; want refused and asking", m.submitHeld, m.submitting, m.ask.active)
	}

	m = update(t, m, answerOf(t, askCmd))
	if !m.landing.active || m.title.Value() != "Export button" || m.dir.Value() != webRepo {
		t.Errorf("the suggestion did not land: title %q, project %q", m.title.Value(), m.dir.Value())
	}
}

func TestCreate_RightAfterALandingIsRefusedOnce(t *testing.T) {
	fake := &fakeSuggest{answers: []suggest.Answer{planWeb}}
	m := suggestingForm(t, fake)
	now := testClockNow
	m.deps.Clock.Now = func() time.Time { return now }
	m, askCmd := askNow(t, m)
	m = update(t, m, answerOf(t, askCmd))
	if !m.landing.active {
		t.Fatal("setup: nothing landed")
	}

	now = now.Add(justSuggestedGuard - time.Millisecond)
	m = update(t, m, form.SubmitMsg{})
	if m.submitting || m.submitHeld {
		t.Fatal("a create within half a second of a landing went ahead")
	}
	if got := m.form.FooterStatus(); got != justSuggestedLine {
		t.Errorf("the footer says %q, want %q", got, justSuggestedLine)
	}
	m = update(t, m, form.SubmitMsg{})
	if !m.submitting {
		t.Fatal("the second create was refused too")
	}
	if m.submitInput.Title != "Export button" {
		t.Errorf("the create used title %q, want what was on screen", m.submitInput.Title)
	}
}

func TestCreate_HalfASecondAfterALandingGoesAhead(t *testing.T) {
	fake := &fakeSuggest{answers: []suggest.Answer{planWeb}}
	m := suggestingForm(t, fake)
	now := testClockNow
	m.deps.Clock.Now = func() time.Time { return now }
	m, askCmd := askNow(t, m)
	m = update(t, m, answerOf(t, askCmd))

	now = now.Add(justSuggestedGuard)
	m = update(t, m, form.SubmitMsg{})
	if !m.submitting {
		t.Fatal("a create half a second after a landing was refused")
	}
}

// --- the ways out (suggest spec §9.2, §9.8) ---------------------------------

func TestAsk_EachWayOutEndsTheCall(t *testing.T) {
	tests := []struct {
		name  string
		leave func(t *testing.T, m Model) Model
	}{
		{"⌃G stops it", func(t *testing.T, m Model) Model {
			next, _ := askNow(t, m)
			return next
		}},
		{"⌃R ⌃R clears it", func(t *testing.T, m Model) Model {
			next, _ := m.Update(form.ClearRequestedMsg{})
			return next.(Model)
		}},
		{"a create drops it", func(t *testing.T, m Model) Model {
			m.form.FocusByID("title")
			m = typeInto(t, m, "my title")
			next, _ := m.Update(form.SubmitMsg{})
			return next.(Model)
		}},
		{"esc quits", func(t *testing.T, m Model) Model {
			next, cmd := m.Update(form.CancelMsg{})
			if _, quits := cmd().(tea.QuitMsg); !quits {
				t.Fatal("esc did not quit")
			}
			// What runProgram does once the program has returned.
			m.deps.Lifetime.Shutdown(time.Second)
			return next.(Model)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := holdingSuggest(planWeb)
			m := suggestingForm(t, fake)
			m.deps.Lifetime = NewLifetime()
			m, askCmd := askNow(t, m)
			answered := answerInBackground(t, askCmd)

			m = tt.leave(t, m)
			late := awaitAnswer(t, answered)
			fake.awaitCallEnded(t)
			late.err, late.answer = nil, planWeb
			m = update(t, m, late)
			if m.landing.active || mode(m) == "plan" {
				t.Error("an ended ask landed")
			}
		})
	}
}

// --- without the table (suggest spec §4) ------------------------------------

func TestAsk_WithoutTheTableNothingChanges(t *testing.T) {
	fake := &fakeSuggest{answers: []suggest.Answer{planWeb}}
	m := apiFormWith(t, testSetup{Suggest: fake})
	if m.form.FocusedID() != "title" {
		t.Errorf("without [suggest] the popup opens on %q, want the title", m.form.FocusedID())
	}
	m.form.FocusByID("prompt")
	m = typeInto(t, m, "the export button")
	before := frames(t, m)

	m = press(t, m, key('g', tea.ModCtrl))
	next, cmd := m.Update(form.SuggestKeyMsg{})
	m = next.(Model)
	if cmd != nil || m.ask.active || len(fake.questions) != 0 {
		t.Fatal("⌃G asked without a [suggest] table")
	}
	assertFrames(t, frames(t, m), before)
}

func TestAsk_WithTheTableThePopupOpensOnThePrompt(t *testing.T) {
	setup := testSetup{Suggest: &fakeSuggest{}}
	setup.Config.Suggest.Configured = true
	m := apiFormWith(t, setup)
	if m.form.FocusedID() != "prompt" {
		t.Errorf("with [suggest] the popup opens on %q, want the prompt", m.form.FocusedID())
	}
}

// --- the key (suggest spec §9.2, §9.5) --------------------------------------

func TestAsk_CtrlGReachesTheAppFromEveryRow(t *testing.T) {
	m := suggestingForm(t, &fakeSuggest{answers: []suggest.Answer{planWeb}})
	for _, id := range m.form.SectionIDs() {
		m.form.FocusByID(id)
		_, cmd := m.Update(key('g', tea.ModCtrl))
		if cmd == nil {
			t.Errorf("⌃G on %s produced nothing", id)
			continue
		}
		if _, isKey := cmd().(form.SuggestKeyMsg); !isKey {
			t.Errorf("⌃G on %s did not reach the app as the suggest key", id)
		}
	}
}

func TestAsk_AnEmptyPromptSendsNothing(t *testing.T) {
	fake := &fakeSuggest{answers: []suggest.Answer{planWeb}}
	setup := testSetup{Suggest: fake}
	setup.Config.Suggest.Configured = true
	m := apiFormWith(t, setup)
	m, cmd := askNow(t, m)
	if cmd != nil || m.ask.active {
		t.Fatal("⌃G with an empty prompt asked")
	}
	if got := m.form.FooterStatus(); got != noPromptLine {
		t.Errorf("the footer says %q, want %q", got, noPromptLine)
	}
}

func TestAsk_TheFooterCountsTheWaitAndStopsWithIt(t *testing.T) {
	m := suggestingForm(t, &fakeSuggest{answers: []suggest.Answer{planWeb}})
	now := testClockNow
	m.deps.Clock.Now = func() time.Time { return now }
	m, _ = askNow(t, m)
	if got := m.form.FooterStatus(); got != "suggesting… 0s · ⌃G stop" {
		t.Errorf("the footer says %q as the ask starts", got)
	}
	now = now.Add(1500 * time.Millisecond)
	next, tick := m.Update(askTickMsg{version: m.ask.version})
	m = next.(Model)
	if got := m.form.FooterStatus(); got != "suggesting… 1s · ⌃G stop" {
		t.Errorf("the footer says %q after a second", got)
	}
	if tick == nil {
		t.Error("the counter stopped while waiting")
	}

	m, _ = askNow(t, m)
	if m.ask.active || m.form.FooterStatus() != "" {
		t.Errorf("⌃G did not stop the wait: asking %v, footer %q", m.ask.active, m.form.FooterStatus())
	}
	stopped := m.form.FooterStatus()
	next, tick = m.Update(askTickMsg{version: m.ask.version})
	if tick != nil || next.(Model).form.FooterStatus() != stopped {
		t.Error("a stopped wait still counts")
	}
}

func TestAsk_CtrlGUndoesOnlyWhileThePromptIsTheOneAsked(t *testing.T) {
	fake := &fakeSuggest{answers: []suggest.Answer{planWeb}}
	m := suggestingForm(t, fake)
	m, askCmd := askNow(t, m)
	m = update(t, m, answerOf(t, askCmd))
	if !m.landing.active {
		t.Fatal("setup: nothing landed")
	}

	m, _ = askNow(t, m)
	if m.landing.active || m.dir.Value() != apiRepo || m.ask.active {
		t.Fatalf("⌃G after a landing did not undo it: landing %v, project %q, asking %v", m.landing.active, m.dir.Value(), m.ask.active)
	}
	m, cmd := askNow(t, m)
	if cmd == nil || !m.ask.active {
		t.Fatal("⌃G after an undo did not ask")
	}
}

func TestAsk_OnTabAsksWhenThePromptChanged(t *testing.T) {
	fake := &fakeSuggest{answers: []suggest.Answer{planWeb}}
	setup := testSetup{Suggest: fake}
	setup.Config.Suggest.Configured = true
	setup.Config.Suggest.OnTab = true
	m := apiFormWith(t, setup)
	m = press(t, m, key(tea.KeyTab, 0))
	if m.ask.active {
		t.Fatal("⇥ out of an empty prompt asked")
	}

	m.form.FocusByID("prompt")
	m = typeInto(t, m, "the export button")
	m = press(t, m, key(tea.KeyTab, 0))
	if !m.ask.active || m.form.FocusedID() == "prompt" {
		t.Fatalf("⇥ out of a typed prompt: asking %v, focus %q", m.ask.active, m.form.FocusedID())
	}
	m.endAsk(config.AskStopped)

	m.form.FocusByID("prompt")
	m = press(t, m, key(tea.KeyTab, 0))
	if m.ask.active {
		t.Error("⇥ out of a prompt that has not changed since the last ask asked again")
	}
}

func TestAsk_TabWithoutOnTabNeverAsks(t *testing.T) {
	m := suggestingForm(t, &fakeSuggest{answers: []suggest.Answer{planWeb}})
	m = press(t, m, key(tea.KeyTab, 0))
	if m.ask.active {
		t.Error("⇥ asked without on_tab")
	}
}

// --- the wait (suggest spec §9.2) -------------------------------------------

func TestAsk_AValueChangedDuringTheWaitIsKept(t *testing.T) {
	fake := &fakeSuggest{answers: []suggest.Answer{planWeb}}
	m := suggestingForm(t, fake)
	m, askCmd := askNow(t, m)
	m.form.FocusByID("title")
	m = typeInto(t, m, "mine")

	m = update(t, m, answerOf(t, askCmd))
	if m.title.Value() != "mine" {
		t.Errorf("the title typed during the wait reads %q", m.title.Value())
	}
	if m.dir.Value() != webRepo || mode(m) != "plan" {
		t.Errorf("the rest did not land: project %q, mode %q", m.dir.Value(), mode(m))
	}
}

func TestAsk_AnIssueThatReplacesThePromptDropsTheAsk(t *testing.T) {
	setup := testSetup{Suggest: &fakeSuggest{answers: []suggest.Answer{planWeb}}}
	setup.Config.Suggest.Configured = true
	m := apiFormWith(t, setup)
	issues := frameIssues()
	// A prompt an issue seeded is one the next issue replaces.
	m = update(t, m, form.IssueChosenMsg{Issue: &issues[0]})
	m, askCmd := askNow(t, m)
	m = update(t, m, form.IssueChosenMsg{Issue: &issues[1]})
	if m.ask.active {
		t.Fatal("an issue that replaced the prompt left the ask out")
	}
	m = update(t, m, answerOf(t, askCmd))
	if m.landing.active {
		t.Error("the dropped ask landed")
	}
}

func TestAsk_AnIssueThatLeavesThePromptKeepsTheAsk(t *testing.T) {
	m := suggestingForm(t, &fakeSuggest{answers: []suggest.Answer{planWeb}})
	issues := frameIssues()
	m, askCmd := askNow(t, m)
	m = update(t, m, form.IssueChosenMsg{Issue: &issues[0]})
	if !m.ask.active {
		t.Fatal("an issue that left your typed prompt alone dropped the ask")
	}
	m = update(t, m, answerOf(t, askCmd))
	if !m.landing.active || m.title.Value() != issues[0].Title {
		t.Errorf("landing %v, title %q: want the rest landed and the issue's title kept", m.landing.active, m.title.Value())
	}
}

func TestAsk_MovingTheProjectDuringTheWaitLeavesCreateWorking(t *testing.T) {
	stay := suggest.Answer{Title: "Export button", PlanFirst: true}
	fake := &fakeSuggest{answers: []suggest.Answer{stay}}
	m := suggestingForm(t, fake)
	m, askCmd := askNow(t, m)
	checks := chooseProject(t, &m, webRepo)

	next, landing := m.Update(answerOf(t, askCmd))
	m = next.(Model)
	if m.landing.active || !m.ask.active {
		t.Fatal("an answer landed over a project check that was still out")
	}
	m = answerAll(t, m, append(checks, landing)...)
	if !m.landing.active || m.ask.active {
		t.Fatalf("the answer did not land once the check answered: landing %v, asking %v", m.landing.active, m.ask.active)
	}
	if m.dir.Value() != webRepo || m.projectKey != webRepo {
		t.Errorf("the form is on %q with %q's answers, want webRepo's", m.dir.Value(), m.projectKey)
	}

	m = update(t, m, form.SubmitMsg{}) // the 500 ms guard
	m = update(t, m, form.SubmitMsg{})
	if !m.submitting {
		t.Fatalf("⌃S did not create: held %v", m.submitHeld)
	}
	if m.submitInput.ProjectDir != webRepo {
		t.Errorf("the create is in %q, want webRepo", m.submitInput.ProjectDir)
	}
}

func TestAsk_ASecondAnswerNamingTheSameProjectEndsThere(t *testing.T) {
	fake := &fakeSuggest{answers: []suggest.Answer{planWeb, planWeb}}
	m := suggestingForm(t, fake)
	own := frames(t, m)
	m, askCmd := askNow(t, m)
	m = update(t, m, answerOf(t, askCmd))

	m.form.FocusByID("prompt")
	m = typeInto(t, m, " again")
	m, askCmd = askNow(t, m)
	if !m.ask.active {
		t.Fatal("⌃G on an edited prompt did not ask")
	}
	second := answerOf(t, askCmd)
	if got := fake.questions; len(got) != 2 || got[1].Project != apiRepo {
		t.Errorf("asked %d questions, the last about %q: want the second about your own project", len(got), got[len(got)-1].Project)
	}
	m = update(t, m, second)
	if !m.landing.active || m.dir.Value() != webRepo {
		t.Fatalf("the second answer: landing %v, project %q", m.landing.active, m.dir.Value())
	}

	m, _ = askNow(t, m)
	m.form.FocusByID("prompt")
	for range len(" again") {
		m = press(t, m, keyBackspace)
	}
	m = answerAll(t, m)
	assertFrames(t, frames(t, m), own)
}

// --- failing (suggest spec §9.7) --------------------------------------------

func TestAsk_AFailureSaysWhyAndChangesNothing(t *testing.T) {
	fake := &fakeSuggest{err: errors.New("claude is not on PATH")}
	m := suggestingForm(t, fake)
	before := frames(t, m)
	m, askCmd := askNow(t, m)
	m = update(t, m, answerOf(t, askCmd))
	if got := m.form.FooterStatus(); got != "no suggestion: claude is not on PATH" {
		t.Errorf("the footer says %q", got)
	}
	m = press(t, m, key(tea.KeyRight, 0))
	if m.form.FooterStatus() != "" {
		t.Error("the failure outlived the next key")
	}
	assertFrames(t, frames(t, m), before)
}

func TestAsk_AnUnlistedProjectFailsTheWholeSuggestion(t *testing.T) {
	fake := &fakeSuggest{answers: []suggest.Answer{{Project: "/elsewhere", Title: "Export button"}}}
	m := suggestingForm(t, fake)
	m, askCmd := askNow(t, m)
	m = update(t, m, answerOf(t, askCmd))
	if m.landing.active || !strings.HasSuffix(m.form.FooterStatus(), suggest.ErrUnlistedProject.Error()) {
		t.Errorf("landing %v, footer %q", m.landing.active, m.form.FooterStatus())
	}
}

func TestAsk_AStalledDiskIsBoundedByTheLimit(t *testing.T) {
	fake := &fakeSuggest{answers: []suggest.Answer{planWeb}, stallList: true}
	m := suggestingForm(t, fake)
	m.askDeadline = 20 * time.Millisecond
	m, askCmd := askNow(t, m)
	answer := awaitAnswer(t, answerInBackground(t, askCmd))
	if !errors.Is(answer.err, suggest.ErrNoAnswer) {
		t.Errorf("a stalled project list answered %v, want %v", answer.err, suggest.ErrNoAnswer)
	}
}

func TestAsk_AProjectChosenDuringTheWaitOutranksAnUnlistedOne(t *testing.T) {
	fake := &fakeSuggest{answers: []suggest.Answer{{Project: "/elsewhere", PlanFirst: true}}}
	m := suggestingForm(t, fake)
	m, askCmd := askNow(t, m)
	checks := chooseProject(t, &m, webRepo)
	m = answerAll(t, m, checks...)

	m = update(t, m, answerOf(t, askCmd))
	if !m.landing.active || mode(m) != "plan" || m.dir.Value() != webRepo {
		t.Errorf("landing %v, mode %q, project %q, footer %q: want the rest landed in your project",
			m.landing.active, mode(m), m.dir.Value(), m.form.FooterStatus())
	}
}

// --- review round 1 ---------------------------------------------------------

// A worktree choice belongs to the project it was asked about. Moving the
// project during the wait leaves the toggle to the new project's own default
// (suggest spec §7.2), whether the check of the new project answered before
// the answer or after it.
func TestAsk_AWorktreeChoiceStaysWithTheProjectAskedAbout(t *testing.T) {
	for _, named := range []string{"", apiRepo} {
		for _, checkFirst := range []bool{true, false} {
			t.Run(fmt.Sprintf("named %q, check first %v", named, checkFirst), func(t *testing.T) {
				answer := suggest.Answer{Project: named, Title: "Export button", Worktree: ptrBool(false)}
				m := suggestingForm(t, &fakeSuggest{answers: []suggest.Answer{answer}})
				m, askCmd := askNow(t, m)
				checks := chooseProject(t, &m, webRepo)
				if checkFirst {
					m = answerAll(t, m, checks...)
				}
				next, cmd := m.Update(answerOf(t, askCmd))
				m = answerAll(t, next.(Model), append(checks, cmd)...)
				if !m.landing.active || m.title.Value() != "Export button" {
					t.Fatalf("landing %v, title %q: want the title landed", m.landing.active, m.title.Value())
				}
				if !m.worktree.On() || m.worktreeIsSuggested() {
					t.Errorf("worktree %v, suggested %v: want webRepo's own default, on", m.worktree.On(), m.worktreeIsSuggested())
				}
			})
		}
	}
}

// ownCheckForm is a form whose first landing moved away from its own project
// before that project's check answered, with a second ask out whose answer
// stays: it needs that check before it can land.
func ownCheckForm(t *testing.T) (Model, tea.Cmd) {
	t.Helper()
	stay := suggest.Answer{Title: "Second"}
	fake := &fakeSuggest{answers: []suggest.Answer{planWeb, stay}, listed: []suggest.Project{{Path: apiRepo}, {Path: webRepo}}}
	setup := testSetup{Git: suggestionGit(), Ctx: herdrc.Context{WorkspaceCwd: apiRepo}, Suggest: fake}
	setup.Config.Suggest.Configured = true
	m := newTestModel(t, setup)
	m.form.FocusByID("prompt")
	m = typeInto(t, m, "the export button")
	m, askCmd := askNow(t, m)
	m = update(t, m, answerOf(t, askCmd))
	if m.dir.Value() != webRepo || m.landing.own.projectAnswered {
		t.Fatalf("setup: on %q, own project answered %v", m.dir.Value(), m.landing.own.projectAnswered)
	}
	m.form.FocusByID("prompt")
	m = typeInto(t, m, " again")
	m, askCmd = askNow(t, m)
	next, ownCheck := m.Update(answerOf(t, askCmd))
	m = next.(Model)
	if m.ask.pendingWait != waitsForOwnCheck {
		t.Fatalf("setup: the answer waits for %v, want its own project's check", m.ask.pendingWait)
	}
	return m, ownCheck
}

func TestAsk_AnAnswerBackToAProjectNobodyCheckedLandsWithItsCheck(t *testing.T) {
	m, ownCheck := ownCheckForm(t)
	m = answerAll(t, m, ownCheck)
	if m.ask.active || m.dir.Value() != apiRepo || m.title.Value() != "Second" {
		t.Errorf("asking %v, project %q, title %q: want it landed back on apiRepo", m.ask.active, m.dir.Value(), m.title.Value())
	}
}

func TestAsk_AProjectChosenWhileTheOwnCheckIsOutStillLands(t *testing.T) {
	m, ownCheck := ownCheckForm(t)
	checks := chooseProject(t, &m, webLane)
	m = answerAll(t, m, append(checks, ownCheck)...)
	if m.ask.active || !m.landing.active || m.title.Value() != "Second" || m.dir.Value() != webLane {
		t.Errorf("asking %v, landing %v, title %q, project %q: want it landed in the project you chose",
			m.ask.active, m.landing.active, m.title.Value(), m.dir.Value())
	}
}

func TestAsk_AnAnswerWaitingPastTheLimitFails(t *testing.T) {
	stay := suggest.Answer{Title: "Export button"}
	m := suggestingForm(t, &fakeSuggest{answers: []suggest.Answer{stay}})
	now := testClockNow
	m.deps.Clock.Now = func() time.Time { return now }
	m, askCmd := askNow(t, m)
	chooseProject(t, &m, webRepo) // its check never answers
	m = update(t, m, answerOf(t, askCmd))
	if m.ask.pendingWait != waitsForRowCheck {
		t.Fatal("setup: the answer is not waiting for the row's check")
	}
	now = now.Add(suggest.Limit)
	next, _ := m.Update(askTickMsg{version: m.ask.version})
	m = next.(Model)
	if m.ask.active || m.form.FooterStatus() != failedLinePrefix+suggest.ErrNoAnswer.Error() {
		t.Errorf("asking %v, footer %q", m.ask.active, m.form.FooterStatus())
	}
}

func TestAsk_AnIssueThatLeavesAnEditedPromptKeepsTheAsk(t *testing.T) {
	m := suggestingForm(t, &fakeSuggest{answers: []suggest.Answer{planWeb}})
	m, _ = askNow(t, m)
	m = typeInto(t, m, " more")
	issues := frameIssues()
	m = update(t, m, form.IssueChosenMsg{Issue: &issues[0]})
	if !m.ask.active {
		t.Error("an issue that left the edited prompt alone dropped the ask")
	}
}

func TestAsk_CtrlGWhileACreateResolvesSaysSo(t *testing.T) {
	m := suggestingForm(t, &fakeSuggest{answers: []suggest.Answer{planWeb}})
	m.submitResolving = true
	next, cmd := m.Update(key('g', tea.ModCtrl))
	m = next.(Model)
	if cmd != nil || m.ask.active || m.form.FooterStatus() != waitingToCreateLine {
		t.Errorf("asking %v, footer %q: want nothing asked and %q", m.ask.active, m.form.FooterStatus(), waitingToCreateLine)
	}
}

func TestCreate_RightAfterAnUndoGoesAhead(t *testing.T) {
	m := suggestingForm(t, &fakeSuggest{answers: []suggest.Answer{planWeb}})
	m.form.FocusByID("title")
	m = typeInto(t, m, "my title")
	m.form.FocusByID("prompt")
	m, askCmd := askNow(t, m)
	m = update(t, m, answerOf(t, askCmd))
	m = update(t, m, form.SuggestKeyMsg{}) // undo, within the same instant
	if m.landing.active {
		t.Fatal("setup: ⌃G did not undo")
	}
	m = update(t, m, form.SubmitMsg{})
	if !m.submitting || m.submitInput.Title != "my title" {
		t.Errorf("submitting %v, title %q: want the create of your own form", m.submitting, m.submitInput.Title)
	}
}

func TestAsk_EditingThePromptEndsTheLandedLine(t *testing.T) {
	m := suggestingForm(t, &fakeSuggest{answers: []suggest.Answer{planWeb}})
	m, askCmd := askNow(t, m)
	m = update(t, m, answerOf(t, askCmd))
	if !strings.HasSuffix(m.form.FooterStatus(), landedUndoKey) {
		t.Fatalf("setup: the footer says %q", m.form.FooterStatus())
	}
	m.form.FocusByID("prompt")
	m = typeInto(t, m, "!")
	if m.form.FooterStatus() != "" {
		t.Errorf("after the prompt changed the footer still says %q", m.form.FooterStatus())
	}
}

// --- review round 2 ---------------------------------------------------------

// Asked while the row's own check was out, the question's project has no key
// yet: projectKey still names the project before it. Going back to that one
// during the wait must not let it take this one's worktree choice.
func TestAsk_AProjectAskedBeforeItsCheckAnsweredLendsNoKey(t *testing.T) {
	answer := suggest.Answer{Title: "Export button", Worktree: ptrBool(true)}
	m := suggestingForm(t, &fakeSuggest{answers: []suggest.Answer{answer}})
	chooseProject(t, &m, webRepo) // its check is still out
	m, askCmd := askNow(t, m)
	checks := chooseProject(t, &m, apiRepo)
	m = answerAll(t, m, checks...)
	if m.worktree.On() {
		t.Fatal("setup: apiRepo's own default is on")
	}

	m = update(t, m, answerOf(t, askCmd))
	if !m.landing.active || m.title.Value() != "Export button" {
		t.Fatalf("landing %v, title %q: want the title landed", m.landing.active, m.title.Value())
	}
	if m.worktree.On() {
		t.Error("apiRepo took the worktree choice made for webRepo")
	}
}

func TestAsk_APasteIntoThePromptEndsTheLandedLine(t *testing.T) {
	m := suggestingForm(t, &fakeSuggest{answers: []suggest.Answer{planWeb}})
	m, askCmd := askNow(t, m)
	m = update(t, m, answerOf(t, askCmd))
	m.form.FocusByID("prompt")
	next, _ := m.Update(tea.PasteMsg{Content: " more"})
	m = next.(Model)
	if m.prompt.Value() == m.ask.landedPrompt {
		t.Fatal("setup: the paste did not reach the prompt")
	}
	if m.form.FooterStatus() != "" {
		t.Errorf("after a paste the footer still says %q", m.form.FooterStatus())
	}
}
