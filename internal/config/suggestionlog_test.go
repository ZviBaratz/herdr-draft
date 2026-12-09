package config

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// loggedAt is an entry asked at minute past 10:00 on 2026-12-09.
func loggedAt(minute int, outcome AskOutcome) LoggedAsk {
	return LoggedAsk{
		At:          time.Date(2026, 12, 9, 10, minute, 0, 0, time.UTC),
		PromptStart: "the export button does nothing",
		Outcome:     outcome,
	}
}

// elapsed is a time from key to rows of ms milliseconds.
func elapsed(ms int64) *int64 { return &ms }

func TestSaveSuggestionLogReplacesOnlyItsOwnPopupsEntries(t *testing.T) {
	dir := t.TempDir()
	first, second := NewSuggestionLogWriter(), NewSuggestionLogWriter()
	if err := first.Save(dir, 1, []LoggedAsk{loggedAt(1, AskAsking)}); err != nil {
		t.Fatal(err)
	}
	if err := second.Save(dir, 1, []LoggedAsk{loggedAt(2, AskFailed)}); err != nil {
		t.Fatal(err)
	}
	landed := loggedAt(1, AskLanded)
	landed.ElapsedMS = elapsed(2210)
	if err := first.Save(dir, 2, []LoggedAsk{landed, loggedAt(3, AskAsking)}); err != nil {
		t.Fatal(err)
	}

	entries := LoadSuggestionLog(dir)
	var outcomes []string
	for _, entry := range entries {
		outcomes = append(outcomes, string(entry.Outcome))
	}
	// The first popup's entries came back at the end, and are put back in
	// the order they were asked.
	if got, want := strings.Join(outcomes, " "), "landed failed asking"; got != want {
		t.Fatalf("outcomes = %q, want %q: the other popup's entry kept, this one's replaced, in the order asked", got, want)
	}
	if entries[0].Popup == entries[1].Popup || entries[0].Popup != entries[2].Popup || entries[0].Popup == "" {
		t.Errorf("popups %q %q %q: want each entry stamped with its own popup", entries[0].Popup, entries[1].Popup, entries[2].Popup)
	}
	info, err := os.Stat(filepath.Join(dir, suggestionLogFileName))
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("mode = %o, want 0600", mode)
	}
}

// Writes run on goroutines of their own, in any order: one that lands after
// a newer one must not put the older entries back.
func TestSaveSuggestionLogNeverWritesAnOlderRevision(t *testing.T) {
	dir := t.TempDir()
	writer := NewSuggestionLogWriter()
	if err := writer.Save(dir, 2, []LoggedAsk{loggedAt(1, AskLanded)}); err != nil {
		t.Fatal(err)
	}
	if err := writer.Save(dir, 1, []LoggedAsk{loggedAt(1, AskAsking)}); err != nil {
		t.Fatal(err)
	}
	if entries := LoadSuggestionLog(dir); len(entries) != 1 || entries[0].Outcome != AskLanded {
		t.Errorf("entries = %+v, want the newer revision's", entries)
	}
}

func TestSaveSuggestionLogKeepsTheNewest200(t *testing.T) {
	dir := t.TempDir()
	for minute := range maxLoggedAsks + 5 {
		if err := NewSuggestionLogWriter().Save(dir, 1, []LoggedAsk{loggedAt(minute, AskFailed)}); err != nil {
			t.Fatal(err)
		}
	}
	entries := LoadSuggestionLog(dir)
	if len(entries) != maxLoggedAsks {
		t.Fatalf("the log holds %d entries, want %d", len(entries), maxLoggedAsks)
	}
	if first := entries[0].At; !first.Equal(loggedAt(5, AskFailed).At) {
		t.Errorf("the oldest kept is from %v, want the sixth written", first)
	}
}

func TestSaveSuggestionLogStartsAgainFromAMalformedFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, suggestionLogFileName), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if entries := LoadSuggestionLog(dir); entries != nil {
		t.Fatalf("a malformed log read as %+v", entries)
	}
	if err := NewSuggestionLogWriter().Save(dir, 1, []LoggedAsk{loggedAt(1, AskStopped)}); err != nil {
		t.Fatal(err)
	}
	if entries := LoadSuggestionLog(dir); len(entries) != 1 {
		t.Errorf("entries = %+v, want the one saved", entries)
	}
}

func TestSaveSuggestionLogWithNoStateDirWritesNothing(t *testing.T) {
	if err := NewSuggestionLogWriter().Save("", 1, []LoggedAsk{loggedAt(1, AskFailed)}); err != nil {
		t.Errorf("Save with no state directory = %v", err)
	}
}

func TestAskReasonIsOneLineAndCut(t *testing.T) {
	if got := AskReason("the model\n  is out"); got != "the model is out" {
		t.Errorf("AskReason = %q", got)
	}
	long := strings.Repeat("é", askReasonRunes+10)
	if got := AskReason(long); got != strings.Repeat("é", askReasonRunes)+promptCutMark {
		t.Errorf("a long reason kept %d runes", len([]rune(got)))
	}
}

// documentedTotalsCommand is the bash block of Cell 19 in
// docs/manual-smoke.md, as written there.
func documentedTotalsCommand(t *testing.T) string {
	t.Helper()
	const heading = "### Cell 19 — the suggestion log, and #421's totals"
	page := filepath.Join("..", "..", "docs", "manual-smoke.md")
	text, err := os.ReadFile(page)
	if err != nil {
		t.Fatal(err)
	}
	_, cell, hasHeading := strings.Cut(string(text), "\n"+heading+"\n")
	_, block, hasBlock := strings.Cut(cell, "```bash\n")
	block, _, isClosed := strings.Cut(block, "```")
	if !hasHeading || !hasBlock || !isClosed {
		t.Fatalf("%s has no bash block under %q -- if it moved, move this test with it", page, heading)
	}
	return block
}

// The log the totals command is tested on: a popup that created after a
// second ask, one whose answer named no project, one that failed and was
// closed while asking, one created in another project, one whose project was
// chosen by hand, and one created weeks before.
func totalsFixture() map[*SuggestionLogWriter][]LoggedAsk {
	secret := func(entry LoggedAsk, project string) LoggedAsk {
		entry.PromptStart = "a secret prompt"
		entry.Answered = &LoggedAnswer{Project: project, Title: "Secret title"}
		entry.Applied = LoggedValues{Project: StringValue(project), Title: StringValue("Secret title")}
		return entry
	}
	created := func(entry LoggedAsk, project string, verdict ProjectVerdict) LoggedAsk {
		entry.Created = LoggedValues{Project: StringValue(project), Title: StringValue("Secret title")}
		entry.ProjectVerdict = verdict
		return entry
	}
	timed := func(entry LoggedAsk, ms int64) LoggedAsk {
		entry.ElapsedMS = elapsed(ms)
		return entry
	}
	superseded := timed(secret(loggedAt(1, AskLanded), "/secret/first"), 1000)
	superseded.IsSuperseded = true
	weeksBefore := timed(secret(loggedAt(0, AskLanded), "/secret/old"), 9000)
	weeksBefore.At = time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	return map[*SuggestionLogWriter][]LoggedAsk{
		NewSuggestionLogWriter(): {superseded, created(timed(secret(loggedAt(2, AskLanded), "/secret/second"), 3000), "/secret/second", ProjectSuggested)},
		NewSuggestionLogWriter(): {created(timed(secret(loggedAt(3, AskLanded), ""), 2000), "/secret/third", ProjectBlank)},
		NewSuggestionLogWriter(): {timed(loggedAt(4, AskFailed), 500), loggedAt(5, AskAsking)},
		NewSuggestionLogWriter(): {created(timed(secret(loggedAt(6, AskUnchanged), "/secret/fourth"), 4000), "/secret/fifth", ProjectElsewhere)},
		NewSuggestionLogWriter(): {created(weeksBefore, "/secret/old", ProjectSuggested)},
		NewSuggestionLogWriter(): {created(timed(secret(loggedAt(7, AskLanded), "/secret/sixth"), 1500), "/secret/sixth", ProjectByHand)},
	}
}

// TestTheDocumentedTotalsCommand runs Cell 19's command, as written, on a
// log this package wrote: its keys are the ones the code writes, its counts
// are #421's, and it prints no prompt, title or project.
func TestTheDocumentedTotalsCommand(t *testing.T) {
	for _, tool := range []string{"bash", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("the command needs %s: %v", tool, err)
		}
	}
	stateHome := t.TempDir()
	stateDir := filepath.Join(stateHome, "herdr", "plugins", "zvibaratz.draft")
	for writer, asks := range totalsFixture() {
		if err := writer.Save(stateDir, 1, asks); err != nil {
			t.Fatal(err)
		}
	}
	command := documentedTotalsCommand(t)
	tests := []struct {
		name, command, want string
	}{
		{"every entry", command, `asks: 8 (asking 1, failed 1, landed 5, unchanged 1)
asks with a create: 5
  created in the suggested project: 2
  the answer named no project: 1
  created in another project: 1
  the project was chosen by hand: 1
count for the trial: 2 of 4, leaving out the projects chosen by hand
key to rows, middle of the 6 answers that landed: 2500 ms
`},
		{"since a day", strings.Replace(command, `--arg since ""`, `--arg since "2026-12-01"`, 1), `asks: 7 (asking 1, failed 1, landed 4, unchanged 1)
asks with a create: 4
  created in the suggested project: 1
  the answer named no project: 1
  created in another project: 1
  the project was chosen by hand: 1
count for the trial: 1 of 3, leaving out the projects chosen by hand
key to rows, middle of the 5 answers that landed: 2000 ms
`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.command == command && tt.name != "every entry" {
				t.Fatal("the block no longer reads --arg since \"\", so this case tests nothing")
			}
			run := exec.Command("bash", "-c", tt.command)
			run.Env = append(os.Environ(), "XDG_STATE_HOME="+stateHome)
			output, err := run.CombinedOutput()
			if err != nil {
				t.Fatalf("the command failed: %v\n%s", err, output)
			}
			if string(output) != tt.want {
				t.Errorf("the command printed\n%s\nwant\n%s", output, tt.want)
			}
			for _, private := range []string{"secret", "Secret", "export button"} {
				if strings.Contains(string(output), private) {
					t.Errorf("the command printed %q, from a prompt, title or project", private)
				}
			}
		})
	}
}
