# herdr-draft v2 — new-session dialog redesign

- **Date:** 2026-09-02
- **Status:** implemented
- **Errata:** seven corrections found during implementation are marked
  **ERRATUM** in place, below. Each replaces the sentence it follows; the
  original wording is left standing so a comment citing it still resolves.
- **Supersedes:** §6 (the form) and §7 (skin & mouse) of
  `docs/specs/2026-08-31-herdr-draft-design.md`. Every other section of the
  v1 spec stays authoritative and its `spec §N` citations keep resolving.
  Comments citing v1 §6 or §7 are updated as their code migrates; new
  comments cite this document as `v2 spec §N`.
- **Superseded in part by**
  `docs/specs/2026-09-02-herdr-draft-v3-design.md`, which replaces **§4**
  (the screen), **§7** (skin, palette, mouse), **§9** (degradation) and
  **§6's `account` row**, and corrects two errors noted below. Every other
  section here stays authoritative and its `v2 spec §N` citations keep
  resolving. That document's §13 itemises every superseded sentence.

## 1. Summary

v1 reproduced Atrium's creation form. It works, and it reads as a port. This
redesign keeps every non-view layer untouched and rebuilds the form around a
**stack of one-line rows with a single detail panel**, adds a title-first
fast path, and adopts herdr's own dialog grammar. It also adds four
capabilities: per-project defaults memory, a repo-level shared config,
redesigned submit/failure screens, and a headless `create` command.

Target: the common session is *open, type a title, Enter*, with every other
decision visible and already correct.

This spec is the normative document. Two companion plans carry the
step-by-step implementation detail — the view rewrite's six-step bridged
sequencing, in which only one commit changes a rendered pixel, and the
resolver extraction that must precede every new defaults tier. They live in
`docs/superpowers/plans/`, which this project gitignores on purpose: plans
are process records, not published content. **They exist only in the author's
working tree**, so anything a contributor needs in order to do the work
belongs here or in the GitHub issue, not there.

The load-bearing conclusions from both plans are already folded into the
sections below.

## 2. What v1 got wrong

Two defects, named by the author, and both structural rather than cosmetic.

**Every session costs the same.** Eleven focus stops presented as a flat,
equally-weighted list. The fast path exists — Enter from a non-empty Title
submits — but focus opens on Issue or Project, the correct defaults are not
visibly *decided*, and nothing signals that nine fields are safe to skip. So
the user walks them every time.

**The layout and visual language are weak.** Chip rows render unlabeled
(` Off · On`, ` claude · codex · pi · more…`). `allocateHeights` spends one
global row budget across all eleven sections, so moving focus reflows the
whole form — a trade v1 documented and accepted — and at 120×40 fourteen of
forty rows are blank reserved picker rows, because "blank when unfocused" is
a per-field choice rather than a framework rule. The entire visual grammar is
a `▎` bar in a two-cell gutter: no header, no grouping, no hierarchy. The
degradation ladder's heading stage has been dead since it was written, and
two hint setters (`DirField.Hint`, `IssueField.Hint`) have no callers at all,
so their reserved rows are permanently blank.

## 3. Design language

Five rules. The rest of this document follows from them.

1. **Rows state consequences, not settings.** A row says what will exist, not
   which knob is set. The form reads as a description of the session about to
   be created.
2. **One line per field, always** — focused or not, enabled or inert. Row
   positions are fixed; the eye learns the map once.
3. **The panel is the only chooser.** Candidate lists, the prompt editor and
   per-field notes live in one region. Nothing else grows or shrinks.
4. **The footer teaches the focused field**, then states the constants.
   Per-field hint rows disappear.
5. **Copy is plain, lowercase and active.** `none`, not
   `None (manual entry)`. Failures say what happened and what to do.

The deliberate risk is rule 1: collapsing setting-and-value into one
consequence line. If it fails, it fails by being too terse, and the panel is
the escape valve.

> **Amended, suggest spec §9.2, §9.5 and §9.7 (#418, 2026-12-09).** Rule 4
> has an exception: while a suggestion is asked for, just after one lands,
> and when one fails, the left of the footer says so in place of the focused
> field's hints. The buttons stay.

## 4. The screen

> **SUPERSEDED by v3 spec §4.** The mockups below are v2's. The row grammar
> they show is unchanged, but the frame around it is: the content fills the
> pane instead of sitting in a centred 88-column box, the rules are visible,
> the focused row carries an accent edge as well as a fill, and a third rule
> closes the panel above the footer.

Resting, fully configured, at the 80×24 floor:

```
 new session                                    herdr-draft · main
 ──────────────────────────────────────────────────────────────────
   issue      none
 ▎ title      fix login redirect loop▏
   prompt     —
   project    ~/Projects/herdr-draft
   worktree   on · zvi/fix-login-redirect-loop ← main
   placement  worktree opens as its own space
   agent      claude
   account    active · max · 12%
 ──────────────────────────────────────────────────────────────────
   branch will be zvi/fix-login-redirect-loop
 ⌃S create now · ⇥ for the prompt         ↵ create · esc cancel
```

`▎` marks the focused row in these mockups only because plain text cannot
show a background fill. On screen the whole row is painted in `ActiveRowBG`
and there is no gutter column.

The header carries the form name and live context for the **selected**
project: repository name and its current branch, not the invoking workspace.

With focus on the project row, nothing above the rule moves:

```
   issue      none
   title      fix login redirect loop
   prompt     —
 ▎ project    ~/Projects/her▏
   worktree   on · zvi/fix-login-redirect-loop ← main
   placement  worktree opens as its own space
   agent      claude
   account    active · max · 12%
 ──────────────────────────────────────────────────────────────────
   ~/Projects/herdr
 ▸ ~/Projects/herdr-draft
   ~/Projects/herdr-draft-2
 ⇥ complete · ↑↓ choose                   ↵ create · esc cancel
```

With focus on the worktree row, the panel becomes a three-part editor whose
own label column aligns with the stack above it:

```
 ▎ worktree   on · zvi/fix-login-redirect-loop ← main
   ...
 ──────────────────────────────────────────────────────────────────
     worktree   off · [on]
   ▸ branch     zvi/fix-login-redirect-loop
     base
                  HEAD (main)
                  main
                  release/1.4
 ↑↓ part · ←→ toggle                      ↵ create · esc cancel
```

> **ERRATUM, the placement row's inert copy.** These mockups originally read
> `placement  —  a worktree opens its own space`, against §6's table's
> `worktree opens as its own space`. Two wordings for one state, and the
> `—` is a second unset marker beside a sentence that already explains
> itself. The code follows the table; the mockups above have been corrected
> to match it.
>
> **ERRATUM, the worktree panel's base list.** The mockup originally carried
> `HEAD (main)` on the `base` part line *and* omitted it from the list
> below. That list shape is not reachable: dropping the `HEAD` row from the
> picker would remove the only way back to it. What ships is the shape above
> — while the base list is on screen it is what says which base is selected,
> so the part line yields to it rather than repeating its selection. The
> line fills in again when the list is not being shown.

## 5. The `Section` interface and layout arithmetic

v1's `Section` asks each field how tall it wants to be and hands it a height
to fill exactly. v2 asks for a row and a panel:

```go
type Section interface {
    ID() string
    Label() string            // lowercase; leading spaces indent a child row
    Enabled() bool
    Focus() tea.Cmd
    Blur()
    Update(tea.Msg) tea.Cmd

    // Row renders the value half of this section's single row into at
    // most w cells. Exactly one line, always, focused or not.
    Row(w int) string

    // Panel renders this section's chooser or editor into exactly h
    // lines at width w, including any verdict or note line of its own.
    // Called only while the section is focused.
    Panel(w, h int) string

    // PanelRows is how many panel lines this section would like. Zero
    // means it has no panel; the region collapses for that field.
    PanelRows() int
}
```

`titleValuer`, `completer` and `newliner` survive unchanged. One optional
interface is added:

```go
// footerHinter supplies the focused section's own key rungs, widest
// first. The form appends the constant tail and picks a rung that fits.
footerHinter interface{ FooterRungs() []string }
```

Indentation needs no interface: the worktree children return `"  branch"` and
`"  base"` as labels and the label column pads them.

With `n` sections, fixed cost is the header, two rules and the footer:

```
available = h - 4 - n
panel     = min(focused.PanelRows(), available)
```

> **ERRATUM, the fixed-cost formula.** Neither line describes what
> `layoutFrame` does. Both were written before §9's degradation order was
> settled, and they contradict it two sections later.
>
> The fixed cost is not always 4. The header and the two rules are
> *droppable*, in a definite order, so on a short window it is 3, 2 or 1 —
> the footer alone is never dropped. Nor are the `n` rows fixed: once the
> whole stack and the panel floor no longer both fit above the footer, the
> stack scrolls instead, down to the focused row alone.
>
> The panel is not `min(PanelRows(), available)`. Taking the minimum would
> let a field with little to show shrink the region, which moves the rule
> above it and the footer below it as focus travels — precisely the thing
> the fixed-row design exists to prevent. Slack lands in the panel and
> nowhere else, whatever the focused field asked for.
>
> The real rule is §9's ladder, read as a survival order rather than a drop
> order: the footer first, then the `n` rows, then the panel's first three
> rows, then rule 1, then the header, then rule 2, and every line still
> unspent after that grows the panel. `PanelRows()` is consulted only
> *inside* the region the ladder already fixed — `compose` renders
> `Panel(w, min(PanelRows(), region))` and blank-fills the remainder itself.
> See §9 for the ladder; `rowlayout.go`'s `layoutFrame` carries the worked
> heights and the monotonicity argument.

**Create stays a focus stop but moves onto the footer line.** It remains the
last Section in the ring and keeps its `button:create` zone; only its
rendering changes, from a centered full-width row to an intrinsic-width
button right-aligned on the footer. This is deliberately less disruptive than
removing it from the ring: `clipKeeping`'s "never drop the last line" needs
no change and now protects the key ladder and the button with one rule, the
ring keeps its guaranteed-enabled stop, and `mouse_test.go` passes as
written. `compose` keeps its existing `body, last := sections[:lastIdx],
sections[lastIdx]` split — `last` simply contributes to the footer rather
than to the stack, so the row indexing is over `sections[:len-1]` exactly as
today's body loop already is.

The footer's key rungs are fitted into `inner - width(button) - 2`. The
button is never traded away for hint text.

Deleted from `sizes.go`: `allocateHeights`, `pickerRowsAt`, `promptRowsAt`,
`formChromeRows`, `footerRows`. Kept: `paintLine`, `dropLinesToFit`,
`clipKeeping`, `fitToHeight`, `innerWidth`. `fitToHeight`'s heading stage
becomes live for the first time.

> **ERRATUM, what was kept from `sizes.go`.** Of the five, only `paintLine`
> survives. The heading stage never became live either: `fitToHeight` was
> deleted having rendered nothing in v2.
>
> `innerWidth` went first. It was kept only so that unifying it with
> `contentBox` would not move the two submit golden frames — and §12, seven
> sections later, requires the submit screen to share the form's own label
> column, which moves those frames on purpose. The spec's own later decision
> overtook the reason for keeping it, so when the v1 compose path went it
> lost its last caller and went with it.
>
> `fitToHeight`, `dropLinesToFit` and `clipKeeping` — Atrium's post-hoc
> drop-lines cascade — went next, for the reason the erratum above gives:
> `layoutFrame`'s components sum to exactly the height they were asked for
> *by construction*, so no render is ever over budget and there is nothing
> left to degrade after the fact. That retires this section's argument that
> `clipKeeping`'s "never drop the last line" needs no change in order to
> protect the key ladder and the button — the conclusion holds, but the
> arithmetic is what holds it, not the clip.
>
> The cascade outlived its last caller by most of the v2 program — from the
> commit that gave the submit pipeline the form's own chrome to the end —
> which is worth recording rather than quietly tidying: it was still
> documenting v1's `▎` gutter bar (`decorateFocus`, unreachable alongside
> it) long after §7 had replaced that affordance with a full-width
> `ActiveRowBG` fill. Dead code that draws the old design is not neutral;
> it tells the next reader the screen still looks that way.

## 6. Fields — rows, panels, states

Row order, top to bottom: `issue`, `title`, `prompt`, `project`, `worktree`,
`placement`, `agent`, `account` — eight rows. Issue sits directly above title
so one `⇧⇥` reaches it. This order is declared in exactly one place,
`internal/app`'s section slice.

| Row | Value when set | Unset | Inert |
|---|---|---|---|
| `issue` | `ENG-101 · fix login redirect loop` | `none` | `unavailable  <reason>` |
| `title` | the text, cursor inline | dim `untitled` | — |
| `prompt` | first line truncated, plus dim ` +N more` | `—` | — |
| `project` | path, `~`-shortened, head-truncated | — | `invalid` / `not a repository` |
| `worktree` | `on · <branch> ← <base>`, or `on · from <base>` with no branch yet | `off` | `not a git repository` |
| `placement` | `new space` / `tab here` / `split here` | — | `worktree opens as its own space` |
| `agent` | `claude` | — | — |
| `account` | `personal · max · ok`, or `active · max · 12%` | — | `account pinning only applies to claude` |

> **SUPERSEDED by placement spec §6.1.** The `placement` row's Inert cell
> above no longer applies: the row is never inert, worktree on or off, and
> the sentence it once held only survives as the worktree-on hint for the
> `new space` chip specifically, not as a fixed outcome the whole row is
> stuck showing. See that document's §6.1 and §12.
>
> **Reversed again, placement spec §14 (2026-09-17).** With a worktree the
> row is inert once more, and now reads `the worktree's own space` rather
> than the sentence above. See that document's §14.

> **SUPERSEDED by v3 spec §10.** The `account` row above is wrong in three
> ways. It shows `ok` — an auth status — *instead of* utilization whenever a
> profile is pinned, which is backwards: `ok` is the state that needs no
> words. It shows one window when clauth reports three. And "pinned" is
> decided by `Pin()`, which returns the picker's cursor position, so moving
> the cursor once silently pins an account for real (v3 §10.3).

> **ERRATUM, the worktree row with no branch yet.** The table originally had
> no cell for the state the form *opens* in: worktree on, in a repository,
> with no title typed and therefore nothing to derive a branch from. Only
> `on · <branch> ← <base>` was specified, so the row rendered the branch
> editor's own placeholder into it and named a branch called "branch name".
> Fifteen green commits shipped past it, because every golden frame typed a
> title first. The row now changes *shape* rather than filling in a name:
> `on · from <base>`. The `←` is a relation between a branch and the ref it
> forks from, and with nothing on its left there is no relation to draw.
>
> The general rule the gap illustrates: a row table needs a cell for every
> state a value can be in, and "unset" is a state a *derived* value reaches
> too, not only a typed one.

> **Extended, reap spec (2026-09-17).** The `prompt` row also reads a dim
> ` · reap when done` when the prompt will end with pane-reaper's
> instruction, and its panel opens with a `keep · reap` line over the
> textarea. See `docs/specs/2026-09-17-pane-reaper-ready-design.md` §5.

Panels: `issue`, `project`, `agent`, `account` show their candidate list;
`prompt` shows the textarea; `title` shows its verdict line; `placement`
shows its chips with a per-choice explanation; `worktree` shows a three-part
editor; `create` shows a one-line confirmation.

**The worktree is one row with a three-part panel.** An earlier draft made it
three rows to avoid a second focus level, where `↑↓` would have to mean both
"move between the toggle, branch and base" and "move the base list". That
concern is answered by precedent: `AgentField` already resolves exactly this
ambiguity, by letting `↑` at the top of its list move the outer cursor back
(`field_agent.go:161-170`). The worktree panel uses the same pattern with a
`worktreePart` sub-cursor over `{chips, branch, base}`. One row also matches
the layout the author chose, and keeps the stack at eight rows.

Every public setter and getter on `WorktreeField` keeps its signature, so
`internal/app`'s reads and writes are untouched apart from the section list.

Markers: v1's bare `!` prefix becomes a colored state word. A rate-limited
profile reads `gamma · team · 100%` with the percentage in the warning color;
an auth failure reads `beta · max · sign in again` in the danger color. Only
the account *row* needs this, and a row is not a picker item, so
`widgets.Picker` needs no per-item style hook and is reused unchanged.

Verdicts render in the panel, never appended to the row, so a recomputing
verdict cannot shift text under the cursor. This retires
`titleVerdictMaxCells = 21` (`field_title.go:26`): the verdict now owns a
full-width line, so the clamp that kept it from colliding with typed text is
obsolete. Today `branch: zvi/fix-login-redirect-loop` is silently cut at 21
cells.

`DirField.Hint` and `IssueField.Hint` are deleted rather than wired.

### 6.1 Empty and loading states

- **Loading.** The row reads `loading…` in dim; the panel says what is being
  read (`reading branches…`, `fetching assigned issues…`). Nothing blocks.

  > **Amended, draw-first spec §6 (#293, 2026-09-21).** That design is the
  > first to specify it, for `issue` (`waiting for api_key_cmd…`, `fetching
  > assigned issues…`) and `account` (`reading clauth profiles…`). The row
  > reads `loading…` only when there is nothing to pick. With a cached list
  > the row keeps its value, and the phase is on the panel.
- **Unavailable with a reason.** `unavailable  no API key`, with the panel
  naming the config key that fixes it.
- **Absent by design.** Linear unconfigured, or fewer than two clauth
  profiles, remain static startup checks that omit the row entirely. With
  neither configured the form is eight rows; that is the shape most adopters
  will see and it must look deliberate.

  > **ERRATUM.** Six, not eight. Eight is the *full* count, with both
  > configured. Dropping `issue` and `account` leaves `title`, `prompt`,
  > `project`, `worktree`, `placement`, `agent` — six rows in the stack,
  > plus Create on the footer. `assembled-minimal-80x24` is the frame that
  > pins it.

  > **Amended, draw-first spec §3.2 and §4.2 (#293, 2026-09-21).** Linear
  > unconfigured stays a static check. Fewer than two clauth profiles is one
  > only when clauth's status file is fresh. Otherwise the row is drawn
  > `loading…`, and an answer of fewer than two profiles leaves it in place
  > with a reason.
- **Nothing to choose.** An empty panel list speaks in the field's own terms
  (`no branches yet`, `no assigned issues`), never a bare `no matches`.

## 7. Skin, palette, mouse

> **SUPERSEDED by v3 spec §5, §6 and §8.** Three specific failures, all
> diagnosed after v2 shipped: the palette table below maps `Border` from
> `surface_dim`, a *fill* colour, and using it as a *stroke* made both rules
> invisible in eleven of eighteen themes; the focus-indication paragraph's
> full-width fill has the same 1.07:1 problem and the `▎` gutter bar it
> removed comes back beside it; and the width cap is deleted outright. The
> mouse zones and the "adopt herdr's grammar" framing are unchanged and
> still authoritative.

herdr's `render_new_linked_worktree_overlay` (`herdr:src/ui/dialogs.rs:259`)
is the house grammar: lowercase terse labels in a dim color, values brighter,
no `Label:` colons, a lowercase modal header, status in dim, errors in red,
and action buttons carrying a key glyph plus a verb — the primary filled with
the accent color, the secondary on a surface background.

Adopt all of it. The one deviation: herdr puts each label on its own line
above its value, which would cost twenty rows for ten fields. Keep the
dim-label / bright-value pairing, set as an aligned two-column row.

**Four palette fields are added.** `theme.Palette` has seven; herdr's has
nineteen (`herdr:src/app/state.rs:69`).

| New field | herdr source | Used for |
|---|---|---|
| `Surface` | `surface0` | secondary button fill, selected panel row |
| `ActiveRowBG` | `active_row_bg` | the focused row's background |
| `Warning` | `peach` | rate-limited and degraded markers |
| `Branch` | `mauve` | branch names, which herdr colors distinctly |

Each needs an entry in every builtin palette and an override key.

Focus indication is the full-width `ActiveRowBG` fill, not a gutter bar.
`paintLine` already reasserts a background after every embedded ANSI reset,
which is exactly the hazard a full-width row highlight hits.

Zones: `row:<id>` per row (click focuses), `panel:<id>:<n>` per panel list
line (click selects), plus `button:create` and `button:cancel`. The wheel
scrolls the panel unconditionally — there is now exactly one scrollable
region, so routing by focus is no longer meaningful.

All four widgets are reused unchanged. `widgets.Picker` needs no per-item
style hook: the one styled case is an account row, and rows are rendered by
the field, not by the picker. The only widget-adjacent change is populating
`Chip.FocusHint` on the placement chips, which `ChipRow.MarkedView` already
renders on a second line (`chiprow.go:225-229`) — plain data, no new code.

Width is capped and the content centered horizontally, so a 200-column
terminal does not stretch rows into ribbons. Row values truncate with a
visible marker via `ansi.Truncate` / `ansi.TruncateLeft` — already an
indirect dependency — keeping the informative end: the tail for paths, the
head for titles and branches. This is a deliberate, disclosed departure from
v1's silent-clip-no-ellipsis rule, which was about not adding a reflow
dependency; for a one-line value row a marked truncation beats a silent one.

## 8. Key grammar

Mostly unchanged, so muscle memory survives.

- **Focus opens on `title`**, not on the first enabled section.
- `↵` from a non-empty title submits. Unchanged, but now the opening state.
- `↵` from the prompt submits rather than advancing. Nothing used it for a
  newline; `⌃J`, `⇧↵` and `⌥↵` keep that job.
- `⇥` / `⇧⇥` move between rows; `↑↓` drive the panel.
- `⌃S` submits from anywhere, `esc` / `⌃C` cancel, `⌃R ⌃R` clears.
- Paste stays routed away from the key grammar.

`ZoneCreate` is removed with the Create section.

> **ERRATUM.** It is not. This line predates §5's own decision — and issue
> #3's authoritative Revision — to keep Create as a Section rendered on the
> footer line rather than remove it from the ring. The section stayed, so
> `ZoneCreate` stayed with it: it is still the ring's last stop, still the
> zone `↵` submits from, and still carries `button:create`.

> **Extended, reap spec (2026-09-17).** `⌃X` in the prompt toggles
> `keep · reap` (that document's §5.2).

> **Amended, suggest spec §9.1 and §9.2 (#418, 2026-12-09).** With a
> `[suggest]` table, focus opens on `prompt`, so `↵` from a named title is
> the opening state only without one. `⌃G` joins the grammar, in every zone:
> it asks for a suggestion, undoes one, or stops one being asked for.

## 9. Degradation

> **SUPERSEDED by v3 spec §7.** The five steps below survive as the first six
> rungs of a nine-rung ladder, in the same order; v3 appends a third rule, a
> cap on the region (`panelCapRows`, so leftover height stops becoming a
> void), and a top/bottom margin. Everything at h ≤ 15 is byte-identical to
> what this section describes.

Fixed cost is header, rule, rows, rule, panel, footer. As height shrinks:

1. Panel shrinks to three rows, the useful floor for a picker.
2. Drop the second rule.
3. Drop the header.
4. Drop the first rule.
5. Scroll the row stack, keeping the focused row visible.

The footer and its buttons are never dropped. Panel content never falls below
three rows while a picker is focused.

## 10. Defaults resolution

One resolver in a new pure package `internal/defaults`, called by both the
form and the headless command, so the two cannot disagree. It performs no
I/O: every tier is passed in already loaded.

**Precedence, highest first:**

1. `projects.json` — your last choice in *this* project
2. `.herdr-draft.toml` — the repository's committed default
3. `last-used.json` — your last choice anywhere
4. `config.toml` — your own configuration
5. the built-in default

A Linear issue selection overrides title, branch and prompt on top of all of
it, under the existing touched-versus-preselected rule.

Tiers 1 and 2 sit that way round because your last choice *in this
repository* is both deliberate and recent, while the repo default is what a
*new* checkout should start from. Tier 2 beats tier 3 because a team's
committed default should outrank whatever you last happened to do in some
other repository. `⌃R ⌃R` clears back to the repository default.

The resolver reports which tier supplied each value, which is what lets the
panel attribute a value (`from .herdr-draft.toml`) and `create --json` print
its provenance.

**Per-project memory re-applies when the project row changes**, unless the
user has already touched that field — the same touched-versus-preselected
rule the Linear seeding uses.

> **Amended, suggest spec §10 (#418, 2026-12-09).** A suggestion overrides
> the resolved defaults, as an issue selection does, under the same
> touched-versus-preselected rule. It is not a tier: it lasts for one popup,
> and undo puts the resolved values back. A worktree value that is still the
> suggestion's is remembered in neither `projects.json` nor `last-used.json`.

Extracting this resolver is the first piece of work, before any new tier
exists, and its acceptance criterion is that the four `assembled-*` golden
frames stay byte-identical. That identity is the proof the extraction changed
no behavior.

**Per-project memory** lives in a new `projects.json` in the state directory,
alongside the existing files:

```json
{"version": 1, "entries": {
  "/home/zvi/Projects/herdr-draft": {
    "kind": "claude", "worktree": true, "placement": "new-space",
    "base": "main", "seen": "2026-09-02T10:14:00Z"}}}
```

Keyed by the git repository root when the project is a repo, so a linked
worktree and its origin share one memory, and by the canonical absolute path
otherwise. Capped at 50 entries, evicting least-recently-seen. Written only
after a successful submit. `last-used.json` is unchanged and becomes tier 3,
so there is no migration and no data loss on upgrade.

Two new helpers, and the detail in each matters:

- `gitx.RepoRoot(ctx, dir)` must derive the root from `--git-common-dir`'s
  parent, **not** `--show-toplevel`. A linked worktree's `--show-toplevel`
  names its own checkout, which would give every worktree of one repository a
  separate memory entry. Fall back to `--show-toplevel` on git older than
  2.31. Return `""` and no error when `dir` is not a repository.
- `pathx.CanonicalKey(path)` normalizes the non-repo key: tilde-expanded,
  absolute, symlinks resolved, cleaned, no trailing separator. An
  unresolvable path is returned expanded and cleaned rather than dropped.

Two traps in the app-layer wiring, neither of which any existing test would
catch:

- `worktreeDefaultApplied` must be **replaced** by the touched flag, not left
  beside it. Two mechanisms deciding whether a default may still apply is how
  a field ends up honoring neither.
- Touched-detection needs its **own** snapshot field, because
  `syncDerivedInertness` resyncs `lastWorktreeOn` on every call. Sharing that
  snapshot silently kills memory re-application after the first project
  change.

## 11. Repo-level shared config

`.herdr-draft.toml` at the repository root, committed, so a team shares
defaults.

**Trust model: a file that arrives with `git clone` may only choose among
values the user could already have picked in the form. It may never name a
command to run, a path outside the repository, or a credential.** Anything
else makes checkout a code-execution vector.

Allowed: `branch_prefix` (validated, see below), `default_worktree`,
`default_placement`, `default_base`, and `linear_branch_name`, a new key
controlling whether a Linear issue's own `branchName` owns the branch.

Forbidden and ignored with a visible note:

- `[agents.extra_args]` — appended to a launched agent's argv, so it is
  execution.
- **`[linear] prompt_template`** — a repo-controlled template becomes the
  agent's first instruction, which is a prompt-injection surface rather than
  a preference. An earlier draft of this spec allowed it; that was wrong.
- `[agents] favorites` and `default` — a repository has no business choosing
  which agent runs on your machine.
- `[linear] api_key` and `api_key_cmd` — a credential, and a command.
- All of `[clauth]`, `[timeouts]` and `[palette]`.

> **Extended, reap spec (2026-09-17).** `[reaper]` is forbidden too: it
> would add an instruction to your agent's prompt (that document's §6.3).

> **Extended, suggest spec §4 (#416, 2026-12-08).** `[suggest]` is forbidden
> too: it decides where your prompts are sent.

**`branch_prefix` must be validated wherever it comes from.** `gitx.BranchSlug`
prepends it raw and the result reaches `herdr worktree create --branch <v>`
as argv. That is a latent argument-injection surface in the *existing*
user-config path, before any repo config exists, so the validation is worth
landing on its own schedule.

Read at form open and again whenever the project row changes, through the
same debounced-and-versioned pattern the dir and base checks use. A malformed
file is ignored and reported in the panel; it never blocks the form.
Provenance appears in the focused row's panel (`from .herdr-draft.toml`), not
in the row.

> **Amended, suggest spec §9.4 (#418, 2026-12-09).** One exception: after a
> suggestion lands, `✦` marks in the gutter each row that reads differently
> from your own form. It appears only after you asked for it, and says which
> rows to read before you create; a focused row says `suggested` in its panel
> instead.

## 12. Submit and failure

Same header, rule, label column and button row as the form, so the pipeline
does not read as a different program.

```
 new session                                    herdr-draft · main
 ──────────────────────────────────────────────────────────────────
   ✓ worktree   zvi/fix-login-redirect-loop from main
   ✓ workspace  fix login redirect loop
   › claude     starting under clauth quantivly-2
     prompt     queued
```

On failure the stack stays, the failed row carries the reason, and the choice
becomes buttons:

```
   ✗ claude     agent_pane_busy after 5s

   the worktree exists and has no commits of its own
                              [ k keep it ]  [ c remove it ]
```

Clean stays disabled with its reason shown when the checkout is dirty or
ahead of base. The unsent-prompt path keeps its own row.

> **Amended, #395 (2026-12-07): both reasons in full.** The failed row still
> cuts a reason that does not fit it, with `…`, and the explanation above
> the buttons then repeats it whole as `<step>: <reason>`, wrapped at
> spaces. That holds on every screen a failed step can end on, the step-one
> dead end included. A reason that fits its row is not repeated. The line
> saying what remove would do or why it is unavailable, and a failed
> remove's error, wrap too. Top to bottom: the step's reason, a failed
> remove, the unsent prompt, the remove line. A popup too short for all of
> it clips from the top, the rule first and then the step's reason, which
> keeps its end behind `<step>: …`. Where that is not enough, a failed
> remove's error loses its end, marked `…`, down to one line, and then the
> remove line does, before the unsent prompt loses its lines. So `remove
> failed`, `remove unavailable` and the path all stay wherever the popup
> has a row for each.

> **Amended, #397 (2026-12-07): `queued` only while it is true.** Once a
> step has failed, every step that had not started reads `not run`, in place
> of `queued` and of any detail of its own. The first mockup above, where the
> pipeline still runs, is unchanged, and so is a step behind one that waits
> on the user or finished with a warning. The reason a clean is refused over
> commits names the base as it was chosen, `HEAD` when none was, with git's
> short id for the commit counted from: `worktree has 1 commit(s) not on
> main (78803a0)`. For a session on another machine the name is the origin
> branch the choice was mapped to (machine spec §6.4), so no choice reads
> `origin/main`, say. The commit counted from is the one the create recorded,
> even if the name has moved since. If it could not record one, it is where
> the name points when the clean is checked, or, for a create from a linked
> worktree, the commit fixed at submit.

Unchanged safety property: Esc and Ctrl+C must not quit mid-pipeline, only in
the step-one dead end. Quitting strands `plan.Execute` on an unbuffered
channel send.

## 13. Headless `create`

`herdr-draft create`, with flags mirroring the form: `--project`, `--title`,
`--prompt` (`-` reads stdin), `--branch`, `--base`, `--worktree` /
`--no-worktree`, `--placement`, `--agent`, `--account`, `--issue`, `--json`,
`--on-failure keep|clean`. Unset flags resolve through §10's resolver, so the
command and the form produce the same session from the same inputs.

> **Amended (2026-12-19; approved by the owner): `--branch` and `--base`
> ask for a worktree.** The sentence above let the worktree toggle resolve
> through §10 whenever neither `--worktree` nor `--no-worktree` was given,
> whatever else the command line said. Where a tier had turned the worktree
> off, a `--branch` or a `--base` was then dropped in silence: exit 0, and a
> session on whatever its checkout had. Every tier that holds the toggle
> could do it (`projects.json`, `.herdr-draft.toml`, `last-used.json`,
> `config.toml`), and every create rewrites `last-used.json`.
>
> Either flag, given with neither worktree flag, now turns the worktree on
> over every tier, and `--json` gives the worktree's provenance as `flag`.
> This is the form's own rule. Its branch input and its base list are
> reached only with the worktree on, so turning it on is the only way a
> person gets either, and "the same session from the same inputs" has a
> `--branch` mean what typing a branch means.
> `TestFormAndCommandAgreeWhenABranchOrBaseAsksForAWorktree` drives both.
> Refusing instead, and naming the tier, was set aside: the same command
> line would be accepted or refused by what the last create anywhere had
> remembered.
>
> Two refusals follow from it (exit 2). Outside a git repository no worktree
> can be made, and the refusal names the flag and the directory. Beside
> `--no-worktree`, `--base` is refused as `--branch` already was, since each
> asks for what that flag declines; it used to be accepted and dropped.

> **Extended, reap spec (2026-09-17).** `--reap` / `--no-reap` (that
> document's §7).

> **Extended, #209 (2026-09-19): `--dry-run`.** It resolves and checks
> exactly what a create would, then reports and stops. No plan runs,
> nothing is remembered, and an `auto` account goes to the picker's own
> `--dry-run`, so no pick is spent. Exit 0 means it would create, and exits
> 2 and 3 are the real run's. With `--json` it prints the create's object
> with `dry_run: true`, and without the ids or a prompt fate. It adds
> nothing to `plan.Input`. Its counterpart in the form is the form itself,
> which shows every value before Enter. The spawn skill runs one so that
> its confirmation can show what a session will run with.

> **Extended, #215 (2026-09-19): the account's usage.** A dry run's
> `--json` object also carries `account_usage`: the account the session
> would bill, as `profile`, and its usage `windows` as clauth reports them,
> each with `label`, `utilization_pct` and, when one is scheduled,
> `resets_at`. A real create's object does not carry it: it is there to
> be weighed before approval, and a real create neither needs it nor reads
> clauth to get it. The profile is the pinned one, the dry pick's for
> `auto`, or clauth's active one when nothing is pinned, which is what the
> form's account row reads. `account` cannot carry that last one, because
> an absent `account` means nothing is pinned. For `auto` the windows come
> from clauth too, not from the picker's own `usage` (which the form's
> `auto` row draws): one source keeps one shape, where the picker's is two
> unlabelled figures with reset times in no fixed format. So with
> `[clauth] enabled = false` an `auto` dry run names the pick and carries
> no usage. The key is absent whenever the usage cannot be said: clauth
> switched off, an agent other than claude, a degraded status, a profile
> clauth does not report or one with no windows, or a status that could
> not be read. The last is said on stderr
> unless clauth is simply not installed. The report gives numbers, not a
> verdict. The spawn skill applies the form's threshold,
> `clauth.WarnThreshold`, which a test holds its prose to. It never picks
> another account itself: the issue's "or another account" is left to the
> user's answer, since the skill keeps accounts the user's call.

> **Amended (2026-09-22; approved by the owner): `create` takes no
> focus.** Every space, tab and split it opens is requested with
> `--no-focus` (`plan.ExecOpts.NoFocus`), where the form's plan, and v1
> §9's op list, ask for `--focus`. `create` is run by a script or by an
> agent handing work off while the person is doing something else, and
> herdr moving their view to the new session as it appeared put their next
> keystroke in the wrong place: a session spawned during this release's
> own smoke run was closed by accident, because the view had just moved
> onto it. The popup keeps the focus move; the person asked for that
> session a keystroke ago. It is a runtime option and not a `plan.Input`
> field, for TrustWait's reason (`equivalence_test.go`), and not a flag,
> since no form row offers it.

> **Amended, #171 (2026-09-18): from inside a linked worktree.** Both paths
> take the linked checkout as the project: `create` because it is the
> working directory, and the form because a linked worktree's space now
> opens on its `checkout_path`, not on herdr's `repo_root` for it, which
> names the primary checkout (v1 §6 field 2's "current space's repo root").
> herdr refuses a linked checkout as the source of a new worktree
> (`linked_worktree_source`), so a worktree session names the repository's
> primary checkout as `worktree create`'s `--cwd`, and nothing else moves:
> without a worktree the session runs in the linked checkout. herdr then
> runs `git worktree add` in the primary checkout, so the base, chosen or
> not, is resolved to a commit in the linked checkout at submit: an unset
> one, or `HEAD`, would otherwise be the primary's commit. With no base
> chosen that commit is reported (`create --json`'s `base`, provenance
> `checkout`); it is never remembered. A repository whose primary checkout
> cannot be found from the linked one (a bare repository, or one whose git
> directory lives elsewhere) gets no substitute, and herdr's refusal stands.

Run from a plain shell inside a herdr pane there is no
`HERDR_PLUGIN_CONTEXT_JSON`, so context comes from `HERDR_WORKSPACE_ID` /
`HERDR_TAB_ID` / `HERDR_PANE_ID`. Only the tab-here and split-here placements
need it; a new space or a worktree needs neither. Require it lazily and name
the missing variable exactly.

> **Amended (2026-12-19; approved by the owner): a `create` runs with the
> plugin's environment or not at all.** "The command and the form produce
> the same session from the same inputs" holds only when the command can
> read those inputs, and it reads `config.toml` and the remembered defaults
> from `HERDR_PLUGIN_CONFIG_DIR` and `HERDR_PLUGIN_STATE_DIR`, which herdr
> gives a plugin it launched and no ordinary pane. A create without them
> used to say so in one line on stderr and go on from built-in defaults.
> That was a different session in the two ways that cost most: a pinned
> account launched through the built-in `clauth start`, whatever `[clauth]
> launcher` said, and the folder-trust check, which `[clauth]
> account_config_dir` switches on, did not run. Nine real creates ran that
> way in the month before this amendment, eight of them a coordinator's
> successor typed by hand, and two of their callers had filtered the line
> out of what they read.
>
> A `create` is now refused, exit 2, before it reads or makes anything,
> unless `HERDR_PLUGIN_ID` names this plugin and both directories are set.
> A dry run is refused the same way. The refusal is one line: it names the
> variables that are not set, or says the environment here is another
> plugin's (#91's rule, which used to drop such an environment and go on),
> and gives the three assignments. The context paragraph above is
> untouched: `HERDR_PLUGIN_CONTEXT_JSON` stays optional. A create that is
> meant to run on built-in defaults points both directories at empty ones,
> with the id.
>
> Having `create` find the directories itself was set aside. herdr has a
> command for the config directory and none for the state directory, which
> it owns and can move, so the command would be guessing one of its two
> inputs (the spawn-skill spec's §5).

Progress to stderr, one line per step; result to stdout, or a single object
with `--json`. Exit codes: 0 created, 1 failed after the topology was created
(with `--on-failure` applied), 2 bad usage, 3 herdr unreachable. Never
prompts.

> **Amended, #192 (2026-09-19): exit 4, and what exit 1 covers.** The code
> never did what the sentence above says. It returned 1 whether or not the
> topology had been created, and only `--json` showed which, by leaving out
> the `space_*` ids. The codes are now: 0 created; 1 the plan started and
> failed, and part of the session may exist (`--on-failure` applied); 2 bad
> usage; 3 herdr unreachable, found by the probe before the plan starts; 4
> the plan started and its first step failed before anything existed, so
> there is nothing to keep or clean. 4 needs evidence
> (`plan.ExecResult.NothingCreated`): herdr refused the step before acting,
> or was never asked. A space missing from the reply is not enough. herdr's
> `worktree create` can fail after `git worktree add` has made the checkout
> and its branch (`worktree_open_failed` at v0.9.0), and git itself makes a
> new branch before it refuses a checkout path that already exists. Those
> failures stay 1, and so does any first-step failure that shows neither.

> **Amended, #272 (2026-09-20): exit 5, a check that did not answer.** The
> sentence above, and #192's amendment with it, assumed every pre-flight
> refusal was the caller's to fix. One is not. Every question the pre-flight
> asks git -- does this directory exist, is it a repository, what is its
> root and its primary checkout, does this branch already exist, what commit
> does this base name -- now gives up after thirty seconds instead of
> waiting for good, and reports **5**. The plain file reads beside them are
> not bounded; of those, only `.herdr-draft.toml` and `os.Getwd` are on the
> project, and only the second of them runs before a git question. Nothing was
> created, and nothing on stdout, as for 2 and 3.
>
> It is not 2, whose documented remedy is "fix the command and re-run":
> nothing in the command would make a hung mount answer. It is not 3, which
> would send the caller to look at a herdr that is fine. The popup makes the
> same distinction on screen with a shorter budget (#202), because there is
> a person holding the key; a script has nobody, which is why this exists at
> all. A cancelled context is not a timeout and never says it was.

> **Amended, #141 (2026-09-20): exit 5 is not only about git.** #272's
> amendment above scoped 5 to "every question the pre-flight asks git", and
> both it and #192's before it assumed the rest of the pre-flight either
> could not hang or was not the command's to bound. Three calls could, and
> two of them ran before the popup drew: the `api_key_cmd` that resolves the
> Linear key (a plain `exec.Command`, no context at all), the clauth read
> (a context both callers handed `context.Background()`), and the Linear
> fetch (a client whose timeout is zero).
>
> Exit 5 now means **a question the command asked that did not answer in
> time**, and covers two of the three: `api_key_cmd`, after sixty seconds,
> and the `--issue` fetch, after thirty. Sixty for the first because it is
> the only thing herdr-draft runs that may legitimately be waiting on a
> person. Both are reached only under `--issue`, which has nothing to fall
> back on — the popup renders its issue cache and carries on, and `create`
> never reads that cache at all.
>
> The **clauth** read is bounded at thirty seconds and does **not** refuse,
> and that asymmetry is the decision rather than an omission. Its check only
> qualifies a session that will be created either way, so a timeout prints
> one line and the run carries on, exactly as every other clauth failure
> already did. One create therefore still spends at most one *refusing*
> budget, but a run that spends clauth's can reach the account picker's own
> thirty afterwards.
>
> One code rather than a sixth, because what a caller does first is the same
> for both kinds — stop and read the line, which names the question. What it
> does next differs, and the line is what says which: a stalled mount
> answers a retry as it answered the first time, while Linear or a
> credential helper may answer the next one. The spawn skill's exit-5
> paragraph carries that split; a caller branching on a code would still
> have had to read the line.
>
> In the **popup** none of the three refuses. Each degrades the row that
> needed it, with the reason on the row, which is spec §13's rule and what
> every other failure of theirs already did. The budgets are the same on
> both paths — a shorter one before the draw would report a working
> credential helper as broken, which is worse than the wait it saves.

> **Amended, draw-first spec §3, §4.2 and §5.6 (#293, 2026-09-21).** In the
> popup none of the three waits before the draw any more. A key failure with a
> cached issue list puts its reason on the panel rather than the row, and the
> list stays pickable. The budgets are unchanged, so the last sentence above
> still gives their reason, but there is no "before the draw" left for them to
> apply to.

`main.go` dispatches on `os.Args[1]`: absent means the popup, exactly as
today; an unknown verb prints usage and exits 2.

## 14. Testing

Two new invariant tests carry the design, because all fifteen existing golden
frames are invalidated by it:

- **Rows never move.** Render the assembled form at a fixed size once per
  focusable row, normalize the focus highlight, and assert the row-stack
  region is byte-identical across all of them.
- **Every row reachable and legible at the floor.** Sweep heights from 40
  downward, asserting the focused row, the panel and the button row render at
  each one.

A third test earns its place because the current suite has no equivalent:
**`Row` must render identically at two different window heights.** That is
what makes "rows never move" a contract rather than a comment, since `Row`
takes no height parameter by design.

Golden frames regenerated with `go test ./... -update`. In `internal/form`:

> **ERRATUM.** That command **fails**: `-update` is registered only in
> `form_test.go` and `internal/app/frames_test.go`, so every other package
> rejects the flag. Regenerate per package —
> `go test ./internal/form/ -update` then `go test ./internal/app/ -update`.
> Repeated as v3 spec §12.

`empty-80x24` and `empty-120x40` keep their names; `title-verdict`,
`dir-browse`, `issue-picker` and `account` become `*-panel-*`; new
`prompt-panel-80x24` and `worktree-panel-80x24`; `degraded-80x20` becomes
`degraded-64x12` plus `degraded-40x8`. `progress-80x24` and
`failure-clean-denied-80x24` must **not** move — `submitview.go` keeps using
`innerWidth`, and the form's new `contentBox` must not be unified with it.

In `internal/app`, the four `assembled-*` frames are regenerated, and three
are added. The most valuable is **`assembled-full-64x19`**: the real popup
interior on an 80×24 terminal, the exact size this whole redesign is
justified by, and a size nothing currently pins.

`internal/app/frames_test.go`'s `sectionMarkers` map, which hard-fails on an
unknown section ID, loses `branch` and `base` and takes the new row labels.
Its `len(ids) < 9` guard becomes `< 8`.

Fakes only: no test touches herdr, git, Linear or clauth for real. Manual
release smoke stays in `docs/manual-smoke.md` and is updated for the new
screens.

## 15. Unchanged constraints

- `internal/form` performs no I/O and knows nothing of herdr, git, Linear or
  clauth. Values arrive through setters on each field's concrete type.
- `plan.Build` stays pure.
- `--trust-repository` stays unwired. herdr 0.8.2 rejects the flag outright;
  the removal condition in v1 §9 is unchanged.
  *(Resolved 2026-09-08: herdr 0.9.0 shipped the flag, `min_herdr_version`
  moved to 0.9.0, and v1 §9's removal condition — a release carrying the
  commit, plus a floor bump in the same change — was met. The key is live as
  `[worktree] trust_repository`, `config.toml`-only. This bullet records the
  v2-era constraint and is kept as written.)*
- `internal/plan/dialog.go` stays. Claude Code's first-run trust dialog is
  still undetected on herdr master, and `agent prompt`'s `agent_blocked` gate
  reads cached state rather than the screen, so the guard is load-bearing.
  *(Overtaken 2026-09-08, #90: herdr 0.9.0's detection manifest recognises
  that dialog and reports the agent `blocked`, so `agent prompt` now refuses
  with `agent_blocked` on the real state and `agent start` refuses with
  `agent_not_ready`. The conclusion survives its reasoning — the guard stays,
  because the manifest knows this one screen rather than the class, and
  because `plan.Execute` now reuses the same signatures to explain the
  refusal. This bullet records the v2-era constraint and is kept as written.)*
- The plugin manifest does not change. At rest the form is roughly seventeen
  rows, which an 80%-height popup holds from 80×24 upward.

  > **SUPERSEDED by v3 spec §6.1.** The manifest becomes a fixed-cell popup,
  > `width = 104` / `height = 32`, so the form receives 101×30 and 77×22 on
  > an 80×24 terminal. 64×19 stops being a reachable size.

## 16. Out of scope

Carried forward from v1 §16 and still out: variant fan-out, draft persistence
across popup close, model/effort/permission chip fields, Linear writes,
resume/account binding across herdr restore (upstream #3228), marketplace
publication, prompt-history reuse, live theme reload, and the account
exhausted-confirm modal.

> **Reversed, agent-options spec (2026-09-18):** "model/effort/permission chip
> fields" is no longer out. See `docs/specs/2026-09-18-agent-options-design.md`.

Newly considered and declined: a command-bar/omnibox parser, a two-column
plan-preview layout (it collapses to the row stack below ~90 columns and the
author did not report the outcome as opaque), and session recipes or
templates.

> **Reversed in part, suggest spec (2026-12-08):** the command bar. The rows
> stay and stay editable, and a model fills them in from the prompt when
> asked. See `docs/specs/2026-12-08-suggest-design.md` §2.3.
