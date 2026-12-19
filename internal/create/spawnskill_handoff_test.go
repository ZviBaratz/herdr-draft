package create

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ZviBaratz/herdr-draft/internal/plan"
)

// branchThatExists is the branch the two tests below say is already there.
const branchThatExists = "feature/login"

// TestSkillSaysWhatCreateDoesWithABranchThatExists holds the placement
// reference to create itself. The skill used to cover a new branch only, and
// a session asked to rebase one that existed was cut a second branch off
// origin/main. Its way round rests on three facts about create, so each is
// run here: a worktree refuses a branch that exists, without a worktree
// --branch is refused whatever it names, and --branch with neither worktree
// flag asks for a worktree, so it meets the first refusal. The last two used
// to be dropped in silence, the trap the reference warned of.
func TestSkillSaysWhatCreateDoesWithABranchThatExists(t *testing.T) {
	const from, to = "### Work on a branch that exists", "So start the session in a checkout"
	for _, tc := range []struct {
		// worktreeFlags are the worktree flags beside --branch: one, or none.
		worktreeFlags []string
		// configTOML is written to config.toml first, "" for none.
		configTOML string
		says       string
	}{
		{
			worktreeFlags: []string{"--worktree"},
			says:          fmt.Sprintf("`--worktree --branch NAME` is refused with exit %d when the branch exists, here or on a remote as of the last fetch.", ExitUsage),
		},
		{
			worktreeFlags: []string{"--no-worktree"},
			says:          fmt.Sprintf("`--no-worktree --branch NAME` is refused with exit %d whatever NAME is", ExitUsage),
		},
		{
			// Off by default, or the built-in default would be the reason
			// there is a worktree to refuse the branch for.
			configTOML: worktreeOffByDefault,
			says:       "`--branch NAME` with neither worktree flag asks for a worktree, so it is refused as `--worktree --branch NAME` is when the branch exists.",
		},
	} {
		h := newHarness(t)
		if tc.configTOML != "" {
			writeConfig(t, h.env.ConfigDir, tc.configTOML)
		}
		h.git.branches = map[string]bool{branchThatExists: true}
		args := []string{"--title", "rebase the login branch", "--branch", branchThatExists, "--dry-run", "--json"}
		exit := h.run(append(args, tc.worktreeFlags...)...)
		if exit != ExitUsage {
			t.Errorf("%v --branch on a branch that exists: exit = %d, want %d\nstderr: %s", tc.worktreeFlags, exit, ExitUsage, h.stderr)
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
			name: "the core's opening", document: coreDocument,
			from: "# Spawning a herdr session", to: "## 1.",
			inOrder: []pinnedPhrase{
				{"a user who asked for a document gets a session", "unless a document is what the user asked for"},
			},
		},
		{
			name: "the core's `--base`", document: coreDocument,
			from: "- `--base REF`", to: "- **For work on a branch that exists**",
			inOrder: []pinnedPhrase{
				{"the session starts from an old `origin/main`", "Fetch first (`create` does not)."},
			},
		},
		{
			name: "the core's rule for a branch that exists", document: coreDocument,
			from: "- **For work on a branch that exists**", to: "- Left off,",
			inOrder: []pinnedPhrase{
				{"the agent cuts a new branch and never learns there is another way", "read `skill placement` first"},
			},
		},
		{
			name: "the placement reference's workstream rules", document: "placement",
			from: "**One workstream, one tag, one space.**", to: "### Which machine",
			inOrder: []pinnedPhrase{
				{"the lead's space is found by label", "`herdr pane get <its pane>` prints its `workspace_id`"},
				{"the helper of a worker is placed as if its starter led", "A worker that starts a helper is not the workstream's lead"},
				{"a lead that hands over closes itself", "You do not close yourself: your successor closes your pane, and only that pane"},
				{"a successor stops for an approval", "it keeps its class's permission mode"},
				{"unwatched work gets a pane", "**Work nobody watches gets no pane:**"},
				{"a lead is found by its stale label", "find a lead by its pane and not by the label"},
			},
		},
		{
			name: "the placement reference's three flags", document: "placement",
			from: "### Work on a branch that exists", to: "**1. Find it.**",
			inOrder: []pinnedPhrase{
				{"work on the branch itself is put on a second one", "wrong for work on the branch itself"},
				{"the brief is written before its directory is known", "before you write section 6's brief"},
			},
		},
		{
			name: "the placement reference's checkout", document: "placement",
			from: "**1. Find it.**", to: "**3. Create with",
			inOrder: []pinnedPhrase{
				{"the agent has no checkout to start in", "When no checkout has the branch, add one"},
				{"a checkout another agent sits in counts as free", "`herdr agent list` shows no agent but you with its `cwd` there"},
				{"a second agent starts on top of the first one's uncommitted work", "If it is not free, start nothing"},
				{"the user is asked about a session that is not there", "when only uncommitted work is there"},
			},
		},
		{
			name: "the placement reference's create", document: "placement",
			from: "**3. Create with", to: "**5. Name the checkout",
			inOrder: []pinnedPhrase{
				{"the session is cut a branch of its own", "`--no-worktree --project <directory>`"},
				{"a rebase that edits is started in plan mode", "choose its mode as for a worktree session"},
				{"the agent pushes a branch nobody said it could", "If neither the user nor the repository's rules say, it may not: it commits and stops"},
				{"leave to push is taken to cover more", "Leave to push is not leave to force-push or to merge."},
				{"the agent force-pushes a rebase nobody said it could", "whether the agent may force-push the result, which it may not unless somebody said so"},
			},
		},
		{
			name: "the placement reference's other machine", document: "placement",
			from: "**When the dry run's `machine` names another machine**", to: "## 4.",
			inOrder: []pinnedPhrase{
				{"the agent removes a checkout the user already had", "If you added it, remove it; leave one that was there before."},
				{"the session is cut from a branch that machine cannot see", "`--worktree --base origin/<branch>` with a new name for `--branch`"},
				{"the commits stay on the new branch", "`git push origin HEAD:<branch>`"},
			},
		},
		{
			name: "the core's section 6", document: coreDocument,
			from: "## 6. Write the prompt", to: "- `--issue ID`",
			inOrder: []pinnedPhrase{
				{"the question offers a file that does not exist", "Before any dry run or question, write the brief to a file where the user keeps handoffs, else in `~/handoffs/`"},
				{"the agent gives a session leave to push that nobody gave it", "no push unless the user or its rules allow one"},
				{"the rules for what the brief adds are never read", "read `skill confirm`"},
				{"a spec goes in as a brief, or somebody else's file is edited", "leave it unedited and write your own brief"},
			},
		},
		{
			name: "the confirm reference's third thing", document: "confirm",
			from: "3. **What \"finished\" means here**", to: "4. **What not to touch.**",
			inOrder: []pinnedPhrase{
				{"silence is taken as leave to push", "When neither says, it commits and stops"},
			},
		},
		{
			name: "the confirm reference's handed file", document: "confirm",
			from: "**A file you were handed may not be a brief.**", to: "`--issue ID`",
			inOrder: []pinnedPhrase{
				{"somebody else's file is edited", "do not edit the file"},
			},
		},
		{
			name: "the core's `--reap`", document: coreDocument,
			from: "- `--reap`", to: "## 7.",
			inOrder: []pinnedPhrase{
				{"the agent cannot find out whether the user runs pane-reaper", "`herdr plugin list` shows `pane-reaper` enabled"},
				{"a session somebody will answer closes itself", "nobody will write to the session again"},
				{"a lead that reads a result is taken to be steering", "only read its saved result"},
				{"a session that leaves the user a push closes before they ask for it", "nor one leaving commits unpushed"},
				{"a doubtful session closes itself", "If unsure, do not."},
				{"a doubtful or a steered session closes itself where the configuration reaps", "for a session that fails this or might, as a steered `plan`-mode one does"},
				{"a board's row is never closed once it is done", "One that works alone once approved (a board row) keeps `--reap`, even awaiting a review."},
			},
		},
		{
			name: "the confirm reference's `--reap`", document: "confirm",
			from: "`--reap` ends the prompt", to: "`--worker` says",
			inOrder: []pinnedPhrase{
				{"one condition is taken to be enough", "Pass it when both of these hold"},
				{"this machine's plugins decide for another one", "For a session on another machine it must be enabled there"},
				{"a lead that reads a result is taken to be steering", "Reading is not steering."},
				{"the condition itself rules out a session whose plan is approved", "Neither is approving its plan, once."},
				{"the result closes with the pane", "its brief must say where to save that result"},
				{"a board's row that waits for its review is never closed", "nor does one that waits for a review or a reply (a work board's row is the exception, below)"},
				{"a user who said they would read the branch cannot ask for the push", "Commits left unpushed are always such a step"},
				{"leaving both flags off reaps a doubtful session", "When that is `true`, leaving `--reap` off is not enough: pass `--no-reap` for a session that fails either condition, and for one you are unsure of."},
				{"a planned session the user goes on steering closes itself", "A `plan`-mode session fails when the user goes on working with it after they approve its plan."},
				{"a session that brings its plan back closes itself", "It is one to be unsure of when nobody said what follows the plan"},
				{"the one approval is taken to be steering", "One that works alone once its plan is approved, such as a row of a work board, keeps `--reap` when it meets both conditions: that one approval does not count against it."},
				{"a board's row is kept open for its review", "Nor does such a row's wait for its own review."},
			},
		},
	} {
		checkPinnedPassage(t, passage)
	}
}

// TestSkillLetsTheReportHoldWhatTheSkillAsksFor pins the end of section 8. It
// once read "That is the whole report", which shut out what other sections
// and the references tell the agent to say.
func TestSkillLetsTheReportHoldWhatTheSkillAsksFor(t *testing.T) {
	checkPinnedPassage(t, pinnedPassage{
		name: "the core's report", document: coreDocument,
		from: "**Finish by looking at the pane**", to: "## Precedence",
		inOrder: []pinnedPhrase{
			{"the report drops a stale copy, a failed mark or an added checkout", "Add only what this skill asks."},
		},
	})
}

// TestSkillQuotesWhyAReapedSessionMayWait: the confirm reference lets a work
// board's row wait for its review under `--reap` because of one clause of the
// instruction the flag adds. Without that clause the advice closes the pane
// on a session somebody is about to answer.
func TestSkillQuotesWhyAReapedSessionMayWait(t *testing.T) {
	const neverWhileWaiting = "never while you are still waiting on a background job, a review, or a reply"
	if !strings.Contains(plan.ReapInstruction, neverWhileWaiting) {
		t.Errorf("the reap instruction no longer says %q: the confirm reference's exception for a board's row rests on it", neverWhileWaiting)
	}
	if !strings.Contains(passageText(t, "confirm", "`--reap` ends the prompt", "`--worker` says"), neverWhileWaiting) {
		t.Errorf("the confirm reference no longer quotes %q", neverWhileWaiting)
	}
}
