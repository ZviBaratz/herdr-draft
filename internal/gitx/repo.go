package gitx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// IsGitRepo reports whether dir is inside a git working tree. It never
// panics; any failure to invoke git (missing binary, non-repo dir, etc.)
// is treated as "not a git repo".
//
// One of two paths in this package that deliberately do NOT go through
// runGit (the other is anyRefExists, behind BranchExists and
// LocalBranchExists), and the rule for both is the same:
// `rev-parse` and `show-ref` read local refs, so there is no remote to
// authenticate to and nothing that could prompt. They skip runGit because
// they are the package's hottest calls -- this one runs on directory
// validity for a path the user is still typing -- and runGit now resolves
// core.sshCommand, a second git process each time (effectiveSSHCommand).
// Anything added here that could reach a remote must move to runGit
// instead; that is where the protections are. The one protection both
// DO keep is localRepoEnvVars: skipping runGit's cost is no reason to ask
// a different repository than dir.
func IsGitRepo(dir string) bool {
	cmd := exec.Command("git", "rev-parse", "--is-inside-work-tree")
	cmd.Dir = dir
	cmd.Env = withoutLocalRepoEnv(os.Environ())
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(out)) == "true"
}

// localRepoEnvVars is git's own list of the environment variables that say
// which repository a git command acts on -- `git rev-parse
// --local-env-vars`, the set git itself clears before it runs a command in
// a DIFFERENT repository (a submodule, say). TestLocalRepoEnvVarsMatchGit
// holds this copy to the installed git's answer.
//
// Every function in this package names the directory it means, and each of
// these beats that directory: an inherited GIT_DIR makes `git -C <dir>` ask
// about some other repository entirely. A git hook exports them, and so does
// `git rebase --exec` in a linked worktree -- so `herdr-draft create` run
// from either used to answer "is this a repository", "does this branch
// exist" and, worst, "is this worktree safe to remove" about the wrong one.
//
// Only these, and not every GIT_*: this package deliberately honours
// GIT_SSH and GIT_SSH_COMMAND (effectiveSSHCommand), and a user's own
// GIT_CONFIG_GLOBAL or GIT_ASKPASS is theirs to set.
var localRepoEnvVars = []string{
	"GIT_ALTERNATE_OBJECT_DIRECTORIES",
	"GIT_CONFIG",
	"GIT_CONFIG_PARAMETERS",
	"GIT_CONFIG_COUNT",
	"GIT_OBJECT_DIRECTORY",
	"GIT_DIR",
	"GIT_WORK_TREE",
	"GIT_IMPLICIT_WORK_TREE",
	"GIT_GRAFT_FILE",
	"GIT_INDEX_FILE",
	"GIT_NO_REPLACE_OBJECTS",
	"GIT_REPLACE_REF_BASE",
	"GIT_PREFIX",
	"GIT_SHALLOW_FILE",
	"GIT_COMMON_DIR",
}

// withoutLocalRepoEnv returns base less every variable in
// localRepoEnvVars, so the directory a command runs in is the repository
// it asks about. A fresh slice: base is the caller's.
func withoutLocalRepoEnv(base []string) []string {
	env := make([]string, 0, len(base))
	for _, kv := range base {
		name, _, _ := strings.Cut(kv, "=")
		if !slices.Contains(localRepoEnvVars, name) {
			env = append(env, kv)
		}
	}
	return env
}

// waitDelay bounds how long cmd.Wait may block after the context has
// killed git -- see runGit, where the reason it is needed at all is.
const waitDelay = 2 * time.Second

// runGit runs git with the given args in repoDir and returns trimmed
// stdout. On failure it returns an error wrapped with the command and
// repo directory for context. repoDir is the repository asked about,
// whatever the process environment says: see localRepoEnvVars.
func runGit(ctx context.Context, repoDir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = repoDir
	// Stripped once and handed to both: effectiveSSHCommand's own `git
	// config` read has to ask this repository too.
	base := withoutLocalRepoEnv(os.Environ())
	cmd.Env = nonInteractiveEnv(base, effectiveSSHCommand(ctx, base, repoDir))
	// exec.CommandContext kills git when ctx is done, but stdout/stderr
	// are bytes.Buffers, so exec pipes them and cmd.Wait blocks on its
	// copier goroutines until every writer closes -- a grandchild that
	// outlives the kill (an ssh or git-remote-http holding the write end)
	// keeps Wait blocked with it. WaitDelay is what makes the kill
	// actually return. It bounds THIS call, not that grandchild: the kill
	// goes to git alone, and a helper git spawned is orphaned rather than
	// killed.
	cmd.WaitDelay = waitDelay
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s (in %s): %w: %s", strings.Join(args, " "), repoDir, err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}

// nonInteractiveEnv returns base plus the two settings that stop git
// asking a human anything. It is applied in runGit rather than at the one
// call site that reaches the network because a per-call opt-in is the
// shape that rots: no caller of this package should ever prompt.
//
// GIT_TERMINAL_PROMPT=0 is the load-bearing one. git does not ask for
// credentials on the stdin it was given -- it opens /dev/tty and writes
// `Username for '…':` there, which inside the popup is the pty Bubble Tea
// is drawing the form on, so a null stdin buys nothing. BatchMode=yes is
// the same refusal one layer down, for a passphrase-protected ssh key
// with no agent behind it.
//
// ssh is the command to put in batch mode -- already resolved, by
// effectiveSSHCommand, in git's own precedence order; "" means plain ssh.
// Resolving first is not a nicety: GIT_SSH_COMMAND outranks both the
// GIT_SSH variable and core.sshCommand, so setting it unconditionally
// would not merely fail to honour a user's own ssh -- it would silently
// override it, which is a worse bug than the prompt this prevents.
//
// Neither setting stops a configured GIT_ASKPASS/SSH_ASKPASS helper, which
// git still calls and which may be a GUI dialog that never returns; that
// hazard is the caller's deadline's, not this function's.
//
// base is a parameter so a test can supply one instead of mutating the
// process environment; production passes os.Environ(). Building on it is
// mandatory rather than stylistic: cmd.Env = nil means "inherit", so
// assigning a two-element slice would strip PATH and everything else.
func nonInteractiveEnv(base []string, ssh string) []string {
	if strings.TrimSpace(ssh) == "" {
		ssh = "ssh"
	}
	env := make([]string, 0, len(base)+2)
	for _, kv := range base {
		// Dropped rather than shadowed: a duplicate key leaves which one
		// wins up to exec, and the tests assert exactly one of each.
		if strings.HasPrefix(kv, "GIT_TERMINAL_PROMPT=") || strings.HasPrefix(kv, "GIT_SSH_COMMAND=") {
			continue
		}
		env = append(env, kv)
	}
	return append(env,
		"GIT_TERMINAL_PROMPT=0",
		"GIT_SSH_COMMAND="+ssh+" -oBatchMode=yes",
	)
}

// effectiveSSHCommand answers which ssh git would run for repoDir if we
// changed nothing, in git's own order: the GIT_SSH_COMMAND variable, then
// core.sshCommand, then the GIT_SSH variable, then plain ssh. That order is
// git's connect.c at v2.53.0: get_ssh_command() returns GIT_SSH_COMMAND and
// then core.sshcommand, and only when both are unset does git_connect()
// fall back to getenv("GIT_SSH")
// (https://github.com/git/git/blob/v2.53.0/connect.c#L1152-L1163 and
// #L1379-L1391). GIT_SSH ranking above the config was #130's mistake: a
// global GIT_SSH wrapper then overrode a per-repo core.sshCommand, which
// plain git never does. "" is never returned; the caller gets something it
// can append an option to.
//
// GIT_SSH is quoted and the other two are not, and that asymmetry is git's
// rather than a choice here: git treats GIT_SSH as one bare program path
// and never splits it, while GIT_SSH_COMMAND and core.sshCommand are
// shell-parsed. Folding an unquoted GIT_SSH into GIT_SSH_COMMAND would
// split `/opt/my ssh/bin/ssh` into a program and an argument.
//
// The config read is a plain local `git config` -- no network, nothing to
// prompt for -- and is deliberately NOT routed through runGit, which calls
// this: that would recurse. It is skipped only when GIT_SSH_COMMAND is
// set -- a GIT_SSH no longer skips it, because the config outranks it --
// so it is the price of every other case, and that price is not nothing:
// measured here at a median of 19ms (p90 26ms), it roughly doubles the
// wall time of every runGit call. It is paid because the alternative is
// overriding the user's ssh, it is paid on a tea.Cmd goroutine rather than
// the UI thread, and spec §8's debounce window is 150ms -- so it buys
// correctness inside a budget that was already there.
//
// Caveat, stated because it cannot be fixed here: -oBatchMode=yes is
// OpenSSH's spelling, and a non-OpenSSH wrapper such as PuTTY's plink
// rejects -o. herdr-draft installs on Linux and macOS only (the manifest's
// platforms), where plink is not the ssh anyone has, and the blast radius
// if someone does use such a wrapper is one best-effort background fetch:
// FetchPrune is the only call in this package whose git reaches ssh, and
// its failure is already swallowed by design. (Host's own ssh, in host.go,
// is a different case: it runs `ssh` itself rather than through git, so no
// wrapper of the user's is involved, and it spells the same option.)
func effectiveSSHCommand(ctx context.Context, base []string, repoDir string) string {
	var gitSSH string
	for _, kv := range base {
		if v, ok := strings.CutPrefix(kv, "GIT_SSH_COMMAND="); ok && strings.TrimSpace(v) != "" {
			return v
		}
		if v, ok := strings.CutPrefix(kv, "GIT_SSH="); ok && strings.TrimSpace(v) != "" {
			gitSSH = v
		}
	}
	if v := configValue(ctx, base, repoDir, "core.sshCommand"); v != "" {
		return v
	}
	if gitSSH != "" {
		return shellQuote(gitSSH)
	}
	return "ssh"
}

// configValue reads one git config key in repoDir, answering "" for an
// unset key or any failure -- every caller has a usable default, and a
// repoDir that is not a repository at all is an ordinary case here.
func configValue(ctx context.Context, base []string, repoDir, key string) string {
	cmd := exec.CommandContext(ctx, "git", "config", "--get", key)
	cmd.Dir = repoDir
	// "" rather than a resolved command: the whole point of this call is
	// to find that out, and `git config` reaches no ssh of any kind. The
	// repository variables are stripped here too, not only by runGit: a
	// caller handing in a raw environment must still read THIS repository's
	// config, not the one an inherited GIT_DIR names.
	cmd.Env = nonInteractiveEnv(withoutLocalRepoEnv(base), "")
	cmd.WaitDelay = waitDelay
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// shellQuote wraps s so a shell reads it as exactly one word, for the one
// value here that git will shell-parse but was not written to be (see
// effectiveSSHCommand on GIT_SSH).
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// RepoRoot returns the root of the repository containing dir -- the ORIGIN
// repository's root, not a linked worktree's own checkout, so every
// worktree of one repository shares a single per-project memory entry
// (v2 spec §10).
//
// The distinction is the whole point of this function. `rev-parse
// --show-toplevel` names the CHECKOUT: inside ~/repo/.worktrees/feature it
// answers ~/repo/.worktrees/feature, which would give every worktree of one
// repository its own projects.json entry and defeat the feature for exactly
// the users most likely to want it. `--git-common-dir` instead names the
// SHARED .git directory (~/repo/.git from either place), whose parent is
// the origin root.
//
// --git-common-dir has been able to return a relative path ("." inside a
// main worktree's .git, or a relative path from the cwd) for most of its
// life; `--path-format=absolute`, added in git 2.31, is what makes the
// answer usable without knowing what it was relative to. On an older git
// that flag is an error, so this falls back to --show-toplevel: the wrong
// answer for a linked worktree, but a correct and stable one for the main
// checkout, which is better than no memory at all.
//
// A dir that is not a git repository returns ("", nil) -- the caller keys
// on the canonical path instead (pathx.CanonicalKey), which is not a
// failure. A real failure (git missing, an unreadable repository) returns
// an error.
//
// Known limitation, deliberately not handled: a repository whose git
// directory lives outside the working tree (`git init --separate-git-dir`,
// or a GIT_DIR pointing elsewhere) has no "parent of the common dir" that
// names its checkout. Such a repository gets a key derived from the git
// directory's parent instead -- still stable, still shared between that
// repository's worktrees, just not equal to the checkout path.
func RepoRoot(ctx context.Context, dir string) (string, error) {
	if out, err := runGit(ctx, dir, "rev-parse", "--path-format=absolute", "--git-common-dir"); err == nil && out != "" {
		return filepath.Dir(filepath.Clean(out)), nil
	}
	// Either git predates --path-format (< 2.31) or dir is not a
	// repository at all -- repoRootFallback separates the two.
	return repoRootFallback(ctx, dir)
}

// repoRootFallback is RepoRoot's git-older-than-2.31 path, split out so it
// is directly testable: no supported way exists to make a modern git reject
// --path-format, and an untested fallback is a fallback that will be broken
// the day someone needs it.
//
// --show-toplevel is in every git this plugin could run against, and fails
// only for a non-repository -- which is how a missing --path-format is told
// apart from "dir is not a repo". Its answer is the CHECKOUT, so on an old
// git a linked worktree keys separately from its origin; that is the known
// cost of the fallback, and better than no memory at all.
func repoRootFallback(ctx context.Context, dir string) (string, error) {
	top, err := runGit(ctx, dir, "rev-parse", "--show-toplevel")
	if err == nil {
		return filepath.Clean(top), nil
	}
	if !IsGitRepo(dir) {
		return "", nil
	}
	return "", fmt.Errorf("repo root: %w", err)
}

// PrimaryCheckout returns the primary checkout of the repository dir
// belongs to, when dir is inside a LINKED worktree -- a checkout `git
// worktree add` made -- and "" otherwise. herdr refuses a linked checkout as
// the source of a new worktree (linked_worktree_source), so from one the new
// worktree is created from this directory instead (#171).
//
// Linked means the checkout's own git directory is not the common one,
// which is herdr's own test too (herdr:src/workspace/git/discovery.rs at
// v0.9.0). Comparing --show-toplevel against RepoRoot would be cheaper and
// wrong: a primary checkout whose git directory lives elsewhere (`git init
// --separate-git-dir`) differs there as well.
//
// The answer is RepoRoot's rule, the parent of the common git directory,
// used only once that directory is shown to BE the primary checkout: a work
// tree at its own top whose git directory is the common one. RepoRoot's
// answer is a memory key and may name something else. For a
// separate-git-dir repository it is wherever the git directory sits, and
// git itself cannot say where that repository's checkout is. For a bare
// one it is the directory holding the repository, and there is no primary
// checkout at all. Both answer "" rather than hand herdr a directory the user
// never named, which leaves the linked checkout as the source and herdr's
// own refusal of it standing -- no worse than before #171. So does a git
// older than 2.31, which has no --path-format.
//
// A plain directory is ("", nil), as RepoRoot answers ("", nil) for one.
func PrimaryCheckout(ctx context.Context, dir string) (string, error) {
	lane, err := checkoutDirs(ctx, dir)
	if err != nil {
		if !IsGitRepo(dir) {
			return "", nil
		}
		return "", fmt.Errorf("primary checkout: %w", err)
	}
	if lane.gitDir == lane.commonDir {
		return "", nil
	}
	candidate := filepath.Dir(lane.commonDir)
	primary, err := checkoutDirs(ctx, candidate)
	if err != nil || primary.gitDir != lane.commonDir || primary.commonDir != lane.commonDir || primary.top != candidate {
		return "", nil
	}
	return candidate, nil
}

// CommonDir is the git directory every checkout of dir's repository shares
// (`git rev-parse --git-common-dir`), as an absolute cleaned path: the
// repository's own `.git` for a clone and for each worktree `git worktree
// add` made of it, and a submodule's directory under its superproject's
// `.git/modules`. It is "" with no error when dir is not inside a git
// working tree.
//
// It names the repository, which a linked worktree's own path does not:
// what Claude Code records about a worktree session, it records under the
// repository (internal/seattrust).
func CommonDir(ctx context.Context, dir string) (string, error) {
	out, err := runGit(ctx, dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		if !IsGitRepo(dir) {
			return "", nil
		}
		return "", fmt.Errorf("git common dir: %w", err)
	}
	return filepath.Clean(out), nil
}

// MainCheckoutTop is the top of the checkout dir is in, as a real path, when
// that checkout is the repository's own: a clone, or a submodule in its
// superproject. It is "" with no error for a linked worktree and outside a
// git working tree.
//
// It is where Claude Code records what it is told about a session in such a
// checkout, which for a submodule is not the folder CommonDir names
// (internal/seattrust).
func MainCheckoutTop(ctx context.Context, dir string) (string, error) {
	checkout, err := checkoutDirs(ctx, dir)
	if err != nil {
		if !IsGitRepo(dir) {
			return "", nil
		}
		return "", fmt.Errorf("main checkout: %w", err)
	}
	if checkout.gitDir != checkout.commonDir {
		return "", nil
	}
	return checkout.top, nil
}

// GitEntry is a `.git` on the disk, whatever git says of it.
type GitEntry struct {
	// Holder is the folder it is in. Empty for no entry.
	Holder string
	// IsDirectory tells a git directory, or a link to one, from the file a
	// linked worktree or a submodule's checkout has in its place.
	IsDirectory bool
}

// NearestGitEntry is the first `.git` directory or file at or above dir, an
// absolute path, and a zero GitEntry with no error when there is none. It
// asks the disk and not git, so it also finds an entry git does not accept:
// a project folder's bare `.git`, a worktree whose repository is gone, an
// empty `.git`, which git passes over for a repository further up. Claude
// Code goes by the entry in each of those (internal/seattrust).
func NearestGitEntry(dir string) (GitEntry, error) {
	folder := filepath.Clean(dir)
	for {
		entry, err := os.Stat(filepath.Join(folder, ".git"))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return GitEntry{}, fmt.Errorf("git entry: %w", err)
		}
		if err == nil && (entry.IsDir() || entry.Mode().IsRegular()) {
			return GitEntry{Holder: folder, IsDirectory: entry.IsDir()}, nil
		}
		parent := filepath.Dir(folder)
		if parent == folder {
			return GitEntry{}, nil
		}
		folder = parent
	}
}

// gitDirs is what `git rev-parse` says about one checkout: its own git
// directory, the common one, and the top of its work tree.
type gitDirs struct{ gitDir, commonDir, top string }

// checkoutDirs asks git for dir's gitDirs, as absolute cleaned paths. It
// fails outside a work tree, which is what makes a bare repository's
// directory fail PrimaryCheckout's check.
func checkoutDirs(ctx context.Context, dir string) (gitDirs, error) {
	out, err := runGit(ctx, dir, "rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir", "--show-toplevel")
	if err != nil {
		return gitDirs{}, err
	}
	lines := strings.Split(out, "\n")
	if len(lines) != 3 {
		return gitDirs{}, fmt.Errorf("unexpected rev-parse output in %s: %q", dir, out)
	}
	return gitDirs{filepath.Clean(lines[0]), filepath.Clean(lines[1]), filepath.Clean(lines[2])}, nil
}

// ListBranches returns at most limit branch names in repoDir, newest by
// committer date first, each spelled so that git resolves it as written:
// the base picker hands the name to `git worktree add` untranslated, on the
// popup's path and on `create --base`'s alike. A limit of 0 (or negative)
// yields no results.
//
// A branch with a local copy is one row, under its local name -- spec §6
// field 4's "deduped across `origin/`" -- unless the local copy is behind
// origin's (#361). A branch only origin has is offered as origin/<name>
// (#198). It used to be offered by its bare name, with origin/ stripped,
// and that name is no ref in the clone: git 2.53 given it as a worktree's
// start point checks out a new local branch named after it, tracking
// origin's, and the branch the session asked for is never made. Every name
// is git's own %(refname:short), which is the shortest spelling that is
// still unambiguous (`heads/develop` beside a tag called develop), so none
// of them needs a special case downstream.
//
// The exception is a local branch whose upstream is origin's copy of
// itself and which that copy has commits it lacks (behind, or diverged).
// Folded, the list could offer only the local branch, while the worktree
// panel's note said it was behind origin/<name> (#354): the base the note
// pointed at was not on the list. So origin's copy gets a row of its own,
// directly under the local name, and the pair sits where the newer of the
// two sorts, which is where the folded row sat. It is keyed on the branch's
// configured upstream, the ref BaseBehind counts against, so the row is
// there whenever that note names origin/<name>, limit permitting. A branch
// that is current or ahead stays one row: origin's copy would be an older
// start point under the same name.
//
// limit counts rows, so each such pair costs one more of them. A pair that
// does not fit gives its one remaining slot to the local name, which is the
// row the list offered before.
//
// A remote's HEAD is dropped (#148). It is a symref naming the remote's
// default branch, which is listed on its own, and git shortens
// refs/remotes/origin/HEAD to `origin` -- so the old check, of the short
// name against "HEAD", never matched. It is recognised by being a symref,
// not by a name ending in HEAD, because release/HEAD is a branch name git
// allows. Only refs are read (for-each-ref, not `git branch -a`), so a
// detached HEAD's "(HEAD detached at <sha>)" row, which is not one, never
// reaches the list either.
func ListBranches(ctx context.Context, repoDir string, limit int) ([]string, error) {
	// Tab-separated, because the fields after the first two are often
	// empty, and a refname cannot hold a tab. runGit trims the output, which
	// takes a last line's empty trailing fields with it, so each line is
	// padded back out before it is read.
	out, err := runGit(ctx, repoDir, "for-each-ref", "--sort=-committerdate",
		"--format=%(refname)%09%(refname:short)%09%(symref)%09%(objectname)%09%(upstream)",
		"refs/heads", "refs/remotes")
	if err != nil {
		return nil, fmt.Errorf("list branches: %w", err)
	}

	var refs []listedRef
	local := make(map[string]listedRef)  // branch name -> its local copy
	origin := make(map[string]listedRef) // branch name -> origin's copy
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, "\t")
		for len(f) < 5 {
			f = append(f, "")
		}
		if f[0] == "" || f[1] == "" {
			continue
		}
		r := listedRef{full: f[0], short: f[1], symref: f[2] != "", object: f[3], upstream: f[4]}
		if name, ok := strings.CutPrefix(r.full, "refs/heads/"); ok {
			local[name] = r
		} else if name, ok := strings.CutPrefix(r.full, "refs/remotes/origin/"); ok {
			origin[name] = r
		}
		refs = append(refs, r)
	}

	behind, err := behindOrigin(ctx, repoDir, local, origin)
	if err != nil {
		return nil, fmt.Errorf("list branches: %w", err)
	}

	var result []string
	seen := make(map[string]bool)
	add := func(name string) {
		if !seen[name] && len(result) < limit {
			seen[name] = true
			result = append(result, name)
		}
	}
	for _, r := range refs {
		if len(result) >= limit {
			break
		}
		if r.symref && strings.HasPrefix(r.full, "refs/remotes/") {
			continue
		}
		branch, isCopy := branchOf(r.full)
		l, hasLocal := local[branch]
		if !isCopy || !hasLocal {
			add(r.short)
			continue
		}
		// Either copy, met first, places the row: the local name, and
		// origin's directly under it when the local copy is behind.
		add(l.short)
		if behind[branch] {
			add(origin[branch].short)
		}
	}
	return result, nil
}

// listedRef is one line of ListBranches' for-each-ref: a ref's full and
// short names, whether it is a symref, the commit it names, and the full
// name of its upstream ("" for none, and for every remote-tracking ref).
type listedRef struct {
	full, short, object, upstream string
	symref                        bool
}

// branchOf is the branch a ref is a copy of -- <name> for refs/heads/<name>
// and for origin's refs/remotes/origin/<name> -- and false for any other
// ref, another remote's included.
func branchOf(full string) (string, bool) {
	if name, ok := strings.CutPrefix(full, "refs/heads/"); ok {
		return name, true
	}
	return strings.CutPrefix(full, "refs/remotes/origin/")
}

// behindOrigin reports which local branches are behind origin's copy of
// themselves (#361): the upstream is that copy, and it has commits the
// branch lacks -- %(upstream:trackshort)'s "<", or "<>" when the two have
// diverged.
//
// It asks only about a branch whose upstream is origin's copy and which
// names a different commit, and asks nothing at all when there is none,
// which is the common case. %(upstream:trackshort) walks the history
// between a branch and its upstream, for every ref it is asked of, so
// putting it in ListBranches' own query paid that walk for every branch
// with an upstream -- each topic branch tracking origin/main included,
// which this question is never about. Measured in a 5,000-commit repository
// with 300 of those, up to 4,500 commits behind: 12ms for the list without
// the atom, 79ms with it, and a commit-graph made no difference, since a
// count has to visit every commit it counts.
func behindOrigin(ctx context.Context, repoDir string, local, origin map[string]listedRef) (map[string]bool, error) {
	var ask []string
	for name, l := range local {
		if o, ok := origin[name]; ok && l.upstream == o.full && l.object != o.object {
			ask = append(ask, l.full)
		}
	}
	if len(ask) == 0 {
		return nil, nil
	}
	// Full refnames as patterns, which for-each-ref matches literally: git
	// refuses the glob characters in a refname, and a branch cannot exist
	// beside one nested under its own name.
	out, err := runGit(ctx, repoDir, append([]string{"for-each-ref", "--format=%(refname)%09%(upstream:trackshort)"}, ask...)...)
	if err != nil {
		return nil, err
	}
	behind := make(map[string]bool)
	for _, line := range strings.Split(out, "\n") {
		full, track, _ := strings.Cut(line, "\t")
		if name, ok := strings.CutPrefix(full, "refs/heads/"); ok && strings.HasPrefix(track, "<") {
			behind[name] = true
		}
	}
	return behind, nil
}

// BranchExists reports whether name exists as a local branch or as an
// origin remote-tracking branch in repoDir. Note "remote-tracking": it
// reads refs git has already fetched and contacts no remote itself.
func (h Host) BranchExists(ctx context.Context, repoDir, name string) (bool, error) {
	return h.anyRefExists(ctx, repoDir, "refs/heads/"+name, "refs/remotes/origin/"+name)
}

// LocalBranchExists reports whether name exists as a local branch in
// repoDir, and nothing else. BranchExists also counts origin's
// remote-tracking branch, which is the right question before a create --
// the form refuses a name origin already uses -- and the wrong one for
// "did this run make the branch?": when only origin has the name, herdr
// still makes a new local branch from the base (#173).
func (h Host) LocalBranchExists(ctx context.Context, repoDir, name string) (bool, error) {
	return h.anyRefExists(ctx, repoDir, "refs/heads/"+name)
}

// anyRefExists reports whether any of refs exists in repoDir.
//
// Bypasses runGit for the reason IsGitRepo's doc comment sets out, plus
// one of its own: it needs show-ref's exit code 1 ("no such ref")
// separated from a real failure, which is a distinction runGit's single
// wrapped error does not offer its callers.
func anyRefExists(ctx context.Context, repoDir string, refs ...string) (bool, error) {
	for _, ref := range refs {
		cmd := exec.CommandContext(ctx, "git", "show-ref", "--verify", "--quiet", ref)
		cmd.Dir = repoDir
		cmd.Env = withoutLocalRepoEnv(os.Environ())
		err := cmd.Run()
		if err == nil {
			return true, nil
		}
		// show-ref exits 1 when the ref is not found; that is a normal
		// negative result, not a failure worth reporting. Any other exit
		// code (e.g. 128 for "not a git repository") is a real error.
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
			continue
		}
		return false, fmt.Errorf("git show-ref --verify --quiet %s (in %s): %w", ref, repoDir, err)
	}
	return false, nil
}

// CurrentBranch returns the name of the branch checked out in repoDir,
// or "" when HEAD is detached. A detached HEAD is not an error.
func CurrentBranch(ctx context.Context, repoDir string) (string, error) {
	out, err := runGit(ctx, repoDir, "symbolic-ref", "--short", "-q", "HEAD")
	if err != nil {
		// symbolic-ref exits non-zero (without any other failure) when
		// HEAD is detached; that is expected and not an error condition.
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
			return "", nil
		}
		return "", fmt.Errorf("current branch: %w", err)
	}
	return out, nil
}

// FetchPrune runs `git fetch --prune` in repoDir -- spec §6 field 4's
// background "fires once per repo per form-open" refresh of remote-tracking
// branches, ported in spirit from Atrium's own git.FetchBranches
// (app/app_branchsearch.go, on this task's clean list): best-effort, so a
// remoteless or offline repo simply keeps its local view rather than
// failing the caller. Unlike Atrium's FetchBranches (which swallows the
// error itself, returning nothing), FetchPrune returns it so the app layer
// can log it -- see the app package's own doc on why: it wraps the call in
// a tea.Cmd that reports completion regardless of outcome, mirroring
// Atrium's own branchFetchDoneMsg's "completion always re-triggers a
// search" contract, which needs no separate success/failure signal.
func (h Host) FetchPrune(ctx context.Context, repoDir string) error {
	_, err := h.run(ctx, repoDir, "fetch", "--prune")
	if err != nil {
		return fmt.Errorf("fetch --prune: %w", err)
	}
	return nil
}

// ResolveRef resolves ref to a full commit id in repoDir (`git rev-parse
// --verify <ref>^{commit}`). An unknown ref, or a ref naming something
// that is not a commit, is an error rather than an empty result.
//
// The clean gate is its first caller, and the reason it is exact about
// where it asks. Disposable counts inside the worktree, where a base that
// means something per checkout names the worktree itself: an empty one made
// `git rev-list --count ..HEAD`, which git reads as HEAD..HEAD, and HEAD or
// @ is HEAD..HEAD outright -- 0 for every worktree, however many commits it
// carries. So plan resolves every base here first, in the repository the
// worktree was created from, and hands Disposable a commit the worktree can
// actually be ahead of.
func (h Host) ResolveRef(ctx context.Context, repoDir, ref string) (string, error) {
	if strings.TrimSpace(ref) == "" {
		return "", fmt.Errorf("resolve ref: empty ref in %s", repoDir)
	}
	out, err := h.run(ctx, repoDir, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("resolve ref %q: %w", ref, err)
	}
	if out == "" {
		return "", fmt.Errorf("resolve ref %q: no such commit in %s", ref, repoDir)
	}
	return out, nil
}

// Disposable reports whether the worktree at worktreeDir can be safely
// discarded relative to base: it must have no uncommitted changes and
// no commits that base doesn't already have. When ok is false, reason
// explains which check failed.
//
// base must be a full commit id, and anything else is an error rather than
// a count. The count runs inside the worktree, where a ref that means
// something per checkout names the worktree itself: "" became `git rev-list
// --count ..HEAD` (see ResolveRef), and HEAD or @ counted HEAD..HEAD just the
// same, so a worktree carrying work read as having none (#193). No list of
// the spellings that mean something per checkout stays complete -- HEAD~1,
// @{-1}, @{upstream}, ORIG_HEAD, :/text, refs/worktree/... -- so a branch
// name is refused too, though it would count right. Callers resolve their
// base where the worktree was created from, which makes a ref arriving here
// their bug.
//
// baseName is what the user chose, and only words the reason: the count is
// always from base, so a name that has moved since is never counted from.
//
// worktreeDir must be named too: git given no directory answers about
// whichever repository the process is in (#186), which judged a pristine
// primary checkout in place of a worktree holding work.
func (h Host) Disposable(ctx context.Context, worktreeDir, base, baseName string) (ok bool, reason string, err error) {
	if worktreeDir == "" {
		return false, "", errors.New("disposable: no worktree directory to judge")
	}
	if !isCommitID(base) {
		return false, "", fmt.Errorf("disposable: base %q for worktree %s is not a commit id -- resolve it where the worktree was created from", base, worktreeDir)
	}

	status, err := h.run(ctx, worktreeDir, "status", "--porcelain")
	if err != nil {
		return false, "", fmt.Errorf("check worktree status: %w", err)
	}
	if status != "" {
		return false, "worktree has uncommitted changes", nil
	}

	count, err := h.CommitsAhead(ctx, worktreeDir, "HEAD", base)
	if err != nil {
		return false, "", err
	}
	if count != 0 {
		namedBase := h.nameCommit(ctx, worktreeDir, base, baseName)
		return false, fmt.Sprintf("worktree has %d commit(s) not on %s", count, namedBase), nil
	}

	return true, "", nil
}

// minCommitIDDigits is the shortest abbreviation git reads as a commit id.
// Anything shorter is a ref's name, whatever letters it has.
const minCommitIDDigits = 4

// nameCommit is commit for a person to read: the name they chose it by and
// its short id, as in `main (78803a0)`, or the id alone when they chose it by
// its id or by nothing (#206).
//
// The id is git's own abbreviation in dir, so it is long enough to name one
// commit there. If git cannot shorten it, it is given in full: the caller is
// explaining an answer it already has, which this must not turn into an error.
func (h Host) nameCommit(ctx context.Context, dir, commit, name string) string {
	shortID, err := h.run(ctx, dir, "rev-parse", "--short", commit)
	if err != nil || shortID == "" {
		shortID = commit
	}
	isItsID := len(name) >= minCommitIDDigits && strings.HasPrefix(commit, strings.ToLower(name))
	if name == "" || isItsID {
		return shortID
	}
	return name + " (" + shortID + ")"
}

// isCommitID reports whether s is a full commit id as git prints one: 40
// lowercase hex digits, or 64 in a SHA-256 repository.
func isCommitID(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'f') {
			return false
		}
	}
	return true
}

// CommitsAhead counts the commits ref has that base does not -- `git
// rev-list --count base..ref` in repoDir. It is the one statement of
// "commits beyond the base" for the clean gate: Disposable asks it of a
// worktree's HEAD, and plan.Clean asks it again of the branch itself
// before deleting that branch (#173).
//
// Neither side may be empty. git reads `base..` and `..ref` as HEAD, so
// an empty side is an answer about the wrong commit rather than an error --
// the shape ResolveRef's doc comment describes making the gate unfailable.
func (h Host) CommitsAhead(ctx context.Context, repoDir, ref, base string) (int, error) {
	if strings.TrimSpace(ref) == "" || strings.TrimSpace(base) == "" {
		return 0, fmt.Errorf("count commits: empty ref %q or base %q in %s", ref, base, repoDir)
	}
	out, err := h.run(ctx, repoDir, "rev-list", "--count", base+".."+ref)
	if err != nil {
		return 0, fmt.Errorf("count commits on %s not on %s: %w", ref, base, err)
	}
	count, err := strconv.Atoi(out)
	if err != nil {
		return 0, fmt.Errorf("parse rev-list --count output %q: %w", out, err)
	}
	return count, nil
}

// CommitsOnlyOn counts the commits the local branch name holds that nothing
// else does -- no other ref, and no worktree's HEAD: `git rev-list --count
// refs/heads/<name> --not --exclude=refs/heads/<name> --all`. That is
// exactly what deleting the branch would make unreachable, which "ahead of
// the base" (CommitsAhead) only approximates: a commit made after the base
// was counted from is ahead of it and held by nothing else, and a base no
// ref holds any more is not ahead of itself and is held by nothing else
// either.
//
// A checkout with the branch out holds its commits through its own HEAD,
// so this reads 0 for any branch still checked out anywhere. It means
// something once the branch's checkout is gone, which is when plan.Clean
// asks it (#173).
func (h Host) CommitsOnlyOn(ctx context.Context, repoDir, name string) (int, error) {
	ref := "refs/heads/" + name
	out, err := h.run(ctx, repoDir, "rev-list", "--count", ref, "--not", "--exclude="+ref, "--all")
	if err != nil {
		return 0, fmt.Errorf("count commits only %s holds: %w", name, err)
	}
	count, err := strconv.Atoi(out)
	if err != nil {
		return 0, fmt.Errorf("parse rev-list --count output %q: %w", out, err)
	}
	return count, nil
}

// DeleteBranch deletes the local branch name in repoDir, with `git branch
// -D`, and returns the commit it pointed at: `git branch <name> <tip>` is
// the whole way back, and a report that carries it lets anyone take it.
//
// The force is deliberate, and it is the caller's own check that earns it.
// `-d` asks whether the branch is merged into its upstream, or, with no
// upstream, into the HEAD of whichever checkout the command runs in -- so
// it refuses a branch with no commits of its own whenever that checkout
// sits somewhere else: a branch cut from main while the primary checkout
// is on another branch, or one cut from a bare commit (#171). plan.Clean
// asks the question that matters instead, CommitsOnlyOn, before it calls
// this. git's other guard stays: a branch checked out in any worktree is
// still refused.
func (h Host) DeleteBranch(ctx context.Context, repoDir, name string) (tip string, err error) {
	tip, err = h.run(ctx, repoDir, "rev-parse", "--verify", "--quiet", "refs/heads/"+name+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("delete branch %s: %w", name, err)
	}
	if _, err := h.run(ctx, repoDir, "branch", "-D", "--", name); err != nil {
		return "", fmt.Errorf("delete branch %s: %w", name, err)
	}
	return tip, nil
}

// The package-level spellings below are Here's: this machine's clone, as
// every caller had it before Host existed (machine spec §8.2).

// LocalBranchExists is Here.LocalBranchExists.
func LocalBranchExists(ctx context.Context, repoDir, name string) (bool, error) {
	return Here.LocalBranchExists(ctx, repoDir, name)
}

// BranchExists is Here.BranchExists.
func BranchExists(ctx context.Context, repoDir, name string) (bool, error) {
	return Here.BranchExists(ctx, repoDir, name)
}

// ResolveRef is Here.ResolveRef.
func ResolveRef(ctx context.Context, repoDir, ref string) (string, error) {
	return Here.ResolveRef(ctx, repoDir, ref)
}

// Disposable is Here.Disposable.
func Disposable(ctx context.Context, worktreeDir, base, baseName string) (ok bool, reason string, err error) {
	return Here.Disposable(ctx, worktreeDir, base, baseName)
}

// CommitsAhead is Here.CommitsAhead.
func CommitsAhead(ctx context.Context, repoDir, ref, base string) (int, error) {
	return Here.CommitsAhead(ctx, repoDir, ref, base)
}

// CommitsOnlyOn is Here.CommitsOnlyOn.
func CommitsOnlyOn(ctx context.Context, repoDir, name string) (int, error) {
	return Here.CommitsOnlyOn(ctx, repoDir, name)
}

// DeleteBranch is Here.DeleteBranch.
func DeleteBranch(ctx context.Context, repoDir, name string) (tip string, err error) {
	return Here.DeleteBranch(ctx, repoDir, name)
}

// FetchPrune is Here.FetchPrune.
func FetchPrune(ctx context.Context, repoDir string) error {
	return Here.FetchPrune(ctx, repoDir)
}
