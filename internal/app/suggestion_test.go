package app

import (
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/ZviBaratz/herdr-draft/internal/agentopts"
	"github.com/ZviBaratz/herdr-draft/internal/config"
	"github.com/ZviBaratz/herdr-draft/internal/form"
	"github.com/ZviBaratz/herdr-draft/internal/herdrc"
	"github.com/ZviBaratz/herdr-draft/internal/linear"
	"github.com/ZviBaratz/herdr-draft/internal/plan"
)

// These pin #417: putting a suggestion's values into the form, and taking
// them out again, in one update each (suggest spec §9.3, §9.5).

const (
	// plainDir is a directory that is not a repository, and where these
	// forms open.
	plainDir = "/plain"
	// webRepo and apiRepo are repositories a suggestion can move to, and
	// webLane a linked checkout of webRepo.
	webRepo = "/repo-web"
	apiRepo = "/repo-api"
	webLane = "/lanes/web-1"
)

// suggestionGit is a git with those four directories in it.
func suggestionGit() *fakeGit {
	git := newFakeGit()
	git.plainDirs = map[string]bool{plainDir: true}
	git.repoRoots = map[string]string{webLane: webRepo}
	return git
}

// checked is the answered check of path, as a suggestion carries it.
func checked(m Model, path string) *dirResultMsg {
	answer := m.projectCheck(request{key: path})()
	return &answer
}

// moveTo is a suggestion that names path and brings nothing else.
func moveTo(m Model, path string) suggestion {
	return suggestion{project: path, projectKey: path, check: checked(m, path)}
}

// land lands s and fails the test unless it landed.
func land(t *testing.T, m Model, s suggestion) (Model, tea.Cmd) {
	t.Helper()
	next, cmd, outcome := m.landSuggestion(s)
	if outcome != suggestionLanded {
		t.Fatalf("landSuggestion = %v, want it to land", outcome)
	}
	return next, cmd
}

// apiForm is a form settled on apiRepo, its own project, whose memory differs
// from webRepo's in every row that follows from a project.
func apiForm(t *testing.T) Model {
	t.Helper()
	return apiFormWith(t, testSetup{})
}

func apiFormWith(t *testing.T, s testSetup) Model {
	t.Helper()
	m := apiModelWith(t, s)
	return answerAll(t, m, m.initCmds...)
}

// apiModelWith is apiFormWith before its opening checks have run: a test
// that has to hold one of them back runs m.initCmds itself.
func apiModelWith(t *testing.T, s testSetup) Model {
	t.Helper()
	if s.Git == nil {
		s.Git = suggestionGit()
	}
	s.Git.commits = map[string]string{apiRepo + " develop": "0a1b2c3", webRepo + " main": "4d5e6f7"}
	s.Git.listBranchesResult = []string{"develop", "main"}
	s.Ctx = herdrc.Context{WorkspaceCwd: apiRepo}
	s.Config.Agents.Favorites = []string{"claude", "codex"}
	s.Projects = memoryFor(map[string]config.ProjectDefaults{
		apiRepo: {Kind: "claude", Worktree: ptrBool(false), Placement: "split-here", Base: "develop"},
		webRepo: {Kind: "claude", Worktree: ptrBool(true), Placement: "tab-here", Base: "main"},
	})
	return newTestModel(t, s)
}

// chooseProject types path over whatever is in the project row's filter, and
// returns the checks that schedules. retypeProject adds to what is there.
func chooseProject(t *testing.T, m *Model, path string) []tea.Cmd {
	t.Helper()
	backspaceDir(m, len([]rune(m.dir.Typed())))
	checks := retypeProject(m, path)
	if m.dir.Value() != path {
		t.Fatalf("setup: the project row is on %q, want %q", m.dir.Value(), path)
	}
	return checks
}

// answerAll runs cmds and everything their answers schedule, pumpAsync's
// sources plus the title check and the picker's preview. It stops at a create:
// what one would be built from is as far as this file goes.
func answerAll(t *testing.T, m Model, cmds ...tea.Cmd) Model {
	t.Helper()
	const maxAnswers = 100
	queue := slices.Clone(cmds)
	for range maxAnswers {
		if len(queue) == 0 || m.submitting {
			return m
		}
		cmd := queue[0]
		queue = queue[1:]
		if cmd == nil {
			continue
		}
		msg := cmd()
		if batch, ok := msg.(tea.BatchMsg); ok {
			queue = append(queue, batch...)
			continue
		}
		if _, isTick := msg.(askTickMsg); isTick {
			continue // A wait's counter ticks for as long as it waits.
		}
		next, out := m.Update(msg)
		m = next.(Model)
		queue = append(queue, out)
	}
	t.Fatal("the checks did not settle")
	return m
}

// frames is the whole form as the user could see it: one screen per row,
// with that row's panel open.
func frames(t *testing.T, m Model) map[string]string {
	t.Helper()
	focused := m.form.FocusedID()
	out := map[string]string{}
	for _, id := range m.form.SectionIDs() {
		out[id] = focusedFrame(t, m, id)
	}
	m.form.FocusByID(focused)
	return out
}

// assertFrames compares two frames maps, row by row.
func assertFrames(t *testing.T, got, want map[string]string) {
	t.Helper()
	for _, id := range slices.Sorted(maps.Keys(want)) {
		if got[id] != want[id] {
			t.Errorf("with %s focused the form reads\n%s\nwant\n%s", id, got[id], want[id])
		}
	}
}

// pressKeys focuses a row and presses keys there, as the user would.
func pressKeys(t *testing.T, m Model, row string, keys ...tea.KeyPressMsg) Model {
	t.Helper()
	m.form.FocusByID(row)
	for _, k := range keys {
		next, _ := m.Update(k)
		m = next.(Model)
	}
	return m
}

var (
	keyDown      = key(tea.KeyDown, 0)
	keyRight     = key(tea.KeyRight, 0)
	keyBackspace = key(tea.KeyBackspace, 0)
)

// fullSuggestion moves to webRepo and brings every value an answer can.
func fullSuggestion(m Model) suggestion {
	s := moveTo(m, webRepo)
	s.title = "Export button"
	s.worktree = ptrBool(false)
	s.optionsKind = "claude"
	s.options = map[string]string{
		agentopts.ModelOption:  "opus",
		agentopts.EffortOption: "high",
		permissionModeOption:   "plan",
	}
	return s
}

// TestLanding_FromAPlainDirectoryWithAnOlderCheckOut is the order suggest
// spec §9.3 forces, in the case where every step of it matters. The popup
// opened on a directory that is not a repository, whose own check is still
// out; the suggestion moves to a repository whose default is worktree off,
// and asks for one.
func TestLanding_FromAPlainDirectoryWithAnOlderCheckOut(t *testing.T) {
	m := newTestModel(t, testSetup{
		Git: suggestionGit(),
		Ctx: herdrc.Context{WorkspaceCwd: plainDir},
		Projects: memoryFor(map[string]config.ProjectDefaults{
			webRepo: {Worktree: ptrBool(false)},
		}),
	})
	olderCheck := fireDirDebounce(t, &m, m.initCmds)

	s := moveTo(m, webRepo)
	s.title = "Export button"
	s.worktree = ptrBool(true)
	m, cmd := land(t, m, s)

	assertOnWebWithWorktree := func(when string) {
		t.Helper()
		if got := m.dir.Value(); got != webRepo {
			t.Errorf("%s: project = %q, want %q", when, got, webRepo)
		}
		if !m.worktree.Enabled() || !m.worktree.On() {
			t.Errorf("%s: worktree enabled %v, on %v; want the suggested worktree on", when, m.worktree.Enabled(), m.worktree.On())
		}
		if got := m.title.Value(); got != "Export button" {
			t.Errorf("%s: title = %q", when, got)
		}
	}
	assertOnWebWithWorktree("in the landing's own update")
	if m.dirCheckPending() {
		t.Error("a project check is pending after a landing that carried its answer: ⌃S would wait for it")
	}
	landedScreen := focusedFrame(t, m, "worktree")

	m, _ = landDirCheck(t, m, olderCheck)
	assertOnWebWithWorktree("after the older check answered")
	if got := focusedFrame(t, m, "worktree"); got != landedScreen {
		t.Errorf("the older check changed the screen:\n%s\nwant\n%s", got, landedScreen)
	}

	// Everything the landing scheduled, and whatever the next routed
	// message would: none of it may check the project again.
	for _, msg := range flatten(tea.Batch(append(m.reactToChanges(), cmd)...)) {
		if _, again := msg.(dirDebounceMsg); again {
			t.Error("the moved row was taken for a change and its project is checked a second time")
		}
	}
	m = pumpAsync(t, m, []tea.Cmd{cmd})
	assertOnWebWithWorktree("once everything the landing scheduled has answered")
}

// TestLanding_AppliesEveryValue is the landing on a settled form: the
// project with what follows from it, and the suggestion on top.
func TestLanding_AppliesEveryValue(t *testing.T) {
	m := apiForm(t)
	m, cmd := land(t, m, fullSuggestion(m))
	m = answerAll(t, m, cmd)

	if got := m.dir.Value(); got != webRepo {
		t.Errorf("project = %q, want %q", got, webRepo)
	}
	if got := m.title.Value(); got != "Export button" {
		t.Errorf("title = %q", got)
	}
	if got := m.worktree.Branch(); got != "export-button" {
		t.Errorf("branch = %q, want it derived from the suggested title", got)
	}
	if m.worktree.On() {
		t.Error("the worktree is on: the project's default replaced the suggestion")
	}
	if got := m.placement.Value(); got != plan.PlacementTabHere {
		t.Errorf("placement = %v, want the new project's own", got)
	}
	if got := m.worktree.Base(); got != "main" {
		t.Errorf("base = %q, want the new project's own", got)
	}
	want := map[string]string{agentopts.ModelOption: "opus", agentopts.EffortOption: "high", permissionModeOption: "plan"}
	if got := m.options.Values(); !maps.Equal(got, want) {
		t.Errorf("options = %v, want %v", got, want)
	}
	if m.worktreeTouched || m.placementTouched || m.agentTouched || m.baseTouched || m.projectByHand() {
		t.Error("the landing's own moves were taken for the user's")
	}
}

// TestLanding_ShowsNothingOfTheOldRepository: until the new project's branch
// list answers, the worktree row knows no branches, rather than the ones of
// the project the form has left.
func TestLanding_ShowsNothingOfTheOldRepository(t *testing.T) {
	git := suggestionGit()
	git.currentBranchResult = "api-trunk"
	m := apiFormWith(t, testSetup{Git: git})
	s := moveTo(m, webRepo) // Whose own default is a worktree, so the panel lists branches.
	if before := focusedFrame(t, m, "title"); !strings.Contains(before, "api-trunk") {
		t.Fatalf("setup: the header does not name the branch checked out in the old project:\n%s", before)
	}
	m, _ = land(t, m, s)
	for _, old := range []string{"api-trunk", "develop"} {
		if got := focusedFrame(t, m, "worktree"); strings.Contains(got, old) {
			t.Errorf("the form still shows the old project's %s:\n%s", old, got)
		}
	}
}

// TestLanding_DropsWhatWasSaidAboutTheOldBase: both projects remember a base
// of the same name and a key has been typed, so nothing about the base row
// moves, and only the landing itself can rewrite the line under it.
func TestLanding_DropsWhatWasSaidAboutTheOldBase(t *testing.T) {
	tests := []struct {
		name         string
		listErr      error
		baseTimedOut bool
		says         string
	}{
		{"its list failed", errors.New("no refs"), false, "couldn't list"},
		{"its check gave up", nil, true, "couldn't check main"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			git := suggestionGit()
			git.listBranchesErr = tc.listErr
			git.commits = map[string]string{apiRepo + " main": "0a1b2c3", webRepo + " main": "4d5e6f7"}
			m := newTestModel(t, testSetup{
				Git: git, Ctx: herdrc.Context{WorkspaceCwd: apiRepo}, Config: config.Config{DefaultWorktree: true},
				Projects: memoryFor(map[string]config.ProjectDefaults{apiRepo: {Base: "main"}, webRepo: {Base: "main"}}),
			})
			m = answerAll(t, m, m.initCmds...)
			if tc.baseTimedOut {
				next, _ := m.Update(baseSettledMsg{version: m.reqs.baseSettle, timedOut: true})
				m = next.(Model)
			}
			m = pressKeys(t, m, "title", rn('m'))
			if got := focusedFrame(t, m, "worktree"); !strings.Contains(got, tc.says) {
				t.Fatalf("setup: the form does not say %q of the old project:\n%s", tc.says, got)
			}
			m, _ = land(t, m, moveTo(m, webRepo))
			if got := focusedFrame(t, m, "worktree"); strings.Contains(got, tc.says) {
				t.Errorf("%q is said of the new project, which nobody has asked yet:\n%s", tc.says, got)
			}
		})
	}
}

// TestLanding_ThenCreateAtOnce: the create waits for the suggested project's
// base, so the landing has to hand that check out (#202).
func TestLanding_ThenCreateAtOnce(t *testing.T) {
	m := apiForm(t)
	m, checks := land(t, m, fullSuggestion(m))
	next, _ := m.Update(form.SubmitMsg{})
	m = next.(Model)
	if !m.submitHeld || !m.baseSettlePending() {
		t.Fatal("setup: the create is not held for the suggested project's base")
	}
	if m = answerAll(t, m, checks); !m.submitting {
		t.Errorf("every check the landing scheduled has answered and the create still waits (base check pending %v)", m.baseSettlePending())
	}
}

// TestLanding_ChecksTheTitleAgainForTheToggle: the duplicate check reads the
// toggle, so a landing that moves nothing else still owes a new one.
func TestLanding_ChecksTheTitleAgainForTheToggle(t *testing.T) {
	git := suggestionGit()
	git.branchExists = true
	m := apiFormWith(t, testSetup{Git: git})
	m = pressKeys(t, m, "title", rn('m'))
	m = answerAll(t, m, m.scheduleTitleCheck("m", "m", apiRepo, false, false))
	if m.titleDupBlocked {
		t.Fatal("setup: a session with no worktree makes no branch to collide with")
	}
	m, cmd := land(t, m, suggestion{project: apiRepo, worktree: ptrBool(true)})
	if m = answerAll(t, m, cmd); !m.titleDupBlocked {
		t.Error("the suggested worktree's branch exists and the create is not refused")
	}
	m, cmd = m.undoSuggestion()
	if m = answerAll(t, m, cmd); m.titleDupBlocked {
		t.Error("undo took the worktree away and the create is still refused for its branch")
	}
}

// TestLanding_AnUncheckedProjectTakesNoWorktree: the check of the project on
// the row timed out, so what the worktree row says is about the one before.
func TestLanding_AnUncheckedProjectTakesNoWorktree(t *testing.T) {
	m := apiForm(t)
	chooseProject(t, &m, plainDir)
	next, _ := m.Update(dirResultMsg{req: request{version: m.reqs.dir, key: plainDir}, timedOut: true})
	m = next.(Model)
	if !m.dirUnknown || !m.worktree.Enabled() {
		t.Fatal("setup: the worktree row is not still the previous project's")
	}
	m, _ = land(t, m, suggestion{project: plainDir, title: "Export button", worktree: ptrBool(true)})
	if m.worktree.On() {
		t.Error("a worktree was turned on in a project nobody knows to be a repository")
	}
}

// TestLanding_OffersAProjectNoListSupplied: the map can name a directory no
// workspace or recent session has, and undo takes the extra row away again.
func TestLanding_OffersAProjectNoListSupplied(t *testing.T) {
	m := apiForm(t)
	if slices.Contains(m.projectCandidates, webRepo) {
		t.Fatal("setup: webRepo is already on offer")
	}
	m, _ = land(t, m, moveTo(m, webRepo))
	if got := m.dir.Value(); got != webRepo {
		t.Fatalf("project = %q, want %q", got, webRepo)
	}
	m, _ = m.undoSuggestion()
	if slices.Contains(m.projectCandidates, webRepo) || strings.Contains(dirRows(m), webRepo) {
		t.Error("the undone project is still on offer")
	}
}

// TestLanding_LeavesTheProjectsOwnCheckOut is #202's side of the order: a
// landing that does not move the project waits for that project's check
// rather than retiring it, and ⌃S is not left waiting for good.
func TestLanding_LeavesTheProjectsOwnCheckOut(t *testing.T) {
	runner := &submitFakeRunner{topo: herdrc.CreatedTopology{WorkspaceID: "ws-1", TabID: "t-1", PaneID: "pane-1"}}
	m := newSubmitTestModel(t, runner, testSetup{Git: suggestionGit(), Ctx: herdrc.Context{WorkspaceCwd: webRepo}})
	ownCheck := fireDirDebounce(t, &m, m.initCmds)
	s := suggestion{project: webRepo, title: "Export button", worktree: ptrBool(true)}

	_, cmd, outcome := m.landSuggestion(s)
	if outcome != suggestionAwaitsProjectCheck || cmd != nil {
		t.Fatalf("landing = %v with a Cmd %v, want it to wait for the project's check", outcome, cmd != nil)
	}
	if got := m.title.Value(); got != "" {
		t.Errorf("title = %q: a landing that waits moved a row", got)
	}

	m, settling := landDirCheck(t, m, ownCheck)
	if m.dirCheckPending() {
		t.Fatal("the project's own check was retired: ⌃S waits for it for good")
	}
	m = answerAll(t, m, settling)
	m, cmd = land(t, m, s)
	m = answerAll(t, m, cmd)
	if !m.worktree.On() {
		t.Error("the suggested worktree did not land once the check had answered")
	}
	next, _ := m.Update(form.SubmitMsg{})
	if !next.(Model).submitting {
		t.Error("⌃S did not create")
	}
}

// TestLanding_AnUnusableProjectMovesNothing: the check failed, so no row
// changes (suggest spec §9.3).
func TestLanding_AnUnusableProjectMovesNothing(t *testing.T) {
	for name, answer := range map[string]dirResultMsg{
		"gone":      {req: request{key: webRepo}},
		"timed out": {req: request{key: webRepo}, timedOut: true},
	} {
		t.Run(name, func(t *testing.T) {
			m := apiForm(t)
			before := frames(t, m)
			s := fullSuggestion(m)
			s.check = &answer
			m, _, outcome := m.landSuggestion(s)
			if outcome != suggestionProjectUnusable {
				t.Errorf("landing = %v, want it refused", outcome)
			}
			assertFrames(t, frames(t, m), before)
		})
	}
}

// TestLanding_NeverReplacesAValueChangedByHand takes suggest spec §10.1's
// table a row at a time. Each case changes one thing and lands the full
// suggestion over it.
func TestLanding_NeverReplacesAValueChangedByHand(t *testing.T) {
	otherRepo := "/repo-other"
	workspaces := []herdrc.WorkspaceInfo{{WorkspaceID: "ws-9", Label: "other", Worktree: &herdrc.ContextWorktree{RepoRoot: otherRepo, CheckoutPath: otherRepo}}}
	tests := []struct {
		name   string
		change func(*testing.T, Model) Model
		// keeps is what must read after the landing as it did before it.
		keeps func(Model) string
		// moves is whether the project still follows the answer.
		moves bool
	}{
		{"title", func(t *testing.T, m Model) Model { return pressKeys(t, m, "title", rn('x')) },
			func(m Model) string { return m.title.Value() }, true},
		{"project, moved", func(t *testing.T, m Model) Model { return pressKeys(t, m, "dir", keyDown) },
			func(m Model) string { return m.dir.Value() }, false},
		{"project, text in its filter", func(t *testing.T, m Model) Model { return pressKeys(t, m, "dir", rn('r')) },
			func(m Model) string { return m.dir.Value() }, false},
		{"project, a base picked", func(t *testing.T, m Model) Model {
			m = pressKeys(t, m, "worktree", keyRight)
			return pressKeys(t, m, "worktree", keyDown, keyDown, keyDown)
		}, func(m Model) string { return m.dir.Value() + " " + m.worktree.Base() }, false},
		{"worktree", func(t *testing.T, m Model) Model { return pressKeys(t, m, "worktree", keyRight) },
			func(m Model) string { return map[bool]string{true: "on", false: "off"}[m.worktree.On()] }, true},
		{"model", func(t *testing.T, m Model) Model { return pressKeys(t, m, "options", keyRight) },
			func(m Model) string { return m.options.Values()[agentopts.ModelOption] }, true},
		{"effort", func(t *testing.T, m Model) Model { return pressKeys(t, m, "options", keyDown, keyRight) },
			func(m Model) string { return m.options.Values()[agentopts.EffortOption] }, true},
		{"mode", func(t *testing.T, m Model) Model { return pressKeys(t, m, "options", keyDown, keyDown, keyRight) },
			func(m Model) string { return m.options.Values()[permissionModeOption] }, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := apiFormWith(t, testSetup{Workspaces: workspaces})
			untouched := tc.keeps(m)
			m = tc.change(t, m)
			m = answerAll(t, m, m.scheduleDirCheck(m.dir.Value()))
			mine := tc.keeps(m)
			if tc.name != "project, text in its filter" && mine == untouched {
				t.Fatalf("setup: the change by hand changed nothing (%q)", mine)
			}
			m, cmd := land(t, m, fullSuggestion(m))
			m = answerAll(t, m, cmd)
			if got := tc.keeps(m); got != mine {
				t.Errorf("after the landing it reads %q, want the user's own %q", got, mine)
			}
			if moved := m.dir.Value() == webRepo; moved != tc.moves {
				t.Errorf("project = %q, moved %v, want %v", m.dir.Value(), moved, tc.moves)
			}
		})
	}
}

// TestLanding_AnEmptiedTitleIsOpenToASuggestion: the field remembers it was
// typed in, and that no longer makes an empty title the user's.
func TestLanding_AnEmptiedTitleIsOpenToASuggestion(t *testing.T) {
	m := pressKeys(t, apiForm(t), "title", rn('x'), keyBackspace)
	if !m.title.Touched() || m.title.Value() != "" {
		t.Fatal("setup: the title is not a touched, empty one")
	}
	m, _ = land(t, m, suggestion{project: apiRepo, title: "Export button"})
	if got := m.title.Value(); got != "Export button" {
		t.Errorf("title = %q, want the suggestion", got)
	}
}

// TestLanding_AWorktreeBelongsToItsProject is suggest spec §7.2: the toggle
// is applied only where the session will be in the project it was chosen
// for, and a linked checkout counts as its repository.
func TestLanding_AWorktreeBelongsToItsProject(t *testing.T) {
	tests := []struct {
		name    string
		openOn  string
		project string
		key     string
		want    bool
	}{
		{"the project on the row", webRepo, webRepo, webRepo, true},
		{"the repository of the checkout on the row", webLane, webRepo, webRepo, true},
		{"a path on the row whose key nobody knew", webRepo, webRepo, "", true},
		{"another project", webRepo, apiRepo, apiRepo, false},
		{"another project whose key nobody knew", webRepo, apiRepo, "", false},
		{"a directory that is not a repository", plainDir, plainDir, plainDir, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := newTestModel(t, testSetup{Git: suggestionGit(), Ctx: herdrc.Context{WorkspaceCwd: tc.openOn}})
			m = answerAll(t, m, m.initCmds...)
			if m.worktree.On() {
				t.Fatal("setup: the worktree is already on")
			}
			m, _ = land(t, m, suggestion{project: tc.project, projectKey: tc.key, title: "Export button", worktree: ptrBool(true)})
			if got := m.worktree.On(); got != tc.want {
				t.Errorf("worktree on = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestLanding_OptionsBelongToTheirAgent: the new project can bring another
// agent with it, and then claude's options are not applied to it, nor left
// on claude for a later return to it.
func TestLanding_OptionsBelongToTheirAgent(t *testing.T) {
	m := apiForm(t)
	m.projects = memoryFor(map[string]config.ProjectDefaults{webRepo: {Kind: "codex"}})
	m, _ = land(t, m, fullSuggestion(m))
	if got := m.agent.Value(); got != "codex" {
		t.Fatalf("setup: agent = %q, want webRepo's codex", got)
	}
	for _, kind := range []string{"claude", "codex"} {
		if got := m.options.ValuesOf(kind); len(got) != 0 {
			t.Errorf("%s's options = %v, want none", kind, got)
		}
	}
}

// TestLanding_ThatChangesNothing leaves no suggestion to undo.
func TestLanding_ThatChangesNothing(t *testing.T) {
	seeded := config.AgentsConfig{Options: map[string]agentopts.Values{"claude": {agentopts.EffortOption: "high"}}}
	m := apiFormWith(t, testSetup{Config: config.Config{Agents: seeded}})
	m = pressKeys(t, m, "title", rn('x'))
	m, cmd, outcome := m.landSuggestion(suggestion{
		project: apiRepo, title: "Export button", worktree: ptrBool(false),
		optionsKind: "claude", options: map[string]string{agentopts.EffortOption: "high"},
	})
	if outcome != suggestionChangesNothing || cmd != nil || m.landing.active {
		t.Errorf("landing = %v, active %v; want nothing to change and nothing to undo", outcome, m.landing.active)
	}
}

// TestLanding_FocusStaysUnlessItsRowGoes is suggest spec §9.3's last rule.
func TestLanding_FocusStaysUnlessItsRowGoes(t *testing.T) {
	m := apiForm(t)
	m.form.FocusByID("worktree")
	toRepo, _ := land(t, m, moveTo(m, webRepo))
	if got := toRepo.form.FocusedID(); got != "worktree" {
		t.Errorf("focus = %q after moving between repositories, want it to stay", got)
	}
	toPlain, _ := land(t, toRepo, moveTo(toRepo, plainDir))
	if got := toPlain.form.FocusedID(); got != "placement" {
		t.Errorf("focus = %q on a project with no worktree row, want the next row that takes it", got)
	}

	// Already on a row that takes none, because the project was found to be
	// no repository under it: that was not the landing's doing.
	m = apiForm(t)
	checks := chooseProject(t, &m, plainDir)
	m.form.FocusByID("worktree")
	m = answerAll(t, m, checks...)
	if m.form.FocusedEnabled() || m.form.FocusedID() != "worktree" {
		t.Fatal("setup: focus is not on an inert worktree row")
	}
	m, _ = land(t, m, suggestion{project: plainDir, title: "Export button"})
	if got := m.form.FocusedID(); got != "worktree" {
		t.Errorf("focus = %q, moved by a landing that changed only the title", got)
	}

	// A suggested worktree decides the placement, so that row goes inert with
	// the project left where it is.
	m = apiForm(t)
	m.form.FocusByID("placement")
	m, _ = land(t, m, suggestion{project: apiRepo, worktree: ptrBool(true)})
	if got := m.form.FocusedID(); got != "agent" {
		t.Errorf("focus = %q with a worktree suggested, want it off the inert placement row", got)
	}
}

// TestLanding_ASuggestedToggleIsNotTheRepositorysFiles: the panel credits
// .herdr-draft.toml only with a value that file chose.
func TestLanding_ASuggestedToggleIsNotTheRepositorysFiles(t *testing.T) {
	m, _ := repoConfigModel(t, webRepo, testSetup{Git: suggestionGit()}, map[string]config.RepoConfig{
		webRepo: {DefaultWorktree: ptrBool(false)},
	})
	if !strings.Contains(focusedFrame(t, m, "worktree"), provenanceLine) {
		t.Fatal("setup: the file's own toggle is not credited to it")
	}
	m, _ = land(t, m, suggestion{project: webRepo, worktree: ptrBool(true)})
	if strings.Contains(focusedFrame(t, m, "worktree"), provenanceLine) {
		t.Error("the panel says the suggested toggle came from .herdr-draft.toml")
	}
	m, _ = m.undoSuggestion()
	if !strings.Contains(focusedFrame(t, m, "worktree"), provenanceLine) {
		t.Error("undo gave the toggle back and not where it came from")
	}
}

// TestSuggestedWorktree_StandsWhileTheProjectDoes is suggest spec §10.2. A
// second answer about the same repository leaves a suggested toggle alone,
// and the first answer about another project ends it.
func TestSuggestedWorktree_StandsWhileTheProjectDoes(t *testing.T) {
	m := apiForm(t)
	s := fullSuggestion(m)
	m, cmd := land(t, m, s)
	m = answerAll(t, m, cmd)

	m = answerAll(t, m, m.scheduleDirCheck(webRepo))
	if m.worktree.On() || !m.worktreeIsSuggested() {
		t.Error("a second check of the same project put its default back over the suggestion")
	}

	m = answerAll(t, m, chooseProject(t, &m, webLane)...)
	if m.worktree.On() || !m.worktreeIsSuggested() {
		t.Error("a linked checkout of the same repository was taken for another project")
	}

	m = answerAll(t, m, chooseProject(t, &m, "/repo-other")...)
	if m.worktreeIsSuggested() {
		t.Error("the toggle is still the suggestion's in another project")
	}
	m = answerAll(t, m, chooseProject(t, &m, webRepo)...)
	if !m.worktree.On() {
		t.Error("back in the suggested project by hand, its own default does not apply")
	}
	if got := m.title.Value(); got != "Export button" {
		t.Errorf("title = %q: the title and options stay through a project change", got)
	}
}

// --- undo --------------------------------------------------------------------

// TestUndo_PutsTheWholeFormBack compares every row and every panel, in the
// undo's own update and again once its checks have answered.
func TestUndo_PutsTheWholeFormBack(t *testing.T) {
	for name, openOn := range map[string]string{
		"from a repository":      apiRepo,
		"from a plain directory": plainDir,
	} {
		t.Run(name, func(t *testing.T) {
			m := apiForm(t)
			if openOn != apiRepo {
				m = newTestModel(t, testSetup{Git: suggestionGit(), Ctx: herdrc.Context{WorkspaceCwd: openOn}})
				m = answerAll(t, m, m.initCmds...)
			}
			before := frames(t, m)
			m, landed := land(t, m, fullSuggestion(m))
			m = answerAll(t, m, landed)
			if maps.Equal(frames(t, m), before) {
				t.Fatal("setup: the landing changed nothing on screen")
			}

			m, checks := m.undoSuggestion()
			assertFrames(t, frames(t, m), before)
			if m.dirCheckPending() {
				t.Error("undo is waiting for a project whose check had already answered")
			}
			m = answerAll(t, m, checks)
			assertFrames(t, frames(t, m), before)
			if m.landing.active {
				t.Error("there is still a suggestion to undo")
			}
		})
	}
}

// TestUndo_GivesBackTheBaseAndWhatIsSaidAboutIt: each state the base part can
// be in, read in the undo's own update, before any check has answered. The
// two projects list different branches.
func TestUndo_GivesBackTheBaseAndWhatIsSaidAboutIt(t *testing.T) {
	const ownBase = "develop"
	tests := []struct {
		name         string
		setUp        func(*fakeGit)
		baseTimedOut bool
		shows        string
	}{
		{"a listed base", func(*fakeGit) {}, false, "from " + ownBase},
		{"a base that was dropped", func(git *fakeGit) { delete(git.commits, apiRepo+" "+ownBase) }, false, "no such commit here"},
		{"a base behind its upstream", func(git *fakeGit) {
			git.behind = map[string]fakeBehind{apiRepo + " " + ownBase: {upstream: "origin/" + ownBase, count: 7}}
		}, false, "behind"},
		{"a list that failed", func(git *fakeGit) { git.listBranchesErr = errors.New("no refs") }, false, "couldn't list"},
		{"a base nobody could check", func(*fakeGit) {}, true, "couldn't check " + ownBase},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			git := suggestionGit()
			git.commits = map[string]string{apiRepo + " " + ownBase: "0a1b2c3", webRepo + " " + ownBase: "4d5e6f7"}
			git.listBranchesResult, git.currentBranchResult = []string{ownBase, "api-only"}, "api-trunk"
			tc.setUp(git)
			m := newTestModel(t, testSetup{
				Git: git, Ctx: herdrc.Context{WorkspaceCwd: apiRepo},
				Config: config.Config{DefaultWorktree: true},
				// The same name in both, so that the base row moving is not
				// what rewrites the lines beside it.
				Projects: memoryFor(map[string]config.ProjectDefaults{apiRepo: {Base: ownBase}, webRepo: {Base: ownBase}}),
			})
			m = answerAll(t, m, m.initCmds...)
			if tc.baseTimedOut {
				next, _ := m.Update(baseSettledMsg{version: m.reqs.baseSettle, timedOut: true})
				m = next.(Model)
			}
			before := frames(t, m)
			if !strings.Contains(before["worktree"], tc.shows) {
				t.Fatalf("setup: the worktree panel does not say %q:\n%s", tc.shows, before["worktree"])
			}

			git.listBranchesResult, git.currentBranchResult, git.listBranchesErr = []string{"web-only"}, "web-trunk", nil
			m, cmd := land(t, m, moveTo(m, webRepo))
			m = answerAll(t, m, cmd)
			m, _ = m.undoSuggestion()
			assertFrames(t, frames(t, m), before)
		})
	}
}

// TestUndo_GivesBackThePlan: what a create would be built from is the same,
// in the undo's own update, from each kind of project a form can open on.
func TestUndo_GivesBackThePlan(t *testing.T) {
	tests := []struct {
		name            string
		openOn          string
		defaultWorktree bool
	}{
		{"a repository, with a worktree", apiRepo, true},
		{"a repository, in the space that holds it", apiRepo, false},
		{"a lane", webLane, true},
		{"a plain directory", plainDir, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// The space holding each repository is offered as a placement.
			spaceOf := func(label, repo string) herdrc.WorkspaceInfo {
				return herdrc.WorkspaceInfo{WorkspaceID: "ws-" + label, Label: label, Worktree: &herdrc.ContextWorktree{RepoRoot: repo, CheckoutPath: repo}}
			}
			git := suggestionGit()
			git.primary = map[string]string{webLane: webRepo}
			m := newTestModel(t, testSetup{
				Git: git, Ctx: herdrc.Context{WorkspaceCwd: tc.openOn},
				Config:     config.Config{DefaultWorktree: tc.defaultWorktree},
				Workspaces: []herdrc.WorkspaceInfo{spaceOf("api", apiRepo), spaceOf("web", webRepo)},
			})
			m = answerAll(t, m, m.initCmds...)
			m = pressKeys(t, m, "title", rn('m'))
			wantPlan, wantFrames, wantToggle := m.buildPlanInput(), frames(t, m), m.worktree.On()

			s := moveTo(m, "/repo-other")
			s.worktree = ptrBool(!tc.defaultWorktree)
			m, cmd := land(t, m, s)
			m = answerAll(t, m, cmd)
			m, _ = m.undoSuggestion()
			// Read off the field, because a plain directory's inert row hides
			// the toggle it keeps from the plan and the screen alike.
			if got := m.worktree.On(); got != wantToggle {
				t.Errorf("the toggle is %v, want %v", got, wantToggle)
			}
			if got := m.buildPlanInput(); !reflect.DeepEqual(got, wantPlan) {
				t.Errorf("the plan's input is\n%+v\nwant\n%+v", got, wantPlan)
			}
			assertFrames(t, frames(t, m), wantFrames)
		})
	}
}

// TestUndo_GivesBackAnInvalidProject: a create was refused before the landing
// and is refused again after the undo.
func TestUndo_GivesBackAnInvalidProject(t *testing.T) {
	git := suggestionGit()
	git.dirExists = false
	m := newTestModel(t, testSetup{Git: git, Ctx: herdrc.Context{WorkspaceCwd: "/gone"}})
	m = answerAll(t, m, m.initCmds...)
	before := frames(t, m)
	git.dirExists = true
	m, cmd := land(t, m, moveTo(m, webRepo))
	m = answerAll(t, m, cmd)
	if m.dirInvalid {
		t.Fatal("setup: the suggested project is invalid too")
	}
	m, _ = m.undoSuggestion()
	assertFrames(t, frames(t, m), before)
	if !m.dirInvalid {
		t.Error("a create would go ahead in a directory that does not exist")
	}
}

// TestUndo_GivesBackTheRepositorysReport: the project panel lists what the
// own project's .herdr-draft.toml asked for and may not have.
func TestUndo_GivesBackTheRepositorysReport(t *testing.T) {
	const note = "agent is not allowed here"
	m, _ := repoConfigModel(t, apiRepo, testSetup{Git: suggestionGit()}, map[string]config.RepoConfig{
		apiRepo: {Notes: []string{note}},
	})
	m, _ = land(t, m, moveTo(m, webRepo))
	if strings.Contains(focusedFrame(t, m, "dir"), note) {
		t.Fatal("the suggested project is blamed for the own project's file")
	}
	m, _ = m.undoSuggestion()
	if !strings.Contains(focusedFrame(t, m, "dir"), note) {
		t.Error("undo did not give back the report about the own project's file")
	}
}

// TestUndo_DerivesTheBranchForTheProjectThatStays: the title was the user's
// all along, and the branch beside it was shaped by the old project's prefix.
func TestUndo_DerivesTheBranchForTheProjectThatStays(t *testing.T) {
	prefixed := func(prefix string) config.RepoConfig { return config.RepoConfig{BranchPrefix: prefix} }
	const otherRepo = "/repo-other"
	m, _ := repoConfigModel(t, apiRepo, testSetup{Git: suggestionGit()}, map[string]config.RepoConfig{
		apiRepo: prefixed("api/"), otherRepo: prefixed("other/"),
	})
	m = pressKeys(t, m, "title", rn('m'))
	if got := m.worktree.Branch(); got != "api/m" {
		t.Fatalf("setup: branch = %q, want api/m", got)
	}
	m, cmd := land(t, m, moveTo(m, webRepo))
	m = answerAll(t, m, cmd)
	m = answerAll(t, m, chooseProject(t, &m, otherRepo)...)
	m, _ = m.undoSuggestion()
	if got := m.worktree.Branch(); got != "other/m" {
		t.Errorf("branch = %q, want the kept project's other/m", got)
	}
}

// TestUndo_AndTheBranchOfAnIssue: an issue's branch is in no title, so it can
// be given back only from what was kept, and one chosen since the landing
// only from the issue.
func TestUndo_AndTheBranchOfAnIssue(t *testing.T) {
	const issueBranch = "eng-7-export"
	choose := func(t *testing.T, m Model, issue *linear.Issue) Model {
		t.Helper()
		next, _ := m.Update(form.IssueChosenMsg{Issue: issue})
		return next.(Model)
	}
	issue := &linear.Issue{Title: "Export button", BranchName: issueBranch}
	effortOnly := func(Model) suggestion {
		return suggestion{project: apiRepo, optionsKind: "claude", options: map[string]string{agentopts.EffortOption: "high"}}
	}
	toWeb := func(m Model) suggestion { return moveTo(m, webRepo) }

	tests := []struct {
		name      string
		before    func(*testing.T, Model) Model
		suggested func(Model) suggestion
		since     func(*testing.T, Model) Model
	}{
		{
			// The issue gives a typed title no new text, only a branch.
			"chosen since, under a title typed before",
			func(t *testing.T, m Model) Model { return pressKeys(t, m, "title", rn('m')) },
			toWeb,
			func(t *testing.T, m Model) Model { return choose(t, m, issue) },
		},
		{
			// "None" leaves the branch the issue gave.
			"chosen and dropped before, and only an option suggested",
			func(t *testing.T, m Model) Model { return choose(t, choose(t, m, issue), nil) },
			effortOnly,
			func(_ *testing.T, m Model) Model { return m },
		},
		{
			"chosen and dropped before, and the project moved",
			func(t *testing.T, m Model) Model { return choose(t, choose(t, m, issue), nil) },
			toWeb,
			func(_ *testing.T, m Model) Model { return m },
		},
		{
			"chosen before and dropped since",
			func(t *testing.T, m Model) Model { return choose(t, m, issue) },
			toWeb,
			func(t *testing.T, m Model) Model { return choose(t, m, nil) },
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := tc.before(t, apiForm(t))
			m, cmd := land(t, m, tc.suggested(m))
			m = tc.since(t, answerAll(t, m, cmd))
			m, _ = m.undoSuggestion()
			if got := m.worktree.Branch(); got != issueBranch {
				t.Errorf("branch = %q, want the issue's %q", got, issueBranch)
			}
		})
	}
}

// TestUndo_GivesBackAPlacementChosenBefore: `tab in <space>` goes with the
// project whose space it is, even when the user chose it, so undo owes it
// back, unless they have chosen again since.
func TestUndo_GivesBackAPlacementChosenBefore(t *testing.T) {
	tests := []struct {
		name  string
		since []tea.KeyPressMsg
		want  plan.Placement
	}{
		{"left alone since", nil, plan.PlacementTabIn},
		{"changed since", []tea.KeyPressMsg{keyRight}, plan.PlacementTabHere},
		// Back on the chip the landing left: the same value, now a choice.
		{"changed since, and back", []tea.KeyPressMsg{keyRight, key(tea.KeyLeft, 0)}, plan.PlacementNewSpace},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			apiSpace := herdrc.WorkspaceInfo{
				WorkspaceID: "ws-api", Label: "api",
				Worktree: &herdrc.ContextWorktree{RepoRoot: apiRepo, CheckoutPath: apiRepo},
			}
			m := newTestModel(t, testSetup{
				Git: suggestionGit(), Ctx: herdrc.Context{WorkspaceCwd: apiRepo},
				Workspaces: []herdrc.WorkspaceInfo{apiSpace},
			})
			m = answerAll(t, m, m.initCmds...)
			for range 4 { // Every chip once, so the choice is the user's.
				m = pressKeys(t, m, "placement", keyRight)
			}
			if !m.placementTouched || m.placement.Value() != plan.PlacementTabIn {
				t.Fatalf("setup: placement = %v, touched %v; want tab in api, chosen by hand", m.placement.Value(), m.placementTouched)
			}

			m, cmd := land(t, m, moveTo(m, webRepo))
			m = answerAll(t, m, cmd)
			if m.placement.Value() != plan.PlacementNewSpace {
				t.Fatalf("setup: placement = %v on a project no space holds", m.placement.Value())
			}
			m = pressKeys(t, m, "placement", tc.since...)
			m, _ = m.undoSuggestion()
			if got := m.placement.Value(); got != tc.want {
				t.Errorf("placement = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestUndo_AnEmptyTitleLeavesNoBranchBehind is #417's third "done when":
// gitx.BranchSlug answers an empty title with a session-… name, and the form
// had no branch before the landing.
func TestUndo_AnEmptyTitleLeavesNoBranchBehind(t *testing.T) {
	m := apiForm(t)
	m, landed := land(t, m, fullSuggestion(m))
	m = answerAll(t, m, landed)
	m, checks := m.undoSuggestion()
	m = answerAll(t, m, checks)
	m = answerAll(t, m, m.reactToChanges()...)
	if title, branch := m.title.Value(), m.worktree.Branch(); title != "" || branch != "" {
		t.Errorf("after undo title = %q and branch = %q, want both empty", title, branch)
	}
}

// TestUndo_KeepsWhatWasChangedSince is suggest spec §9.5: one change after
// the landing, in any row, stays through the undo, and every other row goes
// back.
func TestUndo_KeepsWhatWasChangedSince(t *testing.T) {
	// The rows as one line each, so that "every other row" can be compared.
	rows := func(m Model) map[string]string {
		options := m.options.ValuesOf("claude")
		return map[string]string{
			"title":     m.title.Value(),
			"branch":    m.worktree.Branch(),
			"project":   m.dir.Value(),
			"worktree":  map[bool]string{true: "on", false: "off"}[m.worktree.On()],
			"placement": map[plan.Placement]string{plan.PlacementSplitHere: "split", plan.PlacementTabHere: "tab", plan.PlacementNewSpace: "new"}[m.placement.Value()],
			"agent":     m.agent.Value(),
			"model":     options[agentopts.ModelOption],
			"effort":    options[agentopts.EffortOption],
			"mode":      options[permissionModeOption],
		}
	}
	tests := []struct {
		name   string
		change func(*testing.T, Model) Model
		kept   []string
	}{
		{"nothing", func(_ *testing.T, m Model) Model { return m }, nil},
		{"agent", func(t *testing.T, m Model) Model { return pressKeys(t, m, "agent", keyRight) }, []string{"agent"}},
		{"placement", func(t *testing.T, m Model) Model { return pressKeys(t, m, "placement", keyRight, keyRight) }, []string{"placement"}},
		{"effort", func(t *testing.T, m Model) Model { return pressKeys(t, m, "options", keyDown, keyRight) }, []string{"effort"}},
		{"worktree", func(t *testing.T, m Model) Model { return pressKeys(t, m, "worktree", keyRight) }, []string{"worktree"}},
		// The branch is derived again for a title that is now the user's.
		{"title", func(t *testing.T, m Model) Model { return pressKeys(t, m, "title", rn('s')) }, []string{"title", "branch"}},
		{"branch", func(t *testing.T, m Model) Model {
			m = pressKeys(t, m, "worktree", keyRight)
			return pressKeys(t, m, "worktree", keyDown, rn('z'))
		}, []string{"branch", "worktree"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := apiForm(t)
			own := rows(m)
			m, landed := land(t, m, fullSuggestion(m))
			m = answerAll(t, m, landed)
			m = tc.change(t, m)
			changed := rows(m)
			m, checks := m.undoSuggestion()
			m = answerAll(t, m, checks)

			want := maps.Clone(own)
			for _, row := range tc.kept {
				if changed[row] == own[row] {
					t.Fatalf("setup: %s reads %q both before the landing and after the change", row, own[row])
				}
				want[row] = changed[row]
			}
			if got := rows(m); !maps.Equal(got, want) {
				t.Errorf("after undo the rows are\n%v\nwant\n%v", got, want)
			}
		})
	}
}

// TestUndo_AfterTheProjectWasMadeYours is the other half of §9.5: the rows
// that follow from the project stay with it, and only the title and the
// options go back.
func TestUndo_AfterTheProjectWasMadeYours(t *testing.T) {
	t.Run("moved", func(t *testing.T) {
		m := apiForm(t)
		m, landed := land(t, m, fullSuggestion(m))
		m = answerAll(t, m, landed)
		m = answerAll(t, m, chooseProject(t, &m, plainDir)...)
		m, checks := m.undoSuggestion()
		m = answerAll(t, m, checks)
		if got := m.dir.Value(); got != plainDir {
			t.Errorf("project = %q, want the one chosen since, %q", got, plainDir)
		}
		if m.worktree.Enabled() {
			t.Error("the worktree row is another project's")
		}
		if m.title.Value() != "" || m.worktree.Branch() != "" || len(m.options.Values()) != 0 {
			t.Errorf("title %q, branch %q, options %v: want all three given back",
				m.title.Value(), m.worktree.Branch(), m.options.Values())
		}
	})
	t.Run("a base picked in it", func(t *testing.T) {
		m := apiForm(t)
		s := fullSuggestion(m)
		m.projects = memoryFor(map[string]config.ProjectDefaults{webRepo: {Worktree: ptrBool(false)}})
		s.worktree = ptrBool(true)
		m, landed := land(t, m, s)
		m = answerAll(t, m, landed)
		m = pressKeys(t, m, "worktree", keyDown, keyDown, keyDown)
		picked := m.worktree.Base()
		if picked == "" || !m.baseTouched {
			t.Fatal("setup: no base was picked")
		}
		m, checks := m.undoSuggestion()
		m = answerAll(t, m, checks)
		if m.dir.Value() != webRepo || m.worktree.Base() != picked {
			t.Errorf("project %q with base %q, want %q with the base picked there, %q", m.dir.Value(), m.worktree.Base(), webRepo, picked)
		}
		// The base was picked for this worktree. Without it the create would
		// work in the project's own checkout.
		if in := m.buildPlanInput(); !in.UseWorktree || in.BaseRef != picked {
			t.Errorf("worktree %v from %q: want the worktree left with the base picked for it, %q", in.UseWorktree, in.BaseRef, picked)
		}

		// That is now the user's own form. An answer that says the same
		// changes nothing, and one that does not gives it back when undone.
		if _, _, outcome := m.landSuggestion(suggestion{project: webRepo, worktree: ptrBool(true)}); outcome != suggestionChangesNothing {
			t.Errorf("suggesting the worktree that is there = %v, want it to change nothing", outcome)
		}
		m, _ = land(t, m, suggestion{project: webRepo, worktree: ptrBool(false)})
		if m, _ = m.undoSuggestion(); !m.worktree.On() {
			t.Error("undoing a second suggestion gave back the project's default, not the toggle that was there")
		}
	})
	t.Run("a base picked where the form already was", func(t *testing.T) {
		m := apiForm(t)
		m, landed := land(t, m, suggestion{project: apiRepo, title: "Export button", worktree: ptrBool(true)})
		m = answerAll(t, m, landed)
		m = pressKeys(t, m, "worktree", keyDown, keyDown, keyDown)
		if !m.baseTouched {
			t.Fatal("setup: no base was picked")
		}
		m, _ = m.undoSuggestion()
		if !m.worktree.On() || m.title.Value() != "" {
			t.Errorf("worktree %v, title %q: want the worktree left and the title given back", m.worktree.On(), m.title.Value())
		}
	})
	t.Run("yours before the landing", func(t *testing.T) {
		m := apiForm(t)
		m = answerAll(t, m, chooseProject(t, &m, webRepo)...)
		own := m.worktree.On()
		m, _ = land(t, m, suggestion{project: webRepo, worktree: ptrBool(!own)})
		if !m.projectByHand() || m.worktree.On() == own {
			t.Fatal("setup: the toggle did not land in a project chosen by hand")
		}
		if m, _ = m.undoSuggestion(); m.worktree.On() != own {
			t.Error("the toggle stayed, and nothing about the project changed since the landing")
		}
	})
	t.Run("yours before the landing, and a base picked since", func(t *testing.T) {
		m := apiForm(t)
		m.projects = memoryFor(map[string]config.ProjectDefaults{webRepo: {Worktree: ptrBool(false)}})
		m = answerAll(t, m, chooseProject(t, &m, webRepo)...)
		m, landed := land(t, m, suggestion{project: webRepo, worktree: ptrBool(true)})
		m = answerAll(t, m, landed)
		m = pressKeys(t, m, "worktree", keyDown, keyDown, keyDown)
		if !m.baseTouched {
			t.Fatal("setup: no base was picked")
		}
		if m, _ = m.undoSuggestion(); !m.worktree.On() {
			t.Error("undo turned off the worktree whose base was picked since the landing")
		}
	})
}

// TestUndo_ABasePickedBeforeAndAgainSince: the project was already the user's
// by a base they had picked, so only a pick since the landing makes the
// suggested worktree stay, the HEAD row included.
func TestUndo_ABasePickedBeforeAndAgainSince(t *testing.T) {
	// The panel's parts are the toggle, the branch and the base, so a third
	// key moves the base.
	pickBase := func(t *testing.T, m Model) Model { return pressKeys(t, m, "worktree", keyDown, keyDown, keyDown) }
	tests := []struct {
		name     string
		since    []tea.KeyPressMsg
		wantBase string
		want     bool
	}{
		{"nothing", nil, "develop", false},
		{"another base", []tea.KeyPressMsg{keyDown, keyDown, keyDown}, "main", true},
		{"the HEAD row", []tea.KeyPressMsg{keyDown, keyDown, key(tea.KeyUp, 0)}, "", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := apiForm(t)
			// A base can be picked only while the worktree is on. Moving to a
			// project whose default is off turns it off with nobody touching it.
			m.projects = memoryFor(map[string]config.ProjectDefaults{webRepo: {Worktree: ptrBool(true)}, apiRepo: {Worktree: ptrBool(false)}})
			m = answerAll(t, m, chooseProject(t, &m, webRepo)...)
			m = pickBase(t, m)
			m = answerAll(t, m, chooseProject(t, &m, apiRepo)...)
			if !m.baseTouched || m.worktreeTouched || m.worktree.On() {
				t.Fatalf("setup: base picked %v, toggle touched %v, on %v", m.baseTouched, m.worktreeTouched, m.worktree.On())
			}

			m, cmd := land(t, m, suggestion{project: apiRepo, worktree: ptrBool(true)})
			m = pressKeys(t, answerAll(t, m, cmd), "worktree", tc.since...)
			if got := m.worktree.Base(); got != tc.wantBase {
				t.Fatalf("setup: base = %q, want %q", got, tc.wantBase)
			}
			if m, _ = m.undoSuggestion(); m.worktree.On() != tc.want {
				t.Errorf("worktree = %v, want %v", m.worktree.On(), tc.want)
			}
		})
	}
}

// TestUndo_WhatMakesTheProjectYours takes each way on its own (suggest spec
// §10.1): typing a path both moves the row and fills its filter. Moving goes
// to another checkout of the same repository, where the suggestion stands.
func TestUndo_WhatMakesTheProjectYours(t *testing.T) {
	const filter = "repo"
	emptyFilter := slices.Repeat([]tea.KeyPressMsg{keyBackspace}, len(filter))
	typeFilter := make([]tea.KeyPressMsg, 0, len(filter))
	for _, r := range filter {
		typeFilter = append(typeFilter, rn(r))
	}
	tests := []struct {
		name          string
		before, since []tea.KeyPressMsg
		wantProject   string
		wantLeftOn    bool
	}{
		{"nothing", nil, nil, webRepo, false},
		{"the row moved", nil, []tea.KeyPressMsg{keyDown}, webLane, true},
		{"the row moved before", []tea.KeyPressMsg{keyDown}, nil, webLane, false},
		{"the row moved before, and again since", []tea.KeyPressMsg{keyDown}, []tea.KeyPressMsg{key(tea.KeyUp, 0)}, webRepo, true},
		{"its filter typed in", nil, typeFilter, webRepo, true},
		{"a filter typed before", typeFilter, nil, webRepo, false},
		{"a filter typed before and emptied since", typeFilter, emptyFilter, webRepo, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			git := suggestionGit()
			git.primary = map[string]string{webLane: webRepo}
			m := newTestModel(t, testSetup{Git: git, Ctx: herdrc.Context{WorkspaceCwd: webRepo}})
			m = answerAll(t, m, m.initCmds...)
			m.projectCandidates = []string{webRepo, webLane}
			m.supplyDirCandidates(m.projectCandidates)

			m = pressKeys(t, m, "dir", tc.before...)
			m = answerAll(t, m, m.scheduleDirCheck(m.dir.Value()))
			m, cmd := land(t, m, suggestion{project: m.dir.Value(), worktree: ptrBool(true)})
			m = pressKeys(t, answerAll(t, m, cmd), "dir", tc.since...)
			if got := m.dir.Value(); got != tc.wantProject {
				t.Fatalf("setup: the project row is on %q, want %q", got, tc.wantProject)
			}
			if m, _ = m.undoSuggestion(); m.worktree.On() != tc.wantLeftOn {
				t.Errorf("worktree = %v, want %v", m.worktree.On(), tc.wantLeftOn)
			}
		})
	}
}

// TestUndo_InAnotherCheckoutOfTheRepository: moving there by hand keeps the
// suggested worktree, because it is the same project (suggest spec §10.2).
// So does undo, whether that checkout's check answers before it or after.
func TestUndo_InAnotherCheckoutOfTheRepository(t *testing.T) {
	for _, answersFirst := range []bool{true, false} {
		git := suggestionGit()
		git.primary = map[string]string{webLane: webRepo}
		m := apiFormWith(t, testSetup{Git: git})
		m.projects = memoryFor(map[string]config.ProjectDefaults{webRepo: {Worktree: ptrBool(false)}})
		s := moveTo(m, webRepo)
		s.worktree = ptrBool(true)
		m, cmd := land(t, m, s)
		m = answerAll(t, m, cmd)

		checks := chooseProject(t, &m, webLane)
		if answersFirst {
			m = answerAll(t, m, checks...)
			m, _ = m.undoSuggestion()
		} else {
			m, _ = m.undoSuggestion()
			m = answerAll(t, m, checks...)
		}
		if m.dir.Value() != webLane || m.projectKey != webRepo {
			t.Fatalf("setup: the form is on %q with the key %q", m.dir.Value(), m.projectKey)
		}
		if !m.worktree.On() {
			t.Errorf("with the check answered first %v, undo turned the worktree off", answersFirst)
		}
	}
}

// TestUndo_GivesBackTheLineAboutTheBaseWithTheToggle: without a worktree the
// base does not matter and nothing is said about it.
func TestUndo_GivesBackTheLineAboutTheBaseWithTheToggle(t *testing.T) {
	const base = "develop"
	git := suggestionGit()
	git.commits = map[string]string{apiRepo + " " + base: "0a1b2c3"}
	git.behind = map[string]fakeBehind{apiRepo + " " + base: {upstream: "origin/" + base, count: 7}}
	m := newTestModel(t, testSetup{
		Git: git, Ctx: herdrc.Context{WorkspaceCwd: apiRepo},
		Projects: memoryFor(map[string]config.ProjectDefaults{apiRepo: {Base: base, Worktree: ptrBool(true)}}),
	})
	m = answerAll(t, m, m.initCmds...)
	before := frames(t, m)
	if !strings.Contains(before["worktree"], "behind") {
		t.Fatalf("setup: nothing is said about the base:\n%s", before["worktree"])
	}
	m, cmd := land(t, m, suggestion{project: apiRepo, worktree: ptrBool(false)})
	m = answerAll(t, m, cmd)
	m, _ = m.undoSuggestion()
	assertFrames(t, frames(t, m), before)
}

// TestUndo_LeavesTheLineAboutABasePickedSince: the project and its base stay,
// and so does what is said about them, without going away first.
func TestUndo_LeavesTheLineAboutABasePickedSince(t *testing.T) {
	git := suggestionGit()
	m := apiFormWith(t, testSetup{Git: git})
	s := fullSuggestion(m)
	m.projects = memoryFor(map[string]config.ProjectDefaults{webRepo: {Worktree: ptrBool(false)}})
	s.worktree = ptrBool(true)
	m, cmd := land(t, m, s)
	m = answerAll(t, m, cmd)
	git.behind = map[string]fakeBehind{}
	for _, branch := range git.listBranchesResult {
		git.behind[webRepo+" "+branch] = fakeBehind{upstream: "origin/" + branch, count: 7}
	}
	m = pressKeys(t, m, "worktree", keyDown, keyDown, keyDown)
	m = answerAll(t, m, m.scheduleBaseBehind(true))
	note := m.baseBehindNote
	if !m.baseTouched || note == "" {
		t.Fatalf("setup: base picked %v, with the line %q about it", m.baseTouched, note)
	}
	m, _ = m.undoSuggestion()
	if m.baseBehindNote != note {
		t.Errorf("the line about the picked base is %q, want %q", m.baseBehindNote, note)
	}
}

// TestUndo_GivesBackThatAnEmptiedTitleWasTypedIn: an issue chosen later does
// not fill such a title.
func TestUndo_GivesBackThatAnEmptiedTitleWasTypedIn(t *testing.T) {
	m := pressKeys(t, apiForm(t), "title", rn('m'), keyBackspace)
	m, _ = land(t, m, suggestion{project: apiRepo, title: "Export button"})
	m, _ = m.undoSuggestion()
	if m.title.Value() != "" || !m.title.Touched() {
		t.Errorf("title %q, touched %v: want it empty and typed in", m.title.Value(), m.title.Touched())
	}
}

// TestUndo_ALateAnswerChangesNothing: every check the landing scheduled
// answers after the undo.
func TestUndo_ALateAnswerChangesNothing(t *testing.T) {
	m := apiForm(t)
	before := frames(t, m)
	m, landed := land(t, m, fullSuggestion(m))

	// Past the debounces, so that what is late is each check's answer.
	var late []tea.Msg
	for _, debounce := range flatten(landed) {
		next, check := m.Update(debounce)
		m = next.(Model)
		if check == nil {
			continue
		}
		late = append(late, flatten(check)...)
	}
	if len(late) < 2 {
		t.Fatalf("setup: only %d checks are out, want the base list's and the title's", len(late))
	}
	settled, ok := m.scheduleBaseSettle()().(baseSettledMsg)
	if !ok {
		t.Fatal("setup: the landing's base has no check")
	}
	late = append(late, settled)

	m, checks := m.undoSuggestion()
	for _, answer := range late {
		next, _ := m.Update(answer)
		m = next.(Model)
	}
	assertFrames(t, frames(t, m), before)
	m = answerAll(t, m, checks)
	assertFrames(t, frames(t, m), before)
}

// TestUndo_ThenCreateAtOnce: ⌃S straight after the undo creates the user's
// own form, with nothing of the suggestion in it.
func TestUndo_ThenCreateAtOnce(t *testing.T) {
	m := apiForm(t)
	m = pressKeys(t, m, "title", rn('m'))
	m = answerAll(t, m, m.scheduleDirCheck(apiRepo))
	want := m.buildPlanInput()
	m, _ = land(t, m, fullSuggestion(m))
	m, checks := m.undoSuggestion()

	next, _ := m.Update(form.SubmitMsg{})
	m = next.(Model)
	if !m.submitHeld {
		t.Fatal("the create did not wait for the restored form's checks")
	}
	m = answerAll(t, m, checks)
	if !m.submitting {
		t.Fatal("every check has answered and the create is still waiting")
	}
	if got := m.submitInput; got.ProjectDir != want.ProjectDir || got.UseWorktree != want.UseWorktree ||
		got.Title != want.Title || got.Branch != want.Branch || got.BaseRef != want.BaseRef ||
		got.Placement != want.Placement || len(got.AgentOptions) != 0 {
		t.Errorf("the create would use\n%+v\nwant\n%+v", got, want)
	}
}

// TestUndo_ChecksAProjectWhoseCheckNeverAnswered: the landing retired the
// opening project's check, so undo has to ask again, and only then.
func TestUndo_ChecksAProjectWhoseCheckNeverAnswered(t *testing.T) {
	m := newTestModel(t, testSetup{
		Git: suggestionGit(), Ctx: herdrc.Context{WorkspaceCwd: apiRepo},
		Projects: memoryFor(map[string]config.ProjectDefaults{apiRepo: {Worktree: ptrBool(true)}}),
	})
	m, _ = land(t, m, moveTo(m, webRepo))
	m, checks := m.undoSuggestion()
	if !m.dirCheckPending() {
		t.Fatal("undo took an unanswered project for a checked one")
	}
	m = answerAll(t, m, checks)
	if m.dirCheckPending() || m.projectKey != apiRepo || !m.worktree.On() {
		t.Errorf("pending %v, key %q, worktree on %v: want apiRepo checked and its default applied",
			m.dirCheckPending(), m.projectKey, m.worktree.On())
	}
}

// TestUndo_ChecksAProjectWhoseCheckTimedOut: a check that gave up is not an
// answer (#202), so there is no verdict for undo to put back.
func TestUndo_ChecksAProjectWhoseCheckTimedOut(t *testing.T) {
	m := newTestModel(t, testSetup{Git: suggestionGit(), Ctx: herdrc.Context{WorkspaceCwd: apiRepo}})
	next, _ := m.Update(dirResultMsg{req: request{version: m.reqs.dir, key: apiRepo}, timedOut: true})
	m = next.(Model)
	m, _ = land(t, m, moveTo(m, webRepo))
	m, checks := m.undoSuggestion()
	if !m.dirCheckPending() {
		t.Fatal("undo put back a verdict nobody gave")
	}
	if m = answerAll(t, m, checks); m.projectKey != apiRepo || m.dirUnknown {
		t.Errorf("key %q, unknown %v: want apiRepo checked", m.projectKey, m.dirUnknown)
	}
}

// TestUndo_ChecksItAgainAfterASecondLanding: the second landing starts from a
// project whose check the first one retired, and that is still unanswered.
func TestUndo_ChecksItAgainAfterASecondLanding(t *testing.T) {
	m := newTestModel(t, testSetup{Git: suggestionGit(), Ctx: herdrc.Context{WorkspaceCwd: apiRepo}})
	m, _ = land(t, m, moveTo(m, webRepo))
	m, _ = land(t, m, moveTo(m, plainDir))
	m, checks := m.undoSuggestion()
	if m = answerAll(t, m, checks); m.projectKey != apiRepo {
		t.Errorf("the form is on %q with the key %q: its project was never checked", m.dir.Value(), m.projectKey)
	}
}

// TestUndo_GivesBackAClearedMemory: ⌃R⌃R left the project's memory out, and
// moving away ends that. Undo is not a move back, so the clear still holds.
func TestUndo_GivesBackAClearedMemory(t *testing.T) {
	m := apiForm(t)
	next, _ := m.Update(form.ClearRequestedMsg{})
	m = next.(Model)
	m = answerAll(t, m, m.initCmds...) // Not the whole Cmd: the cursor's blink never settles.
	if got := m.placement.Value(); got != plan.PlacementNewSpace {
		t.Fatalf("setup: placement = %v after the clear, want the built-in default", got)
	}
	m, _ = land(t, m, moveTo(m, webRepo))
	m, checks := m.undoSuggestion()
	m = answerAll(t, m, checks)
	m = answerAll(t, m, m.scheduleDirCheck(apiRepo))
	if got := m.placement.Value(); got != plan.PlacementNewSpace {
		t.Errorf("placement = %v: the cleared project's memory came back", got)
	}
}

// TestClear_DropsTheSuggestion: the rebuilt form has nothing to undo.
func TestClear_DropsTheSuggestion(t *testing.T) {
	m := apiForm(t)
	m, _ = land(t, m, fullSuggestion(m))
	next, _ := m.Update(form.ClearRequestedMsg{})
	if m = next.(Model); m.landing.active || m.worktreeIsSuggested() {
		t.Error("the cleared form still carries a suggestion")
	}
}

// --- a second landing ----------------------------------------------------------

// TestSecondLanding_StartsFromYourOwnForm: whatever the second answer names,
// the form ends as if the first had never landed, and undo returns to the
// user's own.
func TestSecondLanding_StartsFromYourOwnForm(t *testing.T) {
	seconds := map[string]func(Model) suggestion{
		"the same project": func(m Model) suggestion {
			s := moveTo(m, webRepo)
			s.title = "Second"
			return s
		},
		"another project": func(m Model) suggestion {
			s := moveTo(m, plainDir)
			s.title = "Second"
			return s
		},
		"no project": func(Model) suggestion {
			return suggestion{project: apiRepo, projectKey: apiRepo, title: "Second", worktree: ptrBool(true)}
		},
		"nothing at all": func(Model) suggestion { return suggestion{project: apiRepo, projectKey: apiRepo} },
	}
	for name, second := range seconds {
		t.Run(name, func(t *testing.T) {
			// The form the second answer alone gives.
			alone := apiForm(t)
			var cmd tea.Cmd
			alone, cmd, _ = alone.landSuggestion(second(alone))
			alone = answerAll(t, alone, cmd)

			m := apiForm(t)
			before := frames(t, m)
			m, cmd = land(t, m, fullSuggestion(m))
			m = answerAll(t, m, cmd)
			m, cmd = land(t, m, second(m))
			m = answerAll(t, m, cmd)
			assertFrames(t, frames(t, m), frames(t, alone))

			m, cmd = m.undoSuggestion()
			assertFrames(t, frames(t, m), before)
			m = answerAll(t, m, cmd)
			assertFrames(t, frames(t, m), before)
		})
	}
}

// TestSecondLanding_BackToAProjectNobodyChecked: the first landing retired
// the user's own project's check, so a second answer that returns there
// needs one before it can land, and moves nothing until it has it.
func TestSecondLanding_BackToAProjectNobodyChecked(t *testing.T) {
	m := newTestModel(t, testSetup{Git: suggestionGit(), Ctx: herdrc.Context{WorkspaceCwd: apiRepo}})
	m, cmd := land(t, m, moveTo(m, webRepo))
	m = answerAll(t, m, cmd)
	back := suggestion{project: apiRepo, projectKey: apiRepo, title: "Second", worktree: ptrBool(true)}

	m, _, outcome := m.landSuggestion(back)
	if outcome != suggestionNeedsOwnProjectChecked || m.dir.Value() != webRepo {
		t.Fatalf("landing = %v on %q, want it to ask for a check and move nothing", outcome, m.dir.Value())
	}
	back.check = checked(m, m.ownValues().project)
	m, cmd = land(t, m, back)
	m = answerAll(t, m, cmd)
	if m.dir.Value() != apiRepo || !m.worktree.On() || m.title.Value() != "Second" || m.dirCheckPending() {
		t.Errorf("project %q, worktree %v, title %q, pending %v", m.dir.Value(), m.worktree.On(), m.title.Value(), m.dirCheckPending())
	}
}

// TestSecondLanding_TheOwnProjectsCheckIsKept: the answer that went back to
// the user's own project brought its check, so undoing it has nothing left to
// ask, and the worktree row does not go inert under the focus meanwhile.
func TestSecondLanding_TheOwnProjectsCheckIsKept(t *testing.T) {
	m := newTestModel(t, testSetup{
		Git: suggestionGit(), Ctx: herdrc.Context{WorkspaceCwd: apiRepo},
		Projects: memoryFor(map[string]config.ProjectDefaults{apiRepo: {Base: "develop"}}),
	})
	m, cmd := land(t, m, moveTo(m, webRepo))
	m = answerAll(t, m, cmd)
	back := suggestion{project: apiRepo, projectKey: apiRepo, title: "Second", worktree: ptrBool(true)}
	back.check = checked(m, m.ownValues().project)
	m, cmd = land(t, m, back)
	if m = answerAll(t, m, cmd); m.baseSettlePending() {
		t.Error("the own project's base was never checked, so a create would wait for good")
	}
	m.form.FocusByID("worktree")

	m, _ = m.undoSuggestion()
	if m.dirCheckPending() || !m.worktree.Enabled() || m.form.FocusedID() != "worktree" {
		t.Errorf("check pending %v, worktree row live %v, focus on %s: want the checked project as it was",
			m.dirCheckPending(), m.worktree.Enabled(), m.form.FocusedID())
	}
	if m.title.Value() != "" || m.worktree.On() {
		t.Errorf("title %q, worktree %v: want neither", m.title.Value(), m.worktree.On())
	}
}

// TestSecondLanding_BackToAProjectThatWasChecked: the user's own form is kept
// whole, so it is given back from there, and a check the answer brings is not
// applied over it. Such a check would derive the branch again.
func TestSecondLanding_BackToAProjectThatWasChecked(t *testing.T) {
	const issueBranch = "eng-7-export"
	for name, bringsCheck := range map[string]bool{"with its check": true, "without": false} {
		t.Run(name, func(t *testing.T) {
			// An issue chosen and dropped leaves a branch no title gives.
			m := pressKeys(t, apiForm(t), "title", rn('m'))
			for _, issue := range []*linear.Issue{{Title: "Export", BranchName: issueBranch}, nil} {
				next, cmd := m.Update(form.IssueChosenMsg{Issue: issue})
				m = answerAll(t, next.(Model), cmd)
			}
			before := frames(t, m)

			m, cmd := land(t, m, moveTo(m, webRepo))
			m = answerAll(t, m, cmd)
			back := suggestion{project: apiRepo, projectKey: apiRepo, worktree: ptrBool(true)}
			if bringsCheck {
				back.check = checked(m, apiRepo)
			}
			m, cmd = land(t, m, back)
			if got := m.worktree.Branch(); got != issueBranch {
				t.Errorf("branch = %q once back on the own project, want %q", got, issueBranch)
			}
			m = answerAll(t, m, cmd)
			m, _ = m.undoSuggestion()
			assertFrames(t, frames(t, m), before)
		})
	}
}

// TestUndo_AsksAgainAboutABaseWhoseCheckGaveUp: going back to the own project
// checks its base again. That check can give up, which refuses a create, and
// the form the user had was not refused.
func TestUndo_AsksAgainAboutABaseWhoseCheckGaveUp(t *testing.T) {
	gaveUp := func(m Model) Model {
		next, _ := m.Update(baseSettledMsg{version: m.reqs.baseSettle, timedOut: true})
		return next.(Model)
	}
	back := suggestion{project: apiRepo, projectKey: apiRepo, worktree: ptrBool(true)}

	t.Run("since the landing", func(t *testing.T) {
		m := apiForm(t)
		before := frames(t, m)
		m, cmd := land(t, m, moveTo(m, webRepo))
		m = answerAll(t, m, cmd)
		m, _ = land(t, m, back)
		m = pressKeys(t, gaveUp(m), "prompt", rn('x'), keyBackspace) // So that no row has moved since.
		if !strings.Contains(focusedFrame(t, m, "worktree"), "couldn't check") {
			t.Fatal("setup: the form does not say that the base check gave up")
		}
		m, cmd = m.undoSuggestion()
		m.worktree.SetOn(true) // The line shows only under a worktree.
		if strings.Contains(focusedFrame(t, m, "worktree"), "couldn't check") {
			t.Error("the form still refuses a base that is being checked again")
		}
		m.worktree.SetOn(false)
		if m.baseUnknown() || !m.baseSettlePending() {
			t.Errorf("after the undo the base is unknown %v, being checked %v; want it checked again", m.baseUnknown(), m.baseSettlePending())
		}
		m = answerAll(t, m, cmd)
		assertFrames(t, frames(t, m), before)
		if m.baseSettlePending() {
			t.Error("undo did not hand out the base check it started, so a create would wait for good")
		}
	})
	t.Run("before the landing", func(t *testing.T) {
		m := gaveUp(apiForm(t))
		m, _ = land(t, m, back)
		if m, _ = m.undoSuggestion(); !m.baseUnknown() {
			t.Error("undo took back a refusal that was there before the landing")
		}
	})
	// Nothing checks a picked base a second time, so its refusal has to stay.
	pickedGaveUp := func(t *testing.T, m Model) Model {
		next, _ := m.Update(baseSettledMsg{version: m.reqs.baseSettle, chosen: m.worktree.Base(), timedOut: true})
		m = next.(Model)
		if !m.baseTouched || !m.baseUnknown() {
			t.Fatal("setup: the picked base is not unknown")
		}
		return m
	}
	t.Run("about a base picked since", func(t *testing.T) {
		m, _ := land(t, apiForm(t), back)
		m = pickedGaveUp(t, pressKeys(t, m, "worktree", keyDown, keyDown, keyDown))
		if m, _ = m.undoSuggestion(); !m.baseUnknown() {
			t.Error("undo let a create branch from a picked base nobody could check")
		}
	})
	t.Run("about a base picked before", func(t *testing.T) {
		m := apiForm(t)
		m.projects = memoryFor(map[string]config.ProjectDefaults{apiRepo: {Worktree: ptrBool(true)}})
		m = answerAll(t, m, m.scheduleDirCheck(apiRepo))
		m = pressKeys(t, m, "worktree", keyDown, keyDown, keyDown)
		m, _ = land(t, m, suggestion{project: apiRepo, title: "Export button"})
		m = pickedGaveUp(t, m)
		if m, _ = m.undoSuggestion(); !m.baseUnknown() {
			t.Error("undo let a create branch from a picked base nobody could check")
		}
	})
}

// TestSecondLanding_ThatBringsNothing still takes the first one off, so it is
// a landing, and its checks are owed.
func TestSecondLanding_ThatBringsNothing(t *testing.T) {
	m, _ := land(t, apiForm(t), suggestion{project: apiRepo, title: "Export button"})
	m, checks := land(t, m, suggestion{project: apiRepo})
	if m = answerAll(t, m, checks); m.title.Value() != "" || m.worktree.Branch() != "" {
		t.Errorf("title %q, branch %q: want the user's own form", m.title.Value(), m.worktree.Branch())
	}
}

// TestLanding_BringsTheOwnProjectsFirstCheck: asked as the popup opened, about
// a project whose own check is still out. The answer's check is the one that
// counts, so everything a project's check leads to has to follow from it.
func TestLanding_BringsTheOwnProjectsFirstCheck(t *testing.T) {
	git := suggestionGit()
	git.listBranchesResult = []string{"api-only"}
	m := newTestModel(t, testSetup{Git: git, Ctx: herdrc.Context{WorkspaceCwd: apiRepo}})
	m, cmd := land(t, m, moveTo(m, apiRepo))
	m = answerAll(t, m, cmd)
	m.worktree.SetOn(true)
	if m.dirCheckPending() || !strings.Contains(focusedFrame(t, m, "worktree"), "api-only") {
		t.Errorf("check pending %v, and the panel reads\n%s", m.dirCheckPending(), focusedFrame(t, m, "worktree"))
	}
	if m, _ = m.undoSuggestion(); m.dir.Value() != apiRepo || m.dirCheckPending() {
		t.Errorf("undo left %q with its check pending %v", m.dir.Value(), m.dirCheckPending())
	}
}

// TestSecondLanding_KeepsTheOwnBehindNote: the line about the own project's
// base comes back in the undo's own update, however many answers landed, and
// no suggested project's line comes back with it.
func TestSecondLanding_KeepsTheOwnBehindNote(t *testing.T) {
	const base = "develop"
	for name, tc := range map[string]struct {
		openOn, first, second string
		wantNote              bool
	}{
		"the own base is behind":       {apiRepo, webRepo, "/repo-other", true},
		"the first suggestion's is":    {plainDir, apiRepo, webRepo, false},
		"and the second goes back too": {apiRepo, webRepo, plainDir, true},
	} {
		t.Run(name, func(t *testing.T) {
			git := suggestionGit()
			git.commits = map[string]string{apiRepo + " " + base: "0a1b2c3"}
			git.listBranchesResult = []string{base}
			git.behind = map[string]fakeBehind{apiRepo + " " + base: {upstream: "origin/" + base, count: 7}}
			m := newTestModel(t, testSetup{
				Git: git, Ctx: herdrc.Context{WorkspaceCwd: tc.openOn},
				Projects: memoryFor(map[string]config.ProjectDefaults{apiRepo: {Base: base, Worktree: ptrBool(true)}}),
			})
			m = answerAll(t, m, m.initCmds...)
			before := frames(t, m)
			if got := m.baseBehindNote != ""; got != tc.wantNote {
				t.Fatalf("setup: the own base has a note %v, want %v", got, tc.wantNote)
			}
			for _, project := range []string{tc.first, tc.second} {
				var cmd tea.Cmd
				m, cmd = land(t, m, moveTo(m, project))
				m = answerAll(t, m, cmd)
			}
			m, checks := m.undoSuggestion()
			assertFrames(t, frames(t, m), before)
			m = answerAll(t, m, checks)
			assertFrames(t, frames(t, m), before)
		})
	}
}

// TestUndo_ALateBehindAnswerIsDropped: it is about the suggested project's
// base, and the own one has the same name.
func TestUndo_ALateBehindAnswerIsDropped(t *testing.T) {
	m := apiForm(t)
	m, _ = land(t, m, suggestion{project: apiRepo, worktree: ptrBool(true)})
	late := baseBehindMsg{version: m.reqs.baseBehind, note: "local develop is 7 commits behind origin/develop"}
	m, _ = m.undoSuggestion()
	next, _ := m.Update(late)
	if got := next.(Model).baseBehindNote; got != "" {
		t.Errorf("after the undo the form says %q, which is about the undone worktree", got)
	}
}

// TestOwnValues_OfAnotherAgentHoldNoneOfTheReplacedOptions: the options
// replaced were claude's, and the user has since switched to codex.
func TestOwnValues_OfAnotherAgentHoldNoneOfTheReplacedOptions(t *testing.T) {
	seeded := config.AgentsConfig{Options: map[string]agentopts.Values{"claude": {agentopts.ModelOption: "opus"}}}
	m := apiFormWith(t, testSetup{Config: config.Config{Agents: seeded}})
	m, _ = land(t, m, suggestion{project: apiRepo, optionsKind: "claude", options: map[string]string{agentopts.ModelOption: "sonnet"}})
	m = pressKeys(t, m, "agent", keyRight)
	if own := m.ownValues(); own.agentKind == "claude" || len(own.options) != 0 {
		t.Errorf("%s is said to have %v", own.agentKind, own.options)
	}
}

// TestOwnValues_AreWhatUndoWouldLeave: the next question is built from them,
// and one answer must not be taken for the user's choice by the next
// (suggest spec §6.1).
func TestOwnValues_AreWhatUndoWouldLeave(t *testing.T) {
	options := config.AgentsConfig{Options: map[string]agentopts.Values{"claude": {agentopts.ModelOption: "opus[1m]"}}}
	m := apiFormWith(t, testSetup{Config: config.Config{Agents: options}})
	s := fullSuggestion(m)
	s.options[agentopts.ModelOption] = "haiku"
	m, cmd := land(t, m, s)
	m = answerAll(t, m, cmd)
	m = pressKeys(t, m, "options", keyDown, keyRight) // The effort is now the user's.

	got := m.ownValues()
	m, _ = m.undoSuggestion()
	want := ownValues{project: m.dir.Value(), agentKind: m.agent.Value(), options: m.options.Values()}
	if got.project != want.project || got.agentKind != want.agentKind || !maps.Equal(got.options, want.options) {
		t.Errorf("ownValues = %+v, and undo left %+v", got, want)
	}
	if got.project != apiRepo || got.agentKind != "claude" || got.options[agentopts.ModelOption] != "opus[1m]" || got.options[agentopts.EffortOption] == "" {
		t.Errorf("ownValues = %+v, want apiRepo, config.toml's model and the effort set by hand", got)
	}
}

// TestOwnValues_AgentIsTheOwnProjects: the suggested project brought codex
// with it, and the next question offers the options of the user's own agent.
func TestOwnValues_AgentIsTheOwnProjects(t *testing.T) {
	m := apiForm(t)
	m.projects = memoryFor(map[string]config.ProjectDefaults{webRepo: {Kind: "codex"}})
	m, _ = land(t, m, moveTo(m, webRepo))
	if got := m.ownValues().agentKind; m.agent.Value() != "codex" || got != "claude" {
		t.Errorf("own agent = %q with %q on the row, want claude under codex", got, m.agent.Value())
	}
	m = pressKeys(t, m, "agent", keyRight)
	if got := m.ownValues().agentKind; got != m.agent.Value() {
		t.Errorf("own agent = %q, want the one set by hand, %q", got, m.agent.Value())
	}
}

// --- titles and issues -----------------------------------------------------------

// TestSuggestedTitle_AnIssueMakesItYours, even one that reads the same: undo
// then has no title to take back.
func TestSuggestedTitle_AnIssueMakesItYours(t *testing.T) {
	m := apiForm(t)
	m, _ = land(t, m, fullSuggestion(m))
	next, _ := m.Update(form.IssueChosenMsg{Issue: &linear.Issue{Title: "Export button", BranchName: "eng-7-export"}})
	m, _ = next.(Model).undoSuggestion()
	if title, branch := m.title.Value(), m.worktree.Branch(); title != "Export button" || branch != "eng-7-export" {
		t.Errorf("title %q, branch %q: undo took back what the issue gave", title, branch)
	}
}

// --- memory (suggest spec §10.3) ---------------------------------------------------

// TestMemory_ASuggestedWorktreeIsNotRemembered, in either file, and one the
// user touched afterwards is.
func TestMemory_ASuggestedWorktreeIsNotRemembered(t *testing.T) {
	const on, off, none = "on", "off", "none"
	read := func(v *bool) string {
		if v == nil {
			return none
		}
		return map[bool]string{true: on, false: off}[*v]
	}
	tests := []struct {
		name        string
		remembered  *bool
		lastUsed    *bool
		toggleAfter int
		wantProject string
		wantLast    string
	}{
		{"nothing remembered", nil, nil, 0, none, none},
		{"a value there already", ptrBool(false), ptrBool(false), 0, off, off},
		{"touched afterwards, and back", nil, nil, 2, on, on},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			memory := map[string]config.ProjectDefaults{webRepo: {Kind: "claude", Worktree: tc.remembered}}
			m := newTestModel(t, testSetup{
				Git: suggestionGit(), Ctx: herdrc.Context{WorkspaceCwd: plainDir},
				Projects: memoryFor(memory), State: config.State{LastWorktree: tc.lastUsed},
			})
			m = answerAll(t, m, m.initCmds...)
			s := moveTo(m, webRepo)
			s.title, s.worktree = "Export button", ptrBool(true)
			m, cmd := land(t, m, s)
			m = answerAll(t, m, cmd)
			for range tc.toggleAfter {
				m = pressKeys(t, m, "worktree", keyRight)
			}
			if !m.worktree.On() {
				t.Fatal("setup: the worktree is off")
			}

			m.submitInput = m.buildPlanInput()
			m.persistStateCmd()()
			projects, err := config.LoadProjects(m.stateDir)
			if err != nil {
				t.Fatal(err)
			}
			state, err := config.LoadState(m.stateDir)
			if err != nil {
				t.Fatal(err)
			}
			entry, _ := projects.Get(webRepo)
			if got := read(entry.Worktree); got != tc.wantProject {
				t.Errorf("projects.json remembers %s, want %s", got, tc.wantProject)
			}
			if got := read(state.LastWorktree); got != tc.wantLast {
				t.Errorf("last-used.json remembers %s, want %s", got, tc.wantLast)
			}
			if !slices.Contains(state.Recents, webRepo) {
				t.Error("the suggested project did not join the recents")
			}
		})
	}
}

// TestMemory_ASuggestedWorktreeLeftByAnUndo: a base was picked for it, so undo
// leaves it on. Nobody chose the toggle itself, so it is still neither
// remembered nor the repository's own, whatever is suggested after that.
func TestMemory_ASuggestedWorktreeLeftByAnUndo(t *testing.T) {
	titled := suggestion{project: webRepo, title: "Second"}
	tests := []struct {
		name  string
		after func(*testing.T, Model) Model
	}{
		{"undone", func(_ *testing.T, m Model) Model { return m }},
		{"undone, and another suggested", func(t *testing.T, m Model) Model {
			m, _ = land(t, m, titled)
			return m
		}},
		{"undone, and another suggested and undone", func(t *testing.T, m Model) Model {
			m, _ = land(t, m, titled)
			m, _ = m.undoSuggestion()
			return m
		}},
		{"undone, and the toggle suggested off and undone", func(t *testing.T, m Model) Model {
			m, _ = land(t, m, suggestion{project: webRepo, worktree: ptrBool(false)})
			m, _ = m.undoSuggestion()
			return m
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			git := suggestionGit()
			git.listBranchesResult = []string{"develop", "main"}
			m, _ := repoConfigModel(t, webRepo, testSetup{Git: git}, map[string]config.RepoConfig{
				webRepo: {DefaultWorktree: ptrBool(false)},
			})
			m, cmd := land(t, m, suggestion{project: webRepo, title: "First", worktree: ptrBool(true)})
			m = answerAll(t, m, cmd)
			m = pressKeys(t, m, "worktree", keyDown, keyDown, keyDown)
			m, _ = m.undoSuggestion()
			m = tc.after(t, m)
			if !m.baseTouched || !m.worktree.On() {
				t.Fatalf("setup: base picked %v, worktree %v", m.baseTouched, m.worktree.On())
			}

			if strings.Contains(focusedFrame(t, m, "worktree"), provenanceLine) {
				t.Error("the panel says the worktree came from .herdr-draft.toml, which turns it off")
			}
			m.submitInput = m.buildPlanInput()
			m.persistStateCmd()()
			projects, err := config.LoadProjects(m.stateDir)
			if err != nil {
				t.Fatal(err)
			}
			state, err := config.LoadState(m.stateDir)
			if err != nil {
				t.Fatal(err)
			}
			if entry, _ := projects.Get(webRepo); entry.Worktree != nil || state.LastWorktree != nil {
				t.Errorf("the next session inherits it: projects.json %v, last-used.json %v", entry.Worktree != nil, state.LastWorktree != nil)
			}
		})
	}
}

// TestMemory_AfterAnUndoIsTheOwnProjects: the create is remembered under the
// project it was made in.
func TestMemory_AfterAnUndoIsTheOwnProjects(t *testing.T) {
	m := newTestModel(t, testSetup{Git: suggestionGit(), Ctx: herdrc.Context{WorkspaceCwd: apiRepo}})
	m = answerAll(t, m, m.initCmds...)
	m, _ = land(t, m, moveTo(m, webRepo))
	m, _ = m.undoSuggestion()
	m.submitInput = m.buildPlanInput()
	m.persistStateCmd()()
	projects, err := config.LoadProjects(m.stateDir)
	if err != nil {
		t.Fatal(err)
	}
	if keys := slices.Collect(maps.Keys(projects.Entries)); !slices.Equal(keys, []string{apiRepo}) {
		t.Errorf("projects.json remembers %v, want %s alone", keys, apiRepo)
	}
}

// --- the rows that answer for themselves -------------------------------------------

// TestSuggestion_AsksThePickerAboutWhatIsOnScreen: the account row says who
// pays, so a landing and an undo each ask again, once, about the project, the
// model and the effort they left on screen.
func TestSuggestion_AsksThePickerAboutWhatIsOnScreen(t *testing.T) {
	withOptions := func(s suggestion) suggestion {
		s.optionsKind = "claude"
		s.options = map[string]string{agentopts.ModelOption: "opus", agentopts.EffortOption: "high"}
		return s
	}
	tests := []struct {
		name      string
		suggested func(Model) suggestion
		want      string
	}{
		{"a project", func(m Model) suggestion { return moveTo(m, webRepo) }, webRepo + "  "},
		{"options", func(Model) suggestion { return withOptions(suggestion{project: apiRepo}) }, apiRepo + " opus high"},
		{"both", func(m Model) suggestion { return withOptions(moveTo(m, webRepo)) }, webRepo + " opus high"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			source := &fakePicker{}
			m := apiFormWith(t, testSetup{
				Clauth: &fakeClauth{status: twoProfileStatus()}, ClauthStatus: twoProfileStatus(),
				Picker: source, Config: config.Config{Clauth: config.ClauthConfig{Picker: "stub"}},
			})
			assertAskedOnce := func(when, want string, asked int) {
				t.Helper()
				if len(source.calls) != asked+1 {
					t.Fatalf("%s the picker was asked %d more times, want once", when, len(source.calls)-asked)
				}
				question := strings.Join([]string{source.dirs[asked], source.calls[asked].Model, source.calls[asked].Effort}, " ")
				if question != want {
					t.Errorf("%s the picker was asked about %q, want %q", when, question, want)
				}
			}

			asked := len(source.calls)
			m, cmd := land(t, m, tc.suggested(m))
			m = answerAll(t, m, cmd)
			assertAskedOnce("after the landing", tc.want, asked)

			asked = len(source.calls)
			m, cmd = m.undoSuggestion()
			answerAll(t, m, cmd)
			assertAskedOnce("after the undo", apiRepo+"  ", asked)
		})
	}
}

// TestSuggestion_TakesTheMachineWithTheProject: config.toml sends the own
// project to another machine and the suggested one runs here. The machine
// follows both ways, and one set by hand after the landing stays.
func TestSuggestion_TakesTheMachineWithTheProject(t *testing.T) {
	const localRepo = "/home/zvi/elsewhere"
	opened := func(t *testing.T) Model {
		m, _, _, _ := machineModel(t)
		m = answerAll(t, m, m.initCmds...)
		if !m.remoteSelected() || m.machineCheckPending() {
			t.Fatal("setup: the form is not settled on the other machine")
		}
		return m
	}
	t.Run("there and back", func(t *testing.T) {
		m := opened(t)
		before := frames(t, m)
		m, cmd := land(t, m, moveTo(m, localRepo))
		if m.remoteSelected() {
			t.Error("the suggested project still runs on the own project's machine")
		}
		m = answerAll(t, m, cmd)
		m, cmd = m.undoSuggestion()
		if !m.remoteSelected() {
			t.Error("undo did not give the machine back")
		}
		m = answerAll(t, m, cmd)
		assertFrames(t, frames(t, m), before)
	})
	t.Run("set by hand since", func(t *testing.T) {
		m := opened(t)
		s := moveTo(m, localRepo)
		m, _ = land(t, m, s)
		m = pressKeys(t, m, "machine", keyRight)
		mine := m.machine.Value()
		m = pressKeys(t, m, "machine", keyRight)
		if mine == m.machine.Value() || m.remoteSelected() {
			t.Fatal("setup: the machine was not cycled away from local and back to it")
		}
		m, _ = m.undoSuggestion()
		if m.remoteSelected() {
			t.Error("undo replaced the machine the user set after the landing")
		}
	})
}
