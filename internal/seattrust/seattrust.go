// Package seattrust reads whether a Claude Code account -- a seat -- has
// accepted Claude Code's folder-trust question for the folder a session
// would start in. `herdr-draft create` asks before it makes anything: a
// headless session that meets the question stops at it, with nobody there
// to answer.
//
// It reads and never writes. Trust is a person's answer, given in Claude
// Code itself, and nothing here grants one.
//
// The rule is the one Claude Code documents (code.claude.com/docs/en/permissions,
// "Project allow rules and workspace trust", read on 2026-12-16), checked
// against fourteen accounts' files, the sessions of two weeks on Claude Code
// 2.1.346 to 2.1.348, and what 2.1.348 asked in scratch folders:
//
//   - Each account keeps its answers in `.claude.json` in its config
//     directory, under `projects["<folder>"].hasTrustDialogAccepted`.
//   - In a git repository the question is about the repository: "Claude Code
//     keys the trust on the git repository root". The answer is recorded under
//     the repository's own folder, wherever in it the session starts, and no
//     folder above it counts: a repository nested in a trusted folder "requires its own trust
//     confirmation" (Claude Code's changelog, 2.1.232). Eight sessions started
//     in a repository's subfolder each left their answer at its root. A create
//     at the root of a new repository under a trusted folder stopped at the
//     question, as three worktrees of repositories like it had.
//   - Stricter than Claude Code on purpose: an entry for a folder inside the
//     repository, or for a worktree's own path, is not counted. Claude Code
//     starts there without asking, unless the folder's own settings hold allow
//     rules, when it asks again. In a repository those settings are not read, so
//     counting the entry would pass a session that stops; a refusal makes
//     nothing.
//   - A `.git` entry makes a repository for Claude Code whether or not git
//     accepts it (a project folder around a bare `.git`, a worktree whose
//     repository is gone, an empty `.git` folder inside a repository git
//     accepts): it asks about the folder that holds the entry, as it does about
//     one whose `core.worktree` is another folder.
//   - A git worktree is asked about the repository it belongs to: "it uses the
//     main checkout's root". No account had an entry for a worktree's own path.
//   - A submodule is a repository nested in its superproject, and its two ways
//     in are recorded apart: its own checkout under the checkout's folder, a
//     worktree of it under its git directory (`.git/modules/<name>`). Accounts
//     held either without the other.
//   - Outside a repository a folder is not asked about when its own entry or
//     the entry of a folder above it says yes: the trust "covers any
//     subdirectory of that directory apart from a git repository nested inside
//     it".
//   - With the yes on a folder above, Claude Code asks again when the start
//     folder's own `.claude/settings.json` holds an allow rule or an additional
//     directory, and only the start folder's entry then counts. Not for a deny
//     or ask rule, a hook or any other key, and not for the settings of a
//     folder between. `.claude/settings.local.json` counts only when it or
//     `.claude` is a link (2.1.348, seen in scratch folders; settings.go).
//   - Not followed here: with the yes on a folder above, it also asks again when
//     a `.mcp.json` in the start folder or in any folder above it, be that the
//     trusted one or higher, names a `headersHelper`, whether or not the account
//     approved the server. The start folder's own yes ends that, and in a
//     repository the repository's does (2.1.348, seen in scratch folders).
//   - Folders are real paths. Claude Code starts a session in the real
//     folder and records answers only under real folders: run from a link,
//     it files the session under the link's target, and no entry in the
//     fourteen accounts' files runs through a link. A caller resolves links
//     before asking (internal/create's realStartDir; git resolves them in the
//     directory RecordFolder is given); this package compares paths and never
//     touches the disk.
//
// It imports nothing else from this module.
package seattrust

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
)

// ConfigFileName is the file, in an account's Claude Code config directory,
// that holds its folder-trust answers.
const ConfigFileName = ".claude.json"

// gitDirName is the directory a repository's own checkout keeps its git
// data in, which RecordFolder strips to name the repository.
const gitDirName = ".git"

// Answers is one account's recorded folder-trust answers: the folders it
// said yes for.
type Answers struct {
	acceptedFolders map[string]bool
}

// Question names the folders whose entries settle whether Claude Code asks
// its folder-trust question of a session.
type Question struct {
	// StartDir is the folder the session starts in. Empty when it is not
	// known yet: a worktree that has still to be made. It settles the
	// question only outside a repository.
	StartDir string
	// StartDirGrants says the start folder's own settings hold something a
	// yes for a folder above does not cover (FolderGrants), so that only the
	// start folder's own entry counts. It settles nothing in a repository.
	StartDirGrants bool
	// MainRepository is the folder Claude Code records the repository's
	// answer under, and in a repository the only one this package counts: the
	// top of the repository's own checkout, RecordFolder's answer for a linked
	// worktree, or the folder that holds a `.git` git does not accept. Empty
	// outside a repository.
	MainRepository string
}

// ReadFile reads a whole file, as os.ReadFile does.
type ReadFile func(path string) ([]byte, error)

// configFile is the part of `.claude.json` this package reads. Each
// project's entry stays raw until projectAccepted reads it, so that one odd
// entry cannot make the whole file unreadable.
type configFile struct {
	Projects map[string]json.RawMessage `json:"projects"`
}

// projectEntry is the part of one project's entry this package reads.
type projectEntry struct {
	HasTrustDialogAccepted json.RawMessage `json:"hasTrustDialogAccepted"`
}

// jsonTrue is the one value of hasTrustDialogAccepted read as a yes.
var jsonTrue = []byte("true")

// Read returns the answers of the account whose Claude Code config directory
// is configDir, reading its file through readFile (os.ReadFile in
// production).
//
// A file that cannot be read, or is not the JSON Claude Code writes, is an
// error naming the file and never an empty answer: a caller that cannot read
// a seat cannot say the seat trusts nothing.
func Read(configDir string, readFile ReadFile) (Answers, error) {
	path := filepath.Join(configDir, ConfigFileName)
	data, err := readFile(path)
	if err != nil {
		return Answers{}, fmt.Errorf("reading %s: %w", path, err)
	}
	answers, err := Parse(data)
	if err != nil {
		return Answers{}, fmt.Errorf("reading %s: %w", path, err)
	}
	return answers, nil
}

// Parse returns the answers held in the bytes of a `.claude.json`: empty for
// a file with no projects, and an error for contents that are not a JSON
// object of the shape Claude Code writes.
//
// Only a JSON `true` is a yes. Claude Code writes booleans (none of 373
// entries over fourteen real accounts was anything else), so any other
// value, or an entry that is not an object, is read as no for that folder
// alone: refusing the whole account over one odd entry for some other folder
// would refuse folders its record plainly says yes for.
func Parse(data []byte) (Answers, error) {
	var file configFile
	if err := json.Unmarshal(data, &file); err != nil {
		return Answers{}, fmt.Errorf("not the JSON Claude Code writes: %w", err)
	}
	accepted := make(map[string]bool, len(file.Projects))
	for folder, entry := range file.Projects {
		if projectAccepted(entry) {
			accepted[filepath.Clean(folder)] = true
		}
	}
	return Answers{acceptedFolders: accepted}, nil
}

// projectAccepted reports whether one project's raw entry holds a
// hasTrustDialogAccepted of exactly `true`.
func projectAccepted(entry json.RawMessage) bool {
	var project projectEntry
	if err := json.Unmarshal(entry, &project); err != nil {
		return false
	}
	return bytes.Equal(bytes.TrimSpace(project.HasTrustDialogAccepted), jsonTrue)
}

// Trusts reports whether the account's record is enough for a session for
// question to start without being asked. In a repository that is the main
// repository's own entry and nothing else, which refuses some sessions Claude
// Code would start (the package comment says which and why); outside one, the
// entry of the start folder or, unless its own settings hold grants, of a
// folder above it.
func (a Answers) Trusts(question Question) bool {
	if question.MainRepository != "" {
		return a.acceptedFolders[filepath.Clean(question.MainRepository)]
	}
	switch {
	case question.StartDir == "":
		return false
	case question.StartDirGrants:
		return a.acceptedFolders[filepath.Clean(question.StartDir)]
	}
	return a.acceptedAtOrAbove(question.StartDir)
}

// acceptedAtOrAbove reports whether folder's entry, or that of any folder
// above it, says yes.
func (a Answers) acceptedAtOrAbove(folder string) bool {
	current := filepath.Clean(folder)
	for {
		if a.acceptedFolders[current] {
			return true
		}
		parent := filepath.Dir(current)
		if parent == current {
			return false
		}
		current = parent
	}
}

// RecordFolder is the folder Claude Code records a linked worktree's answer
// under, from the git directory every checkout of the repository shares
// (`git rev-parse --git-common-dir`): the repository's own folder when that
// is its `.git`, and the directory itself otherwise, which is how the answers
// of a submodule's worktrees were seen recorded. Empty for an empty commonDir.
func RecordFolder(commonDir string) string {
	if commonDir == "" {
		return ""
	}
	cleaned := filepath.Clean(commonDir)
	if filepath.Base(cleaned) == gitDirName {
		return filepath.Dir(cleaned)
	}
	return cleaned
}
