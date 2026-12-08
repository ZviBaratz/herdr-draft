package suggest

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/ZviBaratz/herdr-draft/internal/config"
	"github.com/ZviBaratz/herdr-draft/internal/pathx"
)

// gitLinkName is what git calls its directory in a checkout, and the file
// that stands in for it in a linked worktree.
const gitLinkName = ".git"

// WorktreeResolver finds the repository a linked worktree belongs to.
// gitx.PrimaryCheckout answers it, with its rules: "" for a directory that is
// in no linked worktree.
type WorktreeResolver interface {
	PrimaryCheckout(ctx context.Context, dir string) (string, error)
}

// Sources is where the projects of a question come from (suggest spec §5.2).
type Sources struct {
	Map Map
	// Remembered is projects.json.
	Remembered config.Projects
	// Own is the project of the user's own form.
	Own string
	// OpenSpaces is the repository of every open space.
	OpenSpaces []string
}

// ListProjects is the projects a question offers: every source's, once each
// by canonical path, the map's first and in its own order. A linked worktree
// is listed as its repository, and a directory that does not exist is left
// out, as is one inside a git directory.
//
// It reads the disk, and runs git for each linked worktree. When ctx ends
// first it fails with ErrNoAnswer or the stop, but a call to the disk that is
// already stuck on a stalled mount holds it, so a caller bounds the answer and
// not only the context.
func ListProjects(ctx context.Context, sources Sources, worktrees WorktreeResolver) ([]Project, error) {
	list := projectList{indexByPath: map[string]int{}}
	add := func(path, about string, lastUsed *string) error {
		if err := ctx.Err(); err != nil {
			return contextFailure(err)
		}
		if !isDirectory(path) {
			return nil
		}
		// Asked of the repository and not of path: a linked worktree may be
		// kept under `.git`, and it is listed as its repository.
		repository := ResolvePlace(ctx, path, worktrees).repository()
		if isInGitDirectory(repository) {
			return nil
		}
		list.add(Project{Path: repository, About: about, LastUsed: lastUsed})
		return nil
	}

	for _, entry := range sources.Map.Projects {
		if err := add(entry.Path, entry.About, nil); err != nil {
			return nil, err
		}
	}
	for _, path := range newestFirst(sources.Remembered.Entries) {
		if err := add(path, "", dateOrNil(sources.Remembered.Entries[path].Seen)); err != nil {
			return nil, err
		}
	}
	for _, path := range append([]string{sources.Own}, sources.OpenSpaces...) {
		if err := add(path, "", nil); err != nil {
			return nil, err
		}
	}
	// git answers nothing once ctx has ended, so a worktree resolved then
	// would have been listed as a project of its own.
	if err := ctx.Err(); err != nil {
		return nil, contextFailure(err)
	}
	return list.projects, nil
}

// projectList is a list with one entry per path.
type projectList struct {
	projects    []Project
	indexByPath map[string]int
}

// add puts project on the list, or fills in what an entry for the same path
// did not say. The first description and the first date win.
func (l *projectList) add(project Project) {
	index, isListed := l.indexByPath[project.Path]
	if !isListed {
		l.indexByPath[project.Path] = len(l.projects)
		l.projects = append(l.projects, project)
		return
	}
	listed := &l.projects[index]
	if listed.About == "" {
		listed.About = project.About
	}
	if listed.LastUsed == nil {
		listed.LastUsed = project.LastUsed
	}
}

// ResolvePlace is the Place of path. When git cannot say, the directory
// stands for itself.
//
// git is asked only where it could matter. The nearest `.git` above a
// directory is a file in a linked worktree and a directory in an ordinary
// checkout, and a list of eighty projects would otherwise cost eighty
// processes out of a suggestion's ten seconds.
func ResolvePlace(ctx context.Context, path string, worktrees WorktreeResolver) Place {
	place := Place{Path: pathx.CanonicalKey(path)}
	if !mayBeInLinkedWorktree(place.Path) {
		return place
	}
	primary, err := worktrees.PrimaryCheckout(ctx, place.Path)
	if err != nil || primary == "" {
		return place
	}
	place.LinkedFrom = pathx.CanonicalKey(primary)
	return place
}

// mayBeInLinkedWorktree reports whether the nearest `.git` at or above dir is
// a file. A submodule's is one too, which is why only git can say for sure.
func mayBeInLinkedWorktree(dir string) bool {
	if dir == "" {
		return false
	}
	for {
		info, err := os.Lstat(filepath.Join(dir, gitLinkName))
		if err == nil {
			return info.Mode().IsRegular()
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}

// isInGitDirectory reports whether path is git's own storage. projects.json
// holds such a path for a submodule: its key is the parent of the common git
// directory (gitx.RepoRoot), which is `.git/modules` there.
func isInGitDirectory(path string) bool {
	return slices.Contains(strings.Split(path, string(filepath.Separator)), gitLinkName)
}

// isDirectory reports whether path, with `~` expanded, is a directory that
// exists.
func isDirectory(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(pathx.ExpandTilde(path))
	return err == nil && info.IsDir()
}

// newestFirst is the remembered paths, most recently used first, and by path
// where two are equal, so the list is the same for the same file.
func newestFirst(entries map[string]config.ProjectDefaults) []string {
	paths := make([]string, 0, len(entries))
	for path := range entries {
		paths = append(paths, path)
	}
	sort.Slice(paths, func(i, j int) bool {
		a, b := entries[paths[i]].Seen, entries[paths[j]].Seen
		if a.Equal(b) {
			return paths[i] < paths[j]
		}
		return a.After(b)
	})
	return paths
}

// dateOrNil is when, as the question writes a date, or nil for a time that
// was never recorded.
func dateOrNil(when time.Time) *string {
	if when.IsZero() {
		return nil
	}
	date := when.Format(time.DateOnly)
	return &date
}
