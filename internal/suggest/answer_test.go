package suggest

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestDecodeAnswer(t *testing.T) {
	full := Answer{
		Project: billingPath, Title: "export button", Worktree: ptr(false),
		Model: "opus", Effort: "high", PlanFirst: true, Reason: "export is its invoice page",
	}
	const fullJSON = `{"project": "` + billingPath + `", "title": "export button", "worktree": false,
		"model": "opus", "effort": "high", "plan_first": true, "reason": "export is its invoice page"}`
	for _, tc := range []struct {
		name, output string
		want         Answer
	}{
		{"every key", fullJSON, full},
		{"fenced", "```json\n" + fullJSON + "\n```\n", full},
		{"fenced with no language", "```\n" + fullJSON + "\n```", full},
		{"space around it", "\n\n" + fullJSON + "\n", full},
		{"no keys", `{}`, Answer{}},
		{"nulls", `{"project": null, "title": null, "worktree": null, "model": null, "effort": null, "plan_first": null, "reason": null}`, Answer{}},
		{"empty strings", `{"project": "", "title": "", "model": "", "effort": "", "reason": ""}`, Answer{}},
		{"a blank project", `{"project": "  "}`, Answer{}},
		{"wrong types", `{"title": 1, "worktree": "true", "model": ["opus"], "effort": {}, "plan_first": 1, "reason": false}`, Answer{}},
		{"unknown keys", `{"title": "x", "branch": "y", "confidence": 0.4}`, Answer{Title: "x"}},
		{"a key in another case is another key", `{"PROJECT": "/etc", "Plan_First": true}`, Answer{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := DecodeAnswer([]byte(tc.output))
			if err != nil {
				t.Fatalf("DecodeAnswer: %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("DecodeAnswer = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestDecodeAnswer_RefusesWhatIsNotOneObject(t *testing.T) {
	for _, output := range []string{
		"", "null", "[]", `"x"`, "7", "I would pick billing-web.", "```", "``````", "```json\n```",
		`{"title": "x"`, `{"title": "x"} {"title": "y"}`, `{"title": "x"} because`,
	} {
		if _, err := DecodeAnswer([]byte(output)); !errors.Is(err, ErrNotJSON) {
			t.Errorf("DecodeAnswer(%q) = %v, want ErrNotJSON", output, err)
		}
	}
}

// TestCleanReason: the reason is drawn inside quotation marks, after
// herdr-draft's own words, so it must not be able to close them, start a line
// or drive the terminal (suggest spec §9.5).
func TestCleanReason(t *testing.T) {
	var (
		rightToLeftOverride = string(rune(0x202E))
		zeroWidthSpace      = string(rune(0x200B))
		lineSeparator       = string(rune(0x2028))
		hangulFiller        = string(rune(0x3164))
		variationSelector   = string(rune(0xFE0F))
	)
	for _, tc := range []struct{ name, reason, want string }{
		{"plain", "export is its invoice page", "export is its invoice page"},
		{"its own quotation marks", `"export" is “its” «page»`, "'export' is 'its' 'page'"},
		{"every other mark that could close them", "〝a〞 ❝b❞ ״c״ ″d″ „e‟ ＂f＂ ‹g› 「h」", "'a' 'b' 'c' 'd' 'e' 'f' 'g' 'h'"},
		{"line breaks", "one\r\ntwo\n\nthree" + lineSeparator + "four", "one two three four"},
		{"an escape sequence", "red\x1b[31mtext\x07", "red[31mtext"},
		{"invisible formatting", "a" + rightToLeftOverride + "b" + zeroWidthSpace + "c" + hangulFiller + variationSelector + "d", "abcd"},
		{"nothing to draw", "\x1b\n" + zeroWidthSpace, ""},
		{"too long", strings.Repeat("é", maxReasonRunes+1), strings.Repeat("é", maxReasonRunes) + "…"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := cleanReason(tc.reason); got != tc.want {
				t.Errorf("cleanReason(%q) = %q, want %q", tc.reason, got, tc.want)
			}
		})
	}
	answer, err := DecodeAnswer([]byte(`{"reason": "say \"hi\"\n\u001b[2Jnow"}`))
	if err != nil || answer.Reason != "say 'hi' [2Jnow" {
		t.Errorf("DecodeAnswer's Reason = %q, %v; it is not cleaned", answer.Reason, err)
	}
}
