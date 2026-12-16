package herdrc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// CreatedTopology identifies the workspace/tab/pane a creation call (worktree
// create, workspace create, tab create, pane split) opened, plus -- for a
// worktree creation -- the checkout path on disk. CheckoutPath is "" for
// non-worktree creations.
type CreatedTopology struct {
	WorkspaceID  string
	TabID        string
	PaneID       string
	CheckoutPath string
	// Branch is the branch a worktree create checked out, from the reply's
	// own worktree.branch -- herdr's answer rather than the request's
	// (WorktreeInfo, herdr:src/api/schema/worktrees.rs at v0.9.0). The two
	// differ when herdr trims the name, or invents one for a request that
	// named none -- and when git checks out another branch than the one
	// asked for, which a base naming a remote-only branch by its bare name
	// makes it do (#198; plan's worktree step refuses that reply). In a
	// reftable repository herdr reads it with `git symbolic-ref --short
	// HEAD`, which may spell the branch asked for as heads/<b> (see plan's
	// wrongBranch). Empty for every other creation, and for a detached
	// checkout.
	Branch string
}

// WorkspaceInfo mirrors herdr's WorkspaceInfo response shape
// (https://github.com/herdrdev/herdr/blob/b1ff4582/src/api/schema/workspaces.rs#L59),
// as
// returned by `herdr workspace list`.
type WorkspaceInfo struct {
	WorkspaceID string           `json:"workspace_id"`
	Number      int              `json:"number"`
	Label       string           `json:"label"`
	Focused     bool             `json:"focused"`
	PaneCount   int              `json:"pane_count"`
	TabCount    int              `json:"tab_count"`
	ActiveTabID string           `json:"active_tab_id"`
	AgentStatus string           `json:"agent_status"`
	Worktree    *ContextWorktree `json:"worktree"`
}

// WorktreeCreateReq is the request shape for `herdr worktree create`
// (spec §9).
type WorktreeCreateReq struct {
	Cwd             string
	Branch          string
	Base            string
	Label           string
	Focus           bool
	TrustRepository bool
}

// WorkspaceCreateReq is the request shape for `herdr workspace create`
// (spec §9).
type WorkspaceCreateReq struct {
	Cwd   string
	Label string
	Focus bool
}

// TabCreateReq is the request shape for `herdr tab create` (spec §9).
type TabCreateReq struct {
	Workspace string
	Cwd       string
	Label     string
	Focus     bool
}

// PaneSplitReq is the request shape for `herdr pane split` (spec §9).
type PaneSplitReq struct {
	PaneID    string
	Direction string
	Cwd       string
	Focus     bool
}

// AgentStartReq is the request shape for `herdr agent start` (spec §9 Path A).
type AgentStartReq struct {
	Name      string
	Kind      string
	PaneID    string
	ExtraArgs []string
	// Timeout is how long herdr waits for the agent it typed to start,
	// `--timeout` in milliseconds; zero passes nothing and leaves herdr's
	// default, 30 s (herdr:src/cli/agent.rs at v0.9.0), which also bounds
	// it to more than 3 s and at most 300 s.
	Timeout time.Duration
}

// AgentPromptReq is the request shape for `herdr agent prompt --wait`
// (spec §9 step 3). WaitTimeout bounds the whole call -- the look-up, the
// typing and the watch for the agent's reaction -- and not the agent's turn,
// which the call no longer waits for (see promptLandedStatuses).
type AgentPromptReq struct {
	Target      string
	Text        string
	WaitTimeout time.Duration
}

// EnvVar is one environment assignment prefixed to a PaneRun command line:
// `NAME=value cmd …`, the shell's own way of setting a variable for one
// command.
//
// It is a separate parameter from argv rather than a leading argv element
// because the two are quoted DIFFERENTLY, and that difference is the whole
// reason this type exists. PaneRun shell-quotes every argv element (#72),
// which is correct for a word and wrong for an assignment: quoting the whole
// `NAME=value` gives the shell a command name.
//
// It is also not `env NAME=value cmd`. env(1) execs its target, which
// bypasses shell functions -- and the only reason to want an environment
// prefix here at all is a `claude` the user's login shell resolves to a
// function of their own (`[clauth] launch = "wrapper"`).
type EnvVar struct{ Name, Value string }

// Runner performs herdr operations needed to create and control agent
// sessions from the plugin. Every implementation drives the herdr CLI
// executable rather than the socket API directly.
type Runner interface {
	WorkspaceList(ctx context.Context) ([]WorkspaceInfo, error)
	WorktreeCreate(ctx context.Context, req WorktreeCreateReq) (CreatedTopology, error)
	WorkspaceCreate(ctx context.Context, req WorkspaceCreateReq) (CreatedTopology, error)
	TabCreate(ctx context.Context, req TabCreateReq) (CreatedTopology, error)
	// TabFocus runs `herdr tab focus <tab_id>`: how a popup whose submit
	// ends on a screen waiting for the person brings that person back to
	// it, since herdr draws a popup only over the tab it opened on (#375).
	TabFocus(ctx context.Context, tabID string) error
	PaneSplit(ctx context.Context, req PaneSplitReq) (CreatedTopology, error)
	AgentStart(ctx context.Context, req AgentStartReq) error
	AgentPrompt(ctx context.Context, req AgentPromptReq) error
	// AgentWait reports whether the agent reaches one of the statuses
	// within timeout; zero asks about now. Running out the budget is
	// (false, nil).
	AgentWait(ctx context.Context, target string, timeout time.Duration, until ...AgentStatus) (bool, error)
	AgentRead(ctx context.Context, target string) (string, error)
	// PaneRead reads a pane's screen without going through herdr's agent
	// layer, which is the only way to see a pane whose launch never
	// produced an agent for `agent read` to find (#350). plan's
	// withPaneTail uses it INSTEAD of AgentRead, not after it.
	PaneRead(ctx context.Context, paneID string) (string, error)
	// AwaitDetection polls until the agent in paneID is ready. timeout is
	// the ordinary detection budget; blockedTimeout, when > 0, is the
	// separate budget a blocked agent gets (#115) -- pass 0 to keep
	// blocked terminal.
	AwaitDetection(ctx context.Context, paneID string, timeout, blockedTimeout time.Duration) error
	// PaneRun types a command into a pane's shell. Pass a plain argv:
	// the implementation shell-quotes each element, because herdr's own
	// `pane run` joins and types rather than execs (#72). env, when
	// non-empty, is emitted ahead of argv as shell assignments -- see
	// EnvVar for why it cannot simply be more argv.
	PaneRun(ctx context.Context, paneID string, env []EnvVar, argv []string) error
	// PaneSendKeys presses keys in a pane, named as herdr spells them
	// (`ctrl+c`, `esc`). plan uses it for one thing: interrupting an
	// environment load that has held a new pane's shell past its budget,
	// before the agent is launched there (settleEnv).
	PaneSendKeys(ctx context.Context, paneID string, keys ...string) error
	// PaneProcessInfo reads which processes hold a pane's foreground --
	// `herdr pane process-info`. plan reads it to see an environment load
	// in progress (`direnv export`) before it starts an agent there.
	PaneProcessInfo(ctx context.Context, paneID string) (ProcessInfo, error)
	// PaneClose runs `herdr pane close <pane_id>`. Clean calls it for a
	// `split here` space without a worktree, and -- placement spec §5.4 --
	// for an agent pane that differs from the space's own, before removing
	// the space, so nothing is left running an agent in a directory about
	// to be deleted. That second call is defensive: the only such pane is a
	// reuse claim (§5.2), and CleanCheck refuses a reused space first.
	PaneClose(ctx context.Context, paneID string) error
	// TabClose runs `herdr tab close <tab_id>`. Clean needs it because
	// with the worktree off and a `tab here` or `tab in` placement, the
	// space Execute created IS a tab inside an existing workspace, so a tab
	// is what
	// there is to remove -- WorkspaceClose would take the user's own
	// workspace, and everything else in it, along with it.
	TabClose(ctx context.Context, tabID string) error
	WorktreeRemove(ctx context.Context, workspaceID string) error
	WorkspaceClose(ctx context.Context, workspaceID string) error
	// WorkspaceReportToken runs `herdr workspace report-metadata`: one
	// display-only token a source reports on a space, which herdr keeps
	// with the space and returns in `workspace get` under `tokens`. plan
	// uses it for one thing: marking a space it made for a reap session
	// as pane-reaper's to close (plan.ReapSpaceToken).
	WorkspaceReportToken(ctx context.Context, req WorkspaceTokenReq) error
	// On returns a Runner that sends every command to the saved herdr
	// machine id, or to this machine when id is "" (machine spec §8.1).
	// plan calls it itself, on every op, so no caller can hand a remote
	// session's plan a local runner.
	On(id string) Runner
	// MachineList reads this machine's saved herdr machines (`herdr
	// machine list --json`). It is local whatever the runner is scoped to.
	MachineList(ctx context.Context) ([]MachineInfo, error)
	// NotificationShow posts herdr's own toast on whichever server the
	// runner is scoped to.
	NotificationShow(ctx context.Context, title, body string) error
}

// defaultPollInterval is CLIRunner's polling cadence for AwaitDetection when
// PollInterval is left at its zero value.
const defaultPollInterval = 500 * time.Millisecond

// CLIRunner implements Runner by invoking the herdr CLI executable. It
// reads HERDR_SOCKET_PATH from its own process environment exactly like any
// other herdr CLI invocation -- CLIRunner never opens the socket itself.
type CLIRunner struct {
	// Bin is the herdr executable to invoke (e.g. "herdr", or an absolute
	// path).
	Bin string
	// PollInterval is how often AwaitDetection polls `herdr agent get`.
	// Zero means defaultPollInterval (500ms).
	PollInterval time.Duration
	// Machine is the saved herdr machine every command is sent to, by
	// profile id, or "" for this machine. Set it with On.
	Machine string
}

var _ Runner = (*CLIRunner)(nil)

// pollInterval returns r.PollInterval, defaulting to defaultPollInterval
// when it is zero.
func (r *CLIRunner) pollInterval() time.Duration {
	if r.PollInterval > 0 {
		return r.PollInterval
	}
	return defaultPollInterval
}

// paneRef is the pane/tab/workspace identity embedded in herdr's pane
// response objects (root_pane, pane): see the "pane_id"/"tab_id"/
// "workspace_id" fields consistently present across
// https://github.com/herdrdev/herdr/blob/b1ff4582/src/api/schema/panes.rs
// (PaneInfo) and confirmed
// in the live-captured fixtures under testdata/live/.
type paneRef struct {
	PaneID      string `json:"pane_id"`
	TabID       string `json:"tab_id"`
	WorkspaceID string `json:"workspace_id"`
}

// runJSON runs `herdr <args...>`, decodes its JSON envelope
// (`{"id":...,"result":{...}}`) on success, and returns the raw `result`
// payload for the caller to unmarshal further. A non-zero exit is reported
// as an error naming the herdr subcommand invoked and including its stderr
// output.
//
// Only use this for a subcommand that actually prints a JSON envelope on
// success -- herdr's own CLI has three distinct success-reporting shapes
// (herdr:src/cli.rs): `print_response(&send_request(...))`, which every
// method runJSON is used for goes through; `send_ok_request(...)`, which
// reports success by exit code ALONE and prints nothing at all on stdout
// (`pane run`'s contract -- see runOK); and `print_read_response(...)`,
// which prints a bare text payload with no envelope (`agent read`'s
// contract -- see runText).
//
// The v1 close-out live checkpoint found this the hard way: PaneRun used
// to route through runJSON and therefore failed every single real
// invocation with "parse response: unexpected end of JSON input", even
// though the underlying `pane run` had already succeeded -- and its unit
// test passed throughout, because that test's fake printed a JSON stdout
// fixture `pane run` never actually produces. Every other Runner-wrapped
// subcommand was then read directly in herdr's own source
// (`workspace_list`/`workspace_create`/`workspace_close`/`tab_create`/
// `worktree_create`/`worktree_remove`/`pane_split` in src/cli/runtime.rs,
// `agent_start`/`agent_get`/`agent_prompt` in src/cli/agent.rs) and every
// one of them prints an envelope: `pane run` is the only silent one. So
// check which shape a NEW subcommand uses before wiring it up, and give
// its fake the same shape the real CLI has -- a fake with the wrong
// stdout contract is exactly why a PaneRun that failed against every real
// invocation still passed its own unit test.
func (r *CLIRunner) runJSON(ctx context.Context, args ...string) (json.RawMessage, error) {
	return r.runJSONNamed(ctx, args, args)
}

// runJSONNamed is runJSON for a command whose error must not quote all of
// its argv: an error names it by errorArgs instead.
func (r *CLIRunner) runJSONNamed(ctx context.Context, args, errorArgs []string) (json.RawMessage, error) {
	args = r.argv(args...)
	verb := strings.Join(r.argv(errorArgs...), " ")

	cmd := exec.CommandContext(ctx, r.Bin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, cmdError(verb, err, stderr.String())
	}

	var envelope struct {
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &envelope); err != nil {
		return nil, fmt.Errorf("herdr %s: parse response: %w", verb, err)
	}
	return envelope.Result, nil
}

// runOK runs `herdr <args...>` for a subcommand whose success contract is
// exit code alone, with no JSON envelope (or any other output) printed on
// stdout -- herdr's own `send_ok_request` helper (herdr:src/cli.rs), which
// `pane run` (herdr:src/cli/pane.rs `pane_run`) is built on. Unlike
// runJSON, this never touches stdout at all (any bytes a future herdr
// version happens to print there are simply discarded, not required to be
// empty or valid JSON -- the contract this function relies on is exit code
// only). A non-zero exit is reported the same way runJSON reports one:
// naming the subcommand invoked and including its stderr output (a failed
// send_ok_request call writes its JSON error envelope to stderr, not
// stdout -- see send_ok_request's own body -- so that text still reaches
// the caller here exactly as it does for every runJSON-backed method).
func (r *CLIRunner) runOK(ctx context.Context, args ...string) error {
	return r.runOKWithWaitDelay(ctx, 0, args...)
}

// runOKWithWaitDelay is runOK with cmd.WaitDelay set to waitDelay (0: wait
// for stderr to close, as runOK always has). When herdr exited 0 and only
// the wait for its stderr ran out, the call succeeded: what still held the
// pipe was a child of herdr's, not the request.
func (r *CLIRunner) runOKWithWaitDelay(ctx context.Context, waitDelay time.Duration, args ...string) error {
	args = r.argv(args...)
	verb := strings.Join(args, " ")

	cmd := exec.CommandContext(ctx, r.Bin, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	cmd.WaitDelay = waitDelay
	err := cmd.Run()
	if err == nil || errors.Is(err, exec.ErrWaitDelay) {
		return nil
	}
	return cmdError(verb, err, stderr.String())
}

// runText runs `herdr <args...>` for a subcommand that prints its own
// plain-text payload directly to stdout on success -- no JSON envelope --
// herdr's own `print_read_response` helper (herdr:src/cli.rs), which
// `agent read`/`pane read` (with `--format text`) are built on. Returns
// stdout verbatim (including empty). A non-zero exit is reported the same
// way runJSON/runOK report one: naming the subcommand invoked and
// including its stderr output (print_read_response writes its JSON error
// envelope to stderr on failure, not stdout, exactly like send_ok_request).
func (r *CLIRunner) runText(ctx context.Context, args ...string) (string, error) {
	args = r.argv(args...)
	verb := strings.Join(args, " ")

	cmd := exec.CommandContext(ctx, r.Bin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", cmdError(verb, err, stderr.String())
	}
	return stdout.String(), nil
}

// cmdError formats a failed `herdr <verb>` uniformly for all three run
// helpers: the subcommand invoked, the process error, and herdr's own
// stderr -- but only when there IS stderr.
//
// The conditional is the point. All three helpers used to append `: %s`
// unconditionally, so a subcommand that failed silently (a bare non-zero
// exit, which is exactly what an unreachable server can produce) produced
// a message ending in a dangling colon-space:
//
//	herdr unreachable: herdr workspace list: exit status 1:
//
// That trailing separator reads as truncation -- as though the actual
// reason were there and got lost -- which is the opposite of what it
// means. There is no reason; herdr said nothing.
func cmdError(verb string, err error, stderr string) error {
	return &cliError{verb: verb, stderr: stderr, code: herdrEnvelopeCode(stderr), err: err}
}

// cliError is a failed herdr CLI invocation.
//
// Its message is `herdr <verb>: <exit status>: <stderr>`, which is what
// `create` prints and what a failed step shows. The verb is the argv, for
// every command but one: AgentPrompt's stops at the target and leaves the
// prompt out (#395).
//
// Nothing may classify the error by its message (#144): the argv holds the
// caller's own text -- the title, the branch -- so a title that merely
// mentions agent_pane_busy would read as a busy pane. A prompt that did
// used to get sent again, when the message still quoted it.
//
// What it adds is code, herdr's own `error.code`, parsed HERE where the
// stderr envelope is still a discrete value. That is the whole difference
// between reading herdr's verdict and grepping a string that can also
// contain the caller's own text and the flags this package chose -- see
// ErrPromptWaitTimeout (#108) and Is below.
type cliError struct {
	verb   string
	stderr string
	code   string
	err    error
}

func (e *cliError) Error() string {
	if s := strings.TrimSpace(plainStderr(e.stderr)); s != "" {
		return fmt.Sprintf("herdr %s: %v: %s", e.verb, e.err, s)
	}
	return fmt.Sprintf("herdr %s: %v", e.verb, e.err)
}

// Unwrap keeps the underlying exec error reachable, so an errors.Is
// against something like exec.ErrNotFound still works through this type
// exactly as it did through cmdError's old %w chain.
func (e *cliError) Unwrap() error { return e.err }

// Is matches the sentinel for the code herdr put in its envelope, and only
// that, so callers classify with errors.Is through any %w wrapping and
// never by the text. An error that did not come from here carries no code,
// however it reads.
func (e *cliError) Is(target error) bool {
	sentinel, ok := codeSentinels[e.code]
	return ok && target == sentinel
}

// codeSentinels is the herdr codes a caller branches on, each to its
// sentinel. The prompt codes are not here: AgentPrompt wraps them itself,
// because only on that call do they mean what their sentinels say.
var codeSentinels = map[string]error{
	"agent_pane_busy":  ErrPaneBusy,
	"agent_name_taken": ErrAgentNameTaken,
	"agent_not_ready":  ErrAgentNotReady,
}

// herdrEnvelopeCode returns the `error.code` from a herdr JSON error
// envelope, or "" when stderr is not one.
//
// A failed herdr request prints
// `{"error":{"code":...,"message":...},"id":...}` to STDERR
// (herdr:src/cli.rs's send_request / send_ok_request), which is how the
// code reaches this package at all. Reading stderr and only stderr is the
// point: the error's own message additionally contains the verb, and the
// verb can contain text the caller wrote, such as a title.
func herdrEnvelopeCode(stderr string) string {
	s := strings.TrimSpace(stderr)
	if !strings.HasPrefix(s, "{") {
		return ""
	}
	var envelope struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(s), &envelope); err != nil {
		return ""
	}
	return envelope.Error.Code
}

// herdrErrorCode returns the herdr error code err carries, or "" if it
// carries none -- either because it is not a CLI failure at all, or
// because herdr wrote something other than an envelope to stderr.
func herdrErrorCode(err error) string {
	var e *cliError
	if errors.As(err, &e) {
		return e.code
	}
	return ""
}

// ErrPaneBusy is herdr's `agent_pane_busy`: `agent start` found its target
// pane not yet an available shell -- in practice the shell still starting
// right after the topology was created
// (https://github.com/herdrdev/herdr/blob/v0.9.0/src/app/agents.rs#L259-L262).
// A race, so the one failure internal/plan waits out and tries again.
var ErrPaneBusy = errors.New("herdr: the target pane is not an available shell yet")

// ErrAgentNameTaken is herdr's `agent_name_taken`: `agent start` was asked
// for a name a live agent already has
// (https://github.com/herdrdev/herdr/blob/v0.9.0/src/app/agents.rs#L271-L272).
// Not a race -- the name stays taken -- so the answer is another name.
var ErrAgentNameTaken = errors.New("herdr: the agent name is already in use")

// ErrAgentNotReady is herdr's `agent_not_ready`. From `agent start` it means
// the readiness poll found the agent it launched blocked
// (https://github.com/herdrdev/herdr/blob/v0.9.0/src/cli/agent.rs#L607-L612),
// and `agent start`'s contract ("detected and ready for input") has no
// opt-out, so a healthy agent sitting on a dialog fails the call.
//
// The same code means something else from `agent prompt` -- "not an active
// named agent" (src/app/api/agents.rs at v0.9.0) -- and that call's
// blocked answer is `agent_blocked` instead. So what this sentinel means
// depends on the call that failed, which is why internal/plan only asks it
// of an agent start.
var ErrAgentNotReady = errors.New("herdr: the agent is not ready for input")

// promptWaitTimeoutCode is herdr's `error.code` for `agent prompt --wait`
// giving up. Unlike the other codes named in this package it is a word
// generic enough to appear in ordinary prose, which is precisely why it is
// only ever compared against a PARSED envelope field and never matched
// against an error's text.
const promptWaitTimeoutCode = "timeout"

// ErrPromptWaitTimeout reports that `herdr agent prompt --wait` ran out of
// its budget before it saw the status it was waiting for. It does NOT
// report that the prompt failed to arrive, and conflating the two is the
// #108 defect.
//
// #108's own timeout was not what it was diagnosed as at the time. It was
// put down to an agent slow to PAINT a status transition, on herdr's note
// for #3506/#3685 that the wait requires "observed working or blocked
// activity". That is a necessary condition, not the whole wait: with no
// `--until`, herdr goes on to wait for idle, done or blocked, which is the
// end of the agent's turn (https://github.com/herdrdev/herdr/blob/v0.9.0/src/api/wait.rs#L291-L321
// and #L523-L535). #108's agent was several tool calls into a long turn
// when 120 s ran out. AgentPrompt now passes promptLandedStatuses as the
// `--until`, so the wait ends at the agent's first reaction.
//
// That leaves this code reachable only when less than five seconds of the
// budget remain, because with more herdr gives up after five seconds on its
// own and says so as a stall (ErrPromptStalled). Within those five seconds
// it can come from the watch after the send, or from the look-up before it
// (https://github.com/herdrdev/herdr/blob/v0.9.0/src/api/wait.rs#L579-L604),
// and herdr's message is the same for both. So it still says only that
// nothing confirmed delivery, and the prompt is treated as unconfirmed.
//
// A typed sentinel for the same reason ErrAgentBlocked is one: callers
// must be able to tell this apart from every other prompt failure without
// grepping prose. The code is also an ordinary word, which any message may
// use.
var ErrPromptWaitTimeout = errors.New("timed out waiting for the agent's status to change, so delivery is unconfirmed")

// promptStalledCode is herdr's `error.code` for `agent prompt` observing no
// lifecycle change at all within its five-second window
// (herdr:src/app/api/agents.rs). Unlike promptWaitTimeoutCode beside it this
// one is specific enough to be unmistakable, but it is read from the parsed
// envelope all the same: an error is never classified by its text (#144).
const promptStalledCode = "agent_prompt_stalled"

// ErrPromptStalled reports that herdr sent the prompt and then saw the agent
// do NOTHING -- no working state, no blocked state -- within its five-second
// window.
//
// It is the opposite conclusion from ErrPromptWaitTimeout above, and keeping
// the two apart is the whole reason it exists. That one means a budget ran out
// with nothing seen either way, so delivery is UNKNOWN and must not be
// re-attempted. This one means herdr watched for its full five seconds and
// observed no reaction at all, which is the positive evidence that nothing was
// processed.
//
// Live on herdr 0.9.0 (docs/manual-smoke.md, 2026-09-09) it has one dominant
// cause: for a second or so after Claude Code's trust dialog is answered,
// `agent get` reports the agent idle and interactive_ready while its TUI is
// not yet accepting input. herdr types, nothing happens, and the pane is left
// with an empty buffer and no turn -- so a caller that waits a moment and
// sends again delivers the prompt exactly once rather than not at all.
//
// Not always an empty buffer, though (#371). On 2026-11-16 a stall left the
// TEXT in Claude Code's input box with the Enter after it unacted on, and a
// second send typed another copy behind it: one turn, the prompt twice.
// internal/plan's retry therefore reads the box before it sends again, and
// presses Enter on a prompt it finds there.
//
// "processed", not "delivered", and the one word is the whole point (#132).
// herdr writes the prompt text and Enter BEFORE it starts watching for an
// effect (herdr v0.9.0, src/api/wait.rs: prompt_agent dispatches the send,
// then enters the AGENT_PROMPT_EFFECT_TIMEOUT_MS wait that raises this
// code), so a stall says nothing about whether the text landed. This string
// is not internal -- it is wrapped into what `create` prints as its `error`
// field and twice on stderr, in the same report whose prompt_status says
// delivery is unconfirmed -- so a "nothing was delivered" here contradicted
// the rest of the object out loud.
var ErrPromptStalled = errors.New("the agent was not accepting input yet, so nothing was processed")

// promptAgentGoneCode is herdr's `error.code` for `agent prompt --wait`
// finding the agent gone once the prompt had been sent.
const promptAgentGoneCode = "agent_not_running"

// ErrPromptAgentGone reports that herdr sent the prompt and then found the
// agent no longer running in the pane.
//
// A post-send fact, which is what makes it worth a sentinel (#154). herdr
// v0.9.0 raises this code only after the prompt's dispatch has succeeded --
// the text and Enter are in the pane by then -- from the identity check
// straight after the dispatch, from an agent released or a pane closed,
// exited or moved while it waits, and from a probe answering
// `agent_not_found`, which it rewrites to this code (src/api/wait.rs:
// agent_wait_not_running, agent_wait_probe_error). The lookup it makes
// BEFORE sending fails as `agent_not_found` instead, and the app's prompt
// handler never raises it, so this code cannot mean "nothing was typed".
//
// Its likeliest cause is #116's killed agent -- the prompt's Enter
// answering a dialog's "No, exit" -- noticed by herdr's wait before
// herdr-draft's own read of the pane. A pane closed or an agent released in
// the moment between the send and its first reaction is the other. An agent
// that exits mid-turn no longer is: the wait ends at the first reaction
// (promptLandedStatuses), so it is over before the turn is.
var ErrPromptAgentGone = errors.New("the agent stopped running after the prompt was sent")

// promptSendFailedCode is herdr's `error.code` for `agent prompt` failing to
// hand the text to the pane's terminal.
const promptSendFailedCode = "agent_prompt_failed"

// ErrPromptSendFailed reports that herdr failed the send itself, at a point
// it does not say (#228).
//
// Unlike the three sentinels above it, this one proves nothing in either
// direction, and that is why it is one. Every path at herdr v0.9.0 (on
// Unix, the only platform this plugin runs on):
//
//   - BEFORE anything is queued
//     (https://github.com/herdrdev/herdr/blob/v0.9.0/src/app/api/agents.rs#L175-L199):
//     the pane's input is closed or a live handoff is under way ("pty actor
//     closed"), or its command queue is full ("pty input queue is full")
//     (https://github.com/herdrdev/herdr/blob/v0.9.0/src/pty/actor/unix.rs#L143-L177);
//     for a Copilot agent only, the focus event herdr sends first could not
//     be encoded or queued. Nothing typed.
//   - Queued, for any error the submission's completion reports
//     (https://github.com/herdrdev/herdr/blob/v0.9.0/src/app/api/agents.rs#L84-L92):
//     the actor quiescing for a handoff before it starts ("pty actor is not
//     accepting input",
//     https://github.com/herdrdev/herdr/blob/v0.9.0/src/pty/actor/unix.rs#L663-L668),
//     nothing typed; a PTY write failing, which can be a terminal response
//     queued ahead of the text, a chunk in the middle of it, or the Enter
//     after it (https://github.com/herdrdev/herdr/blob/v0.9.0/src/pty/actor/unix.rs#L931-L964);
//     and the pane's input closing with the submission active in any phase,
//     or still waiting behind another one ("PTY actor closed during input
//     submission",
//     https://github.com/herdrdev/herdr/blob/v0.9.0/src/pty/actor/unix.rs#L921-L929).
//     The completion channel dropping without an answer reads "pty actor
//     closed" again, and that one can follow typing: the actor's thread
//     runs unguarded and herdr does not abort on panic, so a panic
//     mid-text unwinds it and drops the reply.
//
// With --wait, prompt_agent hands the dispatch's answer back verbatim
// (herdr:src/api/wait.rs at v0.9.0), so all of them reach the CLI as one
// code. Nor does the message separate them, which is the other place one
// might look: the three that cover every path that may have typed -- a
// write error, "PTY actor closed during input submission" and "pty actor
// closed" -- each cover a path that typed nothing as well. So "nothing was
// typed" is a claim no evidence available here supports, and it is the
// claim that invites a resend and permits the clean.
//
// What those paths share is that every one that may have typed ends with
// herdr's PTY actor for the pane gone (a failed write breaks out of its
// loop, and the close is on the way out), so on v0.9.0 a resend cannot land
// in that pane. That makes the injury "unsent" does a permitted clean
// destroying the pane's record rather than a double paste -- and it is a
// fact about herdr's internals, not a contract, which is why the posture
// does not rest on it.
var ErrPromptSendFailed = errors.New("the send failed before or during typing")

// focusFlag returns "--focus" or "--no-focus": herdr's CLI models placement
// focus as two explicit mutually exclusive flags rather than a single
// toggle, so every creation call must pass exactly one.
func focusFlag(focus bool) string {
	if focus {
		return "--focus"
	}
	return "--no-focus"
}

// errRefused marks a refusal to execute -- an argv this file declines to
// hand to the herdr binary at all -- so it can be told apart from an
// execution that failed, which is what every other error here reports.
// Unexported because no caller branches on it yet: in-package tests assert
// it with errors.Is, and plan.Execute's own `%w` wrapping keeps it
// reachable if one ever does.
var errRefused = errors.New("refusing to run herdr")

// appendFlag appends a `--flag value` pair to args, refusing a value that
// begins with "-".
//
// The hazard is not herdr's own parsing. Its hand-rolled parsers take the
// next argv element as a flag's value whatever that value starts with
// (herdr:src/cli/worktree.rs at v0.9.0, `let Some(value) = args.get(index +
// 1)`). The hazard is the git command herdr builds from two of them,
// `git worktree add -b <branch> <path> <base>`
// (https://github.com/herdrdev/herdr/blob/v0.9.0/src/worktree.rs#L238-L256),
// which a "-"-leading value reaches by one of two routes, measured on git
// 2.53.0. --base lands as a positional with no `--` before it, so `git
// worktree add` itself reads it as an option. --branch is safe from that
// parser as -b's argument, but is handed on to a `git branch` child that
// reads it as an option -- a route no `--` would close. Those two flags are
// why the refusal is kept; for every other flag it is the same pathological
// shape refused at the same funnel, which is why the error text names no
// particular parser.
//
// Every `--flag`/value pair CLIRunner builds goes through this one helper
// rather than through a guard at each call site, so a subcommand wired up
// later cannot reopen the hole by forgetting to check: plain
// `args = append(args, "--base", v)` is the shape it replaces throughout
// this file. (Flag values written as string literals -- AgentRead's
// `--source detection --format text` -- are the sole exception: a constant
// cannot begin with "-".)
//
// Refused rather than escaped, because nothing spelled on this side
// reaches the parser that matters: the value is re-emitted by herdr into a
// git command line this process never sees. Neither disarming spelling is
// available to try anyway. `--flag=value` is not accepted: `herdr tab list
// --workspace=wG` answers `unknown option: --workspace=wG`. Nor is a `--`
// end-of-flags terminator: herdr's parsers have no arm for it and reject it
// the same way (herdr:src/cli/worktree.rs at v0.9.0, the `other =>` arms).
// Refusal is what is left, and it
// is defensible on its own terms: a ref, path or label
// beginning with "-" is pathological. gitx.ValidateBranchPrefix rejects
// the same shape one layer up, for the same reason -- this closes it for
// every flag rather than for that one configured value.
//
// The refusal reads "refusing to run herdr: ..." where an execution that
// failed reads "herdr <argv>: <exit status>: <stderr>", and it happens
// while the argv is still being assembled -- before runJSON, runOK or
// runText is reached, so nothing is executed.
//
// An empty value keeps this file's established meaning of "omit the flag
// entirely" and is not an error: every optional field on the *Req structs
// signals "unset" that way.
//
// Only flag *values* are covered. Positional arguments carry the same
// parsing hazard but cannot take the same answer: PaneRun's argv is a
// command line whose own flags are the point, and AgentPrompt's text is
// free prose that may legitimately open with "-". PaneRun's would need a
// herdr-side `--` its subcommand honors, not a refusal here. AgentPrompt's
// needs nothing: `agent prompt` takes its second positional as the text
// before it parses a single flag, so a "-"-leading prompt is read as text
// already (https://github.com/herdrdev/herdr/blob/v0.9.0/src/cli/agent.rs#L771-L781).
// (`agent start`'s name positional is already safe by construction:
// plan.AgentName always returns a [a-z]-initial slug.)
func appendFlag(args []string, flag, value string) ([]string, error) {
	if value == "" {
		return args, nil
	}
	if strings.HasPrefix(value, "-") {
		// Returns nil, not args: a caller that ignored the error would
		// then run herdr with no arguments at all rather than silently
		// with the flag dropped.
		return nil, fmt.Errorf(`%w: %s value %q begins with "-", which would be read as an option`, errRefused, flag, value)
	}
	return append(args, flag, value), nil
}

// WorkspaceList runs `herdr workspace list`.
func (r *CLIRunner) WorkspaceList(ctx context.Context) ([]WorkspaceInfo, error) {
	raw, err := r.runJSON(ctx, "workspace", "list")
	if err != nil {
		return nil, err
	}

	var result struct {
		Workspaces []WorkspaceInfo `json:"workspaces"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, fmt.Errorf("herdr workspace list: parse response: %w", err)
	}
	return result.Workspaces, nil
}

// ErrNothingCreated marks a failure of one of the four calls that make a
// session's space -- WorktreeCreate, WorkspaceCreate, TabCreate, PaneSplit
// -- that is evidence nothing was made: herdr refused the request before
// changing anything, or this package refused to run herdr at all
// (errRefused). It is what lets `create` exit 4 rather than 1 (#192).
//
// Its absence is not evidence of the opposite. A failure with no herdr
// error code -- herdr killed mid-call, a success reply this package could
// not parse -- says nothing either way, and neither does a worktree code
// outside refusedBeforeGit: herdr 0.9.0 answers worktree_open_failed after
// `git worktree add` has made the checkout and its branch, and git itself
// creates a new branch before refusing a checkout path that already exists,
// which reaches here as worktree_create_failed.
//
// The error's text is left exactly as it was: the mark is a fact for
// errors.Is, not a word for the reader.
var ErrNothingCreated = errors.New("herdr refused before creating anything")

// nothingCreatedError attaches ErrNothingCreated to a create call's error.
type nothingCreatedError struct{ err error }

func (e *nothingCreatedError) Error() string        { return e.err.Error() }
func (e *nothingCreatedError) Unwrap() error        { return e.err }
func (e *nothingCreatedError) Is(target error) bool { return target == ErrNothingCreated }

// refusedBeforeGit is herdr's codes for a `worktree create` it refused
// before running `git worktree add`: the request and source checks in
// start_api_worktree_create and resolve_worktree_source
// (herdr:src/app/api/worktrees/deferred.rs and src/app/api/worktrees.rs at
// v0.9.0), and the two the CLI answers without sending the request at all
// (src/cli/server_not_running.rs, src/cli/protocol_guard.rs). An allow-list
// on purpose: a code herdr adds later is unknown, and unknown stays exit 1.
func refusedBeforeGit(code string) bool {
	switch code {
	case "invalid_request", "workspace_not_found", "not_git_worktree",
		"linked_worktree_source", "worktree_operation_in_progress",
		"server_not_running", "protocol_mismatch":
		return true
	}
	return false
}

// refusedWhole is the rule for the three calls that build their pane before
// touching herdr's state, so fail whole (herdr:src/app/creation.rs,
// src/app/api/tabs.rs and src/app/api/panes.rs at v0.9.0): any error code
// herdr answers with means nothing was added.
func refusedWhole(code string) bool { return code != "" }

// markNothingCreated returns err marked ErrNothingCreated when refused says
// herdr's code for it changed nothing, or when herdr was never run.
func markNothingCreated(err error, refused func(code string) bool) error {
	if err != nil && (errors.Is(err, errRefused) || refused(herdrErrorCode(err))) {
		return &nothingCreatedError{err}
	}
	return err
}

// WorktreeCreate runs `herdr worktree create`.
func (r *CLIRunner) WorktreeCreate(ctx context.Context, req WorktreeCreateReq) (_ CreatedTopology, err error) {
	defer func() { err = markNothingCreated(err, refusedBeforeGit) }()
	args := []string{"worktree", "create"}
	if args, err = appendFlag(args, "--cwd", req.Cwd); err != nil {
		return CreatedTopology{}, err
	}
	if args, err = appendFlag(args, "--branch", req.Branch); err != nil {
		return CreatedTopology{}, err
	}
	if args, err = appendFlag(args, "--base", req.Base); err != nil {
		return CreatedTopology{}, err
	}
	if args, err = appendFlag(args, "--label", req.Label); err != nil {
		return CreatedTopology{}, err
	}
	args = append(args, focusFlag(req.Focus))
	if req.TrustRepository {
		args = append(args, "--trust-repository")
	}

	raw, err := r.runJSON(ctx, args...)
	if err != nil {
		return CreatedTopology{}, err
	}

	var result struct {
		RootPane  paneRef `json:"root_pane"`
		Workspace struct {
			WorkspaceID string           `json:"workspace_id"`
			Worktree    *ContextWorktree `json:"worktree"`
		} `json:"workspace"`
		Worktree struct {
			Branch string `json:"branch"`
		} `json:"worktree"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return CreatedTopology{}, fmt.Errorf("herdr worktree create: parse response: %w", err)
	}

	topo := CreatedTopology{
		WorkspaceID: result.RootPane.WorkspaceID,
		TabID:       result.RootPane.TabID,
		PaneID:      result.RootPane.PaneID,
		Branch:      result.Worktree.Branch,
	}
	if result.Workspace.Worktree != nil {
		topo.CheckoutPath = result.Workspace.Worktree.CheckoutPath
	}
	return topo, nil
}

// WorkspaceCreate runs `herdr workspace create`.
func (r *CLIRunner) WorkspaceCreate(ctx context.Context, req WorkspaceCreateReq) (_ CreatedTopology, err error) {
	defer func() { err = markNothingCreated(err, refusedWhole) }()
	args := []string{"workspace", "create"}
	if args, err = appendFlag(args, "--cwd", req.Cwd); err != nil {
		return CreatedTopology{}, err
	}
	if args, err = appendFlag(args, "--label", req.Label); err != nil {
		return CreatedTopology{}, err
	}
	args = append(args, focusFlag(req.Focus))

	raw, err := r.runJSON(ctx, args...)
	if err != nil {
		return CreatedTopology{}, err
	}

	var result struct {
		RootPane paneRef `json:"root_pane"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return CreatedTopology{}, fmt.Errorf("herdr workspace create: parse response: %w", err)
	}
	return CreatedTopology{
		WorkspaceID: result.RootPane.WorkspaceID,
		TabID:       result.RootPane.TabID,
		PaneID:      result.RootPane.PaneID,
	}, nil
}

// TabCreate runs `herdr tab create`.
func (r *CLIRunner) TabCreate(ctx context.Context, req TabCreateReq) (_ CreatedTopology, err error) {
	defer func() { err = markNothingCreated(err, refusedWhole) }()
	args := []string{"tab", "create"}
	if args, err = appendFlag(args, "--workspace", req.Workspace); err != nil {
		return CreatedTopology{}, err
	}
	if args, err = appendFlag(args, "--cwd", req.Cwd); err != nil {
		return CreatedTopology{}, err
	}
	if args, err = appendFlag(args, "--label", req.Label); err != nil {
		return CreatedTopology{}, err
	}
	args = append(args, focusFlag(req.Focus))

	raw, err := r.runJSON(ctx, args...)
	if err != nil {
		return CreatedTopology{}, err
	}

	// Unlike worktree/workspace create, tab create's response has no
	// top-level "workspace" object -- only root_pane and tab (see
	// testdata/live/tab_create.json) -- so workspace id comes from root_pane.
	var result struct {
		RootPane paneRef `json:"root_pane"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return CreatedTopology{}, fmt.Errorf("herdr tab create: parse response: %w", err)
	}
	return CreatedTopology{
		WorkspaceID: result.RootPane.WorkspaceID,
		TabID:       result.RootPane.TabID,
		PaneID:      result.RootPane.PaneID,
	}, nil
}

// TabFocus runs `herdr tab focus <tab_id>`, which prints its result through
// print_method_response, the JSON-envelope helper, like `tab close`
// (https://github.com/herdrdev/herdr/blob/v0.9.0/src/cli/runtime.rs#L61-L63),
// so it goes through runJSON.
//
// It moves the view of every client attached to the session, not only the
// one a person last used (focus_all_shell_clients_on_default_target,
// src/server/headless/client_views.rs at v0.9.0): that is what `--focus` on a
// create does as well,
// and it is why a caller should use it only to bring someone back to
// something that is waiting for them.
//
// An empty id is refused rather than passed on: a caller holding no tab id
// does not know where the view should go, and herdr is never asked to guess.
func (r *CLIRunner) TabFocus(ctx context.Context, tabID string) error {
	if tabID == "" {
		return fmt.Errorf("%w tab focus: no tab id to focus", errRefused)
	}
	_, err := r.runJSON(ctx, "tab", "focus", tabID)
	return err
}

// PaneSplit runs `herdr pane split`.
func (r *CLIRunner) PaneSplit(ctx context.Context, req PaneSplitReq) (_ CreatedTopology, err error) {
	defer func() { err = markNothingCreated(err, refusedWhole) }()
	args := []string{"pane", "split"}
	if args, err = appendFlag(args, "--pane", req.PaneID); err != nil {
		return CreatedTopology{}, err
	}
	if args, err = appendFlag(args, "--direction", req.Direction); err != nil {
		return CreatedTopology{}, err
	}
	if args, err = appendFlag(args, "--cwd", req.Cwd); err != nil {
		return CreatedTopology{}, err
	}
	args = append(args, focusFlag(req.Focus))

	raw, err := r.runJSON(ctx, args...)
	if err != nil {
		return CreatedTopology{}, err
	}

	// pane split's response is a bare "pane" object, not wrapped in
	// root_pane/tab/workspace (see testdata/live/pane_split.json).
	var result struct {
		Pane paneRef `json:"pane"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return CreatedTopology{}, fmt.Errorf("herdr pane split: parse response: %w", err)
	}
	return CreatedTopology{
		WorkspaceID: result.Pane.WorkspaceID,
		TabID:       result.Pane.TabID,
		PaneID:      result.Pane.PaneID,
	}, nil
}

// AgentStart runs `herdr agent start` (spec §9 Path A).
func (r *CLIRunner) AgentStart(ctx context.Context, req AgentStartReq) error {
	// --kind and --pane used to be emitted unconditionally; routing them
	// through appendFlag gives them the same "an empty value omits the
	// flag" rule every other flag here follows. Neither is ever empty in
	// practice (plan.Build always sets a kind, plan.Execute always threads
	// a pane id in), and omitting either is safe in a way omitting
	// `worktree remove --workspace` is not: herdr requires both (`herdr
	// agent start <NAME> --kind <KIND> --pane <ID>`), so a missing one is
	// a parse error rather than a fallback to some default target.
	args, err := appendFlag([]string{"agent", "start", req.Name}, "--kind", req.Kind)
	if err != nil {
		return err
	}
	if args, err = appendFlag(args, "--pane", req.PaneID); err != nil {
		return err
	}
	if req.Timeout > 0 {
		args = append(args, "--timeout", strconv.FormatInt(req.Timeout.Milliseconds(), 10))
	}
	if len(req.ExtraArgs) > 0 {
		// ExtraArgs is a pass-through command line whose own flags are the
		// whole point ("--resume"), which is why it goes after herdr's
		// end-of-flags "--" and not through appendFlag.
		args = append(args, "--")
		args = append(args, req.ExtraArgs...)
	}
	if _, err = r.runJSON(ctx, args...); err != nil {
		if herdrErrorCode(err) == agentStartTimeoutCode {
			return fmt.Errorf("%w: %w", ErrAgentStartTimeout, err)
		}
		return err
	}
	return nil
}

// agentStartTimeoutCode is herdr's `error.code` when `agent start`'s
// readiness poll runs out its deadline: `agent_wait_timeout()`, "timed out
// waiting for agent startup" (herdr:src/cli/agent.rs at v0.9.0).
//
// The same generic word promptWaitTimeoutCode names, and scoped the same
// way and for the same reason: it is matched against a PARSED envelope
// field at the one call site that can mean it, never put in
// codeSentinels, because "timeout" from `agent start` and "timeout" from
// `agent prompt --wait` are opposite conclusions -- nothing started
// versus a delivery that cannot be confirmed -- and a shared sentinel
// would let either be mistaken for the other.
const agentStartTimeoutCode = "timeout"

// ErrAgentStartTimeout reports that herdr polled for the agent and never
// saw it. It means the launch produced nothing, which is a different
// failure from every other way `agent start` can fail: the name being
// taken, the pane being busy, or herdr refusing a blocked screen all say
// something about a launch that HAPPENED.
//
// That distinction is what plan's OpAgentStart branches on. herdr's own
// message says only that it waited, so this is the one start failure
// whose reason is on the pane rather than in the error -- typically the
// pane's shell refusing the launch line it was typed (#350). Classifying
// it by exclusion instead would attach a pane quote to an
// agent_name_taken, whose diagnosis is already in hand.
var ErrAgentStartTimeout = errors.New("herdr waited for the agent to start and never saw it")

// AgentStatus is one of herdr's agent statuses, spelled as `--until` takes
// it (parse_agent_status,
// https://github.com/herdrdev/herdr/blob/v0.9.0/src/cli.rs#L899-L910). Only
// the ones a caller here waits for are named.
type AgentStatus string

const (
	// AgentWorking is an agent on a turn.
	AgentWorking AgentStatus = "working"
	// AgentBlocked is an agent waiting on a dialog: a permission prompt, or
	// Claude Code's trust prompt.
	AgentBlocked AgentStatus = "blocked"
)

// PromptLandedStatuses are the agent statuses AgentPrompt passes to
// `--until`: the first reaction that proves a prompt landed, which is all
// the caller is waiting to learn. A function rather than a package var so
// no caller can change the list for every other one.
//
// Without them `--wait` is two waits, not one. herdr first waits up to five
// seconds for the agent to go working or blocked, reporting
// `agent_prompt_stalled` if it does not, and then keeps waiting until the
// status is in `until` -- which, left empty, is idle, done or blocked: the
// end of the agent's turn (prompt_agent and agent_wait_statuses,
// https://github.com/herdrdev/herdr/blob/v0.9.0/src/api/wait.rs#L177-L322
// and #L523-L535). The popup's progress stream holds open for the whole
// call, so it stayed on the pane it was opened from until the new agent
// paused, measured at 4.8 s and 47.6 s on two ordinary submits, and a turn
// longer than prompt_wait_ms ended on a "delivery unconfirmed" failure screen
// over an agent that was working fine. `create` blocked for the same time.
//
// With `until` set to the same two statuses the first wait looks for, the
// second wait matches at once (wait.rs#L291). Nothing else about the first
// wait changes, so a stall, an agent gone and a failed send arrive exactly as
// before, and so does a dialog: herdr reports Claude Code's trust prompt as
// blocked, which was already in the default `until`, and confirmPromptLanded
// still reads the pane afterwards.
//
// `agent prompt` takes the flag once per status
// (https://github.com/herdrdev/herdr/blob/v0.9.0/src/cli/agent.rs#L792-L806).
// internal/plan waits for the same two after pressing Enter on a prompt a
// stall left in the agent's input box (#371).
func PromptLandedStatuses() []AgentStatus {
	return []AgentStatus{AgentWorking, AgentBlocked}
}

// appendUntil appends one `--until` per status, through appendFlag.
func appendUntil(args []string, statuses []AgentStatus) ([]string, error) {
	var err error
	for _, status := range statuses {
		if args, err = appendFlag(args, "--until", string(status)); err != nil {
			return nil, err
		}
	}
	return args, nil
}

// AgentPrompt runs `herdr agent prompt --wait --until working --until
// blocked` (spec §9 step 3): it returns once the agent has reacted to the
// prompt, not once the agent's turn is over (PromptLandedStatuses).
//
// Its error names the command as far as the target. The prompt after it can
// run to pages, which pushed herdr's own words out of sight, and on the
// popup's failure screen it read as instructions from herdr-draft (#395).
// The text is not lost with it: plan.ExecResult.PromptText hands it back.
func (r *CLIRunner) AgentPrompt(ctx context.Context, req AgentPromptReq) error {
	errorArgs := []string{"agent", "prompt", req.Target}
	args, err := appendUntil([]string{"agent", "prompt", req.Target, req.Text, "--wait"}, PromptLandedStatuses())
	if err != nil {
		return err
	}
	if req.WaitTimeout > 0 {
		// The > 0 guard already rules out a "-"-leading duration; the flag
		// still goes through appendFlag so the funnel has no exceptions to
		// reason about.
		if args, err = appendFlag(args, "--timeout", strconv.FormatInt(req.WaitTimeout.Milliseconds(), 10)); err != nil {
			return err
		}
	}
	if _, err = r.runJSONNamed(ctx, args, errorArgs); err != nil {
		switch herdrErrorCode(err) {
		case promptWaitTimeoutCode:
			return fmt.Errorf("%w: %w", ErrPromptWaitTimeout, err)
		case promptStalledCode:
			return fmt.Errorf("%w: %w", ErrPromptStalled, err)
		case promptAgentGoneCode:
			return fmt.Errorf("%w: %w", ErrPromptAgentGone, err)
		case promptSendFailedCode:
			return fmt.Errorf("%w: %w", ErrPromptSendFailed, err)
		}
		return err
	}
	return nil
}

// agentWaitTimeoutCode is herdr's `error.code` when `agent wait` runs out
// its budget without seeing any of the statuses: agent_wait_timeout's
// Status kind, "timed out waiting for agent status"
// (https://github.com/herdrdev/herdr/blob/v0.9.0/src/api/wait.rs#L650-L658).
// The same generic word as promptWaitTimeoutCode and agentStartTimeoutCode,
// and scoped the same way: read from the parsed envelope at this one call
// site, never put in codeSentinels.
const agentWaitTimeoutCode = "timeout"

// AgentWait runs `herdr agent wait <target> --until S... --timeout MS` and
// reports whether the agent reached one of the statuses within timeout.
//
// herdr checks the current status before it starts waiting
// (https://github.com/herdrdev/herdr/blob/v0.9.0/src/api/wait.rs#L132-L152),
// so a zero timeout asks "is it in one of these now". That is why the flag
// is always passed here, unlike AgentPrompt's: with no `--timeout` herdr
// waits with no deadline at all.
//
// Running out the budget is an answer, (false, nil), not an error: it is the
// "no" the caller asked about. Anything else herdr refuses with -- the agent
// gone, the target unknown -- is an error that keeps herdr's code.
//
// At least one status is required. With none, herdr substitutes idle, done
// or blocked (agent_wait_statuses, wait.rs#L523-L535), the end of a turn,
// and nothing here means to ask that.
func (r *CLIRunner) AgentWait(ctx context.Context, target string, timeout time.Duration, until ...AgentStatus) (bool, error) {
	if timeout < 0 {
		return false, fmt.Errorf("%w agent wait: a negative budget (%s) for %s", errRefused, timeout, target)
	}
	if len(until) == 0 {
		return false, fmt.Errorf("%w agent wait: no status to wait for on %s", errRefused, target)
	}
	args, err := appendUntil([]string{"agent", "wait", target}, until)
	if err != nil {
		return false, err
	}
	if args, err = appendFlag(args, "--timeout", strconv.FormatInt(timeout.Milliseconds(), 10)); err != nil {
		return false, err
	}
	if _, err = r.runJSON(ctx, args...); err != nil {
		if herdrErrorCode(err) == agentWaitTimeoutCode {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// AgentRead runs `herdr agent read <target> --source detection --format
// text`, returning the pane's current detection-source screen as plain
// text. Used by internal/plan's Execute to check for a blocking
// confirmation/selection dialog before ever calling AgentPrompt (spec §9
// step 3's own principle, hardened by task 19's live checkpoint: herdr's
// own agent detection can report a pane idle/interactive_ready while it is
// actually showing a screen like Claude Code's first-run trust
// confirmation, so "detected" alone is not proof a prompt is safe to
// send). `--source detection` matches this project's own established
// convention for screen-state evidence (see CLAUDE.md's "Screen detection
// is evidence-based").
func (r *CLIRunner) AgentRead(ctx context.Context, target string) (string, error) {
	return r.runText(ctx, "agent", "read", target, "--source", "detection", "--format", "text")
}

// PaneRead runs `herdr pane read <pane_id> --source detection --format
// text`: the same screen AgentRead returns, asked for by PANE rather than
// by agent.
//
// The distinction is the whole reason it exists. `herdr agent read`
// resolves its target through herdr's agent registry, so a pane that
// never produced an agent is not a target it has: measured live against
// 0.9.1 on 2026-09-23, reading a pane whose typed launch had been refused
// by a shell wrapper answered
//
//	{"error":{"code":"agent_not_found","message":"agent target wD2:p2 not found"}}
//
// and exited 1, while `pane read` on the same pane printed the refusal
// verbatim. That is exactly the pane a detection timeout is standing next
// to (#350), which is why plan's withPaneTail reads with this one and
// not with AgentRead at all -- the case AgentRead cannot serve is the
// only case that diagnosis is for.
//
// `--source detection` matches AgentRead's, so the two quote the same
// screen rather than two subtly different ones; `pane read` accepts the
// same source vocabulary (verified live at 0.9.1: detection, recent and
// visible all answered on a non-agent pane).
func (r *CLIRunner) PaneRead(ctx context.Context, paneID string) (string, error) {
	return r.runText(ctx, "pane", "read", paneID, "--source", "detection", "--format", "text")
}

// ErrAgentBlocked reports an agent that herdr has detected and is running,
// but which is sitting on something requiring interactive input -- in
// practice Claude Code's first-run trust prompt in a directory the
// launching account has not been trusted in yet.
//
// A typed sentinel like the ones cliError.Is matches by herdr's error code,
// but with no code behind it: herdr never refuses anything here. It is
// decided HERE, by AwaitDetection reading herdr's own agent JSON, so there
// is a real value to return and callers should not be reduced to grepping
// prose for it.
var ErrAgentBlocked = errors.New("agent is blocked and needs interactive input")

// ErrAgentGone reports an agent that WAS observed blocked and has since
// stopped being reported at all -- in practice a first-run trust prompt
// answered "No, exit".
//
// It is inference from the only evidence there is, and the doc comment
// says so rather than pretending otherwise: classifyAgent deliberately
// has no "exited" verdict, because `herdr agent get` does not report a
// dead agent -- the call simply fails, which is indistinguishable from
// "not detected yet". What makes the inference worth drawing here is the
// TRANSITION: something was being reported in that pane, and now nothing
// is. Waiting is what a blocked budget is for, but waiting five minutes
// for a session the user has already declined is not.
//
// Only ever returned when a blocked budget is in force AND blocked was
// actually observed first, so an ordinary slow launch still times out as
// a timeout rather than renaming itself.
var ErrAgentGone = errors.New("agent stopped being reported after waiting on a dialog")

// pollWaitDelay bounds how long a killed `agent get` may keep
// AwaitDetection waiting on its stdout pipe after the deadline has passed
// (see pollDetection). Short enough that the timeout stays honest, long
// enough that a healthy poll finishing normally is never truncated -- it
// only ever applies once the process has already been killed.
const pollWaitDelay = 100 * time.Millisecond

// detectionState is one pollDetection verdict.
type detectionState int

const (
	// detectionPending means keep waiting: either no agent yet, or one
	// whose status cannot yet decide the question.
	detectionPending detectionState = iota
	// detectionReady means the agent is detected AND ready for input.
	detectionReady
	// detectionBlocked means detected, running, and waiting on a dialog.
	detectionBlocked
)

// agentInfo is the subset of `herdr agent get`'s `result.agent` object that
// decides readiness. Everything else herdr reports there is deliberately
// not modelled: this type exists to answer one question.
type agentInfo struct {
	AgentStatus      string `json:"agent_status"`
	InteractiveReady bool   `json:"interactive_ready"`
	LaunchPending    bool   `json:"launch_pending"`
}

// pollDetection runs `herdr agent get <paneID>` once and classifies the
// answer.
//
// It used to report only whether the command exited zero -- "any status
// counts as detected" -- and that was the bug behind #94. herdr registers
// Claude Code as detected before it has painted its first-run trust screen:
// measured live, `agent get` succeeded at 0.48s with `agent_status:
// "unknown"` while the dialog only appeared at 0.93s. A caller that treated
// the 0.48s answer as "ready" then typed a queued prompt into a dialog that
// was about to appear, and the trailing Enter confirmed its highlighted
// "No, exit" -- destroying the agent herdr-draft had just launched.
//
// The classification below is herdr's OWN readiness rule, the one `agent
// start` applies while polling
// (https://github.com/herdrdev/herdr/blob/b1ff4582/src/cli/agent.rs#L607-L625),
// reproduced here on purpose: Path A gets its readiness guarantee from
// `agent start` server-side, and Path B -- a `clauth start` typed into a
// shell by `pane run`, which returns as soon as the TYPING succeeds -- has
// no server-side wait at all. Mirroring the rule is what makes the two
// paths mean the same thing by "detected", rather than leaving Path B with
// a weaker promise nobody wrote down.
func (r *CLIRunner) pollDetection(ctx context.Context, paneID string) detectionState {
	cmd := exec.CommandContext(ctx, r.Bin, r.argv("agent", "get", paneID)...)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	// WaitDelay is load-bearing here, not tidiness. This poll used to
	// discard stdout entirely, so a ctx deadline killing the child returned
	// from Run immediately. Capturing stdout into a non-*os.File makes
	// os/exec create a pipe and wait for the copying goroutine, and that
	// goroutine blocks until EVERY writer closes the write end -- including
	// a grandchild that inherited the fd and outlived the kill. Without
	// this, a hung `agent get` whose child spawned anything holds
	// AwaitDetection well past its own deadline; the existing
	// TestCLIRunnerAwaitDetectionTimeoutKillsHangingPoll caught exactly
	// that, taking 5s against a 50ms timeout.
	cmd.WaitDelay = pollWaitDelay
	if err := cmd.Run(); err != nil {
		// No agent detected in that pane yet -- the ordinary "not yet"
		// answer, and the only one this call had before.
		return detectionPending
	}

	var envelope struct {
		Result struct {
			Agent agentInfo `json:"agent"`
		} `json:"result"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &envelope); err != nil {
		// A detected agent whose response cannot be read is not evidence
		// of readiness. Keep waiting rather than promote an unparseable
		// answer to "ready" -- the timeout is the backstop, and it quotes
		// the pane.
		return detectionPending
	}
	return classifyAgent(envelope.Result.Agent)
}

// classifyAgent applies herdr's readiness rule to one agent record. Split
// from pollDetection so the rule is testable without a subprocess -- it is
// the whole of what this change is, and it deserves to be pinned directly
// rather than only through a fake CLI.
func classifyAgent(a agentInfo) detectionState {
	switch a.AgentStatus {
	case "blocked":
		return detectionBlocked
	case "idle", "done":
		if a.InteractiveReady {
			return detectionReady
		}
		if a.LaunchPending {
			// Settled-looking but still coming up: keep waiting.
			return detectionPending
		}
		// Settled, with NEITHER flag present. This is the ordinary ready
		// state, verified live on 0.9.0: `herdr agent get` against a
		// perfectly healthy idle claude returns the keys
		//
		//   agent, agent_session, agent_status, cwd, focused,
		//   foreground_cwd, pane_id, revision, state_change_seq, tab_id,
		//   terminal_id, terminal_title, terminal_title_stripped, tokens,
		//   workspace_id
		//
		// and no interactive_ready or launch_pending at all -- both are
		// Options on the Rust side and omitted once the launch bookkeeping
		// is done. `agent start`'s own rule reads the API's richer agent
		// record while a launch is in flight, where those fields do exist;
		// transcribing it literally against the CLI's output would classify
		// every ready Path B agent as one that had exited, which is the
		// opposite of the truth and would fail every successful launch.
		//
		// There is deliberately no "exited" verdict here: a dead agent is
		// not reported by `agent get` at all (the call fails, which reads
		// as pending and then times out with the pane quoted), so this
		// package has no way to observe that state and should not pretend
		// to.
		return detectionReady
	default:
		// "working", "unknown", and anything a later herdr adds: not an
		// answer yet. Unknown is the state #94 leaked through.
		return detectionPending
	}
}

// AwaitDetection polls `herdr agent get <paneID>` every PollInterval until
// the agent there is READY for input, until it reaches a state that will
// never become ready, or until its deadline elapses. The returned error
// names the pane id and the elapsed wait when it times out, or wraps ctx's
// error if ctx is cancelled first.
//
// "Ready", not "present": see pollDetection for why the difference cost an
// agent its life (#94).
//
// # Two budgets, because two different things are being waited on
//
// timeout is the ordinary detection budget, tuned for a machine painting a
// status transition in tens of seconds. blockedTimeout is what a BLOCKED
// agent gets instead, and it is tuned for a person reading a security
// prompt -- one number cannot serve both, which is why the caller passes
// two (#115, `[timeouts] trust_wait_ms`).
//
// blockedTimeout == 0 keeps blocked terminal: the first blocked poll ends
// the wait with ErrAgentBlocked, which internal/plan turns into the
// instruction that answers it, exactly as it does for Path A's
// `agent_not_ready`. That is the whole behaviour headless `create` wants,
// since a script has nobody at the keyboard to answer anything.
//
// blockedTimeout > 0 makes blocked PENDING and hands the wait over to the
// user: on the first blocked poll the deadline moves to blockedTimeout
// from that moment, and the poll simply carries on until they answer. The
// enabling fact is that a blocked agent is alive and addressable
// throughout -- herdr refuses to call the launch ready, it does not kill
// anything -- so this is a poll and never a re-launch.
//
// The one thing that must not happen is waiting out that whole budget for
// a session the user has already declined. An agent that has died is not
// reported by `agent get` at all, so it reads as "not yet"; what gives it
// away is the TRANSITION, so once blocked has been observed, a full
// timeout with nothing reported at all ends the wait with ErrAgentGone.
// Never for a pane that was never blocked: there, nothing was ever there
// to go, and an ordinary slow launch must still time out as a timeout.
//
// Every poll runs against a deadline-bound child context so a single hung
// `herdr agent get` (e.g. an unresponsive server) is killed at the deadline
// rather than being allowed to run past it, and the deadline is checked
// before issuing each poll -- not only after one returns -- so no poll is
// ever started once the deadline has already passed. The context is built
// per poll rather than once, because the deadline moves.
func (r *CLIRunner) AwaitDetection(ctx context.Context, paneID string, timeout, blockedTimeout time.Duration) error {
	return awaitDetection(ctx, paneID, timeout, blockedTimeout, r.pollInterval(),
		func(ctx context.Context) detectionState { return r.pollDetection(ctx, paneID) })
}

// awaitDetection is AwaitDetection's loop, with the poll handed in. Split
// out for the reason classifyAgent is split from pollDetection: the
// deadline arithmetic -- when the blocked budget takes over, when a run of
// unanswered polls after blocked means gone -- is testable without a
// subprocess, and a test of it that forks one is measuring the machine's
// scheduler instead (#353). poll receives a context bound to the current
// deadline, which moves.
func awaitDetection(ctx context.Context, paneID string, timeout, blockedTimeout, interval time.Duration, poll func(context.Context) detectionState) error {
	start := time.Now()
	deadline := start.Add(timeout)
	// lastBlocked is when the agent was most recently seen blocked, and
	// zero until it ever is -- which is also what makes ErrAgentGone
	// unreachable for a pane that never showed a dialog.
	var lastBlocked time.Time

	timedOut := func(now time.Time) error {
		return fmt.Errorf("await detection for pane %s: timed out after %s", paneID, now.Sub(start).Round(time.Millisecond))
	}

	for {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("await detection for pane %s: %w", paneID, err)
		}
		now := time.Now()
		if !now.Before(deadline) {
			return timedOut(now)
		}

		pollCtx, cancel := context.WithDeadline(ctx, deadline)
		state := poll(pollCtx)
		cancel()

		switch state {
		case detectionReady:
			return nil
		case detectionBlocked:
			if blockedTimeout <= 0 {
				return fmt.Errorf("await detection for pane %s: %w", paneID, ErrAgentBlocked)
			}
			// Moved once, on the FIRST sighting, rather than pushed
			// forward on every later one: the user gets blockedTimeout to
			// answer the dialog, not blockedTimeout after they last
			// happened to be looking at it, so the total wait stays a
			// number the caller chose.
			if lastBlocked.IsZero() {
				deadline = time.Now().Add(blockedTimeout)
			}
			lastBlocked = time.Now()
		default:
			if !lastBlocked.IsZero() && time.Since(lastBlocked) >= timeout {
				return fmt.Errorf("await detection for pane %s: %w", paneID, ErrAgentGone)
			}
		}

		now = time.Now()
		if !now.Before(deadline) {
			return timedOut(now)
		}

		wait := interval
		if remaining := deadline.Sub(now); wait > remaining {
			wait = remaining
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("await detection for pane %s: %w", paneID, ctx.Err())
		case <-time.After(wait):
		}
	}
}

// shellSafeChars is the set a POSIX shell cannot misread: no expansion, no
// word splitting, no quoting significance. Deliberately conservative --
// over-quoting a rare character costs nothing, while reasoning about every
// shell's expansions costs correctness -- but wide enough that ordinary
// flags, paths, and values pass through untouched, which is what keeps the
// command herdr types into the user's own pane readable.
const shellSafeChars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_@%+=:,./-"

// shellQuote returns s as exactly one word for a POSIX shell.
//
// Single quotes rather than backslashes because inside them nothing is
// special at all; the one thing they cannot hold is a single quote, so an
// embedded one has to close the quoting, escape itself with a backslash,
// and reopen. The empty string has to be quoted too, or it would vanish
// from the command line entirely.
func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	for _, r := range s {
		if !strings.ContainsRune(shellSafeChars, r) {
			return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
		}
	}
	return s
}

// PaneRun runs `herdr pane run <paneID> <argv...>`, which types argv into
// the pane's shell and submits it atomically (send-text + Enter; spec §9
// Path B's launch primitive -- no raw socket use anywhere in the plugin).
// This goes through runOK, not runJSON: `pane run` prints nothing on
// success (see runOK's own doc comment) -- routing it through runJSON was
// task 19's live-checkpoint defect, unconditionally failing every real
// Path B launch.
//
// Each element is shell-quoted here, and that is load-bearing rather than
// defensive (#72). "Types argv into the pane's shell" is literal: herdr
// joins args[1..] with single spaces and sends the string as input
// (https://github.com/herdrdev/herdr/blob/b1ff4582/src/cli/pane.rs#L1047),
// so the argv structure is gone by the time anything runs and the pane's
// own shell re-parses the result. Passing values through unquoted let a
// model id containing brackets become `zsh: no matches found`, with the
// agent never starting and this call still reporting success -- its exit
// code covers the typing, not the command.
//
// Quoting belongs HERE, not in the value a caller supplies, because the
// same value also goes to AgentStart, which herdr execs as an argv vector
// with no shell at all: one spelling has to serve both, and only the
// unquoted one can. A config.toml that pre-quoted its `[agents.extra_args]`
// to survive this path was the documented workaround until this fix, and it
// broke the other one -- claude received a model name beginning with an
// apostrophe.
//
// The env prefix is the one thing here that is NOT quoted whole, and EnvVar's
// own doc comment says why: `'NAME=value' cmd` asks the shell for a command
// called `NAME=value`. Name and value are quoted separately -- the name
// against a whitelist (envNameOK), the value with the same shellQuote every
// argv element gets.
func (r *CLIRunner) PaneRun(ctx context.Context, paneID string, env []EnvVar, argv []string) error {
	args := make([]string, 0, len(argv)+len(env)+3)
	args = append(args, "pane", "run", paneID)
	for _, e := range env {
		if !envNameOK(e.Name) {
			return fmt.Errorf("%w pane run: %q is not a usable environment variable name", errRefused, e.Name)
		}
		args = append(args, e.Name+"="+shellQuote(e.Value))
	}
	for _, a := range argv {
		args = append(args, shellQuote(a))
	}
	return r.runOK(ctx, args...)
}

// PaneSendKeys runs `herdr pane send-keys <pane_id> <key>...`. runOK, not
// runJSON: it goes through herdr's send_ok_request, as `pane run` does
// (herdr:src/cli/pane.rs at v0.9.0, pane_send_keys), so success is the exit
// code alone. An empty pane id is refused rather than left to herdr's
// default, for PaneClose's reason.
func (r *CLIRunner) PaneSendKeys(ctx context.Context, paneID string, keys ...string) error {
	if paneID == "" {
		return fmt.Errorf("%w pane send-keys: no pane id to send to", errRefused)
	}
	return r.runOK(ctx, append([]string{"pane", "send-keys", paneID}, keys...)...)
}

// ProcessInfo is a pane's foreground, as `herdr pane process-info` reports
// it: the shell's pid (0 when herdr does not know it) and every process in
// the foreground process group.
type ProcessInfo struct {
	ShellPID   int
	Foreground []Process
}

// Process is one foreground process. Argv is nil when herdr could not read
// it, which its schema allows.
type Process struct {
	PID  int
	Name string
	Argv []string
}

// PaneProcessInfo runs `herdr pane process-info --pane <id>`. runJSON: it
// prints through print_response, the envelope helper
// (herdr:src/cli/pane.rs at v0.9.0, pane_process_info); the fields are
// src/api/schema/panes.rs's PaneProcessInfo at the same ref, where
// shell_pid and argv are both optional.
func (r *CLIRunner) PaneProcessInfo(ctx context.Context, paneID string) (ProcessInfo, error) {
	if paneID == "" {
		return ProcessInfo{}, fmt.Errorf("%w pane process-info: no pane id to read", errRefused)
	}
	raw, err := r.runJSON(ctx, "pane", "process-info", "--pane", paneID)
	if err != nil {
		return ProcessInfo{}, err
	}
	var res struct {
		ProcessInfo struct {
			ShellPID   *int `json:"shell_pid"`
			Foreground []struct {
				PID  int      `json:"pid"`
				Name string   `json:"name"`
				Argv []string `json:"argv"`
			} `json:"foreground_processes"`
		} `json:"process_info"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return ProcessInfo{}, fmt.Errorf("herdr pane process-info: decoding the reply: %w", err)
	}
	var info ProcessInfo
	if res.ProcessInfo.ShellPID != nil {
		info.ShellPID = *res.ProcessInfo.ShellPID
	}
	for _, p := range res.ProcessInfo.Foreground {
		info.Foreground = append(info.Foreground, Process{PID: p.PID, Name: p.Name, Argv: p.Argv})
	}
	return info, nil
}

// envNameOK reports whether name is a portable shell variable name --
// [A-Za-z_][A-Za-z0-9_]* -- and therefore safe to type UNQUOTED, which is the
// only way an assignment prefix can be spelled.
//
// The value beside it is quoted and so cannot escape; the name is the half
// with no protection, so it gets a whitelist rather than an escaping rule.
// Every name herdr-draft itself passes is a compile-time constant, so this
// guard is for a future caller, and for the reader who needs to see that the
// unquoted half was thought about rather than overlooked.
func envNameOK(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		switch {
		case r == '_':
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z':
		case i > 0 && r >= '0' && r <= '9':
		default:
			return false
		}
	}
	return true
}

// PaneClose runs `herdr pane close <pane_id>`. herdr's own JSON success
// envelope is {"type":"ok"} with nothing else to parse -- runJSON's raw
// Result is discarded rather than unmarshalled into anything, matching
// WorkspaceClose's own handling of the same shape.
//
// The empty-id guard mirrors WorktreeRemove's own reasoning: a caller
// holding no pane id must not silently close whatever pane herdr would
// pick by default.
func (r *CLIRunner) PaneClose(ctx context.Context, paneID string) error {
	if paneID == "" {
		return fmt.Errorf("%w pane close: no pane id to close", errRefused)
	}
	_, err := r.runJSON(ctx, "pane", "close", paneID)
	return err
}

// TabClose runs `herdr tab close <tab_id>`. Positional, like `pane close`
// and unlike the --workspace of WorktreeRemove.
//
// runJSON, not runOK: at v0.9.0 `tab_close` prints through
// print_method_response, the JSON-envelope helper, exactly as `pane_close`
// does -- https://github.com/herdrdev/herdr/blob/v0.9.0/src/cli/runtime.rs#L69.
// Probed live against the installed 0.9.0 with an id that does not exist:
// exit 1, empty stdout, the error envelope on stderr. Which of herdr's two
// success shapes a subcommand uses is not guessable and routing one
// through the other's parser is a bug this codebase has already shipped
// (CLAUDE.md, #72's family), so it is recorded here rather than re-derived.
//
// One cascade, and why the caller can live with it: handle_tab_close
// closes the whole WORKSPACE when ws.tabs.len() <= 1
// (herdr:src/app/api/tabs.rs at v0.9.0). Clean calls this for a `tab here`
// or `tab in` placement, whose tab was created in a workspace that by
// construction already held a tab -- the invoking pane's own, or the named
// space's -- so normally closing ours leaves that one behind and the
// cascade does not fire. Not "always", though: the popup's failure screen can sit
// there for minutes, and a user who closes the invoking tab meanwhile
// makes ours the last one. The close is still right when that happens --
// by then the workspace holds nothing but what this create made, which is
// exactly what Clean was asked to remove.
//
// The empty-id guard mirrors PaneClose's: a caller holding no tab id must
// not silently close whatever tab herdr would pick by default.
func (r *CLIRunner) TabClose(ctx context.Context, tabID string) error {
	if tabID == "" {
		return fmt.Errorf("%w tab close: no tab id to close", errRefused)
	}
	_, err := r.runJSON(ctx, "tab", "close", tabID)
	return err
}

// WorktreeRemove runs `herdr worktree remove --workspace <workspaceID>`.
//
// The empty workspace id is refused rather than passed on, because this is
// the one flag here whose omission changes what herdr acts on instead of
// making it fail: herdr's own parser treats --workspace as optional
// (`herdr worktree remove [OPTIONS]`), and appendFlag omits a flag whose
// value is empty. Without this guard, a caller holding no workspace id --
// a Clean after a submit that failed before step 1 returned a topology --
// would issue a bare `herdr worktree remove` against whatever default
// target herdr picks. Passing the empty id through as an empty argv
// element, which is what this did before appendFlag, left the rejection to
// herdr; refusing locally is the same outcome without the round trip.
func (r *CLIRunner) WorktreeRemove(ctx context.Context, workspaceID string) error {
	if workspaceID == "" {
		return fmt.Errorf("%w worktree remove: no workspace id to remove", errRefused)
	}
	args, err := appendFlag([]string{"worktree", "remove"}, "--workspace", workspaceID)
	if err != nil {
		return err
	}
	_, err = r.runJSON(ctx, args...)
	return err
}

// WorkspaceClose runs `herdr workspace close <workspaceID>`.
func (r *CLIRunner) WorkspaceClose(ctx context.Context, workspaceID string) error {
	_, err := r.runJSON(ctx, "workspace", "close", workspaceID)
	return err
}

// WorkspaceTokenReq is one token a source reports on a workspace: `herdr
// workspace report-metadata <WorkspaceID> --source <Source> --token
// <Name>=<Value>`.
type WorkspaceTokenReq struct {
	WorkspaceID string
	// Source names who reports the token; herdr keeps each source's tokens
	// apart, so two reporters cannot overwrite each other's.
	Source      string
	Name, Value string
}

// WorkspaceReportToken runs `herdr workspace report-metadata <workspace_id>
// --source <source> --token <name>=<value>`. runOK, not runJSON: it goes
// through herdr's send_ok_request (herdr:src/cli/workspace.rs at v0.9.0,
// workspace_report_metadata), so success is the exit code alone.
//
// A request with a part missing is refused rather than sent. appendFlag
// would omit an empty --source or --token, and herdr would then report
// nothing, or a token no reader looks for, and exit 0; an empty workspace
// id would leave the next word to be read as the workspace.
func (r *CLIRunner) WorkspaceReportToken(ctx context.Context, req WorkspaceTokenReq) error {
	const verb = "workspace report-metadata"
	if req.WorkspaceID == "" || req.Source == "" || req.Name == "" || req.Value == "" {
		return fmt.Errorf("%w %s: it needs a workspace id, a source, a token name and a token value, and got %+v", errRefused, verb, req)
	}
	if strings.HasPrefix(req.WorkspaceID, "-") {
		return fmt.Errorf(`%w %s: workspace id %q begins with "-", which would be read as an option`, errRefused, verb, req.WorkspaceID)
	}
	args, err := appendFlag([]string{"workspace", "report-metadata", req.WorkspaceID}, "--source", req.Source)
	if err != nil {
		return err
	}
	token := req.Name + "=" + req.Value
	if args, err = appendFlag(args, "--token", token); err != nil {
		return err
	}
	return r.runOKWithWaitDelay(ctx, reportTokenWaitDelay, args...)
}

// reportTokenWaitDelay bounds how long WorkspaceReportToken waits on
// herdr's stderr once herdr has exited, or been killed at its caller's
// deadline. Unbounded, os/exec waits until every holder of the pipe closes
// it, so a child herdr left behind held a create 40 s past a 5 s bound
// (review of PR 444, finding 3). Long enough for a healthy herdr's last
// write to land; it only starts once herdr is gone.
const reportTokenWaitDelay = 100 * time.Millisecond
