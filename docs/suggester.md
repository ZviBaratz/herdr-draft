# Suggestions

`⌃G` in the popup fills in the form from your prompt: the project, the
title, whether the session gets a worktree, the model, the effort, and whether
to plan first. [The form](the-form.md#suggestions) shows what it looks like
and how to undo it. This page describes the file it learns your projects
from, what is sent, and how to put a program of your own in place of the
built-in one.

Nothing is sent until you ask: a suggestion is made only when you press `⌃G`,
or leave a changed prompt with `⇥` under `on_tab`.

## Settings

```toml
[suggest]                      # the table itself turns suggestions on
on_tab = false                 # ⇥ out of the prompt asks too
# account_dir = "~/src"        # pay with the account the picker gives this directory
# command = ["my-suggester"]   # argv, no shell: replaces the built-in suggester
```

- **`account_dir`** pays for every suggestion with the account your
  [account picker](account-picker.md) gives that directory, whatever project
  the prompt is about. It needs `[clauth] picker`. Without one, or with
  clauth turned off, every suggestion is refused with that reason. No other
  login is tried. [Paying from one pool](#paying-from-one-pool) says how.
- **`command`** replaces the built-in suggester whole, including how it is
  paid for. Setting `account_dir` as well refuses every suggestion.
  `command = []` is the same as leaving it out.

Only your `config.toml` can set these. A repository's `.herdr-draft.toml`
cannot, because they decide where your prompts are sent.

## Your projects: `projects.md`

A text file in the plugin's config directory, beside `config.toml`. You write
it, and herdr-draft only reads it, each time a suggestion is asked for.

```markdown
## Projects

- ~/src/acme-api: the public REST API; also called: the backend; work here: endpoints, auth, rate limits. Invoices go to billing-web.
- ~/src/billing-web: the billing site; also called: invoices, the export page; work here: anything a customer sees about money.

## Preferences

Small fixes: sonnet, medium effort. Anything about money: plan first.
```

- A project is one line: `- `, an absolute path or one from `~`, `: `, and
  what you would tell a new colleague about it.
- Everything under `## Preferences` is passed on as you wrote it.
- Text under any other `#` or `##` heading is never sent, so the file can
  hold notes.
- The file can be up to 64 KiB.

The file is optional, but it makes most of the difference: a directory's name
alone rarely says what people call the project. Projects you have created
sessions in, the one the form points at, and the repositories of your open
spaces are offered as well, without a description.

### Writing it with an agent

`herdr-draft skill map-projects` prints a Claude Code skill that writes the
map for you. Install it once, finding the binary as
[the spawn skill's install](spawn-skill.md#install) does:

```bash
root=$(herdr plugin list --json --plugin zvibaratz.draft | jq -r '.result.plugins[0].plugin_root // empty')
mkdir -p ~/.claude/skills/map-projects
"$root/bin/herdr-draft" skill map-projects > ~/.claude/skills/map-projects/SKILL.md
```

Then ask an agent session to map your projects, whenever you like. The first
time it asks which directories hold them, and keeps the answer under
`## Roots`. It reads each project's own `CLAUDE.md`, README, top-level listing
and git remote, and nothing deeper, writes one line a project, shows you the
difference, and saves only what you accept. It leaves out secrets, email
addresses and people's names, because the map goes with every suggestion.
Regenerate the file after upgrading; `herdr-draft skill --check <path>` tells
you when it is stale.

### Learning from your corrections

When you create with a value other than the one a suggestion put on the form,
herdr-draft notes both in `suggestions.json` in its state directory, with the
first 200 characters of the prompt. A suggestion you accepted, and a value it
never changed on screen, are not noted. A project you chose after the model
named none is, since the map was missing the words that would have found it.
Undoing a suggestion counts as changing each of its values back.

The skill reads the file and proposes lines and preferences that would have
avoided those corrections. The file keeps the last 100 entries, only you can
read it, it never leaves your machine by herdr-draft's doing, and deleting it
is safe.

### The log of every suggestion

Beside it, `suggestion-log.json` notes every ask, accepted or not: when you
asked, the first 200 characters of the prompt, how long the answer took to
reach the rows, what the suggester answered and what it changed on the form,
or why there was no suggestion. When you create from a suggestion, its entry
also notes what you created, and whether that was in the project the answer
named. An answer you replaced with another before creating is marked so.

It is how a suggester is measured on your own launches: how often the
session ends up in the project it named, and how fast it answers.
`docs/manual-smoke.md` has a command that prints those totals without any
prompt or project. The map skill does not read this file. It keeps the last
200 entries, only you can read it, it never leaves your machine by
herdr-draft's doing, and deleting it is safe.

## The built-in suggester

One call to `claude`, found on your `PATH`, with no tools and none of your
`CLAUDE.md`, skills, plugins or hooks. The question goes to it on stdin, never
on the command line, and it runs in the plugin's state directory, never in a
project. Claude Code normally replaces `@/some/file` in a prompt with that
file's contents. Here every `@` is sent in an escaped form, so a path in a
pasted issue stays text. Without `account_dir` it uses whatever login `claude` has in the
popup's environment.

### Paying from one pool

With `account_dir` set, the first `⌃G` of a popup asks your picker for an
account before the call:

```
<picker> --dir <account_dir> --json --strict --model sonnet --effort low
```

That is a real pick, which your picker records, because only a real pick
builds the account directory `claude` needs. It comes after the picker's
check, as every real pick does: the popup's opening preview makes that
check, and when the form has no `account` row, or another machine is
selected, the suggestion makes the `--dry-run` itself. A picker that failed
its check is not asked.

The account is kept until the popup closes, `⌃R ⌃R` included. When
`claude` itself reports that a call failed, such as one on an account whose
limit ran out, the next `⌃G` picks again. Nothing else does: a `claude` that
is not on your `PATH`, or an answer that is not JSON, says nothing against
the account. When the picker refuses, there is no suggestion, and the line gives
its reason: `no suggestion: the account picker refused: pool exhausted`.
Stopping a suggestion with `⌃G` does not stop a pick that is under way: its
account pays for the next one.

`claude` then gets that account's directory as `CLAUDE_CONFIG_DIR`, and from
the popup's environment only the home, path, user, locale,
temporary-directory, `XDG_*`, proxy and certificate variables. An
`ANTHROPIC_API_KEY`, or any other variable Claude Code would use to log in,
does not reach it.

What the environment cannot cover is a login Claude Code reads from a file
outside the account's directory. Managed settings, under `/etc/claude-code`
on Linux, still apply under `--safe-mode`, and an administrator's
`apiKeyHelper` or `env` there would pay in the account's place. With no such
settings, an empty account directory and the variables above give `claude
auth status` no login at all: that was measured on Linux with Claude Code
2.1.340, home directory and all. A suggestion is then paid for by the
picked account or not at all.

## Writing your own

A suggester is any executable that reads one JSON object on stdin and writes
one on stdout. It is run with the arguments you configured and nothing added,
without a shell, in the plugin's state directory (or an empty temporary one,
when there is none), with the popup's environment. Name a program on your
`PATH` or write its full path: `./my-suggester` and `~/bin/my-suggester` are
refused.

If your program passes the question on to an agent such as `claude -p`, deal
with `@` first: Claude Code replaces `@/some/file` in a prompt with that
file's contents, and the prompt may hold text somebody else wrote.

### The question

```json
{
  "version": 1,
  "prompt": "the export button does nothing on the second click",
  "prompt_cut": false,
  "project": "/home/you/src/acme-api",
  "projects": [
    {"path": "/home/you/src/acme-api", "about": "the public REST API; also called: the backend", "last_used": "2026-12-05"},
    {"path": "/home/you/src/billing-web", "about": "the billing site; also called: invoices", "last_used": null}
  ],
  "preferences": "Small fixes: sonnet, medium effort.",
  "set": {"effort": "max"},
  "offers": {
    "model": ["fable", "opus", "sonnet", "haiku"],
    "effort": ["low", "medium", "high", "xhigh", "max"]
  }
}
```

| key | what it is |
|---|---|
| `version` | `1`. It changes only when a program written for the old format would misread the new one, so ignore keys you do not know |
| `prompt`, `prompt_cut` | the first 8,000 characters of the prompt, and whether there were more |
| `project` | the directory the form points at. It can be a git worktree, and `projects` then lists its repository |
| `projects` | what you may choose from. `about` is `""` and `last_used` is `null` where nothing is known |
| `preferences` | that section of `projects.md`, or `""` |
| `set` | what the user has already chosen by hand: any of `project`, `title`, `worktree`, `model`, `effort` and `permission_mode`. An answer cannot change these, but the rest can fit them |
| `offers` | the models and efforts you may choose from. It is `{}` for an agent that has neither |

That is everything that is sent: no account names, issues, space names or
file contents.

### The answer

```json
{
  "project": "/home/you/src/billing-web",
  "title": "export button second click",
  "worktree": true,
  "model": "opus",
  "effort": "high",
  "plan_first": true,
  "reason": "export is billing-web's invoice page"
}
```

Every key is optional. A missing key, `null` or `""` leaves that row alone.
Leave `project` out when the prompt is about none in particular.

herdr-draft checks each value before it reaches the form:

| key | used when |
|---|---|
| `project` | it is the `path` of one of `projects`. **Any other path fails the whole suggestion** |
| `title` | it is not blank. Invisible characters are removed, and it is cut to 32 characters |
| `worktree` | it is `true` or `false`, and the project is a git repository |
| `model` | it is one of `offers.model`, and not the family the session would use anyway: `opus` does not replace a default of `opus[1m]` |
| `effort` | it is one of `offers.effort` |
| `plan_first` | it is `true`, and the session would start in `auto`, `acceptEdits` or no mode herdr-draft knows of. No answer can ask for another mode |
| `reason` | always. It is shown on one line, in quotation marks |

A value that is not used is ignored without a message, and so is any other
key. An answer cannot name an account, a machine, an agent, a branch, a base
or a placement.

### Exit codes and time

Exit 0 means answered. Anything else is a failure, and the first line of
stderr is shown as the reason.

The whole suggestion has **10 seconds**, which is not configurable. The limit
stops your program, not what it started, so end a wrapper script with `exec`.

### An example

It picks the project whose directory name is in the prompt. It needs
[`jq`](https://jqlang.org).

```sh
#!/bin/sh
# No model and no network: the prompt never leaves this machine.
exec jq -c '
  (.prompt | ascii_downcase) as $prompt
  | [.projects[] | (.path | split("/") | last | ascii_downcase) as $name
     | select($name != "" and ($prompt | contains($name)))] as $named
  | if ($named | length) == 1
    then {project: $named[0].path, reason: "the prompt names it"}
    else {}
    end'
```

This exact script is extracted from this page and run by the test suite, and
the question and answer above are read by it too, so they cannot drift from
the code. Save it, make it executable, and name it in `[suggest] command`.
