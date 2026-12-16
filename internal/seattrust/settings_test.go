package seattrust

import (
	"errors"
	"io/fs"
	"slices"
	"testing"
)

// Each row is what Claude Code 2.1.348 did with the settings in a plain folder
// under a trusted one: asked again about the folder, started without asking, or
// stopped at a dialog about the file itself (an error here).
func TestFolderGrants(t *testing.T) {
	for _, tc := range []struct {
		name, settings string
		want, isError  bool
	}{
		{name: "an allow rule", settings: `{"permissions": {"allow": ["Bash(ls:*)"]}}`, want: true},
		{name: "an additional directory", settings: `{"permissions": {"additionalDirectories": ["/tmp"]}}`, want: true},
		{name: "a directory after an empty list of rules", settings: `{"permissions": {"allow": [], "additionalDirectories": ["/tmp"]}}`, want: true},
		{name: "an allow rule after a byte order mark", settings: "\ufeff" + `{"permissions": {"allow": ["Bash(ls:*)"]}}`, want: true},
		{name: "empty lists", settings: `{"permissions": {"allow": [], "additionalDirectories": []}}`},
		{name: "a deny rule", settings: `{"permissions": {"deny": ["Bash(rm:*)"]}}`},
		{name: "an ask rule", settings: `{"permissions": {"ask": ["Bash(rm:*)"]}}`},
		{name: "a permission mode", settings: `{"permissions": {"defaultMode": "acceptEdits"}}`},
		{name: "a hook and an environment", settings: `{"hooks": {"SessionStart": []}, "env": {"FOO": "bar"}}`},
		{name: "the keys in another case", settings: `{"Permissions": {"Allow": ["Bash(ls:*)"]}}`},
		{name: "an allow rule outside permissions", settings: `{"allow": ["Bash(ls:*)"]}`},
		{name: "an empty object", settings: `{}`},
		{name: "an empty file", settings: ``},
		{name: "cut off", settings: `{"permissions": {"allow": ["Bash(ls:*)"]`, isError: true},
		{name: "a comment", settings: "// rules\n" + `{"permissions": {"allow": ["Bash(ls:*)"]}}`, isError: true},
		{name: "allow is not a list", settings: `{"permissions": {"allow": "Bash(ls:*)"}}`, isError: true},
		{name: "an allow rule beside directories that are not a list", settings: `{"permissions": {"allow": ["Bash(ls:*)"], "additionalDirectories": "/tmp"}}`, isError: true},
		{name: "allow is null", settings: `{"permissions": {"allow": null}}`, isError: true},
		{name: "permissions is null", settings: `{"permissions": null}`, isError: true},
		{name: "the whole file is null", settings: " null\n", isError: true},
		{name: "the whole file is a list", settings: `[]`, isError: true},
		{name: "permissions twice, the last without rules", settings: `{"permissions": {"allow": ["Bash(ls:*)"]}, "permissions": {"deny": []}}`},
		{name: "permissions is not an object", settings: `{"permissions": ["Bash(ls:*)"]}`, isError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := FolderGrants([]byte(tc.settings))
			if got != tc.want || (err != nil) != tc.isError {
				t.Errorf("FolderGrants(%s) = %v, %v; want %v, an error %v", tc.settings, got, err, tc.want, tc.isError)
			}
		})
	}
}

// The user's own local settings count only when a link makes them somebody
// else's: the file, or the folder it is in.
func TestSettingsFiles(t *testing.T) {
	const (
		settingsDir = "/board/.claude"
		own         = settingsDir + "/settings.json"
		local       = settingsDir + "/settings.local.json"
	)
	for _, tc := range []struct {
		name, link string
		want       []string
	}{
		{"nothing is a link", "", []string{own}},
		{"the settings file is a link", own, []string{own}},
		{"the folder is a link", settingsDir, []string{own, local}},
		{"the local file is a link", local, []string{own, local}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := SettingsFiles("/board", func(path string) (bool, error) { return path == tc.link, nil })
			if err != nil || !slices.Equal(got, tc.want) {
				t.Errorf("SettingsFiles = %v, %v; want %v", got, err, tc.want)
			}
		})
	}
	for _, failing := range []string{settingsDir, local} {
		_, err := SettingsFiles("/board", func(path string) (bool, error) {
			if path == failing {
				return false, fs.ErrPermission
			}
			return false, nil
		})
		if !errors.Is(err, fs.ErrPermission) {
			t.Errorf("with %s unreadable, SettingsFiles error = %v, want fs.ErrPermission", failing, err)
		}
	}
}
