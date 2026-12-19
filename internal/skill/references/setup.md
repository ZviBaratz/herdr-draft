# Spawn skill reference: setup

The detail behind sections 1 and 2 of the spawn skill. The skill holds the rules; this
holds the reasons and the rare cases. Section numbers are the skill's.

## 1. What this is, and what it is not

A **herdr session** is a pane of its own, running an agent process of its
own, usually in a git worktree of its own. It outlives the conversation
that asked for it: the user can look at it tomorrow, type into it, and
close it when they are done. That is what this skill makes.

It is **not** the Agent tool's subagents. Those run inside your own
process, share your context, and die when the turn ends. If the ask is
"go read these forty files and summarise", that is a subagent and this
skill is the wrong tool. If the ask is "start someone on this", "pick this
up in a fresh session", "run this in parallel while I do the other thing",
or "write the handoff for the next agent" — that is a session, and this is
how to make one.

It is also not the only answer. If the user asked for a handoff *document*
— something to paste into a session they will start later, or somewhere
else, or by hand — then write the file and create nothing. Section 7 says
how to tell the two apart without guessing.

The precondition:

```bash
test "${HERDR_ENV:-}" = 1
```

If that fails you are not inside herdr, nothing below applies, and you
should say so rather than improvise.

Then check that this file is current, because it is a copy printed by the
binary at some point and nothing refreshes it:

```bash
"{{HERDR_DRAFT_BIN}}" skill --check ~/.claude/skills/spawn/SKILL.md
```

Use the path you loaded this skill from if it is not that one; Claude Code
names the skill's base directory when it loads it, and the file is
`SKILL.md` there. Three outcomes:

- **It exits 0 and says `current`.** Carry on; there is nothing to report.
- **It says `stale`.** It also says why, and prints the command that
  regenerates the file. A stale copy can be missing flags, exit codes and
  advice the binary now has, so run `"{{HERDR_DRAFT_BIN}}" create --help`
  and trust it over this file wherever the two disagree. Do not run the
  regenerate command yourself, because it writes into the user's Claude
  configuration. Tell the user the copy is stale and pass that command
  on, in your report or in the question when section 7 has you ask one,
  and carry on.
- **It prints a usage message or an error instead.** Then there was no
  verdict: the file could not be read, or the binary is older than this
  copy and does not know `skill --check`. Say so the same way, and do
  not suggest regenerating, since an older binary would print an older
  skill. Rely on `create --help` as above.

## 2. Export the plugin environment, in the same command

**This is the step that goes wrong.** herdr gives the three
`HERDR_PLUGIN_*` variables only to a plugin it launched itself. Your pane
is not that, so they are either unset, or set and pointing at a *different*
plugin's directories.

```bash
export HERDR_PLUGIN_ID="zvibaratz.draft"
export HERDR_PLUGIN_CONFIG_DIR="$(herdr plugin config-dir zvibaratz.draft)"
export HERDR_PLUGIN_STATE_DIR="${XDG_STATE_HOME:-$HOME/.local/state}/herdr/plugins/zvibaratz.draft"
"{{HERDR_DRAFT_BIN}}" create --title "fix the login redirect loop" --worktree
```

**Run that whole block as one command.** Your shell does not survive
between tool calls — environment variables set in one call are gone by the
next, even though the working directory persists. Exporting in one call and
running the create in the next gets you exactly the failure the exports
exist to prevent, quietly enough that you would report success. Every
example further down is the last line of this block; keep them together.

`HERDR_PLUGIN_ID` is the load-bearing one. It is the only variable that
says *whose* the other two directories are, and without it herdr-draft
refuses to trust them — a directory inherited from another plugin's pane
would otherwise have that plugin's configuration read as this one's. A
missing id and a wrong id are treated identically, on purpose.

**Without it the create is refused.** Exit 2, nothing on stdout, nothing
made and no account pick spent, and a dry run is refused the same way.
These directories hold the user's `config.toml`, `last-used.json` and
`projects.json`. Without them a create would launch from built-in defaults:
another launcher for a pinned account, no folder-trust check, no remembered
placement, no configured agent arguments. It used to, behind a warning.

The refusal is one line on stderr, and its wording depends on which
variables were wrong, so match on the shared part rather than on a whole
sentence. The line begins `herdr-draft create:`, says which variables are
**not set**, or that the environment here **does not say whose it is** or
**belongs to plugin** another one, and ends with the three assignments
above. Run the same command again with the block: nothing was made, so
there is nothing to clean up first.

## Precedence over herdr's own skill

herdr's skill says to default to a sibling pane in the current tab and the
current directory, and not to make a workspace, tab or worktree unless
asked. That is right for the case it is about: putting a command or an
agent into the space you are already in.

**When the ask is "hand this work to another agent", this skill wins.** A
handoff is the case where a worktree and a topology of its own are the
point, not an unrequested flourish.

Two things stay with herdr's rule. `herdr agent start` by hand is still
correct for a pane that already exists. And an explicit request for a
sibling pane in the current directory is honoured as asked — either
through herdr's own skill, or through this one with `--no-worktree
--placement split-here`, which builds the same topology.

## The stamp at the foot of SKILL.md

The last lines of `SKILL.md` name the herdr-draft version that printed it
and a skill digest: the first twelve hex digits of a sha256 of the file's
source, taken before the binary path and the version were filled in, so it
changes whenever the text does, even within one version.
`"{{HERDR_DRAFT_BIN}}" skill --check <the file>` is the check that decides:
it compares the whole file with what the binary would print, including the
binary path written into it, and exits 0 only when they match.
`"{{HERDR_DRAFT_BIN}}" version` prints the same two values, if you would
rather compare by eye; if either differs, the file is stale. Reinstalling
or upgrading the plugin can move the binary, which is why the file is
regenerated rather than copied. The references are printed by the binary
each time and are never stale.
