package suggest

import (
	"encoding/json"
	"strings"
	"unicode"
)

// Answer is what a suggester said, before any of it is checked (suggest spec
// §6.2). The zero value of a field means "leave that row alone": the key was
// missing, null, empty, or of the wrong type.
//
// Nothing here may reach a row except through CheckProject and CheckValues.
type Answer struct {
	// Project is the path the answer named, as it was written. Compare it
	// only through CanonicalProject.
	Project string
	Title   string
	// Worktree is nil unless the answer held a JSON boolean.
	Worktree  *bool
	Model     string
	Effort    string
	PlanFirst bool
	// Reason is already made safe to draw by cleanReason.
	Reason string
}

// codeFence opens and closes a fenced block of Markdown.
const codeFence = "```"

// DecodeAnswer reads a suggester's output: one JSON object, bare or alone in
// a Markdown code fence. Keys it does not know are ignored, which is where an
// answer's `account`, `branch` or `permission_mode` ends.
//
// A key of the wrong type is read as missing, because §7.2 applies a value
// only when it has the right one and says nothing otherwise. `project` is the
// exception: anything but a string there is still an attempt to name one, so
// it is kept as the text it was and fails CheckProject.
func DecodeAnswer(output []byte) (Answer, error) {
	var keys map[string]json.RawMessage
	err := json.Unmarshal([]byte(withoutCodeFence(string(output))), &keys)
	isObject := err == nil && keys != nil // a bare `null` decodes to a nil map
	if !isObject {
		return Answer{}, ErrNotJSON
	}

	answer := Answer{
		Project: projectText(keys["project"]),
		Title:   stringOrEmpty(keys["title"]),
		Model:   stringOrEmpty(keys["model"]),
		Effort:  stringOrEmpty(keys["effort"]),
		Reason:  cleanReason(stringOrEmpty(keys["reason"])),
	}
	answer.Worktree = boolOrNil(keys["worktree"])
	planFirst := boolOrNil(keys["plan_first"])
	answer.PlanFirst = planFirst != nil && *planFirst
	return answer, nil
}

// withoutCodeFence returns the inside of text when text is one fenced block,
// and text itself otherwise.
func withoutCodeFence(text string) string {
	trimmed := strings.TrimSpace(text)
	afterOpening, opens := strings.CutPrefix(trimmed, codeFence)
	inside, closes := strings.CutSuffix(afterOpening, codeFence)
	if !opens || !closes {
		return trimmed
	}
	// The opening line may name a language: ```json.
	objectStart := strings.IndexByte(inside, '{')
	if objectStart < 0 {
		return inside
	}
	return inside[objectStart:]
}

// stringOrEmpty is the JSON string in raw, or "" when raw is anything else.
func stringOrEmpty(raw json.RawMessage) string {
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return ""
	}
	return text
}

// boolOrNil is the JSON boolean in raw, or nil when raw is anything else,
// null included.
func boolOrNil(raw json.RawMessage) *bool {
	var value *bool
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil
	}
	return value
}

// projectText is the project raw names: "" for a missing key, null or a blank
// string, the string itself, or the raw JSON of anything else, which is no
// path and so is on no list.
func projectText(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var path string
	if err := json.Unmarshal(raw, &path); err != nil {
		return string(raw)
	}
	return strings.TrimSpace(path)
}

// maxReasonRunes bounds a text from outside that is drawn on one line. The
// line is cut to the popup's width anyway; this keeps a paragraph, or a
// traceback, out of the program's memory of it.
const maxReasonRunes = 300

// lookLikeQuotes are marks that read as a double quotation mark without being
// one to Unicode: the double prime, the Hebrew gershayim, and the two
// ornaments.
const lookLikeQuotes = "″״❝❞"

// cleanReason makes the model's reason safe to draw between quotation marks
// (suggest spec §9.5): cleanLine, with every quotation mark made a plain
// single one, so that it cannot close the quotation and go on in
// herdr-draft's own voice.
func cleanReason(reason string) string {
	singleQuoted := strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Quotation_Mark, r) || strings.ContainsRune(lookLikeQuotes, r) {
			return '\''
		}
		return r
	}, reason)
	return cleanLine(singleQuoted)
}

// cleanLine makes text from outside this program safe to draw on one line:
// visibleLine, cut to maxReasonRunes.
func cleanLine(text string) string {
	line := visibleLine(text)
	if runes := []rune(line); len(runes) > maxReasonRunes {
		return string(runes[:maxReasonRunes]) + "…"
	}
	return line
}

// visibleLine is text on one line with nothing in it that cannot be seen.
// Control and invisible characters go: an escape sequence would drive the
// terminal, and a direction override would reorder the words around it. Every
// run of white space becomes one space.
func visibleLine(text string) string {
	visible := strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r), unicode.In(r, invisible...), r == unicode.ReplacementChar:
			return -1
		default:
			return r
		}
	}, text)
	return strings.Join(strings.Fields(visible), " ")
}

// invisible is the characters Unicode gives no appearance of their own:
// formatting ones, variation selectors, and the fillers and joiners that are
// none of those but that a program is told to draw as nothing.
var invisible = []*unicode.RangeTable{
	unicode.Cf, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point,
}
