# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this is

herdr-draft is a [herdr](https://github.com/herdrdev/herdr) plugin: a
standalone Go + Bubble Tea (charm.land/bubbletea/v2) TUI binary that herdr
launches in a popup pane. It is a stack of one-line rows over a single
detail panel — issue, title, prompt, project, worktree, placement, agent,
account — and drives herdr exclusively through its public CLI
(`$HERDR_BIN_PATH`), never the raw socket API. The same binary also carries
a headless `create` verb that produces the same session without the popup.

Fourteen documents in `docs/specs/`, and the citation convention distinguishes
them. A bare "spec §N" in a code comment means v1, the 2026-08-31 design;
every other document that code cites by section carries a prefix:

| citation | document (`docs/specs/`) | what it replaces |
|---|---|---|
| bare `spec §N` | `2026-08-31-herdr-draft-design.md` (v1) | — |
| `v2 spec §N` | `2026-09-02-herdr-draft-v2-design.md` | v1's §6 (the form) and §7 (skin & mouse) |
| `v3 spec §N` | `2026-09-02-herdr-draft-v3-design.md` | v2's §4 (the screen), §7 (skin, palette, mouse), §9 (degradation) and §6's `account` row; its §13 itemises every superseded sentence |
| `placement spec §N` | `2026-09-03-placement-and-pane-ownership-design.md` | parts of v1, v2 and v3, itemised in its §12; its own §14 then reverses its §5.3 and §6.1, §15 names the tab a session opens, and §15.5 reverses that for a new space |
| `spawn-skill spec §N` | `2026-09-16-spawn-skill-design.md` | — |
| `reap spec §N` | `2026-09-17-pane-reaper-ready-design.md` | amends v2's §6, §8, §10, §11 and §13 and v1's §12; its §12 itemises |
| `agent-options spec §N` | `2026-09-18-agent-options-design.md` | reverses v1's §3 and §16 item 3 and v2's §16, and amends v3's §4 and §7.2, v2's §8, §11 and §13 and v1's §12; its §12 itemises |
| `draw-first spec §N` | `2026-09-21-draw-first-design.md` | amends v1's §6, §8, §9, §10 and §13, v2's §6.1 and §13 and v3's §12; implemented 2026-09-22 (#293, #292); its §12 itemises |
| `host-colours spec §N` | `2026-09-23-host-colours-design.md` | amends v3's §5.3a (the `terminal` exemption becomes conditional) and §5.4 (the focused row's fill returns); implemented 2026-09-23 (#347); its §13 itemises |
| `machine spec §N` | `2026-10-13-machine-design.md` | amends v2's §10, §11 and §13, the placement spec's §14 and v3's §7.2, and adds the `v0.9.1` citation exception below; its §15 itemises |
| `suggest spec §N` | `2026-12-08-suggest-design.md` | reverses part of v2's §16, and amends v1's §12, v2's §3, §8, §10 and §11, v3's §5.4, the agent-options spec's §7.2 and the spawn-skill spec's §3; implemented but for §17's step 6, the trial before a release (its header says which issue built which sections); its §18 itemises |
| `policy spec §N` | `2026-12-12-spawn-policy-design.md` | amends v2's §11 and §13, the agent-options spec's §8.1 and §8.2 and the spawn-skill spec's §4 item 7; built in three parts, the skill's live acceptance run not yet done (its header says); its §10 itemises |

Two more carry no section prefix, so name them by filename:
`2026-09-07-herdr-membership-assessment.md` is the evidence base for
`2026-09-08-herdr-8.1-8.2-correction.md`, which retracts the placement
spec's §2.4 and §8.1. The supersession chain is v1 → v2 → v3 → placement →
correction.

Everything each document did not replace stays authoritative, which is why
plenty of live code still cites v2 §7 and v2 §9 correctly. Most non-trivial
doc comments cite a spec section, a "fix round" finding, or a
live-checkpoint discovery — read them; they usually explain a non-obvious
constraint rather than restating the code.

**Every section number is reused, so before you write or trust a bare
`spec §N`, open v1 §N and confirm it says what the comment claims** (#287).
v1, v2 and v3 cover largely the same ground under the same numbers, so no
range of numbers is safe bare. When you count citations, join each comment
paragraph first (a prefix may sit on the line before) and search
case-insensitively (`Spec §N` opens a sentence). What the check catches:
[the citation section](docs/conventions.md#spec-citations-why-a-bare-citation-needs-checking).

## Commands

```bash
just build   # go build -o bin/herdr-draft ./cmd/herdr-draft
just test    # go test ./...
just unused  # staticcheck -checks U1000 -tests=false ./...
just check   # gofmt -l . (empty) && go vet ./... && just unused && go test ./...
just live    # the real form under a pty, every input stubbed, screen to stdout
just live-selftest  # that driver's terminal emulator alone, fed bytes; <1s
just screenshots    # docs/images/*.svg from the showcase golden frames
just frames-selftest  # the frame-to-SVG converter's own tests
just claude-md       # this file against its derived size ceiling (needs full history)
just claude-md-selftest  # that guard's own tests
```

`live` and `live-selftest` need `python3` and sit outside `just check` and
CI on purpose — `hack/live/README.md` has why, the usage, and the ways a
pty reading can still mislead you. `screenshots` and `frames-selftest` need
`python3` too; the README's images are drawn from the `showcase-*` golden
frames in `internal/app`, and `TestShowcaseImagesAreCurrent` fails `just
check` when an image is older than its frame or the converter. So a change
that moves a showcase frame is finished only after `go test ./internal/app/
-update` AND `just screenshots`.

Single package/test: `go test ./internal/plan/...` or
`go test ./internal/app/ -run TestHandleSubmit`.

`just unused` needs **staticcheck**, pinned only in the justfile's
`staticcheck_version`: never repeat the number elsewhere, and never pin it
as a `tool` directive in `go.mod`, which would raise the `go` line for
everyone who installs. It is a real gate (`go vet` cannot see unused
unexported code); `-tests=false` is the load-bearing flag
([why](docs/conventions.md#commands-staticcheck-and-just-unused)).

`just claude-md` holds this file under a ceiling derived from its git
history, which only falls (`hack/check-claude-md.sh`, in CI). Put a rule's
operative line here and its reasons in
[`docs/conventions.md`](docs/conventions.md), beside the rule they back;
read that section before you change or relax a rule.

Manual release smoke (Path A/B × worktree on/off, plus the headless `create`,
the repo config and per-project memory) is in `docs/manual-smoke.md` — not
part of CI, run it by hand before a release. Read its warning before running
`herdr-draft create` anywhere: herdr exports the pane variables into every
shell, so a `create` in your own session creates a real session there.

`go test ./...` covers unit tests plus golden-frame rendering tests
(`*frames_test.go`) with no real I/O — every package that touches herdr,
git, Linear, or clauth is tested against a small local interface + fake, never
the real subprocess/network.

## Architecture

Layering, outermost to innermost
([in full](docs/conventions.md#architecture-in-full)).

- **`cmd/herdr-draft`** — deliberately thin `main`, and the verb router
  (v2 spec §13): no argument opens the popup; `create`, `skill`, `help` and
  `version` are verbs; anything else prints usage to stderr and exits 2.
  `dispatch` takes the popup and the verbs as injected funcs.
- **`internal/app`** — the real `tea.Model`, and the *only* package that
  performs I/O orchestration and routes values between fields. It declares
  the **row order** in one place: the `sections` slice in `New`.
  `Bootstrap` refuses only an unparseable plugin context, an unreachable
  herdr or a broken `config.toml` (spec §9); a broken Linear key or clauth
  load degrades that one field. **Before the first frame it runs no subprocess but `herdr
  workspace list`** (draw-first spec §3.1): the Linear key command, `clauth
  status --json` and the picker probe run from `Init`, and the **row set is
  fixed before the first frame** from local reads alone
  (`linear.KeySourceConfigured`, `linear.LoadCache`, `clauth.Peek`).
- **`internal/create`** — the headless verb (v2 spec §13). `Run` resolves
  everything unset through `internal/defaults`, builds and executes the
  same `plan.Op` list the form does, and returns the exit code
  `docs/create.md` documents.
  It owns **no precedence of its own**: `equivalence_test.go` asserts the
  form's and `create`'s `plan.Input`s are identical field for field.
  Progress goes to stderr; stdout carries a created session and nothing
  else. `--dry-run` stops before `plan.Execute`, spends no pick, writes no
  memory and adds nothing to `plan.Input`.
- **`internal/form`** — "the form is a dumb view" (spec §4): no I/O, no
  knowledge of herdr, git or Linear. **Read the `Section` shape first**
  (`form.go`): `Label()`, `Row(w)` — exactly one line, always — and
  `Panel(w, h)`/`PanelRows()`, rendered only for the focused section.
  Verdicts and candidates are pushed in from `internal/app` through
  setters on each field's *concrete* type (`field_*.go`); the `Section`
  interface deliberately does not expose them.
- **`internal/plan`** — `build.go` maps `plan.Input` to an ordered `[]Op`
  with **no I/O at all**; `exec.go`'s `Execute` runs them against a
  `herdrc.Runner` and implements the keep-or-clean gate; `dialog.go` holds
  the known blocking-dialog signatures.
- **`internal/defaults`** — the layered-defaults resolver (v2 spec §10),
  and **the only place the precedence chain exists**. Pure: `Resolve`
  takes every tier already loaded. The `Tier` constants are ordered
  by precedence, last writer wins, and `Resolved.From` records each field's
  tier.
- **`internal/agentopts`** — each agent kind's session options
  (agent-options spec §4): values, flags, and the argv a choice becomes
  (`Launch`). Pure, and imports nothing from this module; `internal/form`
  does not import it (the app makes `form.OptionSpec`s). Declaring another
  kind's options is a change to this package alone.
- **`internal/policy`** — the spawn policy's class table (policy spec
  §3), which `create --class NAME` reads; `config.toml`'s `[policy]`
  re-cuts a class or adds one (§4). `seat.go` keeps a class from spending
  usage credits (§6), and `exceptions.go` holds the three things a class
  does not decide (§7). Pure, importing only `agentopts` and `clauth`.
- **`internal/machine`** — starting a session on another herdr machine
  (machine spec): which saved machine a selector names, where the project
  lives there, which base can be carried, and whether it can host the
  session. `internal/app` and `internal/create` both ask it, so they cannot
  disagree. It decides and does not configure: the selector is
  `defaults.Machine`'s, from `config.toml` alone.
- **`internal/herdrc`** — `context.go` decodes the plugin context;
  `runner.go`'s `CLIRunner` is the only place that shells out to `herdr`.
- **`internal/config`** — `config.toml` (keys optional, unknown keys
  ignored) and loss-tolerant JSON state in `$HERDR_PLUGIN_STATE_DIR`.
  `repo.go` loads the committed `.herdr-draft.toml`, whose five-key
  allow-list is a **trust boundary**: the file arrives with `git clone`, so
  it may only choose among values the user could pick in the form, and
  never name a command, a path outside the repository, or a credential. An
  `init()` panics if the allow-list and deny-list overlap; anything
  rejected is reported, never silently dropped.
- **`internal/clauth`, `internal/linear`, `internal/gitx`,
  `internal/picker`, `internal/pathx`, `internal/theme`** — thin clients
  and helpers, each behind a small interface `internal/app` depends on, so
  tests use fakes. `internal/picker` speaks a documented protocol to
  whatever executable is configured.
- **`internal/seattrust`** — reads, never writes, whether an account has
  accepted Claude Code's folder-trust question for a folder; imports
  nothing else from this module. Its one caller, `internal/create/trust.go`,
  refuses (with `[clauth] account_config_dir` set) an account that would be
  asked, before a pick is spent; it adds nothing to `plan.Input`.
- **`internal/workermark`** — runs `[worker] mark_cmd` for `create
  --worker` (`<mark_cmd...> <pane> --lead <lead pane>`, with a time limit);
  imports nothing else from this module, reached through `Deps.WorkerMark`.
- **`internal/suggest`** — a prompt and the projects in, checked values out
  (suggest spec §4 to §8), called from the popup's `⌃G`. `CheckProject` and
  `CheckValues`, both pure, are the only way an answer may reach a row. The
  model is assumed hostile: `Answer` and `Values` have no field for an
  account, a machine, an agent, a branch or a base, and `trust_test.go`
  pins that; adding one is a trust-boundary change. `New` refuses rather
  than let another login pay when `account_dir` is set.
- **`internal/skill`** — the embedded `spawn_skill.md` that `herdr-draft
  skill` prints, its `references/`, the stamping renderer and `--check`. A
  rule's operative line goes in `spawn_skill.md`, which a test keeps under
  15 KB, and its reasons in a reference (#405).
  `model_guidance.md` is shared with `internal/suggest`;
  `class_guidance.md` is the class table's passage, which only the spawning
  agent may have (policy spec §3, §8). `map_projects_skill.md` is the second
  skill (`skill map-projects`, suggest spec §12); `--check` tells the two
  apart by install directory, then `name:`, then stamp. It imports nothing
  else from this module; the tests holding its prose to the code live in
  `internal/create`.

### Load-bearing conventions

Each bullet's evidence and history is behind its "Why" link, in
[Load-bearing conventions in full](docs/conventions.md#load-bearing-conventions-in-full).

- **herdr CLI has two success shapes, not one.** Most subcommands print a
  JSON envelope (`runJSON`); a few (`pane run`) report success by exit code
  alone, with nothing on stdout (`runOK`). Check which shape a new
  subcommand uses before wiring it up. A third since herdr 0.9.1: `machine
  list --json` prints a bare array, which `CLIRunner.MachineList` decodes
  itself. A machine-scoped runner's transport failures carry no envelope
  and no code, and are never marked "nothing created".
  [Why](docs/conventions.md#two-success-shapes).
- **`herdr pane run` types, it does not exec — so `PaneRun` quotes.** It
  joins its argv with spaces and types the line into the pane's shell, so
  `CLIRunner.PaneRun` shell-quotes every element and callers (`plan.Build`'s
  `RunArgv`) pass a plain argv (#72). Never quote for `AgentStart`: herdr
  quotes that argv itself, and quoting here would quote it twice.
  [Why](docs/conventions.md#pane-run-types).
- **Screen detection is evidence-based, not trusted blindly.** herdr can
  report a pane ready while it shows a blocking dialog, so `plan.Execute`
  always reads the pane and checks `internal/plan/dialog.go`'s signatures
  *before* sending a queued prompt — never send on "detected" alone. herdr
  knows the trust prompt, not the class of dialog, so keep the guard.
  [Why](docs/conventions.md#screen-detection).
- **A green launch step is not proof the pane is safe to type into.**
  herdr's refusals (`agent_not_ready`, `agent_blocked`) are a race: `agent
  start` has returned ok with the trust prompt up (#116). Anything new that
  trusts a successful launch step is trusting a coin flip.
  [Why](docs/conventions.md#green-launch-step).
- **The prompt guard's rule is positive, and it brackets the send.** Before
  the send a read must show *something* (`promptIfReady` refuses an empty
  read; `awaitDialogCleared` never counts a blank poll as cleared). After
  it, `confirmPromptLanded` reads again, **reports and never resends**
  (`errPromptSwallowed` stays outside `isUnsafeScreenError`); its verdicts
  are **unconfirmed**, never `unsent`, so `CleanCheck` refuses the clean
  (#154).
  [Why](docs/conventions.md#prompt-guard).
- **Only the popup waits for a person; `create` never does — and that
  difference may not live in `plan.Input`.** `equivalence_test.go` compares
  the two paths' `plan.Input`s field for field, so a runtime difference goes
  in `plan.ExecOpts`, beside the ops (`TrustWait`, `NoFocus`,
  `AgentSettingsFile`), where zero means the old behaviour.
  [Why](docs/conventions.md#popup-waits-create-never).
- **A prompt has four fates, and "it failed" is only one of them.** `herdr
  agent prompt` succeeds, times out (`ErrPromptWaitTimeout`), stalls
  (`ErrPromptStalled`) or fails, each a typed sentinel. A **timeout** leaves
  delivery unknown: never call it "unsent" or resend it (#108); `AgentPrompt`
  waits `--until working --until blocked` (`promptLandedStatuses`). A
  **stall** is sent again exactly once, behind the same guard, on both paths
  — never gate that retry on `trust_wait_ms` (#132). `retryStalledPrompt`
  reads the box first: Enter on a prompt it finds there (unless herdr says
  blocked), a retype only into an empty box on screen with the agent not
  working, and nothing into a scrolled box (`↑ N more`) it cannot match
  (#371, #373, #380). The posture is **sticky**: once herdr may have typed
  the text (`promptIfReady`'s `typed`, `promptTextMayBeTyped`, which counts
  `agent_prompt_failed` (#228) whatever its message), nothing takes it back
  to "unsent", and `CleanCheck` refuses the clean.
  [Why](docs/conventions.md#four-fates-of-a-prompt).
- **A herdr error is classified by its code, never by its text (#144).** A
  message can embed the user's argv. A code a caller branches on is a
  sentinel in `herdrc`'s `codeSentinels`, matched with `errors.Is`, never a
  `strings.Contains`; test fakes return a type whose `Is` names the sentinel
  (`herdrErr`, `codedErr`), never text that contains the code.
  [Why](docs/conventions.md#errors-by-code).
- **Citations into herdr's source name a pinned ref, never a local
  path.** The pin is the release `min_herdr_version` names, tagged
  `v<version>`, written down only in `CONTRIBUTING.md`'s "Spec citations":
  read and bump it there, never restate it. Spell it `herdr:src/cli.rs at
  <pin>`, or a full `blob/<pin>/...#L123` URL. A citation of any other ref
  (`b1ff4582…` is the commonest) is **legacy**: migrate it, re-reading the
  lines at the pin, when you touch the code around it. Machine forwarding
  alone cites `v0.9.1` (machine spec §11).
  [Why](docs/conventions.md#herdr-source-citations).
- **`plan.Build` stays pure.** It performs no I/O and never touches a
  `herdrc.Runner`; anything Build needs to decide (is this a git repo, what
  is the invoking pane id) must already be resolved by the caller
  (`internal/app`) and passed in via `plan.Input`.
- **`[worktree] trust_repository` is `config.toml`-only, and that is a
  trust boundary rather than an omission.** Its chain in `internal/defaults`
  stops at `TierUserConfig`: a cloned `.herdr-draft.toml` must never assert
  its own trustworthiness (it is on `repo.go`'s deny-list), and the memory
  tiers hold only what the form offers. `create` has no flag for it: a
  `create` flag that changes what the plan builds needs a form control (a
  row, or a control in a row's panel), or `equivalence_test.go` breaks;
  `--worker` and `--settings` change only how it runs.
  [Why](docs/conventions.md#trust_repository-is-configtoml-only).
- **The version is one fact in four files.** `herdr-plugin.toml`'s
  `version`, `herdrc.Version`, `CHANGELOG.md`'s newest release heading and
  the git tag `vX.Y.Z` move together. Tests gate the first three;
  no test may assert the tag (a correct checkout can be tagless), so it is
  the one to remember. The release date goes on **with** the tag, in its
  own commit, never earlier (`CONTRIBUTING.md`'s "Releases").
  [Why](docs/conventions.md#version-in-four-files).
- **`Row(w)` takes no height parameter, by design.** A section's row must
  never consult the window height: that is what keeps "row i is always at
  row i" as focus travels and the panel grows, and `field_rows_test.go`
  renders every section at two heights and compares the bytes.
- **Quitting the popup kills the work it started, and cancelling is only
  half of that.** Anything new that shells out from a `tea.Cmd` runs on
  `app.Lifetime`'s context (`lt.Begin()`, not `context.Background()`),
  which `runProgram` cancels after the program returns; `Lifetime.Shutdown`
  then waits, bounded, for the kill to land (#211). `Begin` and `Shutdown`
  stay mutex-guarded. The creation and teardown pipeline (`runSubmitCmd`,
  `plan.CleanCheck`, `plan.Clean`) stays uncancelled, since abandoning it
  halfway is worse — as `create` gives `plan.Execute`
  `context.WithoutCancel` (#252).
  [Why](docs/conventions.md#quitting-kills-started-work).
- **`create` answers a signal; the popup does not have to.** For
  `create`, `main.watchSignals` cancels, waits `shutdownGrace`, then
  **re-raises the same signal**, and `exitAfterSignal` waits for that
  handshake, so a killed create never reports its own exit code (#252).
  Keep a create inside `plan.Execute` killable, and keep the `notIgnored`
  filter (`signal.Notify` overrides an inherited `SIG_IGN`).
  [Why](docs/conventions.md#create-answers-a-signal).
- **A check that holds a submit is bounded, and unknown is not invalid
  (#202).** Anything that holds a submit runs through `checkBudget` and
  `awaitCheck`, which bound the answer, not the call; the goroutine left on
  the call holds the `Lifetime` region and must **not** hold the `cancel`.
  The two account holds (draw-first spec §7.1) take the deadline and a
  timer, armed **once per ⌃S**. A spent budget is per hold: the clauth hold
  proceeds under `accountFromConfig`, the rest refuse. A timeout reads as
  **unknown** (`dirUnknown`, `titleDupUnknown`, `baseUnknown`), never as a
  negative verdict, and a verdict about a value belongs to that value.
  [Why](docs/conventions.md#bounded-submit-checks).
- **App-layer state is diffed, not event-driven.** `Model.reactToChanges`
  (`app.go`) compares each getter against a snapshot after every message
  and schedules debounced work (`async.go`); new reactive behaviour belongs
  there. Touched-versus-preselected flags need their **own** snapshot
  fields, recording what the app **asked for**, not what the field shows
  (#248: `Base()` versus `RequestedBase()`).
  [Why](docs/conventions.md#app-layer-state-is-diffed).
- **A golden-frame suite proves only the states someone thought to
  fixture.** `go test ./...` passing is not evidence the screen is right.
  Build it and run it (`docs/manual-smoke.md`'s Route B, or `just live`),
  and when a change moves a state no frame pins, add the frame.
  [Why](docs/conventions.md#golden-frames-prove-fixtured-states).
- **Frames record bytes, not perceptibility**: a green frame says nothing
  about whether a colour can be seen. Anything that marks a region needs a
  **measured** floor, over all eighteen builtins, against the ground it is
  actually drawn on (a focused input on `ActiveRowBG`, a picker row on
  `SurfaceFill(PanelBG)`, #149), in `internal/theme/contrast_test.go`. A
  colour that is a word's only rendering needs `SemanticTextContrastFloor`
  (3:1) on all three grounds, clamped toward black or white, never `Text`
  (#273, #277); the dim tier is raised to `DimTextContrastFloor` and never
  past `Text` (#299, #309).
  [Why](docs/conventions.md#frames-record-bytes-not-perceptibility).
- **A change that moves a shared value can hand another test a SECOND
  reason to pass, and none of the signals you normally trust will say so.**
  After moving a value other tests measure against, re-derive their
  **premises** rather than re-running them, and where a test says "X is the
  reason", give it a guard asserting X is the **only** reason. The moved
  value needs a discriminating fixture of its own
  (`TestFloorContrast_MeasuresAgainstThePaintedCursorFill`).
  [Why](docs/conventions.md#a-second-reason-to-pass).
- **A test-only symbol is kept by a `//lint:ignore`, not by hope.** `just
  unused` runs with `-tests=false`, so a symbol only a test calls reads as
  dead. The only accepted suppression is `//lint:ignore U1000 <reason>` as
  the last line of the symbol's doc comment (`rowlayout.go`'s
  `frame.lines`, `rowvalues.go`'s `rowEllipsis`), for a symbol that is a
  statement rather than a leftover. staticcheck does not report a directive
  that stopped matching, so remove one whose reason has gone.
  [Why](docs/conventions.md#test-only-symbols).
- **`go test ./... -update` FAILS.** The `-update` flag is registered
  per-binary, in `internal/form/form_test.go` and `internal/app/frames_test.go`
  only, so a bare `./...` run errors on every other package. Regenerate per
  package: `go test ./internal/form/ -update` then
  `go test ./internal/app/ -update`.
