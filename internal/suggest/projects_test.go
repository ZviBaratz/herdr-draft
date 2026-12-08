package suggest

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/ZviBaratz/herdr-draft/internal/config"
	"github.com/ZviBaratz/herdr-draft/internal/gitx"
)

// fakeWorktrees answers PrimaryCheckout from a table and records the
// questions.
type fakeWorktrees struct {
	primaryOf map[string]string
	err       error
	asked     []string
}

func (f *fakeWorktrees) PrimaryCheckout(_ context.Context, dir string) (string, error) {
	f.asked = append(f.asked, dir)
	return f.primaryOf[dir], f.err
}

// projectTree makes directories under a fresh, symlink-free root.
func projectTree(t *testing.T, names ...string) (root string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if err := os.MkdirAll(filepath.Join(root, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// linkGitDir gives dir the `.git` file of a linked worktree.
func linkGitDir(t *testing.T, dir string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, gitLinkName), []byte("gitdir: elsewhere\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestListProjects is the union of suggest spec §5.2's four sources.
func TestListProjects(t *testing.T) {
	root := projectTree(t, "api/.git/modules", "billing", "older", "tied-a", "tied-b", "never", "own", "space", "worktrees/api-fix/pkg", "kept/.git/worktree")
	at := func(name string) string { return filepath.Join(root, name) }
	linkGitDir(t, at("worktrees/api-fix"))
	linkGitDir(t, at("kept/.git/worktree"))
	if err := os.Symlink(at("billing"), at("billing-link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(at("api"), at("api-link")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(at("a-file"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", root)

	seen := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	worktrees := &fakeWorktrees{primaryOf: map[string]string{
		at("worktrees/api-fix"):     at("api"),
		at("worktrees/api-fix/pkg"): at("api-link"), // git need not spell it canonically
		at("kept/.git/worktree"):    at("kept"),
	}}
	got, err := ListProjects(context.Background(), Sources{
		Map: Map{Projects: []MapEntry{
			{Path: at("billing-link"), About: "invoices"},
			{Path: at("gone"), About: "deleted last week"},
			{Path: at("a-file"), About: "not a directory"},
			{Path: at("worktrees/api-fix"), About: "the API"},
			{Path: at("billing"), About: "a second line for billing"},
		}},
		Remembered: config.Projects{Entries: map[string]config.ProjectDefaults{
			at("older"):   {Seen: seen.AddDate(0, -1, 0)},
			at("api"):     {Seen: seen},
			at("no-more"): {Seen: seen},
			at("tied-b"):  {Seen: seen.AddDate(0, 0, -1)},
			at("tied-a"):  {Seen: seen.AddDate(0, 0, -1)},
			at("never"):   {},
			// What a session in a submodule leaves behind.
			at("api/.git/modules"): {Seen: seen},
		}},
		Own:        at("own"),
		OpenSpaces: []string{at("worktrees/api-fix/pkg"), "", "~/space", at("own"), at("kept/.git/worktree")},
	}, worktrees)
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	want := []Project{
		{Path: at("billing"), About: "invoices"},
		{Path: at("api"), About: "the API", LastUsed: ptr("2026-12-05")},
		{Path: at("tied-a"), LastUsed: ptr("2026-12-04")},
		{Path: at("tied-b"), LastUsed: ptr("2026-12-04")},
		{Path: at("older"), LastUsed: ptr("2026-11-05")},
		{Path: at("never")},
		{Path: at("own")},
		{Path: at("space")},
		{Path: at("kept")},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ListProjects = %+v\nwant %+v", got, want)
	}
	// git is a process each time, so it is asked about the checkouts whose
	// .git is a file and no others.
	if wantAsked := []string{at("worktrees/api-fix"), at("worktrees/api-fix/pkg"), at("kept/.git/worktree")}; !reflect.DeepEqual(worktrees.asked, wantAsked) {
		t.Errorf("git was asked about %v, want %v", worktrees.asked, wantAsked)
	}
}

// cancellingWorktrees ends the context while git is being asked, as a spent
// limit does.
type cancellingWorktrees struct{ cancel context.CancelFunc }

func (c cancellingWorktrees) PrimaryCheckout(ctx context.Context, _ string) (string, error) {
	c.cancel()
	return "", ctx.Err()
}

func TestListProjects_StopsWithItsContext(t *testing.T) {
	root := projectTree(t, "worktree")
	dir := filepath.Join(root, "worktree")
	linkGitDir(t, dir)

	ctx, cancel := context.WithCancel(context.Background())
	if got, err := ListProjects(ctx, Sources{Own: dir}, cancellingWorktrees{cancel}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled during the last project: ListProjects = %v, %v; want the context's error", got, err)
	}
	spent, cancelSpent := context.WithDeadline(context.Background(), time.Now())
	defer cancelSpent()
	if _, err := ListProjects(spent, Sources{Own: dir}, &fakeWorktrees{}); !errors.Is(err, ErrNoAnswer) {
		t.Errorf("out of time: err = %v, want ErrNoAnswer", err)
	}
	worktrees := &fakeWorktrees{}
	if _, err := ListProjects(ctx, Sources{Own: dir}, worktrees); !errors.Is(err, context.Canceled) || worktrees.asked != nil {
		t.Errorf("already cancelled: err = %v, git asked about %v", err, worktrees.asked)
	}
}

func TestResolvePlace_StandsForItselfWhenGitCannotSay(t *testing.T) {
	dir := filepath.Join(projectTree(t, "checkout"), "checkout")
	linkGitDir(t, dir)
	for name, worktrees := range map[string]*fakeWorktrees{
		"an error":                         {err: errors.New("git is missing")},
		"no primary checkout, a submodule": {},
	} {
		if got := ResolvePlace(context.Background(), dir, worktrees); got != (Place{Path: dir}) {
			t.Errorf("%s: ResolvePlace = %+v, want the directory itself", name, got)
		}
	}
}

type realGit struct{}

func (realGit) PrimaryCheckout(ctx context.Context, dir string) (string, error) {
	return gitx.PrimaryCheckout(ctx, dir)
}

// TestResolvePlace_RealWorktree checks the `.git` shortcut against git itself:
// a worktree git made is found, and its repository is not one.
func TestResolvePlace_RealWorktree(t *testing.T) {
	root := projectTree(t, "repo")
	repo, worktree := filepath.Join(root, "repo"), filepath.Join(root, "worktree")
	for _, args := range [][]string{
		{"init", "-q"},
		{"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "--no-verify", "-m", "x"},
		{"worktree", "add", "-q", worktree},
	} {
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		// Only what git needs: an inherited GIT_DIR would point these at the
		// repository the tests are run from.
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + root, "GIT_CONFIG_GLOBAL=" + os.DevNull}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if got := ResolvePlace(context.Background(), worktree, realGit{}); got != (Place{Path: worktree, LinkedFrom: repo}) {
		t.Errorf("the worktree: ResolvePlace = %+v", got)
	}
	if got := ResolvePlace(context.Background(), repo, realGit{}); got != (Place{Path: repo}) {
		t.Errorf("the repository: ResolvePlace = %+v", got)
	}
}
