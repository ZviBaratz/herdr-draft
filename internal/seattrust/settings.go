package seattrust

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
)

// The files, in a folder, whose grants Claude Code asks about again under a
// yes for a folder above. See FolderGrants for what counts as one.
const (
	// settingsDirName is the folder that holds both files.
	settingsDirName = ".claude"
	// settingsFileName always counts.
	settingsFileName = "settings.json"
	// localSettingsFileName is the user's own file and does not count outside
	// a repository, unless it or settingsDirName is a link: Claude Code then
	// takes it for one that came with the folder.
	localSettingsFileName = "settings.local.json"
)

// The keys of a settings file that hold what it grants.
const (
	permissionsKey           = "permissions"
	allowKey                 = "allow"
	additionalDirectoriesKey = "additionalDirectories"
)

// MaxSettingsBytes is the size of the largest settings file Claude Code reads.
// It stops at a larger one as at one it cannot parse (2.1.348).
const MaxSettingsBytes = 2 * 1024 * 1024

// utf8BOM is the byte order mark Claude Code reads past at the start of a
// settings file, and encoding/json does not.
var utf8BOM = []byte("\xef\xbb\xbf")

// SettingsFiles is every file FolderGrants is to be asked about for a session
// that starts in startDir outside a repository. isLink reports whether a path
// is itself a symbolic link; an error of its is returned as it came.
func SettingsFiles(startDir string, isLink func(path string) (bool, error)) ([]string, error) {
	settingsDir := filepath.Join(startDir, settingsDirName)
	localFile := filepath.Join(settingsDir, localSettingsFileName)
	files := []string{filepath.Join(settingsDir, settingsFileName)}
	for _, path := range []string{settingsDir, localFile} {
		linked, err := isLink(path)
		if err != nil {
			return nil, err
		}
		if linked {
			return append(files, localFile), nil
		}
	}
	return files, nil
}

// FolderGrants reports whether the bytes of a settings file hold an allow
// rule or an additional directory: what Claude Code does not take from a
// folder on the yes of a folder above. Deny and ask rules, hooks and every
// other key do not count, since it does not ask about them. An empty file is
// no settings and grants nothing.
//
// Contents that are not JSON, or whose permissions or one of those two lists is
// of the wrong kind, are an error: Claude Code stops at such a file with a
// dialog of its own, so they are no evidence that a session starts. It stops at
// a wrong value elsewhere in the file too, and at a rule it rejects, which
// nothing here looks for.
func FolderGrants(data []byte) (bool, error) {
	text := bytes.TrimSpace(bytes.TrimPrefix(data, utf8BOM))
	if len(text) == 0 {
		return false, nil
	}
	// Maps and not a struct: encoding/json matches a struct's keys whatever
	// their case, and Claude Code does not.
	var settings map[string]json.RawMessage
	if err := unmarshalIfPresent(text, &settings); err != nil {
		return false, fmt.Errorf("not the settings Claude Code reads: %w", err)
	}
	var permissions map[string]json.RawMessage
	if err := unmarshalIfPresent(settings[permissionsKey], &permissions); err != nil {
		return false, fmt.Errorf("not the settings Claude Code reads: %s: %w", permissionsKey, err)
	}
	// Both lists are read before the answer, so that what is wrong with the
	// second is said whatever the first holds.
	holdsGrant := false
	for _, key := range []string{allowKey, additionalDirectoriesKey} {
		var entries []json.RawMessage
		if err := unmarshalIfPresent(permissions[key], &entries); err != nil {
			return false, fmt.Errorf("not the settings Claude Code reads: %s.%s: %w", permissionsKey, key, err)
		}
		if len(entries) > 0 {
			holdsGrant = true
		}
	}
	return holdsGrant, nil
}

// errNullValue is a JSON null, which encoding/json reads as nothing at all and
// Claude Code as a value of the wrong kind.
var errNullValue = errors.New("null is not a value it accepts")

// unmarshalIfPresent decodes raw into target, and leaves target alone for a
// key the file does not hold.
func unmarshalIfPresent(raw json.RawMessage, target any) error {
	switch {
	case raw == nil:
		return nil
	case bytes.Equal(raw, []byte("null")):
		return errNullValue
	}
	return json.Unmarshal(raw, target)
}
