# Spawn skill reference: exit codes and the result

The detail behind section 8 of the spawn skill. The skill holds the rules; this
holds the reasons and the rare cases. Section numbers are the skill's.

## 8. Read the result

**The exit code is a report about the command, not about the agent.**

| exit | meaning | what to do |
|---|---|---|
| 0 | created | report where it is |
| 1 | the plan started and failed | part of the session may exist — a space, or only some of a worktree: its branch, its checkout; look at it before retrying |
| 2 | bad usage, or a request that cannot be resolved — including a branch or title already in use, a branch name git cannot use, a pinned account whose credential clauth reports dead (`broken`), and an account that has not accepted Claude Code's folder-trust question for the folder | fix the command and re-run. For the folder-trust refusal nothing was created: re-run with one of the accounts it names only where the user or your brief allows that account, and otherwise report the refusal. Never open Claude Code in the folder to accept the question yourself: trust is the user's answer |
| 3 | herdr is unreachable, found before anything started — or the machine the session was going to, whose own words the line quotes | nothing was created. For a machine, report the line: an expired login to it is the user's to renew, and `--machine local` starts the session here only if the user wants it here |
| 4 | the plan started, and its first step failed before making anything | nothing exists and there is nothing to clean up; the error says why the step failed, so report it, or re-run once it is dealt with |
| 5 | a question the command asked did not answer in time — including the probe of another machine | nothing was created and nothing in the command would change it; the line names which question. A stalled mount answers a retry exactly as it answered the first time, so report it; something outside — Linear, or a credential helper — may answer the next time, so one retry is reasonable |
| 6 | `--class` met something a class does not decide: a usage window that limits the session's model at 95% or more (or a pick the account picker did not call eligible), a `--machine` other than the configured one, or an `[agents.extra_args]` argument reaching the agent | nothing was created, and no pick was spent unless stderr says so; stderr names each exception (`window`, `machine`, `extra-args`) and its reason. Ask the user, and on a yes repeat the same command with the `--accept` value stderr prints (a window's names its account, `window=ACCOUNT`). Never pass `--accept` unasked |

`--json` prints one object instead of a human line, and is the right
choice whenever you are going to act on the result. Note that on exit 2,
exit 3, exit 5 and exit 6 it prints **nothing** on stdout, so a pipe into `jq` gets
empty input — read the exit status before you read the JSON. On exit 4 it
prints the object with `ok: false`, `failed_step` and `error`, and no ids
at all.

**Exit 5 is the one that is not yours to fix.** Every question the command
asks git — does this directory exist, is it a repository, does this branch
already exist — gives up after thirty seconds rather than waiting for good,
and so do the two it asks outside the machine: the command that resolves
your Linear API key, after sixty, and the Linear fetch behind `--issue`,
after thirty. Without those a create on a stalled network mount, or behind
a proxy that accepts the connection and never answers, sat there with no
output and no exit code while you waited for it. Nothing was created,
either way.

**Read the line before you decide what to do,** because the two kinds want
opposite things. A stalled mount will answer a retry exactly as it answered
the first one, so report which check timed out and leave the mount to
whoever owns it. Something outside — Linear not answering, or a credential
helper waiting on an approval nobody gave — may well answer next time, so
one retry is reasonable before you escalate. Re-running with a *different
flag* helps in neither case.

**A failure at the detection step is not a slow agent.** `waiting for
agent detection ... timed out` says no agent ever appeared in that pane,
and the ordinary reason is that the launch line never ran — the pane's
shell refused it (section 5). It is exit 1, so under the default
`--on-failure keep` whatever the placement opened is still there: with a
worktree, a space and its checkout and branch; with `new-space`, a bare
top-level workspace; with `tab-in` or `tab-here`, a tab in a workspace
that already existed; with `split-here`, a pane beside yours. Read the
`--json` ids rather than assuming a workspace is yours to clean up — and
if you passed `--on-failure clean`, read the clean's own fields instead,
since it may have removed them. The error quotes
the last lines of the pane, so read it before anything else, and read the
pane itself **by pane**, not by agent:

```bash
herdr pane read w12:p3 --source detection --format text
# a session on another machine (--json has machine.id):
herdr --machine <machine.id> pane read w12:p3 --source detection --format text
```

The `herdr agent read` at the end of this section resolves its target
through herdr's agent registry, so on this pane — the one whose whole
problem is that no agent started — it answers "agent_not_found" and tells
you nothing. That is the one case the two commands are not
interchangeable. Re-running the create gets the same refusal, so whatever
it names has to be fixed first — by the user, when it is their shell's
configuration. If it names an account, say which one, because the user's
next create will pick the same one by default; if it names none, no other
account launches either (section 5).

**Check `launch_options` and `agent_args` against the dry run, and
against what the user approved when you asked.** `launch_options` is what the agent was started with for each
session option: the flags you passed, and whatever `[agents.extra_args]`
passed for the ones you did not. `provenance` says where each value came
from. `agent_args` is the whole list, the other arguments included. If
either differs, tell the user. Both are what this
command passed after the agent's command: the pane's shell resolves that
command, so a function standing in for it, or a `[clauth] launcher` for a
pinned account, can still change what arrives.

**If you passed `--worker`, read `worker`.** `marked` true means the
user's mark command recorded the session under `lead_pane_id`. `marked`
false means the session was created and is **not a worker**: the command's
own words are under `mark_error`, and on stderr. The exit code is 0 either
way, because the session exists. Until it is marked its questions are the
user's to answer, not yours, so say so in your report. Do not go on as if
the session were yours alone. A create that failed is never marked, even
when the session was kept and its agent turns out to be working: `worker`
is then absent, and that session is not a worker either.

**On another machine, the ids are that machine's.** When `--json` carries
`machine.id`, the session's workspace, tab and pane ids belong to that
machine's herdr server, and the same ids on this machine name some other
session's panes. Every herdr command about it therefore starts `herdr
--machine <machine.id>`: reading its pane, reading its agent, and resending
an unsent prompt with `herdr --machine <machine.id> agent prompt <pane_id>
"<unsent_prompt>"`. Never send one of these ids to this machine's herdr.

**The ids name the agent, not the space.** `workspace_id`, `tab_id` and
`pane_id` are where the agent actually is, which is what you address next.
`space_workspace_id`, `space_tab_id` and `space_pane_id` are the space the
run established. They differ only when herdr answered with a workspace
that was already open for the checkout, and the agent was given a fresh
tab in it.

**`prompt_status` is the field that matters**, and it has three values, not
two. Each is a statement about what you *know*, so act on the last column
rather than reasoning backwards from what you assume went wrong:

| value | what it tells you | what to do |
|---|---|---|
| `sent` | the prompt reached the agent | nothing |
| `unsent` | herdr never accepted the text — which is not the same as the pane being ready for it | **read the pane first**, then resend `unsent_prompt` |
| `unconfirmed` | delivery is **unknown**; it may have arrived in full | **read the pane. Never resend.** The text is under `unconfirmed_prompt` |

`unsent` is not permission to resend blind. It covers two shapes, and
only one of them is the simple one:

- **a guard refused to send**, because the pane was showing a blocking
  dialog or had not finished painting. Resending types your prompt into
  that dialog, where the trailing Enter answers whichever option is
  highlighted.
- **the run stopped before the prompt step**, so nothing was typed. Here
  there may be no pane to read at all, if it failed before one was made.

So read the pane, hand any dialog it is showing to the user, and resend
only once it is gone. If there is no pane, there is nothing to wait for and
the text is simply yours to reuse.

`unconfirmed` is not a failure. It means nothing observed confirms delivery
and nothing observed rules it out. Resending on that is how an agent that
is already working gets its instructions twice — and note that the text may
have gone out **more than once** already, so a pane showing two copies of
the prompt is a thing this status covers rather than a second bug to chase.

`unconfirmed` also covers a send that went out and was not seen to land: a
dialog on the screen with none of the prompt on it, whose highlighted option
the prompt's Enter may have chosen, or an agent that stopped answering
straight after the send, most likely because it exited. Read the pane and
hand it to the user. Do not resend on the strength of a screen that looks
empty.

It also covers a prompt left in the agent's input box. A stall can leave
the typed text there with its Enter not acted on, and herdr-draft then
presses Enter on it once. If the agent still does not react, the text is
most likely still in the box, unsubmitted. If the pane shows it there,
`herdr pane send-keys <pane_id> Enter` submits it. Pasting it would put a
second copy behind the first, and the agent would get both in one message.

It also covers a stall while the agent showed something other than its
input box, such as a dialog or an error. herdr-draft does not type the
prompt again then: the agent may be holding the first copy behind what it
shows. Read the pane. Once its input box is back, if the prompt is in it,
`herdr pane send-keys <pane_id> Enter` submits it.

It also covers a stall that left more in the input box than the screen
shows, when what the screen shows is not the prompt's end. A long prompt
scrolls the box, and herdr-draft presses Enter on one that shows the
prompt's end. When it does not, the box may hold only part of the prompt,
so herdr-draft presses nothing and types nothing. Read the pane. Press
Enter there only if you can see that the box holds the whole prompt;
otherwise hand it to the user.

And it covers herdr failing the send itself, with its code
"agent_prompt_failed" in `error`. herdr gives that code both when it typed
nothing and when the pane failed partway through the text, so the input box
may hold part of the prompt, unsubmitted. The likeliest cause is the pane
closing, so there may be nothing left to read: if the pane is gone, tell the
user and let them decide where the text goes. If it is there, read it before
anything else.

`--on-failure keep` is the default and is the right one for you: a
half-built session a human can open and look at is worth more than a tidy
machine. Passing `--on-failure clean` does not override that for an
`unconfirmed` prompt — the clean is refused at failure time and the session
kept, with the reason under `clean_refused`.

If you do clean a worktree session and mean to retry, read the branch
fields. `deleted_branch` names the branch the clean deleted, and the same
title can be run again. `kept_branch` names one it left in place, with the
reason in `kept_branch_reason`: nothing showed this run made it, or it
holds a commit nothing else does, or git would not delete it. The clean
still happened, but the same title is refused with exit 2 until you pass
`--branch` with a new name. Do not delete a kept branch to get past that
without reading the reason: one that holds a commit holds work.

**Finish by looking at the pane**, not by trusting the exit status:

```bash
herdr agent read w12:p3 --source detection --format text
# a session on another machine:
herdr --machine <machine.id> agent read w12:p3 --source detection --format text
```

A launch that reported success can still be sitting on a first-run trust
dialog, a login chooser, a permission prompt, or a spend-limit dialog —
the agent asking a question nobody is there to answer. If it is, tell the
user which pane and what it is asking. That, and the pane id, is the whole
report the user needs from you.

The spend dialog is the one to know by sight, because everything before
this point reports success:

```
You've hit your monthly spend limit · your weekly limit resets <date>
What do you want to do?
  > Adjust monthly spend limit: Unlimited
    Wait for limit to reset
```

`prompt_status` is `sent` and it is true — the prompt reached the agent
and the agent cannot act on it. The highlighted option raises the user's
spending, and an Enter into that pane chooses it, so this is a screen to
hand over and not one to clear. It is not `account_usage`'s to predict
(section 5).
