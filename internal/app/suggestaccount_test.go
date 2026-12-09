package app

// The account a suggestion is paid with, from `[suggest] account_dir` through
// the account picker (suggest spec §8.3, #419).

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/ZviBaratz/herdr-draft/internal/config"
	"github.com/ZviBaratz/herdr-draft/internal/form"
	"github.com/ZviBaratz/herdr-draft/internal/herdrc"
	"github.com/ZviBaratz/herdr-draft/internal/picker"
	"github.com/ZviBaratz/herdr-draft/internal/suggest"
)

// poolConfigDir is the account directory the pool's picker answers with.
const poolConfigDir = "/accounts/pool-1"

// poolPicker is an account picker that records every call, in order. A dry
// run answers with no account directory, as the protocol says it must.
type poolPicker struct {
	// probeErr is the answer to a dry run that carries the probe.
	probeErr error
	// pickErr is the answer to a real pick.
	pickErr error
	// configDir replaces poolConfigDir in a real pick's answer, when set.
	configDir string

	mu    sync.Mutex
	calls []poolCall
}

// poolCall is one call a poolPicker answered.
type poolCall struct {
	dir     string
	options picker.Options
}

func (p *poolPicker) Pick(_ context.Context, dir string, options picker.Options) (picker.Result, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, poolCall{dir: dir, options: options})
	if options.DryRun {
		if options.Probe && p.probeErr != nil {
			return picker.Result{}, p.probeErr
		}
		return picker.Result{Profile: "pool-1", Tier: "Max"}, nil
	}
	if p.pickErr != nil {
		return picker.Result{}, p.pickErr
	}
	return picker.Result{Profile: "pool-1", Tier: "Max", ConfigDir: cmp.Or(p.configDir, poolConfigDir)}, nil
}

// callsTo is every call about dir, in order.
func (p *poolPicker) callsTo(dir string) []picker.Options {
	p.mu.Lock()
	defer p.mu.Unlock()
	var calls []picker.Options
	for _, call := range p.calls {
		if call.dir == dir {
			calls = append(calls, call.options)
		}
	}
	return calls
}

// realPicks is how many picks about dir were not dry runs.
func (p *poolPicker) realPicks(dir string) int {
	return len(slices.DeleteFunc(p.callsTo(dir), func(o picker.Options) bool { return o.DryRun }))
}

// poolSetup is how a test's form is set up around the pool.
type poolSetup struct {
	// hasAccountRow gives the form an account row: clauth answers with two
	// profiles.
	hasAccountRow bool
	// isProbePending leaves the picker's probe unanswered when the form opens,
	// as Bootstrap does.
	isProbePending bool
	// onAnotherMachine opens the form with another machine selected.
	onAnotherMachine bool
}

// poolForm is a form whose suggestions are paid for by pool, with a prompt
// typed and the opening preview held back: it is returned, unanswered, for
// the test to deliver.
func poolForm(t *testing.T, pool *poolPicker, fake *fakeSuggest, ps poolSetup) (m Model, accountDir string, heldPreviews []tea.Msg) {
	t.Helper()
	if fake.listed == nil {
		fake.listed = []suggest.Project{{Path: apiRepo}, {Path: webRepo}}
	}
	accountDir = t.TempDir()
	setup := testSetup{Suggest: fake, Picker: pool, PickerProbePending: ps.isProbePending}
	setup.Config.Clauth.Picker = "stub"
	setup.Config.Suggest = config.SuggestConfig{Configured: true, AccountDir: accountDir}
	if ps.hasAccountRow {
		setup.Clauth, setup.ClauthStatus = &fakeClauth{status: twoProfileStatus()}, twoProfileStatus()
	}
	if ps.onAnotherMachine {
		setup.Machines, setup.Prober = []herdrc.MachineInfo{savedDev}, &fakeMachineProber{report: devReport()}
		setup.Config.Machine = config.MachineConfig{Configured: true, Rules: []config.MachineRule{{Dir: apiRepo, Selector: "dev"}}}
	}
	m = apiModelWith(t, setup)
	m, heldPreviews = answerAllHolding(t, m, isPickerPreview, m.initCmds...)
	if ps.onAnotherMachine != m.remoteSelected() {
		t.Fatalf("setup: another machine selected is %v", m.remoteSelected())
	}
	if ps.hasAccountRow != (m.account != nil) {
		t.Fatalf("setup: the form has an account row: %v", m.account != nil)
	}
	m.form.FocusByID("prompt")
	return typeInto(t, m, "the export button"), accountDir, heldPreviews
}

func isPickerPreview(msg tea.Msg) bool {
	_, ok := msg.(pickerPreviewMsg)
	return ok
}

// answerAllHolding is answerAll, but every message hold matches is kept back
// and returned, undelivered.
func answerAllHolding(t *testing.T, m Model, hold func(tea.Msg) bool, cmds ...tea.Cmd) (Model, []tea.Msg) {
	t.Helper()
	const maxAnswers = 100
	var held []tea.Msg
	queue := slices.Clone(cmds)
	for range maxAnswers {
		if len(queue) == 0 {
			return m, held
		}
		cmd := queue[0]
		queue = queue[1:]
		if cmd == nil {
			continue
		}
		msg := cmd()
		switch {
		case isBatch(msg):
			queue = append(queue, msg.(tea.BatchMsg)...)
			continue
		case isTick(msg):
			continue
		case hold(msg):
			held = append(held, msg)
			continue
		}
		next, out := m.Update(msg)
		m = next.(Model)
		queue = append(queue, out)
	}
	t.Fatal("the checks did not settle")
	return m, held
}

func isBatch(msg tea.Msg) bool {
	_, ok := msg.(tea.BatchMsg)
	return ok
}

func isTick(msg tea.Msg) bool {
	_, ok := msg.(askTickMsg)
	return ok
}

// askAgain types more of the prompt, so that ⌃G asks rather than undoes, and
// asks.
func askAgain(t *testing.T, m Model) Model {
	t.Helper()
	m.form.FocusByID("prompt")
	m = typeInto(t, m, " again")
	m, cmd := askNow(t, m)
	return answerAll(t, m, cmd)
}

// TestSuggestAccount_TheProbeAnswersBeforeTheRealPick: the opening preview
// carries the probe, so an ask made while it is out waits for it, and only
// then is the picker asked for a real pick (suggest spec §8.3, draw-first
// spec §7.1).
func TestSuggestAccount_TheProbeAnswersBeforeTheRealPick(t *testing.T) {
	pool := &poolPicker{}
	fake := &fakeSuggest{answers: []suggest.Answer{{Title: "Export button"}}}
	m, accountDir, held := poolForm(t, pool, fake, poolSetup{hasAccountRow: true, isProbePending: true})
	if len(held) == 0 {
		t.Fatal("setup: no opening preview was held back")
	}
	m, cmd := askNow(t, m)
	m, _ = answerAllHolding(t, m, isPickerPreview, cmd)
	if n := pool.realPicks(accountDir); n != 0 {
		t.Fatalf("%d real picks before the probe answered", n)
	}
	if !m.ask.active || !strings.HasPrefix(m.form.FooterStatus(), "suggesting…") {
		t.Fatalf("the ask is not waiting: %q", m.form.FooterStatus())
	}
	for _, msg := range held {
		m = update(t, m, msg)
	}
	calls := pool.callsTo(accountDir)
	want := []picker.Options{{Strict: true, Model: suggest.BuiltinModel, Effort: suggest.BuiltinEffort}}
	if !slices.Equal(calls, want) {
		t.Errorf("the picker was asked %+v about the pool, want %+v", calls, want)
	}
	if !slices.Equal(fake.configDirs, []string{poolConfigDir}) {
		t.Errorf("the suggester was made with %q, want the pick's directory", fake.configDirs)
	}
	if m.ask.active || m.title.Value() != "Export button" {
		t.Errorf("the suggestion did not land: title %q, line %q", m.title.Value(), m.form.FooterStatus())
	}
}

// TestSuggestAccount_WithNoPreviewTheAskProbesItself: with no account row,
// or another machine selected, no preview carries the probe, so the ask makes
// the dry run itself before the real pick.
func TestSuggestAccount_WithNoPreviewTheAskProbesItself(t *testing.T) {
	for name, ps := range map[string]poolSetup{
		"no account row":  {isProbePending: true},
		"another machine": {hasAccountRow: true, isProbePending: true, onAnotherMachine: true},
	} {
		t.Run(name, func(t *testing.T) {
			pool := &poolPicker{}
			fake := &fakeSuggest{answers: []suggest.Answer{{Title: "Export button"}}}
			m, accountDir, held := poolForm(t, pool, fake, ps)
			if len(held) != 0 {
				t.Fatalf("setup: a preview ran: %v", held)
			}
			m, cmd := askNow(t, m)
			m = answerAll(t, m, cmd)
			want := []picker.Options{
				{Strict: true, DryRun: true, Probe: true, Model: suggest.BuiltinModel, Effort: suggest.BuiltinEffort},
				{Strict: true, Model: suggest.BuiltinModel, Effort: suggest.BuiltinEffort},
			}
			if calls := pool.callsTo(accountDir); !slices.Equal(calls, want) {
				t.Errorf("the picker was asked %+v, want %+v", calls, want)
			}
			if m.pickerProbePending {
				t.Error("the ask's probe left the verdict pending")
			}
			if m.title.Value() != "Export button" {
				t.Errorf("the suggestion did not land: %q", m.form.FooterStatus())
			}
		})
	}
}

// TestSuggestAccount_APickerThatFailedItsProbeIsNotAsked: no real pick, and
// the line says why.
func TestSuggestAccount_APickerThatFailedItsProbeIsNotAsked(t *testing.T) {
	pool := &poolPicker{probeErr: &picker.ProbeError{Reason: "stub did not answer as an account picker"}}
	fake := &fakeSuggest{answers: []suggest.Answer{{Title: "Export button"}}}
	m, accountDir, _ := poolForm(t, pool, fake, poolSetup{isProbePending: true})
	m, cmd := askNow(t, m)
	m = answerAll(t, m, cmd)
	if n := pool.realPicks(accountDir); n != 0 {
		t.Errorf("%d real picks from a picker that failed its probe", n)
	}
	if line := m.form.FooterStatus(); !strings.Contains(line, "no suggestion:") || !strings.Contains(line, "did not answer as an account picker") {
		t.Errorf("the line reads %q", line)
	}
	// Asked again, the verdict stands, and nothing more is run.
	m = askAgain(t, m)
	if calls := pool.callsTo(accountDir); len(calls) != 1 {
		t.Errorf("the picker was asked %d times", len(calls))
	}
	if len(fake.configDirs) != 0 {
		t.Error("a suggester was made")
	}
}

// TestSuggestAccount_OnePickAPopup: the account is kept for the popup, a
// clear included, and replaced only after a call on it failed.
func TestSuggestAccount_OnePickAPopup(t *testing.T) {
	pool := &poolPicker{}
	fake := &fakeSuggest{answers: []suggest.Answer{{Title: "Export button"}}}
	m, accountDir, _ := poolForm(t, pool, fake, poolSetup{})
	m, cmd := askNow(t, m)
	m = answerAll(t, m, cmd)
	m = askAgain(t, m)
	next, _ := m.Update(form.ClearRequestedMsg{})
	m = next.(Model)
	m = answerAll(t, m, m.initCmds...) // Not the whole Cmd: the cursor's blink never settles.
	m = askAgain(t, m)
	if n := pool.realPicks(accountDir); n != 1 {
		t.Fatalf("%d real picks for three asks", n)
	}

	fake.err = &suggest.CallFailure{Reason: errors.New("Claude AI usage limit reached")}
	m = askAgain(t, m)
	if line := m.form.FooterStatus(); line != "no suggestion: Claude AI usage limit reached" {
		t.Fatalf("setup: the call did not fail: %q", line)
	}
	fake.err = nil
	m = askAgain(t, m)
	if n := pool.realPicks(accountDir); n != 2 {
		t.Errorf("%d real picks: the failed call's account was not replaced", n)
	}
	if want := slices.Repeat([]string{poolConfigDir}, 5); !slices.Equal(fake.configDirs, want) {
		t.Errorf("the suggesters were made with %q", fake.configDirs)
	}
	if m.title.Value() != "Export button" {
		t.Errorf("the last ask did not land: %q", m.form.FooterStatus())
	}
}

// TestSuggestAccount_AStoppedCallKeepsTheAccount: ⌃G during the call stops it,
// which says nothing about the account.
func TestSuggestAccount_AStoppedCallKeepsTheAccount(t *testing.T) {
	pool := &poolPicker{}
	fake := holdingSuggest(suggest.Answer{Title: "Export button"})
	m, accountDir, _ := poolForm(t, pool, fake, poolSetup{})
	m, cmd := askNow(t, m)
	next, callCmd := m.Update(messageOf[suggestPickedMsg](t, cmd))
	m = next.(Model)
	answered := answerInBackground(t, callCmd)
	m, _ = askNow(t, m) // ⌃G stops the call
	fake.awaitCallEnded(t)
	m = update(t, m, awaitAnswer(t, answered))

	close(fake.hold)
	m = askAgain(t, m)
	if n := pool.realPicks(accountDir); n != 1 {
		t.Errorf("%d real picks: a stopped call's account was replaced", n)
	}
	if m.title.Value() != "Export button" {
		t.Errorf("the second ask did not land: %q", m.form.FooterStatus())
	}
}

// messageOf runs cmd and what it batches, and returns the first message of
// type T.
func messageOf[T tea.Msg](t *testing.T, cmd tea.Cmd) T {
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
		case T:
			return msg
		}
	}
	var want T
	t.Fatalf("the commands held no %T", want)
	return want
}

// TestSuggestAccount_ARefusalIsTheReason: a spent pool is no suggestion,
// with the picker's reason, and nothing else pays.
func TestSuggestAccount_ARefusalIsTheReason(t *testing.T) {
	pool := &poolPicker{pickErr: &picker.RefusalError{Code: picker.ExitExhausted}}
	fake := &fakeSuggest{answers: []suggest.Answer{{Title: "Export button"}}}
	m, accountDir, _ := poolForm(t, pool, fake, poolSetup{})
	m, cmd := askNow(t, m)
	m = answerAll(t, m, cmd)
	if line := m.form.FooterStatus(); line != "no suggestion: the account picker refused: pool exhausted" {
		t.Errorf("the line reads %q", line)
	}
	if len(fake.configDirs) != 0 {
		t.Errorf("a suggester was made with %q", fake.configDirs)
	}
	pool.pickErr = nil
	m = askAgain(t, m)
	if n := pool.realPicks(accountDir); n != 2 || m.title.Value() != "Export button" {
		t.Errorf("after a refusal: %d real picks, line %q", n, m.form.FooterStatus())
	}
}

// TestSuggestAccount_AnAccountDirectoryThatIsGone is refused before the
// picker is asked.
func TestSuggestAccount_AnAccountDirectoryThatIsGone(t *testing.T) {
	pool := &poolPicker{}
	fake := &fakeSuggest{answers: []suggest.Answer{{Title: "Export button"}}}
	m, accountDir, _ := poolForm(t, pool, fake, poolSetup{})
	if err := os.Remove(accountDir); err != nil {
		t.Fatal(err)
	}
	m, cmd := askNow(t, m)
	m = answerAll(t, m, cmd)
	if calls := pool.callsTo(accountDir); len(calls) != 0 {
		t.Errorf("the picker was asked %+v", calls)
	}
	if line := m.form.FooterStatus(); !strings.Contains(line, "is not a directory") {
		t.Errorf("the line reads %q", line)
	}
}

// TestSuggestAccount_TheProbeChecksTheDirectoryToo: with no preview to
// carry the probe, the ask's own dry run is not made about a directory that
// is gone, and the verdict stays owed.
func TestSuggestAccount_TheProbeChecksTheDirectoryToo(t *testing.T) {
	pool := &poolPicker{}
	fake := &fakeSuggest{answers: []suggest.Answer{{Title: "Export button"}}}
	m, accountDir, _ := poolForm(t, pool, fake, poolSetup{isProbePending: true})
	if err := os.Remove(accountDir); err != nil {
		t.Fatal(err)
	}
	m, cmd := askNow(t, m)
	m = answerAll(t, m, cmd)
	if calls := pool.callsTo(accountDir); len(calls) != 0 {
		t.Errorf("the picker was asked %+v", calls)
	}
	if line := m.form.FooterStatus(); !strings.Contains(line, "is not a directory") {
		t.Errorf("the line reads %q", line)
	}
	if !m.pickerProbePending {
		t.Error("a probe that never ran gave a verdict")
	}
}

// TestSuggestAccount_ARelativeAccountDirectoryIsNoAccount: a pick that names
// no usable directory is no suggestion, and is not kept, so the next ask
// asks the picker again rather than being refused for the rest of the popup.
func TestSuggestAccount_ARelativeAccountDirectoryIsNoAccount(t *testing.T) {
	pool := &poolPicker{configDir: "pool-1"}
	fake := &fakeSuggest{answers: []suggest.Answer{{Title: "Export button"}}}
	m, accountDir, _ := poolForm(t, pool, fake, poolSetup{})
	m, cmd := askNow(t, m)
	m = answerAll(t, m, cmd)
	if line, want := m.form.FooterStatus(), "no suggestion: "+suggest.ErrNoAccountFromPicker.Error(); line != want {
		t.Errorf("the line reads %q, want %q", line, want)
	}
	pool.configDir = ""
	m = askAgain(t, m)
	if n := pool.realPicks(accountDir); n != 2 || m.title.Value() != "Export button" {
		t.Errorf("after a relative directory: %d real picks, line %q", n, m.form.FooterStatus())
	}
}

// TestSuggestAccount_RefusedSettingsSpendNoPick: account_dir with no picker,
// beside a command, or with clauth off is refused with its reason, and
// nothing is run (suggest spec §4).
func TestSuggestAccount_RefusedSettingsSpendNoPick(t *testing.T) {
	off := false
	for name, tc := range map[string]struct {
		configure func(*config.Config)
		reason    string
	}{
		"no picker":     {func(c *config.Config) { c.Clauth.Picker = "" }, "needs [clauth] picker"},
		"a command":     {func(c *config.Config) { c.Suggest.Command = []string{"/bin/my-suggester"} }, "a command pays for itself"},
		"clauth is off": {func(c *config.Config) { c.Clauth.Enabled = &off }, "[clauth] enabled is false"},
	} {
		t.Run(name, func(t *testing.T) {
			pool := &poolPicker{}
			fake := &fakeSuggest{answers: []suggest.Answer{{Title: "Export button"}}}
			m, accountDir, _ := poolForm(t, pool, fake, poolSetup{})
			tc.configure(&m.cfg)
			m, cmd := askNow(t, m)
			m = answerAll(t, m, cmd)
			if calls := pool.callsTo(accountDir); len(calls) != 0 {
				t.Errorf("the picker was asked %+v", calls)
			}
			if len(fake.configDirs) != 0 {
				t.Error("a suggester was made")
			}
			if line := m.form.FooterStatus(); !strings.HasPrefix(line, "no suggestion: ") || !strings.Contains(line, tc.reason) {
				t.Errorf("the line reads %q", line)
			}
		})
	}
}

// realSuggest is fakeSuggest with internal/suggest's own New, so the call
// is the built-in suggester's, run as a process.
type realSuggest struct{ *fakeSuggest }

func (r realSuggest) New(cfg config.Config, stateDir, accountConfigDir string) (suggest.Suggester, error) {
	return suggest.New(cfg, stateDir, accountConfigDir)
}

// TestSuggestAccount_AnAPIKeyDoesNotReachClaude: through the whole popup, an
// ANTHROPIC_API_KEY in its environment does not reach the `claude` a
// suggestion runs, and the picked account's directory does (#419).
func TestSuggestAccount_AnAPIKeyDoesNotReachClaude(t *testing.T) {
	record := t.TempDir()
	bin := t.TempDir()
	stub := "#!/bin/sh\n" +
		"env > '" + filepath.Join(record, "env") + "'\n" +
		`printf '%s' '{"type":"result","is_error":false,"result":"{\"title\":\"Export button\"}"}'` + "\n"
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("ANTHROPIC_API_KEY", "sk-not-the-pool")

	pool := &poolPicker{}
	m, _, _ := poolForm(t, pool, &fakeSuggest{}, poolSetup{})
	m.deps.Suggest = realSuggest{&fakeSuggest{listed: []suggest.Project{{Path: apiRepo}}}}
	m, cmd := askNow(t, m)
	m = answerAll(t, m, cmd)
	if m.title.Value() != "Export button" {
		t.Fatalf("the suggestion did not land: %q", m.form.FooterStatus())
	}
	environment, err := os.ReadFile(filepath.Join(record, "env"))
	if err != nil {
		t.Fatalf("claude never ran: %v", err)
	}
	if strings.Contains(string(environment), "ANTHROPIC_API_KEY") {
		t.Error("the popup's API key reached claude")
	}
	if !strings.Contains(string(environment), "CLAUDE_CONFIG_DIR="+poolConfigDir+"\n") {
		t.Error("the picked account's directory did not reach claude")
	}
}

// TestSuggestAccount_APickPastTheLimitIsKept: the ask gives up at the limit
// while the pick is out, and the pick, when it lands, pays for the next ask
// rather than being made again.
func TestSuggestAccount_APickPastTheLimitIsKept(t *testing.T) {
	pool := &poolPicker{}
	fake := &fakeSuggest{answers: []suggest.Answer{{Title: "Export button"}}}
	m, accountDir, _ := poolForm(t, pool, fake, poolSetup{})
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	m.deps.Clock.Now = func() time.Time { return now }
	m, cmd := askNow(t, m)
	picked := messageOf[suggestPickedMsg](t, cmd)

	now = now.Add(suggest.Limit)
	m = update(t, m, askTickMsg{version: m.ask.version})
	if line := m.form.FooterStatus(); line != "no suggestion: no answer in 10 seconds" {
		t.Fatalf("the line reads %q", line)
	}
	m = update(t, m, picked)
	m = askAgain(t, m)
	if n := pool.realPicks(accountDir); n != 1 {
		t.Errorf("%d real picks: the late pick was not kept", n)
	}
	if m.title.Value() != "Export button" {
		t.Errorf("the second ask did not land: %q", m.form.FooterStatus())
	}
}

// failingSuggest is a suggester whose call fails, or, given a context that
// has ended, reports that.
type failingSuggest struct{ *fakeSuggest }

func (f failingSuggest) New(config.Config, string, string) (suggest.Suggester, error) { return f, nil }

func (failingSuggest) Suggest(ctx context.Context, _ suggest.Question) (suggest.Answer, error) {
	if err := ctx.Err(); err != nil {
		return suggest.Answer{}, err
	}
	return suggest.Answer{}, &suggest.CallFailure{Reason: errors.New("Claude AI usage limit reached")}
}

// TestRunAsk_OnlyACallThatFailedCountsAgainstTheAccount: a call stopped by
// its context says nothing about the account. Through the popup, the bound's
// own answer usually wins that race, so the rule is pinned here. A failure
// claude did not report itself counts no more (TestReview419_*).
func TestRunAsk_OnlyACallThatFailedCountsAgainstTheAccount(t *testing.T) {
	source := failingSuggest{&fakeSuggest{listed: []suggest.Project{{Path: apiRepo}}}}
	request := askRequest{accountConfigDir: poolConfigDir, own: ownValues{project: apiRepo, agentKind: claudeKind}}
	noCheck := func(string) dirResultMsg { return dirResultMsg{} }

	failed := runAsk(context.Background(), request, source, nil, noCheck)
	if !failed.isCallFailure || failed.accountConfigDir != poolConfigDir {
		t.Errorf("a failed call: isCallFailure %v, account %q", failed.isCallFailure, failed.accountConfigDir)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	stopped := runAsk(ctx, request, source, nil, noCheck)
	if stopped.err == nil || stopped.isCallFailure {
		t.Errorf("a stopped call: err %v, isCallFailure %v", stopped.err, stopped.isCallFailure)
	}
}
