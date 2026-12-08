package suggest

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ZviBaratz/herdr-draft/internal/agentopts"
	"github.com/ZviBaratz/herdr-draft/internal/config"
)

// documentedBlock is the first fenced block of language under heading in
// docs/suggester.md. It reads the live page, as internal/picker's test reads
// docs/account-picker.md: the page is all a stranger writing a suggester has,
// so an example the code would not accept is a wrong contract.
func documentedBlock(t *testing.T, heading, language string) string {
	t.Helper()
	page := filepath.Join("..", "..", "docs", "suggester.md")
	text, err := os.ReadFile(page)
	if err != nil {
		t.Fatal(err)
	}
	_, section, hasHeading := strings.Cut(string(text), "\n"+heading+"\n")
	_, block, hasBlock := strings.Cut(section, codeFence+language+"\n")
	block, _, isClosed := strings.Cut(block, codeFence)
	if !hasHeading || !hasBlock || !isClosed {
		t.Fatalf("%s has no %s block under %q -- if it moved, move this test with it", page, language, heading)
	}
	return block
}

func documentedQuestion(t *testing.T) Question {
	t.Helper()
	decoder := json.NewDecoder(strings.NewReader(documentedBlock(t, "### The question", "json")))
	decoder.DisallowUnknownFields()
	var question Question
	if err := decoder.Decode(&question); err != nil {
		t.Fatalf("the documented question is not one: %v", err)
	}
	return question
}

// TestTheDocumentedQuestionIsTheOneSent: the page's example, read and written
// again, is the same object, so it has every key and no other. Its version
// and its offers are the real ones.
func TestTheDocumentedQuestionIsTheOneSent(t *testing.T) {
	question := documentedQuestion(t)
	encoded, err := question.encode()
	if err != nil {
		t.Fatal(err)
	}
	var documented bytes.Buffer
	if err := json.Compact(&documented, []byte(documentedBlock(t, "### The question", "json"))); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(encoded)); got != documented.String() {
		t.Errorf("the code writes\n%s\nand the page shows\n%s", got, documented.String())
	}
	if question.Version != QuestionVersion || !reflect.DeepEqual(question.Offers, OffersFor(claudeKind)) {
		t.Errorf("the page's version or offers are not the ones sent: %d, %+v", question.Version, question.Offers)
	}
}

// TestTheDocumentedAnswerIsApplied: every value of the page's answer passes
// the checks, given the page's question.
func TestTheDocumentedAnswerIsApplied(t *testing.T) {
	question := documentedQuestion(t)
	answer, err := DecodeAnswer([]byte(documentedBlock(t, "### The answer", "json")))
	if err != nil {
		t.Fatal(err)
	}
	own := Place{Path: question.Project}
	moveTo, err := CheckProject(ProjectFacts{Named: CanonicalProject(answer), Own: own, Listed: question.Projects})
	if err != nil || moveTo != billingPath {
		t.Fatalf("CheckProject = %q, %v; want %q", moveTo, err, billingPath)
	}
	landing := Landing{Project: Place{Path: moveTo}, IsGitRepository: true, AgentKind: claudeKind}
	got := CheckValues(answer, moveTo, Asked{Project: own, AgentKind: claudeKind}, landing)
	want := Values{
		Title: "export button second click", Worktree: ptr(true),
		Options: agentopts.Values{"model": "opus", "effort": "high", "permission_mode": "plan"},
	}
	if !reflect.DeepEqual(got, want) || answer.Reason == "" {
		t.Errorf("CheckValues = %+v, want %+v (reason %q)", got, want, answer.Reason)
	}
}

// TestTheDocumentedSuggesterRuns extracts the page's script and runs it as
// `[suggest] command`.
func TestTheDocumentedSuggesterRuns(t *testing.T) {
	if _, err := exec.LookPath("jq"); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("the documented example needs jq, and CI has to run it")
		}
		t.Skip("the documented example needs jq")
	}
	script := documentedBlock(t, "### An example", "sh")
	if !strings.HasPrefix(script, "#!/bin/sh\n") {
		t.Fatalf("the example does not start with a shebang:\n%s", script)
	}
	path := filepath.Join(t.TempDir(), "my-suggester")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	suggester := mustNew(t, commandConfig(path), realDir(t), "")

	for _, tc := range []struct{ prompt, wantProject string }{
		{"fix the export in Billing-Web", billingPath},
		{"review the open PRs", ""},
		{"move the invoices from acme-api to billing-web", ""},
	} {
		question := documentedQuestion(t)
		question.Prompt = tc.prompt
		answer, err := suggester.Suggest(context.Background(), question)
		if err != nil || answer.Project != tc.wantProject {
			t.Errorf("%q: Suggest = %+v, %v; want the project %q", tc.prompt, answer, err, tc.wantProject)
		}
	}
}

func TestTheDocumentedSettingsAndMapLoad(t *testing.T) {
	configDir := t.TempDir()
	// The commented lines are part of the example too.
	settings := strings.ReplaceAll(documentedBlock(t, "## Settings", "toml"), "\n# ", "\n")
	for name, text := range map[string]string{
		"config.toml": settings,
		MapFileName:   documentedBlock(t, "## Your projects: `projects.md`", "markdown"),
	} {
		if err := os.WriteFile(filepath.Join(configDir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := config.Load(configDir)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Suggest; !got.Configured || got.OnTab || got.AccountDir == "" || len(got.Command) != 1 {
		t.Errorf("the documented [suggest] loads as %+v", got)
	}
	projectMap, err := LoadMap(configDir)
	if err != nil || len(projectMap.Projects) != 2 || projectMap.Preferences == "" {
		t.Errorf("the documented projects.md loads as %+v, %v", projectMap, err)
	}
}
