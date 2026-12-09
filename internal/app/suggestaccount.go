package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	tea "charm.land/bubbletea/v2"

	"github.com/ZviBaratz/herdr-draft/internal/picker"
	"github.com/ZviBaratz/herdr-draft/internal/suggest"
)

// The account a suggestion is paid with when `[suggest] account_dir` is set
// (suggest spec §8.3): whichever account the configured account picker gives
// that directory, whatever project the prompt is about. The picker's protocol
// does not change, and neither does how it chooses.
//
// An ask that needs the account waits for it before its call starts
// (askState.awaitsAccount), in three steps, each taken at most once a popup:
//
//  1. The picker's probe (draw-first spec §7.1). The opening preview carries
//     it when the form has an account row on this machine, and the ask waits
//     for that; otherwise the ask makes the dry run itself. A picker that
//     failed its probe is not asked.
//  2. A real pick, without --dry-run, because a dry run builds no account
//     directory. The picker records it, as it records a session's.
//  3. The call, with the pick's config_dir and nothing else that could pay
//     (internal/suggest's accountEnvironment).
//
// The pick is kept for the popup, a ⌃R⌃R clear included, and made again only
// after `claude` reported a call on it failed (suggest.CallFailure): that is
// how an account that ran out in between is replaced. A `claude` that is not
// on PATH, or an answer that is not JSON, says nothing against the account.
// A pick is not stopped by ⌃G, only by quitting, so its answer is never
// wasted: it lands, unversioned, for the next ask.

// suggestAccount is the pool's account for this popup.
type suggestAccount struct {
	// configDir is the picked account's directory: "" until a pick has
	// answered, and again after a call on it failed.
	configDir string
	// isPicking says the probe or the pick is out.
	isPicking bool
}

// suggestPickedMsg is a real pick's answer for `account_dir`.
type suggestPickedMsg struct {
	configDir string
	err       error
}

// errProbeFailedFormat is the reason for a picker that failed its probe.
const errProbeFailedFormat = "the account picker is not usable: %s"

// errNoPicker is the reason for a picker that is configured and gone
// without a verdict, which only a broken state can give.
var errNoPicker = errors.New("there is no account picker to ask")

// continueAccountWait takes the next step towards the account an ask waits
// for, or starts the call once there is one. It does nothing unless an ask
// is waiting, so every message that could be the answer may call it.
func (m Model) continueAccountWait() (Model, tea.Cmd) {
	if !m.ask.active || !m.ask.awaitsAccount {
		return m, nil
	}
	if dir := m.suggestAccount.configDir; dir != "" {
		request := m.ask.request
		request.accountConfigDir = dir
		return m.launchAsk(request)
	}
	if m.suggestAccount.isPicking {
		return m, nil
	}
	if m.deps.Picker == nil {
		if m.pickerUnavailable != "" {
			return m.failAsk(fmt.Errorf(errProbeFailedFormat, m.pickerUnavailable))
		}
		return m.failAsk(errNoPicker)
	}
	if m.pickerProbePending {
		if m.previewCarriesProbe() {
			return m, nil
		}
		m.suggestAccount.isPicking = true
		return m, m.suggestProbeCmd()
	}
	m.suggestAccount.isPicking = true
	return m, m.suggestPickCmd()
}

// previewCarriesProbe reports whether the account row's preview is out, or
// will be, with the probe on it: the row is there, and on this machine
// (schedulePickerPreview).
func (m Model) previewCarriesProbe() bool {
	return m.account != nil && !m.remoteSelected()
}

// suggestPickerOptions are what the pool's picker is told the call will run
// with (suggest spec §8.3, #374).
func suggestPickerOptions() picker.Options {
	return picker.Options{Strict: true, Model: suggest.BuiltinModel, Effort: suggest.BuiltinEffort}
}

// suggestProbeCmd is the ask's own dry run, with the probe, about
// `account_dir`. Its answer is a pickerPreviewMsg, so the verdict is applied
// exactly as the preview's is.
func (m Model) suggestProbeCmd() tea.Cmd {
	src, dir, lt := m.deps.Picker, m.cfg.Suggest.AccountDir, m.deps.Lifetime
	options := suggestPickerOptions()
	options.DryRun, options.Probe = true, true
	return func() tea.Msg {
		msg := pickerPreviewMsg{probed: true, forSuggestion: true}
		if err := checkAccountDir(dir); err != nil {
			// Not a verdict about the executable, which was never run:
			// the ask fails on it, and the probe stays owed.
			msg.probed, msg.err = false, err
			return msg
		}
		ctx, done := lt.Begin()
		defer done()
		msg.res, msg.err = src.Pick(ctx, dir, options)
		return msg
	}
}

// suggestPickCmd is the real pick for `account_dir`. It runs on the
// Lifetime's context rather than the ask's, so ⌃G does not stop it, and a
// quit does (#211).
func (m Model) suggestPickCmd() tea.Cmd {
	src, dir, lt := m.deps.Picker, m.cfg.Suggest.AccountDir, m.deps.Lifetime
	options := suggestPickerOptions()
	return func() tea.Msg {
		if err := checkAccountDir(dir); err != nil {
			return suggestPickedMsg{err: err}
		}
		ctx, done := lt.Begin()
		defer done()
		res, err := src.Pick(ctx, dir, options)
		if err == nil && !filepath.IsAbs(res.ConfigDir) {
			err = suggest.ErrNoAccountFromPicker
		}
		return suggestPickedMsg{configDir: res.ConfigDir, err: err}
	}
}

// checkAccountDir is the reason dir cannot be asked about, or nil.
func checkAccountDir(dir string) error {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("[suggest] account_dir %s is not a directory", dir)
	}
	return nil
}

// afterSuggestProbe follows a pickerPreviewMsg: the ask's own probe is no
// longer out, and the verdict, whichever call carried it, may be what an ask
// is waiting for.
func (m Model) afterSuggestProbe(msg pickerPreviewMsg) (Model, tea.Cmd) {
	if !msg.forSuggestion {
		return m.continueAccountWait()
	}
	m.suggestAccount.isPicking = false
	if msg.err != nil && !msg.probed && m.ask.active && m.ask.awaitsAccount {
		return m.failAsk(msg.err)
	}
	return m.continueAccountWait()
}

// handleSuggestPicked keeps the pick, and starts the call of an ask that is
// waiting for it, or ends that ask with the picker's reason.
func (m Model) handleSuggestPicked(msg suggestPickedMsg) (Model, tea.Cmd) {
	m.suggestAccount.isPicking = false
	if msg.err == nil {
		m.suggestAccount.configDir = msg.configDir
		return m.continueAccountWait()
	}
	if !m.ask.active || !m.ask.awaitsAccount {
		return m, nil
	}
	return m.failAsk(pickFailure(msg.err))
}

// pickFailure is the reason a pick gave no account, as the line says it
// (suggest spec §9.7): "the account picker refused: pool exhausted".
func pickFailure(err error) error {
	var refusal *picker.RefusalError
	if errors.As(err, &refusal) {
		return fmt.Errorf("the account picker refused: %s", refusal.Short())
	}
	return err
}

// forgetFailedAccount drops the account a failed call was paid with, so the
// next ask picks again. An account picked since is kept.
func (m *Model) forgetFailedAccount(msg askAnsweredMsg) {
	if msg.isCallFailure && msg.accountConfigDir != "" && msg.accountConfigDir == m.suggestAccount.configDir {
		m.suggestAccount.configDir = ""
	}
}
