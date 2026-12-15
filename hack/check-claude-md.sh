#!/usr/bin/env bash
# check-claude-md: hold CLAUDE.md under a size ceiling that can only fall,
# and keep every relative link it makes resolvable.
#
# WHY. CLAUDE.md is loaded in full into every agent session in this
# repository. It reached 60,379 bytes (22.4K tokens) by 2026-12-15 because
# each change appended its own evidence beside the rule it touched, and the
# cut that day moved that evidence to docs/conventions.md. A one-off cut
# regrows; the ratchet is what keeps it cut. Modelled on the dotfiles'
# scripts/check-claude-md.sh, which held the same line there.
#
# THE CEILING IS DERIVED, NOT WRITTEN DOWN:
#
#     min     = min(size of CLAUDE.md over first-parent commits of the base
#                   branch that ALSO carry this script)
#     ceiling = max(FLOOR, min + SLACK)
#
# so the ceiling is not a number CLAUDE.md's own diff can raise. What can
# raise it is a change to this script in the same pull request: a larger
# SLACK or FLOOR (the self-test turns red, but a pull request that edits
# both gets through), or a rename of the script, or a delete and re-add,
# which restarts the ratchet from that commit's size. Each shows in the
# diff under hack/, and the review of that diff is what holds it. SLACK is a one-time buffer above the smallest size ever
# merged, not a per-change allowance. FLOOR stops the ratchet tightening
# for ever: one accidental truncation would otherwise pin min near zero and
# turn this permanently red, and a permanently red check gets deleted. Both
# are pinned by behaviour in hack/check-claude-md-selftest.sh, not by
# grepping these literals. If a truncated CLAUDE.md is ever merged, FLOOR
# holds the ceiling at 15000 and the ways back are a CLAUDE.md cut to that
# size, or a deliberate restart of the guard (see above) argued in its own
# pull request -- not a quiet edit of FLOOR.
#
# The scan stops at the first base-branch commit without this script, so
# the ratchet starts the moment the script lands and needs no date, tag or
# SHA. With no such commit yet (the pull request that adds it) the working
# tree's own size is the minimum, and the summary says "bootstrap".
#
# Exit 0: every rule ran and none was broken. 1: a rule was broken (the
# tree is wrong). 2: could not run (a shallow clone, a missing file, an
# unreadable history) -- never reported as clean, because a guard that
# narrows into silence protects nothing. 3: this script is inconsistent
# (a rule vanished). Each rule prints its own prefix (SIZE:, LINK:,
# NOLOAD:), and colour is used only on a terminal so a log stays greppable.
set -uo pipefail

FLOOR=15000
SLACK=1500
EXPECTED_CHECKS=3
GUARD_REL='hack/check-claude-md.sh'

if [ -t 1 ]; then RED=$'\033[31m'; GRN=$'\033[32m'; RST=$'\033[0m'; else RED=''; GRN=''; RST=''; fi

die_cannot_run() { printf '%scheck-claude-md: %s%s\n' "$RED" "$1" "$RST" >&2; exit 2; }

root=${1:-}
case "$root" in
    -*) die_cannot_run "unrecognised argument: $root" ;;
esac
if [ -z "$root" ]; then
    root=$(git rev-parse --show-toplevel 2>/dev/null) ||
        die_cannot_run "not a git repository and no root given"
fi
[ -d "$root" ] || die_cannot_run "no such directory: $root"
git -C "$root" rev-parse --git-dir >/dev/null 2>&1 ||
    die_cannot_run "$root is not a git repository"

# A shallow clone makes the historical minimum today's size, so the guard
# would pass while enforcing nothing. actions/checkout fetches one commit
# unless told otherwise, so CI must ask for fetch-depth: 0.
[ "$(git -C "$root" rev-parse --is-shallow-repository 2>/dev/null)" = "false" ] ||
    die_cannot_run "shallow repository: the ratchet needs history (use fetch-depth: 0)"

CLAUDE_MD="$root/CLAUDE.md"
[ -f "$CLAUDE_MD" ] || die_cannot_run "CLAUDE.md is missing or is not a regular file"
[ -r "$CLAUDE_MD" ] || die_cannot_run "CLAUDE.md is not readable"

fsize() { wc -c < "$1" | tr -d ' '; }

# --- the ceiling ---------------------------------------------------------
base=''
for cand in refs/remotes/origin/HEAD refs/remotes/origin/main refs/heads/main; do
    if git -C "$root" rev-parse --verify --quiet "$cand" >/dev/null 2>&1; then base=$cand; break; fi
done
[ -n "$base" ] || base=HEAD

commits=$(git -C "$root" rev-list --first-parent "$base" 2>/dev/null) ||
    die_cannot_run "could not list commits on $base"

# Two `git cat-file --batch-check` passes rather than two forks per commit.
min=''
if [ -n "$commits" ]; then
    have=$(printf '%s\n' "$commits" | sed "s|\$|:$GUARD_REL|" |
           git -C "$root" cat-file --batch-check='%(objecttype)' 2>/dev/null) ||
        die_cannot_run "could not probe history for $GUARD_REL"
    sizes=$(printf '%s\n' "$commits" | sed 's|$|:CLAUDE.md|' |
            git -C "$root" cat-file --batch-check='%(objectsize)' 2>/dev/null) ||
        die_cannot_run "could not probe history for CLAUDE.md"
    min=$(paste -d' ' <(printf '%s\n' "$have") <(printf '%s\n' "$sizes") |
          awk '$1!="blob"{exit} $2 ~ /^[0-9]+$/ {if (m=="" || $2<m) m=$2} END{if (m!="") print m}')
fi

size=$(fsize "$CLAUDE_MD")
if [ -n "$min" ]; then
    base_label=$base
else
    min=$size
    base_label=bootstrap
fi
ceiling=$(( min + SLACK ))
[ "$ceiling" -ge "$FLOOR" ] || ceiling=$FLOOR

checks=0; viol=0
ok()  { checks=$((checks+1)); printf '%s  ok%s   %s\n' "$GRN" "$RST" "$1"; }
bad() { checks=$((checks+1)); viol=$((viol+1)); printf '%s  BAD%s  %s\n' "$RED" "$RST" "$1"; }

# --- SIZE ----------------------------------------------------------------
if [ "$size" -le "$ceiling" ]; then
    ok "SIZE: CLAUDE.md $size <= $ceiling"
else
    bad "SIZE: CLAUDE.md is $size bytes, over the $ceiling ceiling by $((size-ceiling)). Keep the rule's operative line here and move its reasons to docs/conventions.md."
fi

# --- link extraction -----------------------------------------------------
# Skips fenced code blocks. POSIX awk only (index/substr): Ubuntu's and
# macOS's awk are not gawk. links_selftest proves the extractor still finds
# what it should before any rule trusts an empty answer.
links_of() { # links_of <file> -> one relative target per line, anchor kept
    awk '
        /^[[:space:]]*```/ { fence = !fence; next }
        fence { next }
        {
            line = $0
            while (1) {
                i = index(line, "](")
                if (i == 0) break
                rest = substr(line, i + 2)
                j = index(rest, ")")
                if (j == 0) break
                print substr(rest, 1, j - 1)
                line = substr(rest, j + 1)
            }
        }
    ' "$1" |
    sed 's/[[:space:]].*$//' |
    grep -Ev '^$|^(https?:|mailto:|ftp:)'
    return 0
}

# slugs_of <file> -> GitHub's anchor for each heading outside a fence:
# lower case, punctuation dropped, each space a hyphen. ASCII only, which
# is all this repository's headings use; a heading with other letters would
# be reported as a missing anchor rather than silently accepted.
slugs_of() {
    awk '
        /^[[:space:]]*```/ { fence = !fence; next }
        fence { next }
        /^#+[[:space:]]/ { print }
    ' "$1" |
    sed 's/^#*[[:space:]]*//; s/[[:space:]]*$//' |
    tr 'A-Z' 'a-z' |
    LC_ALL=C sed 's/[^a-z0-9 _-]//g; s/ /-/g'
    return 0
}

links_selftest() {
    local t out
    t=$(mktemp) || die_cannot_run "cannot create a temp file for the link self-test"
    printf '%s\n' \
        '[a](docs/REAL.md)' \
        '```' \
        '[b](docs/FENCED.md)' \
        '```' \
        '[c](https://example.invalid/x)' \
        '[d](docs/ANCHOR.md#sec)' \
        '## A `Heading`: with, punctuation' > "$t"
    out="$(links_of "$t" | tr '\n' ' ')|$(slugs_of "$t" | tr '\n' ' ')"
    rm -f "$t"
    [ "$out" = "docs/REAL.md docs/ANCHOR.md#sec |a-heading-with-punctuation " ] ||
        die_cannot_run "link extractor self-test failed (got: '$out'), refusing to report on links"
}
links_selftest

# --- LINK ----------------------------------------------------------------
linkfail=0
while IFS= read -r target; do
    path=${target%%#*}
    anchor=''
    case "$target" in *'#'*) anchor=${target#*#} ;; esac
    case "$path" in /*) continue ;; esac
    file="$root/${path:-CLAUDE.md}"
    if [ ! -e "$file" ]; then
        linkfail=1
        printf '%s  ..%s   LINK: CLAUDE.md -> %s does not exist\n' "$RED" "$RST" "$path"
        continue
    fi
    if [ -n "$anchor" ] && [ -f "$file" ]; then
        if ! slugs_of "$file" | grep -qxF -- "$anchor"; then
            linkfail=1
            printf '%s  ..%s   LINK: CLAUDE.md -> %s has no heading #%s\n' "$RED" "$RST" "${path:-CLAUDE.md}" "$anchor"
        fi
    fi
done < <(links_of "$CLAUDE_MD")
if [ "$linkfail" -eq 0 ]; then
    ok "LINK: every relative link and anchor in CLAUDE.md resolves"
else
    bad "LINK: a link in CLAUDE.md does not resolve; a moved rule's reasons must stay reachable"
fi

# --- NOLOAD --------------------------------------------------------------
# The cheap way past SIZE is to move prose into another file that loads
# into every session just the same. Claude Code loads an @-import anywhere
# in CLAUDE.md's text (at a line's start, mid-sentence, in a bullet: all
# measured with /context), a rule card under .claude/rules/, a
# .claude/CLAUDE.md, and a CLAUDE.local.md. This repository has none of
# them, so any one appearing is refused here; a change that really wants
# one must extend SIZE to count it, deliberately.
#
# An import is `@` at a line's start or after whitespace, followed by a
# non-space, outside fences and code spans: so `@zvi` in backticks and an
# address like a@b.example are not imports. A CLAUDE.local.md counts only
# when committed, since the convention is a personal, ignored file.
noloadfail=0
imports=$(awk '
    /^[[:space:]]*```/ { fence = !fence; next }
    fence { next }
    {
        line = $0
        gsub(/`[^`]*`/, "", line)
        if (line ~ /(^|[[:space:]])@[^[:space:]]/) print $0
    }
' "$CLAUDE_MD")
if [ -n "$imports" ]; then
    noloadfail=1
    printf '%s  ..%s   NOLOAD: CLAUDE.md imports %s\n' "$RED" "$RST" "$(printf '%s' "$imports" | head -1)"
fi
if [ -d "$root/.claude/rules" ] && [ -n "$(find "$root/.claude/rules" -name '*.md' -print 2>/dev/null | head -1)" ]; then
    noloadfail=1
    printf '%s  ..%s   NOLOAD: .claude/rules/ holds a rule card\n' "$RED" "$RST"
fi
if [ -e "$root/.claude/CLAUDE.md" ]; then
    noloadfail=1
    printf '%s  ..%s   NOLOAD: .claude/CLAUDE.md exists\n' "$RED" "$RST"
fi
if git -C "$root" ls-files --error-unmatch CLAUDE.local.md >/dev/null 2>&1; then
    noloadfail=1
    printf '%s  ..%s   NOLOAD: CLAUDE.local.md is committed\n' "$RED" "$RST"
fi
if [ "$noloadfail" -eq 0 ]; then
    ok "NOLOAD: no @-import, rule card, .claude/CLAUDE.md or committed CLAUDE.local.md loads beside CLAUDE.md"
else
    bad "NOLOAD: another always-loaded file would carry prose past SIZE; count it in SIZE first"
fi

# --- summary -------------------------------------------------------------
printf 'SUMMARY: size=%s ceiling=%s floor=%s slack=%s base=%s min=%s\n' \
    "$size" "$ceiling" "$FLOOR" "$SLACK" "$base_label" "$min"

if [ "$checks" -ne "$EXPECTED_CHECKS" ]; then
    printf '%scheck-claude-md: performed %d checks, expected %d -- a check vanished%s\n' \
        "$RED" "$checks" "$EXPECTED_CHECKS" "$RST" >&2
    exit 3
fi
if [ "$viol" -gt 0 ]; then
    printf '%scheck-claude-md: %d of %d checks failed%s\n' "$RED" "$viol" "$checks" "$RST" >&2
    exit 1
fi
printf '%scheck-claude-md: all %d checks passed%s\n' "$GRN" "$checks" "$RST"
