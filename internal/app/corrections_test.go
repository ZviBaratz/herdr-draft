package app

import (
	"strings"
	"testing"
	"time"

	"github.com/ZviBaratz/herdr-draft/internal/config"
	"github.com/ZviBaratz/herdr-draft/internal/form"
	"github.com/ZviBaratz/herdr-draft/internal/plan"
	"github.com/ZviBaratz/herdr-draft/internal/suggest"
)

// These pin #420's record of corrections (suggest spec §11, §15): a create
// that differs from what the last suggestion applied is recorded, and nothing
// else is.

// landedAnswer is a suggesting form on apiRepo with answer asked for and
// landed, as ⌃G lands it.
func landedAnswer(t *testing.T, answer suggest.Answer) Model {
	t.Helper()
	m := suggestingForm(t, &fakeSuggest{answers: []suggest.Answer{answer}})
	m, askCmd := askNow(t, m)
	return update(t, m, answerOf(t, askCmd))
}

// createdCorrections creates with the form as it stands, as a successful
// submit does, and returns the record.
func createdCorrections(t *testing.T, m Model) []config.Correction {
	t.Helper()
	m.submitInput = m.buildPlanInput()
	m.persistStateCmd()()
	return config.LoadCorrections(m.stateDir)
}

// oneCorrection fails the test unless the record holds exactly one entry,
// whose values are suggested and created.
func oneCorrection(t *testing.T, got []config.Correction, suggested, created config.CorrectionValues) {
	t.Helper()
	if len(got) != 1 {
		t.Fatalf("the record holds %d entries, want 1: %+v", len(got), got)
	}
	if !sameValues(got[0].Suggested, suggested) {
		t.Errorf("suggested = %s, want %s", describeValues(got[0].Suggested), describeValues(suggested))
	}
	if !sameValues(got[0].Created, created) {
		t.Errorf("created = %s, want %s", describeValues(got[0].Created), describeValues(created))
	}
	if got[0].PromptStart != "the export button" {
		t.Errorf("prompt_start = %q, want the prompt asked about", got[0].PromptStart)
	}
	if got[0].At.IsZero() {
		t.Error("the entry has no time")
	}
}

// sameValues compares two sets of values by what they point at.
func sameValues(a, b config.CorrectionValues) bool {
	return describeValues(a) == describeValues(b)
}

// describeValues spells values out, for comparing and for messages.
func describeValues(v config.CorrectionValues) string {
	var parts []string
	text := func(name string, value *string) {
		if value != nil {
			parts = append(parts, name+"="+*value)
		}
	}
	text("project", v.Project)
	text("title", v.Title)
	if v.Worktree != nil {
		parts = append(parts, map[bool]string{true: "worktree=on", false: "worktree=off"}[*v.Worktree])
	}
	text("model", v.Model)
	text("effort", v.Effort)
	text("permission_mode", v.PermissionMode)
	return "{" + strings.Join(parts, " ") + "}"
}

func TestCorrections_ASuggestionAcceptedAsItWasRecordsNothing(t *testing.T) {
	m := landedAnswer(t, planWeb)
	if !m.landing.active || m.dir.Value() != webRepo {
		t.Fatalf("setup: landing %v, project %q", m.landing.active, m.dir.Value())
	}
	if got := createdCorrections(t, m); len(got) != 0 {
		t.Errorf("recorded %+v", got)
	}
}

func TestCorrections_EachValueChangedIsRecorded(t *testing.T) {
	tests := []struct {
		name               string
		change             func(*testing.T, Model) Model
		suggested, created config.CorrectionValues
	}{
		{"the project", func(t *testing.T, m Model) Model {
			return answerAll(t, m, chooseProject(t, &m, apiRepo)...)
		}, config.CorrectionValues{Project: config.StringValue(webRepo)},
			config.CorrectionValues{Project: config.StringValue(apiRepo)}},
		{"the title", func(t *testing.T, m Model) Model {
			m.form.FocusByID("title")
			return typeInto(t, m, " now")
		}, config.CorrectionValues{Title: config.StringValue("Export button")},
			config.CorrectionValues{Title: config.StringValue("Export button now")}},
		{"the mode", func(t *testing.T, m Model) Model {
			return pressKeys(t, m, "options", keyDown, keyDown, keyRight)
		}, config.CorrectionValues{PermissionMode: config.StringValue("plan")}, config.CorrectionValues{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := tc.change(t, landedAnswer(t, planWeb))
			got := createdCorrections(t, m)
			created := tc.created
			if tc.name == "the mode" {
				// Whatever the next chip is, it is what the create used.
				created.PermissionMode = config.StringValue(mode(m))
				if mode(m) == "plan" {
					t.Fatal("setup: the mode did not move")
				}
			}
			oneCorrection(t, got, tc.suggested, created)
		})
	}
}

// TestCorrections_AnUndoneSuggestionIsEachValueChangedBack: undo counts as
// changing every value back, so the create records each one it differs in.
func TestCorrections_AnUndoneSuggestionIsEachValueChangedBack(t *testing.T) {
	m := landedAnswer(t, planWeb)
	ownMode := m.landing.replacedOptions[permissionModeOption]
	m, cmd := m.undoSuggestion()
	m = answerAll(t, m, cmd)
	m.form.FocusByID("title")
	m = typeInto(t, m, "mine")

	oneCorrection(t, createdCorrections(t, m),
		config.CorrectionValues{
			Project: config.StringValue(webRepo), Title: config.StringValue("Export button"),
			PermissionMode: config.StringValue("plan"),
		},
		config.CorrectionValues{
			Project: config.StringValue(apiRepo), Title: config.StringValue("mine"),
			PermissionMode: config.StringValue(ownMode),
		})
}

// TestCorrections_ABlankProjectThenChosenIsRecorded: the model named no
// project, and the user chose one (decision 15).
func TestCorrections_ABlankProjectThenChosenIsRecorded(t *testing.T) {
	m := landedAnswer(t, suggest.Answer{Title: "Export button"})
	if !m.landing.active || m.dir.Value() != apiRepo {
		t.Fatalf("setup: landing %v, project %q", m.landing.active, m.dir.Value())
	}
	m = answerAll(t, m, chooseProject(t, &m, webRepo)...)
	oneCorrection(t, createdCorrections(t, m),
		config.CorrectionValues{Project: config.StringValue("")},
		config.CorrectionValues{Project: config.StringValue(webRepo)})
}

// TestCorrections_ABlankProjectThatChangedNothingStillCounts: an answer with
// no project and nothing else to change lands nothing, and choosing a
// project after it is still the correction decision 15 names.
func TestCorrections_ABlankProjectThatChangedNothingStillCounts(t *testing.T) {
	m := suggestingForm(t, &fakeSuggest{answers: []suggest.Answer{{}}})
	m.form.FocusByID("title")
	m = typeInto(t, m, "mine")
	m, askCmd := askNow(t, m)
	m = update(t, m, answerOf(t, askCmd))
	if m.landing.active {
		t.Fatal("setup: an empty answer landed")
	}
	m = answerAll(t, m, chooseProject(t, &m, webRepo)...)
	oneCorrection(t, createdCorrections(t, m),
		config.CorrectionValues{Project: config.StringValue("")},
		config.CorrectionValues{Project: config.StringValue(webRepo)})
}

func TestCorrections_RecordNothingTheSuggestionDidNotApply(t *testing.T) {
	longTitle := strings.Repeat("export ", 10)
	tests := []struct {
		name   string
		answer suggest.Answer
		before func(*testing.T, Model) Model
		after  func(*testing.T, Model) Model
	}{
		{
			// The model named none, and the project stayed where it was.
			"a blank project, kept", suggest.Answer{Title: "Export button"}, nil, nil,
		},
		{
			// The project was the user's before the ask, so no answer was
			// going to move it, whatever it named.
			"a blank project over one chosen by hand", suggest.Answer{Title: "Export button"},
			func(t *testing.T, m Model) Model { return answerAll(t, m, chooseProject(t, &m, webRepo)...) },
			func(t *testing.T, m Model) Model { return answerAll(t, m, chooseProject(t, &m, apiRepo)...) },
		},
		{
			// webRepo's own default is a worktree, so the answer's matched
			// what moving there gave the toggle: it was not the suggestion's.
			"a kept default", suggest.Answer{Project: webRepo, Worktree: ptrBool(true)}, nil,
			func(t *testing.T, m Model) Model { return pressKeys(t, m, "worktree", keyRight) },
		},
		{
			// An effort the options row does not offer is dropped by the check.
			"a dropped value", suggest.Answer{Project: webRepo, Effort: "ultra"}, nil,
			func(t *testing.T, m Model) Model { return pressKeys(t, m, "options", keyDown, keyRight) },
		},
		{
			// The title row cuts what it is given, and the create used what it
			// showed.
			"a cut title", suggest.Answer{Project: webRepo, Title: longTitle}, nil, nil,
		},
		{
			// Options belong to the agent kind they were suggested for.
			"another agent's options", suggest.Answer{Project: webRepo, PlanFirst: true}, nil,
			func(t *testing.T, m Model) Model { return pressKeys(t, m, "agent", keyRight) },
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := suggestingForm(t, &fakeSuggest{answers: []suggest.Answer{tc.answer}})
			if tc.before != nil {
				m = tc.before(t, m)
			}
			m, askCmd := askNow(t, m)
			m = update(t, m, answerOf(t, askCmd))
			if !m.landing.active {
				t.Fatalf("setup: nothing landed, the footer says %q", m.form.FooterStatus())
			}
			if tc.after != nil {
				m = tc.after(t, m)
			}
			if got := createdCorrections(t, m); len(got) != 0 {
				t.Errorf("recorded %s -> %s", describeValues(got[0].Suggested), describeValues(got[0].Created))
			}
		})
	}
}

// TestCorrections_AClearedFormRecordsNothing: ⌃R⌃R leaves nothing to record
// (suggest spec §9.8).
func TestCorrections_AClearedFormRecordsNothing(t *testing.T) {
	m := landedAnswer(t, planWeb)
	next, _ := m.Update(form.ClearRequestedMsg{})
	m = next.(Model)
	if m.landing.active {
		t.Fatal("setup: the cleared form still has the suggestion")
	}
	m.form.FocusByID("title")
	m = typeInto(t, m, "mine")
	if got := createdCorrections(t, m); len(got) != 0 {
		t.Errorf("recorded %s -> %s", describeValues(got[0].Suggested), describeValues(got[0].Created))
	}
}

// TestCorrections_OnlyTheValuesThatDifferAreKept pins the comparison on its
// own: every applied value, one of them changed.
func TestCorrections_OnlyTheValuesThatDifferAreKept(t *testing.T) {
	applied := appliedSuggestion{
		promptStart: "fix it",
		project:     &appliedProject{suggested: webRepo, landedOn: webRepo},
		title:       config.StringValue("Fix it"),
		worktree:    ptrBool(true), worktreeKey: webRepo,
		optionsKind: "claude",
		options:     map[string]string{"model": "opus", "effort": "high"},
	}
	created := plan.Input{
		ProjectDir: webRepo, Title: "Fix it", UseWorktree: true, AgentKind: "claude",
		AgentOptions: map[string]string{"model": "opus", "effort": "low"},
	}
	got, isCorrected := applied.correction(created, webRepo, webRepo, time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC))
	if !isCorrected {
		t.Fatal("a changed effort was not a correction")
	}
	if describeValues(got.Suggested) != "{effort=high}" || describeValues(got.Created) != "{effort=low}" {
		t.Errorf("recorded %s -> %s", describeValues(got.Suggested), describeValues(got.Created))
	}

	created.AgentOptions["effort"] = "high"
	if _, isCorrected := applied.correction(created, webRepo, webRepo, time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)); isCorrected {
		t.Error("a create with every applied value was a correction")
	}
}

// TestCorrections_AToggleLeftBehindIsNotCorrected: the worktree choice was
// about the project it was applied in. Once the user moves the project by
// hand, the toggle is the new project's default, and nobody corrected it
// (suggest spec §10.2; review 1 of #420, S1). The project still is.
func TestCorrections_AToggleLeftBehindIsNotCorrected(t *testing.T) {
	m := landedAnswer(t, suggest.Answer{Title: "Export button", Worktree: ptrBool(true)})
	if !m.worktree.On() || !m.landing.worktreeApplied {
		t.Fatalf("setup: worktree %v, applied %v", m.worktree.On(), m.landing.worktreeApplied)
	}
	m = answerAll(t, m, chooseProject(t, &m, plainDir)...)
	if m.worktreeTouched || m.buildPlanInput().UseWorktree {
		t.Fatal("setup: the toggle was touched, or a plain directory takes a worktree")
	}
	oneCorrection(t, createdCorrections(t, m),
		config.CorrectionValues{Project: config.StringValue("")},
		config.CorrectionValues{Project: config.StringValue(plainDir)})
}

// TestCorrections_ATogglePutBackInItsProjectIsCorrected: the same toggle,
// turned back by hand in the project it was suggested for, is.
func TestCorrections_ATogglePutBackInItsProjectIsCorrected(t *testing.T) {
	m := landedAnswer(t, suggest.Answer{Title: "Export button", Worktree: ptrBool(true)})
	m = pressKeys(t, m, "worktree", keyRight)
	if m.worktree.On() {
		t.Fatal("setup: the toggle is still on")
	}
	oneCorrection(t, createdCorrections(t, m),
		config.CorrectionValues{Worktree: ptrBool(true)},
		config.CorrectionValues{Worktree: ptrBool(false)})
}

// TestCorrections_ALinkedCheckoutIsTheSameProject: a checkout of the
// suggested repository is that repository, as it is for the suggestion
// itself (suggest spec §7.1; review 1 of #420, S2). A move to a checkout of
// another repository is recorded under that repository, not the lane.
func TestCorrections_ALinkedCheckoutIsTheSameProject(t *testing.T) {
	m := landedOnGit(t, checkoutsGit(), planWeb)
	m = answerAll(t, m, chooseProject(t, &m, webLane)...)
	if m.rowProject() != webRepo {
		t.Fatalf("setup: the lane is named %q", m.rowProject())
	}
	if got := createdCorrections(t, m); len(got) != 0 {
		t.Errorf("recorded %s -> %s", describeValues(got[0].Suggested), describeValues(got[0].Created))
	}

	m = landedOnGit(t, checkoutsGit(), suggest.Answer{Title: "Export button"})
	m = answerAll(t, m, chooseProject(t, &m, webLane)...)
	oneCorrection(t, createdCorrections(t, m),
		config.CorrectionValues{Project: config.StringValue("")},
		config.CorrectionValues{Project: config.StringValue(webRepo)})
}

// checkoutsGit is suggestionGit with webLane a linked checkout of webRepo, and
// webSub a subdirectory of webRepo.
func checkoutsGit() *fakeGit {
	git := suggestionGit()
	git.repoRoots[webSub] = webRepo
	git.repoRoots[innerLane] = webRepo
	// As git answers: a primary checkout and its subdirectories have none.
	git.primary = map[string]string{webLane: webRepo, innerLane: webRepo}
	return git
}

// webSub is a subdirectory of webRepo, which a map may list as a project of
// its own.
const webSub = "/repo-web/admin"

// landedOnGit is landedAnswer over git.
func landedOnGit(t *testing.T, git *fakeGit, answer suggest.Answer) Model {
	t.Helper()
	fake := &fakeSuggest{answers: []suggest.Answer{answer}, listed: []suggest.Project{{Path: apiRepo}, {Path: webRepo}, {Path: webSub}}}
	setup := testSetup{Suggest: fake, Git: git}
	setup.Config.Suggest.Configured = true
	m := apiFormWith(t, setup)
	m.form.FocusByID("prompt")
	m = typeInto(t, m, "the export button")
	m, askCmd := askNow(t, m)
	return update(t, m, answerOf(t, askCmd))
}

// TestCorrections_ASubdirectoryIsAProjectOfItsOwn: a map may list two
// directories of one repository, and the suggester tells them apart, so the
// record does too (review 2 of #420, R2-1).
func TestCorrections_ASubdirectoryIsAProjectOfItsOwn(t *testing.T) {
	m := landedOnGit(t, checkoutsGit(), planWeb)
	m = answerAll(t, m, chooseProject(t, &m, webSub)...)
	oneCorrection(t, createdCorrections(t, m),
		config.CorrectionValues{Project: config.StringValue(webRepo)},
		config.CorrectionValues{Project: config.StringValue(webSub)})
}

// TestCorrections_AToggleIsNotRevivedByComingBack: moving away ends the
// applied toggle, and moving back applies the project's default again, which
// nobody corrected (review 2 of #420, R2-2).
func TestCorrections_AToggleIsNotRevivedByComingBack(t *testing.T) {
	m := landedAnswer(t, suggest.Answer{Title: "Export button", Worktree: ptrBool(true)})
	m = answerAll(t, m, chooseProject(t, &m, webRepo)...)
	m = answerAll(t, m, chooseProject(t, &m, apiRepo)...)
	if m.worktreeTouched || m.worktree.On() {
		t.Fatalf("setup: touched %v, on %v: want apiRepo's default, off", m.worktreeTouched, m.worktree.On())
	}
	if got := createdCorrections(t, m); len(got) != 0 {
		t.Errorf("recorded %s -> %s", describeValues(got[0].Suggested), describeValues(got[0].Created))
	}
}

// innerLane is a linked checkout of webRepo kept inside webRepo's own
// directory, as Claude Code keeps its worktrees.
const innerLane = "/repo-web/.claude/worktrees/fix"

// TestCorrections_ACheckoutInsideItsRepositoryIsThatRepository: where a
// linked checkout sits does not matter (review 3 of #420, R3-1).
func TestCorrections_ACheckoutInsideItsRepositoryIsThatRepository(t *testing.T) {
	m := landedOnGit(t, checkoutsGit(), planWeb)
	m = answerAll(t, m, chooseProject(t, &m, innerLane)...)
	if got := createdCorrections(t, m); len(got) != 0 {
		t.Errorf("recorded %s -> %s", describeValues(got[0].Suggested), describeValues(got[0].Created))
	}
}

// TestCorrections_AToggleFollowsItsRepository: in a sibling subdirectory of
// the same repository the toggle is still the suggestion's, so turning it
// there is a correction (review 3 of #420, R3-7).
func TestCorrections_AToggleFollowsItsRepository(t *testing.T) {
	m := landedOnGit(t, checkoutsGit(), suggest.Answer{Project: webRepo, Worktree: ptrBool(false)})
	m = answerAll(t, m, chooseProject(t, &m, webSub)...)
	if !m.worktreeIsSuggested() {
		t.Fatal("setup: the toggle is no longer the suggestion's in a subdirectory of its repository")
	}
	m = pressKeys(t, m, "worktree", keyRight)
	oneCorrection(t, createdCorrections(t, m),
		config.CorrectionValues{Project: config.StringValue(webRepo), Worktree: ptrBool(false)},
		config.CorrectionValues{Project: config.StringValue(webSub), Worktree: ptrBool(true)})
}
