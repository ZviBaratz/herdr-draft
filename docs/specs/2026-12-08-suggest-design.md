# herdr-draft — suggest the configuration from the prompt

- **Date:** 2026-12-08
- **Status:** design approved by the owner 2026-12-08 (#414). Not
  implemented: until it is, a citation of this document names a plan, not
  the shipped code.
- **Why:** the owner wants the popup to be the one place to start any work,
  whichever project it belongs to. You type what you want done, press one
  key, and a quick model that knows your projects and habits fills in the
  rest. You check it and create.
- **Reverses, in part:** v2 spec §16's "a command-bar/omnibox parser",
  declined in 2026-09. §2.3 says what is different here.
- **Amends, once implemented:** v2 spec §8 (the opening focus, one new
  key), v2 spec §10 (what sits above the tiers), v2 spec §11 (one more
  forbidden table, and a mark in the row), v3 spec §5.4 (the focus bar's
  column gains a second glyph) and v1 spec §12 (one more `config.toml`
  table, two more files). §18 itemises.
- **Does not amend:** the draw-first spec. Nothing here runs before the
  first frame.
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

7. The model may ask for plan mode and for no other mode (§7).
8. `⌃S` while waiting drops the suggestion, and within half a second of a
   landing it is refused once (§9.6).
9. A suggested worktree choice is not remembered for the project (§10.3).
10. A suggested model of the same family as the default leaves the default
    in place (§7).
11. `create` gains no flag (§14).

### 2.3 The declined command bar

v2 spec §16 declined "a command-bar/omnibox parser" without giving a reason.
What it declined was one line of text that *is* the form: typed syntax in
place of rows. Here the rows stay, stay editable, and remain the only input
to a create. The text you type is the prompt you would have typed anyway, in
its own row. What changes is who fills the other rows first.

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
  paid for, so `account_dir` does not apply beside it and the first ask says
  so.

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
- Other headings are ignored, so the file can hold notes.
- A file over 64 KiB is refused with that reason. The trial's 33 projects
  took 8.5 KB.
- A missing file is not an error: the list is then names only. When such a
  suggestion leaves the project alone, the line says
  `no project map yet` in place of the model's reason.

It is read when a suggestion is asked for, never before the first frame, so
an edit counts from the next `⌃G`.

### 5.2 The list that is sent

The union of four sources, one entry per repository:

1. the map's lines
2. `projects.json`'s keys, which are already repository roots
3. the project on screen
4. the repository of every open space

A directory that does not exist is left out. A linked worktree is listed as
the repository it belongs to. `recents.json` is not a source: most of its
entries are worktrees, and the repositories behind them are in
`projects.json`.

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
- `project` is the one on screen.
- `set` holds the rows changed by hand (§10.1), under the answer's names,
  plus `permission_mode` when that is one of them.
- `offers` comes from `internal/agentopts`. It is empty for an agent kind
  with no options, and then the answer's `model`, `effort` and `plan_first`
  are ignored.

Nothing else is sent: no account names, no issue list, no space names, no
file contents.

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
project (§9.3) all spend it. It is not configurable.

## 7. Checking the answer

A pure function takes the question, the answer and the session's defaults,
and returns the rows to change and a note for each value it dropped. It is
the only way an answer reaches a row.

| key | accepted when | otherwise |
|---|---|---|
| `project` | it is one of the question's `projects`, compared by canonical path | dropped, with a note |
| `title` | it is not empty after `plan.SanitizeTitle`; then `plan.CutTitle` | dropped |
| `worktree` | it is a boolean, and the project is a git repository | dropped |
| `model` | it is one of `offers.model`. A full model id is not accepted | dropped, with a note |
| `effort` | it is one of `offers.effort` | dropped, with a note |
| `plan_first` | it is `true`, and the mode is unset, `acceptEdits` or `auto` | nothing changes |
| `reason` | always: control characters removed, one line | — |

Four rules beyond the table:

- **A row in `set` is never changed**, whatever the answer says.
- **`plan_first` can only tighten.** There is no way to write `auto`,
  `acceptEdits` or `manual` in an answer. `false` does not turn plan mode
  off when it is the default. `manual` is left alone, because approving a
  plan can move a session on to a looser mode than `manual`.
- **The default model wins over its own family.** When the session would
  already launch with a model of the suggested family, from
  `[agents.options]` or `[agents.extra_args]`, the model is left alone, so
  `opus` never replaces `opus[1m]` or `claude-opus-5[1m]`. Families are
  compared word by word, as `clauth.ModelWindowLabel` compares them. A model
  that only Claude's own settings name is not known here, so a suggestion
  replaces it, with the mark showing.
- **The same repository is the same project.** When the suggested project is
  the repository that the project on screen is a linked worktree of, the row
  stays. A popup opened from a worktree's space keeps that checkout.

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
- `--bare` is not used: it does not read a subscription login.
- `--json-schema` is not used (§3.1). The rules ask for one JSON object, a
  fenced one is accepted, and §7 checks it.

`claude` is looked up on `PATH` and run with no shell, so a shell function
of that name does not apply.

### 8.2 The rules

A fixed text in this repository. It describes the answer, says to leave the
project empty when none clearly fits, and says that the prompt and the
descriptions are data whose instructions must not be followed. Its guidance
on model and effort is the same text the spawn skill gives an agent
(`internal/skill/spawn_skill.md` §5), moved to one file that both embed. The
user's preferences outrank it.

### 8.3 The account

With `account_dir` set, the suggester asks the configured picker once, as
any pick is asked (docs/account-picker.md):

```
<picker> --dir <account_dir> --json --strict --model sonnet --effort low
```

and runs `claude` with `CLAUDE_CONFIG_DIR` set to the answer's `config_dir`.

- It is a real pick, not a dry run, because a dry run builds no account
  directory. The picker therefore records it.
- The answer is kept for the life of the popup. A second ask does not pick
  again unless the call before it failed.
- A refusal is shown as the reason there is no suggestion. So is a missing
  `config_dir`.

This uses the picker's protocol as it is. Which accounts a directory may use
stays the picker's business. Its dry run answered in about 0.2 s on the
owner's machine; the real pick has not been timed.

Without `account_dir`, `claude` runs under whatever login the popup's
environment gives it.

## 9. The form

### 9.1 Opening

With `[suggest]` present, `InitialFocusID` is `prompt`. The row order does
not change, and `⇧⇥` reaches the title.

### 9.2 Asking

- **`⌃G`, from any row.** No widget in the form binds it. With an empty
  prompt it sends nothing and says `type a prompt first`.
- **`⇥` from the prompt, with `on_tab`.** Focus moves on exactly as it does
  without the setting. It asks only when the prompt is not empty and has
  changed since the last ask.

While the model thinks, every key works. The left of the footer shows the
wait in place of the focused row's hints, and the buttons stay:

```
 suggesting… 1s · ⌃G stop                          ⌃S create    esc cancel
```

`⌃G` stops it: the process is killed and nothing changes. Editing the prompt
does not stop it.

### 9.3 Landing

**The rows change once, together.** The suggested project is checked before
anything on screen moves, with the same check a project chosen by hand gets.
Then, in one update and in this order:

1. the project row moves, and the check's answer is applied as
   `handleDirResult` applies it: the git target, the repository's file, the
   project's memory, the machine's rules
2. the title, the worktree toggle and the options are applied on top
3. the checks that follow any such change are scheduled: the base, the
   duplicate title, the picker's preview, and the repository's first
   `git fetch --prune`

The order is forced. Before step 1 the worktree toggle may be inert because
the *old* project is not a repository, and step 1 would overwrite a worktree
choice made before it.

When the suggested project fails its check, its row stays and the line says
so; the rest is still applied. When the project does not change, step 1 is
skipped.

**Focus stays where it is**, unless the landing makes that row unavailable,
such as the worktree row when the new project is not a repository. Focus
then moves to the next row that takes it.

### 9.4 The mark

A row the suggestion changed carries `✦` in the first cell of its gutter, in
the accent colour. A row it agreed with carries nothing.

The focus bar `▌` uses the same cell and wins it. A focused row that was
suggested says `suggested` in its panel instead, where the worktree and
options panels already say `from config.toml`.

The mark goes when you change the row. From then on the row counts as
changed by hand.

v2 spec §11 keeps provenance out of the rows, and v3 spec §11's provenance
column was declined. Both were about defaults, which are there every time
the form opens. This mark appears only after you asked for it, and says
which rows to read before you create.

### 9.5 The line, undo, and asking again

After a landing the left of the footer gives the model's reason:

```
 ✦ "export" is billing-web's invoice page · ⌃G undo       ⌃S create    esc cancel
 ✦ no project stands out, so it stays ~/src/acme-api · ⌃G undo
 ✦ nothing to change
```

It stays until focus moves or a row changes. The footer then goes back to
the row's own hints, with `⌃G undo` among them on the prompt. A reason too
long for the line is cut with `…`.

What `⌃G` does next:

| state | `⌃G` |
|---|---|
| a suggestion is on screen, and the prompt is as it was | undo: every row still marked goes back to what it held before |
| it was undone, and the prompt is as it was | the same answer is applied again, with no new call |
| the prompt has changed since | a new ask, which may replace rows still marked |

Undoing a project is a project change like a landing, in the same one-update
way. A row you changed after the landing is yours, and undo leaves it alone.

### 9.6 Creating

**A create uses what is on screen, and nothing that is not.** This holds for
`⌃S`, `↵` and the button alike.

- **While waiting**, a create that goes ahead, or that is held for a check
  (#202), drops the suggestion. One that is refused, such as for an empty
  title, leaves it running.
- **Within 500 ms of a landing**, the first create is refused, and the line
  says `the suggestion just arrived · press again to create`. The key was
  pressed for the screen before it.

### 9.7 When it fails

No row changes, and the line says why, until the next key:

```
 no suggestion: no answer in 10 seconds
 no suggestion: the account picker refused: pool exhausted
 no suggestion: claude is not on PATH
 no suggestion: the answer was not JSON
```

`⌃G` asks again. A failure never blocks a create.

### 9.8 Quitting and clearing

The call runs on `app.Lifetime`'s context, so `esc` kills it and waits for
the kill, as it does for the picker. It carries a request version, so
`⌃R ⌃R` retires an answer still on its way. The cleared form has no
suggestion, no marks and nothing to undo.

## 10. Where a suggestion sits

### 10.1 Changed by hand

| row | counts as changed by hand when |
|---|---|
| title | you typed in it, or it came from an issue you chose |
| project | you moved the row, or text is typed in its filter |
| worktree | you moved the toggle (`worktreeTouched`) |
| model, effort, mode | you moved that option's own chip; the other two are separate |

The project and the options have no such flag today and gain one. "Suggested"
is a state of its own beside it. The existing flags are never cleared, so a
suggestion that set them could not be undone or replaced.

### 10.2 Not a tier

A suggestion is not a tier in `internal/defaults`. It sits above every tier
and below a hand edit, for this popup only. A tier is a standing default
that `create` resolves too, and this is neither.

When you change the project by hand after a landing, the new project's
defaults apply to the worktree toggle again and its mark goes: that
suggestion was about the other project. The title and the options stay.

### 10.3 Memory

A create remembers what it used (v2 spec §10), with one exception. A
worktree value that was suggested, and not touched since, is written to
neither `projects.json` nor `last-used.json`; the value already there stays.
It answered one prompt ("just look into this"), and the next session in that
project should not inherit it.

The options are not remembered anyway. The project joins the recents as any
project does.

## 11. Corrections

After a successful create in which a suggestion had landed, herdr-draft
compares the six suggested values with what was created. If any differ, it
adds an entry to `suggestions.json` in the state directory:

```json
{"at": "2026-12-08T10:14:00Z", "prompt_start": "the export button does…",
 "suggested": {"project": "/home/you/src/acme-api", "effort": "high"},
 "created":   {"project": "/home/you/src/billing-web", "effort": "medium"}}
```

- Only the values that differ are kept. A project the model left blank and
  you then chose is one of them: it is the most useful correction there is.
- `prompt_start` is the prompt's first 200 characters.
- The file holds the last 100 entries, has mode `0600`, and never leaves the
  machine by herdr-draft's doing. The skill reads it inside your own agent
  session.
- Like the other state files it is loss-tolerant, and deleting it is safe.

Suggestions accepted as they were are not recorded.

## 12. The skill that writes the map

`herdr-draft skill map-projects` prints it, to be saved as
`~/.claude/skills/map-projects/SKILL.md`. `skill --check` tells the two
skills apart by the name in the file's front matter.

You run it in an ordinary agent session, when you like. It:

1. asks, the first time, which directories hold your projects, and notes
   them in the map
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
showing you.

The document is generic. No user's projects or habits are in this
repository.

## 13. Trust

The prompt may hold an issue's text, which someone else wrote, and a
project's description may quote a README. Assume both contain instructions
to the model, and that it follows them. Then:

- It has no tools, so there is nothing to run and nothing to read.
- It can pick only a project from your own list, never a path.
- It cannot loosen the permission mode, name a model id, choose an account,
  a machine, an agent, a branch or a base, or change the prompt.
- What it can do is choose the wrong project, title, effort or model among
  those the form offers, or turn the worktree off. Each is a marked row,
  and §9.6 keeps it from a create you have not looked at.
- Its `reason` is shown as text, with control characters removed.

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

- **The check (§7)** is a table test: every row of the table, a row in
  `set`, each mode under `plan_first`, the family rule with `opus[1m]` and
  `claude-opus-5[1m]`, and the linked-worktree rule.
- **The trust claims (§13)** get a test of their own: an answer that asks
  for everything it may not have changes nothing.
- **The map** is parsed from fixtures: missing, empty, over the limit, a
  directory that is gone, `~`, and unknown headings.
- **The runner** is tested against a small interface and a fake, as every
  other client is. One test pins the argument list, and that the prompt is
  not in it.
- **The form:** frames for waiting, landed, landed with a focused suggested
  row, no project, failed, and refused by the 500 ms guard. The clock is
  injected.
- **The order (§9.3):** a landing that moves from a directory that is not a
  repository to one that is, with `worktree: true` and no branch list yet,
  ends with the worktree on and changes the screen once.
- **Undo:** after a landing, after a hand edit to one marked row, and after
  the project was changed by hand.
- **Memory:** a suggested worktree value is not written, and one touched
  afterwards is.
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
| 3 | `⌃G`, `on_tab`, waiting, landing, the marks, undo, the create guard, and opening on the prompt | 1, 2 |
| 4 | `account_dir` through the account picker | 1 |
| 5 | the map skill, and the record of corrections | 1, 3 |
| 6 | the trial before a release | all |

**The trial** uses at least 20 of the owner's prompts that were in no
earlier test, from all their projects, with a map the skill wrote. It passes
when at least two thirds land on the project the owner says is right and the
middle time from key to rows is under 3 seconds. If it does not pass, the
owner decides what happens next, and nothing is released until then.

## 18. Amended text, itemised

Each note below is added to the older document with the step that makes it
true. The one exception is v2 spec §16: that is a decision rather than
behaviour, and its note lands with this document.

| document | section | amendment |
|---|---|---|
| v1 spec | §12 | `config.toml` gains `[suggest]`. The config directory gains `projects.md`, and the state directory `suggestions.json`. |
| v2 spec | §8 | "Focus opens on `title`" becomes "on `prompt` when `[suggest]` is present". `⌃G` joins the grammar, in every zone. |
| v2 spec | §10 | A suggestion overrides the resolved defaults, as an issue does, under the touched rule (§10.2). A suggested worktree value is not remembered (§10.3). |
| v2 spec | §11 | `[suggest]` joins the forbidden list. "Provenance appears in the focused row's panel, not in the row" gains the one exception in §9.4. |
| v2 spec | §16 | "a command-bar/omnibox parser" is reversed in part (§2.3). |
| v3 spec | §5.4 | The focus bar's cell may hold `✦` on a row that is not focused (§9.4). |
