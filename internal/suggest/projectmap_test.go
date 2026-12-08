package suggest

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// writeMap writes text as the map of a fresh config directory.
func writeMap(t *testing.T, text string) (configDir string) {
	t.Helper()
	configDir = t.TempDir()
	if err := os.WriteFile(filepath.Join(configDir, MapFileName), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return configDir
}

func TestLoadMap(t *testing.T) {
	const home = "/home/you"
	t.Setenv("HOME", home)
	apiEntry := MapEntry{Path: home + "/src/acme-api", About: "the public REST API; also called: the backend"}
	const apiLine = "- ~/src/acme-api: the public REST API; also called: the backend\n"

	for _, tc := range []struct {
		name, text string
		want       Map
	}{
		{"the two sections", "## Projects\n\n" + apiLine + "- /opt/tools: scripts\n\n## Preferences\n\nSmall fixes: sonnet.\n\nMoney: plan first.\n",
			Map{Projects: []MapEntry{apiEntry, {Path: "/opt/tools", About: "scripts"}}, Preferences: "Small fixes: sonnet.\n\nMoney: plan first."}},
		{"empty", "", Map{}},
		{"unknown headings before, between and after",
			"# My map\n\n- /not/a/project: above every section\n\n## Roots\n\n- ~/src: where the skill looks\n\n## Projects\n" + apiLine +
				"\n## Notes\n- ~/secret: never sent\n\n## Preferences\nsonnet\n\n## More notes\nnever sent\n",
			Map{Projects: []MapEntry{apiEntry}, Preferences: "sonnet"}},
		{"a title ends a section too", "## Preferences\nsonnet\n\n# Private\nnever sent\n", Map{Preferences: "sonnet"}},
		{"headings as Markdown reads them",
			" ##\tpreferences ##\nsonnet\n   ## Private\nnever sent\n## PREFERENCES\nopus\n#\tPrivate\nnever sent\n## preferences\n#hashtag\n##\nnever sent\n",
			Map{Preferences: "sonnet\nopus\n#hashtag"}},
		{"a title named like a section is no section", "# Preferences\nnever sent\n", Map{}},
		{"a smaller heading stays in its section",
			"## Projects\n### Work\n" + apiLine + "## Preferences\n### Models\nsonnet\n",
			Map{Projects: []MapEntry{apiEntry}, Preferences: "### Models\nsonnet"}},
		{"no description", "## Projects\n- /a\n- /b:\n- /c: \n", Map{Projects: []MapEntry{{Path: "/a"}, {Path: "/b"}, {Path: "/c"}}}},
		{"a description with a colon", "## Projects\n- /a: calls http://x: the gateway\n", Map{Projects: []MapEntry{{Path: "/a", About: "calls http://x: the gateway"}}}},
		{"a path with a space and a colon", "## Projects\n- /a b/c:d: notes\n", Map{Projects: []MapEntry{{Path: "/a b/c:d", About: "notes"}}}},
		{"lines that are no project", "## Projects\nSome prose.\n- relative/path: no\n- just a remark\n* /starred: no\n", Map{}},
		{"Windows line endings and a byte order mark", byteOrderMark + "## Projects\r\n- /a: one\r\n## Preferences\r\nsonnet\r\n",
			Map{Projects: []MapEntry{{Path: "/a", About: "one"}}, Preferences: "sonnet"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.want.IsFound = true
			got, err := LoadMap(writeMap(t, tc.text))
			if err != nil {
				t.Fatalf("LoadMap: %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("LoadMap = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestLoadMap_MissingIsNotAnError(t *testing.T) {
	// A map in the working directory must not stand in for a missing config
	// directory: the popup starts in somebody's project.
	t.Chdir(writeMap(t, "## Projects\n- /a: wrong file\n"))
	for name, configDir := range map[string]string{"no file": t.TempDir(), "no config directory": ""} {
		if got, err := LoadMap(configDir); err != nil || !reflect.DeepEqual(got, Map{}) {
			t.Errorf("%s: LoadMap = %+v, %v; want the zero Map", name, got, err)
		}
	}
}

func TestLoadMap_SizeLimit(t *testing.T) {
	const start = "## Preferences\n"
	atTheLimit := start + strings.Repeat("x", maxMapBytes-len(start))
	if got, err := LoadMap(writeMap(t, atTheLimit)); err != nil || !got.IsFound {
		t.Errorf("a map of exactly %d bytes: %v", maxMapBytes, err)
	}
	_, err := LoadMap(writeMap(t, atTheLimit+"x"))
	if err == nil || err.Error() != "projects.md is over 64 KiB" {
		t.Errorf("one byte more: err = %v", err)
	}
}

func TestLoadMap_UnreadableSaysWhy(t *testing.T) {
	configDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(configDir, MapFileName), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := LoadMap(configDir)
	if err == nil || !strings.HasPrefix(err.Error(), "could not read projects.md: ") || strings.Contains(err.Error(), configDir) {
		t.Errorf("LoadMap of a directory: err = %v", err)
	}
}
