package app

// Review 1 of #419 (suggestaccount.go): its probes, each failing under the
// change its finding names.

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/ZviBaratz/herdr-draft/internal/form"
	"github.com/ZviBaratz/herdr-draft/internal/picker"
	"github.com/ZviBaratz/herdr-draft/internal/suggest"
)

// R1: the 10 seconds span the pick and the call: a pick that took 9.9 s
// leaves the call 0.1 s.
func TestReview419_TheLimitSpansThePickAndTheCall(t *testing.T) {
	pool := &poolPicker{}
	fake := holdingSuggest(suggest.Answer{Title: "Export button"})
	m, _, _ := poolForm(t, pool, fake, poolSetup{})
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	m.deps.Clock.Now = func() time.Time { return now }
	m, cmd := askNow(t, m)
	picked := messageOf[suggestPickedMsg](t, cmd)
	now = now.Add(suggest.Limit - 100*time.Millisecond)
	next, callCmd := m.Update(picked)
	m = next.(Model)
	started := time.Now()
	answered := awaitAnswer(t, answerInBackground(t, callCmd))
	if elapsed := time.Since(started); elapsed > 3*time.Second {
		t.Errorf("the call ran %v after a 9.9 s pick", elapsed)
	}
	if answered.err != suggest.ErrNoAnswer {
		t.Errorf("answer err %v", answered.err)
	}
	close(fake.hold)
}

// blockingPicker answers a real pick only when its context ends.
type blockingPicker struct {
	poolPicker
	ended chan error
}

func (b *blockingPicker) Pick(ctx context.Context, dir string, options picker.Options) (picker.Result, error) {
	if options.DryRun {
		return b.poolPicker.Pick(ctx, dir, options)
	}
	<-ctx.Done()
	b.ended <- ctx.Err()
	return picker.Result{}, ctx.Err()
}

// R2: quitting kills a pick that is out.
func TestReview419_QuitKillsThePick(t *testing.T) {
	pool := &blockingPicker{ended: make(chan error, 1)}
	fake := &fakeSuggest{answers: []suggest.Answer{{Title: "Export button"}}}
	m, _, _ := poolForm(t, &pool.poolPicker, fake, poolSetup{})
	m.deps.Picker = pool
	lt := NewLifetime()
	m.deps.Lifetime = lt
	m, cmd := askNow(t, m)
	done := make(chan struct{})
	go func() { defer close(done); runCmds(cmd) }()
	time.Sleep(50 * time.Millisecond)
	next, _ := m.Update(form.CancelMsg{})
	_ = next
	lt.Shutdown(time.Second)
	select {
	case <-pool.ended:
	case <-time.After(3 * time.Second):
		t.Fatal("the pick outlived the quit")
	}
	<-done
}

// R3: a clear while a pick is out does not start a second pick.
func TestReview419_AClearDuringAPickPicksOnce(t *testing.T) {
	pool := &poolPicker{}
	fake := &fakeSuggest{answers: []suggest.Answer{{Title: "Export button"}}}
	m, accountDir, _ := poolForm(t, pool, fake, poolSetup{})
	m, cmd := askNow(t, m)
	picked := messageOf[suggestPickedMsg](t, cmd)
	next, _ := m.Update(form.ClearRequestedMsg{})
	m = next.(Model)
	m = answerAll(t, m, m.initCmds...)
	m.form.FocusByID("prompt")
	m = typeInto(t, m, "the export button")
	m, cmd2 := askNow(t, m)
	// What ⌃G scheduled is run, but not delivered: a second pick would show
	// in the picker's calls.
	_, _ = answerAllHolding(t, m, func(tea.Msg) bool { return true }, cmd2)
	m = update(t, m, picked)
	if n := pool.realPicks(accountDir); n != 1 {
		t.Errorf("%d real picks", n)
	}
	if m.title.Value() != "Export button" {
		t.Errorf("the ask did not land: %q", m.form.FooterStatus())
	}
}

// R4: a failure claude did not report itself says nothing against the
// account: an answer that is not JSON (the account paid), or a claude that is
// not on PATH (nothing ran). Each used to drop the account, so the next ask
// picked again, and with claude missing every ⌃G cost a recorded pick.
func TestReview419_AFailureNotTheAccountsKeepsIt(t *testing.T) {
	for name, callErr := range map[string]error{
		"not JSON":      suggest.ErrNotJSON,
		"not on PATH":   errors.New("claude is not on PATH"),
		"never started": fmt.Errorf("could not run claude: %w", errors.New("permission denied")),
	} {
		t.Run(name, func(t *testing.T) {
			pool := &poolPicker{}
			fake := &fakeSuggest{answers: []suggest.Answer{{Title: "Export button"}}}
			m, accountDir, _ := poolForm(t, pool, fake, poolSetup{})
			fake.err = callErr
			m, cmd := askNow(t, m)
			m = answerAll(t, m, cmd)
			fake.err = nil
			m = askAgain(t, m)
			if n := pool.realPicks(accountDir); n != 1 {
				t.Errorf("%d real picks: the failure dropped the account", n)
			}
		})
	}
}

// runCmds runs cmd and what it batches, dropping their messages. It takes no
// *testing.T, so a goroutine may call it.
func runCmds(cmd tea.Cmd) {
	queue := []tea.Cmd{cmd}
	for len(queue) > 0 {
		next := queue[0]
		queue = queue[1:]
		if next == nil {
			continue
		}
		if batch, ok := next().(tea.BatchMsg); ok {
			queue = append(queue, batch...)
		}
	}
}
