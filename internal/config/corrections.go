package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// The record of corrections (suggest spec §11): each create that differed
// from what the last suggestion put on the form, kept on this machine so the
// map-projects skill can propose a better map from it. herdr-draft only
// appends to it; nothing in the popup reads it.

// suggestionsFileName is the record, under $HERDR_PLUGIN_STATE_DIR beside
// recents.json and projects.json.
const suggestionsFileName = "suggestions.json"

// maxCorrections is how many entries the record keeps, newest last. The
// oldest go first.
const maxCorrections = 100

// promptStartRunes is how much of the prompt an entry keeps: enough for the
// skill to tell what the work was, and no more of the user's text than that.
const promptStartRunes = 200

// promptCutMark ends a prompt start that was cut.
const promptCutMark = "…"

// Correction is one entry: the values a suggestion applied that the created
// session did not have, beside the values it had instead.
type Correction struct {
	At          time.Time        `json:"at"`
	PromptStart string           `json:"prompt_start"`
	Suggested   CorrectionValues `json:"suggested"`
	Created     CorrectionValues `json:"created"`
}

// CorrectionValues holds the values that differed, under the answer's names
// (docs/suggester.md), with permission_mode for the mode as the question's
// `set` names it. A nil field did not differ. Pointers, because a suggested
// project of "" is the model naming none, and is the most useful entry of
// all; omitempty on a plain string would drop it.
type CorrectionValues struct {
	Project        *string `json:"project,omitempty"`
	Title          *string `json:"title,omitempty"`
	Worktree       *bool   `json:"worktree,omitempty"`
	Model          *string `json:"model,omitempty"`
	Effort         *string `json:"effort,omitempty"`
	PermissionMode *string `json:"permission_mode,omitempty"`
}

// IsEmpty reports whether no value is set.
func (v CorrectionValues) IsEmpty() bool {
	return v == CorrectionValues{}
}

// StringValue returns a pointer to s, for a CorrectionValues field.
func StringValue(s string) *string { return &s }

// PromptStart is the part of prompt an entry keeps: its first 200
// characters, marked when cut.
func PromptStart(prompt string) string {
	runes := []rune(prompt)
	if len(runes) <= promptStartRunes {
		return prompt
	}
	return string(runes[:promptStartRunes]) + promptCutMark
}

// LoadCorrections reads the record, oldest first. Like every state file it
// is loss-tolerant: a missing, unreadable or malformed file is no entries.
func LoadCorrections(stateDir string) []Correction {
	if stateDir == "" {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(stateDir, suggestionsFileName))
	if err != nil {
		return nil
	}
	var entries []Correction
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil
	}
	return entries
}

// AppendCorrection adds c to the record and keeps the newest 100 entries.
// The file is written whole, atomically, with mode 0600 (writeFileAtomic),
// so a file that someone widened is narrowed again. A record that could not
// be read starts again from c: the old entries are lost, and nothing else.
//
// It reads, appends and writes with no lock, so two popups creating at the
// same moment can lose one entry. The record is loss-tolerant by design, and a
// lock would make a create wait on another popup for nothing more.
//
// An empty stateDir writes nothing, as SaveState does.
func AppendCorrection(stateDir string, c Correction) error {
	if stateDir == "" {
		return nil
	}
	entries := append(LoadCorrections(stateDir), c)
	if excess := len(entries) - maxCorrections; excess > 0 {
		entries = entries[excess:]
	}
	encoded, err := json.Marshal(entries)
	if err != nil {
		return fmt.Errorf("save corrections: encode: %w", err)
	}
	if err := writeFileAtomic(filepath.Join(stateDir, suggestionsFileName), encoded); err != nil {
		return fmt.Errorf("save corrections: %w", err)
	}
	return nil
}
