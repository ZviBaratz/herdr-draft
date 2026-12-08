package suggest

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ZviBaratz/herdr-draft/internal/pathx"
)

// MapFileName is the map's name in the plugin's config directory (suggest
// spec §5.1). The file is the user's, and herdr-draft only reads it.
const MapFileName = "projects.md"

// maxMapBytes is the largest map that is read. The trial's 33 projects took
// 8.5 KB.
const maxMapBytes = 64 * 1024

// The two headings the map is read by. Text under any other is the user's
// own, and is never sent.
const (
	projectsHeading    = "projects"
	preferencesHeading = "preferences"
)

// byteOrderMark is what some editors put at the start of a UTF-8 file.
const byteOrderMark = string(rune(0xFEFF))

// Map is the user's description of their projects.
type Map struct {
	// IsFound is whether there is a file at all. Without one the list is names
	// only, and a suggestion that names no project says so (suggest spec
	// §9.5).
	IsFound bool
	// Projects is the lines under `## Projects`, in the file's order.
	Projects []MapEntry
	// Preferences is everything under `## Preferences`, as written.
	Preferences string
}

// MapEntry is one project's line.
type MapEntry struct {
	// Path is absolute, with `~` expanded, and otherwise as written.
	// ListProjects makes it canonical.
	Path  string
	About string
}

// LoadMap reads projects.md from configDir. A missing file, or no config
// directory, is a Map with IsFound false and no error. The caller reads it
// each time a suggestion is asked for, so an edit counts from the next one.
func LoadMap(configDir string) (Map, error) {
	if configDir == "" {
		return Map{}, nil
	}
	file, err := os.Open(filepath.Join(configDir, MapFileName))
	if errors.Is(err, fs.ErrNotExist) {
		return Map{}, nil
	}
	if err != nil {
		return Map{}, mapReadError(err)
	}
	defer file.Close()

	// One byte past the limit is enough to know the file is over it.
	text, err := io.ReadAll(io.LimitReader(file, maxMapBytes+1))
	if err != nil {
		return Map{}, mapReadError(err)
	}
	if len(text) > maxMapBytes {
		return Map{}, fmt.Errorf("%s is over %d KiB", MapFileName, maxMapBytes/1024)
	}
	return parseMap(string(text)), nil
}

// mapReadError says why the map could not be read, on a line short enough to
// be drawn: the file's full path is the one part the reader can guess.
func mapReadError(err error) error {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		err = pathErr.Err
	}
	return fmt.Errorf("could not read %s: %w", MapFileName, err)
}

// parseMap reads the map's text. A section runs from its `## ` heading to the
// next heading of that level or above, so a smaller heading inside one
// belongs to it.
func parseMap(text string) Map {
	projectMap := Map{IsFound: true}
	var section string
	var preferences []string
	text = strings.TrimPrefix(text, byteOrderMark)
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, "\r\n")
		if heading, isHeading := sectionHeading(line); isHeading {
			section = heading
			continue
		}
		switch section {
		case projectsHeading:
			if entry, isProject := parseMapEntry(line); isProject {
				projectMap.Projects = append(projectMap.Projects, entry)
			}
		case preferencesHeading:
			preferences = append(preferences, line)
		}
	}
	projectMap.Preferences = strings.TrimSpace(strings.Join(preferences, "\n"))
	return projectMap
}

// sectionHeadingPattern is a Markdown heading of the first or second level, as
// Markdown reads one: up to three spaces before it, and a space or a tab
// after its marks, and any marks that close it left out. Reading it more narrowly would send the notes under a
// heading the user can see.
var sectionHeadingPattern = regexp.MustCompile(`^ {0,3}(##?)(?:[ \t]+(.*?))?(?:[ \t]+#+)?[ \t]*$`)

// sectionHeading is the section line opens, in lower case, if it opens one. A
// title (`# `) opens one with no name this package reads: it ends the section
// before it, so that notes under it are not sent as preferences.
func sectionHeading(line string) (name string, isHeading bool) {
	match := sectionHeadingPattern.FindStringSubmatch(line)
	if match == nil {
		return "", false
	}
	marks, text := match[1], match[2]
	if marks == "#" {
		return "", true
	}
	return strings.ToLower(strings.TrimSpace(text)), true
}

// parseMapEntry reads `- <path>: <text>`. The text may be missing. A line
// whose path is not absolute once `~` is expanded is not a project's.
func parseMapEntry(line string) (entry MapEntry, isProject bool) {
	item, isItem := strings.CutPrefix(line, "- ")
	if !isItem {
		return MapEntry{}, false
	}
	// The space added here lets `- ~/src/scratch:`, with nothing after the
	// colon, read as a path and an empty text.
	path, about, _ := strings.Cut(item+" ", ": ")
	path = pathx.ExpandTilde(strings.TrimSpace(path))
	if !filepath.IsAbs(path) {
		return MapEntry{}, false
	}
	return MapEntry{Path: path, About: strings.TrimSpace(about)}, true
}
