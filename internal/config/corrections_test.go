package config

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ZviBaratz/herdr-draft/internal/skill"
)

func correctionAt(minute int) Correction {
	project := "/home/you/src/billing-web"
	return Correction{
		At:          time.Date(2026, 12, 9, 10, minute, 0, 0, time.UTC),
		PromptStart: "the export button does nothing",
		Suggested:   CorrectionValues{Project: StringValue("/home/you/src/acme-api")},
		Created:     CorrectionValues{Project: &project},
	}
}

func TestAppendCorrectionWritesTheShapeTheSkillReads(t *testing.T) {
	dir := t.TempDir()
	effortSuggested, effortCreated := "high", "medium"
	c := correctionAt(14)
	c.Suggested.Effort, c.Created.Effort = &effortSuggested, &effortCreated
	if err := AppendCorrection(dir, c); err != nil {
		t.Fatalf("AppendCorrection: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "suggestions.json"))
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	// The skill is told this shape (map_projects_skill.md), so it is pinned
	// here byte for byte: a renamed key breaks the skill without breaking Go.
	want := `[{"at":"2026-12-09T10:14:00Z","prompt_start":"the export button does nothing",` +
		`"suggested":{"project":"/home/you/src/acme-api","effort":"high"},` +
		`"created":{"project":"/home/you/src/billing-web","effort":"medium"}}]`
	if string(raw) != want {
		t.Errorf("file =\n%s\nwant\n%s", raw, want)
	}
}

func TestABlankSuggestedProjectIsKept(t *testing.T) {
	// "" is the model naming no project (suggest spec §11), the most useful
	// correction there is, and must not vanish under omitempty.
	dir := t.TempDir()
	c := correctionAt(0)
	c.Suggested.Project = StringValue("")
	if err := AppendCorrection(dir, c); err != nil {
		t.Fatalf("AppendCorrection: %v", err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "suggestions.json"))
	if !strings.Contains(string(raw), `"suggested":{"project":""}`) {
		t.Errorf("blank project lost: %s", raw)
	}
	got := LoadCorrections(dir)
	if len(got) != 1 || got[0].Suggested.Project == nil || *got[0].Suggested.Project != "" {
		t.Errorf("LoadCorrections = %+v", got)
	}
}

func TestTheRecordKeepsTheLastHundredEntries(t *testing.T) {
	dir := t.TempDir()
	for i := range maxCorrections + 5 {
		c := correctionAt(0)
		c.PromptStart = string(rune('a'+i%26)) + strings.Repeat("x", i)
		if err := AppendCorrection(dir, c); err != nil {
			t.Fatalf("AppendCorrection %d: %v", i, err)
		}
	}
	got := LoadCorrections(dir)
	if len(got) != maxCorrections {
		t.Fatalf("len = %d, want %d", len(got), maxCorrections)
	}
	// The five oldest went; the newest is last.
	if want := strings.Repeat("x", 5); !strings.HasSuffix(got[0].PromptStart, want) || len(got[0].PromptStart) != 6 {
		t.Errorf("oldest kept = %q, want the sixth appended", got[0].PromptStart)
	}
	if n := len(got[len(got)-1].PromptStart); n != maxCorrections+5 {
		t.Errorf("newest kept has length %d, want %d", n, maxCorrections+5)
	}
}

func TestOnlyTheUserCanReadTheRecord(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "suggestions.json")
	// A file someone made readable is narrowed by the next write.
	if err := os.WriteFile(path, []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := AppendCorrection(dir, correctionAt(0)); err != nil {
		t.Fatalf("AppendCorrection: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("mode = %o, want 600", mode)
	}
}

func TestTheRecordIsLossTolerant(t *testing.T) {
	cases := map[string]string{
		"missing":   "",
		"corrupt":   "{not json",
		"an object": `{"at":"2026-12-09T10:00:00Z"}`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if content != "" {
				if err := os.WriteFile(filepath.Join(dir, "suggestions.json"), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if got := LoadCorrections(dir); len(got) != 0 {
				t.Errorf("LoadCorrections = %+v, want none", got)
			}
			// Deleting it, or breaking it, costs the old entries and nothing
			// else: the next correction starts the file again.
			if err := AppendCorrection(dir, correctionAt(1)); err != nil {
				t.Fatalf("AppendCorrection: %v", err)
			}
			if got := LoadCorrections(dir); len(got) != 1 {
				t.Errorf("after append: %d entries, want 1", len(got))
			}
		})
	}
}

func TestNoStateDirectoryRecordsNothing(t *testing.T) {
	if err := AppendCorrection("", correctionAt(0)); err != nil {
		t.Errorf("AppendCorrection(\"\") = %v, want nil", err)
	}
	if got := LoadCorrections(""); got != nil {
		t.Errorf("LoadCorrections(\"\") = %+v", got)
	}
}

func TestPromptStartKeepsTheFirstTwoHundredCharacters(t *testing.T) {
	short := "fix the login"
	if got := PromptStart(short); got != short {
		t.Errorf("PromptStart(%q) = %q", short, got)
	}
	// Characters, not bytes: a cut never splits a rune.
	long := strings.Repeat("é", promptStartRunes+10)
	got := PromptStart(long)
	if want := strings.Repeat("é", promptStartRunes) + "…"; got != want {
		t.Errorf("PromptStart(long) has %d runes, want %d and an ellipsis", len([]rune(got)), promptStartRunes)
	}
	exact := strings.Repeat("a", promptStartRunes)
	if got := PromptStart(exact); got != exact {
		t.Errorf("a prompt of exactly %d characters was cut", promptStartRunes)
	}
}

// TestTheMapSkillDescribesTheRecordAsItIs: the skill that reads the record
// tells the agent its shape, and the agent has nothing else to go by. Its
// example must decode into Correction with no key left over, and the keys it
// lists must be CorrectionValues' own.
func TestTheMapSkillDescribesTheRecordAsItIs(t *testing.T) {
	var printed strings.Builder
	exe := func() (string, error) { return "/opt/bin/herdr-draft", nil }
	if code := skill.Run([]string{"map-projects"}, &printed, io.Discard, exe, os.ReadFile, "1.2.3"); code != 0 {
		t.Fatalf("skill map-projects = %d", code)
	}
	doc := printed.String()

	example := regexp.MustCompile("(?s)```json\n(.*?)```").FindStringSubmatch(doc)
	if example == nil {
		t.Fatal("the map skill has no JSON example of the record")
	}
	decoder := json.NewDecoder(strings.NewReader(example[1]))
	decoder.DisallowUnknownFields()
	var entry Correction
	if err := decoder.Decode(&entry); err != nil {
		t.Errorf("the skill's example is not an entry: %v", err)
	}
	if entry.Suggested.Project == nil || entry.Created.Effort == nil || entry.PromptStart == "" || entry.At.IsZero() {
		t.Errorf("the example decoded to %+v: a key it uses was not read", entry)
	}

	var tags []string
	values := reflect.TypeFor[CorrectionValues]()
	for i := range values.NumField() {
		name, _, _ := strings.Cut(values.Field(i).Tag.Get("json"), ",")
		tags = append(tags, "`"+name+"`")
	}
	listed := strings.Join(tags[:len(tags)-1], ", ") + " and " + tags[len(tags)-1]
	if !strings.Contains(strings.Join(strings.Fields(doc), " "), "under "+listed+".") {
		t.Errorf("the map skill does not list the record's keys as %s", listed)
	}
}
