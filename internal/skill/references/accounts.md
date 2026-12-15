# Spawn skill reference: accounts, quota and session options

The detail behind section 5 and of section 7's usage rule of the spawn skill. The skill holds the rules; this
holds the reasons and the rare cases. Section numbers are the skill's.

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

If the user has not said anything about accounts, pass neither flag. Say
which account the session runs under anyway, in the question when section 7
has you ask one and in your report when it does not: it is the
account the session is billed to. Offering an account they did not ask
for belongs to section 7's usage rule, and even there it is an option
they pick, never a swap you make; they may always answer with one of
their own.

`claude` also takes three session options, each one flag:

- `--model NAME` — an alias (`fable`, `opus`, `sonnet`, `haiku`) or a full
  model id such as `claude-opus-5[1m]`, quoted for the shell.
- `--effort LEVEL` — `low`, `medium`, `high`, `xhigh` or `max`.
- `--permission-mode MODE` — `manual`, `plan`, `acceptEdits` or `auto`.

**Name a class when one fits, and pass `--class NAME` in place of the
three.** The skill's table lists the built-in classes and what each is
for; the user's `[policy]` can change one or add its own. The class
supplies the model, the effort and the mode; `policy` in the report names
it, and `provenance` reads `policy` for each option it set. An option flag
beside it still wins: pass your own `--permission-mode` when the class's
mode is more permissive than yours. It only ever lowers the class's mode:
one more permissive than the class's own is refused with exit 2, and then
you leave it off. An unknown class exits 2 and lists the
known ones.

A class is the user's own decision about that kind of work, made once.
That is why a create with one asks nothing (section 7). Pick it by what
the session will do: a feature in one repository is `routine` however
large, and `critical` is tooling other sessions run through. Do not
stretch a row to avoid a question. A task no row describes, or options
the user named themselves, take section 7's flow for no class.

A class with no `--account` asks the user's account picker when one is
configured. The dry run's `account` is then the picker's dry pick, which
spends nothing, and the create's real pick can be another account: probe
the dry pick, and report the account the create names. A fable class starts on fable only where the account shows it
inside plan limits; anywhere else it starts opus at `xhigh`, and
`policy.fallback` says why. That is not a failure: report it.

**Exit 6** is a class meeting something it does not decide, with nothing
created: stderr names each exception and its reason. Ask the user, once,
and only on a yes repeat the dry run, and then the create, with
`--accept NAME`. Never pass `--accept` unasked. What the question says
for each:

- `window`: the reason names the account, and then either the window and
  how full it is, or that the account picker chose the account with a
  reservation (`as fallback, not as eligible`) and the picker's own
  words for why. That second kind names no window. Going ahead is
  `--accept window=ACCOUNT`, as stderr prints it: the yes is about that
  account alone (`skill confirm`).
  A refused dry run prints no report, so `clauth status --json` is where
  to read when the window resets: add it. Beside going ahead, the answers a window has are another account
  (`--account NAME`; section 7 below says which are candidates) and
  waiting for the reset. A cheaper class is not one: the class is the
  task's.
- `machine`: you passed a `--machine` other than the one the user's
  config resolves for the project. The other answer is leaving it off.
- `extra-args`: quote each argument word for word. If one changes how the
  agent asks for permission, or widens where it may act without asking,
  say so in the question itself. No flag drops one for a single session:
  the user accepts it, or creates nothing and changes
  `[agents.extra_args]`.

**With no class, choose all three for the task, and pass them, unless the
user named them.** Left off, each comes from the user's `[agents.options]`, else from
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
  `--no-worktree` session (section 3), with a class or without one,
  unless the session has that checkout to itself (`skill placement`).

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

## 7. When a usage window is nearly full

This is the rule for a session with no class, where you read the windows
and the question carries them. With a class, `create` reads them itself
and refuses with the `window` exception (section 5). What the last
paragraph below says about finding another account holds for that
question too.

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
