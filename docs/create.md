# Headless `create`

`herdr-draft create` makes the same session the popup makes, without the
popup: for scripts, and for agents that hand work to a new session. It
resolves everything you leave out exactly the way the form does.

> **`create` creates for real, with no confirmation.** herdr exports
> `HERDR_WORKSPACE_ID`, `HERDR_TAB_ID` and `HERDR_PANE_ID` into every pane's
> shell, so running `create` in any pane of your normal herdr session builds
> a real worktree, space and agent there. Use `--dry-run` to see what a
> command would do first.

`create` does not move your view. The space, tab or split it opens appears
in herdr's sidebar, and you stay where you were, so a script or an agent
can make sessions while you keep working. The popup is different: there you
asked for the session yourself, so herdr takes you to it.

## Finding the binary

`herdr-draft` is not on your `PATH`. herdr builds it into `bin/` inside the
plugin's install directory, and reports that directory as `plugin_root`:

```bash
root=$(herdr plugin list --json --plugin zvibaratz.draft | jq -r '.result.plugins[0].plugin_root // empty')
"$root/bin/herdr-draft" create --help
```

The examples below write plain `herdr-draft`. The function under
[Export the plugin environment](#export-the-plugin-environment) finds the
binary this way and sets what it needs, so with it in your shell's startup
file they work as written.

## Examples

```bash
# A worktree session on a branch derived from the title
herdr-draft create --title "fix login redirect loop" --worktree

# No worktree, in a pane beside this one
herdr-draft create --title "triage" --no-worktree --placement split-here

# A prompt from stdin, and this session's options
git log -1 --format=%B | herdr-draft create --title "revert" --prompt - \
  --model opus --effort high --permission-mode plan

# See what a create would make, and make nothing
herdr-draft create --title "design the cache" --dry-run --json
```

## Export the plugin environment

herdr gives a plugin it launches two directories, `HERDR_PLUGIN_CONFIG_DIR`
and `HERDR_PLUGIN_STATE_DIR`, but does not put them in ordinary panes.
Without them `create` cannot see your `config.toml` or your remembered
choices, so it is refused, with exit 2 and nothing made, and a dry run is
refused the same way:

```text
herdr-draft create: HERDR_PLUGIN_CONFIG_DIR and HERDR_PLUGIN_STATE_DIR are not
set, so your config.toml and remembered defaults cannot be read; nothing was
created. Run it with the plugin's environment in the same command:
HERDR_PLUGIN_ID="zvibaratz.draft"
HERDR_PLUGIN_CONFIG_DIR="$(herdr plugin config-dir zvibaratz.draft)"
HERDR_PLUGIN_STATE_DIR="${XDG_STATE_HOME:-$HOME/.local/state}/herdr/plugins/zvibaratz.draft"
(docs/create.md, "Export the plugin environment")
```

It used to go on from built-in defaults behind a warning. That started a
pinned account through the built-in `clauth start` whatever your
`[clauth] launcher` said, and skipped
[the folder-trust check](#the-folder-trust-check).

Set them for `herdr-draft` alone rather than exporting them from your shell's
startup file. Other plugins read the same variable names, so a global export
would hand them herdr-draft's directories, or leave herdr-draft reading
theirs. A small function does it per call:

```bash
herdr-draft() {
  local root
  root=$(herdr plugin list --json --plugin zvibaratz.draft | jq -r '.result.plugins[0].plugin_root // empty')
  HERDR_PLUGIN_ID="zvibaratz.draft" \
  HERDR_PLUGIN_CONFIG_DIR="$(herdr plugin config-dir zvibaratz.draft)" \
  HERDR_PLUGIN_STATE_DIR="${XDG_STATE_HOME:-$HOME/.local/state}/herdr/plugins/zvibaratz.draft" \
    "$root/bin/herdr-draft" "$@"
}
```

It works in zsh and bash. These are the same directories the popup uses, so the popup and `create`
share one configuration and one memory.

An agent that runs `create` does not read this page; the
[`/spawn` skill](spawn-skill.md) carries these exports for it.

`HERDR_PLUGIN_ID` says whose the other variables are. A shell started inside
another plugin's pane can inherit that plugin's `HERDR_PLUGIN_*` variables,
so `create` uses them only when the id is `zvibaratz.draft`. With a
different id, or none, it is refused the same way, rather than read another
plugin's configuration or write into its state, and the line says whose
the environment is.

All three are needed. To run on built-in defaults on purpose, point the two
directories at empty ones, with the id.

## Flags

`herdr-draft create --help` prints the same list.

| Flag | Meaning |
|---|---|
| `--project DIR` | project directory (default: the working directory) |
| `--title TEXT` | session title; required unless `--issue` supplies one |
| `--prompt TEXT` | initial prompt; `-` reads it from stdin |
| `--branch NAME` | worktree branch (default: derived from the title). It asks for a worktree, whatever a default says: refused with `--no-worktree`, and outside a git repository |
| `--base REF` | the commit a worktree starts from (default: `HEAD`). It asks for a worktree as `--branch` does, and is refused where `--branch` is |
| `--worktree` / `--no-worktree` | create a git worktree, or not |
| `--reap` / `--no-reap` | end the prompt with pane-reaper's instruction and mark a new space as pane-reaper's to close, or neither (default: off, or `[reaper] mark_ready`) |
| `--worker` | the session reports to the pane this command runs in, not to you: once it is up, [`[worker] mark_cmd`](configuration.md#worker) records that. Refused without a `mark_cmd`, outside a herdr pane, and on another machine |
| `--placement WHERE` | `new-space`, `tab-here`, `split-here` or `tab-in`: where a session without a worktree lands |
| `--workspace ID` | the space `tab-in` opens its tab in, instead of the one holding the project (implies `--placement tab-in`) |
| `--agent KIND` | agent kind to start, such as `claude` |
| `--model NAME` | an alias (`fable`, `opus`, `sonnet`, `haiku`) or a full model id such as `claude-opus-5[1m]` |
| `--effort LEVEL` | `low`, `medium`, `high`, `xhigh` or `max` |
| `--permission-mode MODE` | `manual`, `plan`, `acceptEdits` or `auto` |
| `--class NAME` | a class of work from the [policy's table](configuration.md#policy): it supplies the three options above, and any of them given as a flag still wins, but a `--permission-mode` never raises the class's mode (exit 2). See [Classes](#classes) for the seat rule and the exceptions |
| `--accept NAMES` | with `--class`: go ahead on the [exceptions](#exceptions) named (`window`, `machine`, `extra-args`), comma-separated or the flag repeated. `window=ACCOUNT` is a yes about that account's window alone |
| `--settings FILE` | a Claude Code settings file this session alone starts with, passed as `claude --settings FILE` after everything else. Claude only, not on another machine; see [A settings file](#a-settings-file) |
| `--account NAME` | clauth account to pin (claude only); `auto` asks your [account picker](account-picker.md). Not on another machine |
| `--machine NAME` | the herdr machine the session runs on: `local`, or one `config.toml`'s [`[machine]`](configuration.md#machine) names. Unset, `[machine.paths]` decides |
| `--issue ID` | seed the title, branch and prompt from a Linear issue |
| `--json` | print one JSON object instead of a line |
| `--dry-run` | check everything a create would, report what it would make, and stop |
| `--on-failure WHAT` | `keep` or `clean`: what to do with a session that failed partway (default: `keep`) |

`--worker` is one of two flags about the session itself with no control in
the form behind it; [`--settings`](#a-settings-file) is the other. A session made in the popup was asked for by a person, and
a person is who a session reports to unless something says otherwise; only
a command an agent runs can hand its questions to that agent.

### A settings file

`--settings FILE` starts this one session with an extra Claude Code
settings file, the way `claude --settings FILE` does: what it turns off or
on applies to that session and to no other. A caller that starts many
sessions uses it to hand each a lean profile (fewer plugins, servers and
skills loaded before the first turn), where `[agents.extra_args]` would
reach every session `create` starts, and `--class` refuses it there.

```bash
herdr-draft create --title "fix the flaky test" --worktree --class routine \
  --settings ~/handoffs/board/row-settings.json --prompt - < brief.md
```

The file is checked before anything is made: one that does not exist, is not a
regular file (a directory, a pipe such as `<(jq …)`), or is not a JSON
object is refused with exit 2, and so is
`--settings` for an agent other than `claude`, for a session on another
machine (the file is on this one), and beside an `[agents.extra_args]` that
already passes `--settings`. A relative path is this command's, made
absolute before the agent's shell, which starts in the session's own
directory, sees it. `--json` names the file in `agent_settings`, and
`agent_args` ends with the two arguments the agent receives.

Like `--worker`, it has no control in the form. The popup starts a session
in your repository's own settings, and a settings file per session is a
choice made by a command that starts many.

`--model`, `--effort` and `--permission-mode` are the form's `options` row.
They apply only to an agent kind that declares them, which today is
`claude`, and are refused with exit 2 for any other. `inherit` sends no flag
of its own, even when `config.toml` sets a default for that option, though
`[agents.extra_args]` can still pass one:

```bash
herdr-draft create --title "quick fix" --model sonnet --effort inherit
```

`--class` names the kind of work in place of the three options, so a caller
that knows what it is handing over chooses nothing else. The built-in
classes are `coordinator`, `design`, `critical`, `routine`, `reviewer` and
`mechanical`, and [`[policy]`](configuration.md#policy) in `config.toml`
changes one or adds your own. A class replaces what `config.toml` and
`[agents.extra_args]` would have supplied for those options. An option flag
beside it wins, with one limit below: a `--permission-mode` lowers the
class's mode and never raises it. That is how a caller running in `plan`
mode keeps a new session from starting in a more permissive one:

```bash
herdr-draft create --title "rebase the branch" --class mechanical --permission-mode plan
```

Like `--worker`, it has no control in the form: it resolves to the three
options the `options` row already offers, and a person at the form picks
those by hand. Claude only; an unknown class is refused with exit 2 and the
list of classes the table holds.

## Classes

A class does two more things than set three options. Both exist so that a
caller with nobody at the keyboard, such as a scheduler, can pass one flag
and be safe.

**The account.** With `--class` and nothing else pinning the account (no
`--account`, and no `[clauth] default` that names a profile), `create` asks
your [account picker](account-picker.md) when one is configured, as
`--account auto` does. An unpinned session's account is not known before it
starts, so there would be nothing to check.

### The seat rule

Fable can be inside an account's plan limits on one account and bill usage
credits on another. So a session that would launch with Fable under
`--class` starts on it only where the account shows Fable inside its limits:

- the account reports Fable's own usage window (`7d fable`),
- that window is the one now running, and below 100%, and
- when a picker chose the account, it called the pick `eligible`.

Anywhere else the session starts on **Opus at `xhigh`**. No question is
asked. That includes every case where nothing can be read: no account
pinned and no picker, `--account active`, clauth missing or failing, and a
session on another machine, which uses that machine's own login. stderr says
so, and `--json`'s `policy.fallback` carries the same:

```console
$ herdr-draft create --title "review the design" --class reviewer
herdr-draft create: class reviewer: starting opus at xhigh in place of fable: alpha-1's 7d fable window is 100% used
```

When a picker chooses the account and Fable is not inside, the picker is
asked again for an Opus session, since it may choose another account. If it
refuses that too, the create is refused (exit 2), as `--account auto` is.

The rule covers the model the session would launch with, whoever named it:
`--class routine --model fable` falls back too. To start Fable regardless,
leave out `--class` and pass the three options. An `--effort` beside the
class is kept. A session that names no model at all is not covered: with
`--model inherit` beside the class and no `--model` in `[agents.extra_args]`,
claude's own settings choose the model, and `create` cannot see which.

For a pinned account the evidence is clauth's status. A reading clauth marks
`stale` is one it no longer trusts, so it is no evidence that Fable has
room: the session falls back, and stderr says the reading may be out of
date. clauth's status does not report an account's spend cap either. A
picker can know more, and its `eligible` is what says so.

### Exceptions

An exception is something a class does not decide. `create --class` refuses
on one by itself, with **exit 6**, the reason on stderr and nothing created:

| name | fires when |
|---|---|
| `window` | a usage window that limits the session's model (`5h`, `7d`, or the model's own) is at 95% or more, or the picker did not call its pick `eligible` |
| `machine` | `--machine` names a machine other than the one `config.toml` resolves for the project |
| `extra-args` | `[agents.extra_args]` passes the agent any argument beside the session's options |

```console
$ herdr-draft create --title "rebase the branch" --class mechanical
herdr-draft create: exception window: alpha-1's 7d window is 96% used
herdr-draft create: nothing was created. A class does not decide this: ask a person, then repeat the command with --accept window=alpha-1
```

A caller that asked a person and got a yes repeats the command with the
`--accept` the refusal printed. Several exceptions are printed together, and
each needs naming: `--accept window=alpha-1,extra-args`, or the flag twice.

**A yes to `window` is about one account.** `window=alpha-1` lets alpha-1's
window through and no other account's. With an account picker the real pick
can be another account: if that one's own window fires, the create exits 6
again, about that account. That refusal prints the whole value to repeat
with, the yes already given and then the new one
(`--accept window=alpha-1,window=beta-2`), as every refusal after an
`--accept` does: copy it and no earlier yes is dropped. Where the picker
chooses the account, a bare
`--accept window` is refused (exit 2), since it would cover whichever
account the picker hands out. With `--account` pinned it stands.

`--json`'s
`policy.exceptions` lists the ones that fired and were accepted. A scheduler
never passes `--accept`, so it declines with no flag of its own. The
[`/spawn` skill](spawn-skill.md) is the other kind of caller: an agent
dry-runs once with the class, creates on exit 0, and asks you only on
exit 6.

- **`window`** reads the account the picker chose, or clauth's status for a
  pinned or unpinned one. A window whose reset time has passed is not
  counted. A reading clauth marks `stale` still counts, because a window
  can only have filled further since. With no usage reading at all it does
  not fire, and stderr says the windows were not checked.
- **`machine`** compares machines, not names: the configured machine under
  its label, its id or its ssh target is no exception.
- **`extra-args`** is every argument left once the session's options have
  displaced their own flags, and not a list of flags known to widen
  permissions, which would go stale with the agent's releases.

**No pick is spent on a refusal.** With a picker, the account is read on the
picker's dry run first, and the pick that records itself is made only once
nothing is left to refuse. That pick is read again, because the picker may
answer differently the second time: a Fable session falls back on the
account it got, and a `window` exception that appears only then still exits
6, and says the pick is spent. `policy.exceptions` reports the `window` of
the account the session got, not the one the dry run named.

`--accept` needs `--class`, and takes only the three names, with an account
beside `window` alone; anything else is exit 2.

**A flag beside a class lowers its mode and never raises it.** A
`--permission-mode` more permissive than the class's own is refused with
exit 2: a class your `[policy]` holds to `plan` does not start in
`acceptEdits` because the caller ran under it. `plan` and `manual` rank the
same, below `acceptEdits`, below `auto`. `--permission-mode inherit` is
refused too, beside any class that holds a mode: it leaves the mode to the
agent's own settings, which `create` cannot show to be within the class's.
To start above a class, name the three options without it.

## How unset values resolve

Anything you do not pass resolves the way the form resolves it: this
project's memory, then the repository's `.herdr-draft.toml`, then your last
choices anywhere, then `config.toml`, then the built-in default. See
[Where defaults come from](configuration.md#where-defaults-come-from). The
project directory defaults to the working directory.

A successful `create` records what it used, exactly as a submit from the
popup does, so the popup's next open defaults to it too.

`create` refuses what the form refuses, before anything is created (exit 2):
a worktree branch that already exists, a title an open space already
carries, a branch name git cannot use, an empty `--branch`, a `--branch`
or a `--base` beside `--no-worktree` or outside a git repository (no flag
checks a branch out, and both describe a worktree), either one beside
`--workspace` or a `--placement` other than `new-space` (the worktree
they ask for has its own space: [Placement](#placement)), and a pinned
account whose credential clauth reports as revoked. Keys a repository's
`.herdr-draft.toml` is not allowed to set are listed on stderr.

### Titles and prompts

A title is kept to what the form's `title` row holds: a tab, CR or LF
becomes a space, other control characters and invalid UTF-8 are dropped, and
the result is cut to 32 characters. That applies to a `--title` and to the
title `--issue` takes from Linear. A line on stderr says so whenever it
changes the title.

A prompt keeps its newlines and tabs. Other control characters are removed,
and Windows (CRLF) and lone CR line endings become plain newlines. The same
applies to a prompt seeded from a Linear issue.

### Worktrees and bases

`--branch` and `--base` describe a worktree and nothing else, so either one
asks for it. Given with neither `--worktree` nor `--no-worktree`, the
session gets a worktree even where a default has turned it off (this
project's memory, the repository's `.herdr-draft.toml`, your last choice
anywhere, `config.toml`), and `provenance` gives the worktree as `flag`.
That is what the form does: its branch and base can only be reached with
the worktree on. Beside `--no-worktree`, or outside a git repository,
either flag is refused (exit 2): the session would otherwise start on
whatever its checkout has, with the branch or base dropped.

`--base HEAD`, `--base @` and any other spelling of HEAD's own commit mean
no base: the worktree starts from the commit the project is on. A `--base`
that names no commit in the project is refused (exit 2) before anything is
created.

**Inside a linked worktree**, such as another session's, the project is that
checkout. herdr cannot create a worktree from a linked checkout, so a new
worktree is created from the repository's main checkout, with its base
resolved in the linked one: `HEAD` means the commit you are on there. With
no base chosen, `--json` reports that commit as `base`, and it is never
remembered. Without a worktree, the session runs in the linked checkout
itself. The popup behaves the same way. A bare repository has no main
checkout to create from, and herdr's refusal stands.

A session's branch does not track the remote branch it was cut from.
`create --base origin/develop` gives a branch with no upstream until its
first `git push -u`. If removing the upstream fails, the create still
succeeds, and its worktree line on stderr gives the command that finishes
the job (`git branch --unset-upstream <branch>`).

A `--reap` session's new space is marked for pane-reaper, with or without a
worktree: see [`[reaper]`](configuration.md#reaper) for the token and for
the spaces that are never marked. If the mark fails, the create still
succeeds and exits 0. Without a worktree, the space's line on stderr
(`failed, continuing`) gives the command that marks it; a worktree's space
closes on its linked record anyway, so its line does not mention the mark.

### Placement

A worktree session always runs in the worktree's own space. `--placement`
therefore applies only with `--no-worktree`: with a worktree, any
`--placement` other than `new-space`, and `--workspace`, are refused
(exit 2), and a remembered or configured placement does not apply.

`tab-here` and `split-here` need to know where "here" is, and read
`HERDR_WORKSPACE_ID`, `HERDR_TAB_ID` and `HERDR_PANE_ID`, which herdr sets in
every pane's shell. `new-space` needs none of them, and neither does
`tab-in`, which names its space outright: the one already open on the
project, or the one `--workspace` gives. A missing variable is named in the
error.

### Machine

`--machine` picks the herdr machine the session runs on. Left off, the
project's directory decides through `config.toml`'s `[machine.paths]`, then
`[machine] default`, then `local`. Only `local` and the machines that table
names are accepted. A saved machine it never mentions is refused (exit 2),
as the form's row would never offer it.

Pass `--machine local` for a session that has to run here: one that drives
this machine's browser, or talks to a device plugged into it.

On another machine, before anything is created, `create` asks herdr to reach
it and asks it over ssh whether the project is there, at the same path under
its home. An unreachable machine is exit 3, and the line quotes the reason
and names `--machine local`. A probe that does not answer within thirty
seconds is exit 5, and a machine without the project, or with a different
repository at that path, is exit 2. Nothing falls back to this machine. The
session then:

- opens in a new space there, so `--placement` other than `new-space`, and
  `--workspace`, are refused (exit 2);
- is cut, with a worktree, from origin's copy of the base after a fetch on
  that machine, so `HEAD` means origin's default branch, a local branch
  means origin's branch of that name, and anything origin lacks is refused;
- uses that machine's own login, so `--account` is refused and
  `[clauth] default` does not apply.

See [Sessions on another machine](configuration.md#sessions-on-another-machine).

## Output

Progress goes to **stderr**, one line per step. The result goes to
**stdout**, and nothing else does, so `$(herdr-draft create ...)` is either a
session or empty:

```
created workspace=w3 tab=w3:t2 pane=w3:p3 checkout=/path/to/checkout agent=claude branch=you/fix-login-redirect-loop
```

The ids name where the **agent** is, which is where you send its next
keystroke. `--json` also reports the space the run created, as `space_*`.
The two differ in one case: when herdr answers with a space that was already
open on the same checkout, the agent gets a fresh tab in it rather than that
space's existing pane.

### `--json`

One object on stdout. Keys that do not apply are left out, so test for
presence.

| Key | Meaning |
|---|---|
| `ok` | whether every step ran |
| `dry_run` | `true` for a `--dry-run` report |
| `error`, `failed_step` | what failed, and at which step |
| `title`, `project_dir`, `agent_kind`, `placement`, `worktree`, `branch`, `base` | what the session is |
| `account` | the pinned clauth profile, when one is pinned |
| `machine` | where the session runs: `selector` (`local`, or the name used), and for another machine its profile `id` and `label` |
| `workspace_id`, `tab_id`, `pane_id` | where the agent is |
| `space_workspace_id`, `space_tab_id`, `space_pane_id` | the space the run created, which `--on-failure clean` acts on |
| `checkout_path` | the worktree's directory |
| `prompt_status` | `sent`, `unsent` or `unconfirmed`, whenever there was a prompt; see [Prompt delivery](#prompt-delivery) |
| `prompt_sent` | `true` or `false`; absent when the status is `unconfirmed`, or there was no prompt |
| `unsent_prompt`, `unconfirmed_prompt` | the prompt text, returned when it was not confirmed delivered |
| `mark_ready` | `true` when the prompt carried pane-reaper's instruction |
| `worker` | with `--worker`: `lead_pane_id`, the pane the session reports to, and after a create `marked`, which is `false` with the mark command's words in `mark_error` when the mark failed. The create still exits 0 then. A dry run has no `marked` |
| `agent_options` | the session options you chose, such as `{"effort": "high"}` |
| `launch_options` | what the agent's command line carries for each option, including values `[agents.extra_args]` passes |
| `policy` | with `--class` only: the `class`, and the `source` of its values, `built-in` or `config.toml`. `fallback` when the [seat rule](#the-seat-rule) changed the model: `from`, `model`, `effort` and `reason`. `exceptions` when `--accept` let one through: each `name` and `reason`, and for a `window` the `account` it is about |
| `agent_args` | the whole argument list passed after the agent's command |
| `agent_settings` | with `--settings` only: the settings file, as an absolute path |
| `account_usage` | dry run only: the billed account's `profile` and its usage `windows` (`label`, `utilization_pct`, `resets_at`); absent for a session on another machine, which bills its own login |
| `account_pick` | with `--account auto` only: the `class` and `reason` an account picker gave a pick it made with a reservation; absent for an ordinary pick. stderr carries the same on an `account picker:` line |
| `on_failure`, `cleaned`, `clean_refused` | what happened to a failed session, and why a clean was refused |
| `deleted_branch`, `deleted_branch_tip` | a branch the clean deleted, and the commit it pointed at |
| `kept_branch`, `kept_branch_reason` | a branch the clean left in place, and why |
| `provenance` | where each value came from |

**`provenance`** maps each value to its source: `flag` for one you passed,
a file name (`projects.json`, `.herdr-draft.toml`, `last-used.json`,
`config.toml`), `built-in`, `herdr workspace list` for a `tab-in` chosen
because the project's space is open, `worktree` for the placement a worktree
decides, `checkout` for a base that is a linked worktree's current commit,
`extra_args` for an option `[agents.extra_args]` supplies, and `policy`
for an option the `--class` set. Options appear under `option.<name>`, such
as `option.effort`.

**`agent_args`** is what `create` passes after the agent's command. The pane's
shell resolves that command, so a shell function named after the agent, or a
[`[clauth] launcher`](configuration.md#launch-and-launcher), can still change
what arrives.

**`account_usage`** is absent whenever it cannot be known: another agent
kind, clauth off, missing or failing, or a profile clauth does not report.
Absent means unknown, not "has room".

**With `--json`, exits 2, 3, 5 and 6 print nothing on stdout.** The reason is on
stderr, as it is without `--json`. A caller piping into `jq` gets empty input
for those exits, so check the exit code first.

## The folder-trust check

Claude Code asks, once for each account and folder, whether it may trust the
folder. In the popup you answer it. A session `create` starts has nobody
there: it stops at the question with an empty pane and its prompt unsent,
after the worktree and the pane were made.

With [`[clauth] account_config_dir`](configuration.md#account_config_dir) set,
`create` reads the account's own record first and refuses, with exit 2 and
nothing made, when the question would be asked:

```text
herdr-draft create: account work-2 has not accepted Claude Code's folder-trust
question for /home/you/src/thing, so the session would stop at it with nobody
to answer; nothing was created. Accounts that have: work-1, home-1; pass one
this project may bill with --account. To give work-2 the folder, start a
session there from the popup, which waits for the answer, or open Claude Code
in it once on that account
```

(One line on stderr; wrapped here.) `create` grants no trust and writes to no
account's files: trust stays an answer a person gives in Claude Code.

- **Which accounts it names.** Every account clauth reports whose record
  says yes for the folder. They are not filtered by what a project may bill:
  that is the caller's to know.
- **`--account auto`.** The picker cannot be told to leave an account out, so
  an untrusted pick refuses like a named one. With `--class` the picker's dry
  run is checked first, with nothing spent, and then the real pick. Without a
  class only the real pick names the account, so the refusal says that pick
  is spent. When no account at all trusts the folder, `create` refuses before
  any pick; that needs every account's record read, so with one unreadable it
  goes on to the pick.
- **Retrying `--account auto --class` gets the same account.** A dry run
  writes nothing to the picker's ledger, so a class refused on its dry pick
  is offered the same account on the next try, until a real pick elsewhere
  or a change in usage moves the ledger. Retry with one of the accounts the
  refusal names, through `--account NAME`, where the project may bill it.
  Without a class every refusal spends a real pick, so a retry most likely
  lands elsewhere.
- **`--dry-run`** makes the same check, so a dry run that passes is a create
  that will not stop at the question, but for what the rule below leaves
  out.
- **A record that cannot be read** (no file, no permission, not the JSON
  Claude Code writes) refuses and says why. It is never taken for a yes.
- **No check** for a session that names no account, which includes every
  agent other than Claude and every session on another machine.

**The rule, and where it came from.** It follows the one Claude Code
[documents](https://code.claude.com/docs/en/permissions#project-allow-rules-and-workspace-trust),
checked against accounts' own records on versions 2.1.346 and 2.1.348 and
against what 2.1.348 asks. It is stricter in one place and leaves three
things out, all named below:

- In a git repository, the question is about the repository, and its answer
  is recorded for the repository's own folder, wherever in it the session
  starts. A yes for a folder above does not count, so an account that trusts
  `~/src` and has never opened the clone `~/src/thing` is asked there.
- **Stricter on purpose:** a yes recorded for a folder inside the repository,
  or for a worktree's own path, does not count here. Claude Code starts there
  without asking, unless that folder's own settings hold allow rules. In a
  repository this check does not read those settings, and a refusal makes
  nothing.
- A folder that holds a `.git` is a repository to Claude Code even when git
  does not accept it: a project folder around a bare `.git`, a worktree whose
  repository is gone, an empty `.git` folder inside another repository. It is
  asked about itself, and no folder above counts.
- In a git worktree, the question is about the repository the worktree
  belongs to, by the same rule.
- A submodule is a repository of its own. A session in its checkout is asked
  about that folder, and one in a worktree of it about its git directory
  (`.git/modules/<name>` in the superproject): a yes for one is not a yes for
  the other. To give an account the second, say yes in a worktree of the
  submodule. Claude Code opened in the git directory itself asks about the
  superproject.
- Outside a repository, a folder is not asked about when the account's
  record says yes for it or for a folder above it.
- **A folder that grants something needs a yes of its own.** Outside a
  repository, a yes for a folder above is not enough when the start folder's
  `.claude/settings.json` holds an `allow` rule or an entry in
  `additionalDirectories`: Claude Code asks again, and the refusal says this is
  why. Deny and ask rules, hooks and the settings of a folder between do not
  count. `.claude/settings.local.json` is your own file and counts only when it
  or `.claude` is a link.
- Claude Code stops at a settings file it does not accept with a dialog about
  the file, whatever the account trusts. Where this check reads such a file
  (outside a repository, the ones named above), it refuses and names it when
  the file cannot be read, is not a regular file, is larger than 2 MiB or is
  not JSON, or when its `permissions`, `allow` or `additionalDirectories` is of
  the wrong kind.
- **Left out, a question this check passes:** outside a repository, where the
  yes is for a folder above, Claude Code also asks again when a `.mcp.json` in
  the start folder **or in any folder above it**, the trusted one and those
  above that included, names a `headersHelper`. It does so whether or not the
  account has approved that server. A yes for the start folder itself ends it.
  This check reads no `.mcp.json`.
- **Left out, other settings dialogs:** a settings file with a wrong value
  anywhere else (`"defaultMode": "nonsense"`), with a rule Claude Code rejects
  (`"Bash("`), or a broken `settings.local.json` that is no link. Claude Code
  stops at each, and this check passes it. In a repository it reads no
  settings at all.
- **Left out, every other dialog** Claude Code can open with, such as the one
  about a new server in `.mcp.json`. This check is about the folder-trust
  question.
- Folders are compared by their real paths. Claude Code starts in the real
  folder and records answers under real folders, so a project given through
  a link (`~/handoffs` for `~/Projects/handoffs`) is judged on the folder the
  link points at, and the refusal names both.

If a later Claude Code changes the rule and this check refuses a create that
would have gone through, remove `account_config_dir` to switch it off.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | created; with `--dry-run`, would create |
| 1 | the plan started and failed, and part of the session may exist (`--on-failure` applied) |
| 2 | bad usage, or a request that cannot be resolved; nothing was created |
| 3 | herdr, or the machine `--machine` resolved to, is unreachable, found before anything was created |
| 4 | the plan's first step failed before making anything: nothing exists |
| 5 | a check did not answer in time; nothing was created |
| 6 | `--class` met an [exception](#exceptions) a class does not decide; nothing was created |

**Exit 4 needs evidence.** It means herdr refused the first step before
acting, or was never asked. A worktree step herdr fails after git has run
can leave the branch, its checkout and even a space behind, so that is exit
1, and `clean_refused` says there is no space for `--on-failure clean` to
remove. Under `--json`, exit 4 still prints the object, with `ok: false`,
`failed_step` and `error`, and no ids.

**Exit 5 is the one that is not yours to fix.** Every question `create` asks
git before it starts (does the directory exist, is it a repository, what are
its root and main checkout, does the branch exist, what commit does the base
name) gives up after **thirty seconds** instead of waiting forever on a
stalled network drive. With `--issue`, two more questions leave the machine:
the `api_key_cmd` that reads your Linear key gets **sixty seconds**, since a
password manager may be waiting for your approval, and the Linear request
itself gets thirty. The line on stderr says which question ran out.

Read that line before retrying. A stalled mount answers a retry exactly as it
answered the first attempt, so report it to whoever owns the mount. Linear,
or a password manager waiting on an approval, may well answer next time. A
different flag helps in neither case.

Reading clauth's status, for `--account` or a `--dry-run --json` report, is
bounded at thirty seconds too, but a timeout there does not refuse: the create carries on
without it, as it does for any clauth failure. Calls to herdr itself are not
bounded. None of these limits is configurable.

## `--dry-run`

A dry run makes every check a create makes, with the same exit 2, 3, 5 and 6
and the same reasons, then prints what it would create and stops. Nothing is
created and nothing is remembered.

```console
$ herdr-draft create --title "design the cache" --effort max --permission-mode plan --dry-run
would create title="design the cache" agent=claude branch=you/design-the-cache base=HEAD effort=max permission_mode=plan
```

With `--json`, it prints the object a create would, with `dry_run: true`, no
ids and no `prompt_status`, plus `account_usage`. `--account auto` asks your
picker with the picker's own `--dry-run`, so a preview uses up no account,
though the real pick can come out differently.

## Prompt delivery

`prompt_status` says what became of the prompt, and it has three values
rather than two:

| `prompt_status` | `prompt_sent` | The text comes back as | What to do |
|---|---|---|---|
| `sent` | `true` | — | nothing |
| `unsent` | `false` | `unsent_prompt` | read the pane, then resend |
| `unconfirmed` | absent | `unconfirmed_prompt` | read the pane; **never resend blind** |

**`unsent`** means herdr never accepted the text. Either herdr-draft refused
to type into the pane, because it was showing a dialog or had not finished
drawing, or the create stopped before the prompt step. It is not permission
to resend blind: typing into a dialog lets the prompt's Enter answer it.
Clear whatever the pane shows first. If there is no pane, the text is simply
yours to reuse.

**`unconfirmed`** means the text may already be in front of the agent.
Delivery is unknown when:

- herdr's wait for the agent to take the prompt ran out before it saw the
  agent react. That takes a `prompt_wait_ms` under five seconds, because
  herdr reports no reaction within five seconds as a stall instead.
- the send stalled twice. herdr-draft sends once more after a stall, and
  herdr types the text before it starts watching, so the pane may hold two
  copies.
- a stall left the prompt in the agent's input box. herdr-draft pressed
  Enter on it rather than typing it again, and the agent still did not
  react. The text is most likely still in the box: press Enter in the pane.
- a stall, and the agent was showing something other than its input box,
  such as a dialog or an error. herdr-draft did not type the prompt again,
  because the agent may be holding the first copy behind what it shows. Once
  the box is back, check it: if the prompt is there, press Enter in the pane.
- a stall, and the agent's input box held more than the screen showed
  without showing the prompt's end, or without room above for its start.
  herdr-draft pressed nothing and typed nothing, because the box may hold
  only part of the prompt. Read the pane, and press Enter there only once
  you have seen the whole prompt in the box.
- the send went out, and the pane afterwards showed a dialog with none of the
  prompt on it, or stopped answering, which usually means the agent exited.
- herdr failed the send partway through, and cannot say how much it typed.
- anything failed after the text had gone out.

Resending an unconfirmed prompt is how a working agent gets its instructions
twice. Read the pane first.

## When a create fails

`--on-failure keep` (the default) leaves whatever the run made, and reports
its ids. `--on-failure clean` removes what this run created: the tab for
`tab-here` or `tab-in`, the pane for `split-here`, and the space or the
worktree otherwise. It never closes the repository's own space, which herdr
opens alongside a repository's first worktree.

`clean` is **refused**, with the reason in `clean_refused`, when the prompt
is `unconfirmed`: an agent may be working in there right now. The ids are
reported either way, so nothing is left without a way back to it.

**A cleaned worktree takes its branch with it**, so a retry with the same
title is not refused over a branch the failure left behind. The branch is
deleted only when all of these hold:

- this run made it. A branch that already existed, or that could not be
  checked, is kept.
- it holds no commit its base does not. A checkout with commits of its own
  refuses the whole clean, and `clean_refused` names the base you chose with
  the short id of its commit: `worktree has 1 commit(s) not on main (78803a0)`.
- nothing else holds its commits once the checkout is gone. The agent keeps
  running while herdr removes its checkout, so a commit can still land.

`deleted_branch` and `deleted_branch_tip` name what went:
`git branch <deleted_branch> <deleted_branch_tip>` puts it back. A branch
left in place is `kept_branch`, with `kept_branch_reason`; the clean still
happened, so `cleaned` is `true`, but a retry that derives the same branch is
refused until you remove it.

**A worktree on a branch it did not ask for is a failed create.** herdr
reports the branch git checked out, and herdr-draft holds it to the one it
asked for. `--on-failure` then applies as it does to any later failure, and a
clean keeps the branch git made, since nothing shows this run asked for it.
