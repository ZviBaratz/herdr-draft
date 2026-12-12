# Claude accounts

If you use more than one Claude account, herdr-draft can start each session
under the one you choose. It does this through
[clauth](https://github.com/uwuclxdy/clauth), which manages several accounts
on one machine, and optionally through an **account picker**: a program of
your own that chooses the account for you.

Both are optional. Without clauth, the form has no `account` row, and every
session starts under whatever account `claude` would use anyway.

## The account row

The row appears when clauth is installed and has at least two profiles. It
is checked once, when the popup opens. clauth 0.14.1 is the oldest version
tested.

The row starts on `active`, which pins nothing: the session uses whichever
profile clauth has live. Pinning a profile starts the session under that
account, by default with `clauth start <profile> --`. To launch through a
wrapper of your own instead, see
[`launch` and `launcher`](configuration.md#launch-and-launcher). Pinning only
applies to `claude`; for any other agent the row reads
`account pinning only applies to claude`.

Each profile carries its own state, as `<name> · <plan> · 5h 12% · 7d 40%`:
the share of its five-hour and seven-day usage already spent. A
rate-limited profile's figure is in the warning colour. A profile that is
fine, or that clauth has no reading for yet, says nothing more. Otherwise it
shows one of these:

| The row says | What clauth reports | Can you launch on it? |
|---|---|---|
| `expired`, in the warning colour | an access token due for a refresh. The launch refreshes it. clauth before 0.15.0 called this `expiring` | yes |
| `sign in again`, in red | a credential whose last refresh was rejected as revoked or invalid. Run `clauth login` for that profile | no: the create is refused |
| anything else, in the warning colour | a state a newer clauth added, in clauth's own words | yes |

**The session model's own window.** clauth also reports a weekly window for
one model, such as `7d fable`. An account can read `7d 65%` while its Fable
week is spent, and a Fable session will not run there. When the session
launches with a model, from the `options` row or a `--model` in
`[agents.extra_args]`, the row and the account list show that model's window
too: `alpha-1 · Max 20x · 5h 12% · 7d 65% · 7d fable 100%`. In the list it is
a figure with no gauge, after the shared week.

**A list too narrow for everything** gives up its bars first: both shorten from
ten cells to five, then both go, and each figure stays, since it carries its own
label (`5h 12%`). The reset time goes next, and then the model's window, which
is drawn whole or not at all. Where the model's window is left out, the list
has the columns it would have without one. With an account picker, the bars also leave room
for the longest name the picker could choose, so the figures stay in place when
it answers. For the same reason, if the model's window fits beside a shorter
`auto` badge but not beside the one shown, the bars stay out too.

**The time at the end of an entry** is how long until the five-hour window
resets, or the weekly one when clauth gives no time for the five-hour window.
An entry marked `rate limited` shows it only when that window is the only one
at 95% or more. If another window is spent too, or instead, the account may
not come back at that time, so the entry shows none.

**A dim entry** is an account that is unlikely to run this session now. It is
marked `auth failed`, or its `5h` window, its `7d` window or the window of the
session's model is at 95% or more. An entry that is `rate limited` only for
another model stays bright, because this session can still run there. When
herdr-draft cannot tell which window is the model's, no model's window makes an
entry dim. A dim entry can still be pinned.

A window is the model's when its label is `7d` followed by a word of the
model's name: `fable` and `claude-fable-5-2` both find `7d fable`, and
`opus[1m]` finds `7d opus`. clauth calls its labels display strings rather
than keys, so herdr-draft shows nothing whenever it cannot tell: when the
session has no model, when no window matches, or when more than one does.
A model with no window of its own, such as `sonnet` while clauth reports only
`7d fable`, leaves the row and the list as they are: the shared `5h` and `7d`
windows are the ones that apply to it.

**When the row says `unavailable`**, clauth is installed but herdr-draft
could not read it: it exited with an error, its output did not parse, or it
did not answer within thirty seconds. The reason is on the row. Focusing the
row, with `⇥` or a click, asks clauth again without closing the form; a
reload that finds two or more profiles makes the row work as if clauth had
answered at the start. A reload that fails replaces the reason with the new
one, so the row always reports the latest attempt. The row's panel shows a
reason too long for one line in full.

When clauth reports a status format this version of herdr-draft does not
know, the row lists profile names only, since the rest of each entry cannot
be trusted.

**A known gap:** when herdr restores a session after a restart, it resumes
`claude --resume <id>` directly, without clauth, so the restored session
loses its pinned account. herdr-draft cannot fix this from outside herdr.
`clauth info <id>` prints the resume command with the right account, if you
need to resume one by hand.

## The account picker protocol

herdr-draft can hand the question "which Claude account should this session
use?" to an external program. It does not ship one and is not written
against any particular one. What follows is the whole contract: **any
executable that satisfies it is a picker.**

Name yours in `config.toml`:

```toml
[clauth]
picker = "my-picker"   # a command on PATH, or an absolute path
```

herdr-draft never goes looking for a picker on its own. With one configured,
the `account` row gains an `auto` entry (`auto → alpha`), and `create`
accepts `--account auto`. With [`[suggest] account_dir`](suggester.md#paying-from-one-pool)
set as well, the picker also chooses the account that pays for suggestions.

### Invocation

```
<picker> --dir <project path> --json --strict [--dry-run] [--model <model>] [--effort <effort>]
```

- `--dir` is the project directory the session is being created in, or, for
  a suggestion, `[suggest] account_dir`.
- `--json` is always passed.
- `--strict` asks for headless behaviour: no interactive fallback, no
  waiting for a person. It is always passed. `herdr-draft create` has nobody
  at the keyboard. The popup has, but it runs the picker with its output
  captured, so a fallback the picker announces to a person would reach
  nobody. A pool with nothing usable must therefore be a refusal (exit `2`),
  never an account handed over with a caveat on stderr. The same goes for
  anything else your picker refuses only when strict, such as a machine
  over a load ceiling (exit `3`): the popup shows that refusal too.
- `--dry-run` asks the picker **not** to record the pick in whatever ledger
  it keeps, and **not** to build an account directory, so `config_dir` comes
  back `null`. The popup's preview passes it, on every project change. The
  calls that pick for real, when you create and for a suggestion, do not.
- `--model` and `--effort` are what the session will launch with, or, for a
  suggestion, what its call runs with (`sonnet` and `low`): the
  values the agent's own command line carries, from the `options` row or
  `[agents.extra_args]`, such as `--model fable --effort xhigh`. Each is
  left out when the launch carries none. Use them to weigh a limit that
  applies to one model only: an account whose weekly limit for one model is
  spent can look healthy on every window it shares with the others. A picker
  may ignore them.

### Answer

One JSON object on stdout:

```json
{
  "tenant": "alpha", "tenant_state": "default",
  "profile": "alpha-1", "tier": "Max",
  "config_dir": "/home/you/.local/state/account-dirs/alpha-1",
  "score": 8066, "class": "eligible", "reason": null, "overflow": false,
  "usage":     { "five_hour": 3, "weekly": 11, "cache_age_s": 18,
                 "model_window": { "label": "7d fable", "utilization": 40 } },
  "resets_at": { "five_hour": "2026-09-10T22:49:59Z", "weekly": "2026-09-13T01:59:59Z" },
  "machine":   { "load1": 0.9, "ncpu": 8, "swap_used_pct": 2 },
  "warnings": [], "skipped": [ { "profile": "alpha-0", "why": "rate limited" } ]
}
```

**Six keys are required**: `profile`, `config_dir`, `reason`, and all three
of `usage.five_hour`, `usage.weekly` and `usage.cache_age_s`. They must be
present, and `null` is a fine value for any of them. Every other key is
optional, any field may be `null` when the picker could not work it out, and
keys not listed here are ignored.

`reason` is the picker's own explanation, and it is what herdr-draft shows
you when the picker says no: on the `account` row, as much as fits, and
beneath the account list, wrapped onto up to three lines of 88 characters.
The popup's own width shows those lines whole; a window under 92 columns
cuts each at its edge. A `reason` sent with exit `0` explains the pick the
picker made, and appears on the panel too.

Four optional keys are shown rather than acted on:

- **`warnings`** appear on the `account` panel in the warning colour, one
  line each, and `create` prints them on stderr.
- **`machine`** appears on the panel as one dim line, such as
  `machine  load 4.4 on 8 cpus · swap 32%`. A figure sent as `null` reads
  `unmeasured` rather than zero.
- **`class`** says what kind of pick this is. `eligible`, or no `class` at
  all, is an ordinary pick. Any other value is the picker's own word for a
  pick it made with a reservation, such as `fallback`. herdr-draft shows the
  word and does not interpret it.
- **`usage.model_window`** is the window that applies to the session's model
  alone: its `label`, its `utilization`, and optionally `resets_at` and
  `state`. An account can be healthy on `five_hour` and `weekly` and spent
  for one model, and this is where a picker says so. A `state` of `live`, or
  no `state`, means the figure describes the window now running. With any
  other `state` the window is not shown: a picker may report a window that
  has already reset, with the figure it ended on.

**`create --class` acts on two of them.** Everywhere else `class` and
`usage.model_window` are only shown. A [class](create.md#classes) reads the
picker's dry-run answer before it picks for real, and:

- starts a Fable session only when `class` is `eligible` or absent **and**
  `usage.model_window` is present with a `utilization` below 100 and a
  `state` of `live` or none. Otherwise the session starts on Opus at
  `xhigh`, and the picker is asked again, told `--model opus`. A refusal
  (exit `2` or `3`) for the Fable session falls back the same way;
- refuses with exit 6 until a person accepts when `class` is anything but
  `eligible`, or when `usage.five_hour`, `usage.weekly` or a live
  `usage.model_window` is at 95 or more.

So a picker that knows an account would bill usage credits for the model it
was told should say so in `class`, or refuse. One that sends no
`usage.model_window` never starts a Fable class on Fable.

The `auto` entry draws all of it on one line:
`auto → alpha-1 · Max · 5h 3% · 7d 11% · 7d fable 40%`. A window at 95% or
more is in the warning colour, as it is for a profile you pin by hand, and a
class other than `eligible` follows the figures in the same colour:
`auto → alpha-0 · Max · 7d 100% · fallback`. A class is a word and gets a
word's room: one longer than 24 cells is cut.

In the account list the same entry is marked `!`, and the class and a model
window at 95% or more are named on a line under the list. The list has no
column for a class. It has one for the session model's own window when clauth
reports one (see [The account row](#the-account-row)), but that column is
dropped where it does not fit, so the line under the list names a spent one at
any width.

`create` prints the class with its reason, and a model window at 95% or
more, on stderr. Its `--json` carries the class and reason as `account_pick`,
which is absent for an ordinary pick.

None of these ever refuses a session: refusing is the picker's job, through
its exit code.

### Exit codes

| Code | Meaning |
|---|---|
| `0` | picked: `profile` names the account |
| `2` | refused: the pool is exhausted |
| `3` | refused: the machine is under too much load |
| `4` | refused: no usable account table |
| `5` | refused: no profiles registered |
| `64` | usage error: the picker did not accept herdr-draft's invocation |

Any other exit code is treated as a malfunction, not a refusal, and the
picker is reported as unusable rather than obeyed. So is exit `0` with a
`null` profile: `0` means picked, and herdr-draft will not quietly launch
unpinned instead.

`64` is the odd one out. Every other code is the picker's judgement about
your request; `64` means the picker and herdr-draft disagree about how it is
called. If you see it, compare your picker's flags with the invocation above.

A picker written before `--model` and `--effort` existed may refuse them
with `64`. herdr-draft then asks once more without them, so such a picker
keeps working, and picks as it always did. A `64` that survives that second
call is reported.

**Every call gets 30 seconds.** A picker that has not answered by then is
abandoned and reported as a malfunction, never as a refusal. The limit is
generous because a picker may need several network round trips. Nothing it
bounds now runs before the popup is drawn, but `create` still waits on the
real pick with nothing on screen.

### What herdr-draft does with it

- **When the popup opens**, once: `--json --strict --dry-run` against the current
  project. That one call does two jobs. It is the preview below, *and* it
  is the check on the executable: only the answer's **shape** is checked
  (the six required keys, and one of the documented exit codes), never the
  answer itself, since a picker whose pool is exhausted today is still a
  working picker. If the check fails, the `account` row says so and loses
  its `auto` entry — which it had been offering since the first frame,
  because the popup draws before this call answers.
- **On every project change**, and every change to the session's model or
  effort: the same call again, so the `auto` entry shows what the picker
  would choose for this session.
- **Once per create**, after every other check has passed and before
  anything is created: `--json --strict`. This is the call whose answer
  becomes the pin. A refusal here refuses the create and, in the popup,
  moves focus to the account list, where pinning a profile by hand is the
  way past a refusal you disagree with. It never falls back to an unpinned
  launch.
- **For a suggestion**, with `[suggest] account_dir` set: `--json --strict
  --model sonnet --effort low` against that directory, at most once a popup,
  and again only after `claude` reported a call on the account failed. It is a real pick, so
  your picker records it as it records a session's, and its `config_dir` is
  where the suggestion's `claude` logs in. When no preview has made the
  check above, because the form has no `account` row or another machine is
  selected, the suggestion makes it first, with `--dry-run` against the same
  directory. A refusal means no suggestion, with your reason on the line. A
  real pick of this kind answered in about 0.6 s on the owner's machine.

A ⌃S pressed before that first call has answered waits for it, up to the
popup's five-second check budget, and is refused — with the reason on the
`account` panel — rather than launched unpinned if it never does.

`herdr-draft create` makes no preview, so it never runs the check: the next
thing it does is the real call. `create --account auto` with no picker configured is a usage
error (exit 2), not a quiet fallback.

Closing the popup, or interrupting `create`, stops a pick that is still
running. A pick that has already answered cannot be taken back: the protocol
has no way to return an account.

With `[clauth] launch = "wrapper"`, the pin is launched as
`CLAUDE_CONFIG_DIR=<config_dir> claude`, which is why a real pick must
answer a `config_dir`. See [`[clauth]`](configuration.md#clauth).

### Writing one

A picker can be a shell script. The smallest one that meets the contract:

```sh
#!/bin/sh
# Always picks the same account. The one flag it must not ignore is --dry-run:
# a dry run builds no account directory, so config_dir comes back null. The
# opening probe and every preview pass it, so a picker that answers a real
# config_dir there is claiming, several times a session, to have built
# something it did not.
config_dir="\"$HOME/.claude-my-account\""
for arg in "$@"; do
	[ "$arg" = --dry-run ] && config_dir=null
done
cat <<JSON
{"profile":"my-account","tier":"Max","config_dir":$config_dir,
 "reason":null,"usage":{"five_hour":null,"weekly":null,"cache_age_s":null},
 "resets_at":{"five_hour":null,"weekly":null},"warnings":[],"skipped":[]}
JSON
```

This exact script is extracted from this page and run by the test suite, so
the example cannot drift from the contract it documents.

Point `[clauth] picker` at it, reopen the popup, and the `account` row gains
an `auto` entry reading `auto → my-account`.
