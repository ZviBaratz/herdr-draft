# Changelog

Notable changes to herdr-draft, newest first. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the versions
are [semantic](https://semver.org/spec/v2.0.0.html).

Four things carry the version and move together: `herdr-plugin.toml`'s
`version`, `herdrc.Version`, this file's newest release heading, and the
`v`-prefixed git tag. The first three are held to each other by tests; the
tag is the one no test can reach. See
[CONTRIBUTING.md](CONTRIBUTING.md#releases) for the order they move in, and
for why a heading here may read `unreleased`.

## Unreleased

### Added

- **A reaped session's new space is marked for pane-reaper.** When the
  popup or `create` makes a space for a session whose prompt ends with
  pane-reaper's instruction, it writes the token
  `pane_reaper_space=disposable` on that space (`herdr workspace
  report-metadata`, source `herdr-draft`). pane-reaper reads it before it
  closes a space's last pane, so a `--no-worktree` session in a new space
  can close itself, and one made with `keep` or `--no-reap` never does. (A
  worktree session's space is a linked worktree's, which pane-reaper closes
  on that record alone, marked or not.) A space that was already open is
  never marked: not for a tab, a split or a worktree space herdr reused. A
  write that fails does not fail the create: without a worktree, the step
  says the pane will stay open and gives the command to run by hand; a
  worktree session loses nothing, and its step says nothing of it.
- **`create --settings FILE` starts one session with a settings file of its
  own.** The agent gets `claude --settings FILE` after everything else on
  its command line, so a caller that starts many sessions can hand each a
  lean profile without `[agents.extra_args]`, which reaches every session
  and which `--class` refuses. It works with `--class`, shows in
  `--dry-run`, and `--json` names the file in `agent_settings`. A file that
  does not exist, is not a regular file or is not a JSON object is refused
  before anything is made. The popup is unchanged.
- **`create --class` names the kind of work in place of three options.**
  `coordinator`, `design`, `critical`, `routine`, `reviewer` and
  `mechanical` each stand for a model, an effort and a permission mode, so
  a caller that knows what it is handing over chooses nothing else. An
  option flag beside the class still wins. `--json` reports the class under
  `policy`, and `provenance` reads `policy` for each option it set. A
  `[policy.class.<name>]` table in `config.toml` changes a class or adds
  your own; a repository's `.herdr-draft.toml` may not. The popup is
  unchanged (#431).
- **A class never spends usage credits, and refuses what it does not
  decide.** A session that would launch with Fable under `create --class`
  starts on it only where the account shows Fable inside its plan limits:
  its own usage window, current and below 100%, on a pick the account
  picker called eligible. Anywhere else, another machine, an unreadable
  account and a reading clauth marks stale included, it starts Opus at
  `xhigh`, and stderr and `--json`'s `policy.fallback` say why. A class
  with nothing pinning its account asks the configured picker. Three
  exceptions refuse the create with a new
  **exit 6**, nothing created and no pick spent: `window` (a usage window
  that limits the session's model at 95% or more, or a pick the picker did
  not call eligible), `machine` (a `--machine` other than the configured
  one) and `extra-args` (an `[agents.extra_args]` argument reaching the
  agent beside the session's options). `--accept NAME` goes ahead once a
  person has said yes; a dry run exits the same way. A yes to `window` is
  about one account: the refusal prints `--accept window=ACCOUNT`, another
  account's full window is refused again, and where the account picker
  chooses, a bare `--accept window` is refused. A refusal after a yes prints
  the whole value to repeat with, each yes already given and then the new
  one. A `--permission-mode` beside a class lowers its mode and never
  raises it: one more permissive than the class's own, or `inherit`, is
  exit 2, and `create --help` says so. A window below 100% no longer prints
  as "100% used" (#431).
- **`create` refuses an account that has not trusted the folder.** A session
  `create` starts has nobody to answer Claude Code's folder-trust question,
  so it stopped there with an empty pane, after the worktree and the pane
  were made. With the new `[clauth] account_config_dir` in `config.toml`
  saying where each account keeps its Claude Code files, `create` reads the
  account's own record first and exits 2 with nothing made, naming the
  accounts that have trusted the folder. `--account auto` refuses on an
  untrusted pick, and `--dry-run` makes the same check. In a git repository
  only a yes for the repository itself counts. One for a folder above covers
  plain folders and no repository, as Claude Code has it, and only those
  whose own settings hold no allow rule and no additional directory; one for
  a folder inside it is not counted either, which is stricter than Claude
  Code on purpose. A folder that holds a `.git` is a repository of its own
  here even when git passes over the entry for a repository further up. An
  account whose record cannot be read refuses and says why.
  `create` grants no trust and writes to no account's files. Without the key
  nothing changes, and the popup is unchanged (#438).
- **`⌃G` fills in the form from your prompt.** With a `[suggest]` table in
  `config.toml`, the popup opens on the prompt. Type what you want done and
  press `⌃G`: a quick model reads the prompt and your projects, and fills in
  the project, the title, the worktree toggle, the model, the effort and
  whether to plan first. Every key works while it thinks. `✦` then marks
  each row that changed, the footer says where the session went and why, and
  `⌃G` again puts your own form back. A `projects.md` beside `config.toml`
  tells it what your projects are, and `[suggest] command` puts a program of
  your own in place of the built-in one. Without the table nothing changes.
  `account_dir` pays for suggestions with the account your account picker
  gives that directory, and nothing in the popup's environment can pay
  instead (#414, #416, #417, #418, #419).
- **`herdr-draft skill map-projects` writes `projects.md` for you.** It prints
  a skill to run in an agent session: it reads each project's `CLAUDE.md`,
  README, listing and git remote, writes one line a project, and saves only
  what you accept. When you create with something other than what a
  suggestion put on the form, `suggestions.json` in the state directory notes
  the difference, and the skill proposes a better map from it (#420).
- **Every suggestion is logged, so a suggester can be measured on your own
  launches.** `suggestion-log.json` in the state directory notes each ask:
  how long the answer took to reach the rows, what it answered and changed,
  or why it failed, and, after a create, what was created and whether that
  was in the project the answer named. A command in `docs/manual-smoke.md`
  prints the totals without any prompt or project (#421).
- **The spawn skill is a quarter of its size, and `herdr-draft skill
  <topic>` prints the rest.** The installed `SKILL.md` was 54.9 KB, about
  14K tokens that every agent using it then carried. It is now under 15 KB
  and holds every rule. The reasons and the rare cases are five references
  the binary prints when a rule sends an agent there: `setup`, `placement`,
  `accounts`, `confirm` and `result`. The install is still one redirected
  file. Regenerate it after upgrading, as always (#405).
- **`create --worker` marks a session as reporting to the one that spawned
  it.** An agent that spawns several sessions and reads their results
  itself is their lead, and to you each of them is one more row to look
  past. `--worker` runs the command you name as `[worker] mark_cmd`, as
  `<mark_cmd...> <pane id> --lead <lead pane id>`, once the session is up.
  What a mark means is that command's business: a token a sidebar row
  reads, or an entry in a file. The flag is refused, with nothing created,
  when no `mark_cmd` is configured, outside a herdr pane, and for a session
  on another machine. A mark that fails leaves the session standing and
  says so, on stderr and in `--json`'s new `worker` key. The spawn skill
  says when to pass it, that a lead handing over to a successor names its
  workers' panes and its own in the handoff, rather than leaving them
  unmarked, and also tells an agent to start a title with the words a
  person would search for. `docs/configuration.md` documents
  the invocation.

- **The account picker is told the session's model and effort** (#374).
  Every picker call now carries `--model` and `--effort` with the values
  the agent will launch with, whenever the launch sets them, and the `auto`
  entry is previewed again when either changes. A picker can now avoid an account whose limit for that
  one model is spent: on 2026-11-23 `auto` launched a Fable session on an
  account whose Fable week was used up while its other windows looked
  healthy. A picker that rejects the new flags is asked again without them.
  `docs/account-picker.md` documents both.

- **A new worktree inherits the main clone's direnv allow and mise
  trust.** Without this, every worktree of a repository with an `.envrc`
  printed `.envrc is blocked`. herdr-draft now extends your allow or trust,
  on whichever machine the session runs on, but only where the worktree
  holds exactly the bytes you approved:
  - **Matching files only.** A worktree's `.envrc` is allowed only when it
    is byte-identical to the main clone's and direnv already allows that
    one. Its mise config is trusted only when every mise config file it has
    is the main clone's, and mise already trusts the main clone. A branch
    that changes either file keeps it blocked for you to review.
  - **The `.envrc` waits for mise.** When the worktree's mise config cannot
    be trusted, its `.envrc` stays blocked too. That includes a mise config
    with no mise found to ask about it. An `.envrc` that runs `mise
    activate` would otherwise stop the pane on mise's prompt. A trust left
    on a reused worktree path is removed when the content no longer
    matches. An explicit `direnv deny` is left alone.
  - **One line says what happened**, beside the worktree step in the popup
    and in `create`'s progress. `create --json` reports `envrc`, `mise` and
    `trust_error`. The allow races the new shell's first prompt, and on dev
    usually loses: that prompt prints `.envrc is blocked` once. So
    herdr-draft presses Enter in the untouched pane before launching the
    agent, and the fresh prompt loads the environment.
  - **A slow environment doesn't fail a create.** Before the agent is
    launched, herdr-draft waits up to a minute for the pane's direnv load to
    finish, reading the pane's foreground processes. If the environment is
    still loading after that, herdr-draft presses ctrl+c in the pane (at
    most twice) before anything is typed. The agent then starts without
    the environment, and `create --json` reports `env_load_interrupted`.
    direnv gives up on the first press. A load that ignores both presses
    still fails the start.
  - **On by default.** `[worktree] inherit_trust = false` turns it off. Only
    `config.toml` can set it.
- **The account list shows the session model's own window** (#385). clauth
  reports a weekly window per model, such as `7d fable`, and an account can
  read `7d 65%` while its Fable week is spent. When the session launches
  with a model, from the `options` row or `[agents.extra_args]`, the
  account row and every profile in the account list now carry that model's
  window: `alpha-1 · Max 20x · 5h 12% · 7d 65% · 7d fable 100%`, in the
  warning colour at 95% or more. In the list it is a figure without a gauge,
  after the shared week, and the bars and the reset time give up the cells
  it needs (#396). Where it still does not fit, in a narrow terminal, it is
  dropped whole and the list has the columns it had. A window is the model's
  when its label is `7d` and a word of the model's name, so `fable`,
  `claude-fable-5-2` and `fable[1m]` all find `7d fable`. With no model on
  the launch, no window of the model's own, or more than one that could be,
  nothing changes.

### Changed

- **`create` is refused without the plugin's environment.** A `create`
  reads `config.toml` and the remembered defaults from
  `HERDR_PLUGIN_CONFIG_DIR` and `HERDR_PLUGIN_STATE_DIR`, which herdr sets
  for the popup and for no ordinary pane. Without them, or with another
  plugin's, it used to print one line on stderr and go on from built-in
  defaults: a pinned account was then started through the built-in `clauth
  start` whatever `[clauth] launcher` said, and the folder-trust check did
  not run. It now exits 2 before it reads or makes anything, a dry run too,
  unless `HERDR_PLUGIN_ID` names this plugin and both directories are set.
  The line names what is missing, or whose the environment is, and gives
  the three assignments. **A script that ran `create` without them now
  fails**: set them in the same command
  ([Export the plugin environment](docs/create.md#export-the-plugin-environment)).
  To run on built-in defaults on purpose, point both directories at empty
  ones, with the id. The spawn skill's section 2 says the same, so an
  installed copy is stale until regenerated.

- **The spawn skill lets a planned session that then works alone close its
  pane.** It told an agent to pass `--no-reap` for every `plan`-mode
  session. Now a session that gets one approval and then works alone, such
  as a row of a work board, keeps `--reap`, also while it waits for its
  review. `--no-reap` is for a session somebody goes on steering, and for
  one the agent is unsure of where the configuration turns the reap on.
  Regenerate an installed copy to get it. `create` itself is unchanged.
- **The spawn skill names a session for its workstream and places it
  there.** A title's first word is the workstream's tag, the same in every
  session of one lead's work, so herdr's search finds them all. Without a
  worktree, a workstream's session opens in the workstream's space
  (`--placement tab-here` from the lead, `--workspace <id>` from anywhere
  else), and a successor opens beside the session it replaces, never in a
  space or a worktree of its own. The placement reference has the reasons.
  The skill's text changed, so `skill --check` calls an installed copy
  stale until it is regenerated. `create` itself is unchanged.
- **`create --no-worktree --branch NAME` is refused** (exit 2), naming
  both flags. Without a worktree no flag checks a branch out, so the name
  used to be dropped in silence and the session started on whatever its
  checkout had. `--no-worktree=false`, a request for a worktree, still
  takes `--branch`. The spawn skill's placement reference says so.
- **`create --branch NAME` and `create --base REF` ask for a worktree.**
  Given with neither `--worktree` nor `--no-worktree`, either one now gets
  the worktree it describes, over every default, and `--json` gives the
  worktree's provenance as `flag`. Where a default had turned the worktree
  off (this project's memory, a repository's `.herdr-draft.toml`, your last
  choice anywhere, `config.toml`), both used to be dropped in silence and
  the session started on whatever its checkout had; your last choice
  anywhere is rewritten by every create, so one `--no-worktree` session
  was enough. Outside a git repository, where no worktree can be made, the
  create is refused (exit 2), naming the flag and the directory. `--base`
  beside `--no-worktree` is refused (exit 2) as `--branch` is: it used to be
  accepted and dropped. So is either flag beside `--workspace`, or beside a
  `--placement` other than `new-space`, which a worktree session cannot
  have: where a default had the worktree off, that create used to go
  through, in a tab or a split, without the branch or base. The refusal
  names every flag to leave off. The form is unchanged: its branch and base
  can only be reached with the worktree on.

- **The `/spawn` skill asks only when a class does not decide.** An agent
  handing work off names the class of work, dry-runs `create --class` once
  and creates, with no question. It asks once, with the reason as printed,
  when `create` exits 6 on an exception, and passes `--accept` only after a
  yes. A task no class fits keeps the two dry runs and the one question it
  had. The skill's table of classes is held to the built-in one by a test.
  What the question used to show before the create, the agent's report now
  says after it: the class, the account, and any fallback. Regenerate the
  installed skill after upgrading (#431).
- **The `/spawn` skill settles three things an agent had to guess.** Work on
  a branch that already exists starts in that branch's own checkout, where
  it used to be cut a second branch. A file you hand the agent goes in as it
  is only when it is a whole brief; otherwise the agent leaves it unedited
  and writes a brief that points to it. And `--reap` goes to a session
  nobody will write to again, when `herdr plugin list` shows pane-reaper
  enabled. A brief now also says that nothing is pushed unless you or the
  repository's rules allow it, and the agent's report names the branch.
  Regenerate an installed skill after upgrading (#431).
- **The `/spawn` skill closes what a class left open.** It says that a
  class with no `--account` asks your account picker, so the account a dry
  run names is a dry pick and the create can bill another. After a yes to a
  `window` exception it passes the `--accept window=ACCOUNT` that `create`
  printed, so the yes covers the account you were asked about. A class
  beside `--no-worktree` starts in `plan`, or in `manual` when it reports
  to the agent that started it, unless the session has that checkout to
  itself, in the same words in the skill and its reference, which used to
  disagree. A `--permission-mode` that `create` refuses as more permissive
  than the class's is left off, a mode `create` does not take is passed as
  `manual`, and a refusal after a yes is a new question. A brief is a file
  however short it is. A coordinator is
  never given `--reap`, a stale copy no longer stops a spawn, and a session
  that has to report to the agent starts on this machine though the project
  is routed elsewhere.
  Regenerate an installed skill after upgrading (#431).
- **A new space's tab keeps its number again.** A `new space` or worktree
  session no longer renames the space's only tab after its title. herdr's
  sidebar shows a tab's name whenever the tab has one of its own, even when
  it is the space's only tab, so each such session read `title · title`.
  With herdr's default name the tab is hidden, the title appears once, and
  the space label gets the columns the duplicate took. The progress stack
  and `create`'s stderr lose their `naming tab` step. A tab herdr-draft
  opens beside tabs of yours is still named for the session: `tab here`,
  `tab in <space>`, and the tab a worktree session claims in a space that
  was already open.
- **A narrow account list shortens its bars before it drops a figure**
  (#396, #69). It used to keep both ten-cell bars and give up the reset time
  and the session model's window, so at 80x24 a row could read
  `rate limited` beside `5h 12%` and `7d 65%` with the window that caused it
  off the screen. Now both bars shorten to five cells, then both go, and only
  then the reset time, so most lists at 80x24 now keep it. A bar is never
  drawn without its figure. A list that fits with ten-cell bars looks the
  same as before. With an account picker, the bars leave room for the
  longest name it could pick, and the `auto` entry's badge reads `asking…`
  while it is asked, so the figures stay in place when the answer comes.
- **An account that cannot run the session now is dim in the account list**
  (#398). A row marked `auth failed` or `rate limited` was as bright as a
  healthy one, so finding an account that works meant reading the right-hand
  edge of every row. Its name and figures are now dim when it is
  `auth failed`, or when its `5h` window, its `7d` window or the window of the
  session's model is at 95% or more. A row that is `rate limited` only for
  another model stays bright, and so does an `expired` one. The `!` and the
  words at the right keep their colours, and a dim account can still be
  pinned.
- **The quiet words in a list are easier to read** (#306). An issue's
  identifier and status, a session's state, pane count and repository, an
  account's plan and the `asking…` beside `auto` were drawn in the colour of
  the rules, which is chosen for lines and not for text. On most themes that
  was hard to read, and on nord close to invisible. They are now in the same
  dim colour as the row labels. The rules, the scrollbar and the account
  list's bars look as before. If you set `overlay0` in `[palette]` to change
  those words, set `dim_text` now.

### Fixed

- **Once a create stops, every line of the failure screen says what is true
  now** (#397).
  - A step that never started reads `not run`. It read `queued`, or words
    written for a step that runs, such as `waiting for the agent`. While the
    create goes on, such a step still reads as before.
  - When `remove` is refused because the worktree has commits its base does
    not, the reason names the base as you chose it and a short id:
    `worktree has 1 commit(s) not on main (78803a0)`, or `HEAD (78803a0)`
    when you chose none (#206). It named a 40-digit commit id alone. For a
    session on another machine it names origin's branch, such as
    `origin/main`.
    `create` says the same on stderr and in `clean_refused`, so a script
    that read the full id there now gets git's short one, which resolves in
    the repository.
  - When `remove` is refused because the session joined a space that was
    already open and has no label, the reason names the space by its id,
    not as `""` (#67).
- **The failure screen shows its reasons in full** (#395). When a create
  stopped, the failed step's reason was cut at the end of its row, and the
  reason `remove` was unavailable was cut mid-word with no mark, while the
  rows between them stayed empty. A step's reason that does not fit its row
  is now repeated whole above the buttons. It is wrapped, and so are the
  `remove` line and the error of a remove that failed. A popup too short for
  everything cuts the repeated reason first. That one keeps its end, after
  `<step>: …`. The `remove` line and a failed remove's error keep their
  start, and end in `…`.
- **The error for a prompt herdr failed to send no longer quotes the
  prompt** (#395). It named the whole command, so a long prompt buried
  herdr's reason, in the popup and in `create`'s stderr and `--json` `error`
  alike. It now reads `herdr agent prompt <pane>: ` and then the reason. The
  prompt itself is handed back as before: in the file the popup names, below
  the error on `create`'s stderr, and under `unsent_prompt` or
  `unconfirmed_prompt` in `--json`.
- **A `rate limited` account no longer counts down for the wrong window**
  (#399). The time at the end of an entry in the account list is the
  five-hour window's, or the weekly one's when the five-hour window has none.
  An account whose week or model window was spent still showed it, and read
  as if it came back then. A `rate limited` entry now shows the time only
  when its window is the only one at 95% or more. Other entries keep their
  time.

- **An `auto` account pick is no longer drawn as healthy when the picker
  says it is not** (#384). On 2026-12-01 the account row read
  `auto → <profile> · Max · 7d 100%` for an account whose week was spent,
  in the colour of any other pick.
  - The popup now asks the picker with `--strict`, as `create` does. A pool
    with nothing usable is a refusal on the row, with focus on the account
    list, and no longer an account handed over without a word. Whatever
    else a picker refuses under `--strict`, such as a machine over a load
    ceiling it enforces, the popup now refuses too.
  - The `auto` entry marks a window at 95% or more in the warning colour,
    as a hand-pinned profile's row does.
  - It shows the window of the session's own model (`usage.model_window`),
    and names a `class` other than `eligible` in the warning colour. In the
    account list the entry is marked, and both are named under the list.
  - An account row too narrow for all of its parts drops the ones that
    only inform, the plan and any window with room, before one that warns,
    and keeps each part's colour. It used to fall back to plain text. This
    changes a hand-pinned or `active` row too: in a 44-column popup it
    reads `active · 5h 12% · 7d 40%` where it read
    `act… · Team · 5h 12% · 7d 40%`.
    A row that leaves out a part that warns ends in `…`.
  - A `reason` sent with a pick appears on the panel.
  - A refusal's reason is drawn beneath the account list, wrapped onto up
    to three lines of 88 characters. The popup's own width shows those
    lines whole; a window under 92 columns cuts each at its edge, and a
    longer reason is cut at the third line. It was the `auto` entry's
    badge, where a sentence squeezed every profile's name and gauges down
    to `…`, or vanished when it was longer still.
  - `create` prints the class, its reason and a spent model window on
    stderr, and `--json` gains `account_pick`.
  - `docs/account-picker.md` documents the optional keys.

- **The popup closes once the prompt lands, not when the agent's first
  turn ends.** After a submit, the new session appeared but the popup
  stayed on the pane it was opened from, ignoring Esc, until the new agent
  paused: 10 s and 53 s after the session was created on two ordinary
  submits. herdr's `agent prompt --wait` waits out the agent's whole turn
  unless told otherwise, so a turn longer than `prompt_wait_ms` ended on a
  "delivery unconfirmed" failure screen over an agent that was working
  fine. herdr-draft now asks herdr to stop waiting at the agent's first
  reaction, which is the proof the prompt landed. The popup closes about
  a second after that. Headless `create` returns at the same point.
- **A prompt is no longer sent twice in one message after a stall** (#371).
  When the agent did not react to a prompt within five seconds,
  herdr-draft typed it again. Sometimes the first copy was still in Claude
  Code's input box, its Enter not acted on, so the agent got the prompt
  twice in one turn while the run reported `sent`. The retry now reads the
  input box first:
  - **The prompt is still in the box:** it presses Enter on it, unless
    herdr reports the agent waiting on a dialog.
  - **The agent is already working on it:** it sends nothing.
  - **No input box on screen**, a dialog or an error in its place: it types
    nothing (#373). The agent may be holding the first copy behind what it
    shows, and a retype once left two copies there. The run says so, and
    to press Enter in the box once it is back.
  - **An empty input box:** it types the prompt again, as before.

  If Enter changes nothing either, the run says the prompt is most likely
  still in the box and to press Enter there, instead of offering it back to
  paste. The spawn skill and `docs/create.md` describe this `unconfirmed`
  case too.
- **A long prompt left in Claude Code's input box after a stall is now
  submitted** (#380). Claude Code shows a long prompt in an input box that
  scrolls, with the prompt's start above the screen, and the stall retry
  took that for no input box at all. It typed nothing and reported the
  prompt unconfirmed, although one Enter would have sent it. The retry now
  recognises the scrolled box and presses Enter when the box shows the
  prompt's end, with room above it for the prompt's start. A scrolled box
  that does not show the prompt that way gets nothing pressed or typed, and
  the run says to read the pane first, because the box may hold only part
  of the prompt.
- **A failure or a warning after a create no longer waits out of sight**
  (#375). herdr draws the popup only over the tab it was opened from, and
  the create moves you to the new session, so the keep-or-clean screen,
  and a success held to show a warning, waited where nobody was looking.
  Until it was answered, herdr refused to open another popup. herdr-draft
  now brings you back to the popup's tab when either screen appears.
- **A long paragraph in the prompt is no longer squeezed into five rows**
  (#150). The prompt panel grew with the line breaks in the text, not with
  the rows the text wraps to, so a prompt that was one long paragraph
  scrolled inside five rows above a blank space. It now takes the rows it
  needs, and scrolls only when the panel has no more. A prompt pasted into
  the panel is shown from its first line whenever all of it fits. Before,
  the panel could stay scrolled to the end.

## 0.2.0 — 2026-10-14

**Install:** `herdr plugin install ZviBaratz/herdr-draft --ref v0.2.0`.
The requirements are 0.1.0's; starting a session on another machine
also needs herdr 0.9.1 or later on both machines.

### Added

- **A session can start on another herdr machine** (machine spec).
  `config.toml`'s new `[machine]` table maps project directories to herdr
  machines you have saved (`[machine.paths] "~/work" = "dev"`, longest
  match wins, plus a `default`). A project then opens on its machine from
  the popup, `create` and the spawn skill, with no step of its own. The
  popup grows a `machine` row offering `local` and the machines the table
  names. `create` gains `--machine`, which accepts the same names.
  `--machine local`, or `←` on the row, keeps one session here: one that
  drives this machine's browser or a USB device. The choice is never
  remembered.
  - **Checked first, never a fallback.** Before anything is created,
    herdr-draft asks herdr to reach the machine and asks the machine over
    ssh whether the project is there, at the same path under its home. A
    machine it cannot reach is refused with the reason: the row says so and
    `⌃S` refuses, and `create` exits 3 naming `--machine local`. Nothing
    falls back to this machine.
  - **What changes on another machine.** The session opens in a new space
    there. A worktree is cut from origin's copy of the base after a fetch on
    that machine, so only pushed work is there. The account row and
    `--account` do not apply: that machine uses its own login. The popup
    posts a notification here saying where the session went.
  - **What it needs.** herdr 0.9.1 or later on both machines; the plugin
    itself still installs on 0.9.0. `.herdr-draft.toml` cannot set
    `[machine]`: a repository does not choose which host runs your code.

### Changed

- **The popup's base list offers `origin/<name>` under a local `<name>`
  that is behind it** (#361). The list folded origin's copy of a branch
  into the local branch's row however far apart the two were, so once a
  clone had a local `main` it could not offer `origin/main` at all. The
  worktree panel's note (#354) said `main` was behind `origin/main`, and
  the only ways on were to cancel and update `main` by hand, or to cut from
  it knowing it was stale. A local branch whose upstream is origin's copy
  of it, and which that copy has commits it lacks, now has `origin/<name>`
  on the row directly under it. A branch that is current, or only ahead,
  is still one row. The extra row counts against the list's 50. A
  remembered or configured `main` stays on the local branch, as it does in
  `create`; picking `origin/main` is up to you, and clears the note.
- **A base that is a local branch behind its upstream says so** (#354).
  git resolves `--base main` as the local `main`, wherever it was last
  left, and nothing is fetched first. In a repository worked only through
  worktrees nobody moves that branch, so sessions started arbitrarily far
  behind `origin/main` without a word, and reasoned about code that had
  since changed. When the base a worktree is cut from is a local branch
  behind the remote-tracking branch it tracks, `create` now prints one
  `herdr-draft create:` line with the count and the `--base` that starts
  from the remote's copy, a `--dry-run` included. The popup shows the same
  note on the worktree panel, re-counted after its own fetch. Both count
  as of the last fetch, add no network call, and never refuse a create:
  the base used is still the base asked for. `create --help` and the spawn
  skill now say that a bare branch name is the local one, and the skill's
  examples pass `--base origin/main`.
- **The `terminal` theme learns the host terminal's real colours** (#347).
  It was the one palette this process could not measure: since #304 it
  sends the terminal's own ANSI palette entries rather than an RGB guess,
  which is right, and means no contrast floor could apply to it — a label
  tier or an `invalid` marker that your scheme draws too faintly stayed too
  faint. The popup now asks the terminal what it actually draws (OSC 10,
  11 and 4, answered by herdr 0.9.0 from the host's own theme) and applies
  the same floors every other theme gets. A colour that clears its floor
  stays an ANSI index and goes on following your terminal; only one that
  does not is replaced. The focused row gets its fill back, computed from
  your real background, which is what #276 removed for want of one.
  Nothing waits for any of this: the form draws first and repaints once,
  about 20ms later, and a terminal that does not answer within 250ms keeps
  exactly today's screen — as do an older herdr and headless `create`.
- **The popup draws before its slow reads answer** (#293). `Bootstrap` used
  to resolve the Linear API key, read clauth and probe a configured account
  picker before the first frame, so the pane stayed blank for up to sixty
  seconds while a credential helper waited for you to approve a read. Those
  three now run once the form is on screen, and the rows say what they are
  waiting for: `waiting for api_key_cmd…`, `fetching assigned issues…` and
  `reading clauth profiles…` on the panel, or a dim `loading…` on a row
  with nothing to pick yet. The form is usable throughout. `⌃S` while
  clauth is still being read waits five seconds and then creates anyway,
  under what `config.toml` names; `⌃S` resting on `auto` while the picker
  is still being checked waits the same five seconds and then refuses,
  rather than launch under an account nobody chose.
- **A failed Linear key keeps a cached issue list pickable** (#292). The
  list on disk used to be discarded whenever the key could not be
  resolved — a transient `op read` timeout cost you the whole `issue` row
  for the session. It now stays selectable with the reason on the panel,
  which is what a failed *refresh* already did.
- **An `api_key_cmd` that exits 0 and prints nothing** is reported rather
  than treated as "Linear is not configured", when nothing else supplies a
  key. `create --issue` said "Linear is not configured (set [linear]
  api_key_cmd in config.toml)" to users whose `config.toml` named the
  command it had just run; it now says `api_key_cmd printed nothing`, on
  the same exit code.
- **The `terminal` palette draws in your terminal's own colours** (#304).
  Nine of its twelve colours were xterm's default RGB values, so a terminal
  that redefines red still got xterm's red. They now come from your
  terminal's own palette, as herdr's own `terminal` theme's do. The
  contrast floors never applied to this palette, and still don't: its
  colours are whatever your terminal says they are.
- **herdr's `name = "terminal"` now draws in the `terminal` palette**
  rather than in your dark theme. It used to fall back because the palette
  could not be known from a file; now that it sends your terminal's own
  colours there is nothing to know. `auto_switch` still uses `dark_name`.
- **The focused row has no fill on the `terminal` theme** (#276). A grey
  fill drew `invalid` on the project row at 1.00:1, and the terminal's
  bright black, measured across 43 real terminal colour schemes, still left
  it under 3:1 on 38 of them. With no fill, the row's words sit on your
  terminal's own background, where its colours are meant to be read. The
  row is marked by the `▌` and a bold value; herdr leaves its own cursor
  row unfilled on this theme too.
- **A launch the pane's shell refused says so** (#350). When a create's
  launch line is rejected before the agent starts — a shell function in
  front of `clauth` refusing the launch, a shell rejecting a glob in
  `[agents.extra_args]` — the pane holds the reason, and the failure
  reported only `waiting for agent detection … timed out`. It quoted the
  pane already, through `herdr agent read`, which resolves its target
  through herdr's agent registry and so answers `agent_not_found` for the
  one pane this is ever about: the one where no agent started. It now
  reads by pane instead, and quotes six lines rather than three — on the
  refusal it was measured against, five to reach the line naming the
  account past a two-line shell prompt, six to reach the command that was
  run. A `herdr agent start`
  that times out gets the same quote: it gives up with a bare "timed out
  waiting for agent startup" and previously read nothing. Only that one
  start failure reads the pane — every other kind already says what went
  wrong in its own error.
- **A refused launch is quoted from the refusal down** (#357). The six
  lines a detection or startup timeout quotes were counted against one
  wrapper's refusal, and the refusal that wrapper prints now is longer:
  six lines of its own above a two-line prompt, so the quote showed the
  file's error and three hints but neither the word `refused` nor the
  command that was run. A fixed count fitted to the next refusal would miss
  the one after it, so the quote now reaches up to the lowest
  `<program>: refused` line and the command above it, up to twelve lines.
  It only ever grows: a screen with no such line, or one whose refusal is
  already inside the six, is quoted exactly as before.
- **A prompt is never typed into the spend-limit dialog** (#349). Claude
  Code's "You've hit your monthly spend limit" screen is a blocking
  selection dialog whose highlighted option is "Adjust monthly spend
  limit: Unlimited", and the guard that stops a queued prompt's Enter
  answering a dialog did not recognise it — so the one retry a stalled
  send is allowed could have raised your spending cap. It is now two
  signatures in that list, beside the first-run trust prompt. Seeing that
  screen *after* a send is judged the way every other dialog is — by
  whether the prompt is still on the pane under it. With the prompt
  visible the agent took it and then hit its cap, and the create is a
  success; with no trace of it the Enter went into the dialog, and the
  create says so rather than reporting clean over a raised cap.
- **The spawn skill says what a clean `--dry-run` does not settle**
  (#349, #350, #351). Three facts an agent could not have known from the
  document: `account_usage` covers usage windows only, so a monthly spend
  cap is invisible to it and a clean reading is not a promise the session
  will start; an account can be refused at launch by whatever stands in
  for the launcher in the pane's shell, which section 5 now says how to
  probe — bare, since a wrapper around the probe reaches the binary and
  answers for an account the pane will refuse; and a `--no-worktree`
  session carries no worktree metadata, so the sidebar has nothing to
  group it under and `--placement new-space` gives it a space outside the
  repository it is working in.
- **The spawn skill's launch probe no longer assumes the gate refuses one
  account at a time.** The refusal section 5 quoted, machine ownership, is
  gone from the wrapper it came from; the one that remains refuses every
  account while a configuration file the shell reads is broken, so section
  5 now quotes that one and says what follows from each kind — a refusal
  naming no account rules out every account, and another account is not
  an option to offer. It also replaces the `command clauth start …`
  differential, which could only ever answer "both succeed" after a bare
  probe had succeeded and so told the reader *unknown* on every healthy
  machine, with `type clauth`: a shell function or alias means the probe
  went through the gate, and a path means it did not. The
  `CLAUDE_FOREIGN_PROFILE_OK` override is no longer mentioned, since it no
  longer exists.

## 0.1.0 — 2026-09-22

The first release. herdr-draft is a [herdr](https://github.com/herdrdev/herdr)
plugin: a one-screen dialog, opened in a herdr popup, that creates a fully
configured agent session in one submit, and a headless `create` command that
makes the same session from a script or an agent.

**Requirements:** herdr 0.9.0 or later; Go 1.25 or later on the machine you
install on, since herdr builds the plugin from source; Linux or macOS.
Optional: a Linear API key, [clauth](https://github.com/uwuclxdy/clauth)
0.14.1 or later, and the pane-reaper plugin.

**Install:** `herdr plugin install ZviBaratz/herdr-draft --ref v0.1.0`, then
bind `zvibaratz.draft.open` to a key as the [README](README.md#bind-a-key)
shows.

### The dialog

- Nine one-line rows that never move: `issue`, `title`, `prompt`,
  `project`, `worktree`, `placement`, `agent`, `options` and `account`, over
  one panel that belongs to the focused row. `issue` appears with Linear and
  `account` with two or more clauth profiles, so most people see seven.
- **Worktrees:** a branch derived from the title; a base from `HEAD` or the
  50 most recent branches, remote-only ones as `origin/<name>`; an existing
  or invalid branch refused before anything is created; no upstream tracking
  of the remote branch a session was cut from.
- **Placement:** a new space, a tab or split beside the current pane, or a
  tab in the project's open space, which is the default when there is one. A
  worktree session always runs in the worktree's own space.
- **Options:** the agent's model, effort and permission mode, per session.
  The panel shows what `[agents.extra_args]` passes and what each choice
  sends. Only `claude` declares options.
- **Linear:** a selected issue seeds the title, branch and prompt. Read-only.
- **Accounts:** pin a clauth profile, with each profile's plan and five-hour
  and seven-day usage, or let an account picker choose.
- **Prompt:** `⌃J` for new lines, and a `keep · reap` toggle that asks the
  agent to mark its pane ready for pane-reaper once its work is saved.
- Every check a create waits for is bounded, and one that cannot answer
  refuses the create rather than guessing.

### Headless `create`

- The same session, resolved through the same defaults as the form, for
  scripts and agents. Flags for every row, including `--model`, `--effort`
  and `--permission-mode`.
- `--json` output with ids, provenance for every value, the agent's launch
  arguments, and the prompt's fate: `sent`, `unsent` or `unconfirmed`.
- `--dry-run` runs every check and creates nothing. Exit codes 0 to 5
  separate bad usage, an unreachable herdr, a first step that made nothing,
  and a check that timed out.
- `--on-failure keep|clean`. A clean removes only what the run made,
  including a worktree branch it created that holds no work.
- Sessions open in the background: `create` never moves your view to the
  session it makes. The popup does, since there you asked for the session.

### Defaults and configuration

- Defaults resolve through one chain for the form and `create`: this
  project's memory, the repository's `.herdr-draft.toml`, your last choices,
  `config.toml`, then built-in defaults.
- `.herdr-draft.toml` lets a team share five creation defaults. Its
  allow-list is a trust boundary: a cloned repository can never name a
  command, a path outside itself or a credential, and anything else in the
  file is reported and ignored.
- `config.toml` covers Linear, clauth and the account launcher, agent
  favorites and arguments, per-agent session options, timeouts, worktree
  trust, pane-reaper, and colour overrides.
- Colours follow your herdr theme, with minimum contrast enforced for every
  colour that marks a region or carries a word, across all builtin themes.

### Agents and accounts

- `herdr-draft skill` prints a `/spawn` skill that teaches Claude Code
  agents to hand work off through `create`. `skill --check` tells you when an
  installed copy is stale.
- clauth integration, with a configurable launcher and an opt-in wrapper
  mode for a shell-function `claude`.
- A documented account picker protocol: any executable that follows it can
  choose the account per session. None is bundled or discovered.

### Reliability

- The first prompt is never typed into a dialog. Claude Code's trust prompt
  in a new worktree is a pause in the popup, not a failure.
- A prompt whose delivery cannot be confirmed is reported as unconfirmed,
  with a copy saved, and is never resent blind.
- A broken Linear key or an unreadable clauth degrades one row; only an
  unreachable herdr, a missing plugin context or a broken `config.toml`
  stops the popup opening.

### Known limitations

Each is explained in [Troubleshooting](docs/troubleshooting.md#known-limitations).

- `create` fails at once on Claude Code's trust prompt, since nobody is
  there to answer it.
- The popup stays blank while it resolves the Linear key, reads clauth and
  probes an account picker, each within its own time limit.
- A session herdr restores after a restart loses its pinned account.
- The popup has no menu entry, only a key binding or the command line.
- After `herdr update`, `create` exits 3 from panes the old server opens,
  until the server restarts.
