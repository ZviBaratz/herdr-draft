# Configuration

herdr-draft works with no configuration at all. Everything on this page is
optional: a missing file, a missing table or a missing key falls back to the
default shown here.

There are two files:

- **`config.toml`** is yours. It lives in the plugin's config directory and
  applies to every session you create.
- **`.herdr-draft.toml`** is a repository's. A team commits it at the root of
  a repository to share a handful of creation defaults. It can set only five
  keys, for the reasons in [Repository defaults](#repository-defaults-herdr-drafttoml).

Find your config directory with:

```bash
herdr plugin config-dir zvibaratz.draft
```

## A complete example

Every key `config.toml` accepts, with its default. The lines commented out
have no default worth writing down, or are examples.

```toml
# Top level
branch_prefix = "you/"             # default: your lowercased username + "/"
default_worktree = true            # does the worktree row start on?
default_placement = "new-space"    # new-space | tab-here | split-here | tab-in

[linear]                           # the issue row appears once a key resolves
# api_key_cmd = ["pass", "show", "linear-api-key"]   # argv, no shell
# api_key = "lin_api_..."          # discouraged; the file must be 0600
# prompt_template = "..."          # default shown under [linear] below

[clauth]                           # the account row needs clauth and 2+ profiles
# enabled = true                   # default: detected
# default = "personal"             # default: pin nothing
# picker = "my-picker"             # an account picker, named explicitly
launch = "start"                   # "start" or "wrapper"
launcher = ["clauth", "start", "{account}", "--"]
# account_config_dir = "~/seats/{account}"   # default: unset, no trust check

[agents]
favorites = ["claude"]             # chips at the top of the agent row
# default = "claude"               # default: favorites[0]

[agents.extra_args]                # extra arguments per agent kind
# claude = ["--verbose"]

[agents.options.claude]            # default session options for one kind
# model = "opus"                   # fable | opus | sonnet | haiku | a full id
# effort = "high"                  # low | medium | high | xhigh | max
# permission_mode = "plan"         # manual | plan | acceptEdits | auto

[policy.class.routine]             # change a class `create --class` reads
# effort = "medium"                # the same three keys as [agents.options]

[timeouts]
detection_ms = 30000               # wait for herdr to detect the agent
prompt_wait_ms = 120000            # wait for the agent to take the prompt
trust_wait_ms = 300000             # wait for you to answer a dialog (popup only)

[worktree]
trust_repository = false           # waive git's ownership check per request
inherit_trust = true               # extend direnv allow / mise trust to new worktrees

[reaper]
mark_ready = false                 # start every prompt on "reap"

[worker]
# mark_cmd = ["mark-worker"]       # argv, no shell; run by create --worker

[machine]                          # the machine row appears with this table
# default = "local"                # local, or a saved herdr machine
[machine.paths]                    # projects to machines, longest match wins
# "~/work" = "dev"

# [suggest]                        # ⌃G fills in the form from the prompt
# on_tab = false
# account_dir = "~/src"
# command = ["my-suggester"]       # argv, no shell

[palette]                          # colour overrides, when the theme reads wrong
# accent = "#89b4fa"
```

Unknown keys are ignored, so an older herdr-draft reads a newer file without
complaint. A key with the wrong **type**, such as a string where a list
belongs, is different: the popup refuses to open, naming the file, the
line and the key, and `create` exits 2 with the same message. So does a file
that fails to parse as TOML.

## Top level

**`branch_prefix`** (default: your lowercased OS username plus `/`, such as
`zvi/`, or `user/` when the username cannot be read). herdr-draft derives a
worktree's branch from the title and puts this in front of it:
`fix login redirect loop` becomes `zvi/fix-login-redirect-loop`.

It has to be usable as the start of a git branch name. A trailing `/` is
fine, and `branch_prefix = ""` means no prefix at all. It may not start with
`-` or with whitespace, including a no-break space. A value that fails any of
these is ignored and the default takes over, with the reason on the
`worktree` row's panel in the popup and on stderr from `create`. It never
stops the popup opening.

**`default_worktree`** (default: `true`). Whether the `worktree` row starts
on for a git repository.

**`default_placement`** (default: `"new-space"`). Where a session **without**
a worktree lands: `new-space`, `tab-here`, `split-here` or `tab-in`. It does
not apply to a worktree session, which always runs in the worktree's own
space.

These three are defaults, and something above `config.toml` can override
them. See [Where defaults come from](#where-defaults-come-from).

## `[linear]`

Linear is optional. With no key, the `issue` row is not drawn and everything
else works the same.

The key is looked for in this order, and the first one found wins:

1. **`api_key_cmd`**: an argv (a list, run with no shell) whose stdout is
   your API key, for example `["pass", "show", "linear-api-key"]` or
   `["op", "read", "op://Private/Linear/credential"]`. It gets **sixty
   seconds** to answer, longer than anything else herdr-draft waits for,
   because a password manager may be waiting for you to approve the read.
2. **`LINEAR_API_KEY`** in the environment.
3. **`api_key`**: the key written into `config.toml`. This is discouraged,
   and herdr-draft refuses to read it unless the file is readable by you
   alone (mode `0600`).

A source that is configured but fails does not hide the row. With a cached
issue list on disk the list stays pickable and the panel carries the
reason; with nothing to pick the row reads `unavailable` with the reason
beside it. That covers an `api_key_cmd` that exits non-zero, is not on
`PATH`, does not answer within its sixty seconds, or exits 0 having printed
nothing with no other source behind it, and an `api_key` in a file others
can read.

**The popup does not wait for the key.** It draws first, and the `issue`
row is live while `api_key_cmd` runs: the cached list is pickable, and the
panel reads `waiting for api_key_cmd…`. With no cache yet the row reads
`loading…`. So a helper that waits for you to approve a read costs you
nothing but that row — you can type a title, pick a project and press ⌃S
while it runs. (`herdr-draft create --issue` has no screen to draw, so it
does wait.)

The issue list is the issues assigned to you that are in a to-do or
in-progress state, the 50 most recently updated. The popup draws the last
list it fetched right away and refreshes it in the background. A refresh
that fails or takes longer than **thirty seconds** leaves the cached list
pickable and says so on the panel. herdr-draft never writes to Linear.

**`prompt_template`** (default: empty, meaning the built-in template). The
prompt a selected issue seeds. The built-in one is:

```toml
prompt_template = """
Work on {identifier}: {title}

{url}

{description}"""
```

The four placeholders are `{identifier}`, `{title}`, `{url}` and
`{description}`. Control characters other than newline and tab are removed
from the issue's text before it reaches the prompt, and Windows line endings
become plain newlines.

## `[clauth]`

[clauth](https://github.com/uwuclxdy/clauth) manages several Claude
accounts on one machine. With clauth installed and at least two profiles,
the form grows an `account` row that pins the session to one of them.
Without it, there is no row and sessions start under whatever account
`claude` would use anyway. See [Claude accounts](account-picker.md) for how
the row behaves.

**`enabled`** (default: detected). Force the integration on or off. Leave it
out to let herdr-draft look for clauth.

**`default`** (default: unset). The profile the `account` row starts on.
Unset and `"active"` mean the same thing: pin nothing, and use whichever
profile clauth has live.

**`picker`** (default: unset). An executable implementing the
[account picker protocol](account-picker.md#the-account-picker-protocol),
which adds an `auto` choice to the `account` row and `--account auto` to
`create`. A command name looked up on `PATH`, or an absolute path.

herdr-draft never goes looking for a picker. A program on `PATH` with a
plausible name is not used unless this key names it, because finding a
program with the expected name is not the same as finding the one you meant.
A named picker is also probed once, and is used only if its answer has the
documented shape. The probe rides on the first preview the popup makes, so
it costs no extra run: the `auto` row is offered from the first frame and
removed, with the reason on the panel, if that answer turns out not to
implement the protocol. A ⌃S made before the probe has answered waits for
it, and is refused rather than launched unpinned if it never does.

### `launch` and `launcher`

These two keys are one decision. `launch` picks how a pinned account starts,
and `launcher` configures one of the two ways.

| You want | Set |
|---|---|
| the default: `clauth start <profile> --` | nothing |
| your own account-switching command | `launcher = ["claude-as", "{account}"]` |
| a bare `claude` under a picker's credential directory | `launch = "wrapper"` |

**`launch`** (default: `"start"`).

- `"start"` types the `launcher` argv, followed by the agent's arguments,
  into the new pane. With the default launcher that is
  `clauth start <profile> -- <arguments>`: clauth sets up the profile's
  `CLAUDE_CONFIG_DIR` and runs Claude under it. It behaves the same on every
  machine that has clauth, which is why it is the default.
- `"wrapper"` types `CLAUDE_CONFIG_DIR=<dir> claude <arguments>` instead and
  leaves your pane's shell to resolve `claude`. It is only worth setting if
  your shell defines `claude` as a function, such as one that registers the
  session somewhere or starts a team lead: `clauth start` cannot call a shell
  function. If `claude` is the plain binary on your machine, this mode still
  isolates the credential and does nothing else.

  Wrapper mode needs a credential directory, and only a picker supplies one.
  A profile you pinned by hand falls back to `"start"` with the default
  launcher, because a bare `claude` with nothing isolating it would run under
  the machine's default credential, which is the opposite of the pin you
  asked for. The progress screen says when that happened.

**`launcher`** (default: `["clauth", "start", "{account}", "--"]`). The argv
`"start"` types, with `{account}` standing for the profile name. It is the
whole command, not a prefix: nothing is added except the agent's own
arguments, which come after it. The reason to change it is a wrapper of your
own, for example one that keeps a team lead that `clauth start` would bypass.
herdr types the argv into the pane's shell rather than running it directly,
so a shell function works, as long as the pane's shell defines it.

- It must contain exactly one `{account}`. A template with none, two, an
  empty list or a blank element is ignored and the default used, because a
  template with no `{account}` would launch whichever profile clauth has live
  and bill the wrong account.
- It is a **list of arguments**, not a command line. A string such as
  `launcher = "clauth start {account} --"` is a type error, and the popup
  refuses to open.
- The agent's arguments are appended after the template, so a launcher must
  accept them. An `sh -c "..."` wrapper passes the validator but loses them:
  they become the inner shell's `$0` and `$1` and never reach the agent,
  while the launch still reports success.

**You are told when one of them does not apply.** A `launcher` set beside
`launch = "wrapper"` is ignored, a malformed `launcher` is replaced by the
default, and an unrecognised `launch` value falls back to `"start"`. Each
produces a warning naming the key, the reason and what was used instead:
whole on stderr from `create`, and one line each on the `account` row's panel
in the popup.

### `account_config_dir`

**`account_config_dir`** (default: unset). Where each account keeps its
Claude Code config directory, the one holding its `.claude.json`, with
`{account}` standing for the account's name:

```toml
[clauth]
launcher = ["claude-as", "{account}"]
account_config_dir = "~/.local/state/claude-account-dirs/{account}"
```

Set it when your launcher gives every account a directory of its own
(`CLAUDE_CONFIG_DIR`). herdr-draft cannot work that out from the launcher,
which is your own command. Leave it unset with the default launcher: sessions
of `clauth start` share the answers in `~/.claude.json`, so a yes given in one
is in no account's own directory.

With it set, `herdr-draft create` reads the account's record before it makes
anything, and refuses an account that Claude Code would ask its folder-trust
question: see [the folder-trust check](create.md#the-folder-trust-check).
Without it there is no check, and `create` behaves as it always has. The
popup makes no check either way, since you are there to answer.

- It is a path under `~/` or an absolute one, with `{account}` at most once.
  A template without `{account}` is one directory every account shares.
- A value that is not one of those is ignored with a warning, and the check
  stays off: a check reading the wrong file would answer from some other
  account's record.
- herdr-draft only reads the file. It never writes to an account's
  directory, and it grants no trust.

## `[agents]`

**`favorites`** (default: `["claude"]`). The chips at the top of the `agent`
row's panel. Every agent kind herdr knows is listed under them either way.

**`default`** (default: the first favorite). The kind the `agent` row starts
on. It may name a kind outside `favorites`. An unknown kind is ignored.

**`[agents.extra_args]`** (default: empty). Extra arguments per agent kind,
appended every time that kind starts:

```toml
[agents.extra_args]
claude = ["--model", "claude-opus-5[1m]", "--verbose"]
```

Write each argument literally, with no shell quoting of your own. Each
value is quoted for the shell wherever a shell reads the command, so one
with `[` or `*` in it is safe as written, and quotes you add yourself reach
the agent as part of the value.

For the model, effort and permission mode, prefer `[agents.options]`: those
can be changed per session, in the popup or with a `create` flag. The
`options` row's panel shows what `extra_args` adds, read-only.

## `[agents.options.<kind>]`

The session options a kind starts with: what the `options` row opens on,
and what `create` uses when you leave the flag off. Only `claude` declares
options today.

```toml
[agents.options.claude]
model = "claude-opus-5[1m]"   # an alias (fable, opus, sonnet, haiku) or a full model id
effort = "xhigh"              # low | medium | high | xhigh | max
permission_mode = "plan"      # manual | plan | acceptEdits | auto
```

- A key left out, or set to `"inherit"`, sends no flag of its own. What
  `[agents.extra_args]` passes then decides, and failing that, Claude's own
  settings.
- An option you set, here or in the popup, **replaces** the same flag in
  `[agents.extra_args]` rather than adding a second one, in either spelling
  (`--model opus` or `--model=opus`).
- `bypassPermissions` and `dontAsk` are not accepted. The first opens with a
  confirmation dialog that the session's prompt would be typed into, and the
  second refuses every action that is not already allowed, which suits a
  script rather than a pane. Pass either through `[agents.extra_args]` if you
  mean it.
- A value the kind does not offer, a key it does not declare, a kind with no
  options, and a value that is not a string are each reported, on the
  `options` panel and on `create`'s stderr, and skipped. None of them stops
  the popup opening.
- Options are never remembered from a submit. A session you started in plan
  mode does not make the next one plan; change the default here.

## `[policy]`

The classes [`create --class`](create.md) reads: a name for a kind of work,
and the session options a session of that kind starts with. The built-in
table needs no configuration:

| class | for | model | effort | mode |
|---|---|---|---|---|
| `coordinator` | a pass that reviews plans, settles finished work and merges | `fable` | `high` | `auto` |
| `design` | design only, where a miss becomes more work | `fable` | `xhigh` | `auto` |
| `critical` | building tooling every session runs through | `fable` | `high` | `auto` |
| `routine` | building from a clear spec in one repository | `opus` | `high` | `auto` |
| `reviewer` | reviewing a critical pull request, in a fresh session | `fable` | `xhigh` | `auto` |
| `mechanical` | a rebase, a merge of main, rerunning checks | `sonnet` | `medium` | `auto` |

A `[policy.class.<name>]` table changes a class or adds one. It takes the
keys and values of [`[agents.options.<kind>]`](#agentsoptionskind):

```toml
[policy.class.routine]
effort = "medium"             # routine keeps its model and its mode

[policy.class.spike]          # a class of your own
model = "haiku"
```

- Naming a built-in class changes only the keys you write. `"inherit"`
  drops that option from the class, so the session's other defaults decide
  it.
- A class of your own sets only what you write.
- Classes are claude's: they set its session options, and `--class` beside
  another agent kind is refused.
- A class name that is not a lowercase word, a key claude does not declare,
  a value it does not offer, and a value that is not a string are each
  reported on `create`'s stderr and skipped. The rest of the table applies.
- The popup does not read this table. Its `options` row is where a person
  picks the same three options.
- A class does more than set options: a Fable class starts on Fable only
  where the account shows it inside plan limits, and three things a class
  does not decide refuse the create. See [Classes](create.md#classes).

Only `config.toml` can set it: it decides a session's model, effort and
permission mode.

## `[timeouts]`

**`detection_ms`** (default: `30000`). How long to wait for herdr to detect
the agent after it starts.

**`prompt_wait_ms`** (default: `120000`). How long to wait for the agent to
take the first prompt: for herdr to type it, and for the agent to react. The
popup closes as soon as the agent reacts. It doesn't wait for the agent's
turn to end. herdr gives up after five seconds with no reaction and says so
as a stall, which herdr-draft retries once, so this only matters when set
below that or for a prompt large enough to take a while to type. A wait that
runs out does not mean the prompt was lost. See
[Troubleshooting](troubleshooting.md#delivery-unconfirmed-after-a-submit).

**`trust_wait_ms`** (default: `300000`, five minutes). How long the popup
waits for **you** to answer a blocking dialog in the new pane, in practice
Claude Code's "do you trust this folder" prompt in a fresh worktree. The
step shows `…`, the footer says `answer the dialog in the pane`, and the
popup carries on by itself once you do. If the time runs out, or the agent
exits because you declined, you get the failure screen with your prompt
saved. `0` turns the wait off. Headless `create` never waits for a person:
it fails straight away with the reason, whatever this is set to.

This covers waiting for you and nothing else. When a prompt stalls, which
happens for about a second after a trust dialog clears, herdr-draft pauses
briefly and sends it once more. That pause waits for the screen, not for a
person, so both the popup and `create` take it, and `0` does not turn it
off.

## `[worktree]`

**`trust_repository`** (default: `false`). Adds `--trust-repository` to
herdr's worktree creation, which trusts the repository for that one request.
Turn it on if creating a worktree fails with git's "dubious ownership" error,
usually a repository owned by a different user. The alternative is the
permanent, machine-wide `git config --global --add safe.directory <path>`.

Only `config.toml` can set this. A repository cannot vouch for itself, and
neither memory file records it, because they record what you chose in the
form and no row offers it.

**`inherit_trust`** (default: `true`). After a worktree is cut, extends your
direnv allow and your mise trust from the main clone to the worktree. It
applies only where the worktree holds the same bytes you approved. It runs on
the machine the session runs on, as soon as herdr has made the worktree.

That races the new pane's first prompt, and on dev it usually loses. The
prompt prints `.envrc is blocked` once, and direnv doesn't look again until
the next prompt. So before launching the agent, herdr-draft presses Enter
once in the pane. Nothing has been typed there yet, so the Enter is an empty
line: a fresh prompt, which loads the now-allowed environment. When the race
is won, it costs one blank prompt line.

- **mise.** Every file the worktree has that matches one of mise's config
  patterns must match the main clone's. The patterns are `mise.toml`,
  `.mise.toml`, `.rtx.toml`, the `mise/`, `.mise/` and `.config/mise` forms
  with their `.local` and per-environment variants, `conf.d`,
  `.tool-versions` and `.miserc.toml`. `mise trust --show` must already
  report the main clone trusted. Then the worktree is trusted. When it isn't,
  any trust left on that path is removed: worktree paths are reused per
  branch name, and the removal includes one you made there by hand. If the
  worktree has a mise config and no mise can be found, it is treated as
  untrusted.
- **direnv.** The worktree's `.envrc` must match the main clone's, and
  `direnv status` there must already report it allowed. It is held back while
  the worktree's mise config is untrusted, because an `.envrc` that runs
  `mise activate` would stop the pane on mise's prompt. A deny direnv has on
  record for the worktree's path is left alone, and said. On direnv 2.33 and
  later a deny outlives the checkout, so a path you denied stays denied for
  the next worktree there. Then the worktree's `.envrc` is allowed.

**What this trusts.** direnv keys an allow on a file's path and content, so
for direnv the only new thing is the path. mise keys trust on a directory:
`mise trust` covers the config files at the root of the worktree, including
any the patterns above miss. A subproject's own config in a subdirectory is
not covered, and still prompts. That reaches no further than the main
clone's own trust: the same branch, checked out in the main clone, would be
read under it. The byte comparison is what keeps a branch's changed config
blocked for review, not the trust boundary itself.

**Paths change.** An `.envrc` that uses `source_up`, or a relative path such
as `../`, resolves from the worktree's location
(`~/.herdr/worktrees/<repo>/...`), not from the main clone's. The same bytes
can therefore do something different there.

**What gets reported.** The worktree step says what happened in one line. If
the main clone's `.envrc` is not allowed, or its mise config not trusted,
and nothing else stands in the way, nothing is said: that is the behaviour
from before this existed. Running `direnv allow` or `mise trust` in the main
clone, once per machine, turns it on for a repository.

A session started from another session's worktree compares against the
repository's primary checkout as git reports it, with symlinks resolved. If
you reach that checkout through a symlink and allowed or trusted it under
that spelling, nothing is extended, and nothing is said.

**When the environment is slow.** Before the agent is launched, herdr-draft
watches the pane's foreground processes (`herdr pane process-info`) and waits
for direnv's load to finish. If the load is still running after a minute, it
presses ctrl+c in the pane, at most twice, before anything is typed. direnv
gives up, the agent starts without the environment as it would have before,
and `--json` reports `env_load_interrupted`. This covers both launch paths,
pinned accounts included.

Three limits:

- A load that two presses don't stop still fails the agent's start, after a
  minute's wait.
- A load that begins only after herdr-draft has looked is given an extra
  minute (on herdr's wait for the agent, or on detection for a pinned
  account), but it is not interrupted.
- A process the `.envrc` started can outlive the interrupt.

A worktree with only a mise config, which this trusts and the shell's own
`mise activate` hook then loads, gets none of this waiting.

Set it to `false` to approve every worktree's environment by hand. Only
`config.toml` can set it.

## `[reaper]`

**`mark_ready`** (default: `false`). Starts the prompt panel's toggle on
`reap`, and makes `create` behave as if `--reap` were passed.

A reaped session's prompt ends with one fixed sentence asking the agent to
run this as the last command of its final turn, once its work is saved:

```bash
herdr pane report-metadata "$HERDR_PANE_ID" --source pane-reaper --token pane_reaper=ready
```

That token is read by **pane-reaper**, a separate herdr plugin that closes a
pane its agent has marked ready once the pane goes idle. Without pane-reaper
the sentence costs one harmless command and nothing closes. It is never
added to an empty prompt, or to one that starts with `/`, since a slash
command would take it as arguments. Closing the pane is all pane-reaper does:
a worktree session's checkout and branch stay, and are yours to remove.

A reaped session's new space is marked as well. When the popup or `create`
makes a space for a session whose prompt ends with that sentence, it runs
this once the space exists:

```bash
herdr workspace report-metadata <workspace-id> --source herdr-draft --token pane_reaper_space=disposable
```

Closing a space's last pane closes the space, so pane-reaper does that only
where the space says it was made for one session: it carries this token, or
it is a linked worktree's. A worktree session's space is always a linked
worktree's, so its last pane closes on that record, marked or not; a session
without a worktree has only the token. These are never marked:

- a space that was already open: one a tab is opened in or a pane is split
  in, and a worktree's space that herdr reused;
- the space of a session started with `keep` or `--no-reap`, or whose
  prompt cannot carry the sentence. Without a worktree, its last pane stays
  open even if a prompt pasted later marks the pane; with one, that pane
  closes on the space's linked record.

If the write fails, the session is still created. For a session without a
worktree, the step that made the space says so and gives the command above
to run by hand: `create` on stderr, the popup on a screen that waits for
`esc`. A worktree session loses nothing by it, and its step does not
mention it. herdr keeps the token in memory, so a space without a worktree
that lives through a herdr server restart loses it and keeps its last pane.

Leave `mark_ready` off if you start long-running orchestrator or `/loop`
sessions from the popup, which must never close themselves. `⌃X` in the
prompt, or `--reap` / `--no-reap`, decides for one session. Only
`config.toml` can set it, and it is never remembered: one reaped session
would otherwise make every later one reap.

pane-reaper lives in the
[quantivly/dotfiles](https://github.com/quantivly/dotfiles/tree/main/config/herdr/plugins/local/pane-reaper)
repository. Install it with
`herdr plugin link <clone>/config/herdr/plugins/local/pane-reaper`.

## `[worker]`

**`mark_cmd`** (default: none). The command `create --worker` runs to record
that a new session reports to the session that spawned it, and not to you.

An agent that spawns several sessions and reads their results itself is
their *lead*. Their questions are for it, and to you they are one more row
to look past. herdr has no relation between two panes that says so, so
herdr-draft hands the pair of panes to a command of yours and leaves what a
mark means to that command: a token on the pane that a sidebar row or an
agent view reads, an entry in a file your status line reads, anything.

It is run as an argv, with no shell, once the new session's agent is up and
its prompt has been sent:

```text
<mark_cmd...> <pane id> --lead <lead pane id>
```

- **`<pane id>`** is the new session's pane, the one its agent runs in.
  **`<lead pane id>`** is the pane `create` was run in (`$HERDR_PANE_ID`).
  Both belong to this machine's herdr.
- **No shell.** Each element of `mark_cmd` is one argument and nothing is
  expanded, so write an absolute path, not `~`.
- **It runs with `create`'s own environment**, so `herdr` inside it reaches
  the same server, and `herdr agent get <pane id>` answers.
- **Exit 0 means recorded.** Anything else means it is not, and the
  command's stderr is quoted in the report, cut to one line of 300
  characters.
- **It has 20 seconds and is run once.** If the mark depends on something
  that arrives late, wait for it inside the command. herdr can learn an
  agent's session id a moment after it detects the agent.
- **The limit stops the command, not what it started.** A wrapper script
  that is stopped at 20 seconds leaves the program it was running to carry
  on, and a mark can then land after `create` has reported none. End a
  wrapper with `exec`, as the example below does. A command that exits 0
  has recorded the mark, even if something it left in the background still
  holds its stderr open.

A mark that fails does not fail the create. The session exists by then, so
the exit code stays 0, a line on stderr says the session is not marked, and
`--json` carries `worker.marked: false` with the reason in
`worker.mark_error`. See [`--worker`](create.md#flags).

Without a `mark_cmd`, `--worker` is refused with exit 2 and nothing is
created. A session reported as a worker and never marked would have its
lead stop relaying its questions while nothing sent them anywhere else.

The smallest useful command tags the pane, for a sidebar row or an agent
view to read:

```sh
#!/bin/sh
# mark-worker <pane> --lead <lead pane>
exec herdr pane report-metadata "$1" --source worker-mark \
    --token role=worker --token "lead=$3"
```

herdr drops pane tokens when its server restarts, so a mark that has to
last is better kept in a file and published from there.

Only `config.toml` can set it: it is a command your machine runs.

## `[machine]`

Which herdr machine a session runs on. A machine is `local` (this one) or a
machine you have saved with `herdr machine add`, named by its label, its
profile id or its ssh target. herdr 0.9.1 or later is needed on **both**
machines; see [Sessions on another machine](#sessions-on-another-machine).

```toml
[machine]
default = "local"            # optional; the built-in is local

[machine.paths]
"~/work" = "dev"             # every project under ~/work opens on dev
"~/work/browser-tests" = "local"
```

- **`default`** (default: `local`) is the machine for a project no path
  matches.
- **`[machine.paths]`** maps a directory to a machine. A project matches a
  directory it is in or under, compared by whole path components, so
  `~/work-old` is not under `~/work`, and the longest match wins. The
  project is the repository's own checkout, so a session started from one
  of its worktrees (under `~/.herdr/worktrees`, say) matches the
  repository's rule.

A path that is not absolute (write it from `~` or `/`), a path with no
machine, and a second spelling of a directory already listed are ignored,
each with a warning.

**The table is what turns the feature on.** With a `[machine]` table, even an
empty one, the form grows a `machine` row offering `local` and every machine
the table names. `create --machine` accepts the same names. A saved machine
the table never mentions is offered by neither, which is how a machine you
must not land on by accident stays out of reach.

**Only `config.toml` can set this, and it is never remembered.** A session
you start on `local` from a project that usually goes to `dev`, to drive the
browser or a phone here, does not make the next one local. A project that
must always stay local gets its own path.

### Sessions on another machine

A session on another machine runs entirely there, and herdr-draft checks
first that it can. It asks herdr to reach the machine and asks the machine,
over ssh, whether the project is there. The project is looked for at the
same path under that machine's home: `~/work/api` here is `~/work/api`
there, whatever the two home directories are called. The form shows the
answer on the `machine` row, and a machine that cannot be reached is
refused with its own reason. Nothing falls back to this machine: choosing
`local` is one key away on the row.

On another machine:

- **The session opens in a new space there.** The placement row has nothing
  to choose.
- **A worktree is cut from origin's copy of the base, after a fetch on that
  machine.** `HEAD` means origin's default branch, and a local branch means
  origin's branch of the same name, which must exist. Work that is only on
  this machine is not there, so push it first.
- **It uses that machine's own login.** The account row has nothing to
  choose.
- **Its pane is on that machine.** herdr lists it under the machine's name
  in the sidebar, and a dialog it stops on is answered there. The popup
  posts a notification here saying where it went.

## `[suggest]`

Filling in the form from the prompt. The table itself turns it on: the popup
then opens on the prompt, and `⌃G` asks for a suggestion
([the form](the-form.md#suggestions) shows what happens next). Without the
table nothing on screen changes. [Suggestions](suggester.md) describes the
settings, the file that tells it about your projects, what is sent, and the
format for a program of your own.

Only `config.toml` can set it: it decides where your prompts are sent.

## `[palette]`

herdr-draft draws in herdr's colours. It reads herdr's own `config.toml`:
the theme `[theme] name` selects, then any colours in herdr's
`[theme.custom]`. `auto_switch` cannot be resolved from a file, because it
follows the live terminal's light or dark appearance, so herdr-draft uses
your configured dark theme (`dark_name`, or catppuccin when that is unset).

`name = "terminal"` sends your terminal's own palette entries, the way
herdr's `terminal` theme does: red is your terminal's red, and the
background, the text and the input fields are left as your terminal draws
them. The focused row has no fill of its own on this theme, so its words
stay on your terminal's background; it is marked by the `▌` in the left
margin and a bold value. herdr-draft cannot see what any of those colours
are, so the contrast adjustments described below do not apply to it. If a
colour is hard to read there, change it in your terminal's palette or
override it in `[palette]`.

`[palette]` overrides individual colours on top of all that, for when the
theme reads wrong:

```toml
[palette]
accent = "#89b4fa"
active_row_bg = "#45475a"
```

| Key | What it colours |
|---|---|
| `accent` | the create button, the active chip, the characters a filter matched |
| `panel_bg` | the background |
| `text` | values |
| `dim_text` | row labels, hints and other secondary text, such as the identifiers and states in a list |
| `overlay0` | the rules between sections, the scrollbar thumb, the bars in the account list |
| `danger` | failures and refusals |
| `success` | success marks, the picker badge |
| `warning` | rate-limited, expired and degraded states |
| `branch` | branch and base names |
| `border` | the scrollbar track |
| `surface` | the secondary button, a picker's highlighted row, input backgrounds |
| `active_row_bg` | the focused row's fill (`selection_bg` is accepted as another name for it) |

Keys match case-insensitively, and the underscore is optional
(`panelbg` works). A value must be a `#RGB` or `#RRGGBB` hex colour. Anything
else is ignored and that colour keeps its previous value.

After every override has applied, herdr-draft checks each colour against the
backgrounds it is drawn on. The focused row's fill, and every colour that
carries a word, are raised to a minimum contrast when they fall short, so a
colour you set may be drawn a little lighter or darker than written. The
focused row is also marked with a `▌` in the left margin, so it stays visible
whatever the fill looks like.

## Where defaults come from

Every row the form opens on, and every flag you leave off `create`, is
resolved the same way. **Highest first:**

| Source | What it is |
|---|---|
| `herdr workspace list` | a space already open for this project (placement only, see below) |
| `projects.json` | what you last chose in *this* project |
| `.herdr-draft.toml` | the repository's committed default |
| `last-used.json` | what you last chose anywhere |
| `config.toml` | your own configuration |
| built-in | herdr-draft's default |

A team's committed default beats what you last did in some *other*
repository, and loses to what you last did in this one.

The machine is the exception: it comes from `config.toml`'s `[machine]` alone
(or the built-in `local`), and no memory or repository default supplies it.

Pressing `⌃R` twice clears the form back to these defaults, including the
repository's `.herdr-draft.toml`. The one thing it leaves out is this
project's own memory, so you land on the repository's default rather than
on what you last did here. Move to another project and back, and that
memory applies again.

Not every source can supply every value:

- `projects.json` and `last-used.json` remember only what a successful
  submit settled: the worktree toggle, the placement, the agent kind, and the
  base for the project you were in.
- `.herdr-draft.toml` never chooses your agent. That is a decision about
  your machine, not the repository.
- The prompt's `keep · reap` toggle and the `options` row come from
  `config.toml` or the built-in default only.
- A selected Linear issue sets the title, branch and prompt on top of all of
  it, unless you have already typed over them.

**Per-project memory re-applies when you change the project row**, for every
field you have not touched yourself. It is keyed by the repository's root,
so a linked worktree and the repository it belongs to share one memory.

**The one source that is not a file.** When a space is already open on the
project's checkout, a `new space` placement that came from the built-in
default, `config.toml` or either memory file becomes `tab in <that space>`.
The repository's space then collects its sessions as tabs, rather than a new
space appearing for every task. A remembered `tab in` falls back to
`new space` once that space is gone. A `here` placement stands, since it is a
choice about the pane you are in. So does a `.herdr-draft.toml` that says
`new-space`, and so does anything you choose in the form or pass with
`--placement`.

None of this applies to a worktree session. It always runs in the
worktree's own space, which herdr's sidebar already nests under the
repository's. The `placement` row goes inert and keeps its value for when
you turn the worktree off.

**A remembered or configured base is checked before it is used**, the same
way by the form and by `create`:

- One that names a commit is kept. The base list holds only the 50 most
  recently committed branches, so a base it does not name, such as an older
  branch, a tag or `HEAD~1`, is offered right after the `HEAD` row.
- `HEAD`, `@`, and any other spelling of HEAD's own commit (`HEAD^0`,
  `@{0}`) mean the `HEAD` row: no base, so the worktree starts from the
  commit the project is on.
- One that names no commit falls back to `HEAD`, and the worktree panel
  says which base was dropped and where it came from, for example
  `ignoring base "old-feature" from projects.json: no such commit here; using HEAD`.
  `create` prints the same on stderr. A deleted branch is the usual cause.
  Another is a branch that exists only on the remote, written by its bare
  name: git knows it only as `origin/<name>`, which is how the base list
  offers it.

**Seeing where a value came from.** `create --json` carries a `provenance`
map naming the source of each value. In the form, only the repository's file
is credited: `from .herdr-draft.toml`, on its own line in the panel of the
row it set. The mark goes away once you change that value yourself.

## Repository defaults (`.herdr-draft.toml`)

A repository can commit a `.herdr-draft.toml` at its root so everyone
working in it gets the same creation defaults. It is read from the main
repository root, so a linked worktree sees the same file, and it is re-read
whenever you change the project row.

```toml
branch_prefix = "team/"
default_worktree = true
default_placement = "new-space"
default_base = "origin/develop"
linear_branch_name = false
```

Those five keys are the whole list:

- **`branch_prefix`**: the same rules as in `config.toml`. An unusable value
  is ignored with a reason, and your own configured prefix applies instead.
- **`default_worktree`** and **`default_placement`**: as in `config.toml`.
- **`default_base`**: the base new worktrees start from. It has to name a
  commit in each clone that uses it, or that clone falls back to `HEAD` with
  a note. A fresh clone has most branches only as `origin/<name>`, so write
  `"origin/develop"` rather than `"develop"` unless everyone has a local
  `develop`.
- **`linear_branch_name`** (default: `true`): whether a selected Linear
  issue's own branch name is used. Set it to `false` in a repository with its
  own branch naming. The branch is then derived from the title and
  `branch_prefix`, while the issue still seeds the title and prompt.

**This file is a trust boundary.** It arrives with `git clone`, so it may
only choose among values you could have picked in the form yourself. It may
never name a command, a path outside the repository or a credential; if it
could, cloning a repository would be enough to run code on your machine.

So everything else in it is ignored and reported, with the reason. That
includes every other key `config.toml` accepts: `[agents.extra_args]` and
`[agents.options]` (they become part of the agent's command line),
`[policy]` (it decides a session's model, effort and permission mode),
`[agents] favorites` and `default` (a repository does not choose which
agent runs on your machine), `[linear] prompt_template` (it would become the
agent's first instruction), `[reaper]` (it would add an instruction to the
prompt), `[worker]` (it names a command to run), `[machine]` (a repository
does not choose which host runs your code), `[suggest]` (it decides where
your prompts are sent), `[linear] api_key` and `api_key_cmd`, and all of `[clauth]`,
`[timeouts]`, `[palette]` and `[worktree]`. The last matters most:
`trust_repository` waives a git safety check, and whether a repository is
safe can never be decided by the repository. A misspelled key and a file that
does not parse are ignored the same way, and never block the form.

The report is on the `project` row's panel, one line per ignored key,
because the project row decides which repository's file applies:

```
  ignoring agents.extra_args: it becomes part of a launched agent's command li…
  ignoring linear.prompt_template: it would become the agent's first instructi…
```

`create` prints the same lines on stderr.
