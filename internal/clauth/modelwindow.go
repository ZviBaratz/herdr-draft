package clauth

import (
	"slices"
	"strings"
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
