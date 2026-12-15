#!/usr/bin/env bash
# check-claude-md-selftest: hack/check-claude-md.sh against scratch
# repositories whose answers are known. Each row builds a repository, runs
# the guard on it, and asserts the exit code and one line of output.
#
# FLOOR (15000) and SLACK (1500) are pinned here by behaviour, the way the
# dotfiles pin theirs: a row at exactly min+1500 passes and one byte more
# fails, and a truncated history is held at 15000. Changing either constant
# in the guard therefore fails a row here, in the same pull request.
set -uo pipefail

GUARD="$(cd "$(dirname "$0")" && pwd)/check-claude-md.sh"
[ -x "$GUARD" ] || { echo "selftest: $GUARD is missing or not executable" >&2; exit 2; }

SCRATCH=$(mktemp -d "${TMPDIR:-/tmp}/check-claude-md-selftest.XXXXXX") ||
    { echo "selftest: cannot create a scratch directory" >&2; exit 2; }
trap 'rm -rf "$SCRATCH"' EXIT

# A scrubbed git: no user config, no hooks, no signing, so a row cannot
# pass or fail because of the machine it runs on.
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_SYSTEM=/dev/null GIT_CONFIG_NOSYSTEM=1
export GIT_AUTHOR_NAME=selftest GIT_AUTHOR_EMAIL=selftest@example.invalid
export GIT_COMMITTER_NAME=selftest GIT_COMMITTER_EMAIL=selftest@example.invalid
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE

failures=0; rows=0

# write_claude <repo> <bytes> [extra text]: a CLAUDE.md of exactly <bytes>
# bytes, starting with the extra text (links, imports) and padded with x.
write_claude() {
    local repo=$1 bytes=$2 extra=${3:-} pad
    pad=$(( bytes - ${#extra} - 1 ))
    [ "$pad" -ge 0 ] || { echo "selftest: extra text longer than $bytes" >&2; exit 2; }
    { printf '%s' "$extra"; head -c "$pad" /dev/zero | tr '\0' 'x'; printf '\n'; } > "$repo/CLAUDE.md"
}

new_repo() { # new_repo <name> -> path of an empty repository on branch main
    local repo="$SCRATCH/$1"
    git init -q -b main "$repo" || exit 2
    mkdir -p "$repo/hack"
    printf '%s' "$repo"
}

commit_with_guard() { # commit_with_guard <repo> <bytes>
    write_claude "$1" "$2"
    # mkdir again: `git rm` of the guard takes an emptied hack/ with it.
    mkdir -p "$1/hack" && cp "$GUARD" "$1/hack/check-claude-md.sh" || exit 2
    git -C "$1" add -A && git -C "$1" commit -qm "size $2" || exit 2
}

# expect <row name> <repo> <exit code> <needle>
expect() {
    local name=$1 repo=$2 want=$3 needle=$4 out rc
    rows=$((rows+1))
    out=$("$GUARD" "$repo" 2>&1); rc=$?
    if [ "$rc" -eq "$want" ] && printf '%s\n' "$out" | grep -qF -- "$needle"; then
        printf '  ok   %s\n' "$name"
    else
        failures=$((failures+1))
        printf '  BAD  %s: want exit %s and "%s", got exit %s:\n%s\n' "$name" "$want" "$needle" "$rc" "$out"
    fi
}

# --- the ceiling ---------------------------------------------------------
r=$(new_repo bootstrap)
write_claude "$r" 30000; git -C "$r" add CLAUDE.md && git -C "$r" commit -qm init
cp "$GUARD" "$r/hack/check-claude-md.sh"; write_claude "$r" 31500
expect "no commit carries the guard: bootstrap from the tree" "$r" 0 "base=bootstrap min=31500"

r=$(new_repo slack-edge); commit_with_guard "$r" 20000; write_claude "$r" 21500
expect "min + SLACK exactly passes" "$r" 0 "SIZE: CLAUDE.md 21500 <= 21500"

r=$(new_repo slack-over); commit_with_guard "$r" 20000; write_claude "$r" 21501
expect "one byte over min + SLACK fails" "$r" 1 "SIZE: CLAUDE.md is 21501 bytes, over the 21500 ceiling by 1"

r=$(new_repo ratchet); commit_with_guard "$r" 30000; commit_with_guard "$r" 20000; write_claude "$r" 25000
expect "a smaller merged size lowers the ceiling for good" "$r" 1 "over the 21500 ceiling"

r=$(new_repo floor); commit_with_guard "$r" 1000; write_claude "$r" 15000
expect "a truncated history is held at FLOOR" "$r" 0 "SIZE: CLAUDE.md 15000 <= 15000"

r=$(new_repo floor-over); commit_with_guard "$r" 1000; write_claude "$r" 15001
expect "FLOOR is a ceiling too" "$r" 1 "over the 15000 ceiling by 1"

r=$(new_repo readded); commit_with_guard "$r" 20000
git -C "$r" rm -q hack/check-claude-md.sh && git -C "$r" commit -qm "drop guard"
commit_with_guard "$r" 30000; write_claude "$r" 31500
expect "the scan stops at a commit without the guard" "$r" 0 "min=30000"

# topic is cut from main's 30000 commit, so its own first-parent line never
# saw main's 20000: a scan of HEAD would set min 24000 (ceiling 25500) and
# let 23000 through, while main's line refuses it.
r=$(new_repo branch-not-main); commit_with_guard "$r" 30000; commit_with_guard "$r" 20000
git -C "$r" switch -q -c topic main~1; commit_with_guard "$r" 24000; write_claude "$r" 23000
expect "the base branch, not the checked-out one, sets min" "$r" 1 "over the 21500 ceiling"

# --- cannot run ----------------------------------------------------------
r=$(new_repo for-shallow); commit_with_guard "$r" 20000; commit_with_guard "$r" 20001
git clone -q --depth 1 "file://$r" "$SCRATCH/shallow" 2>/dev/null || exit 2
expect "a shallow clone cannot run" "$SCRATCH/shallow" 2 "shallow repository"

r=$(new_repo missing); commit_with_guard "$r" 20000; rm "$r/CLAUDE.md"
expect "a missing CLAUDE.md cannot run" "$r" 2 "CLAUDE.md is missing"

mkdir -p "$SCRATCH/not-a-repo"; : > "$SCRATCH/not-a-repo/CLAUDE.md"
expect "a directory outside git cannot run" "$SCRATCH/not-a-repo" 2 "is not a git repository"

# --- links ---------------------------------------------------------------
links_repo() { # links_repo <name> <extra text> -> repo with docs/notes.md
    local repo; repo=$(new_repo "$1")
    mkdir -p "$repo/docs"
    printf '# Notes\n\n## A `Section`: here\n\n```\n## Fenced heading\n```\n' > "$repo/docs/notes.md"
    commit_with_guard "$repo" 20000
    write_claude "$repo" 20000 "$2"
    printf '%s' "$repo"
}
nl=$'\n'
r=$(links_repo links-good "[n](docs/notes.md) [s](docs/notes.md#a-section-here) [w](https://example.invalid/x)$nl")
expect "a file link, an anchor and a web link pass" "$r" 0 "LINK: every relative link"

r=$(links_repo links-missing "[n](docs/gone.md)$nl")
expect "a link to a missing file fails" "$r" 1 "LINK: CLAUDE.md -> docs/gone.md does not exist"

r=$(links_repo links-anchor "[s](docs/notes.md#no-such-section)$nl")
expect "a link to a missing heading fails" "$r" 1 "has no heading #no-such-section"

r=$(links_repo links-anchor-prefix "[s](docs/notes.md#a-section)$nl")
expect "an anchor must match a whole heading, not a prefix of one" "$r" 1 "has no heading #a-section"

r=$(links_repo links-fenced-heading "[s](docs/notes.md#fenced-heading)$nl")
expect "a heading inside a fence is not an anchor" "$r" 1 "has no heading #fenced-heading"

r=$(links_repo links-fenced-link "\`\`\`$nl[x](docs/gone.md)$nl\`\`\`$nl")
expect "a link inside a fence is not checked" "$r" 0 "LINK: every relative link"

# --- other always-loaded files -------------------------------------------
r=$(links_repo import "@docs/notes.md$nl")
expect "an @-import fails" "$r" 1 "NOLOAD: CLAUDE.md imports @docs/notes.md"

r=$(links_repo import-midline "The reasons are in @docs/notes.md, read them.$nl")
expect "an @-import mid-sentence fails" "$r" 1 "NOLOAD: CLAUDE.md imports The reasons are in @docs/notes.md"

r=$(links_repo import-bullet "- @docs/notes.md$nl")
expect "an @-import in a bullet fails" "$r" 1 "NOLOAD: CLAUDE.md imports - @docs/notes.md"

r=$(links_repo not-imports "Write \`@docs/notes.md\` or mail a@b.example.$nl\`\`\`$nl@docs/notes.md$nl\`\`\`$nl")
expect "an @ in a code span, a fence or an address is not an import" "$r" 0 "NOLOAD: no @-import"

r=$(new_repo dot-claude-md); commit_with_guard "$r" 20000
mkdir -p "$r/.claude"; printf 'more prose\n' > "$r/.claude/CLAUDE.md"
expect "a .claude/CLAUDE.md fails" "$r" 1 "NOLOAD: .claude/CLAUDE.md exists"

r=$(new_repo local-committed); commit_with_guard "$r" 20000
printf 'more prose\n' > "$r/CLAUDE.local.md"
expect "an uncommitted CLAUDE.local.md is the user's own" "$r" 0 "NOLOAD: no @-import"
git -C "$r" add -f CLAUDE.local.md && git -C "$r" commit -qm local || exit 2
expect "a committed CLAUDE.local.md fails" "$r" 1 "NOLOAD: CLAUDE.local.md is committed"

r=$(new_repo rule-card); commit_with_guard "$r" 20000
mkdir -p "$r/.claude/rules"; printf 'a card\n' > "$r/.claude/rules/x.md"
expect "a rule card fails" "$r" 1 "NOLOAD: .claude/rules/ holds a rule card"

printf '%s rows, %s failed\n' "$rows" "$failures"
[ "$failures" -eq 0 ]
