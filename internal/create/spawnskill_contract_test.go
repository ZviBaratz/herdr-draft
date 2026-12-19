package create

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ZviBaratz/herdr-draft/internal/agentopts"
	"github.com/ZviBaratz/herdr-draft/internal/clauth"
	"github.com/ZviBaratz/herdr-draft/internal/skill"
)

// This file lives in package create, and in no other, for one reason: the
// flag set and the status constants the spawn skill's prose describes are
// unexported. A document naming a flag `create` does not have is worse
// than no document, because an agent will run it and report the failure as
// the user's problem -- so the prose has to be held to the code, and
// internal/skill must not import internal/create to do it. The test goes
// the other way (spec 2026-09-16 §8.1).

// renderedSkill is the document as a user installs it.
//
// It is the core and every reference, in the order the core's sections name
// them. Most tests below hold the whole text: a flag invented in a reference
// misleads as surely as one in the core. What an agent must know without
// opening a reference is held by the tests that read renderedCore.
func renderedSkill() string {
	doc := renderedCore()
	for _, topic := range skill.Topics() {
		doc += "\n" + renderedReference(topic)
	}
	return doc
}

// renderedCore is SKILL.md alone: what an agent has after loading the skill.
func renderedCore() string { return skill.Render("/x/bin/herdr-draft", "0.0.0-test") }

// renderedReference is what `herdr-draft skill <topic>` prints.
func renderedReference(topic string) string {
	reference, err := skill.RenderReference(topic, "/x/bin/herdr-draft", "0.0.0-test")
	if err != nil {
		panic(err)
	}
	return reference
}

var flagPattern = regexp.MustCompile(`--[a-z][a-z-]+`)

// foreignFlags are the flags of OTHER commands that the document may name.
// It is an allow-list rather than a scoping rule, so that adding a fourth
// entry is a deliberate edit somebody reviews: the failure mode this
// guards is a plausible-looking flag the document invents, and an invented
// flag and a legitimately foreign one are indistinguishable except by
// someone deciding.
//
// --help is create's own, and accepted (errHelpRequested); it is here
// rather than derived because it is the one flag registerFlags does not
// register -- the flag package handles it before any registration is
// consulted.
var foreignFlags = map[string]bool{
	"--help":   true, // create's, but not in its FlagSet
	"--source": true, // herdr agent read
	"--format": true, // herdr agent read
	"--check":  true, // herdr-draft skill (#311); TestSkillNamesCheckOnlyForTheSkillVerb scopes it
	// clauth's, in section 5's launch probe -- `clauth start <account>
	// -- --version`, which is claude's own --version reached through
	// clauth (#350). Scoped by TestSkillProbesAnAccountBare, which also
	// holds the probe to the one spelling that works.
	"--version": true,
}

// createFlags is every flag create really accepts, from the FlagSet
// itself rather than from createUsage's prose. That distinction is the
// point: a flag registered in parseArgs and left out of the help text is
// the likeliest way a new flag lands, and reading the prose would let it
// through on both sides.
func createFlags(t *testing.T) map[string]bool {
	t.Helper()

	fs := flag.NewFlagSet("create", flag.ContinueOnError)
	var req request
	var worktreeOn, worktreeOff bool
	registerFlags(fs, &req, &worktreeOn, &worktreeOff)

	out := map[string]bool{}
	fs.VisitAll(func(f *flag.Flag) { out["--"+f.Name] = true })
	if len(out) == 0 {
		t.Fatal("registerFlags registered nothing -- every assertion below would pass vacuously")
	}
	return out
}

// TestSkillNamesEveryCreateFlag is the forward half of the drift guard: a
// flag the document omits is a flag the agent will never use and the user
// configured for nothing.
//
// Matched on a word boundary rather than with strings.Contains, so that a
// future --base/--base-ref pair cannot mask itself -- the shorter name is
// a prefix of the longer one, and a substring test would call the longer
// one's every mention a sighting of the shorter.
func TestSkillNamesEveryCreateFlag(t *testing.T) {
	doc := renderedCore()
	seen := map[string]bool{}
	for _, f := range flagPattern.FindAllString(doc, -1) {
		seen[f] = true
	}
	for f := range createFlags(t) {
		if !seen[f] {
			t.Errorf("create has %s and the skill never mentions it", f)
		}
	}
}

// TestSkillInventsNoFlag is the reverse half, and the one that catches a
// document drifting ahead of the binary: every flag token anywhere in the
// prose must be one create accepts, or an explicitly allow-listed flag of
// another command.
//
// It deliberately scans the WHOLE document rather than only the lines
// naming `create`. Almost every flag in the document is mentioned in a
// prose bullet or a table cell, not in an example, so a scoped scan waves
// through exactly the mentions a reader is most likely to act on.
func TestSkillInventsNoFlag(t *testing.T) {
	accepted := createFlags(t)

	for i, line := range strings.Split(renderedSkill(), "\n") {
		for _, f := range flagPattern.FindAllString(line, -1) {
			if accepted[f] || foreignFlags[f] {
				continue
			}
			t.Errorf("line %d names %s, which create does not accept and foreignFlags does not allow:\n  %s", i+1, f, line)
		}
	}
}

// TestSkillNamesEveryPromptStatus pins the three values an agent must
// branch on. Getting one wrong is how a caller resends a prompt that was
// already delivered (#108).
func TestSkillNamesEveryPromptStatus(t *testing.T) {
	doc := renderedCore()
	for _, s := range []string{promptStatusSent, promptStatusUnsent, promptStatusUnconfirmed} {
		if !strings.Contains(doc, s) {
			t.Errorf("the skill never names prompt_status %q", s)
		}
	}
}

// TestSkillNamesEveryExitCode pins the seven a script branches on.
//
// Backticks are stripped first, so a markdown table cell written as
// "| `2` |" counts. The contract this states, and which the document must
// keep: each exit code appears either as "exit N" in prose or as its own
// leading table cell.
func TestSkillNamesEveryExitCode(t *testing.T) {
	doc := strings.ReplaceAll(renderedCore(), "`", "")
	for _, c := range []string{"0", "1", "2", "3", "4", "5", "6"} {
		if !strings.Contains(doc, "exit "+c) && !strings.Contains(doc, "| "+c+" ") {
			t.Errorf("the skill does not document exit code %s", c)
		}
	}
	// Guards the loop above against the constants being renumbered.
	if ExitOK != 0 || ExitFailed != 1 || ExitUsage != 2 || ExitUnreachable != 3 || ExitNothingCreated != 4 || ExitCheckTimedOut != 5 || ExitException != 6 {
		t.Fatal("create's exit codes moved; this test's literals must move with them")
	}
}

// TestSkillsSelfCheckAcceptsItself holds the self-check the document
// opens with to the verb it names (#311). foreignFlags lets `--check`
// through the drift guard on the document's word alone, so this is what
// makes that word true: the command the reader is told to run exists,
// takes the path the way the document spells it, and passes the document
// it was run on. A check that failed a fresh copy would teach every reader
// to ignore it.
func TestSkillsSelfCheckAcceptsItself(t *testing.T) {
	const bin, version, installed = "/x/bin/herdr-draft", "0.0.0-test", "/home/u/.claude/skills/spawn/SKILL.md"
	doc := skill.Render(bin, version)

	// The path is the reader's own: a copy is loaded from wherever its
	// account keeps skills, which is not always ~/.claude, so the document
	// names the argument and says which path fills it.
	cmd := `"` + bin + `" skill --check <path>`
	if !strings.Contains(doc, cmd) {
		t.Fatalf("the document no longer tells its reader to run %s -- if the self-check moved, move this test with it", cmd)
	}
	if want := "path you loaded it from"; !strings.Contains(strings.Join(strings.Fields(doc), " "), want) {
		t.Errorf("the document names <path> and never says which path: want %q", want)
	}

	var stdout, stderr strings.Builder
	exe := func() (string, error) { return bin, nil }
	read := func(string) ([]byte, error) { return []byte(doc), nil }
	if code := skill.Run([]string{"--check", installed}, &stdout, &stderr, exe, read, version); code != 0 {
		t.Errorf("skill --check on a fresh render = %d, want 0\nstdout: %s\nstderr: %s", code, stdout.String(), stderr.String())
	}
	// The document promises the word the reader looks for.
	if !strings.Contains(doc, "says `current`") || !strings.Contains(stdout.String(), "current") {
		t.Errorf("the document and the verb disagree about the word for a current copy: %q", stdout.String())
	}
}

// TestSkillNamesCheckOnlyForTheSkillVerb scopes foreignFlags' `--check`
// entry, which on its own would let the flag through anywhere in the
// document -- including attached to `create`, which has no such flag. The
// review of #311 found that gap: every mention must be the skill verb's.
func TestSkillNamesCheckOnlyForTheSkillVerb(t *testing.T) {
	doc := strings.ReplaceAll(renderedSkill(), "`", "")
	n := strings.Count(doc, "--check")
	if n == 0 {
		t.Fatal("the document never names --check -- if the self-check went, drop foreignFlags' entry with it")
	}
	if got := strings.Count(doc, "skill --check"); got != n {
		t.Errorf("the document names --check %d times, only %d of them as `skill --check`", n, got)
	}
}

// TestSkillProbesAnAccountBare scopes foreignFlags' `--version` entry and
// holds the probe to the only spellings that answer truthfully (#350).
//
// A gate that refuses a launch is not in the clauth binary: it is in the
// shell in front of it, which is why the refusal reaches a pane at all --
// `create` types the launch line and the pane's own shell resolves
// `clauth`. Measured on 2026-09-23 against clauth 0.15.2, on the
// per-account gate that existed then: `clauth start <profile> --
// --version` refused with exit 3, while `env`, `command`, `nice`,
// `setsid`, `/usr/bin/time` and `sh -c` in front of the same line all
// printed a version and exited 0. A probe that reaches the binary
// directly therefore clears a launch the session will be refused --
// worse than not probing, because it is evidence pointing the wrong way.
//
// No wrapper may sit in front of the probe, `command` included. Until
// 2026-10-10 the document showed `command clauth start …` as a
// differential, run after a bare probe succeeded, meant to tell a loaded
// gate from an absent one. It never could: the bare run had already gone
// through any gate there was, so the `command` run succeeded too, and
// "both succeed" -- the answer it told the reader to report as unknown --
// was the only answer it could give. Once the gate stopped refusing per
// account that became the answer on every healthy machine. The check
// that does separate the two cases is asking the shell what `clauth` IS,
// so `type clauth` is pinned below instead.
//
// The scan collapses the document's whitespace rather than reading it
// line by line, which is #352's review finding and CLAUDE.md's own
// lesson: a qualifier can sit on the line above, so a fenced
// `timeout 10s \` continued onto the probe's line passes a line-based
// check while teaching exactly the invocation this forbids.
func TestSkillProbesAnAccountBare(t *testing.T) {
	doc := strings.ReplaceAll(renderedSkill(), "`", "")
	const probe = "clauth start <account> -- --version"

	n := strings.Count(doc, "--version")
	if n == 0 {
		t.Fatal("the document never names --version -- if the account probe went, drop foreignFlags' entry with it")
	}
	if got := strings.Count(doc, probe); got != n {
		t.Errorf("the document names --version %d times, only %d of them as %q", n, got, probe)
	}

	// Scanned over LOGICAL lines, not physical ones: a shell
	// continuation is joined to the line it continues, and each line
	// carries its non-blank predecessor's tail, so a wrapper one line
	// above the probe is still adjacent to it. That is CLAUDE.md's "join
	// the paragraph before counting" and it is the half #352's first
	// draft got wrong.
	//
	// It deliberately does NOT run over the backtick-stripped document:
	// stripping turns an ```sh fence into a bare "sh" sitting directly
	// above the probe, which reads as a bypass that is not there.
	raw := strings.Split(renderedSkill(), "\n")
	// Each logical line carries the index of the raw line it STARTED at,
	// because a continuation advances past raw lines and the two slices
	// desynchronise otherwise -- so the predecessor lookup below would
	// read an unrelated line for every probe after the first one
	// (#352's second review; latent, and exactly in the document shape
	// the continuation handling was added for).
	type logicalLine struct {
		text  string
		start int
	}
	var logical []logicalLine
	for i := 0; i < len(raw); i++ {
		line, start := raw[i], i
		for strings.HasSuffix(strings.TrimSpace(line), "\\") && i+1 < len(raw) {
			i++
			line = strings.TrimSuffix(strings.TrimSpace(line), "\\") + " " + strings.TrimSpace(raw[i])
		}
		logical = append(logical, logicalLine{text: line, start: start})
	}
	// "time" matches /usr/bin/time, so the boundary admits a path
	// separator as well as whitespace -- the earlier `(^|\s)` could not
	// match one of the six wrappers this test's own comment calls
	// measured.
	const boundary = `(^|[\s/])`
	bypassNames := []string{"command", "env", "sh -c", "bash -c", "nice", "setsid", "time", "timeout", "sudo", "xargs", "stdbuf"}
	// Compiled once. The inner loop used to build ten of these per
	// matching line.
	type bypass struct {
		name string
		re   *regexp.Regexp
	}
	bypasses := make([]bypass, 0, len(bypassNames))
	for _, n := range bypassNames {
		bypasses = append(bypasses, bypass{name: n, re: regexp.MustCompile(boundary + regexp.QuoteMeta(n) + `(\s|$)`)})
	}
	// Which logical lines sit inside a fenced block, because the
	// predecessor rule only makes sense there.
	inFence := make([]bool, len(logical))
	fenced := false
	for i, ll := range logical {
		if strings.HasPrefix(strings.TrimSpace(ll.text), "```") {
			fenced = !fenced
			continue
		}
		inFence[i] = fenced
	}
	for i, ll := range logical {
		clean := strings.ReplaceAll(ll.text, "`", "")
		at := strings.Index(clean, probe)
		if at < 0 {
			continue
		}
		before := clean[:at]
		// The predecessor, but only for a probe inside a code fence,
		// where a bare word before it really is a command. In prose it
		// is a sentence: the third review found this rule would flag
		// the document's own "Run the probe a second TIME with
		// `command` in front", and that it survived only because a
		// fence line happened to sit in between.
		if inFence[i] && ll.start > 0 {
			prev := strings.TrimSpace(raw[ll.start-1])
			if prev != "" && !strings.HasPrefix(prev, "```") {
				before = strings.ReplaceAll(prev, "`", "") + " " + before
			}
		}
		var found string
		for _, b := range bypasses {
			if b.re.MatchString(before) {
				found = b.name
				break
			}
		}
		if found == "" {
			continue
		}
		t.Errorf("the probe is shown behind %q, which reaches the binary and not the shell's gate:\n  %s", found, strings.TrimSpace(ll.text))
	}

	// And the document has to say so, since an agent that knows only the
	// command will wrap it the moment it wants a timeout around it.
	if !strings.Contains(doc, "Run it bare") {
		t.Error("the document shows the probe without telling the reader to run it bare")
	}
	// A version is only an answer from a shell that has the gate, so the
	// document has to show the check that says so, and each of its two
	// outcomes has to carry its conclusion -- a check with no rule
	// attached is one more command the reader runs and then ignores.
	for _, want := range []string{
		"type clauth",
		"A shell function or an alias** — your shell has the gate",
		"about the pane you have learnt nothing",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("the document never says %q, so the reader cannot tell a loaded gate from an absent one", want)
		}
	}
}

// TestSkillFooterNamesTheDigest holds the footer's claim that the skill
// value it shows is one `version` also prints. The half on this side is
// that the rendered stamp IS skill.Digest(); main's
// TestVersionPrintsTheSkillDigest is the other half.
func TestSkillFooterNamesTheDigest(t *testing.T) {
	if want := "Generated from herdr-draft 0.0.0-test, skill " + skill.Digest() + "."; !strings.Contains(renderedSkill(), want) {
		t.Errorf("the footer does not read %q", want)
	}
}

// TestSkillNamesTheCheckBudget holds the budgets the document promises to
// the ones the binary keeps.
//
// Each number is a fact in several documents -- this one, docs/create.md's
// exit-code section, docs/troubleshooting.md, the v2 spec's amendments and
// docs/manual-smoke.md's recorded runs -- and was held to the constant by
// nothing: changing preflightCheckDeadline to 300s left the ENTIRE suite
// green. This file exists because a document naming a flag `create` does
// not have is worse than no document, and a document naming a budget it
// does not keep is the same class: an agent that reads "thirty seconds"
// decides how long to wait before concluding the create is stuck.
//
// SIXTY is checked too, since #141: exit 5 stopped being only about git,
// and api_key_cmd's budget is the one an agent waiting on a create is most
// likely to be sitting through.
//
// Only this document is asserted against, because only this one is
// rendered from the binary. The guard below is what sends a maintainer to
// the others -- and it covers only preflightCheckDeadline, because the two
// external budgets live in internal/linear and internal/clauth and are
// unexported. Their own packages hold them to the documents, in
// linear.TestTheBudgetsAreWhatTheDocumentsSay and clauth's sibling; a guard
// that could not read the number would be a comment pretending to be a
// test.
func TestSkillNamesTheCheckBudget(t *testing.T) {
	doc := renderedSkill()
	for _, word := range []string{"thirty seconds", "sixty"} {
		if !strings.Contains(doc, word) {
			t.Errorf("the skill never says %q -- a caller cannot tell how long a create waits before it gives up", word)
		}
	}
	if preflightCheckDeadline != 30*time.Second {
		t.Fatalf("the check budget is now %s. Four other documents name it and no test reads them: "+
			"docs/create.md's exit-code section, docs/troubleshooting.md, the v2 spec's #272 "+
			"amendment, and docs/manual-smoke.md's recorded run", preflightCheckDeadline)
	}
}

// frontmatter splits the rendered document into its parsed YAML-ish
// frontmatter and the body.
//
// A hand-rolled `key: value` split rather than a YAML decode, because
// adding a YAML dependency to this module for one test is a worse trade
// than writing eight lines -- and because the properties under test are
// exactly the ones a flat split can check: the fences are there, the keys
// are single-line scalars, and nothing nests.
func frontmatter(t *testing.T, doc string) map[string]string {
	t.Helper()

	if !strings.HasPrefix(doc, "---\n") {
		t.Fatal("the document does not open with a frontmatter fence")
	}
	end := strings.Index(doc[4:], "\n---\n")
	if end < 0 {
		t.Fatal("the frontmatter fence is not closed")
	}

	out := map[string]string{}
	for _, line := range strings.Split(doc[4:4+end], "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			t.Fatalf("frontmatter line is not `key: value`, so it does not parse:\n  %s", line)
		}
		if strings.TrimSpace(key) != key {
			t.Fatalf("frontmatter key is indented, which nests it under something:\n  %s", line)
		}
		out[key] = strings.TrimSpace(value)
	}
	return out
}

// TestSkillFrontmatter holds the two fields that decide whether the skill
// loads at all and whether it ever fires.
func TestSkillFrontmatter(t *testing.T) {
	fm := frontmatter(t, renderedSkill())

	if fm["name"] != skillName {
		t.Errorf("frontmatter name is %q, want %q", fm["name"], skillName)
	}
	desc := fm["description"]
	if len(desc) < 80 {
		t.Errorf("description is %d chars; it is the only thing that makes the skill trigger", len(desc))
	}
	// The trigger must fire on the intent, not on the product name, and
	// must disambiguate from the Agent tool's in-process subagents.
	for _, needle := range []string{"hand", "herdr", "subagent"} {
		if !strings.Contains(strings.ToLower(desc), needle) {
			t.Errorf("description never mentions %q: %s", needle, desc)
		}
	}
}

// skillName is the frontmatter name, the install directory, and -- because
// Claude Code requires those two to be equal -- the single fact the three
// tests below hold three files to.
const skillName = "spawn"

// installDirPattern extracts the <dir> from a
// ~/.claude/skills/<dir>/SKILL.md install path.
var installDirPattern = regexp.MustCompile(`~/\.claude/skills/([A-Za-z0-9_-]+)/SKILL\.md`)

// installDirs returns every install directory named in text.
func installDirs(text string) []string {
	var out []string
	for _, m := range installDirPattern.FindAllStringSubmatch(text, -1) {
		out = append(out, m[1])
	}
	return out
}

// TestSkillInstallDirMatchesItsName is §8.1's "equals the install
// directory the README and the document itself tell the user to create".
// The README's install recipe moved to docs/spawn-skill.md with the rest of
// the user guide; the README is still read, so a recipe that comes back to
// it is held to the same name.
//
// Claude Code loads a skill from <dir>/SKILL.md and takes its identity
// from the frontmatter `name`; when the two disagree the skill does not
// load, and nothing says so -- there is no error, the skill is simply
// never there. So a rename that touches only one of the places is a
// silent break, which is the shape this test exists for. The user guide is
// read from disk rather than embedded for the same reason
// internal/picker/readme_test.go reads its page: it is the copy a user follows.
func TestSkillInstallDirMatchesItsName(t *testing.T) {
	doc := renderedSkill()

	if got := frontmatter(t, doc)["name"]; got != skillName {
		t.Errorf("frontmatter name = %q, want %q", got, skillName)
	}

	dirs := installDirs(doc)
	if len(dirs) == 0 {
		t.Fatal("the document never tells the reader where to install it -- if the recipe moved, move this test with it")
	}
	for _, d := range dirs {
		if d != skillName {
			t.Errorf("the document installs into ~/.claude/skills/%s/ but is named %q", d, skillName)
		}
	}

	// The guide page must give the path; the README may, and whatever it
	// names is held to the same value.
	for _, page := range []struct {
		path     string
		required bool
	}{
		{filepath.Join("..", "..", "docs", "spawn-skill.md"), true},
		{filepath.Join("..", "..", "README.md"), false},
	} {
		text, err := os.ReadFile(page.path)
		if err != nil {
			t.Fatalf("read %s: %v", page.path, err)
		}
		pageDirs := installDirs(string(text))
		if page.required && len(pageDirs) == 0 {
			t.Fatalf("%s never gives the install path -- if that section moved, move this test with it", page.path)
		}
		for _, d := range pageDirs {
			if d != skillName {
				t.Errorf("%s installs into ~/.claude/skills/%s/ but the skill is named %q", page.path, d, skillName)
			}
		}
	}
}

// TestRenderedSkillHasNoFormattingError covers spawn-skill spec §8.2's
// "no %!-shaped formatting error". Render substitutes with ReplaceAll and
// Run writes with Fprint, so there is no format verb to get wrong today
// -- this is what would notice the day somebody reaches for Fprintf and
// hands it a document full of literal % signs.
func TestRenderedSkillHasNoFormattingError(t *testing.T) {
	if i := strings.Index(renderedSkill(), "%!"); i >= 0 {
		t.Errorf("the rendered skill carries a formatting error at byte %d", i)
	}
}

// TestSkillListsEveryDeclaredValue holds the skill's option list to the
// declaration (#209): for each option claude declares, some line of the
// document names its flag and every value it offers, each in backticks. The
// skill tells an agent to CHOOSE among these for every session, so a value
// the declaration gains and the document omits is one no spawned session is
// ever given. TestSkillRecommendsOnlyAcceptedValues is the other direction.
//
// One line, not the whole document, because the whole document names `plan`
// and `auto` in other senses; the line that introduces the flag is where a
// reader looks for what it takes.
func TestSkillListsEveryDeclaredValue(t *testing.T) {
	lines := strings.Split(renderedCore(), "\n")
	opts := agentopts.For("claude")
	if len(opts) == 0 {
		t.Fatal("claude declares no options -- every assertion below would pass vacuously")
	}
	for _, o := range opts {
		if _, ok := flagLine(lines, o); !ok {
			var want []string
			for _, c := range o.Choices {
				want = append(want, "`"+c.Value+"`")
			}
			t.Errorf("no line introduces `--%s ...` with every value claude offers: %s", agentopts.FlagName(o.Name), strings.Join(want, ", "))
		}
	}
}

// flagLine finds the line that introduces o's flag and names every value o
// offers, in backticks.
func flagLine(lines []string, o agentopts.Option) (string, bool) {
	flag := "--" + agentopts.FlagName(o.Name)
	for _, line := range lines {
		if !strings.Contains(line, "`"+flag+" ") {
			continue
		}
		all := true
		for _, c := range o.Choices {
			if !strings.Contains(line, "`"+c.Value+"`") {
				all = false
			}
		}
		if all {
			return line, true
		}
	}
	return "", false
}

// backticked is every `word` on a line, less the flag-shaped ones -- a
// flag's own name is not a value of it.
var backtickedWord = regexp.MustCompile("`([^`\\s]+)`")

func backticked(line string) []string {
	var out []string
	for _, m := range backtickedWord.FindAllStringSubmatch(line, -1) {
		if !strings.HasPrefix(m[1], "-") {
			out = append(out, m[1])
		}
	}
	return out
}

// linesBetween returns the lines from the one starting with from, up to
// and not including the next one starting with to, failing the test when
// either is missing -- the section this test reads has moved, and the test
// must move with it rather than pass on nothing. An empty to runs to the end
// of the document.
func linesBetween(t *testing.T, lines []string, from, to string) []string {
	t.Helper()
	for i, line := range lines {
		if !strings.HasPrefix(line, from) {
			continue
		}
		if to == "" {
			return lines[i:]
		}
		for j := i + 1; j < len(lines); j++ {
			if strings.HasPrefix(lines[j], to) {
				return lines[i:j]
			}
		}
		t.Fatalf("no line starting %q after %q -- if the section moved, move this test with it", to, from)
	}
	t.Fatalf("no line starting %q -- if the section moved, move this test with it", from)
	return nil
}

// TestSkillRecommendsOnlyAcceptedValues is the reverse of the test above:
// every value the skill tells an agent to pass must be one create accepts.
// The places it recommends values are the flag lines, the task table's model
// and effort columns, and the permission-mode guidance. A value the
// declaration drops while the document keeps it is a recommendation create
// refuses with exit 2 -- for `xhigh`, every "judgement" spawn (#209's
// review).
//
// Checked with agentopts.Normalize, which is create's own check, so an alias
// the declaration stops offering still passes for the model: create accepts
// it as a typed model id.
func TestSkillRecommendsOnlyAcceptedValues(t *testing.T) {
	for _, doc := range []struct{ name, text, afterTable, afterModes string }{
		{"the core", renderedCore(), "Take the lower effort", "**Never pass a more permissive"},
		{"the accounts reference", renderedReference("accounts"), "Each row down the table", "These options are claude's."},
	} {
		t.Run(doc.name, func(t *testing.T) {
			checkRecommendedValues(t, strings.Split(doc.text, "\n"), doc.afterTable, doc.afterModes)
		})
	}
}

// checkRecommendedValues holds one document's flag lines, task table and
// permission-mode guidance to the values create accepts. afterTable and
// afterModes start the line that follows each of the last two.
func checkRecommendedValues(t *testing.T, lines []string, afterTable, afterModes string) {
	t.Helper()
	check := func(option, value, where string) {
		if v, err := agentopts.Normalize("claude", option, value); err != nil || v == "" {
			t.Errorf("%s recommends %s `%s`, which create does not accept: %v", where, option, value, err)
		}
	}

	for _, o := range agentopts.For("claude") {
		line, ok := flagLine(lines, o)
		if !ok {
			continue // TestSkillListsEveryDeclaredValue reports it
		}
		for _, v := range backticked(line) {
			check(o.Name, v, "the --"+agentopts.FlagName(o.Name)+" line")
		}
	}

	rows := 0
	for _, row := range linesBetween(t, lines, "| the task | model | effort |", afterTable)[2:] {
		cells := strings.Split(row, "|")
		if len(cells) < 5 {
			continue
		}
		rows++
		for _, v := range backticked(cells[2]) {
			check("model", v, "the task table")
		}
		for _, v := range backticked(cells[3]) {
			check("effort", v, "the task table")
		}
	}
	if rows == 0 {
		t.Fatal("the task table has no rows -- every assertion on it passed vacuously")
	}

	for _, line := range linesBetween(t, lines, "**Permission mode follows who decides first:**", afterModes) {
		for _, v := range backticked(line) {
			check("permission_mode", v, "the permission-mode guidance")
		}
	}
}

// snakeToken is a backticked snake_case word -- the shape of every --json
// key, and of nothing else the document writes in backticks.
var snakeToken = regexp.MustCompile("`([a-z][a-z0-9]*(?:_[a-z0-9]+)+)`")

// jsonKeys is every key --json can print, from jsonReport's own tags and
// those of every object nested in it -- account_usage's windows carry
// utilization_pct and resets_at (#215), and a key inside an object is one
// an agent reads as surely as a top-level one.
func jsonKeys() map[string]bool {
	keys := map[string]bool{}
	var walk func(rt reflect.Type)
	walk = func(rt reflect.Type) {
		for rt.Kind() == reflect.Pointer || rt.Kind() == reflect.Slice {
			rt = rt.Elem()
		}
		// time.Time is a struct, but it marshals as a string.
		if rt.Kind() != reflect.Struct || rt == reflect.TypeOf(time.Time{}) {
			return
		}
		for i := 0; i < rt.NumField(); i++ {
			name, _, _ := strings.Cut(rt.Field(i).Tag.Get("json"), ",")
			if name != "" && name != "-" {
				keys[name] = true
				walk(rt.Field(i).Type)
			}
		}
	}
	walk(reflect.TypeOf(jsonReport{}))
	return keys
}

// TestSkillNamesOnlyRealJSONKeys is TestSkillInventsNoFlag's counterpart for
// the report: every backticked snake_case word in the document is a key
// --json prints, a session option's name (the keys inside agent_options and
// launch_options), or a provenance value no tier name covers. The skill's
// §7 and §8 tell an agent which keys to read before and after a create; a
// key the report does not have is one the agent reads as absent, and
// absent already means something for most of them.
func TestSkillNamesOnlyRealJSONKeys(t *testing.T) {
	allowed := jsonKeys()
	if !allowed["prompt_status"] {
		t.Fatal("jsonKeys() did not find prompt_status -- the reflection is wrong, and every assertion below with it")
	}
	for _, name := range agentopts.Names() {
		allowed[name] = true
	}
	for _, v := range []string{provenanceExtraArgs} {
		allowed[v] = true
	}

	for i, line := range strings.Split(renderedSkill(), "\n") {
		for _, m := range snakeToken.FindAllStringSubmatch(line, -1) {
			if !allowed[m[1]] {
				t.Errorf("line %d names `%s`, which is not a --json key, an option name, or a provenance value:\n  %s", i+1, m[1], line)
			}
		}
	}
}

// TestSkillShowsTheWholeArgumentList holds the skill to #219's rule: the
// owner sees every argument the agent will start with before approving.
// TestSkillNamesOnlyRealJSONKeys proves only that a key the skill names is
// real. This proves the skill says to read agent_args and show it at each
// point where it matters: the first dry run's reading list, the preview
// itself, the question when an argument changes permissions, the path where
// the user named everything and no question is asked, and the check after
// the create. Without any one of them, an argument that skips permission
// prompts can be read and never shown, or never read at all.
func TestSkillShowsTheWholeArgumentList(t *testing.T) {
	for _, where := range []struct {
		name, topic, from, to string
		want                  []string
	}{
		{"the first dry run's reading list", "confirm", "**1. Dry-run it without the option flags.**", "**2. Choose the three options**", []string{"`agent_args`"}},
		{"the preview", "confirm", "- in its **preview**", "- in its **description**", []string{"`agent_args`"}},
		{"the rule for an argument that changes permissions", "confirm", "**Then ask.**", "A label is not reviewable.", []string{"permission", "in the question itself"}},
		{"the path where the user already answered", "confirm", "Then honour whichever they pick.", "", []string{"dry run", "`agent_args`"}},
		{"the check after the create", "result", "## 8. Read the result", "**The ids name the agent, not the space.**", []string{"`agent_args`"}},
	} {
		text := strings.Join(linesBetween(t, strings.Split(renderedReference(where.topic), "\n"), where.from, where.to), "\n")
		for _, w := range where.want {
			if !strings.Contains(text, w) {
				t.Errorf("%s never says %q", where.name, w)
			}
		}
	}
}

// TestSkillSaysWhenASessionIsAWorker holds the skill to --worker's rule at
// the three points an agent meets it. TestSkillNamesEveryCreateFlag proves
// only that the flag is named somewhere, and a flag named without its rule
// is worse than one left out: marking is what takes a session's questions
// away from the user, so an agent that marks a session the user was meant
// to talk to has hidden it, and one that never reads the mark's outcome
// believes it has a worker when it has not.
func TestSkillSaysWhenASessionIsAWorker(t *testing.T) {
	for _, where := range []struct {
		name, topic, from, to string
		want                  []string
	}{
		{
			"the rule for when to pass it", "confirm",
			"`--worker` says the new session reports to **you**", "## 7. Dry-run once, create, ask only on an exception",
			// Whose session it is; the one mode that is never a worker's;
			// what the flag needs; and what to do when that is missing.
			// The skill names no second refusal here: a create whose
			// config.toml was never read is refused for the plugin's
			// environment before --worker is looked at.
			[]string{"you will read", "`plan`-mode", "`[worker] mark_cmd`", "drop the flag"},
		},
		{
			"the first dry run's reading list", "confirm",
			"**1. Dry-run it without the option flags.**", "**2. Choose the three options**",
			[]string{"`worker`", "`lead_pane_id`"},
		},
		{
			"the check after the create", "result",
			"## 8. Read the result", "**On another machine, the ids are that machine's.**",
			// Absent is the third answer: a failed create whose session was kept.
			[]string{"`marked`", "`mark_error`", "not a worker", "never marked"},
		},
	} {
		text := strings.Join(linesBetween(t, strings.Split(renderedReference(where.topic), "\n"), where.from, where.to), "\n")
		for _, w := range where.want {
			if !strings.Contains(text, w) {
				t.Errorf("%s never says %q", where.name, w)
			}
		}
	}
}

// thresholdPattern is the skill stating a usage threshold: "at or above
// 95%", or a bare "above 95%" that has lost its "at or".
var thresholdPattern = regexp.MustCompile(`(at or )?above (\d+(?:\.\d+)?%)`)

// TestSkillStatesTheUsageThreshold holds the skill's "nearly out" to the
// popup's (#215): clauth.WarnThreshold, the one constant the account row
// warns at, and warns AT -- the row's comparison is >=. So every threshold
// the skill states is "at or above" that number: a skill that tells a
// spawning agent to worry at 90% while the popup says nothing until 95%,
// or that lets a window sitting at exactly 95% pass, fails here instead
// of in front of a user.
func TestSkillStatesTheUsageThreshold(t *testing.T) {
	want := fmt.Sprintf("%g%%", clauth.WarnThreshold)
	found := thresholdPattern.FindAllStringSubmatch(renderedSkill(), -1)
	if len(found) == 0 {
		t.Fatalf("the skill never states the usage threshold (at or above %s)", want)
	}
	for _, m := range found {
		if m[1] == "" || m[2] != want {
			t.Errorf("the skill says %q; the popup warns at or above %s", m[0], want)
		}
	}
}

// TestSkillWeighsTheAccountUsage holds the skill to #215's rule as #250
// corrected it: the first dry run's account_usage is read, it feeds
// section 5's cost judgement, and a window at the threshold reaches the
// question the user answers -- with the right remedy for the window it is.
//
// The rule's two branches are pinned in ORDER as well as by their words. A
// bare list of phrases pins vocabulary only: #250's review swapped the two
// branches wholesale -- offering another account while the window still had
// room, and a cheaper model once it was spent -- and every phrase the test
// required was still present, so it stayed green.
func TestSkillWeighsTheAccountUsage(t *testing.T) {
	for _, where := range []struct {
		name, topic, from, to string
		want                  []string
		// order is phrases that must appear, each after the one before it.
		order []string
	}{
		{name: "the first dry run's reading list", topic: "confirm", from: "**1. Dry-run it without the option flags.**", to: "**2. Choose the three options**", want: []string{"`account_usage`"}},
		{
			name: "section 5's cost judgement", topic: "accounts",
			from: "**Model and effort follow the shape of the task:**",
			to:   "**Keep the user's own model id.**",
			// Section 5 states the ranking itself. Pointing at section 7 sent
			// the agent to a rule nested under a window branch it is not
			// necessarily in, and "take the lower" here means the lower ROW,
			// which is the move section 7 ranks second (#258).
			want:  []string{"`account_usage`", "limits the model"},
			order: []string{"take the lower", "step the effort down", "before taking a row up"},
		},
		// Its own paragraph, not the whole of "Then ask": that section also
		// says "once, in the question" about the exports.
		{
			name: "the rule for a window at the threshold", topic: "accounts",
			from: "**If a window in `account_usage`",
			to:   "",
			want: []string{
				"say so in the question", "when it resets",
				// While a label-less window has room, cheaper spends what is
				// left more slowly; at 100% only another account or the reset
				// changes anything, and waiting is not something create does.
				"what you would have picked otherwise",
				"creates nothing",
				// A move the table does not offer is not a move: the mechanical
				// row at `low` has neither, and `haiku` is not an escape from
				// that (#258). Pinned as the negation, because a bare mention
				// of the model survived inverting the rule.
				"`haiku` is in no row of it", "keep that step inside the row's own two efforts",
				"not yours to take lower",
				// An agent told to offer another account needs a way to find
				// one, and a way to tell a candidate from an unknown.
				"`clauth status --json`", "not a candidate", "unknown rather than free",
			},
			// Each phrase occurs once, so the first match is the right one.
			order: []string{
				// A model-labelled window is escaped by another model, whatever
				// its level -- the case #250's first draft broke.
				"label names a model", "escaped by not picking that model",
				// Only a window that caps every model reaches the step-down
				// question at all, and only at 100% does the step down go off.
				"no model in its label", "does not raise the cap",
				"While there is room", "put that cheaper configuration first",
				// The ranking belongs to the has-room branch, between the sentences
				// above and the 100% one below: #258's review moved the whole
				// passage into the 100% branch -- where the document says the step
				// down is off -- and every required phrase was still present.
				"Step the effort down before taking a row up",
				"only when it names a smaller model", "Some configurations have neither move",
				"At 100%", "another account and waiting for the reset",
			},
		},
	} {
		// One line, so a phrase the prose wraps still matches.
		text := strings.Join(strings.Fields(strings.Join(linesBetween(t, strings.Split(renderedReference(where.topic), "\n"), where.from, where.to), " ")), " ")
		for _, w := range where.want {
			if !strings.Contains(text, w) {
				t.Errorf("%s never says %q", where.name, w)
			}
		}
		for i, w := range where.order {
			at := strings.Index(text, w)
			if at < 0 {
				t.Errorf("%s never says %q", where.name, w)
				break
			}
			if i > 0 && at < strings.Index(text, where.order[i-1]) {
				t.Errorf("%s says %q before %q; the two branches have swapped", where.name, w, where.order[i-1])
			}
		}
	}
}

// TestSkillSaysWhatADryRunCannotSettle holds the three facts a clean dry
// run does not carry, each where the reader is standing when they need it
// (#349, #350, #351).
//
// All three were found the same way, by a session that dry-ran clean and
// then watched the create fail or land wrong, so the shape of the defect
// is the same each time: advice that is correct, followed correctly, with
// the fact underneath it missing. That is why each is pinned to its own
// SECTION rather than to the document -- a sentence about the spend cap
// filed anywhere but beside `account_usage` is a sentence nobody reaches
// while reading a clean `account_usage`.
func TestSkillSaysWhatADryRunCannotSettle(t *testing.T) {
	for _, where := range []struct {
		name, topic, from, to string
		want                  []string
	}{
		{
			// #351: the placement advice was right; what it never said is
			// that a session without a worktree has no repo grouping to
			// place, whatever the flag. Sibling sessions with worktrees
			// are what made overriding the rule look safe, so the
			// document names that reasoning too.
			name: "section 4 on what a --no-worktree session cannot be grouped by", topic: "placement",
			from: "**A `--no-worktree` session also loses the grouping.**",
			to:   "**Any other existing workspace can be named outright:**",
			want: []string{
				"worktree metadata", "`herdr workspace list`",
				"no `--placement` value puts it back",
				"the grouping belongs to the\nworkspace",
				"Sibling sessions that have both are no\nguide",
			},
		},
		{
			// #349 and #350 together: the two refusals a resolved account
			// can still meet, and the probe that answers for the second.
			// The probe's own spelling is TestSkillProbesAnAccountBare's.
			name: "section 5 on an account that resolves but cannot launch", topic: "accounts",
			from: "**An account that resolves is not an account that can launch.**",
			to:   "If the user has not said anything about accounts",
			want: []string{
				"monthly spend cap is not a usage window",
				"`account_usage` reports\n  the windows and nothing else",
				"refused by whatever stands in for the launcher in\n  the pane's shell",
				// The observed refusal, and that it is account-wide: on
				// its own the quote reads as one more per-account gate.
				"`clauth: refused — the tenants file cannot be trusted",
				"may refuse one\n  account or every account",
				// What follows from each kind of refusal, which is the
				// part an agent acts on: offering another account against
				// an account-wide refusal is the wrong move.
				"One that names no account, like the\none above, rules out every account",
				"nothing fails until the detection step\n  gives up — thirty seconds by default",
			},
		},
		{
			// #349: section 7 builds the whole quota ritual on this
			// object, so the limit of what it models belongs in the
			// sentence that describes it, not in a footnote.
			name: "section 7's account_usage reading", topic: "confirm",
			from: "- `account_usage`: how full the account the session would bill is.",
			to:   "**2. Choose the three options**",
			want: []string{
				"covers those\n  windows and nothing else",
				"not a promise the session\n  will start",
			},
		},
		{
			// #349 item 3: the pane read already told the agent to look
			// for a trust dialog and a login chooser. This screen reports
			// `sent`, truthfully, which is what makes it the one worth
			// showing rather than describing.
			name: "section 8's pane read", topic: "result",
			from: "**Finish by looking at the pane**",
			to:   "",
			want: []string{
				"spend-limit dialog",
				"You've hit your monthly spend limit",
				"Adjust monthly spend limit",
				"hand over and not one to clear",
			},
		},
		{
			// A detection timeout is the shape the refusal arrives in,
			// and it reads as a slow agent. Exit 1 also means something
			// was created, which the retry advice has to account for.
			name: "section 8 on a detection timeout", topic: "result",
			from: "**A failure at the detection step is not a slow agent.**",
			to:   "**Check `launch_options` and `agent_args`",
			want: []string{
				"no agent ever appeared",
				"the pane's\nshell refused it",
				// Not "a workspace and a tab exist": that is untrue for
				// three of the four placements, and the contract used to
				// pin the over-claim (#352's second review). The third
				// review then found the replacement omitted `new-space`
				// and ignored --on-failure clean, so all five outcomes
				// are named here.
				"under the default\n`--on-failure keep`",
				"with `new-space`, a bare\ntop-level workspace",
				"if you passed `--on-failure clean`, read the clean's own fields",
				"Re-running the create gets the same refusal",
				"if it names none, no other\naccount launches either",
				// The pane this paragraph is about is the one `herdr
				// agent read` cannot resolve, so the section's own
				// closing command is the wrong one here and the
				// document has to say which is right.
				"herdr pane read",
				// Quoted rather than backticked, as the document spells
				// every other herdr error code: TestSkillNamesOnlyRealJSONKeys
				// reads a backticked snake_case word as a --json key.
				`"agent_not_found"`,
			},
		},
	} {
		text := strings.Join(linesBetween(t, strings.Split(renderedReference(where.topic), "\n"), where.from, where.to), "\n")
		for _, w := range where.want {
			if !strings.Contains(text, w) {
				t.Errorf("%s never says %q", where.name, w)
			}
		}
	}
}

// unquotedBracketModel is a --model value with a `[` in it that no quote
// protects: the shape #72 was, typed into a shell.
var unquotedBracketModel = regexp.MustCompile(`--model\s+[^'"\s]\S*\[`)

// TestSkillQuotesBracketedModelIDs holds the one piece of shell the skill
// asks an agent to type that a shell will mangle: a model id carrying a
// variant in brackets, `claude-opus-5[1m]`, which section 5 tells an agent
// to pass as it stands. Unquoted, zsh refuses the whole command ("no matches
// found") and bash replaces it with any file in the working directory the
// pattern matches (#209's tabletop). So the document must show it quoted,
// and must never show it unquoted after --model.
func TestSkillQuotesBracketedModelIDs(t *testing.T) {
	doc := renderedSkill()
	if !strings.Contains(doc, "--model 'claude-opus-5[1m]'") {
		t.Error("the skill never shows a bracketed model id quoted for the shell: --model 'claude-opus-5[1m]'")
	}
	for i, line := range strings.Split(doc, "\n") {
		if unquotedBracketModel.MatchString(line) {
			t.Errorf("line %d passes a bracketed model id unquoted:\n  %s", i+1, line)
		}
	}
}

// TestSkillAddressesARemoteSessionThroughItsMachine: a session on another
// machine reports that machine's ids (machine spec §3.1: `w3` exists on
// each server independently), so every follow-up the skill teaches --
// reading the pane, resending a prompt -- has to go through `herdr
// --machine <machine.id>`. Without it an agent reads, and resends into, a
// pane of some unrelated session on THIS machine.
func TestSkillAddressesARemoteSessionThroughItsMachine(t *testing.T) {
	doc := renderedSkill()
	for _, want := range []string{
		"herdr --machine <machine.id> pane read",
		"herdr --machine <machine.id> agent read",
		"herdr --machine <machine.id> agent prompt",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("the skill never shows %q", want)
		}
	}
}

// TestSkillSaysWhatAnUnsetBaseIsOnAnotherMachine: the skill promises that
// an unset --base, or HEAD, is "your current commit". On another machine it
// is origin's default branch instead (machine.RemoteBase, machine spec
// §6.4), so an agent continuing from its own pushed branch has to name it
// -- and the skill has to say so, or the promise sends it the wrong way
// (independent review #4).
func TestSkillSaysWhatAnUnsetBaseIsOnAnotherMachine(t *testing.T) {
	doc := strings.Join(strings.Fields(renderedSkill()), " ")
	for _, want := range []string{
		"an unset `--base`, or `HEAD`, is origin's default branch there, not your current commit",
		"`--base origin/<your-branch>`",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("the skill never says %q", want)
		}
	}
}
