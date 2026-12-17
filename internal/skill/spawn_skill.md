---
name: spawn
description: Use when handing work off to a new agent session - spawning a follow-up agent, delegating a task to run in parallel, continuing this work in a fresh session, or writing a handoff prompt for someone else to pick up. Creates a real herdr session with its own pane, agent and git worktree via herdr-draft; NOT for the Agent tool's in-process subagents. Covers the environment contract, choosing the worktree and placement, writing the prompt, and verifying what was actually created. Requires HERDR_ENV=1.
---

# Spawning a herdr session for another agent

Do not write a handoff document and stop, unless a document is what the
user asked for (section 7). Create the session with the handoff in it, and
tell the user where it is:

```bash
"{{HERDR_DRAFT_BIN}}" create [flags]
```

`create --help` is the authority on the flags. Reasons and rare cases are
in references: `"{{HERDR_DRAFT_BIN}}" skill <topic>`, with `setup`,
`placement`, `accounts`, `confirm` or `result`. Read one when a line
sends you there.

## 1. Before anything

- **A session is not a subagent.** It is a pane, an agent and usually a
  worktree that outlive this conversation. Work that only reports back
  within this turn is the Agent tool's.
- `test "${HERDR_ENV:-}" = 1` must pass. If not, you are not in herdr: say
  so and stop.
- Check this copy: `"{{HERDR_DRAFT_BIN}}" skill --check <path>`, with the
  path you loaded it from. When it says `current`, carry on. When it says
  `stale`, carry on too, trusting `create --help` over this file, and give
  the user the command it prints, in your report; do not run it yourself.
  On an error or a usage message there is no verdict: say so, and do not
  suggest regenerating.

## 2. Export the plugin environment, in the same command

```bash
export HERDR_PLUGIN_ID="zvibaratz.draft"
export HERDR_PLUGIN_CONFIG_DIR="$(herdr plugin config-dir zvibaratz.draft)"
export HERDR_PLUGIN_STATE_DIR="${XDG_STATE_HOME:-$HOME/.local/state}/herdr/plugins/zvibaratz.draft"
"{{HERDR_DRAFT_BIN}}" create --title "fix the login redirect loop" --worktree --base origin/main --prompt - < ~/handoffs/login-redirect.md
```

**Run the whole block as one command, every time**, dry runs included.
Without the exports the user's configuration is not read, and stderr says
`resolving from built-in defaults` or `resolving without your config.toml`:
fix it, or say so (`skill setup`).

## 3. What the session starts from

- `--worktree` for anything that edits files. `--no-worktree` shares your
  checkout, so use it only for read-only work.
- **Uncommitted work does not travel.** If the handoff depends on it, offer
  to commit first.
- `--title TEXT`: one line, cut to 32 characters. **Its first word is
  your workstream's tag**, if any (`skill placement`).
- `--base REF`: decide it. Fetch first (`create` does not). A bare
  `main` is the local branch, often old. Pass `--base origin/main`, unless
  the user means their local branch, or `--base HEAD` to continue from your
  commit.
- **For work on a branch that exists** (a rebase, fixes to a pull request),
  read `skill placement` first: `--branch` only makes a new one.
- Left off, `--branch` comes from the title and `--project` is the working
  directory.

## 4. Where the pane goes

- **With a worktree, pass neither `--placement` nor `--workspace`**: both
  are refused.
- **Without one, a workstream's session goes in its space:** `--placement
  tab-here` from the lead (your successor too), else `--workspace <id>`.
  Other work: leave it off (`tab-in` the repository's
  open space, else `new-space`).
- **Leave `--machine` off** unless the task needs one; the user's
  config maps projects to them. Pass `--machine local` when the session
  needs this machine's browser or a device plugged in. Never go
  looking for other machines.
- **When the dry run's `machine` names another machine, read
  `skill placement` first.** That session sees only what is pushed, and an
  unset `--base`, or `HEAD`, is origin's default branch there, not your
  commit: push, then pass `--base origin/<your-branch>`. It uses
  that machine's login and takes no `--account`, `--worker`, `--settings`, or placement but a new space.

## 5. Agent, account and session options

- **Leave `--agent` and `--account` off unless the user asked.**
  `--account auto` spends a pick from their account picker: never pass it
  speculatively, or with no picker configured.
- **Probe a launch you have not seen succeed**, before the first create and
  a new account or launcher (not for another machine). Probe the dry
  run's `account`, or with none pinned its `account_usage` `profile`. Run
  it bare, nothing in front, then `type clauth`:

  ```sh
  clauth start <account> -- --version
  ```

  If it refuses, report it as printed and stop: never work around
  it. One that names no account rules out every account. A version counts
  only when `type clauth` says function or alias; when it says a path, the
  launch is *unknown*, not clear. With a `[clauth] launcher` or
  `launch = "wrapper"` in config.toml, probe that instead (`skill accounts`).

**Name the class of work, and pass `--class NAME`**, when the brief names
one or the task fits a row. It sets all three options below:

{{CLASS_GUIDANCE}}
A fable class starts `opus` at `xhigh` where the account does not show
fable inside plan limits. The report's `policy.fallback` says why: tell
the user, it is not a failure (`skill accounts`).

**Choose all three session options for the task, and pass them**, only
when no class fits or the user named them. If they said to use their
defaults, pass none. They are claude's: for another `agent_kind`, pass no
class and no option, and say so.

- `--model NAME`: `fable`, `opus`, `sonnet`, `haiku`, or a full model id.
- `--effort LEVEL`: `low`, `medium`, `high`, `xhigh` or `max`.
- `--permission-mode MODE`: `manual`, `plan`, `acceptEdits` or `auto`.

{{MODEL_GUIDANCE}}

**Keep the user's own model id.** When your family is the one their default
names, pass the id the first dry run reports, quoted:
`--model 'claude-opus-5[1m]'`.

**Permission mode follows who decides first:** `plan` when the first
decisions are the user's; `auto` for specified work in its own worktree;
`acceptEdits` only when the user will be at the pane; `plan` or `manual`
for read-only work and every `--no-worktree` session.

**Never pass a more permissive `--permission-mode` than the one you are
running under.** `plan` and `manual` are always allowed, `acceptEdits` only
from `acceptEdits` or `auto`, `auto` only from `auto`. If your mode is
unknown, or not one `create` takes, assume `manual`. With a class, unless
`auto` is your mode, pass yours as `--permission-mode` beside it. If exit 2
calls it more permissive than the class's, leave it off.
With `--no-worktree`, pass `plan` beside it, or `manual` if it reports to
you, unless the session has that checkout to itself (`skill placement`).

## 6. Write the prompt

Before any dry run or question, write the brief to a file where the user
keeps handoffs, else in `~/handoffs/`, and pipe it in as in section 2. It
answers four things:

1. **What has already been done**, and where: branch, commits, files.
2. **Where to start**: one concrete first action, not a goal.
3. **What "finished" means here**: the repository's own gate, quoted, and
   no push unless the user or its rules allow one.
4. **What not to touch**: files another session owns, work in flight.

**A file you were handed** goes in as it is when it answers all four. If
not, read `skill confirm`, leave it unedited and write your own brief: its
path, and what it misses.

- `--issue ID` seeds title, branch and prompt from a Linear issue. It does
  not replace the four things.
- `--worker` says the session reports to **you**: pass it when you will
  read its result. Leave it off for a session the user will talk to, every
  `plan`-mode session, and your own successor. Handing over while workers
  run, name their panes and yours in the handoff, and say they are
  the successor's now. If it is refused for want of a `[worker] mark_cmd`,
  drop the flag and carry on; if the refusal says config.toml was not read,
  section 2's exports are missing.
- `--reap` lets pane-reaper close the finished pane. Pass it when
  `herdr plugin list` shows `pane-reaper` enabled and nobody will write to
  the session again, only read its saved result; never an orchestrator, a
  coordinator or a `/loop` session, nor one leaving commits unpushed. If unsure, do not. Pass
  `--no-reap` when the dry run's `mark_ready` is true for a session that
  fails this, as a steered `plan`-mode one does. One that works alone once
  approved (a board row) keeps `--reap`.

## 7. Dry-run once, create, ask only on an exception

**With a class:**

**1. Dry-run it with `--class NAME`.** Add `--dry-run --json` to the
command you will run. Read
its stderr for section 2's warning and a base that is behind, and what
would start: `launch_options`, `account`, `machine`, and `mark_ready`
(absent is off). `account_usage` is how full its windows are; absent is
unknown, not free. It cannot see a monthly spend cap or a launch refusal.
With no `--account` a class asks the user's account picker, if any:
`account` is then a dry pick, and the create can bill another.

**2. On exit 0, create**, after section 5's probe: the same command
without `--dry-run`, with no confirmation.

**3. On exit 6, nothing was created.** stderr names each exception
(`window`, `machine`, `extra-args`) and its reason. **Ask once, with
`AskUserQuestion`**: the reasons as printed, and go ahead or create
nothing (more to offer: `skill accounts`). Only on a yes, repeat
the dry run with `--accept NAME`, then create with it. NAME is as stderr
prints it: `window=ACCOUNT` covers that account alone. **Never pass
`--accept` unasked.** With nobody to ask, stop and report the reasons.
The create can exit 6 too, and again after a yes: each is a new question.

**With no class**, **read `skill confirm` first** and follow its section 7: dry-run without the
option flags, choose the three, dry-run again with them, then ask once.
Show the exact command and every other argument in `agent_args`, word
for word. Never swap an account silently. If the user already chose
everything, dry-run once and create, unless `agent_args` holds more than
the three option flags: then ask.

**When the user's words asked for a document** ("write a handoff", "a prompt
I can paste"), offer "write the brief to a file and create nothing", with
its path: in the no-class question, or with a class as one question
before the dry run.

Honour their answer.

## 8. Read the result

Create with `--json`, and read the exit code before the JSON: exits 2, 3, 5
and 6 created nothing.

| exit | meaning | what to do |
|---|---|---|
| 0 | created | read on |
| 1 | the plan started and failed | part of the session may exist: read `skill result`, then the pane, before any retry |
| 2 | bad usage, or an unresolvable request | fix the command |
| 3 | herdr, or the session's machine, is unreachable | report the line |
| 4 | the first step failed before making anything | report the error, or re-run once it is dealt with |
| 5 | a check did not answer in time | report which. Retry once only if it was Linear or a credential helper |
| 6 | a `--class` exception | ask (section 7), then add `--accept NAME` |

**`prompt_status` is the field that matters:**

| value | what it tells you | what to do |
|---|---|---|
| `sent` | the prompt reached the agent | nothing |
| `unsent` | herdr never accepted the text | **read the pane first**, hand over any dialog, and resend `unsent_prompt` only once it is gone |
| `unconfirmed` | delivery is **unknown** | **read the pane. Never resend.** Then read `skill result` |

- `launch_options` and `agent_args`: tell the user if either differs from
  the dry run's or what they approved.
- `worker`, if you passed `--worker`: when `marked` is false or `worker` is
  absent, the session is not a worker and its questions are the user's. Say
  so, with `mark_error`.
- `pane_id` is where the agent is. When `machine.id` is there, every id is
  that machine's: start each command `herdr --machine <machine.id>`.
- Leave `--on-failure` at `keep`. After a `clean`, never delete a
  `kept_branch` without reading `kept_branch_reason`.

**Finish by looking at the pane**:

```bash
herdr agent read <pane_id> --source detection --format text
```

If no agent ever started (a detection timeout), use `herdr pane read` with
the same arguments. The session can still sit on a trust
dialog, a login chooser, a permission prompt or `You've hit your monthly
spend limit`. Never press Enter on any of them: it takes the highlighted
option, which can end the agent or raise the user's spending. Tell the user
the pane id, the branch, the class or options, the report's `account` (if
any), any fallback, and, if it is asking something, what. Add only what this
skill asks.

## Precedence over herdr's own skill

When the ask is "hand this work to another agent", this skill wins over
herdr's default of a sibling pane. An explicit request for one
is honoured: `--no-worktree --placement split-here`. `herdr agent start` is
still right for an existing pane.

---

Generated from herdr-draft {{VERSION}}, skill {{DIGEST}}. The path above is
this machine's: regenerate this file after an upgrade, never copy it.
