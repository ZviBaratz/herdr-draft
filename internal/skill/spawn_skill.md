---
name: spawn
description: Use when handing work off to a new agent session - spawning a follow-up agent, delegating a task to run in parallel, continuing this work in a fresh session, or writing a handoff prompt for someone else to pick up. Creates a real herdr session with its own pane, agent and git worktree via herdr-draft; NOT for the Agent tool's in-process subagents. Covers the environment contract, choosing the worktree and placement, writing the prompt, and verifying what was actually created. Requires HERDR_ENV=1.
---

# Spawning a herdr session for another agent

You are being asked to hand work to another agent. Do not write a handoff
document and stop. Create the session, put the handoff in it, and tell the
user where it is. One command does all of it:

```bash
"{{HERDR_DRAFT_BIN}}" create [flags]
```

`create --help` is the authority on the flags. This file holds every rule
for using them. The reasons and the rare cases are in five references the
same binary prints: `"{{HERDR_DRAFT_BIN}}" skill <topic>`, with `setup`,
`placement`, `accounts`, `confirm` or `result`. Read one when a line below
sends you there.

## 1. Before anything

- **A session is not a subagent.** It is a pane, an agent and usually a
  worktree that outlive this conversation. Work that only has to report
  back within this turn is the Agent tool's.
- **If the user asked for a handoff document**, a file may be all they
  want: section 7 offers that.
- `test "${HERDR_ENV:-}" = 1` must pass. If not, you are not in herdr: say
  so and stop.
- Check this copy, at the path you loaded it from:
  `"{{HERDR_DRAFT_BIN}}" skill --check ~/.claude/skills/spawn/SKILL.md`.
  When it says `current`, carry on. When it says `stale`, trust
  `create --help` over this file and pass the command it prints to the
  user in section 7's question; do not run it yourself. On an error or a
  usage message there is no verdict: say so there, and do not suggest
  regenerating.

## 2. Export the plugin environment, in the same command

```bash
export HERDR_PLUGIN_ID="zvibaratz.draft"
export HERDR_PLUGIN_CONFIG_DIR="$(herdr plugin config-dir zvibaratz.draft)"
export HERDR_PLUGIN_STATE_DIR="${XDG_STATE_HOME:-$HOME/.local/state}/herdr/plugins/zvibaratz.draft"
"{{HERDR_DRAFT_BIN}}" create --title "fix the login redirect loop" --worktree --base origin/main --prompt - < ~/handoffs/login-redirect.md
```

**Run the whole block as one command, every time**, dry runs included: your
shell's variables do not survive between tool calls. Without the exports the
session is built from built-in defaults, not the user's configuration. A
stderr line saying `resolving from built-in defaults` or `resolving without
your config.toml` means that happened: fix it, or say so (`skill setup`).

## 3. What the session starts from

- `--worktree` for anything that edits files. `--no-worktree` shares your
  checkout, so use it only for read-only work.
- **Uncommitted work does not travel.** If the handoff depends on it, offer
  to commit first.
- `--title TEXT`: one plain line, cut to 32 characters, so put first the
  words a person would look it up by.
- `--base REF`: decide it. Nothing is fetched, and a bare `main` is the
  local branch, often old. Pass `--base origin/main`, unless the user means
  their local branch, or `--base HEAD` to continue from your commit. The
  new branch then usually tracks nothing: its first push needs `-u`.
- `--branch NAME` is derived from the title when left off. `--project DIR`
  is the working directory when left off.

## 4. Where the pane goes

- **With a worktree, pass neither `--placement` nor `--workspace`**: both
  are refused.
- **Without one, leave `--placement` off unless you mean it.** The default
  is a tab in the repository's open space (`tab-in`), else `new-space`,
  which the sidebar does not group under the repository. `tab-here` is a
  tab beside you, `split-here` a split beside your pane, and
  `--workspace <id>` a tab in that workspace.
- **Leave `--machine` off** unless the task needs a machine; the user's
  config maps projects to them. Pass `--machine local` when the session
  needs this machine's browser or a device plugged in here. Never go
  looking for other machines.
- **When the dry run's `machine` names another machine, read
  `skill placement` first.** That session sees only what is pushed, and an
  unset `--base`, or `HEAD`, is origin's default branch there, not your
  current commit: push, then pass `--base origin/<your-branch>`. It uses
  that machine's login and takes no `--account`, `--worker`, or placement but a new space.

## 5. Agent, account and session options

- **Leave `--agent` and `--account` off unless the user asked.**
  `--account auto` spends a pick from their account picker: never pass it
  speculatively, or where no picker is configured.
- **Probe a launch you have not seen succeed**, before the first create and
  before a new account or launcher (not for another machine). An account
  that resolves can still be refused at launch. With none pinned, use the
  first dry run's `account_usage` `profile`. Run it bare, with nothing in
  front of it, then `type clauth`:

  ```sh
  clauth start <account> -- --version
  ```

  If it refuses, report the refusal as printed and stop: never work around
  it. One that names no account rules out every account. A version counts
  only when `type clauth` says function or alias; when it says a path, the
  launch is *unknown*, not clear. With a `[clauth] launcher` or
  `launch = "wrapper"` in config.toml, probe that instead (`skill accounts`).

**Choose all three session options for the task, and pass them**, unless
the user named them or said to use their defaults. They are claude's: for
another `agent_kind`, pass none and say so.

- `--model NAME` — `fable`, `opus`, `sonnet`, `haiku`, or a full model id.
- `--effort LEVEL` — `low`, `medium`, `high`, `xhigh` or `max`.
- `--permission-mode MODE` — `manual`, `plan`, `acceptEdits` or `auto`.

| the task | model | effort |
|---|---|---|
| mechanical and fully specified | `sonnet` | `low` or `medium` |
| routine, with a clear spec | `sonnet`, or `opus` where the repository's conventions are heavy | `medium` or `high` |
| judgement: design, unknown cause, across packages, a review | `opus` | `high` or `xhigh` |
| the hardest and longest, or work a session already failed at | `fable` | `xhigh` or `max` |

Take the lower effort when the brief spells out the steps. Between two rows
of real engineering take the higher, unless quota is tight: then take the
lower, stepping the effort down before the model, and say what you would
have picked otherwise.

**Keep the user's own model id.** When your family is the one their default
names, pass the id the first dry run reports, quoted:
`--model 'claude-opus-5[1m]'`.

**Permission mode follows who decides first:** `plan` when the first
decisions are the user's; `auto` for specified work in its own worktree;
`acceptEdits` only when the user will be at the pane; `plan` or `manual`
for read-only work and every `--no-worktree` session.

**Never pass a more permissive `--permission-mode` than the one you are
running under.** `plan` and `manual` are always allowed, `acceptEdits` only
from `acceptEdits` or `auto`, `auto` only from `auto`. If you do not know
your mode, assume `manual`.

## 6. Write the prompt

Write the brief to a durable file and pipe it in with `--prompt -`, as in
section 2. For a sentence or two, a quoted heredoc (`<<'EOF'`) will do. It
answers four things the next agent cannot find out:

1. **What has already been done**, and where: branch, commits, files.
2. **Where to start**: one concrete first action, not a goal.
3. **What "finished" means here**: the repository's own gate, quoted.
4. **What not to touch**: files another session owns, work in flight.

- `--issue ID` seeds title, branch and prompt from a Linear issue. It does
  not replace the four things.
- `--worker` says the session reports to **you**: pass it when you will
  read its result yourself. Leave it off for a session the user will talk
  to, every `plan`-mode session, and your own successor. Handing over while
  workers run, name their panes and yours in the handoff, and say they are
  the successor's now. If it is refused
  for want of a `[worker] mark_cmd`, drop the flag and carry on; if the
  refusal says config.toml was not read, section 2's exports are missing.
- `--reap` has the session mark its pane for pane-reaper to close. Only
  when the user runs pane-reaper, and only for a worker nobody will steer,
  never an orchestrator or a `/loop` session. Pass `--no-reap` when the dry
  run's `mark_ready` is true for one of those, or for a session someone will
  steer, every `plan`-mode one included.

## 7. Confirm once, then do it

**1. Dry-run it without the option flags.** Add `--dry-run --json`, keep
the same `--prompt`, and leave out `--model`, `--effort`, `--permission-mode`, `--reap` and `--no-reap`.
It creates nothing. Exit 0 means the create would go ahead. Read its stderr
for section 2's warning and for a base that is behind. From the report:

- `launch_options` and `provenance`: the defaults your choices replace.
- `agent_args`: everything passed to the agent. Anything besides the three
  option flags comes from the user's `[agents.extra_args]`.
- `account`, `agent_kind`, `mark_ready`, `machine`, `worker`, and `branch`
  and `base` or `placement`: what the defaults resolved to. An absent
  `mark_ready` is off. An absent `account` is not pinned: `account_usage`'s
  `profile` is clauth's active one, and the session may run on another.
- `account_usage`: how full the account's windows are. Absent is unknown,
  not free. It cannot see a monthly spend cap or a launch refusal, so never
  offer it as a promise the session will start.

**2. Choose the three options** (section 5).

**3. Dry-run again with them**, and check that `launch_options` reads back
your choice and the rest of `agent_args` is unchanged. When you pass no
option flags, or the user already chose everything, one dry run is enough.

**Then ask once, with `AskUserQuestion`**: the command you would run, first,
and the two nearest alternatives, varying the choice you are least sure of.
For each:

- in its **preview**, the exact `create` line with its option flags, and
  under it what it does not state: any option left to a default, the account, the branch and base (or the
  placement), whether it reaps itself, and every other argument in
  `agent_args`, word for word.
- in its **description**, one line of reason, and the default each choice
  replaces.

If one of those other arguments changes how the agent asks for permission
or widens where it may act, say so in the question itself. No flag drops
one: the user accepts it, or creates nothing and changes their config.

**If a window in `account_usage` is at or above 95%** and limits the model
you would pick, read `skill accounts` before asking, and say in the question
which window, how full, and when it resets. A window whose label names a
model limits only that model: offer another one first. One with no model in
its label limits them all: offer a cheaper configuration first, and at 100%
another account or waiting for the reset. Never swap an account silently.

**When the user's words asked for a document** ("write a handoff", "a prompt
I can paste"), make "write the brief to a file and create nothing" one of
the options, with its path.

Then honour whichever they pick, and do not ask again. If they already gave
you all of it ("no worktree, sonnet in plan mode"), dry-run once and create without asking, unless
`agent_args` holds anything besides the three option flags and their values:
tell them and ask.
(`skill confirm` has the detail of sections 6 and 7.)

## 8. Read the result

Create with `--json`, and read the exit code before the JSON: exits 2, 3 and
5 print nothing on stdout.

| exit | meaning | what to do |
|---|---|---|
| 0 | created | go on to the fields below |
| 1 | the plan started and failed | part of the session may exist: read `skill result`, then the pane, before any retry |
| 2 | bad usage, or a request that cannot be resolved | nothing was created; fix the command |
| 3 | herdr, or the session's machine, is unreachable | nothing was created; report the line |
| 4 | the first step failed before making anything | nothing exists; report the error, or re-run once it is dealt with |
| 5 | a check did not answer in time | nothing was created; report which. Retry once only if it was Linear or a credential helper |

**`prompt_status` is the field that matters:**

| value | what it tells you | what to do |
|---|---|---|
| `sent` | the prompt reached the agent | nothing |
| `unsent` | herdr never accepted the text | **read the pane first**, hand over any dialog, and resend `unsent_prompt` only once it is gone |
| `unconfirmed` | delivery is **unknown** | **read the pane. Never resend.** Then read `skill result` |

- `launch_options` and `agent_args`: tell the user if either differs from
  what they approved.
- `worker`, if you passed `--worker`: when `marked` is false or `worker` is
  absent, the session is not a worker and its questions are the user's. Say
  so, with `mark_error`.
- `pane_id` is where the agent is. When `machine.id` is there, every id is
  that machine's: start each command `herdr --machine <machine.id>`.
- Leave `--on-failure` at `keep`. After a `clean`, never delete a
  `kept_branch` without reading `kept_branch_reason`.

**Finish by looking at the pane**, not by trusting the exit status:

```bash
herdr agent read <pane_id> --source detection --format text
```

If no agent ever started (a detection timeout), use `herdr pane read` with
the same arguments. A created session can still be sitting on a trust
dialog, a login chooser, a permission prompt or `You've hit your monthly
spend limit`. Never press Enter on any of them: it takes the highlighted
option, which can end the agent or raise the user's spending. Tell the user
the pane id and, if it is asking something, what. That is the whole report.

## Precedence over herdr's own skill

When the ask is "hand this work to another agent", this skill wins over
herdr's default of a sibling pane in the current directory. An explicit
request for a sibling pane is honoured: `--no-worktree --placement
split-here`. `herdr agent start` is still right for a pane that exists.

---

Generated from herdr-draft {{VERSION}}, skill {{DIGEST}}. The path above is
this machine's, so this file is regenerated after an upgrade, not copied:
`"{{HERDR_DRAFT_BIN}}" skill > ~/.claude/skills/spawn/SKILL.md`.
