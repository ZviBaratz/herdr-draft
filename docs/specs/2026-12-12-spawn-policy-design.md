# Spawn policy: a class of work in place of a question per spawn

2026-12-12. Cited in code as `policy spec §N`. Built in three parts (§11); the header of each section says
which part builds it. Part A is implemented with this document, and part B after it (issue 431). Part C's
skill is implemented too; its live acceptance run is not yet done.

## 1. Context

The spawn skill has an agent dry-run every `create` twice and then ask the user once. Measured over 14 days,
the skill was loaded 290 times and agents asked 584 questions. Leads were already being briefed to ask "one
question for the round", which is the rule being routed around by hand. Separately, a session whose caller
chose nothing took its model and effort from `[agents.extra_args]`, whatever the task.

The answer is a policy: the caller names the class of work, the class decides the model, the effort and the
permission mode, and a person is asked only when something is unusual.

## 2. Goals, and what is left out

- A caller that knows the class of work passes one flag and chooses nothing else.
- A caller with nobody at the keyboard (a scheduler) gets a refusal with a reason where an agent would ask.
- No class spends usage credits unasked.
- Left out: where panes land, the skill's size, and which machine a class runs on. The form is unchanged: it
  is where a person picks the same options by hand.

## 3. The class table (part A)

| class | for | model | effort | mode |
|---|---|---|---|---|
| `coordinator` | a pass that reviews plans, settles finished work and merges | `fable` | `high` | `auto` |
| `design` | design only, where a miss becomes more work | `fable` | `xhigh` | `auto` |
| `critical` | building tooling every session runs through | `fable` | `high` | `auto` |
| `routine` | building from a clear spec in one repository | `opus` | `high` | `auto` |
| `reviewer` | reviewing a critical pull request, in a fresh session | `fable` | `xhigh` | `auto` |
| `mechanical` | a rebase, a merge of main, rerunning checks | `sonnet` | `medium` | `auto` |

It is built in (`internal/policy`), so `--class` works with no configuration and the skill can name the
classes. A model is an alias, never a full id, so the table does not go stale with a release. `mechanical` is
at `medium` because at `low` a session can claim a check it did not run. Every class is `auto`: work handed to
a class is specified work in its own worktree. §5 says how a less permissive caller keeps its ceiling.

## 4. `[policy]` in `config.toml` (part A)

`[policy.class.<name>]` takes the keys and values of `[agents.options.<kind>]`. Naming a built-in class
changes only the keys written, `"inherit"` drops an option from the class, and a new name is a new class
holding only what is written. So re-cutting the table from measurement is a config edit, not a release.

A mistake costs only itself and is reported on `create`'s stderr, as `[agents.options]` mistakes are. The
popup does not read the table, so it shows no warning for it.

**Trust.** The table is `config.toml`'s alone. `.herdr-draft.toml` arrives with `git clone` and may not
decide a session's model, effort or permission mode: `policy` is on `repo.go`'s deny-list.

## 5. `create --class NAME` (part A)

- **Precedence.** A flag, then the class, then the existing chain (`[agents.options]`, then what
  `[agents.extra_args]` passes, then the agent's own settings). The class sits where a flag does, in
  `internal/create`, because it is the caller's request and not a stored default: `internal/defaults` is
  unchanged.
- **An option flag beside the class wins.** This is the permission ceiling: a caller running under `plan`
  passes `--permission-mode plan`. The binary cannot know the caller's mode, so the rule stays the skill's.
  As built since 2026-12-15: the ceiling's other half is the binary's. A `--permission-mode` more permissive
  than the class's own mode is refused (exit 2), so the flag lowers a class and never raises one the user's
  `[policy]` set below `auto`. `plan` and `manual` rank the same, below `acceptEdits`, below `auto`. It fails
  closed: `--permission-mode inherit` leaves the mode to the agent's own settings, which the binary cannot
  read, so it is refused beside every class that holds a mode.
- **Report.** `--json` gains `policy: {class, source}`, with `source` `built-in` or `config.toml`.
  `provenance` reads `policy` for each option the class set, and `flag` for one a flag overrode.
- **Refusals**, both exit 2: an unknown class, with the list of classes the table holds; and a class beside an
  agent kind other than claude, since a class sets claude's session options.
- **No form control, and not a precedent.** A class adds nothing to `plan.Input`. It resolves to the three
  options the form's `options` row offers, and `equivalence_test.go` holds a class to the form with those
  three picked by hand.

## 6. The seat rule (part B)

A model can be inside an account's plan limits on some seats and bill usage credits on others. The policy
marks such a model with a fallback, built in as Fable to Opus at `xhigh`:

- A marked model starts only on positive evidence: the seat reports that model's own usage window, the window
  is current and below 100%, and, when a picker chose the seat, the picker called the pick eligible.
- Otherwise the session starts on the fallback, and the report says so and why. No question is asked.
- Unknown is not inside. With no usage reading, and on another machine, where a session uses that machine's
  own login, a marked model always falls back.
- **A class with no `--account` asks the configured picker**, as `--account auto` does, told the model. An
  unpinned session's seat is not known before launch, so there is nothing else to apply the rule to. The seat
  is judged on the picker's dry run first, so a refusal spends no pick. As built, a `[clauth] default` that
  names a profile pins the account as `--account` does, so the class asks the picker only when nothing pins it.

## 7. Exceptions (part B)

An exception is something a class does not decide. `create --class` refuses on one by itself: a new exit
code 6, the reason on stderr, nothing created. A caller that asked a person and got a yes repeats the command
with `--accept NAME`. A scheduler never passes `--accept`, so it declines with no flag of its own.

| name | fires when |
|---|---|
| `window` | a usage window that limits the session's model is at or above 95%, or the picker did not call its pick eligible |
| `machine` | `--machine` names a machine other than the one `config.toml` resolves for the project |
| `extra-args` | `[agents.extra_args]` holds any argument beyond the three options the class set |

Failing closed is chosen over a `--non-interactive` flag because the flag leaves the safe path to an agent
remembering to dry-run first. `extra-args` is every leftover argument and not a list of flags known to widen
permissions, because such a list goes stale with the agent's releases. A dry run fires the same exceptions
with the same exit code, so "exit 0 means the create would go ahead" stays true.

As built since 2026-12-15, a yes to `window` is about one account. The refusal prints `--accept
window=ACCOUNT`, and that yes lets through that account's window alone: where the picker then hands out another
account whose own window fires, the create refuses again, about that one, and prints the whole value to repeat
with: each yes already given, then the new one. Where the picker chooses the account,
a bare `--accept window` is a usage error (exit 2); with the account pinned it stands, since there is one
account it can be about. `policy.exceptions` names the `account` beside a window's reason. A reason never
prints a window below 100% as "100% used", because the seat rule (§6) counts it as room left.

## 8. The skill (part C)

Section 7, "confirm once", becomes "ask when an exception fires": one dry run with `--class`, then the
create, and a question only on exit 6 or when no class fits the task. A task with no class keeps today's
flow. The class table gets a file of its own beside `model_guidance.md`: the popup's suggester sends
`model_guidance.md` and cannot apply the seat rule, so its guidance stays as it is.

Part A names `--class` in the skill only as far as the flag contract test requires, and leaves section 7's
question in force, since the seat rule and the exceptions do not exist yet.

As built:

- **The agent picks the class.** When the brief names none, it matches the task to a row of the table, and
  takes the flow for no class only when no row fits.
- **The class table is `internal/skill/class_guidance.md`**, held to `internal/policy`'s built-in table by a
  test, class for class and value for value.
- **The flow for no class is the `confirm` reference's.** The skill's core has a size limit, so it keeps that
  flow's binding rules in one paragraph and sends its reader to the reference for the steps.
- **What the question showed before a create, the report says after it**: the class, the account the session
  started with, and any fallback.
- **With nobody to ask, the agent stops on exit 6 and reports the reasons.** It never passes `--accept`.

## 9. Testing

- `internal/policy`: the built-in table pinned value for value, each value valid for `agentopts`, overrides.
- `internal/config`: `[policy]` loaded, every mistake warned, the repository deny-list.
- `internal/create`: the report and provenance, a flag over a class, a class over `[agents.options]` and
  `[agents.extra_args]`, both refusals, and the equivalence case.
- Parts B and C: the seat rule and each exception against a fake picker and a fake clauth, exit 6 from a dry
  run and a create, then three live workers of known classes started with no question.

## 10. What this amends

- v2 spec §13 (headless `create`): a `--class` flag, and with part B an exit code 6 and `--accept`.
- Agent-options spec §8.1 and §8.2: a class between the configured default and a flag, and `policy` as a
  provenance value.
- v2 spec §11 (the repository trust boundary): `policy` joins the deny-list.
- Spawn-skill spec §4, item 7 (part C): the confirmation becomes an exception.

## 11. Build order

| part | holds |
|---|---|
| A | §3, §4, §5, and this document |
| B | §6, §7 |
| C | §8, then the live acceptance run |
