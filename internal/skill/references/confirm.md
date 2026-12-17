# Spawn skill reference: the prompt, the dry run and the question

The detail behind sections 6 and 7 of the spawn skill. The skill holds the rules; this
holds the reasons and the rare cases. Section numbers are the skill's.

## 6. Write the prompt

`--prompt` is the first thing the new agent is told. `--prompt -` reads it
from stdin. However short it is, **write it to a durable file first and
pipe that in**, and never type it on the command line or in a heredoc: a
`$`, a backtick or a quote in the text is then your own shell's to expand,
and what reaches the agent is not what you wrote.

```bash
# with section 2's three exports above it, in the same command
"{{HERDR_DRAFT_BIN}}" create --title "fix the login redirect loop" --worktree --base origin/main --prompt - < ~/handoffs/login-redirect.md
```

Two reasons, both practical: the user can read the brief before the
session exists, and if the create fails the brief is still on disk instead
of only in a shell history.

**Write it before the first dry run and before any question.** The dry run
takes the same `--prompt`, and a question can then name a file the user can
open. If they choose "write the brief to a file and create nothing", it is
already written: leave it there and say where it is. Put it in the
directory the user's own instructions name for handoffs, or in
`~/handoffs/` when they name none. Never in a temporary directory or your
session's scratchpad, which do not outlive you.

A handoff prompt earns its length by answering four things the next agent
cannot find out on its own:

1. **What has already been done**, and where — the branch, the commits, the
   files.
2. **Where to start.** One concrete first action, not a goal.
3. **What "finished" means here** — the repository's own gate. If
   `CLAUDE.md` or a `justfile` names one, quote it. Say too whether the
   agent may push and open a pull request: what the user or the repository's
   rules allow. When neither says, it commits and stops, and the push is the
   user's to ask for, which is why such a session is not one to `--reap`.
4. **What not to touch.** Files another session owns, work in flight,
   anything mid-review.

**A file you were handed may not be a brief.** Read it before you pipe it
in. When it answers all four, it goes in as it is. A spec seldom does: it
says what to build, not where to start or what is already done. When
anything is missing, do not edit the file, because somebody else wrote it
and may be using it. Write a brief of your own that:

- gives the file's absolute path and says to read it first (for a session
  on another machine, which cannot open that path, copy its text in);
- adds only what it misses. Most of that you can look up: the gate in
  `CLAUDE.md` or the `justfile`, the branches in git, the work in flight in
  `herdr agent list`. Ask the user only for what nobody else knows;
- says whether the agent may push, as the third thing does. "Run the gate
  before every push" is a rule about the gate, not leave to push.

When the file names something to build on that the repository does not
have, that is a doubt about the task: ask before you create. Any other gap
you notice goes in your brief, not in a question. Say in your report what
you added and where your brief is.

`--issue ID` seeds the title, branch and prompt from a Linear issue, if
the user has Linear configured and the work has an issue. It is a
starting point for the prompt, not a substitute for the four things above.
The issue's title is cleaned and cut like any other. The prompt it seeds
is not cut.

`--reap` ends the prompt with an instruction to mark the new pane ready
for **pane-reaper**, which closes it once the agent has saved its work and
gone idle. Pass it when both of these hold, and leave it off otherwise:

- **The user runs pane-reaper.** `herdr plugin list` has a line that starts
  `- pane-reaper` and says `enabled`. For a session on another machine it
  must be enabled there: if you cannot tell, leave the flag off.
- **Nobody will write to the session after its first prompt.** Reading is
  not steering. Neither is approving its plan, once. A worker whose result
  you read from a file, a branch or a pull request qualifies, with or
  without `--worker`, and its brief must say where to save that result,
  because the pane will be gone. A session whose answer stays in its pane
  does not qualify, nor does one that waits for a review or a reply (a work
  board's row is the exception, below), nor one that leaves the user a next
  step they may ask it for. Commits left unpushed are always such a step,
  even when the user says they will only read the branch. An orchestrator or
  a `/loop` session never does: they must not close themselves.

When you are unsure of either, leave it off: a pane left open costs less
than one closed too early. It adds nothing to an empty prompt or a slash
command. `--no-reap` turns it off where the user's configuration turned it
on. With neither, that configuration decides, and the dry run's
`mark_ready` says which way it went (section 7; absent means off). When
that is `true`, leaving `--reap` off is not enough: pass `--no-reap` for a
session that fails either condition, and for one you are unsure of.

A `plan`-mode session fails when the user goes on working with it after they
approve its plan. It is one to be unsure of when nobody said what follows
the plan ("it should come back to me with a plan first"). One that works
alone once its plan is approved, such as a row of a work board, keeps
`--reap` when it meets both conditions: that one approval does not count
against it. Nor does such a row's wait for its own review. The instruction
`--reap` adds tells the session to mark its pane at its very end, and "never
while you are still waiting on a background job, a review, or a reply".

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
on another machine (section 4). A dry run refuses the same way
(section 7). When it does so for want of a `[worker] mark_cmd`, the user
has not set one up: drop the flag and carry on. That is their setup, not
a failure to report. The exception is a refusal saying their config.toml
was not read. That is section 2's exports missing, and the user may well
have a mark command: put the exports in the same command and run it
again with the flag.

## 7. Dry-run once, create, ask only on an exception

Building the command is your job. What a class of work starts with is the
user's policy, decided once for every session of that class, so with a
class there is nothing left to ask unless `create` itself refuses. With no
class nothing has decided it, and choosing among plausible commands is
still the user's.

### With a class

**One dry run is enough.** A class sets all three session options, so
there is no default of the user's for a second run to show:

```bash
# with section 2's three exports above it, in the same command
"{{HERDR_DRAFT_BIN}}" create --title "fix the login redirect loop" --class routine --worktree --base origin/main --prompt - --dry-run --json < ~/handoffs/login-redirect.md
```

It resolves and checks everything the create would and creates nothing.
The report is the one described under "With no class" below. What a class
adds to it:

- `policy`: the `class`, and the `source` of its values, `built-in` or
  `config.toml` when the user's `[policy]` changed the class.
- `launch_options`: what the session would start with. `provenance` reads
  `policy` for each option the class set, and `flag` for one you passed
  beside it.
- `policy.fallback`, when a fable class would start on opus: its `reason`
  says what the account showed. It is the seat rule working, not a
  failure and not a question (`skill accounts`). Say it in your report.
- `account` and `account_usage`: with nothing pinning the account, a class
  asks the user's account picker, so these are the dry pick's. No pick is
  spent, and the real pick can come out differently: the create's report,
  or its refusal, names the account the session is billed to.

**Exit 0: create.** Probe the launch first where section 5 calls for it,
with the dry run's `account`. Then run the same command without
`--dry-run`, and do not ask the user to confirm it. The one change the dry run can call for is
section 6's `--no-reap`, when its `mark_ready` is true for a session
that fails section 6's conditions, or may. What a question used to show the user before the
create, your report shows after it (section 8): the class, the model,
effort and mode it started with, the account, and any fallback. When the
mode is below the class's, because you passed your own or `--no-worktree`
called for `plan` or `manual`, say that too, and that the session will
stop at its pane to ask: nobody answers a permission prompt for it. A doubt
about the task itself, such as which branch the user means, is still
yours to ask about: the class settles only what the session starts with.

**Exit 6: ask once.** Nothing was created and stdout is empty. stderr names
each exception and its reason, and how to go ahead:

```console
herdr-draft create: exception window: alpha-1's 7d window is 96% used
herdr-draft create: nothing was created. A class does not decide this: ask a person, then repeat the command with --accept window=alpha-1
```

Ask with `AskUserQuestion`, once, about every exception printed: each
reason word for word, and two answers, go ahead as it stands or create
nothing. `skill accounts` says what else a question about each one may
offer. On a yes, repeat the dry run with each exception named, as stderr
printed it:
`--accept window=alpha-1`, `--accept window=alpha-1,extra-args`, or the flag twice. A
refused dry run printed no report, so this is the first one you read, and
its `policy.exceptions` lists what was accepted, of what fired again: when
the dry pick is now another account, a window you accepted is not on it,
and that does not mean the yes was dropped. Then create with the same
`--accept`. On a no, create nothing.

**Never pass `--accept` unasked.** A yes covers the exceptions it was
asked about and no others: if the repeated command prints a new one, ask
about that one.

**A yes to `window` is about one account.** `window=alpha-1` lets
alpha-1's window through and no other account's, which is why stderr
prints it that way and why you copy it. If the picker then hands out
another account whose own window fires, `create` refuses again and names
that one: ask about it, and on a yes pass the value stderr prints. It is
the whole value: every yes you already passed, then the new one
(`--accept window=alpha-1,window=beta-2`), so copy it and drop nothing.
Each refusal is its own question, and a no ends it. A create refused
after its pick has spent that pick, and stderr says so. Say in the
question what a yes buys: that
account's window is let through if the picker hands it out again, and the
picker may still pick another. Where the picker chooses the
account, a bare `--accept window` is refused with exit 2. Do not pin
`--account` to hold the session to the account you asked about: that
skips the picker, and with it the picker's own judgement of the pick, so
a fable class can start on fable where the picker's route starts opus.
An account the user names as their answer is theirs to pin: pass it as
`--account NAME`, and its own window, if nearly out, is asked about too.

**The create can exit 6 after a clean dry run.** With an account picker
the real pick can be another account, and that account's window can be the
one at 95%. stderr then says the pick is spent. Ask the same way. That
account is one you have not seen launch: probe it (section 5) before you
repeat the command, and best before you ask, since a refused launch
settles the question.

**With nobody to ask, stop and report the reasons.** A scheduled or
headless run has no person behind it. That is what exit 6 is for: a class
declines what it does not decide, where an agent would have guessed.

**The permission ceiling still binds** (section 5). Every built-in class
starts in `auto`, so unless `auto` is your own mode, pass the mode you
are running under as `--permission-mode` beside the class: `acceptEdits`
from `acceptEdits`, `plan` from `plan`. A flag beside a class lowers its
mode and never raises it. Where the user's `[policy]` holds a class below
your mode, `create` refuses your flag with exit 2 and says so: leave the
flag off, and the class's own mode stands. `--permission-mode inherit`
beside a class is refused the same way. Leave the flag off for that
refusal alone. Exit 2 is also what a mode `create` does not take gets, as
when yours is `default` or `dontAsk`: leaving the flag off then would
start the class in `auto`, above you, so pass `manual`.
Section 5's "who decides first" is for choosing a mode with no class; it
does not pick the flag here.

**`--no-worktree` binds a class too.** With `--no-worktree`, pass `plan`
beside it, or `manual` if it reports to you, unless the session has that
checkout to itself (`skill placement`). Which of the two follows who
answers it, not which flags the command ends up with: a session that
reports to you gets `manual` even where `--worker` was refused for want
of a `[worker] mark_cmd` and dropped (section 6). `plan` is for a session
the user will be at: it stops with its plan for their approval, which is
why it is never a worker, and with nobody at its pane it waits there for
good. `manual` is for one that reports to you: it reads freely and
stops at an edit, or a command its own settings do not allow, and nobody
answers that prompt. So tell it in its brief to work by reading and to
leave its result as its last message, and tell the user what it cannot
do. A class's `auto` is for specified work in a checkout
of its own, and nothing in `create` holds a class to one: `--class
reviewer --no-worktree` starts in `auto` in the checkout you are working
in. So the rule section 5 gives every `--no-worktree` session is not the
class's to lift. A checkout the session has to itself is the `placement`
reference's "work on a branch that exists", and the directory your own
successor takes over from you. A class session that has to run
unattended therefore gets a worktree: a review starts in one cut from the
pull request's branch. When the user said not to make one, do as they
said, and say in your report what the session cannot do for it.

An unknown class exits 2 and lists the classes the table holds. Pick from
that list, or use the flow below.

### With no class

When no row of the class table fits the task, or the user named the
options themselves, ask **once**, with `AskUserQuestion`, before running
anything.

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
create would go ahead. Otherwise it is 2, 3 or 5, with the reason the real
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
  it with its value, whether you chose it or a default did. With
  `--settings FILE`, the list ends with `--settings` and the file: those
  two are the flag's own. Anything else came from `[agents.extra_args]`
  and reaches the agent whatever the options say, and one of those
  arguments can override the permission mode. Absent means no arguments. A pinned account's `[clauth] launcher`,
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

A usage window at or above 95% changes what you offer: the `accounts`
reference has that rule.

A label is not reviewable. A command, and what it resolves to, is.

**Offer "write the brief to a file and create nothing" as one of the
options whenever the user's own words asked for a document** — "write a
handoff", "draft a prompt I can paste", "write this up for the next
session". They may want the file and no session, and putting it on the
list is the only way to find out without guessing. Show the path you would
write. With a class there is no list to put it on, so it is the one
question you ask, before the dry run: a session of that class, or the
file and no session.

Then honour whichever they pick. Do not ask again, and do not ask a second
question about a flag they did not raise. If they already gave you all of
it ("split it beside me, no worktree, sonnet in plan mode"), they have
answered, and there is no question to ask. The dry run is still yours to
make, with `--dry-run --json`. Once is enough: they chose every option, so
there is no default of theirs to show. If its `agent_args` holds anything
besides the three option flags and their values, and the `--settings FILE`
you passed (the list's last two elements), they have not seen it, and it
can override what they asked for. Tell them what it is and ask
before you create, with the two choices above.
