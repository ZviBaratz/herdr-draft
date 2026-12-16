// exec.go executes a creation plan (Task 12's Build output) against a
// herdrc.Runner, threading each op's step-1 output into later ops, and
// implements the keep-or-clean gate that runs after a plan finishes
// (spec §9).
package plan

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/ZviBaratz/herdr-draft/internal/gitx"
	"github.com/ZviBaratz/herdr-draft/internal/herdrc"
)

// StepState is one op's progress state, reported to Execute's onProgress
// callback before and after the op runs.
type StepState int

const (
	StepPending StepState = iota
	StepRunning
	StepDone
	StepFailed
	// StepWaiting is a step that has stopped making progress on its own
	// and is waiting on the PERSON, not on herdr: the launch found the
	// agent blocked on a dialog only they can answer (#115). It is a fifth
	// state rather than a variant of StepRunning because the two differ in
	// whose turn it is, which is the only thing a user watching a pipeline
	// stall actually needs to know.
	//
	// Appended rather than inserted in state order: StepPending must stay
	// the zero value, since that is what an unstarted row is seeded with.
	StepWaiting
	// StepFailedNonFatal is a step that succeeded with a caveat, WITHOUT
	// stopping the plan: the session was created anyway and the row says
	// what it is missing. The two space steps report it: the worktree step
	// when its branch was left tracking the base it was cut from
	// (untrackBase, #221), and the plain space step when its new space
	// could not be marked for pane-reaper (markReapSpace; a worktree's
	// space needs no mark to close). Until placement spec §15.5 a failed
	// tab rename reported it too.
	//
	// Its own state rather than StepFailed carrying a flag, because every
	// caller reads StepFailed as "the plan stopped here" -- internal/create
	// records that step's label and error as THE failure it reports -- and
	// a flag an existing reader does not know to check would make a caveat
	// the reason a successful create gave for failing.
	StepFailedNonFatal
)

// String names a StepState for progress lines and test failure output.
func (s StepState) String() string {
	switch s {
	case StepPending:
		return "StepPending"
	case StepRunning:
		return "StepRunning"
	case StepDone:
		return "StepDone"
	case StepFailed:
		return "StepFailed"
	case StepWaiting:
		return "StepWaiting"
	case StepFailedNonFatal:
		return "StepFailedNonFatal"
	default:
		return fmt.Sprintf("StepState(%d)", int(s))
	}
}

// ExecOpts are Execute's RUNTIME knobs -- the settings that describe the
// caller rather than the plan.
//
// Deliberately a separate parameter and not a field on Input. Input is what
// Build maps to ops, and internal/create's equivalence_test.go compares the
// form's Input against the headless command's field for field with
// reflect.DeepEqual: anything the two paths must disagree about therefore
// cannot live there. TrustWait is exactly such a thing (#115's decision 2 --
// only the popup waits), and putting it here is what lets the two paths
// differ without the drift test losing its teeth.
type ExecOpts struct {
	// TrustWait is how long to wait for a person to answer a blocking
	// dialog that stopped the launch -- `[timeouts] trust_wait_ms`, five
	// minutes by default.
	//
	// Zero means do not wait at all, which is byte-for-byte the behaviour
	// that shipped before #115: the blocked launch fails, the prompt comes
	// back for manual paste, and the keep-or-clean gate is offered. That is
	// what headless `create` passes, because a script has nobody at the
	// keyboard and a five-minute wait for a dialog nobody will answer is
	// worse than failing with the reason.
	TrustWait time.Duration

	// NoFocus sends every space, tab and split the plan opens to herdr with
	// --no-focus, whatever Build set on the op. herdr otherwise moves the
	// user's view to the new session the moment it exists.
	//
	// That is right for the popup, and only the popup: the user asked for
	// the session a keystroke ago, is looking at it, and the trust-dialog
	// wait below counts on their being in front of the agent's pane.
	// `create` is run by a script or by an agent handing work off, while the
	// user is doing something else entirely, and a view that jumps to a
	// space they did not open lands their next keystroke in the wrong place
	// -- in the case that prompted this, a session they were about to close
	// was the new one instead of the one they meant.
	//
	// A runtime option rather than an Input field for TrustWait's reason:
	// it is a difference between the two front ends, and equivalence_test.go
	// holds their Inputs identical. Zero is the popup's behaviour, which is
	// what every caller before this field got.
	NoFocus bool

	// AgentSettingsFile is a Claude Code settings file the agent is started
	// with, as `--settings FILE` after everything Build put on its command
	// line, on both launch paths (SettingsArgs). Empty passes nothing.
	//
	// `create --settings` sets it, for that one session: a caller starting
	// many sessions picks a lean settings profile per session, where a
	// person at the popup starts one in their repository's own settings.
	// It is the third difference between the two front ends, and lives here
	// rather than on Input for TrustWait's reason; Build's ops and the plan
	// the form builds stay exactly what they were. internal/create has
	// checked the path is absolute and names a JSON object, and refused it
	// for any agent but claude and for a session on another machine.
	AgentSettingsFile string
}

// focus is what one topology request asks herdr for: what Build set,
// unless the caller asked for no focus at all.
func (o ExecOpts) focus(built bool) bool { return built && !o.NoFocus }

// agentSettingsFlag is Claude Code's own flag for an additional settings
// file (`claude --settings <file-or-json>`).
const agentSettingsFlag = "--settings"

// SettingsArgs is what ExecOpts.AgentSettingsFile adds to the agent's
// command line: the flag and the file, or nothing for no file. Execute
// appends it on both launch paths and `create --json` reports it from
// here, so the report cannot describe a list the launch did not use.
func SettingsArgs(file string) []string {
	if file == "" {
		return nil
	}
	return []string{agentSettingsFlag, file}
}

// withAgentSettings is args with the settings file appended, in a new
// slice: the op Build returned stays the plan, so a reported or retried op
// never carries what this run added.
func (o ExecOpts) withAgentSettings(args []string) []string {
	if o.AgentSettingsFile == "" {
		return args
	}
	return slices.Concat(args, SettingsArgs(o.AgentSettingsFile))
}

// Progress reports one op's state transition to Execute's caller. Index is
// the op's position among Total ops, Label is that op's Op.Label, and Err
// is only ever non-nil when State is StepFailed or StepFailedNonFatal.
type Progress struct {
	Index, Total int
	Label        string
	// Kind is the op's kind, so a caller can word a row for what the op
	// does rather than for its label: a StepFailedNonFatal worktree step
	// left a branch tracking its base, a plain space step its new space
	// unmarked.
	Kind  OpKind
	State StepState
	Err   error
	// Note is one line a finished step adds about something it did beside
	// its job, "" for none: the worktree step's word on the new checkout's
	// .envrc and mise config (TrustOutcome.Note), and the agent step's when
	// it interrupted an environment load to start. It rides on StepDone and
	// StepFailedNonFatal, never decides either, and is never an error.
	Note string
}

// ExecResult is Execute's outcome. Created is the SPACE -- the step-1
// topology Clean acts on -- and is nil until that op succeeds; its PaneID
// is no longer necessarily where the agent runs (placement spec §5.1).
// AgentAt is where the launch ops actually put the agent -- workspace, tab
// and pane -- and is equal to Created unless a reuse correction (§5.2)
// claimed a fresh tab for it; nil until a topology op has succeeded. It is
// a whole topology rather than a pane id because a claim moves the tab as
// well as the pane, and a plan with a later topology op could move the
// workspace too (#99). Build produces no such plan since placement spec
// §14, but Execute's contract does not depend on that.
// FailedIndex is the index of the op whose failure stopped the plan, or
// -1 on success. A step that finished StepFailedNonFatal stopped nothing,
// so it can precede FailedIndex or sit in a successful result. PromptText carries a prompt that never reached the agent, so
// the caller can surface it for manual paste (spec §9 step 3); it is empty
// on success and on any plan that carried no prompt at all.
//
// PromptText means "the prompt did not land", not "the prompt op failed".
// It used to mean the narrower thing -- set only when OpAgentPrompt itself
// was the failing op -- which quietly destroyed the prompt whenever the
// plan stopped BEFORE reaching it. That was a rare shape until herdr 0.9.0
// started refusing `agent start` against an untrusted directory (#90,
// explainBlockedStart), which made "fails at step 2 of three" the ordinary
// outcome of a submit into a fresh worktree; the user's composed prompt
// was the one thing it took with it. It also made `create --json` report
// `prompt_sent: true` for a run that never started an agent, since that
// field is derived from this one being empty.
type ExecResult struct {
	Created     *herdrc.CreatedTopology
	AgentAt     *herdrc.CreatedTopology
	FailedIndex int
	PromptText  string

	// NothingCreated reports EVIDENCE that the failed plan left nothing
	// behind: its first op, the one that makes the space, failed before
	// anything was made. That is either the reuse check failing before
	// `worktree create` was called, or a refusal herdrc marks
	// herdrc.ErrNothingCreated. It is what `create`'s exit 4 means (#192).
	//
	// Created == nil is not the same claim, and the difference is the point.
	// Created is only set from herdr's success reply, and herdr 0.9.0 can
	// fail a worktree create after `git worktree add` has run: the checkout
	// and its branch are on disk and the reply is an error. So a failed
	// plan with Created == nil and NothingCreated false may have left
	// something behind, and nothing here can say what.
	NothingCreated bool

	// SpaceReused reports that the worktree op's own workspace was
	// already open BEFORE Execute ran, rather than freshly created
	// (placement spec §5.2/§3) -- an exact fact, from a before/after
	// workspace-id set comparison, not an inference. SpaceLabel is that
	// workspace's own Label, for CleanCheck's refusal message (§5.4):
	// Clean must never remove a space the user, not herdr-draft, opened.
	// It is the workspace's id when herdr reports no label (spaceOf), so it
	// is never empty beside a true SpaceReused (#67).
	SpaceReused bool
	SpaceLabel  string

	// CreatedBranch is the branch this run's `worktree create` made: the
	// op's branch, when the local ref was absent immediately before the
	// create and the create succeeded -- the same before/after evidence
	// SpaceReused rests on. Empty when the branch was already there, when
	// that could not be read, and for every plan without a worktree.
	//
	// It is the only thing that licenses Clean to delete a branch (#173).
	// Input.Branch is the name the plan ASKED for, and herdr answers the
	// same whether it made that branch or checked an existing one out
	// (herdr:src/worktree.rs at v0.9.0, run_worktree_add_command). The
	// form and create both refuse an existing branch before submit, but
	// neither refusal is a guarantee: the form's is a debounced verdict
	// submit does not wait for, and both treat a failed check as "no such
	// branch". It is also only claimed when herdr's reply names the same
	// branch (CreatedTopology.Branch): herdr trims the name it is given, and
	// git reads a name it cannot hold -- trailing whitespace, say -- as
	// simply absent, so "absent" alone once claimed the user's own branch
	// under a padded spelling of it.
	CreatedBranch string

	// BaseCommit is the commit the worktree was cut from: the create's base
	// (herdr's HEAD when it names none) resolved in the directory herdr cuts
	// the worktree in, immediately before the create -- the same moment as
	// CreatedBranch's evidence. Empty when that could not be read.
	//
	// The clean counts "commits beyond the base" from it. Resolving an
	// unset base again at clean time asked the primary checkout's HEAD
	// NOW, which the popup's failure screen can leave minutes behind: a
	// checkout switched in between turned a pristine branch into "1
	// commit(s) not on <sha>" (cleanBase).
	BaseCommit string

	// PromptUnconfirmed reports that delivery of the prompt is UNKNOWN
	// rather than known to be false (#108). It is reached eight ways, and
	// they rest on different evidence:
	//
	//   - ErrPromptWaitTimeout. `herdr agent prompt --wait` ran out of
	//     budget before it saw the agent react. Reachable only with under
	//     five seconds of prompt_wait_ms left, and herdr's message does not
	//     say whether that was before the send or after it, so nothing
	//     confirms delivery either way. (#108's own timeout was herdr
	//     waiting out a long first turn, which AgentPrompt's `--until` has
	//     since stopped it doing: herdrc.ErrPromptWaitTimeout.)
	//   - ErrPromptStalled, twice. herdr saw no working and no blocked
	//     state at all, so nothing was PROCESSED -- which is why Execute
	//     answers the first one by sending again. What the second does not
	//     license is "nothing arrived": herdr writes the prompt text and
	//     Enter before it starts watching (herdr v0.9.0, src/api/wait.rs),
	//     so after two sends the pane may hold two copies of it.
	//   - anything else, once a send has already gone out. The posture is
	//     STICKY (#132): once herdr has written the text and Enter, no
	//     later failure in the same op may take it back to "unsent". The
	//     case that makes this necessary rather than theoretical is the
	//     retry's own guard -- the first send stalls into a dialog that
	//     had not painted, the settle gives it time to paint, and the
	//     retry's pre-send read then correctly refuses a screen that is
	//     unsafe to type into. That refusal is a PRE-send refusal for the
	//     attempt and a POST-send one for the prompt, and only the second
	//     framing is the user's.
	//   - a send that went out and was not seen to land (#154): the pane
	//     read straight afterwards is on a dialog with none of the prompt
	//     on it, or cannot be read at all, or herdr's own wait found the
	//     agent no longer running (herdrc.ErrPromptAgentGone). Each way
	//     herdr has typed the text and Enter, so this is the sticky rule
	//     above applied to a FIRST send -- the case it used to miss,
	//     because "the text went out" was inferred from a list of errors
	//     rather than recorded when herdr accepted the send.
	//   - a stall that left the prompt in the agent's input box, with Enter
	//     pressed on it and still no reaction (errPromptLeftInInputBox,
	//     #371). One copy was typed, and it is most likely still there.
	//   - a stall, and no input box on the screen for the retry to judge
	//     (errInputBoxNotOnScreen, #373): a dialog or an error drawn where it
	//     was. One copy was typed, and the agent may be holding it behind
	//     what it shows, so a second was not.
	//   - a stall, and an input box that scrolls without showing the prompt's
	//     end (errScrolledInputBoxUnverified, #380). One copy was typed, and
	//     the box may hold all of it or only part, so nothing was pressed and
	//     nothing typed again.
	//   - herdr failing the send itself (herdrc.ErrPromptSendFailed, #228).
	//     The one shape that is not evidence the text went out: herdr raises
	//     `agent_prompt_failed` before queueing anything and when a write
	//     fails partway through the text alike, and nothing here can tell
	//     which. It is here because "unsent" is the claim that costs -- it
	//     invites a paste into a pane that may already hold part of the
	//     prompt, and permits the clean that removes the only record of it.
	//
	// promptUnconfirmedCause below is which of these it was, for the one
	// caller that has to name the evidence rather than act on the posture.
	//
	// It never travels alone: it is only ever set on a failed prompt op,
	// which is exactly the case that also sets PromptText, so
	// PromptUnconfirmed implies PromptText != "". What it changes is what
	// callers may say and do about that text:
	//
	//   - it must not be labelled "unsent". The field means "this is the
	//     one piece of your work this failure destroyed, here it is back",
	//     and a caller that does the documented thing with it -- paste it
	//     into the pane -- sends a working agent its instructions twice.
	//   - CleanCheck refuses a clean outright. `--on-failure clean` is the
	//     documented way to avoid litter from a failed create, and on this
	//     failure it would destroy an agent that is mid-turn.
	//
	// Deliberately NOT a "did it arrive?" heuristic. Nothing available
	// here can answer that: a large prompt is wrapped and scrolled by the
	// agent's own TUI so it appears verbatim nowhere on the screen, and
	// `agent get`'s status cannot answer it in either direction because a
	// short successful turn is already idle by the time anyone looks
	// (docs/manual-smoke.md's Cell 10, learned by running it). A guess
	// here would be wrong in the direction that DESTROYS the prompt --
	// suppressing the text on a run that really failed to deliver -- so
	// this reports what is known and leaves the pane to the human.
	PromptUnconfirmed bool

	// EnvTrust is what became of the new worktree's .envrc and mise
	// config: allowed and trusted, left blocked, or the step failing. The
	// zero value says nothing happened worth saying -- no worktree, no such
	// files, no direnv or mise, or `[worktree] inherit_trust` off. It never
	// fails a plan: an unloaded environment is exactly the state before
	// this field existed, and the pane says so in the tools' own words.
	EnvTrust TrustOutcome

	// promptUnconfirmedCause discriminates WHICH of PromptUnconfirmed's
	// evidence shapes set it. Set on the same line, from the same error,
	// and meaningless on its own -- the flag above is the posture, this is
	// only the wording.
	//
	// It exists because one refusal sentence does not fit them all
	// (#132, #154). CleanCheck receives nothing but Input and ExecResult, and
	// its original reason names a wait that gave up; shown for a stall,
	// which timed nothing out, that is a fabricated account of a failure
	// that did not happen.
	//
	// Unexported deliberately. The POSTURE is the contract other packages
	// read -- internal/create's prompt_status, internal/form's
	// promptWording -- and exporting the evidence would invite a second
	// caller to branch on it where it should be branching on the posture.
	promptUnconfirmedCause unconfirmedCause
}

// unconfirmedCause names which evidence made ExecResult.PromptUnconfirmed
// true. A typed string rather than a set of bools because the causes are
// mutually exclusive and arrived a few at a time (#108, #132, #154): a set
// of bools would have let a caller see two at once and have to guess which
// won.
type unconfirmedCause string

const (
	// causeWaitTimedOut: `agent prompt --wait` ran out of budget before it
	// saw the agent react (#108). Nothing failed that says the prompt did
	// not arrive; nothing confirmed that it did.
	causeWaitTimedOut unconfirmedCause = "wait-timed-out"

	// causeStalledTwice: two sends, and herdr observed no working or
	// blocked state after either one.
	causeStalledTwice unconfirmedCause = "stalled-twice"

	// causeFailedAfterSending: the text went out at least once, and
	// something failed after that for a reason with no cause of its own --
	// in practice the retry's own guard finding the dialog that had not
	// painted when the first send was made.
	causeFailedAfterSending unconfirmedCause = "failed-after-sending"

	// causeSwallowedByDialog: herdr accepted a send, and the pane read
	// straight afterwards was on a dialog with no trace of the prompt
	// (errPromptSwallowed). The prompt's Enter may have answered it.
	causeSwallowedByDialog unconfirmedCause = "swallowed-by-dialog"

	// causeAgentGoneAfterSend: the text went out, and then the agent
	// stopped answering -- the pane could not be read afterwards
	// (errAgentGoneAfterSend), or herdr's own wait found it no longer
	// running (herdrc.ErrPromptAgentGone). Most likely it exited.
	causeAgentGoneAfterSend unconfirmedCause = "agent-gone-after-send"

	// causeSendFailed: herdr failed the send itself
	// (herdrc.ErrPromptSendFailed), which it reports the same way whether
	// it had typed none, some or all of the prompt (#228).
	causeSendFailed unconfirmedCause = "send-failed"

	// causeLeftInInputBox: a stall left the prompt in the agent's input
	// box, Enter was pressed on it, and the agent still did not react
	// (errPromptLeftInInputBox, #371). One copy was typed; it is most
	// likely still there, unsubmitted.
	causeLeftInInputBox unconfirmedCause = "left-in-input-box"

	// causeInputBoxNotOnScreen: a stall, and the retry found no input box
	// on the screen at all -- a dialog or an error drawn where it was
	// (errInputBoxNotOnScreen, #373). One copy was typed, and the agent may
	// be holding it behind what it is showing, so none was typed again.
	causeInputBoxNotOnScreen unconfirmedCause = "input-box-not-on-screen"

	// causeScrolledInputBoxUnverified: a stall, and the input box holds more
	// than the screen shows without showing the prompt's end, or without room
	// above it for the prompt's start (errScrolledInputBoxUnverified, #380).
	// One copy was typed, and the box may hold some or all of it, unsubmitted.
	causeScrolledInputBoxUnverified unconfirmedCause = "scrolled-input-box-unverified"
)

// busyRetryInterval, busyRetryBudget, and busyRetryNow implement the busy
// retry spec §9 describes for both launch paths, generalized here to any
// op Execute runs: an op failing with an agent_pane_busy error (the
// target pane's shell still starting right after topology creation --
// herdrc.ErrPaneBusy, upstream #3375's race) is retried every
// busyRetryInterval until busyRetryBudget has elapsed since the first
// attempt, judged by busyRetryNow. These are package vars rather than
// Execute parameters -- Execute's signature is fixed by contract -- so
// tests can shrink the interval to zero and/or fake the clock to run the
// retry loop instantly instead of waiting out real sleeps. See
// withBusyRetryOverrides in exec_test.go.
var (
	busyRetryInterval = 500 * time.Millisecond
	busyRetryBudget   = 5 * time.Second
	// envLoadBusyBudget is busyRetryBudget once the new pane's shell is
	// loading an environment this run allowed (TrustOutcome.envLoaded):
	// direnv runs the .envrc in the shell's first prompt, and the shell is
	// not an available one until it finishes. Measured on dev, 2026-10-14,
	// hub's first load in a fresh checkout -- a virtualenv and a dependency
	// check -- takes 2.0 s, inside the five; but an .envrc is the
	// repository's own code, and five seconds is a shell's budget, not a
	// project's. A minute, and past it the load is interrupted rather than
	// the create failed (maxEnvInterrupts).
	envLoadBusyBudget = 60 * time.Second
	busyRetryNow      = time.Now
)

// maxAgentNameAttempts bounds startAgentWithDedupe: the caller's own name
// plus eight suffixed alternatives ("-2" through "-9", the two-rune
// suffixes build.go's maxAgentNameLen already reserves room for). Nine
// live sessions started from one title is already well past any plausible
// use; beyond that, failing with herdr's own real error is more honest
// than looping against a server that keeps saying no.
const maxAgentNameAttempts = 9

// malformedOpError reports an Op of the given Kind whose request field
// (Worktree/Workspace/Tab/Split/Agent/Prompt) is nil. Build (build.go)
// always populates the right field for each Kind it emits, but Execute
// must not simply trust that contract: a hand-constructed or corrupted Op
// has to fail gracefully here instead of panicking on a nil dereference.
func malformedOpError(kind OpKind) error {
	return fmt.Errorf("malformed op: %s missing its request", kind)
}

// isBlockedAgentError reports an agent that is running but waiting on
// something interactive, however that fact reached us. The two launch paths
// learn it differently and neither spelling is available on the other:
//
//   - Path A: `herdr agent start` refuses with the agent_not_ready code
//     (herdrc.ErrAgentNotReady).
//   - Path B: there is no server-side wait to refuse at all, so
//     herdrc.AwaitDetection decides it here, from herdr's own agent JSON,
//     and says so with a typed sentinel (#94).
//
// Both mean the same thing to a user, so both get the same explanation.
func isBlockedAgentError(err error) bool {
	return errors.Is(err, herdrc.ErrAgentNotReady) || errors.Is(err, herdrc.ErrAgentBlocked)
}

// startAgentWithDedupe runs `herdr agent start` for req and, when herdr
// rejects the name as already taken, retries with a numeric dedupe suffix
// -- spec §9's "Name = title slug (deduped; DuplicateName retried with
// suffix)", the retry plan.AgentName's own two reserved runes were always
// for and which nothing ever performed. Without it, opening a second
// session from the same Linear issue (or the same title) failed the whole
// submit at step 2 -- AFTER the worktree or workspace had already been
// created, leaving exactly the half-built mess spec §9's keep-or-clean
// gate exists to clean up.
//
// Every other error, including agent_pane_busy, is returned unchanged on
// the first attempt: busy is retried one level up by retryBusy (with the
// same name, which is the correct response to a pane whose shell is still
// starting), and this loop must not swallow it.
func startAgentWithDedupe(ctx context.Context, r herdrc.Runner, req herdrc.AgentStartReq) error {
	base := req.Name
	var err error
	for attempt := 1; attempt <= maxAgentNameAttempts; attempt++ {
		if attempt > 1 {
			req.Name = AgentNameWithSuffix(base, attempt)
		}
		err = r.AgentStart(ctx, req)
		if err == nil || !errors.Is(err, herdrc.ErrAgentNameTaken) {
			return err
		}
		if ctx.Err() != nil {
			return err
		}
	}
	return fmt.Errorf("agent name %q is taken, and so were %d suffixed alternatives: %w",
		base, maxAgentNameAttempts-1, err)
}

// retryBusy runs op once and, while it keeps failing with an
// agent_pane_busy error, retries it every busyRetryInterval until budget
// has elapsed since the first attempt or ctx is done. Any non-busy error is
// returned immediately, with no retry.
func retryBusy(ctx context.Context, budget time.Duration, op func() error) error {
	deadline := busyRetryNow().Add(budget)
	for {
		err := op()
		if err == nil || !errors.Is(err, herdrc.ErrPaneBusy) {
			return err
		}
		if ctx.Err() != nil || !busyRetryNow().Before(deadline) {
			return err
		}
		// A zero or negative duration returns immediately (time.Sleep's
		// documented behavior), so tests that want an instant retry loop
		// only need to set busyRetryInterval to 0 -- no separate sleep
		// hook is needed.
		time.Sleep(busyRetryInterval)
	}
}

// emitProgress calls onProgress, when non-nil, with a Progress built from
// the given fields.
func emitProgress(onProgress func(Progress), index, total int, label string, state StepState, err error) {
	emitProgressNote(onProgress, index, total, label, state, err, "")
}

// emitProgressNote is emitProgress with a Progress.Note.
func emitProgressNote(onProgress func(Progress), index, total int, label string, state StepState, err error, note string) {
	if onProgress == nil {
		return
	}
	onProgress(Progress{Index: index, Total: total, Label: label, State: state, Err: err, Note: note})
}

// errAgentOnDialog marks the one promptIfReady refusal that is worth
// WAITING on rather than failing: the pane is showing a dialog somebody can
// answer.
//
// A typed sentinel for the reason CLAUDE.md's #144 convention records for
// herdr's codes -- an error's text is not its classification: this error's
// own text embeds the matched signature, and the caller must be able to tell it apart from the OTHER
// refusal in promptIfReady -- a pane that cannot be read at all -- which is
// equally a refusal and not waitable, because waiting cannot make a screen
// legible.
//
// Its message is deliberately the exact prefix promptIfReady always
// produced, so the sentence a user sees is byte-for-byte what it was.
var errAgentOnDialog = errors.New("agent is waiting on a dialog")

// errPaneUnpainted reports a pane whose detection screen came back EMPTY:
// readable, answered, and carrying nothing at all.
//
// The guard used to ask only "does this screen match a dialog signature?",
// so a screen with no text on it answered no and was treated as safe to
// type into. A blank detection buffer is not evidence that a pane is ready
// -- it is evidence there is nothing yet to judge.
//
// Read the limit before relying on this, because #116's own window is
// NOT blank and this rule does not close it. Measured on 2026-09-10 by
// polling `agent read` through four real launches into an untrusted
// directory (docs/manual-smoke.md): the read fails outright for the first
// ~300-500ms, which the guard already refused, and then comes back
// SUCCESSFULLY carrying the shell's echo of the launch command --
// "\x1b[200~claude\x1b[201~", then "❯ claude", then clauth's account
// banner -- for a further second before the dialog paints at ~2s. Twenty
// non-space characters, no signature, and this check passes it. What
// actually covers that window is confirmPromptLanded, one step later.
//
// So this stays as the cheap half of a positive rule, and its own claim is
// the narrow one: a read that succeeds with nothing at all in it has told
// us nothing, and a machine or an agent that produces one must not have a
// prompt typed into it on the strength of a signature that had nothing to
// match against. See TestPromptGuardOnTheMeasuredStartupWindow, which pins
// the measured bytes so nobody re-derives the wrong conclusion from this
// sentinel's existence.
//
// A separate sentinel rather than a reuse of errAgentOnDialog, because the
// two are different claims about the world: one screen showed a dialog,
// the other showed nothing. What they share is only what a caller should
// do next, and isUnsafeScreenError is where that is said once.
var errPaneUnpainted = errors.New("the agent's screen has not painted yet, so it is not safe to type into")

// errPromptSwallowed reports a send that herdr called successful and that
// the pane says did not land: still on a dialog, with no trace of the
// prompt text anywhere on it.
//
// Deliberately NOT matched by isUnsafeScreenError, and that exclusion is
// load-bearing rather than an oversight. Every other screen refusal in
// this file happens BEFORE any text is sent, which is what makes waiting
// and trying again safe. This one happens after, so a retry would be a
// second copy of the prompt into an agent that may have taken the first --
// the injury #108 exists to prevent, arriving through the front door. The
// post-send check reports; it never resends.
//
// And the result takes the unconfirmed posture, not `unsent` (#154). What
// the screen shows is that the prompt is not in front of the agent, not
// that nothing was typed: herdr typed the text and its Enter, and the Enter
// may have answered the dialog. Its message says what was seen rather than
// "the prompt did not reach the agent", the claim that posture does not make.
var errPromptSwallowed = errors.New("the prompt was typed, and none of it is on the screen")

// errAgentGoneAfterSend reports the post-send check's other verdict: after a
// send herdr called successful, the pane could not be read at all,
// promptVerifyReads times running.
//
// Excluded from isUnsafeScreenError for errPromptSwallowed's reason, and
// unconfirmed for it too (#154). The likeliest cause is an agent the
// prompt's Enter made exit, but that is inferred: `agent read` fails the
// same way whatever went wrong, so three failures cannot tell an agent that
// has gone from a herdr that did not answer.
var errAgentGoneAfterSend = errors.New("the pane could not be read after the send")

// isUnsafeScreenError reports whether err is one of promptIfReady's
// BEFORE-the-send refusals -- the two states a person at the keyboard can
// resolve, and that #115's prompt-step wait therefore waits out.
//
// One predicate rather than two errors.Is calls at the call site because
// the set is a claim in its own right: these are the refusals it is safe
// to retry, because no text has been sent. errPromptSwallowed is the
// counter-example that makes the distinction worth naming.
func isUnsafeScreenError(err error) bool {
	return errors.Is(err, errAgentOnDialog) || errors.Is(err, errPaneUnpainted)
}

// promptRetrySettle is how long to wait before sending a stalled prompt
// again. A package var so tests can zero it, exactly as busyRetryInterval
// and dialogPollInterval beside it are.
//
// Two seconds because the window it covers is short and its cause is a TUI
// finishing its first paint: measured live, `agent get` reported the agent
// ready 0.5s after the trust dialog cleared and the send stalled, while the
// same agent took prompts normally moments later. Long enough to be past it,
// short enough that a user watching the popup does not read it as a hang.
var promptRetrySettle = 2 * time.Second

// dialogPollInterval is how often the prompt-step wait re-reads the pane
// looking for the dialog to clear. A package var rather than a parameter so
// tests can shrink it to zero and run the loop instantly, exactly as
// busyRetryInterval beside it does.
var dialogPollInterval = 500 * time.Millisecond

// promptIfReady reads req.Target's current detection-source screen
// (Runner.AgentRead) and checks it for a blocking confirmation/selection
// dialog (blockingDialogSignature, dialog.go) before ever sending req's
// prompt text via Runner.AgentPrompt -- spec §9 step 3's own principle,
// hardened by task 19's live checkpoint finding that herdr's own agent
// detection can report a pane idle/interactive_ready while it is actually
// showing a screen like this: never send input into a state that has not
// been positively confirmed safe to type into. A pane whose screen cannot
// be read at all is treated the same as a detected dialog -- when in
// doubt, keep the session and surface the prompt text for manual paste,
// rather than assume "unreadable" means "safe".
//
// Neither failure mode calls Runner.AgentPrompt at all, so the agent is
// never sent text (and never sent the trailing Enter that, on the
// trust-dialog screen, was what actually killed it) -- Execute's existing
// OpAgentPrompt failure path (result.PromptText, the keep-or-clean gate)
// takes over exactly as it does for a "real" AgentPrompt error, since from
// Execute's point of view this is just another error from this op.
//
// textAlreadySent is the one thing this call cannot see for itself: whether
// an EARLIER attempt in the same op already put the prompt in the pane.
// "This attempt sent nothing" stays true either way, but "prompt not sent"
// is a claim about the PROMPT, and after a stall it is the exact claim
// #132 exists to retract -- so the refusal has to be worded from the op's
// history rather than this call's (#132's rider).
//
// typed is the fact the op's history is made of: whether THIS call may have
// left any of the prompt in the pane. It is true once herdr has accepted the
// send, and stays true whatever the post-send check makes of the screen
// afterwards; of the sends herdr failed, it is true for the ones
// promptTextMayBeTyped cannot rule out. It is reported here, where the send's outcome is
// known, rather than inferred later from which error came back: an
// allow-list of errors meaning "the text went out" is how a first send the
// check found swallowed came to be reported `unsent` (#154).
func promptIfReady(ctx context.Context, r herdrc.Runner, req herdrc.AgentPromptReq, textAlreadySent bool) (typed bool, err error) {
	if _, err := guardPromptScreen(ctx, r, req.Target, textAlreadySent); err != nil {
		return false, err
	}
	return sendPrompt(ctx, r, req)
}

// guardPromptScreen is promptIfReady's pre-send read: the pane's screen,
// or the refusal that says why nothing may be typed into it. The screen is
// returned because the stall retry decides from this same read what to do
// next (retryStalledPrompt), rather than reading the pane a second time.
func guardPromptScreen(ctx context.Context, r herdrc.Runner, target string, textAlreadySent bool) (string, error) {
	refused := "prompt not sent"
	if textAlreadySent {
		refused = "nothing more was sent, but the prompt text had already gone out once -- read the pane"
	}
	screen, err := r.AgentRead(ctx, target)
	if err != nil {
		return "", fmt.Errorf("could not confirm the agent is ready for a prompt: %w", err)
	}
	if strings.TrimSpace(screen) == "" {
		// #116: the rule is positive now. A screen with nothing on it is
		// not one that failed to match a signature -- it is one there was
		// nothing to match against.
		return "", fmt.Errorf("%w -- %s", errPaneUnpainted, refused)
	}
	if sig := blockingDialogSignature(screen); sig != "" {
		return "", fmt.Errorf("%w (%q) -- %s", errAgentOnDialog, sig, refused)
	}
	return screen, nil
}

// sendPrompt is promptIfReady's send, for a screen the guard has already
// passed: `agent prompt`, then the post-send check. typed is as
// promptIfReady documents it.
func sendPrompt(ctx context.Context, r herdrc.Runner, req herdrc.AgentPromptReq) (typed bool, err error) {
	if err := r.AgentPrompt(ctx, req); err != nil {
		return promptTextMayBeTyped(err), err
	}
	return true, confirmPromptLanded(ctx, r, req)
}

// promptVerifyReads is how many times confirmPromptLanded will try to read
// a pane before concluding the agent behind it has gone.
//
// A small fixed count rather than awaitDialogCleared's elapsed-time budget
// because this loop only ever runs when something is already wrong: on
// every ordinary send the first read succeeds and the other two never
// happen, so the cost of being generous here is paid by nobody. Three is
// enough to ride out a repaint and few enough that a genuinely dead agent
// is reported in well under a second.
const promptVerifyReads = 3

// confirmPromptLanded is #116's post-send half: proof that a send herdr
// called successful actually reached the agent.
//
// Nothing used to check. `agent prompt --wait` returning ok was the end of
// it, and measured live on 2026-09-09 that return value survived the
// prompt being swallowed by a dialog, its Enter answering "No, exit", and
// the agent exiting -- Execute reported FailedIndex == -1 over a dead
// pane, so the popup persisted its state, wrote no unsent-prompt.txt and
// closed. Prevention alone cannot fix that half: narrowing the window the
// pre-send guard misses does not make the report honest when it is missed
// anyway, and this is the only one of #116's three directions that catches
// a race nobody predicted.
//
// It turned out to be load-bearing for a second reason nobody expected.
// The startup window measured on 2026-09-10 (see errPaneUnpainted) is a
// screen carrying the shell's echo of the launch command: not blank, no
// signature, and so it passes the pre-send guard entirely. THIS is what
// covers it, and it covers both of its outcomes -- an agent the prompt
// killed stops answering `agent read` at all (verified live: the call
// returns agent_not_found within seconds of the agent exiting), and one
// that survives with the dialog still up carries a signature and no trace
// of the prompt.
//
// It reports; it NEVER resends. See errPromptSwallowed.
//
// Two verdicts, and they rest on different strength of evidence. Both leave
// delivery unconfirmed rather than failed, since neither can take back the
// send herdr has already made (#154):
//
//   - A pane that cannot be read at all, three tries running, most likely
//     means the agent is gone. Size-independent, and it is what the
//     observed failure actually looks like -- but inferred, because `agent
//     read` fails the same way for any reason (errAgentGoneAfterSend).
//   - A pane still showing a dialog with no trace of the prompt on it
//     means the dialog ate the text. Weaker, and gated by
//     promptIsVerifiable, because the absence of a dialog is NOT what
//     separates a swallowed prompt from a delivered one: "Enter to
//     confirm" is Claude Code's own permission-prompt footer, so an agent
//     that received the prompt and immediately asked to act on it is
//     sitting on a matching screen with the prompt delivered. Only the
//     prompt's own presence tells those two panes apart.
//
// A screen that reads back blank is deliberately a PASS. Post-send it is
// no longer the unpainted-startup state errPaneUnpainted refuses -- the
// pane answered a moment ago -- and this check only ever turns a success
// into a failure, so anything short of evidence has to leave it alone.
func confirmPromptLanded(ctx context.Context, r herdrc.Runner, req herdrc.AgentPromptReq) error {
	screen, err := readAfterSend(ctx, r, req.Target)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fmt.Errorf("could not confirm the prompt reached the agent: %w", ctxErr)
		}
		return explainPromptKilledAgent(fmt.Errorf("%w: %w", errAgentGoneAfterSend, err))
	}
	sig := blockingDialogSignature(screen)
	if sig == "" {
		return nil
	}
	if !promptIsVerifiable(req.Text) || promptOnScreen(screen, req.Text) {
		return nil
	}
	return fmt.Errorf("keep this session and answer the dialog, then read the pane before pasting "+
		"the prompt -- the agent is showing %q: %w", sig, errPromptSwallowed)
}

// readAfterSend reads paneID, retrying a failed read up to
// promptVerifyReads times, and returns the last error if every attempt
// failed.
//
// One failed read is not evidence of anything: a pane can be briefly
// unreadable mid-repaint, and a send is exactly when a repaint is likely.
// It is a RUN of failures that carries the conclusion, which is the same
// distinction awaitDialogCleared draws with its detection budget and
// herdrc.AwaitDetection draws from `agent get` falling silent.
func readAfterSend(ctx context.Context, r herdrc.Runner, paneID string) (string, error) {
	var err error
	for i := 0; i < promptVerifyReads; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(dialogPollInterval):
			}
		}
		var screen string
		if screen, err = r.AgentRead(ctx, paneID); err == nil {
			return screen, nil
		}
	}
	return "", err
}

// promptTraceMaxRunes and promptTraceMaxLines bound the prompts
// confirmPromptLanded is willing to look for on a screen.
//
// They exist because ExecResult.PromptUnconfirmed's doc comment already
// recorded the finding that makes an unbounded version of this check
// wrong: a large prompt is wrapped and scrolled by the agent's own TUI, so
// it appears verbatim nowhere -- measured on a 6311-byte, 120-line prompt
// (docs/manual-smoke.md's Cell 10). Searching for one of those and not
// finding it is not evidence of anything, and acting on it would tell a
// user to re-paste a prompt an agent is already working on.
//
// So the trace test applies only to a prompt small enough that a delivered
// copy would still be on the screen next to the dialog, and a bigger one
// falls back to the read-failure verdict alone. A screenful is the honest
// bound; these are its two dimensions, deliberately generous in neither.
const (
	promptTraceMaxRunes = 400
	promptTraceMaxLines = 10
)

// promptIsVerifiable reports whether text is small enough that its absence
// from a screen means something.
func promptIsVerifiable(text string) bool {
	return len([]rune(text)) <= promptTraceMaxRunes &&
		strings.Count(text, "\n") < promptTraceMaxLines
}

// promptProbeRunes is how much of a prompt has to be found for it to count
// as present. Long enough not to collide with the dialog's own prose,
// short enough to survive the agent's TUI reflowing the turn it landed in.
const promptProbeRunes = 24

// promptOnScreen reports whether screen carries a trace of text.
//
// Both sides have their whitespace REMOVED rather than normalised, which
// is what makes the match survive the pane wrapping a line: a turn broken
// across a column boundary can split a word without leaving a space
// behind, so collapsing runs to a single space would not put it back
// together and dropping them entirely does.
//
// Its errors run one way on purpose. A probe short enough to collide with
// unrelated text makes this return true for a prompt that never landed --
// a missed detection, which is where this check started. Nothing here can
// make it return false for a prompt that did.
func promptOnScreen(screen, text string) bool {
	probe := []rune(squeezeSpace(text))
	if len(probe) == 0 {
		return true
	}
	if len(probe) > promptProbeRunes {
		probe = probe[:promptProbeRunes]
	}
	return strings.Contains(squeezeSpace(screen), string(probe))
}

// squeezeSpace returns s with every whitespace rune removed.
func squeezeSpace(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}

// waitThroughDialog turns a blocked launch into a wait for the person at
// the keyboard, and is the whole of #115.
//
// Both launch paths reach it holding the same fact by different routes --
// Path A from `agent start`'s own agent_not_ready refusal, Path B from
// herdrc's ErrAgentBlocked sentinel -- and neither needs a second `agent
// start`: a blocked agent is running and addressable throughout, recorded
// live in docs/manual-smoke.md's Cell 8. herdr refuses to CALL the launch
// ready; it does not kill anything. So this is a poll.
//
// It emits StepWaiting first, because a wait nobody can see is a hang, and
// because with a `here` placement herdr has already moved the user to the
// agent's pane (placementOp's Focus: true) -- they answer the dialog there
// while the popup polls behind it and closes itself. Zero keypresses in the
// popup is the point, so nothing here asks for one.
//
// The error it returns is deliberately left for the CALLER's own explain
// switch, which already knows how to turn a blocked verdict into an
// instruction; the one case it handles itself is the agent going away,
// since "answer the dialog in the pane" would then be advice about a pane
// with nothing in it.
func waitThroughDialog(ctx context.Context, r herdrc.Runner, onProgress func(Progress),
	index, total int, label, paneID string, detection, trustWait time.Duration) error {
	emitProgress(onProgress, index, total, label, StepWaiting, nil)
	err := r.AwaitDetection(ctx, paneID, detection, trustWait)
	if errors.Is(err, herdrc.ErrAgentGone) {
		return explainAbandonedDialog(err)
	}
	return err
}

// waitThroughPromptDialog is #115's second trigger, and the one a user
// actually meets.
//
// Live on herdr 0.9.0 `agent start` frequently returns OK while the trust
// dialog is up -- herdr's readiness verdict lands before it classifies that
// screen -- so the launch step succeeds and the refusal arrives one step
// later, from promptIfReady's own guard (docs/manual-smoke.md, 2026-09-09).
// The launch-step wait never runs on that path, and without this one the
// user is back to hand-pasting a prompt they already typed, which is the
// whole complaint #115 exists for.
//
// It waits on the SCREEN, not on herdr's status, and that is the load-bearing
// difference from waitThroughDialog. herdr is the thing that was wrong about
// this pane: polling `agent get` here would return "ready" immediately and
// send the prompt straight back into the dialog, which is exactly the
// accident #94 exists to prevent. dialog.go's signatures are the evidence
// promptIfReady already trusts, so the wait trusts the same evidence.
//
// Once the screen is clear it still defers to herdr for readiness, with no
// blocked budget: the dialog is gone, so a blocked verdict now means a
// DIFFERENT dialog, which is a refusal and not another wait.
func waitThroughPromptDialog(ctx context.Context, r herdrc.Runner, onProgress func(Progress),
	index, total int, label, paneID string, detection, trustWait time.Duration) error {
	emitProgress(onProgress, index, total, label, StepWaiting, nil)
	if err := awaitDialogCleared(ctx, r, paneID, detection, trustWait); err != nil {
		return err
	}
	return r.AwaitDetection(ctx, paneID, detection, 0)
}

// awaitDialogCleared polls paneID's screen until no dialog.go signature
// matches it, and reports why it stopped otherwise.
//
// A read that FAILS is not treated as "cleared" -- that would send a prompt
// into a pane nobody can see, which is the whole hazard -- but it is not
// fatal either, since a pane can be briefly unreadable mid-repaint. Reads
// that keep failing for a full detection budget mean the agent behind them
// has gone, the same conclusion herdrc.AwaitDetection draws from `agent get`
// falling silent, and deliberately the same sentence: a user does not care
// which step noticed that their "No, exit" took effect.
func awaitDialogCleared(ctx context.Context, r herdrc.Runner, paneID string, detection, trustWait time.Duration) error {
	start := time.Now()
	deadline := start.Add(trustWait)
	// lastSeen is the most recent moment the pane could be read at all; a
	// run of unreadable polls longer than the detection budget is what
	// separates "repainting" from "gone".
	lastSeen := start
	lastSig := ""

	for {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("waiting for the dialog in pane %s to be answered: %w", paneID, err)
		}
		screen, err := r.AgentRead(ctx, paneID)
		switch {
		case err != nil:
			if time.Since(lastSeen) >= detection {
				return explainAbandonedDialog(fmt.Errorf("%w: %w", herdrc.ErrAgentGone, err))
			}
		default:
			lastSeen = time.Now()
			if strings.TrimSpace(screen) == "" {
				// #116: a screen with nothing on it is not a cleared one.
				// The dialog this loop waits for spends its first moments
				// looking exactly like this, so returning here would hand
				// promptIfReady back the very pane the wait was entered
				// for -- and its own refusal is what got us here, so the
				// two would agree to send the prompt into an unpainted
				// pane one retry later.
				break
			}
			sig := blockingDialogSignature(screen)
			if sig == "" {
				return nil
			}
			lastSig = sig
		}

		now := time.Now()
		if !now.Before(deadline) {
			// The instruction first, herdr's own detail last: at an 80-cell
			// popup only the opening clause fits the step's row (v2 spec §7's
			// head-keeping truncation), and the action is what the user with
			// the narrowest window still has to be told. The popup repeats
			// the whole of it below the rows, and a short one clips that
			// repeat first (#395).
			if lastSig == "" {
				// Readable throughout and never once carrying anything.
				// There is no dialog to tell anyone to answer, so the
				// instruction cannot be the one below it.
				return fmt.Errorf("keep this session and paste the prompt into the pane yourself -- "+
					"the agent's screen was still blank after %s: %w", trustWait, errPaneUnpainted)
			}
			return fmt.Errorf("answer the dialog in the pane, then keep this session and paste the prompt -- "+
				"it is still showing %q after %s: %w", lastSig, trustWait, errAgentOnDialog)
		}
		wait := dialogPollInterval
		if remaining := deadline.Sub(now); wait > remaining {
			wait = remaining
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for the dialog in pane %s to be answered: %w", paneID, ctx.Err())
		case <-time.After(wait):
		}
	}
}

// explainAbandonedDialog says what an ErrAgentGone actually means to
// somebody watching the popup: the session they were being asked about is
// over. herdrc's own sentence describes the evidence ("stopped being
// reported"), which is the right thing for it to say and the wrong thing to
// put on a failure row.
//
// It names the likeliest cause without asserting it, because the evidence
// cannot distinguish a declined dialog from a crash -- see ErrAgentGone's
// own doc comment for why `agent get` can never tell them apart -- and the
// action ("start it again") is the same either way.
func explainAbandonedDialog(err error) error {
	return fmt.Errorf("the agent is no longer running -- if you answered \"No, exit\" that is why; "+
		"nothing was sent, and this session can be removed and started again: %w", err)
}

// explainPromptKilledAgent says what an agent that stopped answering after
// a send actually means.
//
// Deliberately not explainAbandonedDialog beside it, whose "nothing was
// sent" is the one thing that is NOT true here: a prompt went out, and it
// is the likeliest reason the agent is gone. The distinction matters to
// the user, because it is the difference between a session that failed and
// one their own composed text destroyed -- and it is the sentence that
// tells them to look at a pane the popup would otherwise have called
// clean.
//
// It used to end "nothing was delivered, and this session can be removed
// and started again". Neither half holds (#154): the text and its Enter
// went into the pane, and "exited" is inferred from reads that failed for
// any reason, since `agent read`'s errors are untyped. So the result takes
// the unconfirmed posture, CleanCheck refuses the removal this sentence
// used to offer, and the instruction is the one every unconfirmed shape
// gives: read the pane first.
//
// Its head says what was seen, not what it most likely means, because the
// head is the clause the popup's truncation leaves on the row. It used to
// open "the agent exited", beside a remove line saying "most likely it
// exited" about the same evidence. Nor does it say WHEN: herdr's `agent
// prompt --wait` returns at the agent's first reaction to the send (herdrc's
// promptLandedStatuses), and confirmPromptLanded reads only after that, so
// either witness can report an agent that took the prompt, started on it and
// then went, which reads the same as one the send itself killed. (Until the
// wait stopped at that first reaction it ran on to the end of the agent's
// turn, and the gap was a whole turn wide.) The dialog is therefore offered
// as how an exit at the send happens, not as what happened here.
//
// Two callers reach it holding the same fact from different witnesses:
// confirmPromptLanded, whose reads of the pane failed (errAgentGoneAfterSend),
// and herdr's own wait, which saw the agent go first
// (herdrc.ErrPromptAgentGone). err carries whichever it was, which is what
// lets classifyPromptDelivery name the evidence.
func explainPromptKilledAgent(err error) error {
	return fmt.Errorf("the agent stopped answering after the prompt was sent, most likely because it "+
		"exited -- a dialog that had not painted yet can take the prompt's own Enter; read the pane "+
		"before removing this session or starting it again: %w", err)
}

// explainPromptSendFailed says what herdr's `agent_prompt_failed` leaves
// the user with (#228): a send that failed at a point herdr does not name,
// so a pane that may hold some or all of the prompt, typed and not
// submitted -- at herdr v0.9.0 a submission reports success as soon as its
// Enter is written, so a failed one never finished its Enter. The
// instruction is the one every unconfirmed shape ends on -- look before
// pasting -- because a paste into an input box already holding part of the
// prompt submits both, joined.
//
// afterStall is the one piece of history the pane's contents depend on and
// the error cannot carry: the failed send was the stall's retry, so one
// whole copy, Enter and all, had already gone out before it (#228's review).
// The first-send sentence would describe a pane that might hold none of it.
//
// herdr's own message is left in the wrapped error rather than
// interpreted: it names the failure ("PTY actor closed during input
// submission", an OS write error), and the same message covers a
// submission that had typed nothing and one halfway through, so reading
// the phase out of it would be guessing.
func explainPromptSendFailed(err error, afterStall bool) error {
	if afterStall {
		return fmt.Errorf("herdr failed the retry of a stalled send and does not say how far it got, so one "+
			"copy of the prompt has already gone out and the pane may hold some or all of a second -- read "+
			"the pane before pasting it or removing this session: %w", err)
	}
	return fmt.Errorf("herdr failed the send and does not say how far it got, so the pane may hold some "+
		"or all of the prompt, typed but not submitted -- read the pane before pasting it or removing this "+
		"session: %w", err)
}

// explainStalledPrompt says what is left after a prompt stalled TWICE --
// which, since #132 stopped gating the retry on the human-wait budget, is
// what every caller reaching here has done, popup and `create` alike.
//
// One stall is evidence the agent was not accepting input yet, and Execute
// answers it by trying again. Two is where that evidence stops carrying the
// conclusion: something is wrong that another attempt will not fix, and two
// sends have now been made, so "the prompt was not sent" is a stronger claim
// than what is known. The instruction is therefore the same one #108
// established for the opposite sentinel -- read the pane before pasting --
// because the failure mode that costs the user most here is a double-paste
// into an agent that did eventually receive it. That is also why the result
// takes the unconfirmed posture rather than merely corrected "unsent"
// wording: this message is one of several places a caller reads the
// outcome, and the rest -- `--json`'s prompt_status, `create`'s stderr, the
// popup's own line, CleanCheck's refusal -- all branch on
// ExecResult.PromptUnconfirmed instead of reading any of this text.
func explainStalledPrompt(err error) error {
	return fmt.Errorf("the agent was still not accepting input, so the prompt was probably not processed -- "+
		"but two sends have gone out: read the pane before pasting it, in case a copy arrived late: %w", err)
}

// promptTextMayBeTyped reports whether an error from `agent prompt` itself
// leaves any of the prompt possibly in the pane -- which is the question
// "unsent" answers, and answering it wrongly is what invites a resend and
// permits the clean.
//
// Three sentinels come from `agent prompt --wait`'s watch, which it enters
// only after the send was dispatched (herdr v0.9.0, src/api/wait.rs), so
// each is proof the text went out. The fourth, ErrPromptSendFailed, proves
// nothing either way: herdr raises it before queueing anything and when the
// write fails partway alike, and nothing here can tell which (#228). It is
// counted because "not typed" is the claim that costs, not because it is
// likely.
//
// It answers only for a send herdr refused or failed: one herdr ACCEPTED is
// typed by definition, and promptIfReady records that directly, whatever
// the post-send check makes of the screen afterwards. This function used to
// be the only source of the fact, which is how a first send the check found
// swallowed was reported `unsent` (#154).
func promptTextMayBeTyped(err error) bool {
	return errors.Is(err, herdrc.ErrPromptStalled) || errors.Is(err, herdrc.ErrPromptWaitTimeout) ||
		errors.Is(err, herdrc.ErrPromptAgentGone) || errors.Is(err, herdrc.ErrPromptSendFailed)
}

// classifyPromptDelivery turns the error that ended the run, plus whether
// this op had already put text in the pane, into the posture and its
// wording.
//
// The last case is the sticky one (#132's rider), and the order matters:
// the sentinels above it name the evidence the step ended on, so they win
// over the weaker "something went out at some point" when both are true.
// Four are herdr's, two are confirmPromptLanded's verdicts (#154) and three
// are the stall retry's (errPromptLeftInInputBox, #371,
// errInputBoxNotOnScreen, #373, and errScrolledInputBoxUnverified, #380), and
// all are ungated for the same reason: none of them can rule out that
// herdr typed the text, so each carries textAlreadySent in itself. Eight
// prove it; ErrPromptSendFailed proves nothing either way (#228), and is
// here because "unsent" is the one claim it cannot support. What they do
// not all carry is how many sends there were: a stall whose retry is
// swallowed ends on the dialog's sentence, and a stall whose retry herdr
// fails ends on the failed send's, and both are worded to hold for two.
func classifyPromptDelivery(runErr error, textAlreadySent bool) (bool, unconfirmedCause) {
	switch {
	case errors.Is(runErr, herdrc.ErrPromptWaitTimeout):
		return true, causeWaitTimedOut
	case errors.Is(runErr, herdrc.ErrPromptStalled):
		return true, causeStalledTwice
	case errors.Is(runErr, errPromptSwallowed):
		return true, causeSwallowedByDialog
	case errors.Is(runErr, errAgentGoneAfterSend), errors.Is(runErr, herdrc.ErrPromptAgentGone):
		return true, causeAgentGoneAfterSend
	case errors.Is(runErr, herdrc.ErrPromptSendFailed):
		return true, causeSendFailed
	case errors.Is(runErr, errPromptLeftInInputBox):
		return true, causeLeftInInputBox
	case errors.Is(runErr, errInputBoxNotOnScreen):
		return true, causeInputBoxNotOnScreen
	case errors.Is(runErr, errScrolledInputBoxUnverified):
		return true, causeScrolledInputBoxUnverified
	case textAlreadySent:
		return true, causeFailedAfterSending
	}
	return false, ""
}

// explainUnconfirmedPrompt rewrites a prompt-wait timeout into the only
// conclusion the evidence supports, and into an instruction.
//
// herdr's own message is "timed out waiting for agent status", which is
// true and reads as "the prompt failed". The step's old wording then
// compounded it -- "the prompt was not sent" -- for a prompt that in the
// live #108 case had been delivered and was already several tool calls
// deep. So the text says three things: what actually timed out, that
// delivery is unknown rather than failed, and what to do instead of
// resending (read the pane). The sentinel is wrapped rather than replaced
// so `errors.Is` still classifies it downstream.
func explainUnconfirmedPrompt(err error) error {
	return fmt.Errorf("the prompt was handed to herdr, but the wait for the agent to change "+
		"status timed out, so delivery could not be confirmed -- read the pane before "+
		"resending it, since the agent may already be working on it: %w", err)
}

// withPaneTail appends what the pane is actually showing to a detection
// failure, or returns err unchanged when there is nothing useful to add.
//
// A detection timeout used to report only that it had waited:
//
//	waiting for agent detection ... failed: await detection for pane w9:p1:
//	timed out after 30.001s
//
// while the pane held the answer for the whole thirty seconds. The case
// that prompted this was an extra_args value containing shell glob
// characters -- herdr's `pane run` TYPES a command into the pane's
// interactive shell rather than exec'ing an argv vector, so zsh expanded
// it and refused:
//
//	❯ clauth start personal -- --model claude-opus-5[1m] --effort xhigh
//	zsh: no matches found: claude-opus-5[1m]
//
// The agent never started, and `pane run` still reported success, because
// its exit code reflects the TYPING and not the command (runOK's contract).
// So the launch step cannot tell that anything went wrong -- but this step
// waits thirty seconds next to a pane that is displaying the reason, and
// then says nothing about it.
//
// Deliberately best-effort and last: the timeout is the failure, and this
// only enriches it. A read that fails, or returns nothing, leaves the
// original error exactly as it was rather than replacing a real diagnosis
// with a complaint about not being able to fetch one.
//
// It reads by PANE, not by agent, and that is the whole of #350 (#352).
// `herdr agent read` resolves its target through herdr's agent registry,
// so it answers `agent_not_found` for a pane that never produced an agent
// -- which is precisely the pane this function is called about, since a
// launch that started nothing is why detection timed out. So the
// enrichment this comment has always promised could not fire for the
// failure shape it describes, through every green run of its own tests: a
// fake AgentRead answers, and the real one does not.
//
// `pane read` is a strict superset here rather than a fallback, which is
// why there is one call and not two. Both subcommands take the same
// `--source detection --format text` and return the same snapshot; the
// only difference is how the target is resolved, and this function's
// paneID is always a topology pane id (agentPane, set from a
// CreatedTopology's PaneID) and never an agent name. Measured at 0.9.1 on
// 2026-09-23: on two live AGENT panes the two commands returned
// byte-identical output, and on a pane whose launch had been refused only
// `pane read` answered at all. Reading with AgentRead first would spend a
// subprocess that is known to fail in exactly the case this exists for.
//
// Reading by pane also removes an asymmetry a fallback would have had: an
// AgentRead that succeeds with a BLANK screen is not an error, so a
// fallback keyed on error would have skipped the read that could still
// have found something.
//
// The quote is APPENDED, like every other one. A draft of #352 led with
// the pane instead, reasoning that stepValue keeps the head of a value
// and a bare timeout is the least informative thing on the line. Measured
// against the real screen, that was wrong in the direction it was meant
// to help: with six lines quoted, the head is the ECHOED COMMAND, so a
// popup showed `the pane shows: ❯ clauth start quantivly-0 -- --v…` and
// truncated away both the refusal and the timeout. Growing the budget had
// made leading strictly worse. So the popup's row shows herdr's error, as
// it did before, and these lines are read in `create`'s stderr and --json,
// and since #395 under the popup's rows, where the failure screen repeats
// a reason its row cut.
func withPaneTail(ctx context.Context, r herdrc.Runner, paneID string, err error) error {
	if paneID == "" {
		return err
	}
	screen, readErr := r.PaneRead(ctx, paneID)
	if readErr != nil {
		return err
	}
	return withScreenTail(screen, err)
}

// withScreenTail is withPaneTail's formatting half, split out so
// explainBlockedStart -- which has already read the screen for its own
// reasons -- can append the same tail without reading the pane a second
// time. Kept as one function rather than two copies of three lines: a
// duplicated body drifts, and the two callers must keep saying "the pane
// shows" the same way, since a reader who has seen one failure quote a
// pane should recognize the next.
func withScreenTail(screen string, err error) error {
	tail := paneTail(screen)
	if tail == "" {
		return err
	}
	return fmt.Errorf("%w; the pane shows: %s", err, tail)
}

// explainBlockedStart turns herdr's own `agent_not_ready` refusal into
// something the user can act on, and returns every other error untouched.
//
// herdr 0.9.0's detection manifest learned to recognize Claude Code's
// first-run trust prompt, so it now reports that screen as
// `agent_status: "blocked"` rather than the idle/interactive_ready it
// reported on 0.8.2 (see dialog.go's own header for what that used to
// cost). `agent start` polls for readiness and refuses a blocked agent
// outright, so on 0.9.0 a submit into any FRESH WORKTREE -- a path Claude
// Code has never been trusted in, which is every worktree the first time --
// fails at the launch step. Upstream is right to refuse; what it cannot
// know is that the agent is running fine and is one keystroke from ready,
// which makes "starting agent failed" a frightening message about a session
// that is healthy.
//
// So: on that one code, read the pane and say what is actually true. A
// known dialog signature (dialog.go) gets the specific instruction; any
// other blocked-at-startup screen gets quoted verbatim, which is the same
// service withPaneTail does for a detection timeout and is strictly better
// than a bare error code. A pane that cannot be read leaves herdr's error
// exactly as it was -- never replace a real diagnosis with a complaint
// about not being able to fetch one.
//
// The instruction is deliberately FIRST in the message and herdr's own
// error last. SubmitView.stepValue truncates a step's value at the head
// (v2 spec §7, "keeping the informative end"), so at an 80-cell popup only
// the opening clause fits the step's row. The whole thing, herdr's error
// code included, is in `create`'s stderr and `--json`, and below the
// popup's rows (#395), where a short popup clips it first. The action
// belongs where the user with the narrowest window will still see it.
//
// kind is the agent kind being launched ("claude"), used only to name it;
// an empty kind falls back to "the agent" rather than opening the sentence
// with a space.
//
// On another machine the pane is on a screen the laptop is not showing, so
// the instruction says where (machine spec §8.5).
func explainBlockedStart(ctx context.Context, r herdrc.Runner, on Machine, kind, paneID string, err error) error {
	if !isBlockedAgentError(err) || paneID == "" {
		return err
	}
	screen, readErr := r.AgentRead(ctx, paneID)
	if readErr != nil {
		return err
	}
	if sig := blockingDialogSignature(screen); sig != "" {
		where := "in the pane"
		if on.Remote() {
			where = "on " + on.Label
		}
		return fmt.Errorf("%s started; answer the dialog %s, then keep this session -- it is showing %q: %w",
			agentKindName(kind), where, sig, err)
	}
	return withScreenTail(screen, err)
}

// agentKindName names an agent kind in prose, falling back to "the agent"
// for an empty one. Build never emits an OpAgentStart with an empty Kind
// (Input.AgentKind is resolved before it), but a hand-built op can, and a
// sentence starting " started; answer the dialog" is worse than a generic
// one.
func agentKindName(kind string) string {
	if kind == "" {
		return "the agent"
	}
	return kind
}

// paneTail is what a failure quotes of screen: the last paneTailLines
// non-blank lines, reaching further only to take in a launcher refusal and
// the command above it (#357).
//
// A fixed count is fitted to one refusal and misses the next. Six was
// counted against the ownership refusal (refusedLaunchScreen in
// exec_test.go) and reached its echoed command exactly; the tenants-file
// refusal that replaced it (tenantsRefusalScreen, recorded the same way)
// prints six lines of its own, and six quoted zsh's error and three hint
// lines -- neither the word `refused` nor what was run. Raising the count
// to the nine that screen needs would hold until the wrapper's wording
// next changed. So the quote is anchored on the refusal instead: it starts
// one line above the lowest line refusalLine matches, which on both
// recorded screens is the echoed command.
//
// The anchor only ever EXTENDS the quote. A refusal that sits inside the
// usual tail -- the ownership one, or a one-line refusal under a short
// prompt -- gets the same paneTailLines it got before, so every screen
// without a long refusal on it reads exactly as it did.
func paneTail(screen string) string {
	return lastNonBlankLines(screen, max(paneTailLines, refusalDepth(screen)))
}

// refusalLine matches the first line of a wrapper's refusal, in the
// `<program>: refused` shape every launcher wrapper observed so far has
// used (`clauth: refused — …`, and the wrapper prints the same line for
// `claude` and `hspawn`). Anchored to the start of the line and to a
// program-name shape, so that an agent's own prose saying something was
// refused does not stretch a blocked-start quote: explainBlockedStart
// shares this through withScreenTail.
var refusalLine = regexp.MustCompile(`^[\w.+-]+: refused\b`)

// refusalDepth returns how many non-blank lines, counted from the bottom
// of screen, reach the line above its lowest refusal line -- or 0 when no
// refusal line is within paneTailMaxLines of the bottom.
//
// The +1 is the echoed command, which is half of any launch diagnosis and
// the whole of #72's. A refusal found at the very edge of the window is
// quoted without it rather than not at all.
func refusalDepth(screen string) int {
	lines := strings.Split(screen, "\n")
	depth := 0
	for i := len(lines) - 1; i >= 0 && depth < paneTailMaxLines; i-- {
		t := strings.TrimSpace(lines[i])
		if t == "" {
			continue
		}
		depth++
		if refusalLine.MatchString(t) {
			return min(depth+1, paneTailMaxLines)
		}
	}
	return 0
}

// paneTailLines is how much of the pane a failure quotes when no refusal
// line reaches further (paneTail).
//
// Three was counted against a rejection whose every part was one line --
// the echoed command, zsh's "no matches found", the new prompt (#72). Six
// was counted against the ownership refusal (#350): the echoed command,
// three lines of `clauth: refused`, then the user's own two-line prompt,
// which put the command sixth from the bottom. That screen is now reached
// by the refusal anchor at any value of this constant, so six is no longer
// load-bearing there. It is kept rather than lowered for a refusal the
// anchor cannot recognise -- a wrapper that words its refusal some other
// way -- which gets the reach the last one measured needed, and because
// lowering it would shorten every other quote for no measured gain.
//
// The popup's row never reaches it: SubmitView.stepValue truncates a step's
// value keeping the HEAD, and herdr's own error fills the value column on
// its own. These lines are read in `create`'s stderr and its --json
// `error`, and since #395 in the popup's repeat of a reason its row cut.
// Leading with the pane instead was tried and measured worse -- see
// withPaneTail.
//
// NOTE it is shared with explainBlockedStart, through withScreenTail, so
// moving it moves the blocked-start quote too. That caller appends to
// herdr's agent_not_ready envelope, where six joined lines is already a
// long tail; it is the same screen and the same reader, so one budget is
// right, but a change made for the detection path lands there as well.
const paneTailLines = 6

// paneTailMaxLines bounds how far up paneTail looks for a refusal, and so
// how long a quote can grow. The tenants-file refusal needs nine; twelve
// leaves room for a fault that runs to a few lines of its own, while a
// refusal further up than that is more likely an earlier command's than
// this launch's, and the quote is one joined line in an error message.
const paneTailMaxLines = 12

// lastNonBlankLines returns the last n non-blank lines of s joined by " | ",
// trimmed, or "" when there are none.
//
// Joined rather than kept multi-line because the caller's error string ends
// up on a failure screen that budgets its rows; a screen dump with embedded
// newlines would push that layout past the height it was asked for, which
// is the same hazard the Linear and clauth reasons flatten for.
func lastNonBlankLines(s string, n int) string {
	lines := strings.Split(s, "\n")
	var kept []string
	for i := len(lines) - 1; i >= 0 && len(kept) < n; i-- {
		if t := strings.TrimSpace(lines[i]); t != "" {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		return ""
	}
	// kept was gathered bottom-up; put it back in reading order.
	for i, j := 0, len(kept)-1; i < j; i, j = i+1, j-1 {
		kept[i], kept[j] = kept[j], kept[i]
	}
	return strings.Join(kept, " | ")
}

// unsentPromptText returns the prompt text of an OpAgentPrompt in ops that
// did NOT reach the agent, given the index of the op that failed, or "" if
// there is no prompt op or it had already succeeded.
//
// "Did not reach the agent" is every prompt op at or after failedIdx: ops
// after it never ran at all, and the one AT it is the failing op itself --
// which promptIfReady may well have refused deliberately, without sending
// a byte (dialog.go's guard). Both cases owe the user their text back.
func unsentPromptText(ops []Op, failedIdx int) string {
	for i := failedIdx; i >= 0 && i < len(ops); i++ {
		if ops[i].Kind == OpAgentPrompt && ops[i].Prompt != nil {
			return ops[i].Prompt.Text
		}
	}
	return ""
}

// isTopologyKind reports whether kind is one of the four ops that can
// produce a herdrc.CreatedTopology (i.e. carries gotTopo=true in Execute's
// loop below) -- OpAgentStart and everything after it never do.
func isTopologyKind(kind OpKind) bool {
	switch kind {
	case OpWorktreeCreate, OpWorkspaceCreate, OpTabCreate, OpPaneSplit:
		return true
	default:
		return false
	}
}

// topologyIndices returns the index of the FIRST topology-producing op in
// ops and the LAST one (placement spec §5.1's "space" and "agent pane").
// Build emits exactly one topology op, so for its plans the two are the
// same index; placement spec §5.3 once appended a second after a worktree
// create, and §14 removed it. The distinction is kept rather than folded
// away because it costs nothing and is the executor's whole contract for
// a plan that ever places the agent apart from its space again -- a herdr
// that can create a checkout without a workspace (§8.4) would be one.
// ops with no topology-producing op at all (which Build never returns,
// but Execute must not panic against a hand-built one) answers (-1, -1).
func topologyIndices(ops []Op) (space, agentPane int) {
	space, agentPane = -1, -1
	for i, op := range ops {
		if !isTopologyKind(op.Kind) {
			continue
		}
		if space == -1 {
			space = i
		}
		agentPane = i
	}
	return space, agentPane
}

// Execute runs ops in order against r. It threads each op's step-1 output
// (the topology op's workspace/tab/pane ids) into every later op that
// needs it -- OpAgentStart's Agent.PaneID, OpClauthLaunch's PaneRun
// target pane, OpAwaitDetection's target pane, and OpAgentPrompt's
// Prompt.Target -- since Build (build.go) leaves those fields empty for
// exactly this reason. Execute reports Progress before and after each op
// and stops at the first op that fails, after that op's busy retry budget
// (if any) is exhausted. A step that succeeded with a caveat reports
// StepFailedNonFatal and stops nothing. It never panics: an Op whose Kind
// requires a request field that is nil (see malformedOpError) fails that
// op gracefully instead of dereferencing nil.
func Execute(ctx context.Context, r herdrc.Runner, ops []Op, opts ExecOpts, onProgress func(Progress)) ExecResult {
	result := ExecResult{FailedIndex: -1}
	// Scoped here rather than by the caller, so a remote plan cannot be run
	// against the local server: every op carries the same machine (Build
	// stamps it) (machine spec §8.1). A local plan is left with the runner
	// it was handed, exactly as before the field existed.
	if len(ops) > 0 && ops[0].Machine.Remote() {
		r = r.On(ops[0].Machine.ID)
	}
	spaceIdx, agentPaneIdx := topologyIndices(ops)
	if report := onProgress; report != nil {
		// Kind is stamped here, once, rather than threaded through every
		// helper that reports a step on the op's behalf.
		onProgress = func(p Progress) {
			if p.Index >= 0 && p.Index < len(ops) {
				p.Kind = ops[p.Index].Kind
			}
			report(p)
		}
	}

	var agentPane string
	haveAgentPane := false
	total := len(ops)
	// envSettled: settleEnv has run, so a later launch op does not wait on
	// the same pane again.
	envSettled := false

	for i, op := range ops {
		emitProgress(onProgress, i, total, op.Label, StepRunning, nil)

		var topo herdrc.CreatedTopology
		gotTopo := false
		var reused bool
		var reusedLabel string
		var claimed *herdrc.CreatedTopology
		var createdBranch, baseCommit string
		// caveat is what a step that succeeded left undone, reported as
		// StepFailedNonFatal in place of StepDone: a branch still tracking
		// the base it was cut from (#221), or a new plain space left
		// unmarked for pane-reaper (markReapSpace).
		var caveat error
		// neverAsked is a worktree op that failed before `worktree create`
		// was called, which is evidence of its own that nothing was made.
		var neverAsked bool
		// trust is what the worktree op did about the new checkout's
		// .envrc and mise config, said in the step's Note whatever the
		// step's state.
		var trust TrustOutcome

		// promptTyped is the one piece of per-op state that is deliberately
		// NOT reset per attempt, unlike everything above it and unlike the
		// closure's own reset block below. Those are reset because a stale
		// true is the hazard there (a false SpaceReused refuses a clean the
		// user wanted). Here a stale true is the SAFE direction -- it refuses
		// a clean and sends the user to the pane -- while a stale false is
		// the injury: it would let `--on-failure clean` remove a pane herdr
		// may already have typed a prompt into. It is read only where runErr != nil
		// below, so a busy-retry that eventually succeeds never sees it.
		var promptTyped bool

		attempt := func() error {
			// Reset per ATTEMPT, not per op: retryBusy may re-run this closure,
			// and state a first attempt reached must not leak into a second one
			// that fails earlier -- a stale reused=true would give CleanCheck a
			// false SpaceReused and make it refuse to clean a space nobody else
			// owned. Unreachable today, since retryBusy only retries
			// agent_pane_busy and none of the three calls in OpWorktreeCreate
			// can return it, which is exactly why it is worth three lines rather
			// than a reader's trust.
			gotTopo, reused, claimed, neverAsked = false, false, nil, false
			reusedLabel, createdBranch, baseCommit = "", "", ""
			caveat = nil
			trust = TrustOutcome{}

			var err error
			switch op.Kind {
			case OpWorktreeCreate:
				if op.Worktree == nil {
					return malformedOpError(op.Kind)
				}
				// The reuse check runs UNCONDITIONALLY for every worktree
				// create, whether or not this op is the agent-pane op:
				// SpaceReused/SpaceLabel feed CleanCheck's refusal (§5.4)
				// regardless of where the agent ends up. The list call
				// goes BEFORE the create and its failure fails the step --
				// fail closed, before anything is half-built (§5.2).
				//
				// The before/after id-SET comparison is exact, not a
				// heuristic (design §3, §11 item 7): herdr allocates
				// workspace ids from a monotonic counter and documents
				// them as stable, never recycled (herdr:src/workspace.rs
				// ~line 179, "Stable public workspace identity, independent
				// of display order" -- cited here per the design's own
				// recommendation, so the next reader finds the guarantee
				// this relies on rather than re-deriving it). The only
				// false reading is a THIRD PARTY opening a workspace in
				// the sub-second window between this list call and the
				// create, and then that same create reusing it -- two
				// coincidences, and the failure is benign (one extra tab
				// in a workspace herdr had just made).
				before, listErr := r.WorkspaceList(ctx)
				if listErr != nil {
					neverAsked = true
					return fmt.Errorf("checking which workspaces already exist: %w", listErr)
				}
				existed := make(map[string]bool, len(before))
				labelOf := make(map[string]string, len(before))
				for _, w := range before {
					existed[w.WorkspaceID] = true
					labelOf[w.WorkspaceID] = spaceOf(w).Label
				}
				// The same kind of evidence for the branch, taken at the
				// same moment (#173): herdr's reply cannot say whether it
				// made the branch, so "absent a moment before" is the only
				// proof there is. Not a gate -- an unreadable answer just
				// leaves the branch unclaimed, which a clean keeps.
				host := op.Machine.Git()
				// On another machine the worktree is cut from that
				// machine's clone, which herdr does not fetch first
				// (machine spec §3.3) and which can be weeks stale -- so
				// it is fetched here, and a fetch or a base that fails is
				// fatal before herdr is asked: a session silently cut from
				// last month's origin/main is the failure this exists to
				// prevent (§8.3).
				if op.Machine.Remote() {
					fetchCtx, cancel := context.WithTimeout(ctx, remoteFetchTimeout)
					err := host.FetchPrune(fetchCtx, op.Worktree.Cwd)
					// Once more, inside the same bound: sessions spawned
					// together into one clone fetch at once, and git refuses
					// the later fetch while the earlier holds a ref lock.
					if err != nil && fetchCtx.Err() == nil {
						// A moment for the other fetch to let go of the
						// lock; the bound still applies to the wait.
						select {
						case <-time.After(fetchRetryPause):
							err = host.FetchPrune(fetchCtx, op.Worktree.Cwd)
						case <-fetchCtx.Done():
						}
					}
					cancel()
					if err != nil {
						neverAsked = true
						return fmt.Errorf("fetching on %s before cutting the worktree: %w", op.Machine.Label, err)
					}
				}
				newBranch := branchIsAbsent(ctx, host, op.Worktree.Cwd, op.Worktree.Branch)
				// Unreadable leaves the base unrecorded, which the clean
				// then resolves for itself (cleanBase) -- here. On another
				// machine it is the base that was just fetched, and
				// unreadable means herdr would be handed a ref the clone
				// does not have.
				var baseErr error
				baseCommit, baseErr = commitAt(ctx, host, op.Worktree.Cwd, op.Worktree.Base)
				if baseErr != nil && op.Machine.Remote() {
					neverAsked = true
					return fmt.Errorf("%s on %s after a fetch: %w", op.Worktree.Base, op.Machine.Label, baseErr)
				}

				req := *op.Worktree
				req.Focus = opts.focus(req.Focus)
				topo, err = r.WorktreeCreate(ctx, req)
				if err != nil {
					return err
				}
				gotTopo = true
				if newBranch && topo.Branch == op.Worktree.Branch {
					createdBranch = op.Worktree.Branch
				}
				if existed[topo.WorkspaceID] {
					reused = true
					reusedLabel = labelOf[topo.WorkspaceID]
				}
				// After the reuse verdict, which CleanCheck needs for this
				// failure as for any other, and before the claim, which would
				// add a tab to the user's workspace for an agent that will not
				// be started.
				if err := wrongBranch(op.Worktree.Branch, topo.Branch); err != nil {
					return err
				}
				// Before anything else this step asks the machine: herdr has
				// just started the new pane's shell, and its first prompt
				// runs direnv's hook, which prints ".envrc is blocked" for
				// an allow that lands after it. Best-effort -- the outcome
				// is a note, never this step's error.
				trust = extendTrust(ctx, op, topo.CheckoutPath)
				// Only for a branch this run made: one the user already had
				// keeps whatever it tracks.
				if createdBranch != "" {
					caveat = untrackBase(ctx, host, op.Worktree.Cwd, createdBranch, op.Worktree.Base)
					if caveat != nil && op.Machine.Remote() {
						caveat = fmt.Errorf("on %s: %w", op.Machine.Label, caveat)
					}
				}

				// Only a space this create made (reapspace.go): a reused one
				// was somebody's before the session and stays theirs after.
				// A mark that fails here is no caveat: this space is a linked
				// worktree's, whose last pane pane-reaper closes on that
				// record alone, so the session loses nothing, and a warning
				// that its pane "will stay open" would be false (review of
				// PR 444, finding 1). The token is still written, so the
				// space says what it is should herdr rename that record.
				if op.MarkSpaceDisposable && !reused {
					_ = markReapSpace(ctx, r, op.Machine, topo.WorkspaceID)
				}

				if reused {
					if i == agentPaneIdx {
						// The correction: a fresh TAB, not a split -- a
						// split changes the geometry of a tab the user
						// owns, where a tab only adds one entry to their
						// tab bar (§5.2). Fires only here: if a placement
						// op follows, IT decides where the agent runs, and
						// a claim in the reused workspace would be litter.
						claim, claimErr := r.TabCreate(ctx, herdrc.TabCreateReq{
							Workspace: topo.WorkspaceID,
							Cwd:       topo.CheckoutPath,
							Label:     op.Worktree.Label,
							Focus:     opts.focus(true),
						})
						if claimErr != nil {
							return claimErr
						}
						claimed = &claim
					}
				}
				return nil
			case OpWorkspaceCreate:
				if op.Workspace == nil {
					return malformedOpError(op.Kind)
				}
				req := *op.Workspace
				req.Focus = opts.focus(req.Focus)
				topo, err = r.WorkspaceCreate(ctx, req)
				gotTopo = err == nil
				if err == nil && op.MarkSpaceDisposable {
					caveat = markReapSpace(ctx, r, op.Machine, topo.WorkspaceID)
				}
			case OpTabCreate:
				if op.Tab == nil {
					return malformedOpError(op.Kind)
				}
				req := *op.Tab
				req.Focus = opts.focus(req.Focus)
				topo, err = r.TabCreate(ctx, req)
				gotTopo = err == nil
			case OpPaneSplit:
				if op.Split == nil {
					return malformedOpError(op.Kind)
				}
				req := *op.Split
				req.Focus = opts.focus(req.Focus)
				topo, err = r.PaneSplit(ctx, req)
				gotTopo = err == nil
			case OpAgentStart:
				if op.Agent == nil {
					return malformedOpError(op.Kind)
				}
				req := *op.Agent
				req.ExtraArgs = opts.withAgentSettings(req.ExtraArgs)
				if req.PaneID == "" && haveAgentPane {
					req.PaneID = agentPane
				}
				// herdr types into a shell whose load has not started,
				// then waits for the agent it typed; a load settleEnv could
				// not see holds that line, so the wait allows for it.
				if result.EnvTrust.envLoaded() {
					req.Timeout = agentStartWait + envLoadBusyBudget
				}
				err = startAgentWithDedupe(ctx, r, req)
				if opts.TrustWait > 0 && isBlockedAgentError(err) {
					// Not a failure but a wait (#115). If it comes back
					// blocked anyway -- the budget ran out with the dialog
					// still up -- explainBlockedStart below turns THAT
					// error into the instruction instead, and herdr's own
					// agent_not_ready envelope drops out of the message: by
					// then the interesting fact is that five minutes passed
					// unanswered, not that the launch was refused.
					err = waitThroughDialog(ctx, r, onProgress, i, total, op.Label, req.PaneID, op.Timeout, opts.TrustWait)
				}
				// Runs AFTER the dedupe loop, so it sees the error the step
				// actually failed with rather than an intermediate
				// agent_name_taken, and returns everything that is not
				// agent_not_ready untouched -- including agent_pane_busy,
				// which retryBusy one level up still has to recognize.
				err = explainBlockedStart(ctx, r, op.Machine, req.Kind, req.PaneID, err)
				// And Path A gets the same pane quote Path B's detection
				// wait gets, for the same failure: a wrapper in the pane's
				// shell refusing the launch line herdr typed (#350). herdr
				// reports that as a startup timeout whose message says only
				// that it waited, so the reason is on the pane and nowhere
				// else.
				//
				// ONE error, named, rather than everything that is not
				// already explained. The first draft of this used a
				// `default:` arm, which #352's review caught: an
				// agent_name_taken or an agent_start_failed carries its own
				// diagnosis, and prepending six lines of somebody's shell
				// prompt to it buys a subprocess and pushes the real reason
				// out of the popup's value column. Classifying a failure by
				// what it is not is how that happens, which is the same
				// lesson #144 records one layer down.
				if errors.Is(err, herdrc.ErrAgentStartTimeout) {
					err = withPaneTail(ctx, r, req.PaneID, err)
				}
			case OpClauthLaunch:
				paneID := ""
				if haveAgentPane {
					paneID = agentPane
				}
				// The agent's arguments end the typed line on both of
				// clauthLaunchCommand's spellings, so the file goes last.
				err = r.PaneRun(ctx, paneID, op.RunEnv, opts.withAgentSettings(op.RunArgv))
			case OpAwaitDetection:
				paneID := ""
				if haveAgentPane {
					paneID = agentPane
				}
				// The first poll deliberately runs with NO blocked budget,
				// so blocked still comes back as a verdict rather than
				// being absorbed silently inside herdrc. That is what lets
				// this path emit StepWaiting at the same moment Path A does
				// -- herdrc has no way to report "I have started waiting"
				// mid-call, and one extra `agent get` is a cheap price for
				// both paths running the same three lines.
				// settleEnv waited out the environment load before the
				// launch line was typed. A load it could not see -- one that
				// began after it looked -- still holds the typed line until
				// it finishes, so the detection allows for that too. Nothing
				// is pressed here: ctrl+c now would flush the typed line, and
				// a detection timeout cannot tell a slow environment from a
				// slow agent.
				timeout := op.Timeout
				if result.EnvTrust.envLoaded() {
					timeout += envLoadBusyBudget
				}
				err = r.AwaitDetection(ctx, paneID, timeout, 0)
				if opts.TrustWait > 0 && isBlockedAgentError(err) {
					err = waitThroughDialog(ctx, r, onProgress, i, total, op.Label, paneID, op.Timeout, opts.TrustWait)
				}
				switch {
				case err == nil:
				case isBlockedAgentError(err):
					// Path B's equivalent of #90's refused start: the agent
					// is up and waiting on a dialog, which is an instruction
					// to give rather than a timeout to report.
					err = explainBlockedStart(ctx, r, op.Machine, op.AgentKind, paneID, err)
				case errors.Is(err, herdrc.ErrAgentGone):
					// Already explained by waitThroughDialog, and the pane
					// tail below would only quote a shell prompt.
				default:
					err = withPaneTail(ctx, r, paneID, err)
				}
			case OpAgentPrompt:
				if op.Prompt == nil {
					return malformedOpError(op.Kind)
				}
				req := *op.Prompt
				if req.Target == "" && haveAgentPane {
					req.Target = agentPane
				}
				// send is promptIfReady plus the one fact that outlives a
				// single attempt. Every attempt in this op goes through it,
				// so there is exactly one place that records that the text
				// went out and one place that tells the guard how to word a
				// refusal once it has.
				send := func() error {
					typed, e := promptIfReady(ctx, r, req, promptTyped)
					if typed {
						promptTyped = true
					}
					return e
				}
				err = send()
				if opts.TrustWait > 0 && isUnsafeScreenError(err) {
					// One retry, never a loop: the wait already ran until
					// the screen was clear, so a second refusal is a
					// different dialog and a real refusal.
					//
					// isUnsafeScreenError rather than errAgentOnDialog
					// alone because #116 gave the wait a second thing to
					// wait out -- a pane that has not painted -- and
					// deliberately excludes errPromptSwallowed, which is
					// the one refusal that arrives with text already sent.
					if waitErr := waitThroughPromptDialog(ctx, r, onProgress, i, total,
						op.Label, req.Target, op.Timeout, opts.TrustWait); waitErr != nil {
						err = waitErr
					} else {
						err = send()
					}
				}
				// A stalled send means herdr saw the agent do NOTHING --
				// positive evidence nothing was PROCESSED, which is the one
				// prompt failure worth sending again. Not "nothing was
				// delivered": herdr writes the text and Enter before it
				// starts watching (herdr v0.9.0, src/api/wait.rs), which is
				// why two stalls leave delivery unknown rather than false.
				// Deliberately not ErrPromptWaitTimeout beside it: that one
				// means the agent WAS working, and resending would give a
				// busy agent its instructions twice (#108).
				//
				// Exactly one extra attempt, behind the same guard as the
				// first send, so a TUI that buffered the keystrokes it was
				// handed while starting cannot be fed the same prompt
				// repeatedly. And not always a second copy: a stall can
				// leave the first one in the input box, where typing again
				// joins the two into one turn (#371). retryStalledPrompt
				// reads the box first and presses Enter on what is there.
				//
				// Ungated by opts.TrustWait, unlike the two waits above, and
				// that asymmetry is the point (#132): TrustWait budgets a
				// wait for a PERSON to answer a dialog, and #115's decision
				// 2 -- headless `create` passes zero -- is about not waiting
				// five minutes for one nobody will answer. A two-second settle
				// for a TUI to finish its first paint waits for nobody, so
				// the budget has nothing to say about it. Gating it here was
				// PR #117 hanging a later discovery on the knob that
				// happened to be beside it, and it cost `create` its only
				// retry and the popup its retry whenever a user set
				// `trust_wait_ms = 0`.
				retried := false
				if errors.Is(err, herdrc.ErrPromptStalled) {
					select {
					case <-ctx.Done():
					case <-time.After(promptRetrySettle):
					}
					// The retype goes through sendPrompt, not send: the
					// retry's guard read has already been made, and the
					// box judged from it.
					retype := func() error {
						typed, e := sendPrompt(ctx, r, req)
						if typed {
							promptTyped = true
						}
						return e
					}
					err = retryStalledPrompt(ctx, r, req, promptTyped, retype)
					retried = true
				}
				switch {
				case errors.Is(err, herdrc.ErrPromptWaitTimeout):
					err = explainUnconfirmedPrompt(err)
				case errors.Is(err, herdrc.ErrPromptStalled):
					err = explainStalledPrompt(err)
				case errors.Is(err, herdrc.ErrPromptAgentGone):
					err = explainPromptKilledAgent(err)
				case errors.Is(err, herdrc.ErrPromptSendFailed):
					err = explainPromptSendFailed(err, retried)
				}
			default:
				err = fmt.Errorf("plan: execute: unknown op kind %v", op.Kind)
			}
			return err
		}

		// unproven is sticky across attempts, as promptTyped is: an attempt
		// that made a checkout and was then retried leaves a refusal that is
		// evidence only about the retry. NothingCreated needs every attempt
		// to show it made nothing (#192). Unreachable since retryBusy reads
		// herdr's code rather than the text (#144), because no create call
		// answers agent_pane_busy; kept for the same reason as the reset in
		// attempt above.
		var unproven bool
		// A shell loading an environment this run allowed is busy for as
		// long as that takes. settleEnv below normally waits it out first;
		// this is for the load it could not see, one that started after it
		// looked or a pane whose foreground herdr could not report.
		budget := busyRetryBudget
		if result.EnvTrust.envLoaded() {
			budget = envLoadBusyBudget
		}
		run := func() error {
			err := attempt()
			if err != nil && (gotTopo || !neverAsked && !errors.Is(err, herdrc.ErrNothingCreated)) {
				unproven = true
			}
			return err
		}
		// The environment never fails a create (the operator's rule,
		// 2026-10-14): before the agent is launched in a shell loading the
		// .envrc this run allowed, the load is waited for, and interrupted
		// if it outlasts its budget (settleEnv). Once per run, on whichever
		// op launches it -- Path A's start or a pinned account's typed line.
		var stepNote string
		if (op.Kind == OpAgentStart || op.Kind == OpClauthLaunch) && result.EnvTrust.envLoaded() && !envSettled {
			envSettled = true
			pane := agentPane
			if op.Agent != nil && op.Agent.PaneID != "" {
				pane = op.Agent.PaneID
			}
			if pane != "" && settleEnv(ctx, r, pane) {
				result.EnvTrust.Interrupted = true
				stepNote = interruptedNote()
			}
		}
		runErr := retryBusy(ctx, budget, run)
		if op.Kind == OpWorktreeCreate {
			stepNote = trust.Note()
		}

		if runErr != nil {
			// A step that failed AFTER its own space op already succeeded
			// still leaves a space behind to account for: §5.2's reuse
			// correction runs INSIDE the worktree step, so `worktree create`
			// can have mutated real herdr state -- a checkout on disk, a
			// workspace holding it -- before the claim that follows it
			// failed. Recording the space here is what gets the
			// keep-or-clean gate offered at all: handleSubmitDone treats
			// Created == nil as "nothing to clean", which is the right
			// answer for §5.2's fail-closed list call (nothing was built
			// yet) and the wrong one for this case.
			if gotTopo && i == spaceIdx {
				c := topo
				result.Created = &c
				result.SpaceReused = reused
				result.SpaceLabel = reusedLabel
				result.CreatedBranch = createdBranch
				result.BaseCommit = baseCommit
				result.EnvTrust = trust
			}
			wrapped := fmt.Errorf("plan: execute: %s: %w", op.Label, runErr)
			emitProgress(onProgress, i, total, op.Label, StepFailed, wrapped)
			result.FailedIndex = i
			// unproven counts gotTopo too, because a reuse claim's refused
			// `tab create` is marked as well, and by then worktree create has
			// made a checkout.
			result.NothingCreated = i == 0 && !unproven
			result.PromptText = unsentPromptText(ops, i)
			// Set here rather than inside the retried closure above: a
			// busy-retry that eventually succeeds must not leave the flag
			// behind, and by this point runErr is the error that actually
			// ended the run.
			result.PromptUnconfirmed, result.promptUnconfirmedCause =
				classifyPromptDelivery(runErr, promptTyped)
			return result
		}

		if gotTopo {
			if i == spaceIdx {
				c := topo
				result.Created = &c
				if reused {
					result.SpaceReused = true
					result.SpaceLabel = reusedLabel
				}
				result.CreatedBranch = createdBranch
				result.BaseCommit = baseCommit
				result.EnvTrust = trust
			}
			if i == agentPaneIdx {
				// The whole topology, not just the pane: a reuse claim
				// (§5.2) moves the agent's tab as well as its pane, and a
				// caller that is handed a pane id alone cannot tell which
				// tab to address (#99).
				at := topo
				if claimed != nil {
					at = *claimed
				}
				agentPane = at.PaneID
				haveAgentPane = true
				result.AgentAt = &at
			}
		}
		if caveat != nil {
			emitProgressNote(onProgress, i, total, op.Label, StepFailedNonFatal,
				fmt.Errorf("plan: execute: %s: %w", op.Label, caveat), stepNote)
			continue
		}
		emitProgressNote(onProgress, i, total, op.Label, StepDone, nil, stepNote)
	}

	return result
}

// CleanDecision is CleanCheck's verdict: whether Clean is safe to run for
// the space Execute created, and -- when it isn't -- a human-readable
// reason to show the user (spec §9: "the clean option is disabled with
// the reason shown").
type CleanDecision struct {
	Allowed bool
	Reason  string

	// Branch is what an allowed clean does with the worktree's branch, for
	// the popup's line and create's report to say. NoBranch whenever the
	// clean is refused: a refused clean does nothing to anything.
	Branch BranchFate
}

// CleanOutcome is what a Clean that removed the space did with its
// worktree's branch -- the zero value for a space with no worktree. Exactly
// one of the two pairs is set for a worktree.
type CleanOutcome struct {
	// DeletedBranch is the branch Clean deleted, or found already gone: its
	// name is free again either way, which is what a caller about to retry
	// with the same title needs. DeletedTip is the commit it pointed at when
	// Clean deleted it, and `git branch <DeletedBranch> <DeletedTip>` puts
	// it back; empty for a branch that was already gone.
	DeletedBranch, DeletedTip string

	// KeptBranch is the branch that outlived a clean that removed the
	// checkout, and KeptReason says why, ready to show beside it: nothing
	// shows this run made it (the case CleanCheck predicts as BranchKept),
	// or it turned out to hold commits nothing else does, or git would not
	// delete it -- the last carrying the command that finishes the job.
	KeptBranch, KeptReason string
}

// CleanRefusal is Clean declining to start: before removing anything, it
// found that CleanCheck's verdict no longer holds -- the branch it would
// delete has gained a commit, or cannot be read at all. Nothing was
// removed, so the space is exactly as it was, and Reason is a sentence of
// the same kind as CleanDecision.Reason: a caller shows it where it shows
// CleanCheck's own refusals, and stops offering the clean (#173).
type CleanRefusal struct{ Reason string }

func (e *CleanRefusal) Error() string {
	return "plan: clean: " + e.Reason + " -- nothing was removed"
}

// BranchFate is what Clean does with a worktree's branch (#173). herdr's
// `worktree remove` keeps the branch by design, so without Clean deleting
// it a retry with the same title derives the same name and is refused.
type BranchFate int

const (
	// NoBranch: there is no worktree branch to speak of -- the space is
	// not a worktree, or the clean is refused.
	NoBranch BranchFate = iota
	// BranchDeleted: Clean deletes the branch once the checkout is gone,
	// because this run's create made it (ExecResult.CreatedBranch).
	BranchDeleted
	// BranchKept: Clean removes the checkout and leaves the branch,
	// because nothing shows this run made it.
	BranchKept
)

// CleanCheck reports whether Clean is safe to run for the space Execute
// created (spec §9's keep-or-clean gate). A REUSED space (placement spec
// §5.2's SpaceReused) is refused OUTRIGHT and before anything else: it is
// a workspace the user, not herdr-draft, opened, and "clean" closing it --
// every tab, every pane -- is not a clean, whatever the checkout inside
// it looks like. Only once that is ruled out does a worktree space defer
// to gitx.Disposable, exactly as before. Non-worktree spaces (a plain
// workspace/tab/pane) have no on-disk checkout to lose and no reuse
// hazard either (only OpWorktreeCreate can silently reuse something) --
// only pane content herdr-draft itself created -- so they are always
// allowed.
func CleanCheck(ctx context.Context, in Input, result ExecResult) CleanDecision {
	// Checked before every other branch on purpose. The branches below ask
	// whether this SPACE is safe to remove -- uncommitted work, a workspace
	// somebody else opened. This one asks whether something is running in
	// it right now, which outranks all of them: on a prompt-wait timeout
	// the agent may be mid-turn on the very prompt that appeared to fail,
	// and `clean` would kill it (#108).
	//
	// One refusal, six reasons, because the ways delivery becomes unknown
	// (ExecResult.PromptUnconfirmed) know different things and the user is
	// being asked to go and look at a pane -- so the sentence has to say
	// what they will be looking for.
	if result.PromptUnconfirmed {
		return CleanDecision{Allowed: false, Reason: unconfirmedCleanReason(result.promptUnconfirmedCause)}
	}
	if result.SpaceReused {
		checkout := ""
		if result.Created != nil {
			checkout = result.Created.CheckoutPath
		}
		// The instruction is `git worktree remove`, not `herdr worktree
		// remove`: the latter is exactly the command that would close the
		// reused workspace (design §8.2 -- herdr stamps worktree tracking
		// onto a reused space same as a created one). Design §11 item 4
		// asks for the exact command in the reason string, not just the
		// path, since it is longer than any reason this gate currently
		// shows and worth the width.
		return CleanDecision{
			Allowed: false,
			Reason: fmt.Sprintf(
				"this session joined %q, a workspace that was already open -- removing the worktree would close it and everything in it. "+
					"The checkout at %s is left in place; remove it yourself with `git worktree remove %s` from the origin repository if you no longer want it.",
				result.SpaceLabel, checkout, checkout,
			),
		}
	}
	if !in.UseWorktree {
		return CleanDecision{Allowed: true, Branch: branchFate(in, result)}
	}

	var checkout string
	if result.Created != nil {
		checkout = result.Created.CheckoutPath
	}

	base, err := cleanBase(ctx, in, result)
	if err != nil {
		return CleanDecision{
			Allowed: false,
			Reason:  fmt.Sprintf("could not determine what this worktree branched from: %v", err),
		}
	}

	ok, reason, err := in.Machine.Git().Disposable(ctx, checkout, base, chosenBase(in))
	if err != nil {
		return CleanDecision{
			Allowed: false,
			Reason:  fmt.Sprintf("could not determine whether the worktree is safe to remove: %v", err),
		}
	}
	if !ok {
		return CleanDecision{Allowed: false, Reason: reason}
	}
	return CleanDecision{Allowed: true, Branch: branchFate(in, result)}
}

// branchFate is what Clean does with in's worktree branch: the one
// statement of it, read by CleanCheck to say so and by Clean to do it, so
// the popup line and create's report cannot promise a delete Clean does
// not make. Only a branch this run made is deleted (ExecResult.
// CreatedBranch); a worktree whose branch nothing shows it made keeps it.
func branchFate(in Input, result ExecResult) BranchFate {
	switch {
	case !in.UseWorktree:
		return NoBranch
	case result.CreatedBranch != "":
		return BranchDeleted
	default:
		return BranchKept
	}
}

// branchIsAbsent reports whether branch is positively absent from dir's
// local branches -- Execute's evidence, taken just before `worktree
// create`, that the create is about to make it. False whenever that cannot
// be shown: no branch named (herdr then invents one this cannot know), no
// directory to ask (git would answer about whichever repository the
// process is in -- #186's hazard), or git failing.
//
// Local refs only (gitx.LocalBranchExists): a name only origin has still
// gets a new local branch from herdr, and that one is this run's.
func branchIsAbsent(ctx context.Context, h gitx.Host, dir, branch string) bool {
	if dir == "" || branch == "" {
		return false
	}
	exists, err := h.LocalBranchExists(ctx, dir, branch)
	return err == nil && !exists
}

// wrongBranch is the worktree step's check of herdr's reply against the
// request (#198). herdr hands the base to `git worktree add -b <branch>
// <path> <base>` (build_worktree_add_new_branch_command, herdr:src/worktree.rs
// at v0.9.0), and git 2.53, given a base that names a branch only a remote
// has by its bare name, checks out a new local branch named after the base,
// tracking the remote's, and never makes the one asked for. herdr reports
// success, and the reply's worktree.branch is the branch git checked out.
// The base list no longer offers such a name and `create` refuses one
// (#194), so this is for every other way to reach git's guess, and for
// anything else that leaves a worktree on a branch nobody asked for: the
// reply is the only evidence of what the checkout is on.
//
// The request is compared as herdr reads it, trimmed
// (start_api_worktree_create, herdr:src/app/api/worktrees/deferred.rs at
// v0.9.0). The reply is compared as herdr spells it. herdr reads the
// checkout's branch with workspace::git_branch
// (herdr:src/workspace/git/discovery.rs at v0.9.0): from the HEAD file,
// exactly, in the usual files-backed repository, and with `git symbolic-ref
// --short HEAD` in a reftable one, whose HEAD file names no branch. --short
// spells refs/heads/<b> the shortest way that is unambiguous, so a branch
// beside a tag of the same name comes back as heads/<b>, and in the end as
// refs/heads/<b>. Each of the three is the branch asked for.
//
// A request that names no branch gets one herdr invented, and a reply that
// names none is a detached checkout, for which herdr omits the field.
// Neither contradicts the request, and a create is not failed over a field
// herdr did not send.
//
// It fails a step herdr has already made a checkout for, so Execute records
// the space as it does for any failure after `worktree create` returned,
// and the keep-or-clean gate is offered. The clean keeps the branch git
// made, because CreatedBranch is only claimed when the reply names the
// branch that was asked for, as written. That claim stays exact on purpose:
// a reply of heads/<b> only costs it, which a clean survives by keeping the
// branch, while matching a trimmed request is what once claimed the user's
// own branch (#190).
func wrongBranch(asked, got string) error {
	asked = strings.TrimSpace(asked)
	if asked == "" || got == "" {
		return nil
	}
	for _, spelling := range []string{asked, "heads/" + asked, "refs/heads/" + asked} {
		if got == spelling {
			return nil
		}
	}
	return fmt.Errorf("herdr checked out %q, not %q", got, asked)
}

// untrackBase removes the upstream a new worktree branch was given by its
// base (#221), and returns what it could not do as an error for the step to
// report. herdr cuts the worktree with `git worktree add -b <branch> <path>
// <base>` and no --no-track (build_worktree_add_new_branch_command,
// herdr:src/worktree.rs at v0.9.0), so under git's default
// branch.autoSetupMerge a base that is a remote-tracking branch --
// origin/develop, or the spawn skill's origin/main -- becomes the branch's
// upstream: the shared branch, under another name. A plain `git push` from
// the session then fails under push.default=simple, and under
// push.default=upstream puts the session's commits on the shared branch.
// With no upstream, the first push makes the session's own
// (push.autoSetupRemote, or `git push -u`).
//
// The caller asks only for a branch this run made. Of those, only one whose
// upstream is the remote-tracking ref the base resolves to is touched, and
// that is read from git rather than inferred from the base's spelling: a
// remote's name can hold a slash. Everything else is left as it is, and
// silently -- a local base, which sets no upstream; a lane's commit, which
// names no ref; an upstream that is anything else. So is a user who set
// branch.autoSetupMerge to always, since that is a request for tracking
// everywhere. `simple` tracks only a branch named like the remote branch it
// was cut from, and that upstream is removed like any other: both paths
// refuse a branch name origin already has, so only another remote's branch
// reaches this, where a push to it would be the harmless one.
//
// A failure is not the create's: the checkout exists by now. It names the
// command that finishes the job, which works from the session's checkout as
// well as from dir, since the two share their branches.
func untrackBase(ctx context.Context, h gitx.Host, dir, branch, base string) error {
	if base == "" {
		base = "HEAD" // herdr's own default, as in commitAt
	}
	upstream, err := h.Upstream(ctx, dir, branch)
	if err != nil {
		return fmt.Errorf("could not check whether branch %s tracks %s, the base it was cut from (%s); "+
			"if `git branch -vv` shows it does, `git branch --unset-upstream %s` stops it", branch, base, gitMessage(err), branch)
	}
	if !strings.HasPrefix(upstream, "refs/remotes/") {
		return nil
	}
	short := strings.TrimPrefix(upstream, "refs/remotes/")
	unchecked := func(why error) error {
		return fmt.Errorf("branch %s tracks %s, which may be the branch it was cut from (could not check: %s); "+
			"if it is, `git branch --unset-upstream %s` stops it", branch, short, gitMessage(why), branch)
	}
	cutFrom, err := h.FullRefName(ctx, dir, base)
	if err != nil {
		return unchecked(err)
	}
	if cutFrom != upstream {
		return nil
	}
	setting, err := h.AutoSetupMerge(ctx, dir)
	if err != nil {
		return unchecked(err)
	}
	if setting == "always" {
		return nil
	}
	if err := h.UnsetUpstream(ctx, dir, branch); err != nil {
		return fmt.Errorf("branch %s still tracks %s, the branch it was cut from (%s); "+
			"`git branch --unset-upstream %s` finishes the job", branch, short, gitMessage(err), branch)
	}
	return nil
}

// commitAt resolves base to a commit in dir, the directory herdr cuts the
// worktree in -- "HEAD" when base is empty, which is the default herdr
// applies itself (start_api_worktree_create,
// herdr:src/app/api/worktrees/deferred.rs at v0.9.0). With no directory it
// is an error rather than a git call, for branchIsAbsent's reason.
func commitAt(ctx context.Context, h gitx.Host, dir, base string) (string, error) {
	if dir == "" {
		return "", errors.New("no directory to resolve the base in")
	}
	if base == "" {
		base = "HEAD"
	}
	return h.ResolveRef(ctx, dir, base)
}

// cleanBase is the commit the clean gate counts "commits beyond the base"
// from: ExecResult.BaseCommit, recorded as the create used it, or --
// when it could not be recorded -- resolveBaseRef's reading of the plan,
// taken now.
func cleanBase(ctx context.Context, in Input, result ExecResult) (string, error) {
	if result.BaseCommit != "" {
		return result.BaseCommit, nil
	}
	return resolveBaseRef(ctx, in)
}

// chosenBase is the base as the user chose it, for a sentence to name: HEAD
// when they chose none, from a linked checkout too, where WorktreeBase is a
// commit nobody typed. For a session on another machine it is the origin
// branch that choice was mapped to (machine spec §6.4). It is never counted
// from (cleanBase).
func chosenBase(in Input) string {
	return cmp.Or(in.BaseRef, "HEAD")
}

// branchName is the worktree's branch as herdr named it in its reply, which
// is the request's own name unless herdr trimmed it or invented one for a
// request that named none.
func branchName(in Input, result ExecResult) string {
	if result.Created != nil && result.Created.Branch != "" {
		return result.Created.Branch
	}
	return in.Branch
}

// branchToDelete is the branch Clean deletes once the checkout is gone, or
// "" for none. It is judged BEFORE anything is removed, and an error -- a
// *CleanRefusal -- means Clean removes nothing.
//
// CleanCheck already refused a worktree carrying commits its base does not
// have, so this asks again only because that verdict can be stale: the
// popup computes it when the step fails, and `c` may be pressed minutes
// later. A commit made in between would be lost by the delete, so the
// branch itself is counted against the base CleanCheck counted from, and a
// branch that now holds work stops the whole clean rather than half of it.
// It cannot close the window the removal itself leaves open -- the agent is
// still running while herdr removes its checkout -- which is what
// settleBranch's second look is for.
//
// A branch already gone is nothing to delete, not a reason to refuse.
func branchToDelete(ctx context.Context, in Input, result ExecResult) (string, error) {
	if branchFate(in, result) != BranchDeleted {
		return "", nil
	}
	branch, dir := result.CreatedBranch, WorktreeSource(in)
	if dir == "" {
		return "", &CleanRefusal{Reason: fmt.Sprintf("no directory to find branch %s in", branch)}
	}
	exists, err := in.Machine.Git().LocalBranchExists(ctx, dir, branch)
	if err != nil {
		return "", &CleanRefusal{Reason: fmt.Sprintf("could not check branch %s: %s", branch, gitMessage(err))}
	}
	if !exists {
		return "", nil
	}
	base, err := cleanBase(ctx, in, result)
	if err != nil {
		return "", &CleanRefusal{Reason: fmt.Sprintf("could not determine what branch %s was cut from: %s", branch, gitMessage(err))}
	}
	ahead, err := in.Machine.Git().CommitsAhead(ctx, dir, "refs/heads/"+branch, base)
	if err != nil {
		return "", &CleanRefusal{Reason: fmt.Sprintf("could not count the commits on branch %s: %s", branch, gitMessage(err))}
	}
	if ahead != 0 {
		return "", &CleanRefusal{Reason: fmt.Sprintf("branch %s now has %d commit(s) of its own", branch, ahead)}
	}
	return branch, nil
}

// settleBranch decides the worktree branch's fate once the checkout is
// gone, with the answer branchToDelete gave before the removal.
//
// It looks again before deleting, and asks the question a delete actually
// turns on: which commits would nothing else hold (gitx.CommitsOnlyOn).
// The look before the removal cannot answer that for the whole clean. The
// agent keeps running while herdr removes its checkout -- herdr stops a
// workspace's panes first only for a forced remove, and this one is not
// (should_shutdown_workspace_terminal_runtimes_for_worktree_remove,
// herdr:src/app/worktrees.rs at v0.9.0) -- so a commit can land after that
// look and before the delete. Once the checkout is gone nothing can commit
// to the branch, so this look has no such window.
//
// A branch that fails it is kept and reported, never an error: the
// checkout and its workspace are already gone, so the clean is done, and
// what is left is a branch to mention.
func settleBranch(ctx context.Context, in Input, result ExecResult, branch string) CleanOutcome {
	switch branchFate(in, result) {
	case NoBranch:
		return CleanOutcome{}
	case BranchKept:
		return CleanOutcome{KeptBranch: branchName(in, result), KeptReason: "nothing shows this run made it"}
	}
	if branch == "" {
		return CleanOutcome{DeletedBranch: result.CreatedBranch}
	}
	dir := WorktreeSource(in)
	only, err := in.Machine.Git().CommitsOnlyOn(ctx, dir, branch)
	switch {
	case err != nil:
		return CleanOutcome{KeptBranch: branch, KeptReason: "could not check what only it holds: " + gitMessage(err)}
	case only != 0:
		return CleanOutcome{KeptBranch: branch, KeptReason: fmt.Sprintf("it holds %d commit(s) nothing else does", only)}
	}
	tip, err := in.Machine.Git().DeleteBranch(ctx, dir, branch)
	if err != nil {
		return CleanOutcome{KeptBranch: branch, KeptReason: fmt.Sprintf(
			"git would not delete it (%s); `git branch -D %s` finishes the job", gitMessage(err), branch)}
	}
	return CleanOutcome{DeletedBranch: branch, DeletedTip: tip}
}

// gitMessage is the part of a gitx error a person reads: git's own first
// line of complaint, without the command, the directory and the exit
// status gitx wraps it in for a log. The whole error when it has no such
// part.
func gitMessage(err error) string {
	msg, _, _ := strings.Cut(err.Error(), "\n")
	if i := strings.LastIndex(msg, "exit status "); i >= 0 {
		if _, rest, ok := strings.Cut(msg[i:], ": "); ok && rest != "" {
			return rest
		}
	}
	return msg
}

// unconfirmedCleanReason is the sentence CleanCheck refuses with, chosen by
// the evidence that made delivery unknown. Each one says what is actually
// known and what the user will be looking at, because "read the pane" is
// useless without "for what".
func unconfirmedCleanReason(cause unconfirmedCause) string {
	switch cause {
	case causeStalledTwice:
		return "the prompt was sent twice and herdr saw the agent do nothing either time, so " +
			"whether the text landed is unknown and the pane may hold two copies of it. " +
			"Read the pane before removing anything."
	case causeFailedAfterSending:
		return "the prompt text had already gone out once when this step failed, so whether it " +
			"landed is unknown and the pane may hold a copy of it -- possibly typed into a " +
			"dialog. Read the pane before removing anything."
	case causeSwallowedByDialog:
		return "a dialog was up after the prompt was typed, with no trace of the prompt on the " +
			"screen, so its Enter may have answered that dialog and whether any of it reached the " +
			"agent is unknown. Read the pane before removing anything."
	case causeAgentGoneAfterSend:
		return "the agent stopped answering after the prompt was typed into it -- most likely it " +
			"exited, which nothing here can see, and if it is still running it has the prompt. " +
			"Read the pane before removing anything."
	case causeSendFailed:
		// Worded to hold after a stall's retry as well as on a first send:
		// "a send", and no claim that the pane may hold nothing.
		return "herdr failed a send (agent_prompt_failed) without saying how far it got, so what " +
			"the pane holds is unknown -- it may include some or all of the prompt, typed but never " +
			"submitted. Read the pane before removing anything."
	case causeLeftInInputBox:
		return "the prompt was typed once and herdr saw the agent do nothing, and Enter pressed on " +
			"it again changed nothing either, so it is most likely still in the agent's input box, " +
			"unsubmitted. Read the pane before removing anything."
	case causeInputBoxNotOnScreen:
		return "the prompt was typed once while the agent was showing something other than its input " +
			"box, a dialog or an error, so it may be waiting in that input box, unsubmitted, behind " +
			"what the agent is showing. Read the pane before removing anything."
	case causeScrolledInputBoxUnverified:
		return "the prompt was typed once and herdr saw the agent do nothing, and the agent's input " +
			"box holds more than its screen shows without that being the whole prompt, so some or all " +
			"of it may be waiting there, unsubmitted. Read the pane before removing anything."
	}
	// causeWaitTimedOut, and the zero value with it. CleanCheck cannot
	// reach that zero value -- the cause is set on the same line as the
	// flag -- and this is the right sentence to fall back to anyway: it is
	// the one that claims the least beyond "go and look".
	return "the prompt may already have been delivered -- the wait for the agent's status " +
		"timed out, which is not proof it failed -- so this session may have an agent " +
		"working in it right now. Read the pane and remove it yourself if it really is idle."
}

// resolveBaseRef is the commit the clean gate counts from when Execute could
// not record one (cleanBase): commitAt's own resolution, of the same base in
// the same directory (WorktreeSource), made at clean time instead of just
// before the create.
//
// Every base becomes a commit here, because the gate counts inside the
// worktree (gitx.Disposable), and there a base that means something per
// checkout names the worktree itself. The empty one, herdr's HEAD, became
// `git rev-list --count ..HEAD`: HEAD..HEAD, zero for every worktree, so the
// gate never refused one carrying work, and that was the default case (I4).
// A literal HEAD or @ did the same, and HEAD~1 counted from the worktree's
// own parent, refusing a pristine worktree as a commit ahead (#193). A branch
// name was never wrong, since every checkout shares the branches, but only a
// commit is safe for every base.
//
// Made at clean time, it is an approximation: the popup's failure screen can
// stay up for minutes, and a source checkout that moved in between is counted
// from where it is now. That is why it is only the fallback (#173). A linked
// checkout's commit (WorktreeBase) is used as it is, with no git call and
// nothing to approximate: the plan already named the exact commit the
// worktree was cut from (#171).
func resolveBaseRef(ctx context.Context, in Input) (string, error) {
	if in.Linked.Commit != "" {
		return in.Linked.Commit, nil
	}
	return commitAt(ctx, in.Machine.Git(), WorktreeSource(in), WorktreeBase(in))
}

// Clean removes the space Execute created for in, once CleanCheck has
// allowed it (spec §9's "clean" choice; placement spec §5.4 -- CleanCheck
// never allows a reused space, so Clean itself does not need to re-check
// that here). It removes ONLY what herdr-draft itself created: live
// probing (Task 2b) found that `herdr worktree create`, run from a repo
// with no workspace already open, also opens an implicit origin-repo
// workspace as a side effect. Clean deliberately does not touch that
// implicit workspace -- closing it is out of scope for v1 and risks
// destroying state the user, not herdr-draft, created. Which is why the
// popup's line for a worktree names what remove deletes rather than
// claiming "everything this create made".
//
// A worktree's branch is the other thing a create makes that herdr's
// `worktree remove` leaves behind, by design. Clean deletes it (#173),
// because a branch left over is what refuses a retry with the same title --
// but only a branch this run made (ExecResult.CreatedBranch), only while it
// holds nothing its base does not (branchToDelete, judged before anything
// is removed, whose refusal is a *CleanRefusal), and only once the checkout
// is gone and nothing else is found to hold its commits (settleBranch). The
// CleanOutcome says which, so a caller can report a branch kept by a clean
// that otherwise finished.
//
// When Execute claimed a pane for the agent that differs from the space's
// own (a reuse correction, placement spec §5.1/§5.2), that claimed pane is
// closed FIRST, so nothing is left running an agent in a directory about
// to be deleted. Defensive rather than reachable from either caller today:
// a reuse claim only happens on a reused space, which CleanCheck refuses
// before Clean is ever called, and since placement spec §14 no plan Build
// emits puts the agent anywhere else. It stays because the ordering is
// the one Clean must keep the day either of those changes.
//
// What "the space" is depends on the plan, and this used to get it wrong.
// With UseWorktree off and a `here` placement, build.go's topologyOp
// returns the placement op as the ONLY op -- there is no separate space
// op, so the space is a tab or a pane inside the INVOKING workspace
// (placementOp always targets Input.Ctx). Created.WorkspaceID is then the
// user's own workspace, and closing it took every other tab, pane and
// agent in it: the popup offers that on a keypress whose label promises
// the opposite, and `create --on-failure clean` did it with no keypress at
// all. So the close is targeted at what the create actually made:
//
//	!UseWorktree + tab here    -> TabClose(Created.TabID)
//	!UseWorktree + split here  -> PaneClose(Created.PaneID)
//	!UseWorktree + new space   -> WorkspaceClose(Created.WorkspaceID)
//	UseWorktree  (any)         -> WorktreeRemove(Created.WorkspaceID),
//	                              then `git branch -D` of CreatedBranch
//
// CleanCheck still allows every non-worktree plan, because with this
// dispatch the clean really does remove only what the create made.
func Clean(ctx context.Context, r herdrc.Runner, in Input, result ExecResult) (CleanOutcome, error) {
	if result.Created == nil {
		return CleanOutcome{}, fmt.Errorf("plan: clean: nothing was created")
	}
	// Execute's reason, and the same machine: what is removed is where it
	// was made.
	if in.Machine.Remote() {
		r = r.On(in.Machine.ID)
	}
	created := *result.Created

	branch, err := branchToDelete(ctx, in, result)
	if err != nil {
		return CleanOutcome{}, err
	}

	if result.AgentAt != nil && result.AgentAt.PaneID != "" && result.AgentAt.PaneID != created.PaneID {
		if err := r.PaneClose(ctx, result.AgentAt.PaneID); err != nil {
			return CleanOutcome{}, fmt.Errorf("plan: clean: close agent pane: %w", err)
		}
	}

	if in.UseWorktree {
		if err := r.WorktreeRemove(ctx, created.WorkspaceID); err != nil {
			return CleanOutcome{}, fmt.Errorf("plan: clean: remove worktree: %w", err)
		}
		// After the removal, never before: git refuses to delete a branch
		// that is still checked out, and that refusal is worth keeping.
		return settleBranch(ctx, in, result, branch), nil
	}

	switch in.Placement {
	case PlacementTabHere, PlacementTabIn:
		if err := r.TabClose(ctx, created.TabID); err != nil {
			return CleanOutcome{}, fmt.Errorf("plan: clean: close tab: %w", err)
		}
		return CleanOutcome{}, nil
	case PlacementSplitHere:
		if err := r.PaneClose(ctx, created.PaneID); err != nil {
			return CleanOutcome{}, fmt.Errorf("plan: clean: close pane: %w", err)
		}
		return CleanOutcome{}, nil
	}

	// Unreachable once the dispatch above is right, and written anyway:
	// "never close the workspace the popup was opened from" is the
	// invariant this broke, and it should survive the next placement or the
	// next change to what topologyOp returns rather than being re-derived
	// from them. Refusing leaves litter; closing loses the user's work.
	//
	// Not on another machine: workspace ids are per server, so a remote w1
	// is not the caller's local w1 (machine spec §8.4).
	if !in.Machine.Remote() && created.WorkspaceID != "" && created.WorkspaceID == in.Ctx.WorkspaceID {
		return CleanOutcome{}, fmt.Errorf(
			"plan: clean: refusing to close %s -- it is the workspace this create was invoked from, "+
				"not one this create made", created.WorkspaceID)
	}
	if err := r.WorkspaceClose(ctx, created.WorkspaceID); err != nil {
		return CleanOutcome{}, fmt.Errorf("plan: clean: close workspace: %w", err)
	}
	return CleanOutcome{}, nil
}
