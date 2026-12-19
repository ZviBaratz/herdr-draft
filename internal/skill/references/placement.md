# Spawn skill reference: worktree, placement and machine

The detail behind sections 3 and 4 of the spawn skill. The skill holds the rules; this
holds the reasons and the rare cases. Section numbers are the skill's.

## 3. What the session starts from

By default the new agent works in a **git worktree**: a fresh checkout on
a new branch, in a directory of its own, so it cannot collide with what
you are doing right now.

- `--worktree` / `--no-worktree` choose explicitly. Leave both off and the
  user's own default applies.
- `--title TEXT` names the session: its agent, and the space or tab it
  opens. It is kept to what the form's title row holds: a tab, CR or LF
  becomes a space, other control characters and invalid UTF-8 are
  dropped, and it is cut to 32 runes. One line on stderr gives the title
  used whenever that changes it, so write one plain line that fits.
  **Its first word is the workstream's tag:** one word that no other
  workstream uses, the same in every session of the workstream, its lead's
  too. Then the role or the row, then the subject: `WF coordinator 3`,
  `WF 7: herdr layout`. Your own title's first word is your tag, unless
  your brief names one; your title is your tab's label (`herdr tab get
  "$HERDR_TAB_ID"`), or your space's when the tab's is a number. Work
  that is not your workstream's takes no tag, and a session whose own title
  has no tag belongs to none: that title starts with the words a person
  would look it up by. With `--issue`, pass `--title` too, or the title is
  the issue's and has no tag (the branch stays the issue's). herdr lists
  and searches sessions by this name
  (Go To matches a space's label, a tab's label and an agent's name), the
  cut keeps only its start, and a session with a worktree sits under its
  repository, away from its lead: the title is then all that says whose it
  is. `RSNA L94 next-available` survives the cut. `Follow-up on the review
  comments for RSNA L94` is cut to `Follow-up on the review comments`, and
  what it was about is gone. A title such as `Row 22 delimiters` names a
  row, but not whose board.
- `--branch NAME` names the branch. Left off, it is derived from the title.
  Where the repository has its own rule for branch names (its `CLAUDE.md`
  or contributing guide says), pass a name that follows it.
  With a worktree, a name git cannot use as a branch, or one with
  whitespace at either end, is refused with exit 2 and nothing created. So
  is an empty `--branch`: leave the flag off instead.
- `--branch` and `--base` each ask for a worktree. Given with neither
  `--worktree` nor `--no-worktree`, the session gets one whatever a default
  says.
- `--base REF` is what the branch is cut from. Left off it resolves like
  every other unset value — usually `HEAD`, which is *your current commit*
  on this machine (on another one it is origin's default branch: see
  section 4), though a repository's own `.herdr-draft.toml` can set a different
  default. Decide it rather than leave it: if you are on a feature branch
  and the new work should start from main, say so with `--base`, and
  section 7 shows the base either way. **A bare branch name is the local branch**, wherever
  it was last left. Nothing is fetched first, and a repository worked only
  through worktrees rarely moves its local `main`. So pass the remote's
  copy, `--base origin/main`, unless the user means their local branch.
  A local base that is behind the branch it tracks, as of the last
  fetch, gets a `herdr-draft create:` line on stderr saying how far behind,
  and is used anyway. `--base HEAD` is your current commit whatever a
  default says, on this machine. A `--base` that names no commit is
  refused with exit 2 and nothing created. A remembered or configured one
  that names no commit is dropped for `HEAD`, with a `herdr-draft create:`
  line on stderr saying so. A branch cut from a remote's (`origin/main`)
  does not track it, so unless `branch.autoSetupMerge` is `always` it
  tracks nothing and the new agent's first push needs `-u` (or
  `push.autoSetupRemote`).
- `--project DIR` is the repository. Left off, it resolves to the working
  directory. That is right inside another session's worktree too. herdr
  requires the new worktree to be created from the repository's primary
  checkout, but its base is still resolved in yours, so `HEAD` is still
  your current commit (for a session on this machine).

**Uncommitted work does not travel.** A worktree is cut from a commit, so
anything you have edited and not committed is invisible to the new agent.
If your tree is dirty and the handoff depends on those edits, offer to
commit them first — do not let the next agent discover the hole.

`--no-worktree` puts the new agent in the same checkout you are in. That
is right for read-only work (a review, a summary, a question about the
code) and wrong for anything that will edit files, because two agents
writing to one checkout is exactly the collision the worktree exists to
prevent.

### Work on a branch that exists

A rebase, the fixes to a pull request: anything whose commits belong on a
branch that is already there. No flag of `create` checks one out:

- `--worktree --branch NAME` is refused with exit 2 when the branch exists,
  here or on a remote as of the last fetch.
- `--no-worktree --branch NAME` is refused with exit 2 whatever NAME is:
  without a worktree there is no branch for `--branch` to name.
- `--branch NAME` with neither worktree flag asks for a worktree, so it is
  refused as `--worktree --branch NAME` is when the branch exists.
- `--worktree --base NAME` cuts a new branch from it. That is right for work
  stacked on top of the branch, and wrong for work on the branch itself.

So start the session in a checkout that is already on the branch. Do steps 1
and 2 before you write section 6's brief, which names the directory:

**1. Find it.** Run `git fetch origin`, then `git worktree list`, which
names the checkout each branch is in, if any.

**2. When no checkout has the branch, add one**: in the directory that holds
the repository's other worktrees, or beside the repository when it has
none, named after both. A branch that is only on origin gets a local one
that tracks it.

```bash
git worktree add ../app-login feature/login
```

**When a checkout has it, use that one, if it is free**: `git -C <directory>
status` says the working tree is clean, and `herdr agent list` shows no
agent but you with its `cwd` there. If it is the checkout you are in, touch
nothing there until the session is done. **If it is not free, start
nothing**, and write no brief yet. Tell the user what holds it (the
agent's pane, or the files `git diff` shows changed), and ask which they
want:

- when an agent is there: you send the work to its session, you start one
  when they tell you that one is done, or nothing;
- when only uncommitted work is there: you commit it on that branch and
  start one, you start one when they tell you they have cleared it, or
  nothing.

**3. Create with `--no-worktree --project <directory>`**, in place of
`--worktree` and `--base`. Everything else is as section 7 has it, and the
directory has to exist before the dry run:

```bash
# with section 2's three exports above it, in the same command
"{{HERDR_DRAFT_BIN}}" create --title "rebase the login branch" --class mechanical --no-worktree --project ~/work/app-login --prompt - --dry-run --json < ~/handoffs/rebase-login.md
```

The session has that checkout to itself, so it may edit, and section 5's
"every `--no-worktree` session" does not mean this one: choose its mode as
for a worktree session, and a class keeps its own mode there.

**4. Say in the brief** that the checkout is already on the branch, and
whether the agent may push it. If neither the user nor the repository's
rules say, it may not: it commits and stops, and your report says the push
is theirs. Leave to push is not leave to force-push or to merge. For a
rebase, name the target (`origin/main`, unless the user means their local
branch) and say whether the agent may force-push the result, which it may
not unless somebody said so.

**5. Name the checkout in your report**: it outlives the session. If nothing
was created in the end, remove the one you added with `git worktree remove
<directory>`.

**When the dry run's `machine` names another machine**, that checkout is not
there. If you added it, remove it; leave one that was there before. Push
the branch, pass `--worktree --base origin/<branch>` with a new name for
`--branch`, and have the brief push its commits with `git push origin
HEAD:<branch>`.

## 4. Where the pane goes

**With a worktree there is nothing to choose.** A worktree session runs in
the worktree's own space, which herdr's sidebar groups under the
repository's. `--placement` other than `new-space`, and `--workspace`, are
refused with a worktree (exit 2), so leave both off.

Without one (`--no-worktree`), `--placement` decides where the session's
pane lands.

| value | where it lands | when it is right |
|---|---|---|
| `tab-in` | a new tab in the workspace already holding the project's checkout | the default whenever the repository has a space open: work that belongs with the repo, not beside you |
| `new-space` | a new top-level workspace | long-running, independent work the user will come back to, in a repository with no space open |
| `tab-here` | a new tab in your workspace | related work they want beside this one |
| `split-here` | a split beside your pane | short work they want to watch |

`tab-here` and `split-here` mean *your* workspace, read from the
`HERDR_WORKSPACE_ID` / `HERDR_TAB_ID` / `HERDR_PANE_ID` that herdr sets in
every pane. `new-space` and `tab-in` need none of them.

**A `--no-worktree` session also loses the grouping.** The sidebar groups a
space under a repository from worktree metadata herdr keeps on the space
itself — in `herdr workspace list` it is a `worktree` block naming the
repo. A session without a worktree has none, so a space of its own is a
bare top-level space, sitting outside the repository whose code it is
working in, and no `--placement` value puts it back. What it can do is join
a space that already has that metadata: the grouping belongs to the
workspace, so a tab in the repository's own space is grouped with it. That
is the difference between `tab-in` and `new-space` here, and it is not
visible in the table above.

**For work of no workstream, leave `--placement` off unless you mean it.** With nothing passed and no
worktree, `create` picks `tab-in` when `herdr workspace list` already shows a
workspace on the project's checkout, and `new-space` when it does not — so
the repository's own space collects its sessions as tabs instead of a new
top-level space appearing per task. Pass `--placement new-space` to insist
on a space of its own — and without a worktree that is the choice above, a
space with no repository over it. Sibling sessions that have both are no
guide: they got the space and the grouping from the worktree, and one
without the other is what this flag is offering.

**Any other existing workspace can be named outright:** `--workspace <id>`
(ids from `herdr workspace list`) puts the tab in that workspace and implies
`tab-in`. A script running in one space can therefore start a session in
another without pretending to be a pane there.

**One workstream, one tag, one space.** A workstream is a lead and the
sessions started for its work. herdr groups spaces by git worktree and by
nothing else, so it cannot keep a workstream together: the tag in the title
(section 3) is what finds its sessions, and these four rules are what
keeps the rest in one place.

- **A session without a worktree goes in the workstream's space,** the one
  its lead sits in: `--placement tab-here` when you are the lead,
  `--workspace <id>` from anywhere else. Get the id from the lead's pane:
  `herdr pane get <its pane>` prints its `workspace_id`; a space's label
  may name a session that is gone, so do not pick one by label. A worker
  that starts a helper is not the workstream's lead (`confirm.md` uses the
  word for whoever the session reports to): it passes `--workspace`. Leaving `--placement` off does not
  do it. In a folder that is no repository the default is `new-space`, so
  each helper becomes a bare top-level space; in a repository it is the
  repository's space, which may not be the lead's.
- **Your successor takes your place:**
  `--no-worktree --project "$PWD" --placement tab-here`, with your title and
  the next number. It works in your checkout, which you are leaving, and it
  opens beside you, so the workstream's space stays the one the user knows.
  Never give it a worktree or a space of its own: a chain of successors
  then leaves a trail of spaces, each named for a session that is gone.
  If you have workers, the handoff names their panes and yours and says
  they are the successor's now (the core's `--worker` rule). You do not
  close yourself: your successor closes your pane, and only that pane, once
  it has your handoff and your workers. It has the checkout to
  itself once you stop, so it keeps its class's permission mode (within the
  core's section 5 ceiling) and is not held to `plan` or `manual`.
- **A session with a worktree has no choice** (above): it opens under its
  repository. Its title carries the tag.
- **Work nobody watches gets no pane:** a subagent, or a background session.

A space keeps the title of the first session in it, so find a lead by its
pane and not by the label.

### Which machine

A session can run on another herdr machine, such as a work server, rather
than on this one. **Leave `--machine` off unless the task needs a
particular machine.** The user's `config.toml` already maps their projects
to machines (`[machine.paths]`), so a project that belongs on a server
opens there, and everything else stays here. `--dry-run --json` shows
which: its `machine` object names it, and `provenance.machine` says
whether a rule chose it.

Pass `--machine local` when the session needs **this** machine:

- it drives the browser here (claude-in-chrome, or any browser tool);
- it talks to a device plugged in here (adb, USB).

`--machine` accepts `local` and the machines the user's configuration
names, and nothing else: a saved machine they never configured is refused
(exit 2), deliberately. Do not go looking for others.

A session on another machine differs from a local one in five ways, so
plan the handoff for them:

- **It sees only what is pushed.** Its worktree is cut on that machine,
  after a fetch there, from an `origin/` branch: `--base` is mapped to
  `origin/<name>` when origin has the branch, and refused when it has
  not, so push first. A lane's unpushed commits are not there. And an
  unset `--base`, or `HEAD`, is origin's default branch there, not your
  current commit: to continue from your own work, push your branch and
  pass `--base origin/<your-branch>`.
- **It opens in a new space there.** `tab-here`, `split-here`, `tab-in`
  and `--workspace` are refused with another machine (exit 2).
- **It uses that machine's own login.** There is no `--account` there
  (section 5).
- **It cannot report to you.** `--worker` is refused there, and so is
  `--settings`. It has none of this machine's memory, hooks or tools
  either. So a session that has to report to you, or that needs any of
  those, starts here though the user's config routes its project
  elsewhere: pass `--machine local`, and `--account` where the user pins
  accounts. Beside a class that is the `machine` exception, so it is
  asked about (section 7) and never accepted unasked.
- **Its pane is on that machine.** herdr's sidebar lists it under the
  machine's name. A dialog it stops on, Claude's trust prompt for a new
  worktree included, is answered there.
