package clauth

import (
	"slices"
	"strings"
	"time"
)

// perModelWindowPrefix opens every per-model weekly window label clauth
// builds: `7d ` and the model's display name, lowercased
// (https://github.com/uwuclxdy/clauth/blob/v0.15.2/src/usage/fetch.rs#L778,
// unchanged at v0.16.0). clauth's own documentation calls window labels
// "opaque display strings, never keys to switch on", and spells its example
// `7d Opus` (https://github.com/uwuclxdy/clauth/blob/v0.15.2/wiki/Daemon.md#L158),
// which is why ModelWindowLabel reads a label narrowly, compares it without
// regard to case, and answers "" whenever it cannot tell.
const perModelWindowPrefix = "7d "

// modelIDVendorWord is the first word of every full Claude model id
// (`claude-fable-5-2`). It is never matched: a label that began with it would
// govern every model there is.
const modelIDVendorWord = "claude"

// modelContextSuffixStart opens the suffix a model may carry to choose a
// context size, `opus[1m]`. The window is the model's, whatever the context.
const modelContextSuffixStart = "["

// ModelWindowLabel is the label of the usage window that applies to model
// alone (#385), as clauth spells it: `7d fable` for a `fable` session.
//
// A label applies to model when it is `7d ` followed by a first word equal
// to a whole word of the model -- the model lowercased, a `[...]` suffix
// dropped, split on `-` -- so an alias (`fable`) and a full id
// (`claude-fable-5-2`) both find `7d fable`, and `fablex` finds nothing.
// Only the label's first word is compared, so `7d opus 5` is not a
// `claude-sonnet-5` session's for sharing a version with it. Case is ignored:
// clauth lowercases its labels today, but its own documentation spells the
// example `7d Opus`.
//
// A configured account picker answers this question for itself, as
// `usage.model_window` (docs/account-picker.md), by whatever rule it has. So
// the `auto` entry can name a window this does not.
//
// It answers "" when it cannot tell: no model, a degraded status, no label
// that applies, or more than one distinct label that does (`7d opus` and
// `7d opus 4`). A model with no window of its own has none to show; the
// shared windows are the ones that govern it.
func ModelWindowLabel(status Status, model string) string {
	if status.Degraded {
		return ""
	}
	modelWords := modelNameWords(model)
	if len(modelWords) == 0 {
		return ""
	}
	matchedLabel := ""
	for _, profile := range status.Profiles {
		for _, window := range profile.Windows {
			if !labelAppliesToModel(window.Label, modelWords) {
				continue
			}
			if matchedLabel != "" && window.Label != matchedLabel {
				return ""
			}
			matchedLabel = window.Label
		}
	}
	return matchedLabel
}

// IsModelOfFamily reports whether model belongs to family, an alias such as
// `opus`: whether family is a whole word of the model's name, by the rule
// ModelWindowLabel matches a label with. So `opus`, `opus[1m]` and
// `claude-opus-5[1m]` are all of the family `opus`, and `opusplan` is not. A
// model or a family that names nothing belongs to nothing.
func IsModelOfFamily(model, family string) bool {
	return slices.Contains(modelNameWords(model), strings.ToLower(family))
}

// modelNameWords is model as the words a window label or a family is matched
// against: lowercased, without a context suffix, split on `-`, and without
// the vendor word or an empty word.
func modelNameWords(model string) []string {
	base, _, _ := strings.Cut(strings.ToLower(model), modelContextSuffixStart)
	var words []string
	for word := range strings.SplitSeq(base, "-") {
		if word == "" || word == modelIDVendorWord {
			continue
		}
		words = append(words, word)
	}
	return words
}

// labelAppliesToModel reports whether label is a per-model weekly window
// whose first word is one of modelWords.
func labelAppliesToModel(label string, modelWords []string) bool {
	rest, isPerModel := strings.CutPrefix(strings.ToLower(label), perModelWindowPrefix)
	if !isPerModel {
		return false
	}
	labelModelWord, _, _ := strings.Cut(rest, " ")
	if labelModelWord == "" {
		return false
	}
	return slices.Contains(modelWords, labelModelWord)
}

// IsCurrentAt reports whether w's figure describes the window running at
// now: its reset time has not passed. A window with no reset time is current,
// because clauth reports none for a window nothing has been used in yet. One
// whose reset time has passed keeps the figure it ended on, which says nothing
// about what a session is about to meet.
func (w Window) IsCurrentAt(now time.Time) bool {
	return w.ResetsAt == nil || w.ResetsAt.After(now)
}

// ModelWindowOf is p's usage window for model alone, by the rule
// ModelWindowLabel matches a label with, and false when p reports none or
// more than one distinct label applies.
func ModelWindowOf(p Profile, model string) (Window, bool) {
	modelWords := modelNameWords(model)
	var matched *Window
	for i, window := range p.Windows {
		if !labelAppliesToModel(window.Label, modelWords) {
			continue
		}
		if matched != nil && window.Label != matched.Label {
			return Window{}, false
		}
		matched = &p.Windows[i]
	}
	if matched == nil {
		return Window{}, false
	}
	return *matched, true
}

// WindowsLimiting is the windows of p that limit a session on model: every
// window all models share, and the model's own. Another model's window is
// left out, since a session on this one can still run there. With no model,
// only the shared windows are known to apply.
func WindowsLimiting(p Profile, model string) []Window {
	modelWords := modelNameWords(model)
	var limiting []Window
	for _, window := range p.Windows {
		if isPerModelLabel(window.Label) && !labelAppliesToModel(window.Label, modelWords) {
			continue
		}
		limiting = append(limiting, window)
	}
	return limiting
}

// isPerModelLabel reports whether label is a per-model weekly window's: `7d `
// followed by a model's name.
func isPerModelLabel(label string) bool {
	rest, hasPrefix := strings.CutPrefix(strings.ToLower(label), perModelWindowPrefix)
	return hasPrefix && strings.TrimSpace(rest) != ""
}
