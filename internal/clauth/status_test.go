package clauth

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeClauth writes a disposable shell script to t.TempDir() that logs its
// argv (one line per invocation) to argvLog and echoes stdout verbatim --
// the same idiom as internal/herdrc/runner_test.go's fakeHerdr, adapted for
// clauth.
func fakeClauth(t *testing.T, stdout string) (bin, argvLog string) {
	t.Helper()
	dir := t.TempDir()
	argvLog = filepath.Join(dir, "argv")
	bin = filepath.Join(dir, "clauth")
	script := "#!/bin/sh\necho \"$@\" >> " + argvLog + "\ncat <<'EOF'\n" + stdout + "\nEOF\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, argvLog
}

// fakeClauthFail writes a disposable shell script that always fails with
// the given stderr message and exit code 1.
func fakeClauthFail(t *testing.T, stderr string) string {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "clauth")
	script := "#!/bin/sh\necho \"" + stderr + "\" 1>&2\nexit 1\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

func readFixture(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture %s: %v", path, err)
	}
	return b
}

func fixtureBytes(t *testing.T) []byte {
	t.Helper()
	return readFixture(t, filepath.Join("testdata", "status.json"))
}

func TestParseStatusFixture(t *testing.T) {
	st, err := ParseStatus(fixtureBytes(t))
	if err != nil {
		t.Fatalf("ParseStatus: %v", err)
	}
	if st.Degraded {
		t.Error("Degraded = true, want false for schema 1")
	}
	if st.Schema != 1 {
		t.Errorf("Schema = %d, want 1", st.Schema)
	}
	if st.ActiveProfile != "alpha" {
		t.Errorf("ActiveProfile = %q, want alpha", st.ActiveProfile)
	}
	if st.RefreshIntervalMS != 90000 {
		t.Errorf("RefreshIntervalMS = %d, want 90000", st.RefreshIntervalMS)
	}
	wantGeneratedAt := time.Date(2026, 8, 31, 20, 54, 37, 0, time.UTC)
	if !st.GeneratedAt.Equal(wantGeneratedAt) {
		t.Errorf("GeneratedAt = %v, want %v", st.GeneratedAt, wantGeneratedAt)
	}

	// The live capture returned 4 profiles (redacted in order to
	// alpha/beta/gamma/delta); the 4th ("delta") is kept specifically
	// because its live shape included fetch_status "Cached" and a null
	// resets_at on its "5h" window -- see
	// TestParseStatusNullResetsAtDoesNotFailParse below.
	if len(st.Profiles) != 4 {
		t.Fatalf("len(Profiles) = %d, want 4", len(st.Profiles))
	}
	wantNames := []string{"alpha", "beta", "gamma", "delta"}
	for i, name := range wantNames {
		if st.Profiles[i].Name != name {
			t.Errorf("Profiles[%d].Name = %q, want %q", i, st.Profiles[i].Name, name)
		}
	}

	alpha := st.Profiles[0]
	if alpha.AuthStatus != "ok" {
		t.Errorf("alpha.AuthStatus = %q, want ok", alpha.AuthStatus)
	}
	if alpha.Tier != "Team" {
		t.Errorf("alpha.Tier = %q, want Team", alpha.Tier)
	}
	if !alpha.Active {
		t.Error("alpha.Active = false, want true")
	}
	if len(alpha.Windows) != 3 {
		t.Fatalf("len(alpha.Windows) = %d, want 3", len(alpha.Windows))
	}
	w0 := alpha.Windows[0]
	if w0.Label != "5h" {
		t.Errorf("alpha.Windows[0].Label = %q, want 5h", w0.Label)
	}
	if w0.UtilizationPct != 0.0 {
		t.Errorf("alpha.Windows[0].UtilizationPct = %v, want 0.0", w0.UtilizationPct)
	}
	if w0.ResetsAt == nil {
		t.Fatal("alpha.Windows[0].ResetsAt = nil, want non-nil")
	}
	wantResetsAt := time.Date(2026, 9, 1, 1, 49, 59, 780854000, time.UTC)
	if !w0.ResetsAt.Equal(wantResetsAt) {
		t.Errorf("alpha.Windows[0].ResetsAt = %v, want %v", w0.ResetsAt, wantResetsAt)
	}

	delta := st.Profiles[3]
	if delta.Active {
		t.Error("delta.Active = true, want false")
	}
}

func TestParseStatusNullResetsAtDoesNotFailParse(t *testing.T) {
	st, err := ParseStatus(fixtureBytes(t))
	if err != nil {
		t.Fatalf("ParseStatus: %v", err)
	}

	var delta *Profile
	for i := range st.Profiles {
		if st.Profiles[i].Name == "delta" {
			delta = &st.Profiles[i]
			break
		}
	}
	if delta == nil {
		t.Fatal(`profile "delta" not found`)
	}
	if delta.Name != "delta" {
		t.Errorf("delta.Name = %q, want delta", delta.Name)
	}
	if len(delta.Windows) != 3 {
		t.Fatalf("len(delta.Windows) = %d, want 3", len(delta.Windows))
	}

	// delta's live capture had "5h": {"resets_at": null, ...} -- confirm
	// ParseStatus tolerates it (ResetsAt nil) rather than failing the whole
	// parse, and that the sibling windows with real timestamps still parse
	// correctly alongside it.
	five := delta.Windows[0]
	if five.Label != "5h" {
		t.Fatalf("delta.Windows[0].Label = %q, want 5h", five.Label)
	}
	if five.ResetsAt != nil {
		t.Errorf("delta.Windows[0] (5h).ResetsAt = %v, want nil", five.ResetsAt)
	}

	sevenDay := delta.Windows[1]
	if sevenDay.Label != "7d" {
		t.Fatalf("delta.Windows[1].Label = %q, want 7d", sevenDay.Label)
	}
	if sevenDay.ResetsAt == nil {
		t.Error("delta.Windows[1] (7d).ResetsAt = nil, want non-nil")
	}
}

// TestParseStatusSchema2 is #238: clauth 0.15.2 writes schema 2, whose one
// change is the auth_status value `expiring` renamed to `expired` (see
// knownSchemas for why nothing here minds). Read as degraded, the account
// row lost every profile's plan, windows and auth state on a machine
// running the current clauth. The fixture is a live schema-2 file, cut to
// two profiles and renamed, with alpha's auth_status set to `expired` so
// the one value the bump was about is in it.
func TestParseStatusSchema2(t *testing.T) {
	st, err := ParseStatus(readFixture(t, filepath.Join("testdata", "status_schema2.json")))
	if err != nil {
		t.Fatalf("ParseStatus: %v", err)
	}
	if st.Schema != 2 {
		t.Fatalf("Schema = %d, want 2 -- the fixture is not the schema this test is about", st.Schema)
	}
	if st.Degraded {
		t.Error("Degraded = true, want false for schema 2")
	}
	if st.ActiveProfile != "beta" {
		t.Errorf("ActiveProfile = %q, want beta", st.ActiveProfile)
	}
	if len(st.Profiles) != 2 {
		t.Fatalf("len(Profiles) = %d, want 2", len(st.Profiles))
	}
	beta := st.Profiles[1]
	if beta.Name != "beta" || !beta.Active || beta.Tier != "Max 20x" || beta.AuthStatus != "ok" {
		t.Errorf("beta = %+v, want name beta, active, tier Max 20x, auth ok", beta)
	}
	if len(beta.Windows) != 3 {
		t.Fatalf("len(beta.Windows) = %d, want 3", len(beta.Windows))
	}
	if w := beta.Windows[1]; w.Label != "7d" || w.UtilizationPct != 62 || w.ResetsAt == nil {
		t.Errorf("beta's 7d window = %+v, want 62%% with a reset time", w)
	}
	if w := st.Profiles[0].Windows[0]; w.Label != "5h" || w.ResetsAt != nil {
		t.Errorf("alpha's 5h window = %+v, want a null reset time kept as nil", w)
	}
	// Kept as clauth wrote it: the consumers show it verbatim.
	if got := st.Profiles[0].AuthStatus; got != "expired" {
		t.Errorf("alpha's auth_status = %q, want expired", got)
	}
}

// clauth marks a profile's reading `stale` when it no longer trusts it, and
// the key is additive under schema 2: a feed without it means not stale.
func TestParseStatusReadsStale(t *testing.T) {
	const feed = `{"schema": 2, "active_profile": "trusted", "profiles": [
  {"name": "trusted", "stale": false, "windows": []},
  {"name": "distrusted", "stale": true, "windows": []},
  {"name": "older-clauth", "windows": []}
]}`
	status, err := ParseStatus([]byte(feed))
	if err != nil || status.Degraded {
		t.Fatalf("ParseStatus: err = %v, degraded = %v; want a full parse", err, status.Degraded)
	}
	wantStale := map[string]bool{"trusted": false, "distrusted": true, "older-clauth": false}
	if len(status.Profiles) != len(wantStale) {
		t.Fatalf("parsed %d profiles, want %d", len(status.Profiles), len(wantStale))
	}
	for _, profile := range status.Profiles {
		if profile.Stale != wantStale[profile.Name] {
			t.Errorf("%s: Stale = %v, want %v", profile.Name, profile.Stale, wantStale[profile.Name])
		}
	}
}

// TestParseStatusSchema3Degrades holds the other side of #238's line: the
// schema after the ones this package has checked still degrades. clauth
// bumps one step at a time, so 3 is the next number it will write, and the
// first a range check (`> 0`, `< 4`) would wave through unread.
func TestParseStatusSchema3Degrades(t *testing.T) {
	raw := readFixture(t, filepath.Join("testdata", "status_schema2.json"))
	mutated := bytes.Replace(raw, []byte(`"schema": 2,`), []byte(`"schema": 3,`), 1)
	if bytes.Equal(mutated, raw) {
		t.Fatal("fixture does not contain the expected schema field; test setup is broken")
	}
	st, err := ParseStatus(mutated)
	if err != nil {
		t.Fatalf("ParseStatus: %v", err)
	}
	if !st.Degraded {
		t.Error("Degraded = false, want true for schema 3: nobody has read clauth's reason for it")
	}
}

func TestParseStatusUnknownSchemaDegrades(t *testing.T) {
	raw := fixtureBytes(t)
	mutated := bytes.Replace(raw, []byte(`"schema": 1,`), []byte(`"schema": 99,`), 1)
	if bytes.Equal(mutated, raw) {
		t.Fatal("fixture does not contain the expected schema field; test setup is broken")
	}

	st, err := ParseStatus(mutated)
	if err != nil {
		t.Fatalf("ParseStatus: %v", err)
	}
	if !st.Degraded {
		t.Error("Degraded = false, want true for schema 99")
	}
	if len(st.Profiles) != 4 {
		t.Fatalf("len(Profiles) = %d, want 4", len(st.Profiles))
	}
	wantNames := []string{"alpha", "beta", "gamma", "delta"}
	for i, name := range wantNames {
		if st.Profiles[i].Name != name {
			t.Errorf("Profiles[%d].Name = %q, want %q", i, st.Profiles[i].Name, name)
		}
	}
}

func TestParseStatusMissingSchemaDegrades(t *testing.T) {
	raw := fixtureBytes(t)
	mutated := bytes.Replace(raw, []byte("  \"schema\": 1,\n"), []byte(""), 1)
	if bytes.Equal(mutated, raw) {
		t.Fatal("fixture does not contain the expected schema line; test setup is broken")
	}

	st, err := ParseStatus(mutated)
	if err != nil {
		t.Fatalf("ParseStatus: %v", err)
	}
	if st.Schema != 0 {
		t.Errorf("Schema = %d, want 0 (zero value for an absent field)", st.Schema)
	}
	if !st.Degraded {
		t.Error("Degraded = false, want true when schema is entirely absent (0 is not a known schema)")
	}
	if len(st.Profiles) != 4 {
		t.Fatalf("len(Profiles) = %d, want 4", len(st.Profiles))
	}
	wantNames := []string{"alpha", "beta", "gamma", "delta"}
	for i, name := range wantNames {
		if st.Profiles[i].Name != name {
			t.Errorf("Profiles[%d].Name = %q, want %q", i, st.Profiles[i].Name, name)
		}
	}
}

func TestParseStatusStructurallyIncompatibleSchemaFallsBackToMinimal(t *testing.T) {
	raw := fixtureBytes(t)
	// A schema value of the wrong JSON *type* (string, not number) makes the
	// full Status decode fail outright -- distinct from
	// TestParseStatusUnknownSchemaDegrades, where the full decode succeeds
	// and only the schema *value* is unexpected. This exercises
	// ParseStatus's other fallback path: decoding only the required
	// profiles[].name subset via minimalStatus.
	mutated := bytes.Replace(raw, []byte(`"schema": 1,`), []byte(`"schema": "v2",`), 1)
	if bytes.Equal(mutated, raw) {
		t.Fatal("fixture does not contain the expected schema field; test setup is broken")
	}

	// Confirm the premise: a full decode into Status actually fails on this
	// payload, so this test is exercising the minimalStatus fallback branch
	// and not silently overlapping with TestParseStatusUnknownSchemaDegrades's
	// path.
	var full Status
	if err := json.Unmarshal(mutated, &full); err == nil {
		t.Fatal("full Status decode unexpectedly succeeded; this payload no longer exercises the minimalStatus fallback")
	}

	st, err := ParseStatus(mutated)
	if err != nil {
		t.Fatalf("ParseStatus: %v", err)
	}
	if !st.Degraded {
		t.Error("Degraded = false, want true for a structurally incompatible schema")
	}
	if len(st.Profiles) != 4 {
		t.Fatalf("len(Profiles) = %d, want 4", len(st.Profiles))
	}
	wantNames := []string{"alpha", "beta", "gamma", "delta"}
	for i, name := range wantNames {
		if st.Profiles[i].Name != name {
			t.Errorf("Profiles[%d].Name = %q, want %q", i, st.Profiles[i].Name, name)
		}
	}
	// The minimalStatus fallback only recovers profiles[].name -- every
	// other Profile field must be left at its zero value.
	if st.Profiles[0].Tier != "" || st.Profiles[0].AuthStatus != "" || st.Profiles[0].Active {
		t.Errorf("Profiles[0] = %+v, want only Name populated", st.Profiles[0])
	}
	if st.ActiveProfile != "" {
		t.Errorf("ActiveProfile = %q, want empty (not recovered by the minimal fallback)", st.ActiveProfile)
	}
}

func TestParseStatusInvalidJSON(t *testing.T) {
	if _, err := ParseStatus([]byte("not json")); err == nil {
		t.Fatal("expected an error for invalid JSON, got nil")
	}
}

func TestLoadPrefersFreshStatusFile(t *testing.T) {
	dir := t.TempDir()
	statusFile := filepath.Join(dir, "status.json")
	if err := os.WriteFile(statusFile, fixtureBytes(t), 0o644); err != nil {
		t.Fatal(err)
	}

	// generated_at is 2026-08-31T20:54:37Z, refresh_interval_ms is 90000
	// (90s); fresh until generated_at + 180s = 2026-08-31T20:57:37Z. Pick a
	// Now() just before that boundary.
	now := time.Date(2026, 8, 31, 20, 57, 0, 0, time.UTC)
	cliBin := fakeClauthFail(t, "CLIBin must not be invoked when the status file is fresh")

	st, err := Load(context.Background(), LoadOpts{
		StatusFile: statusFile,
		CLIBin:     cliBin,
		Now:        func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if st.ActiveProfile != "alpha" {
		t.Errorf("ActiveProfile = %q, want alpha (from status file)", st.ActiveProfile)
	}
}

func TestLoadFallsBackToCLIWhenStatusFileStale(t *testing.T) {
	dir := t.TempDir()
	statusFile := filepath.Join(dir, "status.json")
	if err := os.WriteFile(statusFile, fixtureBytes(t), 0o644); err != nil {
		t.Fatal(err)
	}

	// Fresh window ends at 2026-08-31T20:57:37Z; pick a Now() well past it.
	now := time.Date(2026, 8, 31, 21, 30, 0, 0, time.UTC)
	cliStdout := `{"schema":1,"active_profile":"alpha","generated_at":"2026-08-31T21:29:00+00:00","refresh_interval_ms":90000,"profiles":[{"name":"alpha","active":true,"provider":"anthropic","tier":"Team","auth_status":"ok","windows":[]}]}`
	cliBin, argvLog := fakeClauth(t, cliStdout)

	st, err := Load(context.Background(), LoadOpts{
		StatusFile: statusFile,
		CLIBin:     cliBin,
		Now:        func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if st.ActiveProfile != "alpha" {
		t.Errorf("ActiveProfile = %q, want alpha (from CLI, not stale status file)", st.ActiveProfile)
	}

	logged, err := os.ReadFile(argvLog)
	if err != nil {
		t.Fatalf("CLIBin was not invoked: %v", err)
	}
	if got := strings.TrimSpace(string(logged)); got != "status --json" {
		t.Errorf("argv = %q, want %q", got, "status --json")
	}
}

func TestLoadMissingStatusFileFallsBackToCLI(t *testing.T) {
	now := time.Date(2026, 8, 31, 21, 30, 0, 0, time.UTC)
	cliBin, argvLog := fakeClauth(t, string(fixtureBytes(t)))

	st, err := Load(context.Background(), LoadOpts{
		StatusFile: filepath.Join(t.TempDir(), "does-not-exist.json"),
		CLIBin:     cliBin,
		Now:        func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if st.ActiveProfile != "alpha" {
		t.Errorf("ActiveProfile = %q, want alpha (from CLI)", st.ActiveProfile)
	}
	if _, err := os.Stat(argvLog); err != nil {
		t.Errorf("CLIBin was not invoked: %v", err)
	}
}

func TestLoadBothMissingReturnsError(t *testing.T) {
	_, err := Load(context.Background(), LoadOpts{
		StatusFile: filepath.Join(t.TempDir(), "does-not-exist.json"),
		CLIBin:     "",
		Now:        func() time.Time { return time.Now() },
	})
	if err == nil {
		t.Fatal("expected an error when both the status file and CLIBin are missing, got nil")
	}
}

func TestLoadCLIFailurePropagatesError(t *testing.T) {
	cliBin := fakeClauthFail(t, "not logged in")
	_, err := Load(context.Background(), LoadOpts{
		CLIBin: cliBin,
		Now:    func() time.Time { return time.Now() },
	})
	if err == nil {
		t.Fatal("expected an error, got nil")
	}
	if !strings.Contains(err.Error(), "not logged in") {
		t.Errorf("error %q does not contain stderr content", err.Error())
	}
}

// --- Peek: Load's fast half (draw-first spec §3.2) -------------------------

// Peek's three answers, and the one property they all share: NOTHING IS
// EXECUTED. app.Bootstrap calls it before the popup's first frame, which
// is the whole reason it exists, so a Peek that shelled out would put the
// wait straight back where #293 took it from.
//
// The bin every case points at is a script that fails loudly if it runs,
// and PATH is set to its directory with t.Setenv so the LookPath half is
// answered by a real lookup rather than by an absolute path that never
// consults PATH at all.
func TestPeek(t *testing.T) {
	// generated_at is 2026-08-31T20:54:37Z and refresh_interval_ms 90000,
	// so the file is fresh until 20:57:37Z -- the same two instants
	// TestLoadPrefersFreshStatusFile and its sibling pick.
	fresh := time.Date(2026, 8, 31, 20, 57, 0, 0, time.UTC)
	stale := time.Date(2026, 8, 31, 21, 30, 0, 0, time.UTC)

	statusFile := filepath.Join(t.TempDir(), "status.json")
	if err := os.WriteFile(statusFile, fixtureBytes(t), 0o644); err != nil {
		t.Fatal(err)
	}

	onPath := fakeClauthFail(t, "Peek must never run clauth")
	t.Setenv("PATH", filepath.Dir(onPath))

	t.Run("a fresh status file answers", func(t *testing.T) {
		st, cached := Peek(LoadOpts{StatusFile: statusFile, CLIBin: filepath.Base(onPath), Now: func() time.Time { return fresh }})
		if cached != CachedFresh {
			t.Fatalf("Peek = %v, want CachedFresh", cached)
		}
		if st.ActiveProfile != "alpha" {
			t.Errorf("ActiveProfile = %q, want alpha (from the status file)", st.ActiveProfile)
		}
	})

	t.Run("a stale file with clauth on PATH asks the CLI", func(t *testing.T) {
		st, cached := Peek(LoadOpts{StatusFile: statusFile, CLIBin: filepath.Base(onPath), Now: func() time.Time { return stale }})
		if cached != CachedAsk {
			t.Fatalf("Peek = %v, want CachedAsk", cached)
		}
		if len(st.Profiles) != 0 {
			t.Errorf("Peek returned %d profiles with no answer yet, want none", len(st.Profiles))
		}
	})

	t.Run("a stale file with no clauth on PATH is absent", func(t *testing.T) {
		_, cached := Peek(LoadOpts{StatusFile: statusFile, CLIBin: "definitely-not-a-real-clauth", Now: func() time.Time { return stale }})
		if cached != CachedAbsent {
			t.Fatalf("Peek = %v, want CachedAbsent", cached)
		}
	})

	t.Run("no status file at all and no clauth is absent", func(t *testing.T) {
		_, cached := Peek(LoadOpts{CLIBin: "definitely-not-a-real-clauth", Now: func() time.Time { return stale }})
		if cached != CachedAbsent {
			t.Fatalf("Peek = %v, want CachedAbsent", cached)
		}
	})

	// An empty CLIBin is a shape only tests build, and it answers "ask":
	// Load's own "no CLI binary configured" error then reaches the row, as
	// it did before #293. Answering CachedAbsent here would silently hide
	// that error instead.
	t.Run("an empty CLIBin asks", func(t *testing.T) {
		_, cached := Peek(LoadOpts{StatusFile: statusFile, Now: func() time.Time { return stale }})
		if cached != CachedAsk {
			t.Fatalf("Peek = %v, want CachedAsk", cached)
		}
	})
}

// The PATH check classifies exactly as the CLI run it replaces did: not
// found means no row, and ANY OTHER LookPath error means the row, whose
// CLI run then fails with that error on it (ruling 6).
//
// A CLIBin naming a PATH is where the two answers separate, because
// LookPath checks that one file rather than searching: a file that is
// there and not executable reports a permission error, which is not
// ErrNotFound. Worth pinning because it is the arm a `return
// CachedAbsent` on any error at all would swallow -- turning "your clauth
// is not executable" into the silence a user with no clauth gets.
func TestPeekAsksWhenClauthIsThereButNotExecutable(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "clauth")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, cached := Peek(LoadOpts{CLIBin: bin, Now: time.Now})
	if cached != CachedAsk {
		t.Fatalf("Peek = %v for a clauth that is there and not executable, want CachedAsk -- the row says why", cached)
	}
}
