package suggest

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// TestQuestionOnTheWire pins the whole object, since it is both a documented
// format and everything that leaves the machine.
func TestQuestionOnTheWire(t *testing.T) {
	question := NewQuestion(
		OwnForm{
			Prompt: "if a < b && c, it breaks", Project: apiPath, AgentKind: claudeKind,
			Set: SetByHand{
				Project: apiPath, Title: "mine", Worktree: ptr(false), Model: "opus", Effort: "max", PermissionMode: "manual",
			},
		},
		Map{Preferences: "Small fixes: sonnet."},
		[]Project{{Path: apiPath, About: "the API", LastUsed: ptr("2026-12-05")}, {Path: scratchPath}},
	)
	got, err := question.encode()
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"version":1,"prompt":"if a < b && c, it breaks","prompt_cut":false,` +
		`"project":"` + apiPath + `","projects":[` +
		`{"path":"` + apiPath + `","about":"the API","last_used":"2026-12-05"},` +
		`{"path":"` + scratchPath + `","about":"","last_used":null}],` +
		`"preferences":"Small fixes: sonnet.","set":{"project":"` + apiPath + `","title":"mine",` +
		`"worktree":false,"model":"opus","effort":"max","permission_mode":"manual"},` +
		`"offers":{"model":["fable","opus","sonnet","haiku"],"effort":["low","medium","high","xhigh","max"]}}` + "\n"
	if string(got) != want {
		t.Errorf("the question is\n%s\nwant\n%s", got, want)
	}
}

func TestNewQuestion_NothingToOfferIsEmptyAndNotNull(t *testing.T) {
	encoded, err := NewQuestion(OwnForm{Prompt: "x", AgentKind: "codex"}, Map{}, nil).encode()
	if err != nil {
		t.Fatal(err)
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &keys); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{"projects": "[]", "set": "{}", "offers": "{}"} {
		if got := string(keys[key]); got != want {
			t.Errorf("%s = %s, want %s", key, got, want)
		}
	}
}

func TestNewQuestion_CutsALongPrompt(t *testing.T) {
	atTheLimit := strings.Repeat("é", maxPromptRunes)
	for _, tc := range []struct {
		prompt    string
		wantIsCut bool
	}{{atTheLimit, false}, {atTheLimit + "x", true}} {
		question := NewQuestion(OwnForm{Prompt: tc.prompt}, Map{}, nil)
		if question.Prompt != atTheLimit || question.PromptCut != tc.wantIsCut {
			t.Errorf("a prompt of %d runes: kept %d, prompt_cut %v", len([]rune(tc.prompt)), len([]rune(question.Prompt)), question.PromptCut)
		}
	}
}

// TestOffersForHoldsNoFullModelID: OffersFor is what CheckValues accepts, so
// this is what keeps a model id out of an answer's reach.
func TestOffersForHoldsNoFullModelID(t *testing.T) {
	offers := OffersFor(claudeKind)
	if want := []string{"fable", "opus", "sonnet", "haiku"}; !reflect.DeepEqual(offers.Model, want) {
		t.Errorf("offers.model = %v, want %v", offers.Model, want)
	}
	if got := OffersFor("codex"); !reflect.DeepEqual(got, Offers{}) {
		t.Errorf("codex offers %+v, want nothing", got)
	}
}
