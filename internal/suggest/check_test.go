package suggest

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ZviBaratz/herdr-draft/internal/agentopts"
	"github.com/ZviBaratz/herdr-draft/internal/plan"
)

const (
	claudeKind = "claude"

	apiPath      = "/home/you/src/acme-api"
	billingPath  = "/home/you/src/billing-web"
	scratchPath  = "/home/you/src/scratch"
	apiWorktree  = "/home/you/.herdr/worktrees/acme-api/fix-login"
	unlistedPath = "/home/you/secrets"
)

func listed(paths ...string) []Project {
	projects := make([]Project, 0, len(paths))
	for _, path := range paths {
		projects = append(projects, Project{Path: path})
	}
	return projects
}

// TestCheckProject is suggest spec §7.1's table, and the three sentences
// around it.
func TestCheckProject(t *testing.T) {
	everyProject := listed(apiPath, billingPath)
	for _, tc := range []struct {
		name    string
		facts   ProjectFacts
		want    string
		wantErr error
	}{
		{"names nothing", ProjectFacts{Own: Place{Path: apiPath}, Listed: everyProject}, "", nil},
		{"names your own project", ProjectFacts{Named: apiPath, Own: Place{Path: apiPath}, Listed: everyProject}, "", nil},
		{"names the repository your checkout is a worktree of",
			ProjectFacts{Named: apiPath, Own: Place{Path: apiWorktree, LinkedFrom: apiPath}, Listed: everyProject}, "", nil},
		{"names your worktree itself, which no list holds",
			ProjectFacts{Named: apiWorktree, Own: Place{Path: apiWorktree, LinkedFrom: apiPath}, Listed: everyProject}, "", nil},
		{"names another listed project", ProjectFacts{Named: billingPath, Own: Place{Path: apiPath}, Listed: everyProject}, billingPath, nil},
		{"names another listed project from a worktree",
			ProjectFacts{Named: billingPath, Own: Place{Path: apiWorktree, LinkedFrom: apiPath}, Listed: everyProject}, billingPath, nil},
		{"names a path on no list", ProjectFacts{Named: unlistedPath, Own: Place{Path: apiPath}, Listed: everyProject}, "", ErrUnlistedProject},
		{"names a directory inside a listed project",
			ProjectFacts{Named: billingPath + "/docs", Own: Place{Path: apiPath}, Listed: everyProject}, "", ErrUnlistedProject},
		{"names a project when the list is empty", ProjectFacts{Named: billingPath, Own: Place{Path: apiPath}}, "", ErrUnlistedProject},

		{"you chose the project, and it names another",
			ProjectFacts{Named: billingPath, IsChosenByHand: true, Own: Place{Path: apiPath}, Listed: everyProject}, "", nil},
		{"you chose the project, and it invents one",
			ProjectFacts{Named: unlistedPath, IsChosenByHand: true, Own: Place{Path: apiPath}, Listed: everyProject}, "", nil},
		{"a form with no project, and it names none", ProjectFacts{Listed: everyProject}, "", nil},
		{"a form with no project, and it names one", ProjectFacts{Named: billingPath, Listed: everyProject}, billingPath, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := CheckProject(tc.facts)
			if got != tc.want || !errors.Is(err, tc.wantErr) {
				t.Errorf("CheckProject = %q, %v; want %q, %v", got, err, tc.want, tc.wantErr)
			}
		})
	}
}

// TestCanonicalProject: an answer is compared by canonical path, so another
// spelling of a listed project is that project, and a relative one is none.
func TestCanonicalProject(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	project := filepath.Join(home, "src", "api")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(project, filepath.Join(home, "api-link")); err != nil {
		t.Fatal(err)
	}
	t.Chdir(filepath.Join(home, "src"))

	for _, tc := range []struct{ name, written, want string }{
		{"the path itself", project, project},
		{"a trailing slash", project + "/", project},
		{"from ~", "~/src/api", project},
		{"through a symlink", filepath.Join(home, "api-link"), project},
		{"nothing", "", ""},
		{"a relative path that would resolve from here", "api", "api"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := CanonicalProject(Answer{Project: tc.written}); got != tc.want {
				t.Errorf("CanonicalProject(%q) = %q, want %q", tc.written, got, tc.want)
			}
		})
	}
}

// fullAnswer asks for every value an answer can carry.
func fullAnswer() Answer {
	return Answer{Title: "export button", Worktree: ptr(true), Model: "opus", Effort: "high", PlanFirst: true}
}

func ptr[T any](value T) *T { return &value }

// askedAboutAPI and landingInAPI are the plainest case: a git repository,
// claude, nothing configured and nothing changed by hand.
func askedAboutAPI() Asked { return Asked{Project: Place{Path: apiPath}, AgentKind: claudeKind} }

func landingInAPI() Landing {
	return Landing{Project: Place{Path: apiPath}, IsGitRepository: true, AgentKind: claudeKind}
}

func TestCheckValues_AppliesWhatItIsGiven(t *testing.T) {
	got := CheckValues(fullAnswer(), "", askedAboutAPI(), landingInAPI())
	want := Values{
		Title:    "export button",
		Worktree: ptr(true),
		Options:  agentopts.Values{"model": "opus", "effort": "high", "permission_mode": "plan"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("CheckValues = %+v, want %+v", got, want)
	}
}

// TestCheckValues_LeavesWhatYouChanged: each value changed by hand is the one
// left out, and the only one.
func TestCheckValues_LeavesWhatYouChanged(t *testing.T) {
	all := CheckValues(fullAnswer(), "", askedAboutAPI(), landingInAPI())
	without := func(name string) agentopts.Values {
		options := agentopts.Values{}
		for option, value := range all.Options {
			if option != name {
				options[option] = value
			}
		}
		return options
	}
	for _, tc := range []struct {
		name   string
		byHand ByHand
		want   Values
	}{
		{"title", ByHand{Title: true}, Values{Worktree: all.Worktree, Options: all.Options}},
		{"worktree", ByHand{Worktree: true}, Values{Title: all.Title, Options: all.Options}},
		{"model", ByHand{Model: true}, Values{Title: all.Title, Worktree: all.Worktree, Options: without("model")}},
		{"effort", ByHand{Effort: true}, Values{Title: all.Title, Worktree: all.Worktree, Options: without("effort")}},
		{"mode", ByHand{PermissionMode: true}, Values{Title: all.Title, Worktree: all.Worktree, Options: without("permission_mode")}},
		{"everything", ByHand{true, true, true, true, true}, Values{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			landing := landingInAPI()
			landing.ByHand = tc.byHand
			if got := CheckValues(fullAnswer(), "", askedAboutAPI(), landing); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("CheckValues = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestCheckValues_Title(t *testing.T) {
	tooLong := strings.Repeat("é", plan.TitleMaxRunes+5)
	for _, tc := range []struct{ name, title, want string }{
		{"plain", "export button", "export button"},
		{"nothing", "", ""},
		{"spaces alone", "  \n ", ""},
		{"control characters alone", "\x1b\x07", ""},
		{"an escape sequence", "fix\x1b[31m it", "fix[31m it"},
		{"a line break", "fix\nit", "fix it"},
		{"space around it", " fix it\n", "fix it"},
		{"a character nobody can see", string(rune(0x200B)), ""},
		{"a direction override", "a" + string(rune(0x202E)) + "b", "ab"},
		{"a line separator", "a" + string(rune(0x2028)) + "b", "a b"},
		{"too long", tooLong, strings.Repeat("é", plan.TitleMaxRunes)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := CheckValues(Answer{Title: tc.title}, "", askedAboutAPI(), landingInAPI()).Title; got != tc.want {
				t.Errorf("Title = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestCheckValues_WorktreeBelongsToItsProject: the choice is applied only
// where the session ends up in the project it was made for.
func TestCheckValues_WorktreeBelongsToItsProject(t *testing.T) {
	api := Place{Path: apiPath}
	apiLinked := Place{Path: apiWorktree, LinkedFrom: apiPath}
	billing := Place{Path: billingPath}
	for _, tc := range []struct {
		name        string
		named       string
		asked       Place
		landed      Place
		isGit       bool
		wantApplied bool
	}{
		{"it names none, and the project is still the one asked about", "", api, api, true, true},
		{"it names none, and you moved the project during the wait", "", api, billing, true, false},
		{"it names the project the session moved to", billingPath, api, billing, true, true},
		{"it names one, and you moved the project elsewhere", billingPath, api, Place{Path: scratchPath}, true, false},
		{"it names one, and you keep your own", billingPath, api, api, true, false},
		{"it names the repository of your worktree", apiPath, apiLinked, apiLinked, true, true},
		{"it names your worktree itself", apiWorktree, apiLinked, apiLinked, true, true},
		{"it names your worktree, and you moved to its repository", apiWorktree, apiLinked, api, true, true},
		{"it names none, and you moved from the worktree to its repository", "", apiLinked, api, true, true},
		{"it names none, and you moved from the repository to its worktree", "", api, apiLinked, true, true},
		{"the project is not a git repository", "", api, api, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			asked := Asked{Project: tc.asked, AgentKind: claudeKind}
			landing := Landing{Project: tc.landed, IsGitRepository: tc.isGit, AgentKind: claudeKind}
			for _, choice := range []bool{true, false} {
				got := CheckValues(Answer{Worktree: &choice}, tc.named, asked, landing).Worktree
				if isApplied := got != nil; isApplied != tc.wantApplied {
					t.Fatalf("worktree %v applied = %v, want %v", choice, isApplied, tc.wantApplied)
				}
				if got != nil && *got != choice {
					t.Errorf("Worktree = %v, want %v", *got, choice)
				}
			}
		})
	}
}

// TestCheckValues_PlanFirst is §7.3's mode table, with each mode coming from
// the options row and from [agents.extra_args].
func TestCheckValues_PlanFirst(t *testing.T) {
	const modeFlag = "--permission-mode"
	for _, tc := range []struct {
		mode      string
		wantsPlan bool
	}{
		{"auto", true},
		{"acceptEdits", true},
		{"plan", false},
		{"manual", false},
		{"", true},
	} {
		t.Run("row "+tc.mode, func(t *testing.T) {
			landing := landingInAPI()
			if tc.mode != "" {
				landing.Options = agentopts.Values{permissionModeOption: tc.mode}
			}
			assertPlanFirst(t, landing, tc.wantsPlan)
		})
		t.Run("extra_args "+tc.mode, func(t *testing.T) {
			landing := landingInAPI()
			if tc.mode != "" {
				landing.ExtraArgs = []string{modeFlag, tc.mode}
			}
			assertPlanFirst(t, landing, tc.wantsPlan)
		})
	}

	t.Run("the row beats extra_args", func(t *testing.T) {
		landing := landingInAPI()
		landing.Options = agentopts.Values{permissionModeOption: "manual"}
		landing.ExtraArgs = []string{modeFlag + "=auto"}
		assertPlanFirst(t, landing, false)
	})
	// Values only extra_args can pass. `default` is manual's older name.
	for _, mode := range []string{"default", "dontAsk", "bypassPermissions", "a-mode-from-the-future"} {
		t.Run("extra_args "+mode, func(t *testing.T) {
			landing := landingInAPI()
			landing.ExtraArgs = []string{modeFlag, mode}
			assertPlanFirst(t, landing, false)
		})
	}
}

// assertPlanFirst checks what `plan_first: true` does in landing, and that
// false never does anything.
func assertPlanFirst(t *testing.T, landing Landing, wantsPlan bool) {
	t.Helper()
	var want agentopts.Values
	if wantsPlan {
		want = agentopts.Values{permissionModeOption: planMode}
	}
	if got := CheckValues(Answer{PlanFirst: true}, "", askedAboutAPI(), landing).Options; !reflect.DeepEqual(got, want) {
		t.Errorf("plan_first true: Options = %v, want %v", got, want)
	}
	if got := CheckValues(Answer{PlanFirst: false}, "", askedAboutAPI(), landing).Options; got != nil {
		t.Errorf("plan_first false: Options = %v, want none", got)
	}
}

// TestCheckValues_TheDefaultModelWinsOverItsFamily is §7.3's other rule, with
// the default coming from the options row and from [agents.extra_args].
func TestCheckValues_TheDefaultModelWinsOverItsFamily(t *testing.T) {
	for _, tc := range []struct {
		defaultModel, suggested string
		wantsSuggested          bool
	}{
		{"opus", "opus", false},
		{"opus[1m]", "opus", false},
		{"claude-opus-5[1m]", "opus", false},
		{"Claude-Opus-5", "opus", false},
		{"opus[1m]", "sonnet", true},
		{"claude-opus-5[1m]", "sonnet", true},
		{"opusplan", "opus", true},
		{"", "opus", true},
	} {
		var want agentopts.Values
		if tc.wantsSuggested {
			want = agentopts.Values{agentopts.ModelOption: tc.suggested}
		}
		fromRow, fromExtraArgs := landingInAPI(), landingInAPI()
		if tc.defaultModel != "" {
			fromRow.Options = agentopts.Values{agentopts.ModelOption: tc.defaultModel}
			fromExtraArgs.ExtraArgs = []string{"--model", tc.defaultModel}
		}
		for source, landing := range map[string]Landing{"row": fromRow, "extra_args": fromExtraArgs} {
			t.Run(source+" "+tc.defaultModel+" then "+tc.suggested, func(t *testing.T) {
				if got := CheckValues(Answer{Model: tc.suggested}, "", askedAboutAPI(), landing).Options; !reflect.DeepEqual(got, want) {
					t.Errorf("Options = %v, want %v", got, want)
				}
			})
		}
	}
}

func TestCheckValues_OptionsOutsideTheOffersAreDropped(t *testing.T) {
	for _, answer := range []Answer{
		{Model: "claude-opus-5"}, {Model: "opus[1m]"}, {Model: "OPUS"}, {Model: "inherit"}, {Model: "--dangerously-skip-permissions"},
		{Effort: "ultra"}, {Effort: "inherit"}, {Effort: "HIGH"},
	} {
		if got := CheckValues(answer, "", askedAboutAPI(), landingInAPI()); !reflect.DeepEqual(got, Values{}) {
			t.Errorf("CheckValues(%+v) = %+v, want nothing", answer, got)
		}
	}
}

// TestCheckValues_OptionsBelongToTheirAgentKind: a project's memory can bring
// another agent with it, and a kind can have no options at all. The title and
// the worktree are about neither.
func TestCheckValues_OptionsBelongToTheirAgentKind(t *testing.T) {
	const kindWithoutOptions = "codex"
	for _, tc := range []struct{ name, askedKind, landedKind string }{
		{"the kind changed with the project", claudeKind, kindWithoutOptions},
		{"the kind changed to one with options", kindWithoutOptions, claudeKind},
		{"a kind with no options", kindWithoutOptions, kindWithoutOptions},
	} {
		t.Run(tc.name, func(t *testing.T) {
			asked, landing := askedAboutAPI(), landingInAPI()
			asked.AgentKind, landing.AgentKind = tc.askedKind, tc.landedKind
			got := CheckValues(fullAnswer(), "", asked, landing)
			want := Values{Title: "export button", Worktree: ptr(true)}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("CheckValues = %+v, want %+v", got, want)
			}
		})
	}
}

// TestPermissionModesAreDeclared holds the names check.go spells itself to
// agentopts' declaration: a renamed option or mode would otherwise turn
// plan_first off without a word.
func TestPermissionModesAreDeclared(t *testing.T) {
	for _, mode := range []string{planMode, acceptEditsMode, autoMode} {
		if _, err := agentopts.Normalize(claudeKind, permissionModeOption, mode); err != nil {
			t.Errorf("claude's %s %q: %v", permissionModeOption, mode, err)
		}
	}
}
