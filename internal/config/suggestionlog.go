package config

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// The suggestion log (suggest spec §11's #421 note): every ask a popup made
// and what came of it, kept on this machine so that the trial (§17) can count
// ordinary use. It is not the record of corrections (corrections.go), which
// the map-projects skill reads: that one changes only on a create that
// differed, and this one has an entry for every ask. Nothing in herdr-draft
// reads it; the totals command in docs/manual-smoke.md does.

// suggestionLogFileName is the log, under $HERDR_PLUGIN_STATE_DIR beside
// suggestions.json.
const suggestionLogFileName = "suggestion-log.json"

// maxLoggedAsks is how many entries the log keeps, newest last. The trial
// needs at least 20 asks with a create, and a popup can ask several times
// before one, so this is twice the record of corrections' 100.
const maxLoggedAsks = 200

// askReasonRunes is how much of a failure's reason an entry keeps.
const askReasonRunes = 200

// AskOutcome is how an ask ended, or that it has not.
type AskOutcome string

const (
	// AskAsking is an ask that has not ended. One left in the file is an ask
	// the popup closed on, since nothing runs after it closes.
	AskAsking AskOutcome = "asking"
	// AskLanded is an answer that changed the rows.
	AskLanded AskOutcome = "landed"
	// AskUnchanged is an answer that reached the rows and changed none.
	AskUnchanged AskOutcome = "unchanged"
	// AskFailed is an ask with no suggestion, for the reason in Error.
	AskFailed AskOutcome = "failed"
	// AskStopped is an ask ⌃G stopped.
	AskStopped AskOutcome = "stopped"
	// AskReplaced is an ask a newer one replaced.
	AskReplaced AskOutcome = "replaced"
	// AskDropped is an ask a create, an issue that replaced the prompt or
	// ⌃R ⌃R ended.
	AskDropped AskOutcome = "dropped"
)

// ProjectVerdict is where a session was created, against the project the
// answer it was created from named.
type ProjectVerdict string

const (
	// ProjectSuggested is a session created in the project the answer named.
	ProjectSuggested ProjectVerdict = "suggested"
	// ProjectElsewhere is a session created in another project than the one
	// the answer named.
	ProjectElsewhere ProjectVerdict = "elsewhere"
	// ProjectBlank is an answer that named no project.
	ProjectBlank ProjectVerdict = "blank"
	// ProjectByHand is an answer that landed on a project the user had chosen
	// themselves, which no answer may move (suggest spec §10.1).
	ProjectByHand ProjectVerdict = "by_hand"
)

// LoggedAsk is one ask's entry.
type LoggedAsk struct {
	// Popup names the popup that asked, so that one popup's entries can be
	// told apart from another's. SuggestionLogWriter.Save sets it.
	Popup string `json:"popup"`
	// At is when the ask was made.
	At          time.Time  `json:"at"`
	PromptStart string     `json:"prompt_start"`
	Outcome     AskOutcome `json:"outcome"`
	// ElapsedMS is the time from the ask to its end, which for an answer
	// that reached the rows is the time from key to rows. nil while asking.
	ElapsedMS *int64 `json:"elapsed_ms,omitempty"`
	// Error is a failed ask's reason, as the footer gave it.
	Error string `json:"error,omitempty"`
	// Answered is the answer as the suggester wrote it, nil when none came.
	Answered *LoggedAnswer `json:"answered,omitempty"`
	// Applied is what the answer put on the form, as the record of
	// corrections compares a create with it (suggest spec §11).
	Applied LoggedValues `json:"applied,omitzero"`
	// IsSuperseded is an answer that a later one, or ⌃R ⌃R, took off the
	// form before a create.
	IsSuperseded bool `json:"superseded,omitempty"`
	// Created is what a create from this answer made, whether or not
	// anything differed, and ProjectVerdict where it was made.
	Created        LoggedValues   `json:"created,omitzero"`
	ProjectVerdict ProjectVerdict `json:"project_verdict,omitempty"`
}

// LoggedAnswer is an answer as the suggester wrote it, under the answer's
// own names (docs/suggester.md). Project is kept without omitempty, since ""
// is an answer that named none.
type LoggedAnswer struct {
	Project   string `json:"project"`
	Title     string `json:"title,omitempty"`
	Worktree  *bool  `json:"worktree,omitempty"`
	Model     string `json:"model,omitempty"`
	Effort    string `json:"effort,omitempty"`
	PlanFirst bool   `json:"plan_first,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

// LoggedValues are a form's values under the answer's names, with
// permission_mode for the mode, as CorrectionValues has them. A nil field is
// a value that is not there: one the answer did not apply, or a session
// launched without it. Pointers, because an applied project of "" is an
// answer that named none and left the row where it was.
type LoggedValues struct {
	Project        *string `json:"project,omitempty"`
	Title          *string `json:"title,omitempty"`
	Worktree       *bool   `json:"worktree,omitempty"`
	Model          *string `json:"model,omitempty"`
	Effort         *string `json:"effort,omitempty"`
	PermissionMode *string `json:"permission_mode,omitempty"`
}

// AskReason is the part of a failure's reason an entry keeps: on one line,
// and its first 200 characters, marked when cut.
func AskReason(reason string) string {
	runes := []rune(strings.Join(strings.Fields(reason), " "))
	if len(runes) <= askReasonRunes {
		return string(runes)
	}
	return string(runes[:askReasonRunes]) + promptCutMark
}

// LoadSuggestionLog reads the log, oldest first. Like every state file it is
// loss-tolerant: a missing, unreadable or malformed file is no entries.
func LoadSuggestionLog(stateDir string) []LoggedAsk {
	if stateDir == "" {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(stateDir, suggestionLogFileName))
	if err != nil {
		return nil
	}
	var entries []LoggedAsk
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil
	}
	return entries
}

// SuggestionLogWriter writes one popup's entries into the log. The popup
// hands it the whole of its entries after every change, numbered in the order
// they were taken, and the writes run on goroutines of their own, in any
// order: the number is what stops an older list, written late, from putting
// back an ask's earlier state over its later one.
type SuggestionLogWriter struct {
	popup string

	mu sync.Mutex
	// newestRevision is the highest revision Save has been given.
	newestRevision int
}

// NewSuggestionLogWriter is a writer for a popup of its own.
func NewSuggestionLogWriter() *SuggestionLogWriter {
	return &SuggestionLogWriter{popup: rand.Text()}
}

// Save replaces this popup's entries in the log with asks, unless a revision
// at least as new has been given already. The entries are put in the order
// they were asked, since a popup's own come back at the end, so the file
// keeps the 200 asked last. It is written whole, atomically, with mode 0600
// (writeFileAtomic). A log that could not be read starts again from asks.
//
// Two popups saving at the same moment can lose one's change, as two creates
// can lose a correction (AppendCorrection): the log is loss-tolerant, and the
// lock here orders one popup's own writes, not the machine's.
//
// An empty stateDir writes nothing, as SaveState does.
func (w *SuggestionLogWriter) Save(stateDir string, revision int, asks []LoggedAsk) error {
	if stateDir == "" {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if revision <= w.newestRevision {
		return nil
	}
	w.newestRevision = revision
	isThisPopups := func(entry LoggedAsk) bool { return entry.Popup == w.popup }
	entries := slices.DeleteFunc(LoadSuggestionLog(stateDir), isThisPopups)
	for _, ask := range asks {
		ask.Popup = w.popup
		entries = append(entries, ask)
	}
	slices.SortStableFunc(entries, func(a, b LoggedAsk) int { return a.At.Compare(b.At) })
	if excess := len(entries) - maxLoggedAsks; excess > 0 {
		entries = entries[excess:]
	}
	encoded, err := json.Marshal(entries)
	if err != nil {
		return fmt.Errorf("save suggestion log: encode: %w", err)
	}
	if err := writeFileAtomic(filepath.Join(stateDir, suggestionLogFileName), encoded); err != nil {
		return fmt.Errorf("save suggestion log: %w", err)
	}
	return nil
}
