package create

import (
	"fmt"
	"strings"
	"testing"
)

// branchThatExists is the branch the two tests below say is already there.
const branchThatExists = "feature/login"

// TestSkillSaysWhatCreateDoesWithABranchThatExists holds the placement
// reference to create itself. The skill used to cover a new branch only, and
// a session asked to rebase one that existed was cut a second branch off
// origin/main. Its way round rests on two facts about create, so both are
// run here: a worktree refuses the branch, and without a worktree the flag
// is dropped in silence, which is the trap the reference warns of.
func TestSkillSaysWhatCreateDoesWithABranchThatExists(t *testing.T) {
	const from, to = "### Work on a branch that exists", "So start the session in a checkout"
	for _, tc := range []struct {
		worktreeFlag string
		wantExit     int
		says         string
	}{
		{"--worktree", ExitUsage, fmt.Sprintf("`--worktree --branch NAME` is refused with exit %d when the branch exists, here or on a remote.", ExitUsage)},
		{"--no-worktree", ExitOK, "`--no-worktree --branch NAME` is **not** refused. The name is ignored"},
	} {
		h := newHarness(t)
		h.git.branches = map[string]bool{branchThatExists: true}
		exit := h.run("--title", "rebase the login branch", tc.worktreeFlag, "--branch", branchThatExists, "--dry-run", "--json")
		if exit != tc.wantExit {
			t.Errorf("%s --branch on a branch that exists: exit = %d, want %d\nstderr: %s", tc.worktreeFlag, exit, tc.wantExit, h.stderr)
		}
		if exit == ExitOK {
			if branch := decodeReport(t, h.stdout.String()).Branch; branch != "" {
				t.Errorf("%s --branch reports the branch %q: it is no longer ignored, so the placement reference is wrong", tc.worktreeFlag, branch)
			}
		}
		if !strings.Contains(passageText(t, "placement", from, to), tc.says) {
			t.Errorf("the placement reference no longer says %q", tc.says)
		}
	}
}

// TestSkillSettlesTheHandoffGaps pins the rules that answer three questions
// a fresh agent had to guess at (the 2026-12-12 tabletop runs of #431): what
// to do with a branch that exists, with a file it was handed, and with
// `--reap` for a worker it leads. Each is an instruction about git, a person
// or another plugin, with no fact in create to be held to.
func TestSkillSettlesTheHandoffGaps(t *testing.T) {
	for _, passage := range []pinnedPassage{
		{
			name: "the core's rule for a branch that exists", document: coreDocument,
			from: "- **For work on a branch that exists**", to: "- Left off,",
			inOrder: []pinnedPhrase{
				{"the agent cuts a new branch and never learns there is another way", "read `skill placement` first"},
			},
		},
		{
			name: "the placement reference's checkout", document: "placement",
			from: "**1. Find it.**", to: "**3. Create with",
			inOrder: []pinnedPhrase{
				{"the agent has no checkout to start in", "When no checkout has the branch, add one"},
				{"a second agent starts on top of the first one's uncommitted work", "If it is not free, start nothing"},
			},
		},
		{
			name: "the placement reference's create", document: "placement",
			from: "**3. Create with", to: "**5. Name the checkout",
			inOrder: []pinnedPhrase{
				{"the session is cut a branch of its own", "`--no-worktree --project <directory>`"},
				{"a rebase that edits is started in plan mode", "choose its mode as for a worktree session"},
				{"the agent force-pushes a branch nobody said it could", "If the user did not say, it may not"},
			},
		},
		{
			name: "the core's section 6", document: coreDocument,
			from: "## 6. Write the prompt", to: "- `--issue ID`",
			inOrder: []pinnedPhrase{
				{"the question offers a file that does not exist", "Before any dry run or question, write the brief to a file"},
				{"a spec goes in as a brief, or somebody else's file is edited", "leave it unedited and write your own brief"},
			},
		},
		{
			name: "the core's `--reap`", document: coreDocument,
			from: "- `--reap`", to: "## 7.",
			inOrder: []pinnedPhrase{
				{"the agent cannot find out whether the user runs pane-reaper", "`herdr plugin list` shows `pane-reaper` enabled"},
				{"a session somebody will answer closes itself", "nobody will write to the session again"},
				{"a lead that reads a result is taken to be steering", "only read its saved result"},
				{"a doubtful session closes itself", "If unsure, do not."},
			},
		},
		{
			name: "the confirm reference's `--reap`", document: "confirm",
			from: "`--reap` ends the prompt", to: "`--worker` says",
			inOrder: []pinnedPhrase{
				{"a lead that reads a result is taken to be steering", "Reading is not steering."},
				{"the result closes with the pane", "its brief must say where to save that result"},
			},
		},
	} {
		checkPinnedPassage(t, passage)
	}
}
