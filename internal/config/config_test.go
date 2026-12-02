package config

import (
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/ZviBaratz/herdr-draft/internal/gitx"
)

// fullConfigTOML is the spec §12 example config, reproduced verbatim
// (including its commented-out `api_key` and `[palette]` keys) so this test
// proves the package parses the exact documented fixture, not a paraphrase
// of it.
const fullConfigTOML = `branch_prefix = "zvi/"          # default: lowercased $USER + "/"
default_worktree = true          # for git targets
default_placement = "new-space"  # when worktree is off

[linear]
api_key_cmd = ["pass", "show", "linear-api-key"]
# api_key = "lin_api_..."       # discouraged; file perms checked (0600)
prompt_template = ""             # empty = built-in default (§10)

[clauth]
enabled = true                   # auto-detected if omitted
default = "active"               # or a profile name

[agents]
favorites = ["claude", "codex"]
default = "claude"

[agents.extra_args]
claude = []
codex = []

[timeouts]
detection_ms = 30000
prompt_wait_ms = 120000
trust_wait_ms = 300000

[worktree]
trust_repository = true          # --trust-repository on worktree create

[palette]  # optional escape hatch when herdr theme detection is wrong (§7)
# accent = "#89b4fa"
# panel_bg = "#1e1e2e"
`

func boolPtr(b bool) *bool { return &b }

func defaultBranchPrefixForTest(t *testing.T) string {
	t.Helper()
	u, err := user.Current()
	if err != nil {
		t.Fatalf("user.Current: %v", err)
	}
	prefix := strings.ToLower(u.Username) + "/"
	// Mirrors defaultBranchPrefix's own guard: a username that can't make a
	// valid ref prefix (a Windows "DOMAIN\user") falls all the way back.
	// A no-op for any ordinary username, including one with "." or "-".
	if gitx.ValidateBranchPrefix(prefix) != nil {
		return "user/"
	}
	return prefix
}

// writeConfig writes a config.toml containing exactly one branch_prefix key
// set to prefix, rendered as a TOML basic string. Several of the rejected
// shapes contain a control character that cannot appear literally in a TOML
// file, so the escaping is done here rather than in each fixture.
func writeConfig(t *testing.T, prefix string) string {
	t.Helper()
	dir := t.TempDir()
	body := "branch_prefix = " + tomlBasicString(prefix) + "\n"
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(body), 0o600); err != nil {
		t.Fatalf("write config.toml: %v", err)
	}
	return dir
}

// tomlBasicString renders s as a TOML basic string, escaping the quote, the
// backslash, and every control character (TOML forbids those literally, but
// accepts them as \uXXXX).
func tomlBasicString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, "\\u%04X", r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// TestLoad_InvalidBranchPrefix_FallsBackWithAReason is the degrade path for
// issue #13: branch_prefix is prepended raw by gitx.BranchSlug and the
// result reaches `herdr worktree create --branch <value>` as an argv
// element, which herdr passes on to `git worktree add -b` and from there to
// a `git branch` child that reads a "-"-leading value as an option. A bad
// value is a typo in the user's own file, though, so it degrades -- the
// built-in default takes over and the reason rides along on
// BranchPrefixWarning -- rather than refusing startup.
//
// One case per rule; gitx.ValidateBranchPrefix's own test covers the rules
// exhaustively. What is pinned here is the fallback and the reason, and in
// particular that the reason names BOTH the value that was thrown away and
// the one now in force: "your branch_prefix is not being used" is not
// actionable without saying which value replaced it.
func TestLoad_InvalidBranchPrefix_FallsBackWithAReason(t *testing.T) {
	def := defaultBranchPrefixForTest(t)

	cases := []struct{ name, prefix, wantReason string }{
		{"leading dash", "-zvi/", `starts with "-"`},
		{"leading dash that is a real flag", "--focus/", `starts with "-"`},
		{"NUL", "zvi\x00/", "control character"},
		{"tab", "zvi\t/", "control character"},
		{"DEL", "zvi\x7f/", "control character"},
		{"space", "zvi x/", "contains a space"},
		{"tilde", "zvi~/", "git forbids"},
		{"colon", "zvi:/", "git forbids"},
		{"asterisk", "zvi*/", "git forbids"},
		{"backslash", "DOMAIN\\zvi/", "git forbids"},
		{"double dot", "zvi../", `contains ".."`},
		{"reflog syntax", "zvi@{0}/", `contains "@{"`},
		{"leading slash", "/zvi/", "empty path component"},
		{"double slash", "zvi//x/", "empty path component"},
		{"hidden component", ".git/", `begins with "."`},
		{"lock component", "zvi.lock/", `ends with ".lock"`},
		{"lock trailing partial component", "zvi/x.lock", `ends with ".lock"`},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg, err := Load(writeConfig(t, c.prefix))
			if err != nil {
				t.Fatalf("Load: %v, want no error -- a bad branch_prefix must never refuse startup", err)
			}
			if cfg.BranchPrefix != def {
				t.Errorf("BranchPrefix = %q, want the built-in default %q", cfg.BranchPrefix, def)
			}
			if cfg.BranchPrefixWarning == "" {
				t.Fatalf("BranchPrefixWarning is empty, want the reason %q was rejected", c.prefix)
			}
			if !strings.Contains(cfg.BranchPrefixWarning, c.wantReason) {
				t.Errorf("BranchPrefixWarning = %q, want it to mention %q",
					cfg.BranchPrefixWarning, c.wantReason)
			}
			if !strings.Contains(cfg.BranchPrefixWarning, fmt.Sprintf("%q", c.prefix)) {
				t.Errorf("BranchPrefixWarning = %q, want it to quote the rejected value %q",
					cfg.BranchPrefixWarning, c.prefix)
			}
			if !strings.Contains(cfg.BranchPrefixWarning, fmt.Sprintf("%q", def)) {
				t.Errorf("BranchPrefixWarning = %q, want it to name the replacement %q",
					cfg.BranchPrefixWarning, def)
			}
		})
	}
}

// TestLoad_ValidBranchPrefix_Unchanged pins that validation is a filter, not
// a normalizer: an acceptable prefix reaches BranchPrefix byte-for-byte and
// leaves no warning behind. The default's own shape is first, and the two
// after it are the usernames most likely to be mistaken for ref-illegal.
func TestLoad_ValidBranchPrefix_Unchanged(t *testing.T) {
	prefixes := []string{
		defaultBranchPrefixForTest(t),
		"zvi/",
		"first.last/",
		"first-last/",
		"j.doe-2/",
		"team/zvi/",
		"wip-",
	}
	for _, p := range prefixes {
		t.Run(p, func(t *testing.T) {
			cfg, err := Load(writeConfig(t, p))
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.BranchPrefix != p {
				t.Errorf("BranchPrefix = %q, want %q unchanged", cfg.BranchPrefix, p)
			}
			if cfg.BranchPrefixWarning != "" {
				t.Errorf("BranchPrefixWarning = %q, want empty for a valid prefix", cfg.BranchPrefixWarning)
			}
		})
	}
}

// TestLoad_EmptyBranchPrefix_MeansNoPrefix pins the one shape that could
// plausibly have gone either way. An empty branch_prefix stays empty: the
// key being ABSENT is what selects the username default (defaults() fills
// it in before the decode), so an explicit "" is the only way to ask for an
// unprefixed branch, and quietly turning it back into the default would
// take away a legal configuration. It is also not a hazard -- gitx.
// BranchSlug's own "no prefix" case yields a bare sanitized slug, which is
// a legal one-level branch name.
func TestLoad_EmptyBranchPrefix_MeansNoPrefix(t *testing.T) {
	cfg, err := Load(writeConfig(t, ""))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.BranchPrefix != "" {
		t.Errorf("BranchPrefix = %q, want %q -- an explicit empty prefix means no prefix", cfg.BranchPrefix, "")
	}
	if cfg.BranchPrefixWarning != "" {
		t.Errorf("BranchPrefixWarning = %q, want empty", cfg.BranchPrefixWarning)
	}
}

// TestDefaultBranchPrefix_IsItselfValid closes the loop: the value Load
// falls back TO must pass the same validation the file's value must pass,
// or an unusable OS username would leave the plugin with a broken prefix
// and no remaining fallback.
func TestDefaultBranchPrefix_IsItselfValid(t *testing.T) {
	if err := gitx.ValidateBranchPrefix(defaultBranchPrefix()); err != nil {
		t.Errorf("defaultBranchPrefix() = %q, which is not a valid prefix: %v", defaultBranchPrefix(), err)
	}
	if err := gitx.ValidateBranchPrefix(fallbackBranchPrefix); err != nil {
		t.Errorf("fallbackBranchPrefix = %q, which is not a valid prefix: %v", fallbackBranchPrefix, err)
	}
}

func TestLoad_MissingFile_Defaults(t *testing.T) {
	dir := t.TempDir()

	cfg, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	wantPrefix := defaultBranchPrefixForTest(t)
	if cfg.BranchPrefix != wantPrefix {
		t.Errorf("BranchPrefix = %q, want %q", cfg.BranchPrefix, wantPrefix)
	}
	if !cfg.DefaultWorktree {
		t.Errorf("DefaultWorktree = false, want true")
	}
	if cfg.DefaultPlacement != "new-space" {
		t.Errorf("DefaultPlacement = %q, want %q", cfg.DefaultPlacement, "new-space")
	}
	if !reflect.DeepEqual(cfg.Agents.Favorites, []string{"claude"}) {
		t.Errorf("Agents.Favorites = %v, want [claude]", cfg.Agents.Favorites)
	}
	if cfg.Timeouts.DetectionMS != 30000 {
		t.Errorf("Timeouts.DetectionMS = %d, want 30000", cfg.Timeouts.DetectionMS)
	}
	if cfg.Timeouts.PromptWaitMS != 120000 {
		t.Errorf("Timeouts.PromptWaitMS = %d, want 120000", cfg.Timeouts.PromptWaitMS)
	}
	if cfg.Timeouts.TrustWaitMS != 300000 {
		t.Errorf("Timeouts.TrustWaitMS = %d, want 300000 -- five minutes for a person to read a security prompt", cfg.Timeouts.TrustWaitMS)
	}
}

func TestLoad_FullConfig_ParsesEveryField(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte(fullConfigTOML), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	cfg, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.BranchPrefix != "zvi/" {
		t.Errorf("BranchPrefix = %q, want %q", cfg.BranchPrefix, "zvi/")
	}
	if !cfg.DefaultWorktree {
		t.Errorf("DefaultWorktree = false, want true")
	}
	if cfg.DefaultPlacement != "new-space" {
		t.Errorf("DefaultPlacement = %q, want %q", cfg.DefaultPlacement, "new-space")
	}

	if !reflect.DeepEqual(cfg.Linear.APIKeyCmd, []string{"pass", "show", "linear-api-key"}) {
		t.Errorf("Linear.APIKeyCmd = %v, want [pass show linear-api-key]", cfg.Linear.APIKeyCmd)
	}
	if cfg.Linear.APIKey != "" {
		t.Errorf("Linear.APIKey = %q, want empty (commented out in fixture)", cfg.Linear.APIKey)
	}
	if cfg.Linear.PromptTemplate != "" {
		t.Errorf("Linear.PromptTemplate = %q, want empty", cfg.Linear.PromptTemplate)
	}

	if cfg.Clauth.Enabled == nil || !*cfg.Clauth.Enabled {
		t.Errorf("Clauth.Enabled = %v, want *true", cfg.Clauth.Enabled)
	}

	if cfg.Worktree.TrustRepository == nil || !*cfg.Worktree.TrustRepository {
		t.Errorf("Worktree.TrustRepository = %v, want *true", cfg.Worktree.TrustRepository)
	}
	if cfg.Clauth.Default != "active" {
		t.Errorf("Clauth.Default = %q, want %q", cfg.Clauth.Default, "active")
	}

	if !reflect.DeepEqual(cfg.Agents.Favorites, []string{"claude", "codex"}) {
		t.Errorf("Agents.Favorites = %v, want [claude codex]", cfg.Agents.Favorites)
	}
	if cfg.Agents.Default != "claude" {
		t.Errorf("Agents.Default = %q, want %q", cfg.Agents.Default, "claude")
	}
	wantExtraArgs := map[string][]string{"claude": {}, "codex": {}}
	if !reflect.DeepEqual(cfg.Agents.ExtraArgs, wantExtraArgs) {
		t.Errorf("Agents.ExtraArgs = %v, want %v", cfg.Agents.ExtraArgs, wantExtraArgs)
	}

	if cfg.Timeouts.DetectionMS != 30000 {
		t.Errorf("Timeouts.DetectionMS = %d, want 30000", cfg.Timeouts.DetectionMS)
	}
	if cfg.Timeouts.PromptWaitMS != 120000 {
		t.Errorf("Timeouts.PromptWaitMS = %d, want 120000", cfg.Timeouts.PromptWaitMS)
	}
	if cfg.Timeouts.TrustWaitMS != 300000 {
		t.Errorf("Timeouts.TrustWaitMS = %d, want 300000 -- five minutes for a person to read a security prompt", cfg.Timeouts.TrustWaitMS)
	}

	if cfg.Palette == nil {
		t.Errorf("Palette = nil, want non-nil empty map (fixture declares [palette] with all keys commented out)")
	}
	if len(cfg.Palette) != 0 {
		t.Errorf("Palette = %v, want empty", cfg.Palette)
	}
}

func TestLoad_UnknownKeysIgnored(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	toml := `branch_prefix = "zvi/"
totally_unknown_key = "should be ignored"

[linear]
prompt_template = "hi"
made_up_field = 42

[bogus_section]
whatever = true
`
	if err := os.WriteFile(path, []byte(toml), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	cfg, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.BranchPrefix != "zvi/" {
		t.Errorf("BranchPrefix = %q, want %q", cfg.BranchPrefix, "zvi/")
	}
	if cfg.Linear.PromptTemplate != "hi" {
		t.Errorf("Linear.PromptTemplate = %q, want %q", cfg.Linear.PromptTemplate, "hi")
	}
	// DefaultPlacement wasn't set in this fixture, so it should still carry
	// its default rather than being clobbered by the unknown keys.
	if cfg.DefaultPlacement != "new-space" {
		t.Errorf("DefaultPlacement = %q, want default %q preserved", cfg.DefaultPlacement, "new-space")
	}
}

func TestLoadState_MissingFile_ZeroValue(t *testing.T) {
	dir := t.TempDir()

	st, err := LoadState(dir)
	if err != nil {
		t.Fatalf("LoadState: %v", err)
	}
	if len(st.Recents) != 0 {
		t.Errorf("Recents = %v, want empty", st.Recents)
	}
	if st.LastKind != "" || st.LastPlacement != "" {
		t.Errorf("LastKind/LastPlacement = %q/%q, want empty/empty", st.LastKind, st.LastPlacement)
	}
	if st.LastWorktree != nil {
		t.Errorf("LastWorktree = %v, want nil", st.LastWorktree)
	}
}

func TestLoadState_CorruptFile_ZeroValue(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "recents.json"), []byte("{not valid json"), 0o600); err != nil {
		t.Fatalf("write corrupt recents.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "last-used.json"), []byte("also not json{{{"), 0o600); err != nil {
		t.Fatalf("write corrupt last-used.json: %v", err)
	}

	st, err := LoadState(dir)
	if err != nil {
		t.Fatalf("LoadState: %v, want no error even on corrupt state", err)
	}
	if len(st.Recents) != 0 {
		t.Errorf("Recents = %v, want empty", st.Recents)
	}
	if st.LastKind != "" || st.LastPlacement != "" || st.LastWorktree != nil {
		t.Errorf("last-used fields not zero-valued: kind=%q placement=%q worktree=%v",
			st.LastKind, st.LastPlacement, st.LastWorktree)
	}
}

func TestState_SaveLoad_RoundTrip(t *testing.T) {
	dir := t.TempDir()

	want := State{
		Recents:       []string{"/a", "/b", "/c"},
		LastKind:      "claude",
		LastPlacement: "new-space",
		LastWorktree:  boolPtr(true),
	}
	if err := SaveState(dir, want); err != nil {
		t.Fatalf("SaveState: %v", err)
	}

	got, err := LoadState(dir)
	if err != nil {
		t.Fatalf("LoadState: %v", err)
	}
	if !reflect.DeepEqual(got.Recents, want.Recents) {
		t.Errorf("Recents = %v, want %v", got.Recents, want.Recents)
	}
	if got.LastKind != want.LastKind {
		t.Errorf("LastKind = %q, want %q", got.LastKind, want.LastKind)
	}
	if got.LastPlacement != want.LastPlacement {
		t.Errorf("LastPlacement = %q, want %q", got.LastPlacement, want.LastPlacement)
	}
	if got.LastWorktree == nil || *got.LastWorktree != *want.LastWorktree {
		t.Errorf("LastWorktree = %v, want *%v", got.LastWorktree, *want.LastWorktree)
	}
}

func TestState_TouchRecent_MostRecentFirstDedupeCappedAt20(t *testing.T) {
	var st State

	// Fill with 20 distinct paths, oldest first.
	for i := 0; i < 20; i++ {
		st.TouchRecent("/path/" + strconv.Itoa(i))
	}
	if len(st.Recents) != 20 {
		t.Fatalf("len(Recents) = %d, want 20", len(st.Recents))
	}
	if st.Recents[0] != "/path/19" {
		t.Errorf("Recents[0] = %q, want most-recently-touched /path/19", st.Recents[0])
	}

	// Touching a path already present should move it to the front without
	// growing the list (dedupe), and touching a new 21st path should evict
	// the oldest entry (cap at 20).
	st.TouchRecent("/path/5")
	if len(st.Recents) != 20 {
		t.Fatalf("len(Recents) after re-touch = %d, want still 20 (dedupe)", len(st.Recents))
	}
	if st.Recents[0] != "/path/5" {
		t.Errorf("Recents[0] after re-touch = %q, want /path/5", st.Recents[0])
	}
	count5 := 0
	for _, p := range st.Recents {
		if p == "/path/5" {
			count5++
		}
	}
	if count5 != 1 {
		t.Errorf("/path/5 appears %d times, want 1 (deduped)", count5)
	}

	st.TouchRecent("/path/new")
	if len(st.Recents) != 20 {
		t.Fatalf("len(Recents) after cap-exceeding touch = %d, want still 20", len(st.Recents))
	}
	if st.Recents[0] != "/path/new" {
		t.Errorf("Recents[0] = %q, want /path/new", st.Recents[0])
	}
	for _, p := range st.Recents {
		if p == "/path/0" {
			t.Errorf("oldest entry /path/0 should have been evicted, but is still present: %v", st.Recents)
		}
	}
}

// TestSaveState_IsAtomicAndLeavesNoDebris pins the atomic write (finding
// I2): each state file is written via a temp file in the same directory
// and renamed, so a reader never observes a partial file and an
// interrupted write leaves the previous contents intact. LoadState would
// discard a truncated file silently (spec §12's loss-tolerance rule),
// which is exactly why it is worth avoiding -- the user would lose their
// whole recents list to a crash mid-write with nothing to explain it.
//
// The observable consequences are that no temp file is left behind, and
// that an overwrite replaces the file's contents completely rather than
// appending to or partially overwriting them.
func TestSaveState_IsAtomicAndLeavesNoDebris(t *testing.T) {
	dir := t.TempDir()

	first := State{Recents: []string{"/a/very/long/original/path", "/second"}, LastKind: "codex"}
	if err := SaveState(dir, first); err != nil {
		t.Fatalf("SaveState: %v", err)
	}
	// A strictly shorter second write: a non-atomic implementation that
	// truncated in place and failed midway would leave a tail of the first.
	second := State{Recents: []string{"/b"}, LastKind: "pi"}
	if err := SaveState(dir, second); err != nil {
		t.Fatalf("SaveState (overwrite): %v", err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read state dir: %v", err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
		if strings.Contains(e.Name(), ".tmp-") {
			t.Errorf("SaveState left a temp file behind: %s", e.Name())
		}
	}
	if len(names) != 2 {
		t.Fatalf("state dir contains %v, want exactly recents.json and last-used.json", names)
	}

	got, _ := LoadState(dir)
	if len(got.Recents) != 1 || got.Recents[0] != "/b" {
		t.Fatalf("Recents after overwrite = %v, want exactly the second write's %v", got.Recents, second.Recents)
	}
	if got.LastKind != "pi" {
		t.Fatalf("LastKind after overwrite = %q, want %q", got.LastKind, "pi")
	}
}

// TestSaveState_CreatesTheStateDirIfMissing pins that a first-ever save
// works: $HERDR_PLUGIN_STATE_DIR may not exist yet when the plugin's very
// first submit succeeds.
func TestSaveState_CreatesTheStateDirIfMissing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state", "nested")

	if err := SaveState(dir, State{Recents: []string{"/x"}}); err != nil {
		t.Fatalf("SaveState into a missing directory: %v", err)
	}
	got, _ := LoadState(dir)
	if len(got.Recents) != 1 || got.Recents[0] != "/x" {
		t.Fatalf("Recents = %v, want the saved entry", got.Recents)
	}
}

// TestLoad_TrustRepositoryAbsentIsNil is the half that a plain bool could
// not express, and the reason WorktreeConfig.TrustRepository is a pointer:
// a config.toml with no [worktree] table has not said "false", it has said
// nothing. internal/defaults reads that difference to decide whether to
// attribute the value to config.toml or to the built-in, so collapsing the
// two here would make `create --json` claim a provenance that does not
// exist.
func TestLoad_TrustRepositoryAbsentIsNil(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("branch_prefix = \"zvi/\"\n"), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	cfg, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Worktree.TrustRepository != nil {
		t.Errorf("Worktree.TrustRepository = %v, want nil for a file with no [worktree] table",
			*cfg.Worktree.TrustRepository)
	}
}

// TestLoad_TrustRepositoryExplicitFalseIsNotNil is the same distinction
// from the other side: a user who writes `trust_repository = false` has
// made a statement, and it must survive as one.
func TestLoad_TrustRepositoryExplicitFalseIsNotNil(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("[worktree]\ntrust_repository = false\n"), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	cfg, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Worktree.TrustRepository == nil {
		t.Fatal("Worktree.TrustRepository = nil, want *false: an explicit false is not an absent key")
	}
	if *cfg.Worktree.TrustRepository {
		t.Error("Worktree.TrustRepository = *true, want *false")
	}
}

// TestLoad_InheritTrustIsOnUnlessTurnedOff: `[worktree] inherit_trust`
// extends an allow or trust the operator already made, to the same bytes in
// a new checkout, so it is on with no table at all and off only when said.
func TestLoad_InheritTrustIsOnUnlessTurnedOff(t *testing.T) {
	for file, want := range map[string]bool{
		"":                                      true,
		"[worktree]\ntrust_repository = true\n": true,
		"[worktree]\ninherit_trust = true\n":    true,
		"[worktree]\ninherit_trust = false\n":   false,
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(file), 0o600); err != nil {
			t.Fatalf("write fixture: %v", err)
		}
		cfg, err := Load(dir)
		if err != nil {
			t.Fatalf("Load(%q): %v", file, err)
		}
		if got := cfg.Worktree.InheritsTrust(); got != want {
			t.Errorf("config.toml %q: InheritsTrust() = %v, want %v", file, got, want)
		}
	}
}

// TestLoad_ReaperMarkReady pins reap spec §6.2. The key is a POINTER for
// trust_repository's reason: a file with no [reaper] table must leave it
// nil, so the resolver attributes the false to built-in and never to a
// config.toml that never mentioned it.
func TestLoad_ReaperMarkReady(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		want *bool
	}{
		{"absent is nil", "branch_prefix = \"zvi/\"\n", nil},
		{"true", "[reaper]\nmark_ready = true\n", func() *bool { b := true; return &b }()},
		{"explicit false is not nil", "[reaper]\nmark_ready = false\n", func() *bool { b := false; return &b }()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(tc.body), 0o600); err != nil {
				t.Fatalf("write fixture: %v", err)
			}
			cfg, err := Load(dir)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			got := cfg.Reaper.MarkReady
			switch {
			case tc.want == nil && got != nil:
				t.Errorf("Reaper.MarkReady = %v, want nil", *got)
			case tc.want != nil && (got == nil || *got != *tc.want):
				t.Errorf("Reaper.MarkReady = %v, want %v", got, *tc.want)
			}
		})
	}
}

// `[worker] mark_cmd` is an argv, read as written: no shell, no expansion.
// Absent and empty both load as "no command", which create --worker refuses
// rather than guessing at one.
func TestLoad_WorkerMarkCmd(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		want []string
	}{
		{"absent is no command", "branch_prefix = \"zvi/\"\n", nil},
		{"an argv is kept element for element", "[worker]\nmark_cmd = [\"python3\", \"/opt/role.py\", \"mark\"]\n", []string{"python3", "/opt/role.py", "mark"}},
		{"an empty list is no command", "[worker]\nmark_cmd = []\n", []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(tc.body), 0o600); err != nil {
				t.Fatalf("write fixture: %v", err)
			}
			cfg, err := Load(dir)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if got := cfg.Worker.MarkCmd; len(got) != len(tc.want) || strings.Join(got, "\x00") != strings.Join(tc.want, "\x00") {
				t.Errorf("Worker.MarkCmd = %q, want %q", got, tc.want)
			}
		})
	}
}

// The launch mode is a TRUST decision, not a preference: "wrapper" types a
// bare `claude` into the pane and depends on the user's shell resolving it to
// a wrapper function. On every machine that has no such function it is the
// plain binary, which still isolates the credential but silently drops
// whatever the wrapper was doing. So the default must be the mode that means
// the same thing everywhere.
func TestClauthLaunchDefaultsToClauthStart(t *testing.T) {
	cfg, err := Load(writeConfigBody(t, "[clauth]\npicker = \"acct-pick\"\n"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Clauth.Launch != ClauthLaunchStart {
		t.Fatalf("Launch = %q, want %q", cfg.Clauth.Launch, ClauthLaunchStart)
	}
	if cfg.Clauth.Picker != "acct-pick" {
		t.Fatalf("Picker = %q", cfg.Clauth.Picker)
	}
	if cfg.ClauthLaunchWarning != "" {
		t.Fatalf("unexpected warning %q", cfg.ClauthLaunchWarning)
	}
}

// No config file at all must reach the same default, not the zero value.
func TestClauthLaunchDefaultsWithNoConfigFile(t *testing.T) {
	cfg, err := Load(t.TempDir())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Clauth.Launch != ClauthLaunchStart {
		t.Fatalf("Launch = %q, want %q", cfg.Clauth.Launch, ClauthLaunchStart)
	}
}

func TestClauthLaunchAcceptsWrapper(t *testing.T) {
	cfg, err := Load(writeConfigBody(t, "[clauth]\nlaunch = \"wrapper\"\n"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Clauth.Launch != ClauthLaunchWrapper {
		t.Fatalf("Launch = %q, want %q", cfg.Clauth.Launch, ClauthLaunchWrapper)
	}
}

// An unusable value degrades to the default WITH A REASON, exactly like
// branch_prefix: a typo in an optional key is not a reason to refuse to open,
// and a value silently ignored is a value the user will spend an afternoon
// on.
func TestClauthLaunchDegradesWithAReason(t *testing.T) {
	cfg, err := Load(writeConfigBody(t, "[clauth]\nlaunch = \"wraper\"\n"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Clauth.Launch != ClauthLaunchStart {
		t.Fatalf("Launch = %q, want the default %q", cfg.Clauth.Launch, ClauthLaunchStart)
	}
	for _, want := range []string{"wraper", "start", "wrapper"} {
		if !strings.Contains(cfg.ClauthLaunchWarning, want) {
			t.Fatalf("warning %q should name %q", cfg.ClauthLaunchWarning, want)
		}
	}
}

// No picker unless one is named. The absence of this test is the shape the
// spec's amendment refused: a plugin that finds a same-named program
// on PATH and starts routing account credentials through it.
func TestPickerIsEmptyUnlessNamed(t *testing.T) {
	cfg, err := Load(writeConfigBody(t, "[clauth]\ndefault = \"alpha-1\"\n"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Clauth.Picker != "" {
		t.Fatalf("Picker = %q, want empty: a picker is named, never discovered", cfg.Clauth.Picker)
	}
}

// An EXPLICIT empty launch resolves to start, like an absent one.
//
// This is the `case "":` arm, and it needs its own row because nothing else
// reaches it: defaults() seeds Launch with "start" and toml.Decode leaves that
// in place for a file that omits the key, so an absent `launch` never lands on
// the empty case at all. Measured rather than assumed -- mutating that arm to
// ClauthLaunchWrapper survived the whole suite both before and after the merge
// with #121, which makes it the one arm of this switch with nothing behind it.
func TestAnExplicitlyEmptyClauthLaunchIsStart(t *testing.T) {
	cfg, err := Load(writeConfigBody(t, "[clauth]\nlaunch = \"\"\n"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Clauth.Launch != ClauthLaunchStart {
		t.Fatalf("Launch = %q, want %q", cfg.Clauth.Launch, ClauthLaunchStart)
	}
	// An empty value is not a wrong value: it degrades to the default without
	// a complaint, the same way an absent one does.
	if cfg.ClauthLaunchWarning != "" {
		t.Errorf("an empty launch is not a bad launch: %q", cfg.ClauthLaunchWarning)
	}
}

// --- the two launch keys are one decision ---------------------------------
//
// `[clauth] launch` (#122) and `[clauth] launcher` (#121) arrived separately
// and answer the same question. Neither PR's own rows could cover the seam
// between them, which is exactly where "two keys that both appear to work,
// one silently winning" would live.

// Wrapper mode does not take an argv template, so a launcher set beside it is
// reset AND reported. Reset, not merely reported: wrapper mode falls back to
// the argv mechanism when no config_dir is available, and a launcher left in
// place would then run the very template the user was just told is ignored.
func TestWrapperModeIgnoresALauncherAndSaysSo(t *testing.T) {
	dir := writeConfigBody(t, "[clauth]\nlaunch = \"wrapper\"\nlauncher = [\"claude-as\", \"{account}\"]\n")
	cfg, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Clauth.LauncherIgnoredWarning == "" {
		t.Fatal("a launcher set alongside wrapper mode must be reported, not silently dropped")
	}
	for _, want := range []string{"claude-as", "wrapper"} {
		if !strings.Contains(cfg.Clauth.LauncherIgnoredWarning, want) {
			t.Errorf("warning %q should name %q", cfg.Clauth.LauncherIgnoredWarning, want)
		}
	}
	if !sameArgv(cfg.Clauth.Launcher, DefaultClauthLauncher()) {
		t.Fatalf("Launcher = %v, want it reset to the default so the wrapper fallback cannot run it", cfg.Clauth.Launcher)
	}
	// The malformed-launcher warning is a different fact and must stay clear:
	// this template is perfectly well formed.
	if cfg.Clauth.LauncherWarning != "" {
		t.Errorf("a well-formed launcher must not be reported as malformed: %q", cfg.Clauth.LauncherWarning)
	}
}

// The default mechanism uses the launcher, which is the other half: a
// reconciliation that ignored the launcher in BOTH modes would pass the test
// above and make #121's key inert.
func TestStartModeKeepsTheLauncher(t *testing.T) {
	for _, body := range []string{
		"[clauth]\nlauncher = [\"claude-as\", \"{account}\"]\n",
		"[clauth]\nlaunch = \"start\"\nlauncher = [\"claude-as\", \"{account}\"]\n",
	} {
		cfg, err := Load(writeConfigBody(t, body))
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if !sameArgv(cfg.Clauth.Launcher, []string{"claude-as", "{account}"}) {
			t.Fatalf("Launcher = %v, want the configured template", cfg.Clauth.Launcher)
		}
		if cfg.Clauth.LauncherIgnoredWarning != "" {
			t.Fatalf("the argv mechanism USES the launcher; nothing to ignore: %q", cfg.Clauth.LauncherIgnoredWarning)
		}
	}
}

// Wrapper mode with no launcher of its own is not accused of ignoring one --
// a warning nobody caused is noise, the same rule #121 applied to its own.
func TestWrapperModeAloneWarnsAboutNothing(t *testing.T) {
	cfg, err := Load(writeConfigBody(t, "[clauth]\nlaunch = \"wrapper\"\n"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Clauth.LauncherIgnoredWarning != "" {
		t.Fatalf("unexpected warning %q", cfg.Clauth.LauncherIgnoredWarning)
	}
}

// Wrapper mode beside a MALFORMED launcher is two facts, and the second one
// used to go missing (#123). validateClauthLauncher ran first and reset the
// template to the default, and the ignored-under-wrapper check then compared
// that default against itself and said nothing -- so the user was told to fix
// a template, and not told that wrapper mode would never have used it anyway.
func TestWrapperModeReportsAMalformedLauncherAsBothMalformedAndIgnored(t *testing.T) {
	cfg, err := Load(writeConfigBody(t, "[clauth]\nlaunch = \"wrapper\"\nlauncher = [\"claude-as\"]\n"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !strings.Contains(cfg.Clauth.LauncherWarning, "claude-as") {
		t.Errorf("LauncherWarning = %q, want the malformed template reported and named", cfg.Clauth.LauncherWarning)
	}
	// The ignored warning names what the user WROTE. Naming the default it had
	// already been reset to would report that the built-in template is being
	// ignored, which is true of nothing the user did.
	for _, want := range []string{"claude-as", "wrapper"} {
		if !strings.Contains(cfg.Clauth.LauncherIgnoredWarning, want) {
			t.Errorf("LauncherIgnoredWarning = %q, want it to name %q", cfg.Clauth.LauncherIgnoredWarning, want)
		}
	}
	if !sameArgv(cfg.Clauth.Launcher, DefaultClauthLauncher()) {
		t.Fatalf("Launcher = %v, want the default", cfg.Clauth.Launcher)
	}
}

// ClauthWarnings is the one list both surfaces read -- create's stderr and the
// popup's account panel -- so a warning added to Load and to that method
// reaches both, where #122's ClauthLaunchWarning, set on a field nothing read,
// reached neither. Driven through Load rather than a hand-built Config because
// the combinations Load can actually produce are the ones whose order matters.
//
// The ignored warning leads the malformed one: whether a template is used at
// all is the first thing to know about what is wrong with it, and a panel
// short of rows keeps its first note.
func TestClauthWarningsListsWhatLoadReported(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		// want is a substring each warning must carry, in order.
		want []string
	}{
		{"none", "[clauth]\nlaunch = \"wrapper\"\n", nil},
		{
			"an unknown launch and a malformed launcher",
			"[clauth]\nlaunch = \"teleport\"\nlauncher = [\"claude-as\"]\n",
			[]string{`launch "teleport"`, "it contains {account} 0 times"},
		},
		{
			"wrapper beside a malformed launcher",
			"[clauth]\nlaunch = \"wrapper\"\nlauncher = [\"claude-as\"]\n",
			[]string{"isolated credential directory", "it contains {account} 0 times"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := Load(writeConfigBody(t, tc.body))
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			got := cfg.ClauthWarnings()
			if len(got) != len(tc.want) {
				t.Fatalf("ClauthWarnings() = %q, want %d warnings", got, len(tc.want))
			}
			for i, want := range tc.want {
				if !strings.Contains(got[i], want) {
					t.Errorf("ClauthWarnings()[%d] = %q, want it to carry %q", i, got[i], want)
				}
			}
		})
	}
}

// Both launcher warnings lead with the reason and end with the user's own
// value (review of #125). The popup draws each warning on one line cut to the
// panel's width, and a launcher is an argv that can run to paths: while the
// value led, a long one pushed both reasons past the edge and the two warnings
// rendered as the same truncated line. The value is the part the reader
// already has -- it is in their file.
func TestLauncherWarningsLeadWithTheReason(t *testing.T) {
	const value = "/home/someone/.local/bin/claude-as"
	cfg, err := Load(writeConfigBody(t, "[clauth]\nlaunch = \"wrapper\"\nlauncher = [\""+value+"\"]\n"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	for name, tc := range map[string]struct{ warning, reason string }{
		"malformed": {cfg.Clauth.LauncherWarning, "it contains {account} 0 times"},
		"ignored":   {cfg.Clauth.LauncherIgnoredWarning, `launch = "wrapper"`},
	} {
		r, v := strings.Index(tc.warning, tc.reason), strings.Index(tc.warning, value)
		if r < 0 || v < 0 || r > v {
			t.Errorf("%s warning %q: want its reason %q before the rejected value", name, tc.warning, tc.reason)
		}
	}
}

// #220: Load says which of the three keys it filled in from defaults()
// rather than read from the file, so the resolver can credit them to the
// built-in tier instead of to config.toml. A key the file sets -- even to
// "" for branch_prefix, which means "no prefix" -- is the file's; one it
// sets and Load rejects is the default's again, since the default is what
// is used.
func TestLoad_RecordsWhichKeysItDefaulted(t *testing.T) {
	for _, tc := range []struct {
		name string
		body *string // nil: no config.toml at all
		dir  bool    // false: no config directory either
		want DefaultedKeys
	}{
		{name: "no config directory", want: DefaultedKeys{true, true, true}},
		{name: "no config.toml", dir: true, want: DefaultedKeys{true, true, true}},
		{name: "a file that sets none of them", dir: true, body: strp("[agents]\nfavorites = [\"claude\"]\n"), want: DefaultedKeys{true, true, true}},
		{name: "a file that sets all three", dir: true, body: strp("branch_prefix = \"me/\"\ndefault_worktree = true\ndefault_placement = \"new-space\"\n"), want: DefaultedKeys{}},
		{name: "an empty prefix is the file's", dir: true, body: strp("branch_prefix = \"\"\n"), want: DefaultedKeys{false, true, true}},
		{name: "a rejected prefix is the default again", dir: true, body: strp("branch_prefix = \"-x\"\n"), want: DefaultedKeys{true, true, true}},
		// The decoder fills a field from its key in any case, so the record
		// of what the file set has to match the same way (#220's review).
		{name: "keys in another case are still the file's", dir: true, body: strp("DEFAULT_WORKTREE = false\nBranch_Prefix = \"me/\"\n"), want: DefaultedKeys{false, false, true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := ""
			if tc.dir {
				dir = t.TempDir()
			}
			if tc.body != nil {
				if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(*tc.body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			cfg, err := Load(dir)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.Defaulted != tc.want {
				t.Errorf("Defaulted = %+v, want %+v", cfg.Defaulted, tc.want)
			}
		})
	}
}

func strp(s string) *string { return &s }
