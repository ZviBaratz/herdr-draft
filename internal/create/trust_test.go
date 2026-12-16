package create

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ZviBaratz/herdr-draft/internal/clauth"
	"github.com/ZviBaratz/herdr-draft/internal/gitx"
	"github.com/ZviBaratz/herdr-draft/internal/picker"
	"github.com/ZviBaratz/herdr-draft/internal/seattrust"
)

// The project every trust test creates in, and the config key that points
// the check at the fake accounts' directories.
const (
	trustProject      = "/projects/thing"
	trustConfigKey    = "[clauth]\naccount_config_dir = \"/seats/{account}\"\n"
	trustQuestionText = "has not accepted Claude Code's folder-trust question for "
)

// hangLimit ends a fake's hang: far past the deadline a test sets, so a
// question asked without one fails its test in seconds instead of holding the
// whole run to `go test`'s own limit.
const hangLimit = 5 * time.Second

// fakeSeatTrust implements SeatTrustSource from maps: files holds each
// account's .claude.json by path, and a path with no entry does not exist.
type fakeSeatTrust struct {
	t     *testing.T
	files map[string]string
	// errs fails the read of a path with its error.
	errs map[string]error
	// failures fails every call of a method, by the method's name; hangs
	// makes every call of one method block for hangLimit.
	failures map[string]error
	hangs    string
	// commonDirs overrides a directory's git common dir, which is otherwise
	// its own `.git`: a clone's.
	commonDirs map[string]string
	// mainCheckoutTops overrides the top of the main checkout a directory is
	// in, which is otherwise the directory itself, or "" (a linked worktree)
	// for one commonDirs names.
	mainCheckoutTops map[string]string
	// gitEntries is the nearest .git for a directory, which otherwise has
	// none and leaves the question to git.
	gitEntries map[string]gitx.GitEntry
	// isLink names the paths that are links themselves.
	isLink map[string]bool
	// links maps a link's path to the folder it points at; realPathErr
	// fails every resolve with its error.
	links       map[string]string
	realPathErr error
	// forbidden fails the test on any call: the check is not to run.
	forbidden bool
	reads     []string
}

// interrupted is the error a call of method ends with before it answers: the
// one failures gives it, or hangLimit's when the method hangs.
func (f *fakeSeatTrust) interrupted(method string) error {
	if f.hangs == method {
		select {
		case <-f.t.Context().Done():
			return f.t.Context().Err()
		case <-time.After(hangLimit):
			return fmt.Errorf("%s hung for %s and nobody gave up on it", method, hangLimit)
		}
	}
	return f.failures[method]
}

func (f *fakeSeatTrust) ReadFile(path string) ([]byte, error) { return f.read("ReadFile", path) }

func (f *fakeSeatTrust) ReadSettingsFile(path string) ([]byte, error) {
	return f.read("ReadSettingsFile", path)
}

// read is what files and errs say of path, for the method that asks.
func (f *fakeSeatTrust) read(method, path string) ([]byte, error) {
	if f.forbidden {
		f.t.Errorf("the folder-trust check read %s, and it was not to run", path)
	}
	f.reads = append(f.reads, path)
	if err := f.interrupted(method); err != nil {
		return nil, err
	}
	if err, fails := f.errs[path]; fails {
		return nil, err
	}
	file, exists := f.files[path]
	if !exists {
		return nil, fs.ErrNotExist
	}
	return []byte(file), nil
}

func (f *fakeSeatTrust) CommonDir(_ context.Context, dir string) (string, error) {
	if f.forbidden {
		f.t.Errorf("the folder-trust check asked git about %s, and it was not to run", dir)
	}
	if err := f.interrupted("CommonDir"); err != nil {
		return "", err
	}
	if commonDir, set := f.commonDirs[dir]; set {
		return commonDir, nil
	}
	return filepath.Join(dir, ".git"), nil
}

func (f *fakeSeatTrust) MainCheckoutTop(_ context.Context, dir string) (string, error) {
	if f.forbidden {
		f.t.Errorf("the folder-trust check asked git about %s, and it was not to run", dir)
	}
	if err := f.interrupted("MainCheckoutTop"); err != nil {
		return "", err
	}
	if top, set := f.mainCheckoutTops[dir]; set {
		return top, nil
	}
	if _, isLinked := f.commonDirs[dir]; isLinked {
		return "", nil
	}
	return dir, nil
}

func (f *fakeSeatTrust) NearestGitEntry(dir string) (gitx.GitEntry, error) {
	if f.forbidden {
		f.t.Errorf("the folder-trust check looked for a .git above %s, and it was not to run", dir)
	}
	if err := f.interrupted("NearestGitEntry"); err != nil {
		return gitx.GitEntry{}, err
	}
	return f.gitEntries[dir], nil
}

func (f *fakeSeatTrust) IsLink(path string) (bool, error) {
	if f.forbidden {
		f.t.Errorf("the folder-trust check looked at %s, and it was not to run", path)
	}
	if err := f.interrupted("IsLink"); err != nil {
		return false, err
	}
	return f.isLink[path], nil
}

// RealPath resolves the first link that path runs through, or returns path
// cleaned when it runs through none.
func (f *fakeSeatTrust) RealPath(path string) (string, error) {
	if f.forbidden {
		f.t.Errorf("the folder-trust check resolved %s, and it was not to run", path)
	}
	if f.realPathErr != nil {
		return "", f.realPathErr
	}
	cleaned := filepath.Clean(path)
	for link, target := range f.links {
		if rest, under := strings.CutPrefix(cleaned, link); under && (rest == "" || strings.HasPrefix(rest, "/")) {
			return target + rest, nil
		}
	}
	return cleaned, nil
}

// seatFileTrusting is a .claude.json that says yes for each of folders.
func seatFileTrusting(folders ...string) string {
	entries := make([]string, 0, len(folders))
	for _, folder := range folders {
		entries = append(entries, `"`+folder+`": {"hasTrustDialogAccepted": true}`)
	}
	return `{"projects": {` + strings.Join(entries, ", ") + `}}`
}

// trustHarness is a create with the folder-trust check switched on, and
// trustedBy naming the folders each account has said yes for. clauth reports
// exactly those accounts.
func trustHarness(t *testing.T, trustedBy map[string][]string) (*harness, *fakeSeatTrust) {
	t.Helper()
	h := newHarness(t)
	writeConfig(t, h.env.ConfigDir, trustConfigKey)
	seats := &fakeSeatTrust{t: t, files: map[string]string{}}
	var profiles []clauth.Profile
	for account, folders := range trustedBy {
		seats.files["/seats/"+account+"/.claude.json"] = seatFileTrusting(folders...)
		profiles = append(profiles, clauth.Profile{Name: account})
	}
	sort.Slice(profiles, func(i, j int) bool { return profiles[i].Name < profiles[j].Name })
	h.deps.SeatTrust = seats
	h.deps.Clauth = &fakeClauth{status: clauth.Status{Profiles: profiles}}
	return h, seats
}

// wantTrustRefusal fails unless the create refused before making anything,
// with exit 2 and each of wantParts on stderr.
func wantTrustRefusal(t *testing.T, h *harness, code int, wantParts ...string) {
	t.Helper()
	if code != ExitUsage {
		t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitUsage, h.stderr)
	}
	for _, want := range wantParts {
		if !strings.Contains(h.stderr.String(), want) {
			t.Errorf("stderr does not say %q:\n%s", want, h.stderr)
		}
	}
	if h.createdAnything() {
		t.Errorf("a refused create reached herdr: %v", h.runner.calls)
	}
	if h.stdout.Len() != 0 {
		t.Errorf("a refusal printed on stdout: %q", h.stdout)
	}
}

func TestTrust_AnAccountThatTrustsTheFolderCreates(t *testing.T) {
	h, _ := trustHarness(t, map[string][]string{"alpha-1": {trustProject}, "alpha-2": nil})
	if code := h.run("--title", "t", "--account", "alpha-1", "--no-worktree"); code != ExitOK {
		t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitOK, h.stderr)
	}
	if strings.Contains(h.stderr.String(), "folder-trust") {
		t.Errorf("a create that passed the check talked about it:\n%s", h.stderr)
	}
}

func TestTrust_AnAccountThatDoesNotIsRefusedAndTheOthersAreNamed(t *testing.T) {
	h, _ := trustHarness(t, map[string][]string{
		"alpha-1": {"/projects/other"},
		"alpha-2": {trustProject},
		"alpha-3": nil,
		"beta-1":  {trustProject},
	})
	code := h.run("--title", "t", "--account", "alpha-1", "--no-worktree")
	wantTrustRefusal(t, h, code,
		"account alpha-1 "+trustQuestionText+trustProject,
		"nothing was created.",
		"Accounts that have: alpha-2, beta-1; pass one this project may bill with --account.",
		"To give alpha-1 the folder, start a session there from the popup",
	)
	if strings.Contains(h.stderr.String(), "is spent") {
		t.Errorf("a named account spends no pick, and the refusal says one is spent:\n%s", h.stderr)
	}
}

// A repository is asked about itself, whatever the folder above it says: a
// create at the root of a new repository under a trusted folder passed its
// dry run and then stopped at the question with its prompt unsent. Outside a
// repository the same folder above does count.
func TestTrust_AFolderAboveCountsOnlyOutsideARepository(t *testing.T) {
	trustsTheFolderAbove := map[string][]string{"alpha-1": {"/projects"}}
	for name, startForm := range map[string][]string{
		"at the repository's root": {"--no-worktree"},
		"as a dry run":             {"--no-worktree", "--dry-run"},
	} {
		t.Run(name, func(t *testing.T) {
			h, _ := trustHarness(t, trustsTheFolderAbove)
			code := h.run(append([]string{"--title", "t", "--account", "alpha-1"}, startForm...)...)
			wantTrustRefusal(t, h, code, "account alpha-1 "+trustQuestionText+trustProject, "No other account has.")
		})
	}
	t.Run("a plain folder passes", func(t *testing.T) {
		h, _ := trustHarness(t, trustsTheFolderAbove)
		h.git.isRepo, h.git.commits = false, nil
		if code := h.run("--title", "t", "--account", "alpha-1", "--no-worktree"); code != ExitOK {
			t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitOK, h.stderr)
		}
	})
}

func TestTrust_AFolderNoAccountHasSeen(t *testing.T) {
	h, _ := trustHarness(t, map[string][]string{"alpha-1": {"/projects/other"}, "alpha-2": nil})
	code := h.run("--title", "t", "--account", "alpha-1", "--no-worktree")
	wantTrustRefusal(t, h, code, "account alpha-1 "+trustQuestionText+trustProject, "No other account has.")
}

// An account whose file cannot be read is refused with the reason and is
// never taken for one that trusts the folder -- nor for one that does not.
func TestTrust_AnAccountFileThatCannotBeReadRefusesAndSaysWhy(t *testing.T) {
	const accountFile = "/seats/alpha-1/.claude.json"
	for name, tc := range map[string]struct {
		break_     func(seats *fakeSeatTrust)
		wantReason string
	}{
		"no permission": {func(s *fakeSeatTrust) { s.errs = map[string]error{accountFile: fs.ErrPermission} }, "permission denied"},
		"not JSON":      {func(s *fakeSeatTrust) { s.files[accountFile] = "{" }, "not the JSON Claude Code writes"},
		"no file":       {func(s *fakeSeatTrust) { delete(s.files, accountFile) }, "file does not exist"},
	} {
		t.Run(name, func(t *testing.T) {
			h, seats := trustHarness(t, map[string][]string{"alpha-1": {trustProject}, "alpha-2": {trustProject}})
			tc.break_(seats)
			code := h.run("--title", "t", "--account", "alpha-1", "--no-worktree")
			wantTrustRefusal(t, h, code,
				"cannot tell whether account alpha-1 has accepted Claude Code's folder-trust question for "+trustProject,
				accountFile, tc.wantReason, "nothing was created.", "account_config_dir",
			)
			if strings.Contains(h.stderr.String(), "alpha-1 "+trustQuestionText) {
				t.Errorf("an unread account was reported as one that does not trust the folder:\n%s", h.stderr)
			}
		})
	}
}

// Another account that cannot be read is left out of the names and said.
func TestTrust_AnotherAccountThatCannotBeReadIsLeftOutAndSaid(t *testing.T) {
	h, seats := trustHarness(t, map[string][]string{"alpha-1": nil, "alpha-2": {trustProject}, "alpha-3": {trustProject}})
	seats.errs = map[string]error{"/seats/alpha-3/.claude.json": fs.ErrPermission}
	code := h.run("--title", "t", "--account", "alpha-1", "--no-worktree")
	wantTrustRefusal(t, h, code, "Accounts that have: alpha-2; pass one", "Could not read: alpha-3.")
}

// With no account left that both could be read and trusts the folder, the
// refusal does not claim that no other account does.
func TestTrust_ARefusalDoesNotSpeakForAccountsItCouldNotRead(t *testing.T) {
	h, seats := trustHarness(t, map[string][]string{"alpha-1": nil, "alpha-2": {trustProject}})
	seats.errs = map[string]error{"/seats/alpha-2/.claude.json": fs.ErrPermission}
	code := h.run("--title", "t", "--account", "alpha-1", "--no-worktree")
	wantTrustRefusal(t, h, code, "No account that could be read has. Could not read: alpha-2.")
	if strings.Contains(h.stderr.String(), "No other account has") {
		t.Errorf("the refusal speaks for an account it could not read:\n%s", h.stderr)
	}
}

// A question that never answers is the check running out of time, exit 5,
// and not a verdict about the account: a file's, git's and the disk's alike.
func TestTrust_AQuestionThatNeverAnswersIsATimeout(t *testing.T) {
	for _, tc := range []struct {
		method, startForm string
		isPlainFolder     bool
	}{
		{method: "ReadFile", startForm: "--no-worktree"},
		{method: "MainCheckoutTop", startForm: "--no-worktree"},
		{method: "CommonDir", startForm: "--worktree"},
		{method: "NearestGitEntry", startForm: "--no-worktree"},
		{method: "NearestGitEntry", startForm: "--no-worktree", isPlainFolder: true},
		{method: "IsLink", startForm: "--no-worktree", isPlainFolder: true},
		{method: "ReadSettingsFile", startForm: "--no-worktree", isPlainFolder: true},
	} {
		t.Run(fmt.Sprintf("%s, plain folder %t", tc.method, tc.isPlainFolder), func(t *testing.T) {
			h, seats := trustHarness(t, map[string][]string{"alpha-1": {trustProject}})
			if tc.isPlainFolder {
				h.git.isRepo, h.git.commits = false, nil
			}
			seats.hangs = tc.method
			h.deps.CheckDeadline = 20 * time.Millisecond
			code := h.run("--title", "t", "--account", "alpha-1", tc.startForm)
			if code != ExitCheckTimedOut {
				t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitCheckTimedOut, h.stderr)
			}
			if h.createdAnything() {
				t.Errorf("a create whose check timed out reached herdr: %v", h.runner.calls)
			}
		})
	}
}

// A worktree still to be made is asked about the repository it is made
// from, and the folder above that repository does not count: the shape of
// three of the six stops this check exists for.
func TestTrust_ANewWorktreeIsAskedAboutItsRepository(t *testing.T) {
	trustedBy := map[string][]string{
		"trusts-the-repository": {trustProject},
		"trusts-only-above-it":  {"/projects"},
	}
	t.Run("the repository's own yes passes", func(t *testing.T) {
		h, _ := trustHarness(t, trustedBy)
		if code := h.run("--title", "t", "--account", "trusts-the-repository", "--worktree"); code != ExitOK {
			t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitOK, h.stderr)
		}
	})
	t.Run("a yes for the folder above it does not", func(t *testing.T) {
		h, _ := trustHarness(t, trustedBy)
		code := h.run("--title", "t", "--account", "trusts-only-above-it", "--worktree")
		wantTrustRefusal(t, h, code,
			"account trusts-only-above-it "+trustQuestionText+trustProject,
			"Accounts that have: trusts-the-repository;",
		)
	})
}

// A session started in a checkout `git worktree add` made is asked about
// the repository behind it, wherever the checkout sits.
func TestTrust_ASessionInALinkedCheckoutIsAskedAboutItsRepository(t *testing.T) {
	trustedBy := map[string][]string{"trusts-the-repository": {laneRoot}, "trusts-nothing": nil}
	inLaneWithGitDir := func(h *harness, seats *fakeSeatTrust) {
		inLane(h)
		seats.commonDirs = map[string]string{laneDir: filepath.Join(laneRoot, ".git")}
	}
	t.Run("the repository's yes passes", func(t *testing.T) {
		h, seats := trustHarness(t, trustedBy)
		inLaneWithGitDir(h, seats)
		if code := h.run("--title", "t", "--account", "trusts-the-repository", "--no-worktree"); code != ExitOK {
			t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitOK, h.stderr)
		}
	})
	t.Run("no yes refuses, naming the checkout the session starts in", func(t *testing.T) {
		h, seats := trustHarness(t, trustedBy)
		inLaneWithGitDir(h, seats)
		code := h.run("--title", "t", "--account", "trusts-nothing", "--no-worktree")
		wantTrustRefusal(t, h, code,
			"account trusts-nothing "+trustQuestionText+laneDir,
			"Accounts that have: trusts-the-repository;",
		)
	})
}

// A submodule keeps its git directory in its superproject's, and Claude Code
// records the two ways into it apart: its own checkout under that checkout's
// folder, a worktree of it under the git directory.
func TestTrust_ASubmodulesCheckoutAndItsWorktreesAreAskedAboutApart(t *testing.T) {
	const submoduleGitDir = "/projects/.git/modules/thing"
	trustedBy := map[string][]string{
		"trusts-the-checkout":      {trustProject},
		"trusts-the-git-directory": {submoduleGitDir},
	}
	for _, tc := range []struct {
		account, startForm string
		want               int
	}{
		{"trusts-the-checkout", "--no-worktree", ExitOK},
		{"trusts-the-checkout", "--worktree", ExitUsage},
		{"trusts-the-git-directory", "--no-worktree", ExitUsage},
		{"trusts-the-git-directory", "--worktree", ExitOK},
	} {
		t.Run(tc.account+" "+tc.startForm, func(t *testing.T) {
			h, seats := trustHarness(t, trustedBy)
			seats.commonDirs = map[string]string{trustProject: submoduleGitDir}
			seats.mainCheckoutTops = map[string]string{trustProject: trustProject}
			code := h.run("--title", "t", "--account", tc.account, tc.startForm)
			if code != tc.want {
				t.Fatalf("exit = %d, want %d\nstderr: %s", code, tc.want, h.stderr)
			}
			if tc.want == ExitUsage {
				wantTrustRefusal(t, h, code, "account "+tc.account+" has not accepted")
			}
		})
	}
}

// A dry run that passes is a create that will not stop at the question, so
// a dry run refuses what the create would.
func TestTrust_ADryRunRefusesTheSame(t *testing.T) {
	h, _ := trustHarness(t, map[string][]string{"alpha-1": nil, "alpha-2": {trustProject}})
	code := h.run("--title", "t", "--account", "alpha-1", "--no-worktree", "--dry-run", "--json")
	wantTrustRefusal(t, h, code, "account alpha-1 "+trustQuestionText+trustProject, "Accounts that have: alpha-2;")
}

// pickerNaming is a picker whose dry run names one account and whose real
// pick names another.
func pickerNaming(onDryRun, onRealPick string) *fakePicker {
	return &fakePicker{answer: func(opts picker.Options) (picker.Result, error) {
		account := onRealPick
		if opts.DryRun {
			account = onDryRun
		}
		return picker.Result{
			Profile: account, ConfigDir: "/dirs/" + account, Class: picker.ClassEligible,
			Usage: picker.Usage{FiveHour: fptr(10), Weekly: fptr(20)},
		}, nil
	}}
}

func TestTrust_AutoRefusesBeforeAnyPickWhenNoAccountTrustsTheFolder(t *testing.T) {
	h, _ := trustHarness(t, map[string][]string{"alpha-1": nil, "alpha-2": {"/projects/other"}})
	p := pickerNaming("alpha-1", "alpha-1")
	h.deps.Picker = p
	code := h.run("--title", "t", "--account", "auto", "--no-worktree")
	wantTrustRefusal(t, h, code,
		"no account has accepted Claude Code's folder-trust question for "+trustProject,
		"nothing was created, and no pick was made.",
	)
	if len(p.calls) != 0 {
		t.Errorf("the picker was asked %d times for a create no pick could fix", len(p.calls))
	}
}

// The refusal before the pick is only for what no pick could fix. An
// account that could not be read may yet trust the folder, and so may one
// clauth could not list: both go on to the pick, whose own check settles it.
func TestTrust_AutoGoesOnToThePickWhenItCannotRuleEveryAccountOut(t *testing.T) {
	t.Run("an account that cannot be read", func(t *testing.T) {
		h, seats := trustHarness(t, map[string][]string{"alpha-1": nil, "alpha-2": nil})
		seats.errs = map[string]error{"/seats/alpha-2/.claude.json": fs.ErrPermission}
		p := pickerNaming("alpha-2", "alpha-2")
		h.deps.Picker = p
		code := h.run("--title", "t", "--account", "auto", "--no-worktree")
		wantTrustRefusal(t, h, code, "cannot tell whether account alpha-2 has accepted", "pick of alpha-2 is spent.")
		if len(p.calls) != 1 {
			t.Errorf("picker calls = %d, want the one pick", len(p.calls))
		}
	})
	t.Run("accounts clauth cannot list", func(t *testing.T) {
		h, _ := trustHarness(t, map[string][]string{"alpha-1": {trustProject}})
		h.deps.Clauth = &fakeClauth{err: errors.New("status file is gone")}
		h.deps.Picker = pickerNaming("alpha-1", "alpha-1")
		if code := h.run("--title", "t", "--account", "auto", "--no-worktree"); code != ExitOK {
			t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitOK, h.stderr)
		}
	})
}

// With no class the account is known only from the real pick, so the
// refusal owns up to the pick it spent.
func TestTrust_AutoWithoutAClassChecksTheRealPick(t *testing.T) {
	trustedBy := map[string][]string{"alpha-1": nil, "alpha-2": {trustProject}}
	t.Run("an untrusted pick refuses and says the pick is spent", func(t *testing.T) {
		h, _ := trustHarness(t, trustedBy)
		h.deps.Picker = pickerNaming("alpha-1", "alpha-1")
		code := h.run("--title", "t", "--account", "auto", "--no-worktree")
		wantTrustRefusal(t, h, code,
			"account alpha-1 "+trustQuestionText+trustProject,
			"nothing was created, and the account picker's pick of alpha-1 is spent.",
			"Accounts that have: alpha-2;",
		)
	})
	t.Run("a trusted pick creates", func(t *testing.T) {
		h, _ := trustHarness(t, trustedBy)
		h.deps.Picker = pickerNaming("alpha-2", "alpha-2")
		if code := h.run("--title", "t", "--account", "auto", "--no-worktree"); code != ExitOK {
			t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitOK, h.stderr)
		}
	})
	t.Run("a dry run's pick is not spent", func(t *testing.T) {
		h, _ := trustHarness(t, trustedBy)
		h.deps.Picker = pickerNaming("alpha-1", "alpha-1")
		code := h.run("--title", "t", "--account", "auto", "--no-worktree", "--dry-run")
		wantTrustRefusal(t, h, code, "account alpha-1 "+trustQuestionText+trustProject, "nothing was created.")
		if strings.Contains(h.stderr.String(), "is spent") {
			t.Errorf("a dry run spends no pick, and the refusal says one is spent:\n%s", h.stderr)
		}
	})
}

// With a class the picker's dry run names the account first, so an
// untrusted one is refused with nothing spent; the real pick is then
// checked again, because it may name another.
func TestTrust_AutoWithAClassChecksBothPicks(t *testing.T) {
	trustedBy := map[string][]string{"alpha-1": nil, "alpha-2": {trustProject}}
	t.Run("the dry run's account is refused with no pick spent", func(t *testing.T) {
		h, _ := trustHarness(t, trustedBy)
		p := pickerNaming("alpha-1", "alpha-2")
		h.deps.Picker = p
		code := h.run("--title", "t", "--class", "mechanical", "--account", "auto", "--no-worktree")
		wantTrustRefusal(t, h, code, "account alpha-1 "+trustQuestionText+trustProject, "nothing was created.")
		if spent := realPicks(p); len(spent) != 0 {
			t.Errorf("%d real picks were made for a create the dry run already refused", len(spent))
		}
		if strings.Contains(h.stderr.String(), "is spent") {
			t.Errorf("nothing was spent, and the refusal says a pick is:\n%s", h.stderr)
		}
	})
	t.Run("a real pick naming another account is refused as spent", func(t *testing.T) {
		h, _ := trustHarness(t, trustedBy)
		h.deps.Picker = pickerNaming("alpha-2", "alpha-1")
		code := h.run("--title", "t", "--class", "mechanical", "--account", "auto", "--no-worktree")
		wantTrustRefusal(t, h, code,
			"account alpha-1 "+trustQuestionText+trustProject,
			"the account picker's pick of alpha-1 is spent.",
		)
	})
	t.Run("two trusted picks create", func(t *testing.T) {
		h, _ := trustHarness(t, trustedBy)
		h.deps.Picker = pickerNaming("alpha-2", "alpha-2")
		if code := h.run("--title", "t", "--class", "mechanical", "--account", "auto", "--no-worktree"); code != ExitOK {
			t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitOK, h.stderr)
		}
	})
}

// When clauth cannot list the accounts, a refusal still refuses, and says
// why it names nobody.
func TestTrust_ARefusalSaysWhyItNamesNoAccounts(t *testing.T) {
	h, _ := trustHarness(t, map[string][]string{"alpha-1": nil})
	h.deps.Clauth = &fakeClauth{err: errors.New("status file is gone")}
	code := h.run("--title", "t", "--account", "alpha-1", "--no-worktree")
	wantTrustRefusal(t, h, code,
		"account alpha-1 "+trustQuestionText+trustProject,
		"Which accounts have is not known: clauth's status could not be read: status file is gone.",
	)
}

// The creates the check is not for read no account's file at all.
func TestTrust_NoCheckWhereItDoesNotApply(t *testing.T) {
	for name, tc := range map[string]struct {
		config string
		args   []string
	}{
		"the key is not set":          {"", []string{"--account", "alpha-1"}},
		"an agent that is not Claude": {trustConfigKey + "[agents]\nfavorites = [\"claude\", \"codex\"]\n", []string{"--agent", "codex"}},
		"no account is named":         {trustConfigKey, nil},
	} {
		t.Run(name, func(t *testing.T) {
			h, seats := trustHarness(t, map[string][]string{"alpha-1": nil})
			writeConfig(t, h.env.ConfigDir, tc.config)
			seats.forbidden = true
			args := append([]string{"--title", "t", "--no-worktree"}, tc.args...)
			if code := h.run(args...); code != ExitOK {
				t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitOK, h.stderr)
			}
		})
	}
}

// A project reached through a link is judged on its real path, which is the
// folder Claude Code starts in and records answers under (review 18cr, F1).
// The project is a plain folder here: a repository is judged on what git says
// its directory is, which is a real path already (gitx's TestCommonDir
// and TestMainCheckoutTop).
func TestTrust_AProjectReachedThroughALinkIsJudgedOnItsRealPath(t *testing.T) {
	const linkedProject = "/linked/thing"
	trustedBy := map[string][]string{
		"trusts-the-real-folder-above": {"/projects"},
		"trusts-only-the-link":         {"/linked"},
	}
	run := func(t *testing.T, account string) (*harness, int) {
		t.Helper()
		h, seats := trustHarness(t, trustedBy)
		seats.links = map[string]string{"/linked": "/projects"}
		h.git.isRepo, h.git.commits = false, nil
		return h, h.run("--title", "t", "--account", account, "--no-worktree", "--project", linkedProject)
	}
	t.Run("an account that trusts the real folder passes", func(t *testing.T) {
		h, code := run(t, "trusts-the-real-folder-above")
		if code != ExitOK {
			t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitOK, h.stderr)
		}
	})
	t.Run("the .git is looked for at the real folder", func(t *testing.T) {
		h, seats := trustHarness(t, trustedBy)
		seats.links = map[string]string{"/linked": "/projects"}
		seats.gitEntries = map[string]gitx.GitEntry{trustProject: {Holder: trustProject, IsDirectory: true}}
		h.git.isRepo, h.git.commits = false, nil
		code := h.run("--title", "t", "--account", "trusts-the-real-folder-above", "--no-worktree", "--project", linkedProject)
		wantTrustRefusal(t, h, code, trustQuestionText+trustProject)
	})
	t.Run("a yes recorded for the link alone does not, and the refusal names both paths", func(t *testing.T) {
		h, code := run(t, "trusts-only-the-link")
		wantTrustRefusal(t, h, code,
			"account trusts-only-the-link "+trustQuestionText+trustProject+" (the real path of "+linkedProject+")",
			"Accounts that have: trusts-the-real-folder-above;",
		)
	})
	t.Run("a path that cannot be resolved is judged as given", func(t *testing.T) {
		h, seats := trustHarness(t, map[string][]string{"alpha-1": {trustProject}})
		seats.realPathErr = fs.ErrPermission
		if code := h.run("--title", "t", "--account", "alpha-1", "--no-worktree"); code != ExitOK {
			t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitOK, h.stderr)
		}
	})
}

// A question about the folder that fails refuses the create: it never
// switches the check off (review 18cr, F7), and is never passed over for the
// next question, whose answer may be about another folder (review 3j2r, F5).
func TestTrust_AFailedQuestionRefusesAndDoesNotSwitchTheCheckOff(t *testing.T) {
	for _, tc := range []struct {
		method, startForm string
		isPlainFolder     bool
	}{
		{method: "MainCheckoutTop", startForm: "--no-worktree"},
		{method: "CommonDir", startForm: "--worktree"},
		{method: "NearestGitEntry", startForm: "--no-worktree"},
		{method: "NearestGitEntry", startForm: "--no-worktree", isPlainFolder: true},
	} {
		t.Run(fmt.Sprintf("%s, plain folder %t", tc.method, tc.isPlainFolder), func(t *testing.T) {
			h, seats := trustHarness(t, map[string][]string{"alpha-1": {trustProject}})
			if tc.isPlainFolder {
				h.git.isRepo, h.git.commits = false, nil
			}
			seats.failures = map[string]error{tc.method: errors.New("the question exploded")}
			code := h.run("--title", "t", "--account", "alpha-1", tc.startForm)
			wantTrustRefusal(t, h, code,
				"cannot tell which folder Claude Code's folder-trust question is about", "the question exploded")
		})
	}
}

// Claude Code takes a folder that holds a `.git` for a repository whatever
// git says of it, so where git finds none the folder above still does not
// count (review 3j2r, F2). Nor does the repository git finds above the entry,
// when the entry is an empty folder it passes over (the same review, LEFT).
func TestTrust_AGitEntryGitRejectsStillMakesARepository(t *testing.T) {
	const aroundTheProject = "/projects"
	trustedBy := map[string][]string{
		"trusts-the-project":     {trustProject},
		"trusts-only-above-them": {"/", aroundTheProject},
	}
	const isDirectory, isFile = true, false
	for _, tc := range []struct {
		name, account  string
		entry          gitx.GitEntry
		isInRepository bool
		want           int
	}{
		{"its own yes passes", "trusts-the-project", gitx.GitEntry{Holder: trustProject, IsDirectory: isDirectory}, false, ExitOK},
		{"the folder above does not count", "trusts-only-above-them", gitx.GitEntry{Holder: trustProject, IsDirectory: isDirectory}, false, ExitUsage},
		{"nor for a .git file", "trusts-only-above-them", gitx.GitEntry{Holder: trustProject, IsDirectory: isFile}, false, ExitUsage},
		{"below the folder that holds it, that folder's yes passes", "trusts-only-above-them", gitx.GitEntry{Holder: aroundTheProject, IsDirectory: isDirectory}, false, ExitOK},
		{"inside a repository git accepts, its own yes passes", "trusts-the-project", gitx.GitEntry{Holder: trustProject, IsDirectory: isDirectory}, true, ExitOK},
		{"inside a repository git accepts, that repository's yes does not count", "trusts-only-above-them", gitx.GitEntry{Holder: trustProject, IsDirectory: isDirectory}, true, ExitUsage},
		{"a .git file git follows leaves the question to git", "trusts-only-above-them", gitx.GitEntry{Holder: trustProject, IsDirectory: isFile}, true, ExitOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, seats := trustHarness(t, trustedBy)
			if tc.isInRepository {
				seats.mainCheckoutTops = map[string]string{trustProject: aroundTheProject}
			} else {
				h.git.isRepo, h.git.commits = false, nil
			}
			seats.gitEntries = map[string]gitx.GitEntry{trustProject: tc.entry}
			code := h.run("--title", "t", "--account", tc.account, "--no-worktree")
			if code != tc.want {
				t.Fatalf("exit = %d, want %d\nstderr: %s", code, tc.want, h.stderr)
			}
			if tc.want == ExitUsage {
				wantTrustRefusal(t, h, code, "account "+tc.account+" "+trustQuestionText+trustProject)
			}
		})
	}
}

// A new worktree is made from the repository git finds, and is asked about
// that one, whatever `.git` the project folder itself holds.
func TestTrust_ANewWorktreeIsAskedAboutTheRepositoryGitFinds(t *testing.T) {
	h, seats := trustHarness(t, map[string][]string{"alpha-1": {trustProject}})
	another := gitx.GitEntry{Holder: "/another", IsDirectory: true}
	// The worktree's own path is not known yet, so a check that looked would
	// look at "", which on a real disk is the folder create was run from.
	const unknownStartDir = ""
	seats.gitEntries = map[string]gitx.GitEntry{trustProject: another, unknownStartDir: another}
	if code := h.run("--title", "t", "--account", "alpha-1", "--worktree"); code != ExitOK {
		t.Fatalf("exit = %d, want %d\nstderr: %s", code, ExitOK, h.stderr)
	}
}

// The start folder's settings files, and one that grants something.
const (
	trustSettingsDir   = trustProject + "/.claude"
	trustSettings      = trustSettingsDir + "/settings.json"
	trustLocalSettings = trustSettingsDir + "/settings.local.json"
	grantingSettings   = `{"permissions": {"allow": ["Bash(ls:*)"]}}`
)

// Outside a repository a yes for a folder above covers a start folder only
// while the folder's own settings grant nothing: Claude Code asks again about
// one that holds allow rules.
func TestTrust_AFolderThatGrantsSomethingNeedsAYesOfItsOwn(t *testing.T) {
	const whyNotAbove = "A yes for a folder above is not enough, because this folder's own settings hold allow rules"
	trustedBy := map[string][]string{"trusts-above": {"/projects"}, "trusts-the-folder": {trustProject}}
	for _, tc := range []struct {
		name, account string
		settings      map[string]string
		link          string
		inRepository  bool
		want          int
	}{
		{name: "no settings, the yes above covers it", account: "trusts-above", want: ExitOK},
		{
			name: "settings that grant nothing, the yes above covers it", account: "trusts-above",
			settings: map[string]string{trustSettings: `{"permissions": {"deny": ["Bash(rm:*)"]}}`}, want: ExitOK,
		},
		{
			name: "an allow rule, the yes above does not", account: "trusts-above",
			settings: map[string]string{trustSettings: grantingSettings}, want: ExitUsage,
		},
		{
			name: "an allow rule, its own yes does", account: "trusts-the-folder",
			settings: map[string]string{trustSettings: grantingSettings}, want: ExitOK,
		},
		{
			name: "a local allow rule is the user's own", account: "trusts-above",
			settings: map[string]string{trustLocalSettings: grantingSettings}, want: ExitOK,
		},
		{
			name: "a local allow rule behind a linked .claude is not", account: "trusts-above", link: trustSettingsDir,
			settings: map[string]string{trustLocalSettings: grantingSettings}, want: ExitUsage,
		},
		{
			name: "nor is it when the settings beside it grant nothing", account: "trusts-above", link: trustSettingsDir,
			settings: map[string]string{trustSettings: "{}", trustLocalSettings: grantingSettings}, want: ExitUsage,
		},
		{
			name: "an allow rule is not undone by a linked local file that grants nothing", account: "trusts-above", link: trustSettingsDir,
			settings: map[string]string{trustSettings: grantingSettings, trustLocalSettings: "{}"}, want: ExitUsage,
		},
		{
			name: "nor is one that is a link itself", account: "trusts-above", link: trustLocalSettings,
			settings: map[string]string{trustLocalSettings: grantingSettings}, want: ExitUsage,
		},
		{
			name: "in a repository the repository's yes covers its settings", account: "trusts-the-folder",
			settings: map[string]string{trustSettings: grantingSettings}, inRepository: true, want: ExitOK,
		},
		{
			name: "in a repository the settings are not read, so a broken file refuses nothing", account: "trusts-the-folder",
			settings: map[string]string{trustSettings: "{"}, inRepository: true, want: ExitOK,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, seats := trustHarness(t, trustedBy)
			if !tc.inRepository {
				h.git.isRepo, h.git.commits = false, nil
			}
			for path, contents := range tc.settings {
				seats.files[path] = contents
			}
			seats.isLink = map[string]bool{tc.link: true}
			code := h.run("--title", "t", "--account", tc.account, "--no-worktree")
			if tc.want == ExitUsage {
				wantTrustRefusal(t, h, code, "account "+tc.account+" "+trustQuestionText+trustProject, whyNotAbove,
					"Accounts that have: trusts-the-folder;")
				return
			}
			if code != tc.want {
				t.Fatalf("exit = %d, want %d\nstderr: %s", code, tc.want, h.stderr)
			}
		})
	}
	for _, tc := range []struct {
		name         string
		settings     string
		inRepository bool
	}{
		{name: "a refusal for another reason does not give this one", settings: "{}"},
		{name: "nor does one in a repository, where no yes above counts anyway", settings: grantingSettings, inRepository: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, seats := trustHarness(t, map[string][]string{"trusts-nothing": nil})
			if !tc.inRepository {
				h.git.isRepo, h.git.commits = false, nil
			}
			seats.files[trustSettings] = tc.settings
			code := h.run("--title", "t", "--account", "trusts-nothing", "--no-worktree")
			wantTrustRefusal(t, h, code, "account trusts-nothing "+trustQuestionText)
			if strings.Contains(h.stderr.String(), whyNotAbove) {
				t.Errorf("stderr blames settings that are not the reason:\n%s", h.stderr)
			}
		})
	}
	t.Run("auto refuses before any pick, and says the same", func(t *testing.T) {
		h, seats := trustHarness(t, map[string][]string{"trusts-above": {"/projects"}})
		h.git.isRepo, h.git.commits = false, nil
		seats.files[trustSettings] = grantingSettings
		h.deps.Picker = pickerNaming("trusts-above", "trusts-above")
		code := h.run("--title", "t", "--account", "auto", "--no-worktree")
		wantTrustRefusal(t, h, code, "no account has accepted", whyNotAbove, "no pick was made")
	})
}

// Claude Code stops at a settings file it cannot read with a dialog of its
// own, whatever the account said yes for, so the create is refused and names
// the file.
func TestTrust_SettingsThatCannotBeReadRefuse(t *testing.T) {
	for name, tc := range map[string]struct {
		break_     func(seats *fakeSeatTrust)
		wantReason string
	}{
		"not JSON": {func(s *fakeSeatTrust) { s.files[trustSettings] = "{" }, trustSettings + ": not the settings Claude Code reads"},
		"a linked .claude whose second file is broken": {func(s *fakeSeatTrust) {
			s.isLink = map[string]bool{trustSettingsDir: true}
			s.files[trustSettings], s.files[trustLocalSettings] = grantingSettings, "{"
		}, trustLocalSettings + ": not the settings Claude Code reads"},
		"no permission":        {func(s *fakeSeatTrust) { s.errs = map[string]error{trustSettings: fs.ErrPermission} }, "permission denied"},
		"a .claude that fails": {func(s *fakeSeatTrust) { s.failures = map[string]error{"IsLink": errors.New("the disk exploded")} }, "the disk exploded"},
	} {
		t.Run(name, func(t *testing.T) {
			h, seats := trustHarness(t, map[string][]string{"alpha-1": {trustProject}})
			h.git.isRepo, h.git.commits = false, nil
			tc.break_(seats)
			code := h.run("--title", "t", "--account", "alpha-1", "--no-worktree")
			wantTrustRefusal(t, h, code, "cannot tell what the settings of "+trustProject+" grant", tc.wantReason, "nothing was created")
		})
	}
}

// The production source on a real disk: what is a link, what is not there, and
// a `.claude` that is no folder, at which Claude Code stops as at a settings
// file it cannot read.
func TestHostSeatTrust_IsLink(t *testing.T) {
	root := t.TempDir()
	file, link := filepath.Join(root, "file"), filepath.Join(root, "link")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatalf("write %s: %v", file, err)
	}
	if err := os.Symlink("/gone", link); err != nil {
		t.Fatalf("symlink %s: %v", link, err)
	}
	for path, want := range map[string]bool{
		link: true, file: false, root: false,
		filepath.Join(root, "missing"): false,
	} {
		if got, err := (hostSeatTrust{}).IsLink(path); err != nil || got != want {
			t.Errorf("IsLink(%s) = %v, %v; want %v", path, got, err, want)
		}
	}
	if _, err := (hostSeatTrust{}).IsLink(filepath.Join(file, "below-a-file")); err == nil {
		t.Error("IsLink of a path through a file returned no error")
	}
}

// A refusal's advice names a place where Claude Code asks and records the
// answer this check reads. That is the repository and not a start folder
// inside it, and for a submodule's git directory a worktree of it: opened
// there itself, Claude Code records the superproject (review 3j2r, F3).
func TestTrust_ARefusalSaysWhereTheAnswerIsRecorded(t *testing.T) {
	const submoduleGitDir = "/projects/.git/modules/thing"
	for _, tc := range []struct {
		name, startForm  string
		mainCheckoutTops map[string]string
		commonDirs       map[string]string
		want, wantNot    string
	}{
		{
			name: "at the repository's root", startForm: "--no-worktree",
			want: "start a session there from the popup, which waits for the answer, or open Claude Code in it once on that account",
		},
		{
			name: "in a folder of the repository", startForm: "--no-worktree",
			mainCheckoutTops: map[string]string{trustProject: "/projects"},
			want:             "start a session in /projects from the popup, which waits for the answer, or open Claude Code there once on that account",
			wantNot:          "open Claude Code in it",
		},
		{
			name: "in a linked worktree", startForm: "--no-worktree",
			commonDirs: map[string]string{trustProject: "/main/.git"},
			want:       "start a session in /main from the popup",
			wantNot:    "open Claude Code in it",
		},
		{
			name: "a new worktree of a submodule", startForm: "--worktree",
			commonDirs: map[string]string{trustProject: submoduleGitDir},
			want:       "open Claude Code once on that account in a linked worktree of it",
			wantNot:    "open Claude Code in it",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, seats := trustHarness(t, map[string][]string{"alpha-1": nil})
			seats.mainCheckoutTops, seats.commonDirs = tc.mainCheckoutTops, tc.commonDirs
			code := h.run("--title", "t", "--account", "alpha-1", tc.startForm)
			wantTrustRefusal(t, h, code, "To give alpha-1 the folder, ", tc.want)
			if tc.wantNot != "" && strings.Contains(h.stderr.String(), tc.wantNot) {
				t.Errorf("stderr says %q, where no answer this check reads is recorded:\n%s", tc.wantNot, h.stderr)
			}
		})
	}
}

// The accounts a refusal names come out sorted whatever order clauth lists
// them in (review 18cr, F7).
func TestTrust_TheAccountsNamedAreSorted(t *testing.T) {
	h, _ := trustHarness(t, map[string][]string{"alpha-1": nil})
	h.deps.Clauth = &fakeClauth{status: clauth.Status{Profiles: []clauth.Profile{
		{Name: "gamma-1"}, {Name: "alpha-1"}, {Name: "beta-1"},
	}}}
	seats := h.deps.SeatTrust.(*fakeSeatTrust)
	seats.files["/seats/gamma-1/.claude.json"] = seatFileTrusting(trustProject)
	seats.files["/seats/beta-1/.claude.json"] = seatFileTrusting(trustProject)
	code := h.run("--title", "t", "--account", "alpha-1", "--no-worktree")
	wantTrustRefusal(t, h, code, "Accounts that have: beta-1, gamma-1;")
}

// clauth listing no account is not a reading of every account's record, so
// the refusal does not say "No other account has" (review 18cr, F4).
func TestTrust_AnEmptyClauthListIsNotNoOtherAccount(t *testing.T) {
	h, _ := trustHarness(t, map[string][]string{"alpha-1": nil})
	h.deps.Clauth = &fakeClauth{status: clauth.Status{}}
	code := h.run("--title", "t", "--account", "alpha-1", "--no-worktree")
	wantTrustRefusal(t, h, code, "Which accounts have is not known: clauth lists no accounts.")
	if strings.Contains(h.stderr.String(), "No other account has") {
		t.Errorf("the refusal speaks for accounts nobody listed:\n%s", h.stderr)
	}
}

// With clauth switched off, a refusal lists none of clauth's accounts
// (review 18cr, F7).
func TestTrust_WithClauthDisabledARefusalNamesNoAccounts(t *testing.T) {
	h, _ := trustHarness(t, map[string][]string{"alpha-1": nil, "alpha-2": {trustProject}})
	writeConfig(t, h.env.ConfigDir, "[clauth]\nenabled = false\naccount_config_dir = \"/seats/{account}\"\n")
	code := h.run("--title", "t", "--account", "alpha-1", "--no-worktree")
	wantTrustRefusal(t, h, code,
		"account alpha-1 "+trustQuestionText+trustProject,
		"Which accounts have is not known: clauth is not in use.",
	)
	if strings.Contains(h.stderr.String(), "alpha-2") {
		t.Errorf("with clauth disabled the refusal named one of its accounts:\n%s", h.stderr)
	}
}

// A settings file came with the project folder and can be anything, so the
// production source refuses at once what Claude Code does not read either: a
// file that is not a regular one, and one that is too large.
func TestHostSeatTrust_ReadSettingsFile(t *testing.T) {
	root := t.TempDir()
	writeFile := func(name string, size int) string {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.WriteFile(path, bytes.Repeat([]byte(" "), size), 0o600); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
		return path
	}
	linkTo := func(name, target string) string {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.Symlink(target, path); err != nil {
			t.Fatalf("symlink %s: %v", path, err)
		}
		return path
	}
	fifo := filepath.Join(root, "fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatalf("mkfifo %s: %v", fifo, err)
	}
	small := writeFile("small", 1)
	const notRegular, tooLarge = "not a regular file", "larger than"
	for _, tc := range []struct {
		name, path string
		wantSize   int
		wantError  string
	}{
		{name: "a file", path: small, wantSize: 1},
		{name: "a link to a file", path: linkTo("link-to-file", small), wantSize: 1},
		{name: "a file of the largest size", path: writeFile("largest", seattrust.MaxSettingsBytes), wantSize: seattrust.MaxSettingsBytes},
		{name: "a file one byte larger", path: writeFile("too-large", seattrust.MaxSettingsBytes+1), wantError: tooLarge},
		{name: "a link to a device", path: linkTo("link-to-device", os.DevNull), wantError: notRegular},
		{name: "a FIFO nobody writes to", path: fifo, wantError: notRegular},
		{name: "a folder", path: root, wantError: notRegular},
	} {
		t.Run(tc.name, func(t *testing.T) {
			type result struct {
				data []byte
				err  error
			}
			answered := make(chan result, 1)
			go func() {
				data, err := hostSeatTrust{}.ReadSettingsFile(tc.path)
				answered <- result{data, err}
			}()
			var got result
			select {
			case got = <-answered:
			case <-time.After(hangLimit):
				t.Fatalf("no answer within %s", hangLimit)
			}
			if tc.wantError == "" {
				if got.err != nil || len(got.data) != tc.wantSize {
					t.Fatalf("ReadSettingsFile = %d bytes, %v; want %d bytes", len(got.data), got.err, tc.wantSize)
				}
				return
			}
			if got.err == nil || !strings.Contains(got.err.Error(), tc.wantError) || !strings.Contains(got.err.Error(), tc.path) {
				t.Errorf("ReadSettingsFile error = %v, want one that says %q and names %s", got.err, tc.wantError, tc.path)
			}
		})
	}
	for name, path := range map[string]string{
		"no file":           filepath.Join(root, "missing"),
		"a link to nothing": linkTo("link-to-nothing", "/gone"),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := (hostSeatTrust{}).ReadSettingsFile(path); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("ReadSettingsFile error = %v, want fs.ErrNotExist, which is no settings", err)
			}
		})
	}
}
