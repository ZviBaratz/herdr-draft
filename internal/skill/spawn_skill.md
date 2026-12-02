---
name: spawn
description: Use when handing work off to a new agent session - spawning a follow-up agent, delegating a task to run in parallel, continuing this work in a fresh session, or writing a handoff prompt for someone else to pick up. Creates a real herdr session with its own pane, agent and git worktree via herdr-draft; NOT for the Agent tool's in-process subagents. Covers the environment contract, choosing the worktree and placement, writing the prompt, and verifying what was actually created. Requires HERDR_ENV=1.
---

# Spawning a herdr session for another agent

You are being asked to hand work to another agent. Do not write a handoff
document and stop. Create the session, put the handoff in it, and tell the
user where it is.

One command does all of it:

```bash
"{{HERDR_DRAFT_BIN}}" create [flags]
```

`"{{HERDR_DRAFT_BIN}}" create --help` is the authority on the flags. This
document is the authority on *which* flags to reach for, what has to be
true before you run it, and what the result actually tells you.

## 1. What this is, and what it is not

A **herdr session** is a pane of its own, running an agent process of its
own, usually in a git worktree of its own. It outlives the conversation
that asked for it: the user can look at it tomorrow, type into it, and
close it when they are done. That is what this skill makes.

It is **not** the Agent tool's subagents. Those run inside your own
process, share your context, and die when the turn ends. If the ask is
"go read these forty files and summarise", that is a subagent and this
skill is the wrong tool. If the ask is "start someone on this", "pick this
up in a fresh session", "run this in parallel while I do the other thing",
or "write the handoff for the next agent" — that is a session, and this is
how to make one.

It is also not the only answer. If the user asked for a handoff *document*
— something to paste into a session they will start later, or somewhere
else, or by hand — then write the file and create nothing. Section 7 says
how to tell the two apart without guessing.

The precondition:

```bash
test "${HERDR_ENV:-}" = 1
```

If that fails you are not inside herdr, nothing below applies, and you
should say so rather than improvise.

Then check that this file is current, because it is a copy printed by the
binary at some point and nothing refreshes it:

```bash
"{{HERDR_DRAFT_BIN}}" skill --check ~/.claude/skills/spawn/SKILL.md
```

Use the path you loaded this skill from if it is not that one; Claude Code
names the skill's base directory when it loads it, and the file is
`SKILL.md` there. Three outcomes:

- **It exits 0 and says `current`.** Carry on; there is nothing to report.
- **It says `stale`.** It also says why, and prints the command that
  regenerates the file. A stale copy can be missing flags, exit codes and
  advice the binary now has, so run `"{{HERDR_DRAFT_BIN}}" create --help`
  and trust it over this file wherever the two disagree. Do not run the
  regenerate command yourself, because it writes into the user's Claude
  configuration. Tell the user the copy is stale and pass that command
  on, in the one question section 7 has you ask, and carry on.
- **It prints a usage message or an error instead.** Then there was no
  verdict: the file could not be read, or the binary is older than this
  copy and does not know `skill --check`. Say so in the same question, and do
  not suggest regenerating, since an older binary would print an older
  skill. Rely on `create --help` as above.

## 2. Export the plugin environment, in the same command

**This is the step that goes wrong.** herdr gives the three
`HERDR_PLUGIN_*` variables only to a plugin it launched itself. Your pane
is not that, so they are either unset, or set and pointing at a *different*
plugin's directories.

```bash
export HERDR_PLUGIN_ID="zvibaratz.draft"
export HERDR_PLUGIN_CONFIG_DIR="$(herdr plugin config-dir zvibaratz.draft)"
export HERDR_PLUGIN_STATE_DIR="${XDG_STATE_HOME:-$HOME/.local/state}/herdr/plugins/zvibaratz.draft"
"{{HERDR_DRAFT_BIN}}" create --title "fix the login redirect loop" --worktree
```

**Run that whole block as one command.** Your shell does not survive
between tool calls — environment variables set in one call are gone by the
next, even though the working directory persists. Exporting in one call and
running the create in the next gets you exactly the failure the exports
exist to prevent, quietly enough that you would report success. Every
example further down is the last line of this block; keep them together.

`HERDR_PLUGIN_ID` is the load-bearing one. It is the only variable that
says *whose* the other two directories are, and without it herdr-draft
refuses to trust them — a directory inherited from another plugin's pane
would otherwise have that plugin's configuration read as this one's. A
missing id and a wrong id are treated identically, on purpose.

**What skipping it costs.** No `config.toml`, no `last-used.json`, no
`projects.json`: no pinned account, no remembered placement for this
project, no Linear key, no configured agent arguments or session options,
no configured timeouts. The session is still made — from built-in defaults, which are
almost certainly not what the user configured.

You are told, on the first line of stderr, but the wording depends on which
variables were wrong, so match on the shared part rather than on a whole
sentence. The line begins `herdr-draft create:` and says it is **resolving
from built-in defaults** or **resolving without your config.toml and
remembered defaults**, then names what to export. If you see it, the
session you just made ignored the user's configuration — say so.

## 3. What the session starts from

By default the new agent works in a **git worktree**: a fresh checkout on
a new branch, in a directory of its own, so it cannot collide with what
you are doing right now.

- `--worktree` / `--no-worktree` choose explicitly. Leave both off and the
  user's own default applies.
- `--title TEXT` names the session: its agent, and the space or tab it
  opens. It is kept to what the form's title row holds: a tab, CR or LF
  becomes a space, other control characters and invalid UTF-8 are
  dropped, and it is cut to 32 runes. One line on stderr gives the title
  used whenever that changes it, so write one plain line that fits. Put
  first the words a person would look the session up by: herdr lists and
  searches sessions by this name, and the cut keeps only its start. `RSNA
  L94 next-available` survives it. `Follow-up on the review comments for
  RSNA L94` is cut to `Follow-up on the review comments`, and what it was
  about is gone.
- `--branch NAME` names the branch. Left off, it is derived from the title.
  With a worktree, a name git cannot use as a branch, or one with
  whitespace at either end, is refused with exit 2 and nothing created. So
  is an empty `--branch`: leave the flag off instead.
- `--base REF` is what the branch is cut from. Left off it resolves like
  every other unset value — usually `HEAD`, which is *your current commit*
  on this machine (on another one it is origin's default branch: see
  section 4), though a repository's own `.herdr-draft.toml` can set a different
  default. Decide it rather than leave it: if you are on a feature branch
  and the new work should start from main, say so with `--base`, and
  section 7 shows the base either way. **A bare branch name is the local branch**, wherever
  it was last left. Nothing is fetched first, and a repository worked only
  through worktrees rarely moves its local `main`. So pass the remote's
  copy, `--base origin/main`, unless the user means their local branch.
  A local base that is behind the branch it tracks, as of the last
  fetch, gets a `herdr-draft create:` line on stderr saying how far behind,
  and is used anyway. `--base HEAD` is your current commit whatever a
  default says, on this machine. With a worktree, a `--base` that names no commit is
  refused with exit 2 and nothing created. A remembered or configured one
  that names no commit is dropped for `HEAD`, with a `herdr-draft create:`
  line on stderr saying so. A branch cut from a remote's (`origin/main`)
  does not track it, so unless `branch.autoSetupMerge` is `always` it
  tracks nothing and the new agent's first push needs `-u` (or
  `push.autoSetupRemote`).
- `--project DIR` is the repository. Left off, it resolves to the working
  directory. That is right inside another session's worktree too. herdr
  requires the new worktree to be created from the repository's primary
  checkout, but its base is still resolved in yours, so `HEAD` is still
  your current commit (for a session on this machine).

**Uncommitted work does not travel.** A worktree is cut from a commit, so
anything you have edited and not committed is invisible to the new agent.
If your tree is dirty and the handoff depends on those edits, offer to
commit them first — do not let the next agent discover the hole.

`--no-worktree` puts the new agent in the same checkout you are in. That
is right for read-only work (a review, a summary, a question about the
code) and wrong for anything that will edit files, because two agents
writing to one checkout is exactly the collision the worktree exists to
prevent.

## 4. Where the pane goes

**With a worktree there is nothing to choose.** A worktree session runs in
the worktree's own space, which herdr's sidebar groups under the
repository's. `--placement` other than `new-space`, and `--workspace`, are
refused with a worktree (exit 2), so leave both off.

Without one (`--no-worktree`), `--placement` decides where the session's
pane lands.

| value | where it lands | when it is right |
|---|---|---|
| `tab-in` | a new tab in the workspace already holding the project's checkout | the default whenever the repository has a space open: work that belongs with the repo, not beside you |
| `new-space` | a new top-level workspace | long-running, independent work the user will come back to, in a repository with no space open |
| `tab-here` | a new tab in your workspace | related work they want beside this one |
| `split-here` | a split beside your pane | short work they want to watch |

`tab-here` and `split-here` mean *your* workspace, read from the
`HERDR_WORKSPACE_ID` / `HERDR_TAB_ID` / `HERDR_PANE_ID` that herdr sets in
every pane. `new-space` and `tab-in` need none of them.

**A `--no-worktree` session also loses the grouping.** The sidebar groups a
space under a repository from worktree metadata herdr keeps on the space
itself — in `herdr workspace list` it is a `worktree` block naming the
repo. A session without a worktree has none, so a space of its own is a
bare top-level space, sitting outside the repository whose code it is
working in, and no `--placement` value puts it back. What it can do is join
a space that already has that metadata: the grouping belongs to the
workspace, so a tab in the repository's own space is grouped with it. That
is the difference between `tab-in` and `new-space` here, and it is not
visible in the table above.

**Leave `--placement` off unless you mean it.** With nothing passed and no
worktree, `create` picks `tab-in` when `herdr workspace list` already shows a
workspace on the project's checkout, and `new-space` when it does not — so
the repository's own space collects its sessions as tabs instead of a new
top-level space appearing per task. Pass `--placement new-space` to insist
on a space of its own — and without a worktree that is the choice above, a
space with no repository over it. Sibling sessions that have both are no
guide: they got the space and the grouping from the worktree, and one
without the other is what this flag is offering.

**Any other existing workspace can be named outright:** `--workspace <id>`
(ids from `herdr workspace list`) puts the tab in that workspace and implies
`tab-in`. A script running in one space can therefore start a session in
another without pretending to be a pane there.

### Which machine

A session can run on another herdr machine, such as a work server, rather
than on this one. **Leave `--machine` off unless the task needs a
particular machine.** The user's `config.toml` already maps their projects
to machines (`[machine.paths]`), so a project that belongs on a server
opens there, and everything else stays here. `--dry-run --json` shows
which: its `machine` object names it, and `provenance.machine` says
whether a rule chose it.

Pass `--machine local` when the session needs **this** machine:

- it drives the browser here (claude-in-chrome, or any browser tool);
- it talks to a device plugged in here (adb, USB).

`--machine` accepts `local` and the machines the user's configuration
names, and nothing else: a saved machine they never configured is refused
(exit 2), deliberately. Do not go looking for others.

A session on another machine differs from a local one in four ways, so
plan the handoff for them:

- **It sees only what is pushed.** Its worktree is cut on that machine,
  after a fetch there, from an `origin/` branch: `--base` is mapped to
  `origin/<name>` when origin has the branch, and refused when it has
  not, so push first. A lane's unpushed commits are not there. And an
  unset `--base`, or `HEAD`, is origin's default branch there, not your
  current commit: to continue from your own work, push your branch and
  pass `--base origin/<your-branch>`.
- **It opens in a new space there.** `tab-here`, `split-here`, `tab-in`
  and `--workspace` are refused with another machine (exit 2).
- **It uses that machine's own login.** There is no `--account` there
  (section 5).
- **Its pane is on that machine.** herdr's sidebar lists it under the
  machine's name. A dialog it stops on, Claude's trust prompt for a new
  worktree included, is answered there.

## 5. Agent, account and session options

- `--agent KIND` picks which agent to start — `claude`, or whatever else
  the user has configured. Left off, their default applies. Leave it off
  unless they asked for another.
- `--account NAME` pins a clauth account, and applies to `claude` only.
  Left off, or given as `active`, whatever account is active is used. A
  session on another machine (section 4) uses that machine's own login:
  `--account` is refused there (exit 2), the user's default account does
  not apply, and the launch probe below is about this machine, so skip it.
- `--account auto` asks the user's configured account picker to choose one
  for this project. It is a real call with real consequences: a picker
  that hands out accounts from a pool **spends one** when it runs. Do not
  pass it speculatively, and do not pass it at all unless the user has a
  picker configured — without one it is a usage error, not a quiet
  fallback.

**An account that resolves is not an account that can launch.** What a dry
run settles is that the account exists, that clauth does not report its
credential dead, and how full its usage windows are. Two refusals are none
of those, and both were observed with every one of them clean:

- A **monthly spend cap is not a usage window.** `account_usage` reports
  the windows and nothing else, and `clauth status --json` — where it gets
  them — exposes nothing else either, so an account under 20% on every
  window can still be over its cap. The session is created and the prompt
  delivered, and the agent then sits on a dialog saying `You've hit your
  monthly spend limit`. Section 7's quota machinery reads the windows, so
  it stays silent about this; nothing before section 8's pane read can see
  it.
- The launch can be **refused by whatever stands in for the launcher in
  the pane's shell.** `create` types the launch line into the new pane and
  that pane's own shell resolves `clauth`, so a function or alias in front
  of it decides whether the launch happens (the same shell resolution
  sections 7 and 8 note for `[clauth] launcher` and `agent_args`). A
  refusal there starts no agent, so nothing fails until the detection step
  gives up — thirty seconds by default, longer where `[timeouts]
  detection_ms` says so — with exit 1, whatever the placement had already
  opened, and the reason only on the pane. A gate like this may refuse one
  account or every account. The one observed refuses every account: while
  a configuration file the user's shell reads is broken, it prints
  `clauth: refused — the tenants file cannot be trusted, and no launch
  proceeds until it can.` for any account, its credential healthy and its
  windows clean.

**So probe a launch you have not seen succeed** — before the first create
of a session, and before one that pins an account or a launcher you have
not launched with yet. It starts nothing persistent and spends no quota:

```sh
clauth start <account> -- --version
```

Either it prints a version, or it prints the refusal.

**Run it bare.** A gate like this lives in the shell, so `command clauth`,
`env clauth`, a `sh -c`, a `timeout` — any wrapper in front of it — reaches
the binary directly and answers "fine" for a launch the pane will refuse.
Measured: the same account, refused when the name is typed and allowed
under six different wrappers.

**If it refused, you are done** — that is the real answer, and nothing you
pass to `create` changes it. Read what the refusal names. One that names
the account rules out that account. One that names no account, like the
one above, rules out every account, so another account is not an option
to offer: report the refusal as printed, and leave the fix to the user. Do
not reach for a wrapper to get past it either. That runs the launch
anyway, which is the user's decision to make, not yours to make for them
by probing.

**If it printed a version, ask your shell what `clauth` is**, because a
shell that never loaded the gate reaches the binary just as a wrapper
does, and the two answers look identical:

```sh
type clauth
```

- **A shell function or an alias** — your shell has the gate, the probe
  went through it, and the version is its real answer.
- **A path to the binary** — your shell has no gate, so the version proves
  only that the binary runs, and about the pane you have learnt nothing.
  Say *unknown* rather than reporting the launch clear: the pane the
  session opens runs the user's own interactive shell, which is not
  necessarily the one you are in.

**Probe the launcher the session will actually use.** The command above is
the default. A `[clauth] launcher` in `config.toml` replaces it, and
`[clauth] launch = "wrapper"` runs `claude` under a `CLAUDE_CONFIG_DIR`
instead — and a refusal can sit in front of either. Nothing in the dry
run's output names the launcher, so if the user has configured one, probe
that spelling rather than this one, and ask `type` about its first word.

If the user has not said anything about accounts, pass neither flag. Show
which account the session will run under anyway (section 7): it is the
account the session is billed to. Offering an account they did not ask
for belongs to section 7's usage rule, and even there it is an option
they pick, never a swap you make; they may always answer with one of
their own.

`claude` also takes three session options, each one flag:

- `--model NAME` — an alias (`fable`, `opus`, `sonnet`, `haiku`) or a full
  model id such as `claude-opus-5[1m]`, quoted for the shell.
- `--effort LEVEL` — `low`, `medium`, `high`, `xhigh` or `max`.
- `--permission-mode MODE` — `manual`, `plan`, `acceptEdits` or `auto`.

**Choose all three for the task, and pass them, unless the user named
them.** Left off, each comes from the user's `[agents.options]`, else from
whatever their `[agents.extra_args]` passes, else from claude's own
settings. That is a configuration chosen for no task in particular, and
nobody sees it before the session starts. It is how a one-line wording fix
ends up on the largest model at the highest effort. If the user tells you
to use their defaults, pass none of the three, and show what the defaults
resolve to (section 7).

`inherit` sends no flag of its own, which clears a configured
`[agents.options]` default for this one session. `[agents.extra_args]` can
still pass the flag.

**Model and effort follow the shape of the task:**

| the task | model | effort |
|---|---|---|
| mechanical and fully specified: a wording fix, a rename, a patch someone already wrote | `sonnet` | `low` or `medium` |
| routine, with a clear spec: a bug whose cause is known, a test to add, a feature that copies an existing pattern | `sonnet`, or `opus` where the repository's conventions are heavy | `medium` or `high` |
| judgement: design, a bug whose cause is unknown, a change across packages, a review | `opus` | `high` or `xhigh` |
| the hardest and longest: open-ended investigation, a long autonomous build, work a previous session failed at | `fable` | `xhigh` or `max` |

Within a row, take the lower effort when the brief spells out the steps,
and the higher when the session has to find them.

Each row down the table is a model that costs more per token, and `fable`
costs the most. Each step up the effort scale spends more tokens every
turn. On a
subscription account that cost comes out of a usage window that the user's
other sessions share, yours included. Judge it per *finished* task: a
session that fails and has to be redone costs more than a stronger first
attempt. So step down only for work that is plainly mechanical, and
between two neighbouring rows of real engineering, take the higher. If the
user has said quota is tight, take the lower, and say what you would have
picked otherwise. Of the two ways to take the lower, step the effort down
before taking a row up this table: a row up changes what the session can
do, which is what risks the redo above. Section 7 says what to do when a
usage window is what makes quota tight. The first dry run's
`account_usage` says how full the session's account is (section 7). A window there at or above 95%
counts as tight too, when it limits the model you would pick — except one
with no model in its label sitting at 100%, where nothing cheaper helps
and section 7 says what to offer instead. `haiku` is the smallest
model, and a session that has to
learn a repository's conventions before it can start is rarely small
enough for it.

**Keep the user's own model id.** When the family you chose is the one
their default already names, pass the id the first dry run reports for it
(section 7), quoted: `--model 'claude-opus-5[1m]'` rather than
`--model opus`. An id can carry a variant that the alias does not. Unquoted,
the shell reads the brackets as a file pattern: zsh refuses the whole
command, and bash can put a file's name in its place.

**Permission mode follows who decides first:**

- `plan` when the first decisions are the user's: a brief that asks for a
  proposal, an issue that lists decisions for them to make, anything whose
  right first deliverable is a plan. Leaving plan mode needs the user, so
  `plan` is always allowed.
- `auto` for implementation in the session's own worktree, where the work
  is specified and the worktree limits the damage. It lets the agent act
  without asking, running the repository's tests included. `acceptEdits`
  lets it edit files without asking but still asks before it runs a
  command, so pick it only when the user will be at the pane to answer.
  The ceiling below applies to both.
- `plan` or `manual` for read-only work, which covers every
  `--no-worktree` session (section 3).

**Never pass a more permissive `--permission-mode` than the one you are
running under.** `plan` and `manual` are always allowed. `acceptEdits` is
allowed only when you run under `acceptEdits` or `auto`, and `auto` only
when you run under `auto`. If nothing in your own context says which mode
you are in, assume `manual`. `acceptEdits` lets the new agent edit without
asking, and `auto` lets it act without asking, so an agent that is itself
asking for permission has no business handing a worker more than that. The
two modes that skip asking altogether are not accepted here at all.

These options are claude's. When the session's agent is another kind,
passing one is refused with exit 2 rather than quietly ignored. The dry
run's `agent_kind` says which kind it is, whether or not you passed
`--agent`. Then leave the options off, and say in the confirmation that the
session runs on that agent's own settings.

## 6. Write the prompt

`--prompt` is the first thing the new agent is told. `--prompt -` reads it
from stdin, which is how anything longer than a sentence gets in.

For a sentence or two, a **quoted** heredoc — `<<'EOF'`, not `<<EOF`, so
that a `$`, a backtick or a quote in the text reaches the agent instead of
being expanded by your own shell:

```bash
# with section 2's three exports above it, in the same command
"{{HERDR_DRAFT_BIN}}" create --title "triage the flaky CI job" --no-worktree --placement split-here --prompt - <<'EOF'
Look at the last three failures of the nightly job on main and tell me
whether they share a cause.
EOF
```

For a real handoff, **write it to a durable file first and pipe that in**:

```bash
# with section 2's three exports above it, in the same command
"{{HERDR_DRAFT_BIN}}" create --title "fix the login redirect loop" --worktree --base origin/main --prompt - < ~/handoffs/login-redirect.md
```

Two reasons, both practical: the user can read the brief before the
session exists, and if the create fails the brief is still on disk instead
of only in a shell history.

A handoff prompt earns its length by answering four things the next agent
cannot find out on its own:

1. **What has already been done**, and where — the branch, the commits, the
   files.
2. **Where to start.** One concrete first action, not a goal.
3. **What "finished" means here** — the repository's own gate. If
   `CLAUDE.md` or a `justfile` names one, quote it.
4. **What not to touch.** Files another session owns, work in flight,
   anything mid-review.

`--issue ID` seeds the title, branch and prompt from a Linear issue, if
the user has Linear configured and the work has an issue. It is a
starting point for the prompt, not a substitute for the four things above.
The issue's title is cleaned and cut like any other. The prompt it seeds
is not cut.

`--reap` ends the prompt with an instruction to mark the new pane ready
for **pane-reaper**, which closes it once the agent has saved its work and
gone idle. Pass it only when the user runs pane-reaper, and only for a
worker nobody will steer afterwards — never for an orchestrator or a
`/loop` session, which must not close themselves. It adds nothing to an
empty prompt or a slash command. `--no-reap` turns it off where the user's
configuration turned it on. With neither, that configuration decides, and
the first dry run's `mark_ready` says which way it went (section 7; absent means
off). When that is
`true` for a session someone will steer, pass `--no-reap`. Every
`plan`-mode session is one: it stops to wait for the user's approval.

`--worker` says the new session reports to **you**: you will read what it
produces and pass on what matters, and the user is not expected to open
it. Once the session is up, the command the user configured as
`[worker] mark_cmd` is run to record that. What a mark changes is that
command's business. Usually the session's questions stop counting as
waiting on the user, and it leaves their list of sessions to attend to.

Pass it for a session you will read yourself: one lane of several you are
running, a reviewer whose findings you will relay, a task whose result
comes back to you. Leave it off for a session the user will talk to: a
handoff that continues their own conversation, and every `plan`-mode
session, which stops to wait for their approval. Passing it is a promise
that it will be read, by you or by whoever takes over from you: a marked
session whose lead has stopped reading is one nobody answers. So when you
hand over to a successor while your workers still run, name each worker's
pane, and your own, in the handoff, and tell the successor they are its
workers now. The user's setup may have a command that moves the marks;
it is not herdr-draft's. The successor itself is no worker of yours: leave
`--worker` off when you spawn it.

It is refused, with exit 2 and nothing created, when the user has no
`[worker] mark_cmd`, when you are not in a herdr pane, and for a session
on another machine (section 4). The first dry run refuses the same way
(section 7). When it does so for want of a `[worker] mark_cmd`, the user
has not set one up: drop the flag and carry on. That is their setup, not
a failure to report. The exception is a refusal saying their config.toml
was not read. That is section 2's exports missing, and the user may well
have a mark command: put the exports in the same command and run it
again with the flag.

## 7. Confirm once, then do it

Building the command is your job. Choosing among plausible ones is the
user's. Before running anything, ask **once**, with `AskUserQuestion`.

Before you ask, dry-run the command twice. **The first cannot be folded
into the second.** A flag you pass displaces the default it would have
shown, so a dry run that already carries your choices cannot tell you what
those choices replace. The confirmation then says something about the
user's defaults that nobody read. (When you will pass none of those flags,
because the user said to use their defaults or the agent is not `claude`,
the first run is already the command you will offer, and it is enough.)

**1. Dry-run it without the option flags.** Add `--dry-run --json` to the
command you mean to offer, leave `--model`, `--effort`,
`--permission-mode`, `--reap` and `--no-reap` off, and keep the same
`--prompt`:

```bash
# with section 2's three exports above it, in the same command
"{{HERDR_DRAFT_BIN}}" create --title "fix the login redirect loop" --worktree --base origin/main --prompt - --dry-run --json < ~/handoffs/login-redirect.md
```

A dry run resolves and checks everything a create would, reports what it
would create, and stops. Nothing is created or remembered, and
`--account auto` asks the picker without spending a pick, although the
real pick can still come out differently. The exit code is 0 when the
create would go ahead. Otherwise it is 2 or 3, with the reason the real
create would give. Read its stderr too: section 2's warning appears there,
and so does section 3's line about a local base behind its upstream. A dry
run is the cheapest place to catch either. The report is section 8's
`--json` object, with `dry_run` true and no ids. What you read from it:

- `launch_options`: what each session option would be without your
  flags, from the user's `[agents.options]` or from whatever
  `[agents.extra_args]` passes. `provenance` names the source under
  `option.model` and its siblings: `config.toml`, `extra_args`, or
  `built-in` for neither, which leaves the option to claude's own
  settings. These are the defaults your choice replaces.
- `agent_args`: the whole argument list this command would pass after the
  agent's command. Any of the three option flags that will be passed is in
  it with its value, whether you chose it or a default did. Anything else
  came from `[agents.extra_args]` and reaches the agent whatever the
  options say, and one of those arguments can override the permission
  mode. Absent means no arguments. A pinned account's `[clauth] launcher`,
  or a shell function standing in for the agent's command, can still add
  arguments of its own or drop these, and nothing here shows that.
- `account`, `agent_kind`, `mark_ready` (absent means off), and either
  `branch` and `base` or `placement`: the values the command line leaves
  to the defaults.
- `worker`, when you passed `--worker`: its `lead_pane_id` is the pane the
  session would report to, which is yours. Nothing is marked by a dry run.
- `account_usage`: how full the account the session would bill is. The
  account is under `profile`, and each of its usage `windows` has a
  `label`, a `utilization_pct` and, when one is scheduled, a `resets_at`.
  With nothing pinned (`account` absent), `profile` is the account clauth
  has active now, which clauth can switch before the session starts, so
  call it the active account rather than promising the name. For
  `--account auto` it is the dry pick's, and the real pick can differ.
  Absent means herdr-draft could not say: the usage is unknown, not known
  to have room, and with nothing pinned so is the account's name. When
  that is because clauth failed, stderr has a `herdr-draft create:` line
  naming clauth, which is not section 2's warning. **It covers those
  windows and nothing else.** A monthly spend cap is invisible to it —
  clauth reads one from the usage API but does not put it in the status
  feed this comes from — and so is a launcher that will refuse the account
  outright (section 5). A clean reading here is not a promise the session
  will start; do not offer it to the user as one.

**2. Choose the three options** (section 5). If the first dry run's
`agent_kind` is not `claude`, pass none of them.

**3. Dry-run the command you would run first again,** now with its option
flags and any `--reap` or `--no-reap`. Then the line the user approves has
been checked too. Its `launch_options` should read back what you chose.
Apart from the three option flags and their values, its `agent_args`
should hold what the first run's held. The option flags move to the end of
the list, and that is not a change.

**Then ask.** Put the command you would run first, and beside it the two
nearest alternatives. Let them vary the choice you are least sure of. That
is often the model or the effort. Otherwise it is the worktree answer, or,
for a session without a worktree, the placement. For each option:

- in its **preview**, the exact `create` line, with all three option
  flags. Section 2's exports are the same in every option, so say that
  once, in the question, instead of repeating them. Under the line, put
  what it resolves to that it does not state: the account, the branch and
  base (or the placement), whether the session will reap itself, and every
  argument in `agent_args` other than the three option flags and their
  values, word for word.
- in its **description**, one line of reason for the options, such as
  `sonnet` at `medium` because the brief spells out the change, and the
  default each choice replaces where the two differ.

If one of those other arguments changes how the agent asks for
permission, or widens where it may act without asking (a directory outside
its worktree, say), say so in the question itself. Do not describe the
session by its `--permission-mode` alone, since such an argument can
override it. Show it rather than refusing to create: section 5's ceiling
binds the flags you pass, not the user's own configuration, and seeing it
before they approve is the point. No flag drops one of those arguments for
a single session, so the user's choices are to create the session as it
stands, or to create nothing while they change `[agents.extra_args]`.

**If a window in `account_usage` is at or above 95%** and limits the model
you would pick, say so in the question: which window, how full, and when
it resets. A window whose label names a model, such as `7d fable`, limits
that model only. One without a model in its label, such as `7d`, limits
every model. 95% is where the popup marks an account rate limited. With
nothing pinned it is also where clauth's auto-switch can move the active
account elsewhere before the session starts, so say that the session may
bill another account.

What to offer depends on which window it is, and on what is left of it.

**A window whose label names a model** is escaped by not picking that
model, however full it is. Put the configuration that avoids it first —
for `7d fable`, any row above it — and what you would have picked
otherwise beside it.

**A window with no model in its label** caps every model, so a cheaper
configuration only spends what is left of it more slowly; it does not
raise the cap. While there is room, section 5 has already taken the lower
for you: put that cheaper configuration first, and what you would have
picked otherwise beside it, so the user sees what the quota costs.

Step the effort down before taking a row up the table, for the reason
section 5 gives, and keep that step inside the row's own two efforts: a
judgement task at `medium` is a configuration the table does not offer.
Take the row up only when it names a smaller model for the task — which
its own conditional decides, where it has one. Read that conditional
against the repository the session will run in: where its conventions are
heavy the routine row reads `opus`, not `sonnet`, and the row up buys
nothing.

Some configurations have neither move. The mechanical row at `low` is
already the cheapest the table offers, `haiku` is in no row of it, and
the judgement row at `high` has only the row up. Say so rather than
inventing a move, and offer the answers a window has instead: another
account, or waiting for the reset. When the user named the model and the
effort themselves, they are not yours to take lower either — say what the
window will cost and let them choose. At 100% there
is nothing left to spend more slowly and section 5's step down is off:
keep the configuration the task deserves, and change what can change. The
two answers that do are another account and waiting for the reset. Offer
both, and beside them the account the user asked for — or, when they
asked for none, this one anyway, saying it will hit the cap. Waiting
creates nothing now, since `create` cannot schedule it.

`clauth status --json` lists the accounts and their windows, so you can
see which ones have room; a dry run naming one reports the same windows
for that account, and neither spends anything. Neither settles whether an
account can launch here, though — section 5's probe is what does, and an
account you are about to offer in place of the user's is exactly the one
worth probing first. A candidate whose
`account_usage` comes back absent is unknown rather than free, so leave
it off the list. An account whose credential clauth reports dead — the
word is `broken` — is refused with exit 2, which makes it not a candidate
rather than a failure worth reporting. That is the only auth state that
does it. `expired` is a token between refreshes and the launch heals it,
and any other word clauth reports is marked in the popup and refused
nowhere, so those accounts are ordinary candidates and their windows are
what decide. When you offer accounts, name each one's spent windows even
where they cap a model you did not pick: an account that cannot run
`fable` at all is a different kind of candidate. Never swap an account in
silently: whatever the user asked for stays on the list, and they may
always answer with one of their own (section 5).

A label is not reviewable. A command, and what it resolves to, is.

**Offer "write the brief to a file and create nothing" as one of the
options whenever the user's own words asked for a document** — "write a
handoff", "draft a prompt I can paste", "write this up for the next
session". They may want the file and no session, and putting it on the
list is the only way to find out without guessing. Show the path you would
write.

Then honour whichever they pick. Do not ask again, and do not ask a second
question about a flag they did not raise. If they already gave you all of
it ("split it beside me, no worktree, sonnet in plan mode"), they have
answered, and there is no question to ask. The dry run is still yours to
make, with `--dry-run --json`. Once is enough: they chose every option, so
there is no default of theirs to show. If its `agent_args` holds anything
besides the three option flags and their values, they have not seen it,
and it can override what they asked for. Tell them what it is and ask
before you create, with the two choices above.

## 8. Read the result

**The exit code is a report about the command, not about the agent.**

| exit | meaning | what to do |
|---|---|---|
| 0 | created | report where it is |
| 1 | the plan started and failed | part of the session may exist — a space, or only some of a worktree: its branch, its checkout; look at it before retrying |
| 2 | bad usage, or a request that cannot be resolved — including a branch or title already in use, a branch name git cannot use, and a pinned account whose credential clauth reports dead (`broken`) | fix the command and re-run |
| 3 | herdr is unreachable, found before anything started — or the machine the session was going to, whose own words the line quotes | nothing was created. For a machine, report the line: an expired login to it is the user's to renew, and `--machine local` starts the session here only if the user wants it here |
| 4 | the plan started, and its first step failed before making anything | nothing exists and there is nothing to clean up; the error says why the step failed, so report it, or re-run once it is dealt with |
| 5 | a question the command asked did not answer in time — including the probe of another machine | nothing was created and nothing in the command would change it; the line names which question. A stalled mount answers a retry exactly as it answered the first time, so report it; something outside — Linear, or a credential helper — may answer the next time, so one retry is reasonable |

`--json` prints one object instead of a human line, and is the right
choice whenever you are going to act on the result. Note that on exit 2,
exit 3 and exit 5 it prints **nothing** on stdout, so a pipe into `jq` gets
empty input — read the exit status before you read the JSON. On exit 4 it
prints the object with `ok: false`, `failed_step` and `error`, and no ids
at all.

**Exit 5 is the one that is not yours to fix.** Every question the command
asks git — does this directory exist, is it a repository, does this branch
already exist — gives up after thirty seconds rather than waiting for good,
and so do the two it asks outside the machine: the command that resolves
your Linear API key, after sixty, and the Linear fetch behind `--issue`,
after thirty. Without those a create on a stalled network mount, or behind
a proxy that accepts the connection and never answers, sat there with no
output and no exit code while you waited for it. Nothing was created,
either way.

**Read the line before you decide what to do,** because the two kinds want
opposite things. A stalled mount will answer a retry exactly as it answered
the first one, so report which check timed out and leave the mount to
whoever owns it. Something outside — Linear not answering, or a credential
helper waiting on an approval nobody gave — may well answer next time, so
one retry is reasonable before you escalate. Re-running with a *different
flag* helps in neither case.

**A failure at the detection step is not a slow agent.** `waiting for
agent detection ... timed out` says no agent ever appeared in that pane,
and the ordinary reason is that the launch line never ran — the pane's
shell refused it (section 5). It is exit 1, so under the default
`--on-failure keep` whatever the placement opened is still there: with a
worktree, a space and its checkout and branch; with `new-space`, a bare
top-level workspace; with `tab-in` or `tab-here`, a tab in a workspace
that already existed; with `split-here`, a pane beside yours. Read the
`--json` ids rather than assuming a workspace is yours to clean up — and
if you passed `--on-failure clean`, read the clean's own fields instead,
since it may have removed them. The error quotes
the last lines of the pane, so read it before anything else, and read the
pane itself **by pane**, not by agent:

```bash
herdr pane read w12:p3 --source detection --format text
# a session on another machine (--json has machine.id):
herdr --machine <machine.id> pane read w12:p3 --source detection --format text
```

The `herdr agent read` at the end of this section resolves its target
through herdr's agent registry, so on this pane — the one whose whole
problem is that no agent started — it answers "agent_not_found" and tells
you nothing. That is the one case the two commands are not
interchangeable. Re-running the create gets the same refusal, so whatever
it names has to be fixed first — by the user, when it is their shell's
configuration. If it names an account, say which one, because the user's
next create will pick the same one by default; if it names none, no other
account launches either (section 5).

**Check `launch_options` and `agent_args` against what the user
approved.** `launch_options` is what the agent was started with for each
session option: the flags you passed, and whatever `[agents.extra_args]`
passed for the ones you did not. `provenance` says where each value came
from. `agent_args` is the whole list, the other arguments included. If
either differs from the confirmation, tell the user. Both are what this
command passed after the agent's command: the pane's shell resolves that
command, so a function standing in for it, or a `[clauth] launcher` for a
pinned account, can still change what arrives.

**If you passed `--worker`, read `worker`.** `marked` true means the
user's mark command recorded the session under `lead_pane_id`. `marked`
false means the session was created and is **not a worker**: the command's
own words are under `mark_error`, and on stderr. The exit code is 0 either
way, because the session exists. Until it is marked its questions are the
user's to answer, not yours, so say so in your report. Do not go on as if
the session were yours alone. A create that failed is never marked, even
when the session was kept and its agent turns out to be working: `worker`
is then absent, and that session is not a worker either.

**On another machine, the ids are that machine's.** When `--json` carries
`machine.id`, the session's workspace, tab and pane ids belong to that
machine's herdr server, and the same ids on this machine name some other
session's panes. Every herdr command about it therefore starts `herdr
--machine <machine.id>`: reading its pane, reading its agent, and resending
an unsent prompt with `herdr --machine <machine.id> agent prompt <pane_id>
"<unsent_prompt>"`. Never send one of these ids to this machine's herdr.

**The ids name the agent, not the space.** `workspace_id`, `tab_id` and
`pane_id` are where the agent actually is, which is what you address next.
`space_workspace_id`, `space_tab_id` and `space_pane_id` are the space the
run established. They differ only when herdr answered with a workspace
that was already open for the checkout, and the agent was given a fresh
tab in it.

**`prompt_status` is the field that matters**, and it has three values, not
two. Each is a statement about what you *know*, so act on the last column
rather than reasoning backwards from what you assume went wrong:

| value | what it tells you | what to do |
|---|---|---|
| `sent` | the prompt reached the agent | nothing |
| `unsent` | herdr never accepted the text — which is not the same as the pane being ready for it | **read the pane first**, then resend `unsent_prompt` |
| `unconfirmed` | delivery is **unknown**; it may have arrived in full | **read the pane. Never resend.** The text is under `unconfirmed_prompt` |

`unsent` is not permission to resend blind. It covers two shapes, and
only one of them is the simple one:

- **a guard refused to send**, because the pane was showing a blocking
  dialog or had not finished painting. Resending types your prompt into
  that dialog, where the trailing Enter answers whichever option is
  highlighted.
- **the run stopped before the prompt step**, so nothing was typed. Here
  there may be no pane to read at all, if it failed before one was made.

So read the pane, clear whatever it is showing or hand that to the user,
and only then resend. If there is no pane, there is nothing to clear and
the text is simply yours to reuse.

`unconfirmed` is not a failure. It means nothing observed confirms delivery
and nothing observed rules it out. Resending on that is how an agent that
is already working gets its instructions twice — and note that the text may
have gone out **more than once** already, so a pane showing two copies of
the prompt is a thing this status covers rather than a second bug to chase.

`unconfirmed` also covers a send that went out and was not seen to land: a
dialog on the screen with none of the prompt on it, whose highlighted option
the prompt's Enter may have chosen, or an agent that stopped answering
straight after the send, most likely because it exited. Read the pane and
hand it to the user. Do not resend on the strength of a screen that looks
empty.

It also covers a prompt left in the agent's input box. A stall can leave
the typed text there with its Enter not acted on, and herdr-draft then
presses Enter on it once. If the agent still does not react, the text is
most likely still in the box, unsubmitted. If the pane shows it there,
`herdr pane send-keys <pane_id> Enter` submits it. Pasting it would put a
second copy behind the first, and the agent would get both in one message.

It also covers a stall while the agent showed something other than its
input box, such as a dialog or an error. herdr-draft does not type the
prompt again then: the agent may be holding the first copy behind what it
shows. Read the pane. Once its input box is back, if the prompt is in it,
`herdr pane send-keys <pane_id> Enter` submits it.

It also covers a stall that left more in the input box than the screen
shows, when what the screen shows is not the prompt's end. A long prompt
scrolls the box, and herdr-draft presses Enter on one that shows the
prompt's end. When it does not, the box may hold only part of the prompt,
so herdr-draft presses nothing and types nothing. Read the pane. Press
Enter there only if you can see that the box holds the whole prompt;
otherwise hand it to the user.

And it covers herdr failing the send itself, with its code
"agent_prompt_failed" in `error`. herdr gives that code both when it typed
nothing and when the pane failed partway through the text, so the input box
may hold part of the prompt, unsubmitted. The likeliest cause is the pane
closing, so there may be nothing left to read: if the pane is gone, tell the
user and let them decide where the text goes. If it is there, read it before
anything else.

`--on-failure keep` is the default and is the right one for you: a
half-built session a human can open and look at is worth more than a tidy
machine. Passing `--on-failure clean` does not override that for an
`unconfirmed` prompt — the clean is refused at failure time and the session
kept, with the reason under `clean_refused`.

If you do clean a worktree session and mean to retry, read the branch
fields. `deleted_branch` names the branch the clean deleted, and the same
title can be run again. `kept_branch` names one it left in place, with the
reason in `kept_branch_reason`: nothing showed this run made it, or it
holds a commit nothing else does, or git would not delete it. The clean
still happened, but the same title is refused with exit 2 until you pass
`--branch` with a new name. Do not delete a kept branch to get past that
without reading the reason: one that holds a commit holds work.

**Finish by looking at the pane**, not by trusting the exit status:

```bash
herdr agent read w12:p3 --source detection --format text
# a session on another machine:
herdr --machine <machine.id> agent read w12:p3 --source detection --format text
```

A launch that reported success can still be sitting on a first-run trust
dialog, a login chooser, a permission prompt, or a spend-limit dialog —
the agent asking a question nobody is there to answer. If it is, tell the
user which pane and what it is asking. That, and the pane id, is the whole
report the user needs from you.

The spend dialog is the one to know by sight, because everything before
this point reports success:

```
You've hit your monthly spend limit · your weekly limit resets <date>
What do you want to do?
  > Adjust monthly spend limit: Unlimited
    Wait for limit to reset
```

`prompt_status` is `sent` and it is true — the prompt reached the agent
and the agent cannot act on it. The highlighted option raises the user's
spending, and an Enter into that pane chooses it, so this is a screen to
hand over and not one to clear. It is not `account_usage`'s to predict
(section 5).

## Precedence over herdr's own skill

herdr's skill says to default to a sibling pane in the current tab and the
current directory, and not to make a workspace, tab or worktree unless
asked. That is right for the case it is about: putting a command or an
agent into the space you are already in.

**When the ask is "hand this work to another agent", this skill wins.** A
handoff is the case where a worktree and a topology of its own are the
point, not an unrequested flourish.

Two things stay with herdr's rule. `herdr agent start` by hand is still
correct for a pane that already exists. And an explicit request for a
sibling pane in the current directory is honoured as asked — either
through herdr's own skill, or through this one with `--no-worktree
--placement split-here`, which builds the same topology.

---

Generated from herdr-draft {{VERSION}}, skill {{DIGEST}}. The skill value
is the first twelve hex digits of a sha256 of this document's source, taken before the binary path and the
version were filled in, so it changes whenever the text does, even within
one version. `"{{HERDR_DRAFT_BIN}}" skill --check <this file>` is the
check that decides: it compares the whole file with what the binary would
print, including the binary path written into it, and exits 0 only when
they match. `"{{HERDR_DRAFT_BIN}}" version` prints the same two values, if
you would rather compare by eye; if either differs, this file is stale. To
regenerate it where it is usually installed (use the path you loaded it
from if it is elsewhere):

```bash
mkdir -p ~/.claude/skills/spawn
"{{HERDR_DRAFT_BIN}}" skill > ~/.claude/skills/spawn/SKILL.md
```

The path above is this machine's. Reinstalling or upgrading the plugin can
move the binary, which is why the file is regenerated rather than copied.
