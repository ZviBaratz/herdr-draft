package suggest

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/ZviBaratz/herdr-draft/internal/agentopts"
)

// QuestionVersion is the format's version, sent as `version`. It changes when
// a suggester written for the old format would misread the new one; a new key
// alone does not change it.
const QuestionVersion = 1

// maxPromptRunes is how much of the prompt is sent (suggest spec §6.1).
const maxPromptRunes = 8000

// Question is the whole of what a suggester is sent (suggest spec §6.1). It
// is also the whole of what leaves the machine: there are no account names,
// issues, space names or file contents in it.
type Question struct {
	Version int `json:"version"`
	// Prompt is the prompt, cut to maxPromptRunes; PromptCut says whether it
	// was.
	Prompt    string `json:"prompt"`
	PromptCut bool   `json:"prompt_cut"`
	// Project is the project of the user's own form. It can be a linked
	// worktree, which Projects lists as its repository.
	Project  string    `json:"project"`
	Projects []Project `json:"projects"`
	// Preferences is the map's own section, as written.
	Preferences string `json:"preferences"`
	// Set is advice to the model. What protects these values is CheckValues,
	// which does not read it.
	Set    SetByHand `json:"set"`
	Offers Offers    `json:"offers"`
}

// Project is one project a suggestion may choose.
type Project struct {
	// Path is the project's canonical path, and what an answer names it by.
	Path string `json:"path"`
	// About is the map's description, or "".
	About string `json:"about"`
	// LastUsed is the date of the last session created there, as
	// 2026-12-05, or nil when none is remembered.
	LastUsed *string `json:"last_used"`
}

// SetByHand is the values the user has changed by hand, under the answer's
// names (suggest spec §10.1). An option put back to the agent's own setting
// has no value to send, and is left out like one never touched.
type SetByHand struct {
	Project        string `json:"project,omitempty"`
	Title          string `json:"title,omitempty"`
	Worktree       *bool  `json:"worktree,omitempty"`
	Model          string `json:"model,omitempty"`
	Effort         string `json:"effort,omitempty"`
	PermissionMode string `json:"permission_mode,omitempty"`
}

// Offers is the models and efforts an answer may choose among. Both are empty
// for an agent kind with no options.
type Offers struct {
	Model  []string `json:"model,omitempty"`
	Effort []string `json:"effort,omitempty"`
}

// OffersFor is what kind offers, from agentopts' own declaration. A full model
// id, which the form accepts from a person, is not among them.
func OffersFor(kind string) Offers {
	var offers Offers
	for _, option := range agentopts.For(kind) {
		switch option.Name {
		case agentopts.ModelOption:
			offers.Model = choiceValues(option)
		case agentopts.EffortOption:
			offers.Effort = choiceValues(option)
		}
	}
	return offers
}

// choiceValues is the values option offers, in its own order.
func choiceValues(option agentopts.Option) []string {
	values := make([]string, 0, len(option.Choices))
	for _, choice := range option.Choices {
		values = append(values, choice.Value)
	}
	return values
}

// OwnForm is the part of the user's own form a question is built from: the
// form without any suggestion on it, so that one answer is never taken for
// the user's choice by the next (suggest spec §6.1).
type OwnForm struct {
	// Prompt is the prompt row's text, without the reaper's sentence.
	Prompt string
	// Project is the project row's directory, in its canonical spelling.
	Project   string
	AgentKind string
	Set       SetByHand
}

// NewQuestion builds the question for form. projects is ListProjects' answer
// and projectMap is LoadMap's.
func NewQuestion(form OwnForm, projectMap Map, projects []Project) Question {
	prompt, isCut := cutPrompt(form.Prompt)
	if projects == nil {
		projects = []Project{} // `[]` on the wire, never null
	}
	return Question{
		Version:     QuestionVersion,
		Prompt:      prompt,
		PromptCut:   isCut,
		Project:     form.Project,
		Projects:    projects,
		Preferences: projectMap.Preferences,
		Set:         form.Set,
		Offers:      OffersFor(form.AgentKind),
	}
}

// cutPrompt is the first maxPromptRunes of prompt, and whether any were left
// out.
func cutPrompt(prompt string) (cut string, isCut bool) {
	runes := []rune(prompt)
	if len(runes) <= maxPromptRunes {
		return prompt, false
	}
	return string(runes[:maxPromptRunes]), true
}

// encode is the question as a suggester reads it. `<`, `>` and `&` stay as
// they are: the escapes json.Marshal would write for them are for HTML, and
// would only make a prompt about code harder to read.
func (q Question) encode() ([]byte, error) {
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(q); err != nil {
		return nil, fmt.Errorf("could not write the question: %w", err)
	}
	return encoded.Bytes(), nil
}
