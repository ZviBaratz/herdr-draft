package seattrust

import (
	"errors"
	"io/fs"
	"strings"
	"testing"
)

// seatFile is a seat's .claude.json with the given folders' answers, beside
// the unrelated keys a real one carries.
const seatFile = `{
  "numStartups": 12,
  "projects": {
    "/home/u/Projects": {"hasTrustDialogAccepted": true, "lastCost": 1.5},
    "/home/u/Projects/asked-and-refused": {"hasTrustDialogAccepted": false},
    "/home/u/work/repo": {"hasTrustDialogAccepted": true},
    "/home/u/work/unasked/docs": {"hasTrustDialogAccepted": true},
    "/home/u/work/super/.git/modules/sub": {"hasTrustDialogAccepted": true},
    "/home/u": {"hasTrustDialogAccepted": false},
    "/home/u/no-answer-key": {"lastCost": 2}
  }
}`

func parsed(t *testing.T) Answers {
	t.Helper()
	answers, err := Parse([]byte(seatFile))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return answers
}

func TestTrusts(t *testing.T) {
	answers := parsed(t)
	cases := []struct {
		name     string
		question Question
		want     bool
	}{
		{"the folder's own entry says yes", Question{StartDir: "/home/u/work/repo"}, true},
		{"a folder below a trusted one is not asked", Question{StartDir: "/home/u/Projects/board/2026"}, true},
		{
			"a repository's root below a trusted folder is asked about itself",
			Question{StartDir: "/home/u/Projects/new", MainRepository: "/home/u/Projects/new"}, false,
		},
		{
			"a folder in a repository below a trusted folder is asked about the repository",
			Question{StartDir: "/home/u/Projects/new/docs", MainRepository: "/home/u/Projects/new"}, false,
		},
		{
			"a folder in a trusted repository is not asked",
			Question{StartDir: "/home/u/work/repo/docs", MainRepository: "/home/u/work/repo"}, true,
		},
		{
			"a repository nested in a trusted one is asked about itself",
			Question{StartDir: "/home/u/work/repo/vendor/lib", MainRepository: "/home/u/work/repo/vendor/lib"}, false,
		},
		{"its own no does not undo a yes above it", Question{StartDir: "/home/u/Projects/asked-and-refused"}, true},
		{"an entry that says no", Question{StartDir: "/home/u"}, false},
		{"an entry with no answer", Question{StartDir: "/home/u/no-answer-key"}, false},
		{"a folder never seen", Question{StartDir: "/home/u/elsewhere/new"}, false},
		{"a trailing slash names the same folder", Question{StartDir: "/home/u/work/repo/"}, true},
		{
			"a yes for a folder inside a repository is not counted, stricter than Claude Code on purpose",
			Question{StartDir: "/home/u/work/unasked/docs", MainRepository: "/home/u/work/unasked"}, false,
		},
		{
			"a yes for a worktree's own path is not counted either",
			Question{StartDir: "/home/u/Projects", MainRepository: "/home/u/work/unasked"}, false,
		},
		{"a worktree is asked about its main repository", Question{MainRepository: "/home/u/work/repo"}, true},
		{
			"the folder above a main repository does not count",
			Question{MainRepository: "/home/u/Projects/checks-gate"}, false,
		},
		{
			"a session in a worktree: the main repository's yes is enough",
			Question{StartDir: "/home/u/.herdr/worktrees/repo/lane", MainRepository: "/home/u/work/repo"}, true,
		},
		{
			"a session in a worktree: neither folder trusted",
			Question{StartDir: "/home/u/.herdr/worktrees/x/lane", MainRepository: "/home/u/work/x"}, false,
		},
		{
			"a folder that grants something is asked below a trusted one",
			Question{StartDir: "/home/u/Projects/board", StartDirGrants: true}, false,
		},
		{
			"a folder that grants something and has a yes of its own is not",
			Question{StartDir: "/home/u/work/repo/", StartDirGrants: true}, true,
		},
		{
			"a folder that grants something in a trusted repository is not asked",
			Question{StartDir: "/home/u/work/repo/docs", MainRepository: "/home/u/work/repo", StartDirGrants: true}, true,
		},
		{"nothing to ask about", Question{}, false},
		{"nothing to ask about, whatever it grants", Question{StartDirGrants: true}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := answers.Trusts(tc.question); got != tc.want {
				t.Errorf("Trusts(%+v) = %v, want %v", tc.question, got, tc.want)
			}
		})
	}
}

func TestRecordFolder(t *testing.T) {
	cases := []struct{ name, commonDir, want string }{
		{"a repository's own git directory", "/home/u/work/repo/.git", "/home/u/work/repo"},
		{"a submodule's git directory", "/home/u/work/super/.git/modules/sub", "/home/u/work/super/.git/modules/sub"},
		{"a bare repository", "/srv/git/repo.git", "/srv/git/repo.git"},
		{"not a repository", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := RecordFolder(tc.commonDir); got != tc.want {
				t.Errorf("RecordFolder(%q) = %q, want %q", tc.commonDir, got, tc.want)
			}
		})
	}
}

// A submodule's worktree is recorded under the submodule's git directory,
// which is where RecordFolder points the question.
func TestTrusts_ASubmoduleWorktree(t *testing.T) {
	question := Question{MainRepository: RecordFolder("/home/u/work/super/.git/modules/sub")}
	if !parsed(t).Trusts(question) {
		t.Errorf("Trusts(%+v) = false, want true", question)
	}
}

func TestParse(t *testing.T) {
	t.Run("a file with no projects has no answers", func(t *testing.T) {
		answers, err := Parse([]byte(`{"numStartups": 1}`))
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if answers.Trusts(Question{StartDir: "/anywhere"}) {
			t.Error("a seat with no projects trusts a folder")
		}
	})
	for name, data := range map[string]string{
		"not JSON":           "not json at all",
		"an empty file":      "",
		"cut off mid-write":  `{"projects": {"/home/u": {"hasTrustDialogAcc`,
		"projects not a map": `{"projects": 5}`,
	} {
		t.Run(name+" is an error, never an empty answer", func(t *testing.T) {
			if _, err := Parse([]byte(data)); err == nil {
				t.Error("Parse returned no error")
			}
		})
	}
}

// One odd entry is a no for its own folder and leaves every other answer
// standing (review 18cr, F5): only a JSON true is a yes.
func TestParse_AnOddEntryIsANoForItsFolderAlone(t *testing.T) {
	answers, err := Parse([]byte(`{"projects": {
		"/home/u/clean":  {"hasTrustDialogAccepted": true},
		"/home/u/string": {"hasTrustDialogAccepted": "yes"},
		"/home/u/number": {"hasTrustDialogAccepted": 1},
		"/home/u/null":   {"hasTrustDialogAccepted": null},
		"/home/u/scalar": 7,
		"/home/u/false":  {"hasTrustDialogAccepted": false}
	}}`))
	if err != nil {
		t.Fatalf("Parse: %v, want the clean entry read despite the odd ones", err)
	}
	if !answers.Trusts(Question{StartDir: "/home/u/clean"}) {
		t.Error("an odd entry for another folder spoiled a clean yes")
	}
	for _, folder := range []string{"string", "number", "null", "scalar", "false"} {
		if answers.Trusts(Question{StartDir: "/home/u/" + folder}) {
			t.Errorf("the entry for %s is read as a yes", folder)
		}
	}
}

// A key written with a trailing slash names the same folder (review 18cr, F7).
func TestParse_AKeyWithATrailingSlashMatches(t *testing.T) {
	answers, err := Parse([]byte(`{"projects": {"/home/u/repo/": {"hasTrustDialogAccepted": true}}}`))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !answers.Trusts(Question{MainRepository: "/home/u/repo"}) {
		t.Error("a key with a trailing slash does not match its folder")
	}
}

func TestRead(t *testing.T) {
	t.Run("reads the seat's file from its config directory", func(t *testing.T) {
		var asked string
		answers, err := Read("/seats/alpha", func(path string) ([]byte, error) {
			asked = path
			return []byte(seatFile), nil
		})
		if err != nil {
			t.Fatalf("Read: %v", err)
		}
		if asked != "/seats/alpha/.claude.json" {
			t.Errorf("read %q, want /seats/alpha/.claude.json", asked)
		}
		if !answers.Trusts(Question{StartDir: "/home/u/work/repo"}) {
			t.Error("the answers read do not trust a folder the file says yes for")
		}
	})
	t.Run("a file that cannot be read is an error naming it", func(t *testing.T) {
		_, err := Read("/seats/alpha", func(string) ([]byte, error) { return nil, fs.ErrPermission })
		if !errors.Is(err, fs.ErrPermission) {
			t.Fatalf("Read error = %v, want one wrapping fs.ErrPermission", err)
		}
		if !strings.Contains(err.Error(), "/seats/alpha/.claude.json") {
			t.Errorf("error %q does not name the file", err)
		}
	})
	t.Run("a file that is not JSON is an error naming it", func(t *testing.T) {
		_, err := Read("/seats/alpha", func(string) ([]byte, error) { return []byte("{"), nil })
		if err == nil || !strings.Contains(err.Error(), "/seats/alpha/.claude.json") {
			t.Errorf("Read error = %v, want one naming the file", err)
		}
	})
}
