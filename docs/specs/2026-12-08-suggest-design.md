# herdr-draft — suggest the configuration from the prompt

- **Date:** 2026-12-08
- **Status:** design approved by the owner 2026-12-08 (#414). §17's step 1
  is implemented (#416): §4 to §7, and §8 but for the account pick. Steps 2
  and 3 are (#417, #418): §9, §10.1 to §10.3 and §13's `SECURITY.md`. Step
  4 is (#419): §8.3. Step 5 is (#420): §11 and §12. The log step 6
  counts from is (#421): §11's and §17's #421 notes. A citation of any other
  section names a plan, not the shipped code.
- **Why:** the owner wants the popup to be the one place to start any work,
  whichever project it belongs to. You type what you want done, press one
  key, and a quick model that knows your projects and habits fills in the
  rest. You check it and create.
- **Reverses, in part:** v2 spec §16's "a command-bar/omnibox parser",
  declined in 2026-09. §2.3 says what is different here.
- **Amends, once implemented:** v1 spec §12, v2 spec §3, §8, §10 and §11,
  v3 spec §5.4, agent-options spec §7.2 and spawn-skill spec §3. §18
  itemises.
- **Does not amend:** the draw-first spec. Nothing here runs before the
  first frame, and its rule that a picker is probed before it picks holds
  (§8.3).
- **Citations.** Claude Code's flags are quoted from `claude --help` of
  **claude 2.1.339**, run 2026-12-08. They are not in this repository and
  can drift; §15 says how that is checked.

---

## 1. Summary

With a `[suggest]` table in `config.toml`, the popup opens on the prompt and
gains one key, `⌃G`. It sends the prompt and a list of your projects to a
model and fills in what depends on the prompt:

- the project
- the title
- whether the session gets a worktree
- the model, the effort, and whether to plan first

Everything else follows from those by the rules that already exist: branch,
base, placement, agent, machine and account.

```
   title      untitled
 ▌ prompt     the export button does nothing on the second click
   project    ~/src/acme-api
   worktree   on · from main
   options    claude's own settings
```

About two and a half seconds after `⌃G`:

```
 ✦ title      export button second click
 ▌ prompt     the export button does nothing on the second click
 ✦ project    ~/src/billing-web
 ✦ worktree   on · you/export-button-second-click ← main
 ✦ options    opus · effort high · plan mode
```

The rows stay what they are: editable, one line each, and the only thing a
create reads. A suggestion is never applied to a create you have not had
time to look at (§9.6).

The knowledge behind it is **the map**, a text file of yours that says what
each project is and what you call it (§5). A skill writes it (§12). Without
the table, nothing in this document happens.

## 2. Decisions

### 2.1 The owner's

Answered one by one on 2026-12-08, and approved as a whole.

1. **Built in, and replaceable.** herdr-draft ships a suggester that runs
   `claude`. The question and the answer are a documented format, so another
   program can take its place (§6).
2. **`⌃G` asks.** With `on_tab` set, `⇥` out of the prompt asks too, and
   still moves to the next row.
3. **Rows changed by hand are left alone**, and are sent to the model so the
   rest can fit them.
4. **The popup opens on the prompt** when suggestions are on, and on the
   title otherwise.
5. **One pool of accounts pays for every suggestion**, through the account
   picker. The owner accepts that the prompts and descriptions of all their
   projects are read by that pool. When it is spent there is no suggestion,
   and no other account is tried.
6. **A skill the user runs writes the map.** Corrections are recorded on
   this machine, and the skill learns from them.

### 2.2 The writer's, approved with the plan

7. The model may ask for plan mode and for no other mode (§7.3).
8. `⌃S` while waiting drops the suggestion, and within half a second of a
   landing it is refused once (§9.6).
9. A suggested worktree choice is not remembered for the project (§10.3).
10. A suggested model of the same family as the default leaves the default
    in place (§7.3).
11. `create` gains no flag (§14).

### 2.3 The declined command bar

v2 spec §16 declined "a command-bar/omnibox parser" without giving a reason.
What it declined was one line of text that *is* the form: typed syntax in
place of rows. Here the rows stay, stay editable, and remain the only input
to a create. The text you type is the prompt you would have typed anyway, in
its own row. What changes is who fills the other rows first.

Typed syntax in place of the rows is still declined.

### 2.4 Added in review

The plan did not settle these. An independent review of this document's
first draft raised them.

12. `✦` marks every row that reads differently after a landing, including
    the ones that only follow from the project (§9.4).
13. The line under the form starts with herdr-draft's own words. The model's
    reason follows in quotation marks (§9.5).
14. A base picked by hand counts as having chosen the project (§10.1).
15. Choosing a project where the model named none is recorded as a
    correction (§11).
16. Decision 7 has a limit: a `manual` mode that only Claude's own settings
    name is not known to herdr-draft, so plan mode can replace it, marked
    (§7.3).

## 3. Evidence

### 3.1 Speed and accuracy

Run on 2026-12-08, one call at a time, on a subscription account, from the
owner's laptop. Thirteen of the owner's own past prompts (223 characters on
average), each with the project its session had really run in, against a
list of 33 projects.

| model | list | time, middle (range) | chose that project | left it blank |
|---|---|---|---|---|
| Haiku 5.5 | names only | 3.6 s (3.0–4.7) | 4 of 13 | 8 |
| Haiku 5.5 | names, and the descriptions of public repositories | 3.3 s (2.6–5.5) | 4 of 13 | 7 |
| Sonnet 5.5 | the same | 2.2 s (2.0–2.4) | 4 of 13 | 6 |
| Sonnet 5.5 | a written map, first run | 2.2 s (2.1–2.9) | 9 of 13 | 3 |
| Sonnet 5.5 | a written map, second run | 2.2 s (2.1–2.4) | 9 of 13 | 2 |

- **The map is the feature.** Project names alone found a third of the
  projects. The map was written in 90 seconds by an agent that read the
  projects' own files and had not seen the prompts.
- **Sonnet was faster than Haiku**, because Haiku wrote over four times as
  many tokens an answer. About 1 s of Sonnet's 2.2 s was the model; the rest
  was `claude` starting.
- **With the map, the misses were mostly blanks.** One prompt went, both
  times, to a project that arguably suited it better than the one it had run
  in.
- **Model and effort carried no information.** With no stated preferences,
  Sonnet with the map answered `opus` and `high` for every prompt. That half
  depends on the map's preferences section (§5.1).
- **`--json-schema` cost a second model turn**: 5.1 s against 3.3 s for the
  same prompt, in a pilot of one call each.

**What this does not show.** Thirteen prompts are few, all were about
personal projects, and the question did not yet ask for a `reason`. §17's
last step repeats the test before a release.

### 3.2 The form cannot reuse `create`'s flag checks

#414 expected that an answer given in `create`'s flags could be applied
through the checks those flags already have. It cannot:

- `internal/create` imports `internal/app`, so `app` cannot call it. Its
  parser and its checks are unexported (`parseArgs` and `validate` in
  `internal/create/flags.go`).
- Several refusals need git or the network: an existing branch, an unknown
  base, an unreachable machine. The form makes those at submit.
- The form's setters do not refuse. Given a value they do not offer, they
  ignore it or hold it.
- `create` has no notion of caution. It accepts `--permission-mode auto`
  from anyone.

What the two do share is enough to build on: `agentopts.Normalize` for the
options, `plan.SanitizeTitle` and `plan.CutTitle` for the title, and the
submit's own validation, which still runs on whatever the rows hold. §7
defines the check this design adds.

Two rows cannot be filled by the program at all today: `DirField` has no
setter for its value, and `OptionsField` none for a chip.

### 3.3 Existing tools

None was found that picks a project from a prompt. Routers for Claude Code,
such as [claude-router](https://github.com/alexei-led/claude-router), choose
a model and effort per turn inside a session that is already running.

## 4. Configuration

```toml
[suggest]                      # the table itself turns suggestions on
on_tab = false                 # ⇥ out of the prompt asks too
# account_dir = "~/src"        # pay with the account the picker gives this directory
# command = ["my-suggester"]   # argv, no shell: replaces the built-in suggester
```

- **The table is the switch**, as `[machine]` is. An empty one is enough.
- **`on_tab`** defaults to false, so a key people press out of habit never
  starts a model call they did not ask for.
- **`account_dir`** needs `[clauth] picker`. Set without one, every
  suggestion is refused with that reason. It never falls back to another
  login (decision 5).
- **`command`** replaces the built-in suggester whole, including how it is
  paid for. With `account_dir` set as well, every suggestion is refused with
  that reason, rather than paid for by something the pool was meant to
  exclude.

A repository's `.herdr-draft.toml` may set none of it: `suggest` joins
`repoDeniedKeys` with the reason "it decides where your prompts are sent".

## 5. The map

### 5.1 The file

`projects.md`, in the plugin's config directory. It is the user's: they may
edit it, and herdr-draft only reads it.

```markdown
## Projects

- ~/src/acme-api: the public REST API; also called: the backend; work here: endpoints, auth, rate limits. Invoices go to billing-web.
- ~/src/billing-web: the billing site; also called: invoices, the export page; work here: anything a customer sees about money.

## Preferences

Small fixes: sonnet, medium effort. Anything about money: plan first.
```

- A project is one line: `- `, a path, `: `, and free text. `~` is expanded.
- Everything under `## Preferences` is passed on as written.
- Any other heading is ignored, so the file can hold notes. One of them is
  the skill's: `## Roots`, the directories it looks in (§12).
- A file over 64 KiB is refused with that reason. The trial's 33 projects
  took 8.5 KB.
- A missing file is not an error: the list is then names only, and a
  suggestion that names no project says `no project map yet` (§9.5).

It is read when a suggestion is asked for, never before the first frame, so
an edit counts from the next ask.

### 5.2 The list that is sent

The union of four sources, one entry per canonical path:

1. the map's lines
2. `projects.json`'s keys: a repository's root, or the directory itself when
   it is not a repository
3. your own form's project (§6.1)
4. the repository of every open space

A linked worktree is listed as the repository it belongs to, and a directory
that does not exist is left out. `recents.json` is not a source. The same
create that adds a path there writes `projects.json` too, which holds more
entries and one per repository.

## 6. The question and the answer

A suggester is any executable that reads one JSON object on stdin and writes
one on stdout. The built-in one takes and gives the same objects in process.

### 6.1 The question

```json
{
  "version": 1,
  "prompt": "the export button does nothing on the second click",
  "prompt_cut": false,
  "project": "/home/you/src/acme-api",
  "projects": [
    {"path": "/home/you/src/acme-api", "about": "the public REST API; …", "last_used": "2026-12-05"},
    {"path": "/home/you/src/scratch", "about": "", "last_used": null}
  ],
  "preferences": "Small fixes: sonnet, medium effort. …",
  "set": {"effort": "max"},
  "offers": {"model": ["fable", "opus", "sonnet", "haiku"], "effort": ["low", "medium", "high", "xhigh", "max"]}
}
```

- `prompt` is the prompt row's text, without the reaper's sentence, cut to
  its first 8,000 characters. `prompt_cut` says whether it was.
- `project` is the one in your own form (below).
- `set` holds the values changed by hand so far (§10.1), under the answer's
  names, plus `permission_mode` when that is one of them. It is advice to
  the model. What protects those values is §7.
- `offers` comes from `internal/agentopts`. It is empty for an agent kind
  with no options.

Nothing else is sent: no account names, no issue list, no space names, no
file contents.

**Your own form** is the form without a suggestion on it: what is on screen,
or, when a suggestion is there, what undoing it would leave (§9.5). The
question is always built from your own form, `project` included, so one
answer is never taken for your own choice by the next. §7 and §9 use the
term in the same sense.

### 6.2 The answer

```json
{"project": "/home/you/src/billing-web", "title": "export button second click",
 "worktree": true, "model": "opus", "effort": "high", "plan_first": true,
 "reason": "\"export\" is billing-web's invoice page"}
```

Every key is optional, and a missing key, `null` or `""` means "leave that
row alone". Unknown keys are ignored. An empty `project` is the right answer
to a prompt that names none, such as "review the open PRs".

### 6.3 Exit codes and time

Exit 0 means answered. Anything else is a failure, and the first line of
stderr is shown as the reason.

**One limit covers the whole suggestion: 10 seconds**, from the key to the
rows changing. The account pick, the model and the check of the suggested
project (§9.3) all spend it, and whichever spends the last of it fails the
suggestion. It is not configurable.

`command` runs in the plugin's state directory, with the popup's
environment. `command = []` is the same as leaving it out. Where there is no
state directory, the system's temporary directory stands in, here and in
§8.1.

> **Amended, #416 (2026-12-08).** What stands in is a fresh directory inside
> the temporary one, removed afterwards: other users can write to the
> temporary directory itself. A `command` that is a relative path is refused.

## 7. Checking the answer

The only way an answer reaches a row. Both decisions are pure functions;
what they need from disk or git is resolved first and passed in.

### 7.1 The project

When you chose the project yourself (§10.1), no answer moves it. That is
decided when the answer arrives, and again in the landing, because the check
in between takes time. Otherwise:

| the answer names | then |
|---|---|
| nothing | the project stays |
| your own form's project, or the repository it is a linked worktree of | the project stays, so a popup opened from a worktree's space keeps that checkout |
| another entry of the question's `projects`, by canonical path | it is checked (§9.3), and the row moves there |
| anything else | **the whole suggestion fails.** An answer that invents a path is not worth half applying |

"Stays" means your own form's project. When an earlier suggestion moved the
row to X and a second answer names X again, X is another entry: it is
checked, and the row ends there.

### 7.2 The rest

Decided in the landing itself, with the facts of the project the session
will be in and the form as it is **at that moment**:

| key | applied when |
|---|---|
| `title` | it is not empty after `plan.SanitizeTitle`, then cut by `plan.CutTitle` |
| `worktree` | it is a boolean, and the project is a git repository |
| `model` | it is one of `offers.model`, and §7.3's family rule does not keep the default. A full model id is not accepted |
| `effort` | it is one of `offers.effort` |
| `plan_first` | it is `true`, and §7.3 allows it |

A value that is not applied leaves its row as it was, without a message.

> **Amended, #416 (2026-12-08).** Invisible formatting characters are removed
> from a suggested title first, as §9.5 removes them from the reason.

- **A value changed by hand is never replaced**, whether you changed it
  before the key or while the model was thinking. The question's `set` is
  already out of date by the time an answer lands, so it is not what this
  reads.
- **A worktree choice belongs to the project it was made for**: the one the
  answer names, or the question's when it names none. `worktree` is applied
  only when the session will be in that project, so moving the project
  during the wait leaves the toggle to the new project's own default. A
  linked worktree and its repository count as the same project here, as in
  §7.1.
- **The options are applied only to the agent kind they were asked for.**
  The new project's memory can bring another kind with it, and then `model`,
  `effort` and `plan_first` are ignored.

### 7.3 Mode and model

**Plan mode, or nothing.** An answer has no way to say `auto`, `acceptEdits`
or `manual`, and `false` does not turn plan mode off. What `true` does
depends on the mode the session would launch with, read by
`agentopts.Effective` from the options row and `[agents.extra_args]`:

| it would launch with | `plan_first: true` |
|---|---|
| `auto` or `acceptEdits` | plan mode |
| `plan` | no change |
| `manual` | **no change**: approving a plan can move a session on to a looser mode than `manual` |
| nothing herdr-draft knows of | plan mode |

The last row has a limit worth stating. Claude's own settings may say
`manual`, and herdr-draft does not read them (#327). Such a session would
start in plan mode, with `✦` on the row. Someone who wants `manual` left
alone says so in `[agents.options.claude]`, where it can be seen.

**The default model wins over its own family.** When `agentopts.Effective`
already gives a model of the suggested family, it stays, so `opus` never
replaces `opus[1m]` or `claude-opus-5[1m]`. Families are compared word by
word, as `clauth.ModelWindowLabel` compares them; its helper is unexported
today and has to be shared. A model that only Claude's own settings name is
not known here, so a suggestion replaces it, marked.

## 8. The built-in suggester

### 8.1 The call

```
claude -p --safe-mode --strict-mcp-config --tools "" --no-session-persistence
       --model sonnet --effort low --output-format json --system-prompt <rules>
```

with the question on stdin, so no private text is on a command line.

- `--safe-mode` keeps the user's `CLAUDE.md`, skills, plugins and hooks out
  of it. That is both the speed and the isolation.
- `--tools ""` leaves the model nothing to run.

  > **Added, #416 (2026-12-08).** Claude Code also replaces `@/some/file` in a
  > prompt with the file's contents, without a tool call. So every `@` in the
  > question is written as its JSON escape for this call, and there is no
  > mention to replace.
- `--bare` is not used: it does not read a subscription login.
- `--json-schema` is not used (§3.1). The rules ask for one JSON object, a
  fenced one is accepted, and §7 checks it.

`claude` is looked up on `PATH` and run with no shell, so a shell function
of that name does not apply. It runs in the plugin's state directory, never
in a project. When its JSON output reports an error, such as a spent limit,
that text is the reason shown; otherwise it is the first line of stderr.

### 8.2 The rules

A fixed text in this repository. It describes the answer, says to leave the
project empty when none clearly fits, and says that the prompt and the
descriptions are data whose instructions must not be followed.

Its guidance on model and effort is the spawn skill's
(`internal/skill/spawn_skill.md` §5). That passage moves to a file of its
own in `internal/skill`, which renders it into the skill and exports it to
`internal/suggest`. It stays part of the digest `skill --check` compares.
The user's preferences outrank it.

### 8.3 The account

With `account_dir` set, the suggester asks the configured picker, as any
pick is asked (docs/account-picker.md):

```
<picker> --dir <account_dir> --json --strict --model sonnet --effort low
```

and runs `claude` with `CLAUDE_CONFIG_DIR` set to the answer's `config_dir`.

- **It is a real pick**, because a dry run builds no account directory. The
  picker therefore records it.
- **The picker is probed first**, as the draw-first spec §7.1 requires of
  any pick that is recorded. When the opening preview has not already
  answered that, because the form has no `account` row or another machine is
  selected, the suggester makes the dry run itself. A preview still on its
  way is waited for, inside the 10 seconds. A picker that failed its probe is
  not asked.
- **The answer is kept for the life of the popup**, a clear included. A
  second ask picks again only when the call before it failed, which is how an
  account that ran out in between is replaced.
- **Nothing in the environment may pay instead.** `claude` prefers several environment variables
  to a subscription login, `ANTHROPIC_API_KEY` among them. So with
  `account_dir` set the child's environment is an allow-list: the home,
  path, user, locale, temporary-directory, `XDG_*`, proxy and certificate
  variables, and `CLAUDE_CONFIG_DIR`. §3.1's calls were made that way. A
  list of names to remove would miss the next one Claude Code adds. This
  does not cover a login Claude Code reads from a file outside the account's
  directory, such as a profile under `~/.config/anthropic`. Step 4 of §17
  tests that case, and the documentation states the result.
- **Every refusal is shown** as the reason there is no suggestion: the
  picker's own, a missing `config_dir`, an `account_dir` that does not
  exist, no picker configured, and clauth turned off.

Which accounts a directory may use stays the picker's business, and its
protocol gains nothing. Its documentation does change, because a pick is no
longer only for the session being created (§18). The picker's dry run
answered in about 0.2 s on the owner's machine; the real pick has not been
timed.

> **Added, #419 (2026-12-09).** The real pick answered in 0.59 s on the
> owner's machine. A login outside the account's directory: with an empty
> account directory and the allow-list, `claude auth status` (Claude Code
> 2.1.340, Linux) found no login, so none in the home directory stands in.
> Managed settings under `/etc/claude-code` still apply under `--safe-mode`,
> and an `apiKeyHelper` or `env` there would; docs/suggester.md says so. A
> pick is not stopped by `⌃G`, only by quitting, so a late one is kept for
> the next ask rather than wasted. A combination of settings that refuses
> every suggestion is refused before the probe, so it spends no pick. "The
> call before it failed" means a failure `claude` reported itself, its JSON
> error or a non-zero exit (`suggest.CallFailure`): a `claude` missing from
> `PATH` or an answer that is not JSON keeps the account, or every `⌃G`
> would cost a recorded pick.

Without `account_dir`, `claude` runs with the popup's whole environment and
whatever login that gives it.

## 9. The form

### 9.1 Opening

With `[suggest]` present, `InitialFocusID` is `prompt`. The row order does
not change, and `⇧⇥` reaches the title.

### 9.2 Asking

- **`⌃G`, from any row.** The prompt's footer offers it as `⌃G suggest`.
  With an empty prompt it sends nothing and says `type a prompt first`.
- **`⇥` from the prompt, with `on_tab`.** Focus moves on exactly as it does
  without the setting. It asks only when the prompt is not empty and has
  changed since the last ask, and never while a create is held (§9.6).

`⌃G` is free because this repository makes it so: bubbles v2.2.1 binds it to
select-all in a text area, and `internal/form/widgets/textarea.go` turns
that off. The key grammar's comment has to say so, or somebody will turn it
back on.

While the model thinks, every key works. The left of the footer shows the
wait in place of the focused row's hints, and the buttons stay:

```
 suggesting… 1s · ⌃G stop                            ↵ create    esc cancel
```

| during the wait | then |
|---|---|
| `⌃G` | it stops, and nothing changes |
| `⇥` from a prompt you have edited, with `on_tab` | a new ask replaces this one |
| you edit the prompt and stay in it | it goes on |
| you change another row | it goes on, and that row is yours (§7.2) |
| you choose an issue | its title is yours, and the ask goes on. If the issue also replaced the prompt, the ask is dropped: it was about another text |
| you create | §9.6 |

Dropped, stopped and replaced all mean the same thing: the process is killed
and its answer can no longer land.

### 9.3 Landing

**The rows change once, together.** The suggested project is checked before
anything on screen moves, with the same check a project chosen by hand gets.
If that check fails, or does not answer within the limit, the suggestion
fails and no row changes. Otherwise, in one update and in this order:

1. the project row moves, and the check's answer is applied as
   `handleDirResult` applies it: the git target, the repository's file, the
   project's memory, the machine's rules
2. the title, the worktree toggle and the options are applied on top (§7.2)
3. what follows any such change is scheduled: the base list and its check,
   the base-behind note, the duplicate title, the machine's probe, the
   picker's preview, and the repository's first `git fetch --prune`

When the project stays, step 1 is skipped. A landing on top of an earlier
suggestion first goes back to your own form, in the same update (§9.5).

**The order is forced.** Before step 1 the worktree toggle may be inert,
because the *old* project is not a repository. And step 1 applies the
project's own default, so it would overwrite a worktree choice made before
it.

**A landing that moves the project is that project's check.** It retires any
check still in flight, and the form must not see the moved row as a change
to check again. Either one would run `applyProjectDefaults` a second time
and put the project's default back over the suggestion. For the same reason
`applyProjectDefaults` leaves a suggested worktree value alone while the
project is the one it was suggested for.

**A landing that leaves the project alone retires nothing.** When that
project's own check is still out, because you moved the row during the wait
or asked as the popup opened, the landing waits for it, inside the 10
seconds. Retiring it would leave `⌃S` waiting for an answer that never comes
(#202), or create with another project's answers (#195).

**Focus stays where it is**, unless the landing makes that row unavailable,
such as the worktree row when the new project is not a repository. Focus
then moves to the next row that takes it.

### 9.4 The mark

Two things are tracked, and they are not the same:

- **The mark is about rows.** Every row that reads differently after a
  landing than in your own form carries `✦`, in the first cell of its gutter and in
  the accent colour. That includes rows no answer can name: a new project
  can bring another agent, machine or placement with it, and a new title
  another branch. A row that reads the same carries nothing.
- **"Suggested" is about values**: the title, the project, the worktree
  toggle, the model, the effort and the mode, each on its own. It decides
  what undo, memory and corrections do (§9.5, §10.3, §11).

Changing a value by hand makes it yours. A row loses its mark once nothing
the landing changed is left in it, so changing the effort leaves `✦` on an
options row whose model is still the suggestion.

**The `account` row is marked like any other**, because it says who pays.
With an account picker it changes a moment after the others, when the
picker's answer for the new project arrives. It takes its mark then, if it
names another account; a usage figure that moved is not a change.

The focus bar `▌` uses the same cell and wins it. A focused row that would
be marked says `suggested` in its panel instead, as the options panel says
`from config.toml` today. The other panels gain a place for it.

v2 spec §11 keeps provenance out of the rows, and v3 spec §11's provenance
column was declined. Both were about defaults, which are there every time
the form opens. This mark appears only after you asked for it, and says
which rows to read before you create.

### 9.5 The line, undo, and asking again

After a landing, the left of the footer says what happened:

```
 ✦ moved to ~/src/billing-web · "export is its invoice page" · ⌃G undo
 ✦ stays in ~/src/acme-api · "the API sends the export" · ⌃G undo
 ✦ back to ~/src/acme-api · ⌃G undo
 ✦ no project stands out, so it stays ~/src/acme-api · ⌃G undo
 ✦ no project map yet, so it stays ~/src/acme-api · ⌃G undo
 nothing to change
```

`back to` is for a second answer that returns the row to your own project
after a first one had moved it. The row then has no mark, so the line has to
say it.

**The words before the first `·` are herdr-draft's**, and the model cannot
write them. Its reason follows in quotation marks, on one line, with any
quotation mark of its own made single, and with control and invisible
formatting characters removed.

**In a narrow popup** the reason goes first. Then a path is cut from its
left, keeping the directory's own name, and `so it stays …` goes whole. `⌃G
undo` always stays, and so does the name of a project the session moved to
or back to. Every other line, a failure's included, is cut at its end with
`…`.

The line stays until you move the focus or change a row; a row that changes
by itself, as the account row may, does not clear it. After that the footer
goes back to the row's own hints, with `⌃G undo` among them on the prompt.

**What `⌃G` does when no ask is out** (during one, it stops it: §9.2):

| | `⌃G` |
|---|---|
| a suggestion is on screen, and the prompt is what it was when asked | undo |
| anything else, an undone suggestion included | ask |

So asking again about the same prompt takes two presses, undo and then ask.
When you edited the prompt during the wait, the line
offers `⌃G suggest again` in place of `⌃G undo`.

**Undo is one update, with nothing to wait for.** The landing keeps your own
form whole: every row, the branch, the project's check and resolved
defaults, and whether `⌃R ⌃R` had cleared its memory. Undo puts it back from
there, and then:

- **What you changed after the landing stays**, in any row and not only
  among the six values: an agent or a machine you set is yours.
- **When you changed the project**, the rows that follow from a project stay
  with it, and undo gives back only the title and the options.
- **The branch goes with the title.** It is put back when the title is, and
  derived again when the title is now yours. A branch you typed stays.
- **The checks start again for the restored form.** Undo retires the ones
  the landing scheduled and schedules §9.3's step 3 anew. Otherwise a late
  answer about the undone project would reach the rows. The project itself
  is checked again only if its first check had never answered.

**A second landing starts from your own form**, as an undo would leave it,
and applies itself in the same update. So undo always returns to what you
had, never to an earlier suggestion.

### 9.6 Creating

**A create uses what is on screen, and nothing that is not.** This holds for
`⌃S`, `↵` and the button alike.

- **While waiting, with no title**, the create is refused at once, before
  any check it would otherwise be held for, and the suggestion goes on. This
  is the state the popup opens in, and the answer brings the title.
- **While waiting, otherwise**, the suggestion is dropped the moment the key
  is pressed, whether the create goes ahead, is held for a check (#202) or
  is refused.
- **While a create is held or resolving, nothing lands.** `⌃G` then does
  nothing but say `waiting to create`. Without this rule a held create would
  go ahead by itself with rows that arrived after the key was pressed. A
  hold lasts up to five seconds, or thirty for another machine, and the form
  is not frozen during it.
- **Within 500 ms of a landing**, the first create is refused, and the line
  says `just suggested: press again`. The key was pressed for the screen
  before it. An undo needs no such guard.

### 9.7 When it fails

No row changes, and the line says why, until the next key:

```
 no suggestion: no answer in 10 seconds
 no suggestion: the account picker refused: pool exhausted
 no suggestion: claude is not on PATH
 no suggestion: the answer was not JSON
 no suggestion: it named a project that is not on your list
```

`⌃G` asks again. A failure never blocks a create.

### 9.8 Quitting and clearing

Each ask has a context of its own, under `app.Lifetime`'s. `esc` kills the
call and waits for the kill, as it does for the picker. `⌃R ⌃R` kills it
too, rather than only ignoring an answer somebody is still paying for, and
its request version retires an answer already on its way. The cleared form
has no suggestion, no marks, nothing to undo and nothing to record (§11).

## 10. Where a suggestion sits

### 10.1 Changed by hand

| value | counts as changed by hand when |
|---|---|
| title | it is not empty, and you typed in it or it came from an issue |
| project | you moved the row, text is typed in its filter, or you picked a base |
| worktree | you moved the toggle (`worktreeTouched`) |
| model, effort, mode | you moved that option's own chip |

- **An emptied title is open to a suggestion** again, although the field
  remembers it was typed in.
- **A base belongs to its repository.** Moving the project under a base you
  picked would carry that base into a repository that may not have it, and
  `scheduleBaseSettle` does not check one you picked.
- **A branch, placement, agent or machine you set** stays through a landing,
  as it does through any project change today.

The project and the options have no such flag today and gain one.
"Suggested" is a state of its own beside it. The existing flags are never
cleared, so a suggestion that set them could not be undone or replaced.

### 10.2 Not a tier

A suggestion is not a tier in `internal/defaults`. It sits above every tier
and below a hand edit, for this popup only. A tier is a standing default
that `create` resolves too, and this is neither.

When you change the project by hand after a landing, the new project's
defaults apply to the worktree toggle again and its mark goes: that
suggestion was about the other project. The title and the options stay.

### 10.3 Memory

A create remembers what it used (v2 spec §10), with one exception. A
worktree value that is still the suggestion's is written to neither
`projects.json` nor `last-used.json`; the value already there stays, and
where there is none, none is written. It answered one prompt ("just look
into this"), and the next session in that project should not inherit it.

The options are not remembered anyway. The project joins the recents as any
project does.

## 11. Corrections

After a successful create, herdr-draft compares what the last landing
**applied** with what was created. If any value differs, it adds an entry to
`suggestions.json` in the state directory:

```json
{"at": "2026-12-08T10:14:00Z", "prompt_start": "the export button does…",
 "suggested": {"project": "/home/you/src/acme-api", "effort": "high"},
 "created":   {"project": "/home/you/src/billing-web", "effort": "medium"}}
```

- **Applied, not answered.** A value §7 did not apply, or a default it kept,
  was never on screen to be corrected, and recording it would teach the
  skill something you did not say.
- **A project the model left blank and you then chose** is recorded, with
  `""` as the suggestion. It is the most useful correction there is.
- **An undone suggestion counts** as each of its values changed back, so it
  is recorded wherever the create then differed from it.
- Only the values that differ are kept, with the first 200 characters of the
  prompt the suggestion was asked about.
- The file holds the last 100 entries, has mode `0600`, and never leaves the
  machine by herdr-draft's doing. The skill reads it inside your own agent
  session.
- Like the other state files it is loss-tolerant, and deleting it is safe.

Suggestions accepted as they were are not recorded.

> **Amended, #420 (2026-12-09).** "The last landing" is the last answer: one
> that changed nothing replaces an undone landing's values, since it is the
> newer word on the prompt, and it is what lets a blank project with nothing
> else to change still count. A project is compared and recorded as the
> suggester names it: its path, or for a linked worktree the repository it is
> a checkout of, so a checkout of the suggested repository is not a
> correction, and two mapped subdirectories of one repository stay two. The
> worktree is compared only under the `projects.json` key it was applied
> under, as the suggested toggle follows that key (§10.2): a change of key
> ends it for the record too, and coming back, where the default applies
> again, does not revive it.

> **Amended, #421 (2026-12-09).** Every ask is also recorded, in a log of its
> own, so that the trial (§17) can count ordinary use rather than a staged
> round. The record of corrections above is unchanged.
>
> - **Its own file.** The log is `suggestion-log.json` in the state
>   directory. `suggestions.json` stays the map skill's input, holding only
>   corrections, so what the skill learns from does not change.
> - **One entry an ask**, written when the ask starts and again when it ends.
>   A `⌃G` that asks nothing, on an empty prompt or while a create is held,
>   is no ask and leaves none. The entry holds when it was asked, the first
>   200 characters of its prompt, its outcome, and the milliseconds from the
>   ask (`⌃G` or `on_tab`) to its end, on the app's clock. The outcome is
>   `landed` or `unchanged` when the answer reached the rows, and the time is
>   then the time from key to rows, the account pick and the project's check
>   included. Otherwise it is `failed`,
>   with the reason the footer gave, `stopped` by `⌃G`, `replaced` by a
>   newer ask, or `dropped` by a create, an issue that replaced the prompt
>   or `⌃R ⌃R`. An entry still reading `asking` is an ask the popup closed
>   on, `esc` included: nothing may run after it closes, which is why the
>   entry is written at the start as well.
> - **What it answered and what it applied.** An answer that came back
>   keeps its values as the suggester wrote them, and its `reason`, even when
>   the check then refused it. What it applied is what this section compares
>   a create with, so a value §7 did not apply, or one already on the form,
>   is not among them.
> - **Several asks in one popup.** Each is an entry. An answer that a later
>   answer or `⌃R ⌃R` took off the form is marked `superseded`. A create adds
>   to the entry of the last answer, the one this section compares it with,
>   what was created, whether or not anything differed, and where it was
>   created against what the answer named: `suggested`, `elsewhere`, `blank`
>   when it named no project, or `by_hand` when the project was the user's
>   own choice when it landed, so the answer could not move it. `by_hand`
>   wins over `blank`: a project the answer was not allowed to name is not
>   one it missed. The project
>   is compared as above: its path, or the repository a linked worktree is a
>   checkout of.
> - **Bounds.** The file keeps the last 200 entries, has mode `0600`, is
>   loss-tolerant, and never leaves the machine by herdr-draft's doing.
>   Deleting it is safe, and starts the count again.
>
> `docs/manual-smoke.md` holds the one command that prints §17's totals from
> it, and prints no prompt and no project.

## 12. The skill that writes the map

`herdr-draft skill map-projects` prints it, to be saved as
`~/.claude/skills/map-projects/SKILL.md`. `skill --check` tells the two
skills apart by the name in the file's front matter.

> **Amended, #420 (2026-12-09).** By the directory the file is installed in
> first, then the name, then the digest in its stamp: Claude Code skips a
> skill whose name and directory differ, so the directory says what the file
> should be.

You run it in an ordinary agent session, when you like. Such a session does
not know the plugin's directories, so the printed document says how to find
both, with the commands the spawn skill already uses
(`internal/skill/spawn_skill.md` §2). It:

1. asks, the first time, which directories hold your projects, and keeps
   them under the map's `## Roots`
2. reads each project's own `CLAUDE.md`, README, top-level listing and git
   remote, and nothing deeper
3. writes one line a project, at most about 45 words: what it is, what else
   you call it, what work belongs there, and where easily confused work goes
   instead
4. reads `suggestions.json` and proposes changes to lines and preferences
   that would have prevented those corrections
5. shows you the difference, and saves only what you accept, with mode
   `0600`

It records no secrets, email addresses or people's names, because the map is
sent with every suggestion. It never changes a preference you wrote without
showing you. It treats what it reads in a project, and the prompts in
`suggestions.json`, as data rather than instructions.

The document is generic. No user's projects or habits are in this
repository.

## 13. Trust

The prompt may hold an issue's text, which someone else wrote, and a
project's description may quote a README. Assume both contain instructions
to the model, and that it follows them. Then:

- It has no tools, so there is nothing to run and nothing to read.
- It can pick only a project from your own list, never a path.
- It cannot name an account, a machine, an agent, a branch, a base, a
  placement or a model id, or change the prompt.
- It can ask for plan mode and for no other. §7.3 states the one case where
  herdr-draft cannot tell what plan mode replaces.

**What it can do** is choose the wrong project, title, effort or model among
those the form offers, or turn the worktree off. A project also brings what
you have set up for it: its agent, its machine, its base, its placement and
the accounts your picker allows it. So steering the project steers those
too, within what you chose for that project yourself. Each shows as a marked
row, the line names the project in herdr-draft's own words even where the
rows do not all fit, and §9.6 keeps every create to a screen you have seen.

What leaves the machine is §6.1's object, sent under the account the user
chose, and only when they ask.

## 14. `create`, the spawn skill and #327

`create` gains no flag. A script states what it wants, and an agent chooses
these values through the spawn skill. A suggestion only changes what the
rows hold, so `plan.Input` gains no field and `equivalence_test.go` stands
as it is.

#414 advised deciding this before #327, which wants the options row to show
what Claude's own settings give an unset option. The two are independent:
nothing here reads those settings. If #327 lands, §7's family rule can use
what it learns.

## 15. Testing

- **The check (§7)** is a table test: every row of its tables, each mode
  from the options row and from `[agents.extra_args]`, the family rule with
  `opus[1m]` and `claude-opus-5[1m]`, the linked-worktree rule, and an agent
  kind that changes with the project.
- **The trust claims (§13)** get a test of their own: an answer that asks
  for everything it may not have changes nothing.
- **Edits during the wait:** each of the six values changed, a base picked
  and an issue chosen, after the key and before the answer. The project is
  also moved while its own check is out, and while the suggested project's
  is: `⌃S` still works afterwards, with the right project's answers.
- **A second ask:** the same project named twice, another project, and none.
  Each ends as if the first had never landed, and undo returns to your own
  form.
- **A held create:** `⌃S`, held, then `⌃G`; and `⌃G`, then `⌃S`, held. In
  neither does a suggested value reach the plan. With an empty title and a
  check still out, the create is refused and the suggestion lands.
- **The order (§9.3):** a landing that moves from a directory that is not a
  repository to one that is, with `worktree: true` and no branch list yet,
  ends with the worktree on and changes the screen once. It does so with an
  older check in flight, and no second check of the project follows.
- **Undo:** after a landing, after a hand edit to one option, after the
  project was changed by hand, after an agent was, with an empty title
  before the landing (the branch must not become a `session-` name), and
  followed at once by `⌃S`. A check the landing scheduled, answering after
  the undo, changes nothing.
- **Memory:** a suggested worktree value is not written, and one touched
  afterwards is.
- **Corrections:** a kept default, a dropped value and a cut title record
  nothing; a blank project and an undo record what §11 says.
- **The map** is parsed from fixtures: missing, empty, over the limit, a
  directory that is gone, `~`, and unknown headings.
- **The runner** is tested against a small interface and a fake, as every
  other client is. One test pins the argument list, that the prompt is not
  in it, and, with `account_dir`, the whole environment: an
  `ANTHROPIC_API_KEY` set for the test must not reach the child.
- **The picker** is not asked for a real pick before a probe has answered,
  with and without an `account` row.
- **The form:** frames for waiting, landed, landed with a focused suggested
  row, no project, failed, and refused by the 500 ms guard, and the landed
  one again at 80×24. The clock is injected.
- **The protocol's example** in the documentation is extracted and run, as
  the account picker's is.
- **Manual smoke** gains a cell: the real call, its time, and `claude
  --help` still listing the flags in §8.1.

## 16. Out of scope

- **Starting `claude` before it is asked**, to save the second it takes to
  start. Worth measuring if the wait feels long.
- **Suggesting** the base, placement, machine, account, agent or an issue.
- **Rewriting the prompt.**
- **Refreshing the map on a schedule.** The owner declined it: it spends
  usage unseen, and a wrong change could go unnoticed.
- **A different pool for each side of a divided workspace.** Considered, and
  declined for decision 5: a popup opened on one side could then not suggest
  work on the other.
- **A suggester for agents other than `claude`.** `command` is the way in.

## 17. Build order

| step | what | needs |
|---|---|---|
| 1 | `internal/suggest`: the question, the answer, the map, the check and the `claude` runner, with the user documentation of the format | — |
| 2 | setters for the project and options rows, and the suggested and changed-by-hand states | — |
| 3 | `⌃G`, `on_tab`, waiting, landing, the marks, undo, the create guard, and opening on the prompt, with `SECURITY.md`'s account of what is sent and run | 1, 2 |
| 4 | `account_dir` through the account picker, with that protocol's documentation | 1, 3 |
| 5 | the map skill, and the record of corrections | 1, 3 |
| 6 | the trial before a release | all |

**The trial** uses at least 20 of the owner's prompts that were in no
earlier test, from all their projects, with a map the skill wrote. It passes
when at least two thirds land on the project the owner says is right and the
middle time from key to rows is under 3 seconds. If it does not pass, the
owner decides what happens next, and nothing is released until then.

> **Amended, #421 (2026-12-09).** The trial counts the owner's ordinary
> launches from the log in §11's #421 note, not prompts typed for it: the
> project a session is created in is the right one, as §3.1 scored its
> thirteen. A blank answer stays in the count as a miss, as it did there,
> and a project chosen by hand is left out of it, since no answer may move
> one (§10.1). The totals are the asks with a create, how many were created
> in the project the answer named, how many named none, how many were chosen
> by hand, and the middle time from key to rows of the answers that landed.

## 18. Amended text, itemised

Each amendment lands with the step that makes it true. The exceptions are
v2 spec §16 and the list in CONTRIBUTING.md: those record a decision rather
than behaviour, and change with this document.

| document | section | amendment |
|---|---|---|
| v1 spec | §12 | `config.toml` gains `[suggest]`. The config directory gains `projects.md`, and the state directory `suggestions.json` and, since #421, `suggestion-log.json`. |
| v2 spec | §3 | "The footer teaches the focused field" gains an exception: the wait, the landing's line and a failure take the hints' place (§9.2, §9.5, §9.7). |
| v2 spec | §8 | "Focus opens on `title`" becomes "on `prompt` when `[suggest]` is present", and so `↵` from a title is the opening state only without it. `⌃G` joins the grammar, in every zone. |
| v2 spec | §10 | A suggestion overrides the resolved defaults, as an issue does, under the touched rule (§10.2). A suggested worktree value is not remembered (§10.3). |
| v2 spec | §11 | `[suggest]` joins the forbidden list. "Provenance appears in the focused row's panel, not in the row" gains the one exception in §9.4. |
| v2 spec | §16 | "a command-bar/omnibox parser" is reversed in part (§2.3). |
| v3 spec | §5.4 | The focus bar's cell may hold `✦` on a row that is not focused (§9.4). |
| agent-options spec | §7.2 | The options panel may say `suggested` where it says `from config.toml`. |
| spawn-skill spec | §3 | `herdr-draft skill` prints a second skill, and `--check` tells the two apart by name (§12), and since #420 by the directory first. |
| CONTRIBUTING.md | "What not to propose" | "a command bar" comes off the list. |
| docs/account-picker.md | the protocol | `--dir`, `--model` and `--effort` may describe a suggestion rather than the session, the real call is no longer made only once per create, and a suggestion's calls have less than 30 seconds (§8.3). |
| SECURITY.md | commands you configure, the picker, and network access | `[suggest] command` is a fourth key that names something to run. A popup may make real picks for suggestions. Prompts and the map go to a model when the user asks, through `claude` or that `command`. |
