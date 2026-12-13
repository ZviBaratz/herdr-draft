// Package skill holds the agent-facing documents the `skill` verb prints:
// the spawn skill, the references `herdr-draft skill <topic>` prints beside
// it, and the map-projects skill (suggest spec §12), and nothing else. It imports nothing from the rest of this
// module -- the document is prose about a CLI, so the package that
// holds it must not grow a dependency on the code that CLI drives. The
// tests that hold the prose to that code live in package create instead,
// which is the only place the usage string and the prompt-status
// constants are visible (spec 2026-09-16 §8.1).
//
// It performs no I/O beyond what Run is handed: the writers, os.Executable
// and, since `--check` (#311), the one read of the installed file. Each
// arrives as a parameter from package main, which is what keeps every
// path here testable without a filesystem.
package skill

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// spawnSkillFile is the shipped document but for classGuidance and
// modelGuidance: the core an agent carries for the rest of its session once
// it loads the skill. It holds the rules every spawn needs and none of the
// evidence, and it sends the reader to a reference for the steps of a rare
// case, such as a branch that exists (its size is held by
// TestCoreStaysSmall). Embedded rather than generated so the prose is
// reviewed as prose and reads like the rest of this repository's
// documentation.
//
//go:embed spawn_skill.md
var spawnSkillFile string

// modelGuidance says which model and effort suit which task. It is a file of
// its own because two readers need the one text: an agent spawning a session,
// through this skill, and the model that suggests a session's configuration,
// through internal/suggest (suggest spec §8.2).
//
//go:embed model_guidance.md
var modelGuidance string

// ModelGuidance is the skill's passage on choosing a model and an effort.
func ModelGuidance() string { return modelGuidance }

// classGuidance is the table of classes of work `create --class` takes, and
// what each starts (policy spec §3, §8). It is a file of its own, beside
// modelGuidance and not inside it, because only one reader may have it: an
// agent spawning a session names a class and `create` applies the seat rule,
// while the model that suggests a session's configuration cannot apply that
// rule, so internal/suggest keeps sending modelGuidance alone.
//
//go:embed class_guidance.md
var classGuidance string

// spawnSkillDoc is the whole document, with classGuidance and modelGuidance
// in their places. Everything below reads this one, the digest included, so a
// change to either makes an installed copy stale like any other change to the
// skill.
var spawnSkillDoc = strings.NewReplacer(
	classGuidancePlaceholder, classGuidance,
	modelGuidancePlaceholder, modelGuidance,
).Replace(spawnSkillFile)

// The lines of spawn_skill.md that classGuidance and modelGuidance replace,
// each with its line break, since each file ends with one.
const (
	classGuidancePlaceholder = "{{CLASS_GUIDANCE}}\n"
	modelGuidancePlaceholder = "{{MODEL_GUIDANCE}}\n"
)

// mapProjectsSkillDoc is the skill that writes the map of the user's
// projects the suggester reads, and improves it from the record of
// corrections (suggest spec §11, §12). It is a skill of its own rather than a
// reference: it is installed, and run in an ordinary agent session that has
// nothing to do with spawning.
//
//go:embed map_projects_skill.md
var mapProjectsSkillDoc string

// document is one installable skill: its name, which is both its directory
// and the name in its front matter, and which --check tells the two apart by
// (suggest spec §12, documentFor), the argument that prints
// it, "" for the spawn skill, which `skill` alone prints, and its source.
type document struct {
	name   string
	verb   string
	source string
}

var (
	spawnSkill       = document{name: "spawn", source: spawnSkillDoc}
	mapProjectsSkill = document{name: "map-projects", verb: "map-projects", source: mapProjectsSkillDoc}
)

// installedDocuments are the skills --check knows.
var installedDocuments = []document{spawnSkill, mapProjectsSkill}

// documentFor is the skill the file at path should be a copy of, which
// --check compares it with. It is the first that says which: the directory it
// is installed in (`skills/<name>/SKILL.md`), the name in its front matter, the
// digest in its stamp, and only then the spawn skill, which every file was
// before there were two.
//
// The order matters because a wrong answer is worse than a stale verdict: the
// verdict prints a command to regenerate the file, and a skill whose name
// differs from its directory's is one Claude Code skips without a word. So the
// directory decides first. The spawn skill written into skills/map-projects/
// by a command missing its verb is then stale, with the command that puts the
// map skill back, rather than current (reviews 1 and 2 of #420). A file
// mangled past its name, such as one an editor saved with CRLF line endings,
// still has its directory.
func documentFor(installed, path string) document {
	// A relative path names its directory too: `--check SKILL.md` run inside
	// skills/map-projects/ is about the map skill.
	if absolute, err := filepath.Abs(path); err == nil {
		path = absolute
	}
	if doc, isKnown := documentNamed(filepath.Base(filepath.Dir(path))); isKnown {
		return doc
	}
	if doc, isKnown := documentNamed(frontMatterName(installed)); isKnown {
		return doc
	}
	if stamp := stampPattern.FindStringSubmatch(installed); stamp != nil {
		for _, doc := range installedDocuments {
			if doc.digest() == stamp[2] {
				return doc
			}
		}
	}
	return spawnSkill
}

// documentNamed is the skill called name, if there is one.
func documentNamed(name string) (document, bool) {
	for _, doc := range installedDocuments {
		if doc.name == name {
			return doc, true
		}
	}
	return document{}, false
}

// digest is Digest for this document.
func (d document) digest() string { return digestOf(d.source) }

// render is Render for this document.
func (d document) render(binPath, version string) string {
	return substitute(d.source, binPath, version, d.digest())
}

// printCommand is the command that prints this document, quoted for a shell.
func (d document) printCommand(binPath string) string {
	command := shellQuote(binPath) + " skill"
	if d.verb != "" {
		command += " " + d.verb
	}
	return command
}

// frontMatterName reads `name:` from the front matter text opens with, or ""
// when it has none. It reads as YAML does, as far as a name needs: either line
// ending, and the value bare or quoted.
func frontMatterName(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	body, isFenced := strings.CutPrefix(text, frontMatterFence+"\n")
	if !isFenced {
		return ""
	}
	for line := range strings.Lines(body) {
		line = strings.TrimRight(line, "\r\n")
		if line == frontMatterFence {
			return ""
		}
		if value, isName := strings.CutPrefix(line, "name:"); isName {
			return strings.Trim(strings.TrimSpace(value), `"'`)
		}
	}
	return ""
}

// frontMatterFence opens and closes a skill's front matter.
const frontMatterFence = "---"

// referenceFiles holds the detail moved out of the core, one file a topic.
// The binary prints them rather than the install writing them beside
// SKILL.md: the install stays one redirected file, and a reference is
// always the running binary's own, so it cannot go stale.
//
//go:embed references/*.md
var referenceFiles embed.FS

// referenceTopics are the topics `herdr-draft skill <topic>` accepts, in the
// order of the core's sections they extend.
var referenceTopics = []string{"setup", "placement", "accounts", "confirm", "result"}

// Topics returns the reference topics, in the core's section order.
func Topics() []string { return slices.Clone(referenceTopics) }

// The three placeholders Render substitutes. Constants because each is
// written in the markdown and read here, and a typo in one of them is not
// a compile error -- it is a document that ships with `{{VERSION}}` in it.
// TestRenderSubstitutesEveryPlaceholder's `{{` check is what catches that.
const (
	binPlaceholder     = "{{HERDR_DRAFT_BIN}}"
	versionPlaceholder = "{{VERSION}}"
	digestPlaceholder  = "{{DIGEST}}"
)

// Digest identifies the core's content, which the version cannot (#311):
// within one unreleased version the document changed 26 times in six days
// while every copy of it, current or not, said the same version.
//
// It hashes the embedded SOURCE -- the template, with the class table and the
// model guidance in place and the three placeholders above still in it -- not
// a render. That
// is what breaks the circularity of a document carrying its own hash: the
// source holds the literal `{{DIGEST}}`, never the digest, so hashing it is
// well defined, and the footer says what the hash covers. It also makes the
// digest one value per build rather than one per machine, which is what lets
// `herdr-draft version` print it without knowing where the reader installed
// their copy. What it deliberately does not cover -- the binary path and the
// version, the two values a render fills in -- `--check` compares directly.
// Nor does it cover the references: no installed file holds them.
func Digest() string { return spawnSkill.digest() }

// digestOf is Digest over any text, so a test can show the digest moves
// with the content without editing the embedded document.
func digestOf(doc string) string {
	sum := sha256.Sum256([]byte(doc))
	return hex.EncodeToString(sum[:])[:12]
}

// Render returns the skill document with binPath and version substituted.
//
// binPath is baked in rather than left as a bare command name because the
// binary is NOT on PATH: it lives inside the plugin's install root, which
// herdr owns. Finding that root takes a `herdr plugin list --json` lookup
// (its `plugin_root`; spawn-skill spec §2.2's claim that there was no
// such lookup is corrected there, #167), and the binary printing the
// document already knows the answer, so it says so and no agent has to
// repeat the lookup. The consequence is deliberate: the rendered file is
// machine-specific, and is regenerated after an upgrade, when its version
// is stale, or after a switch between a GitHub install and a linked one,
// which moves it.
func Render(binPath, version string) string {
	return spawnSkill.render(binPath, version)
}

// RenderReference returns the reference for topic with the same values
// substituted, or an error when there is no such topic.
func RenderReference(topic, binPath, version string) (string, error) {
	if !slices.Contains(referenceTopics, topic) {
		return "", fmt.Errorf("no reference named %q", topic)
	}
	reference, err := referenceFiles.ReadFile("references/" + topic + ".md")
	if err != nil {
		return "", fmt.Errorf("read the %s reference: %w", topic, err)
	}
	return substitute(string(reference), binPath, version, Digest()), nil
}

// substitute fills the three placeholders in one of this package's documents.
// A reference carries the spawn skill's digest, since no installed file holds
// it; each skill carries its own.
func substitute(doc, binPath, version, digest string) string {
	return strings.NewReplacer(
		binPlaceholder, binPath,
		versionPlaceholder, version,
		digestPlaceholder, digest,
	).Replace(doc)
}

// fallbackBinName is what the document says when os.Executable fails --
// rare (it needs a platform that cannot answer at all), and survivable:
// the reader gets a working document naming a command they can put on
// PATH themselves, rather than no document.
const fallbackBinName = "herdr-draft"

// usage is the verb's own, printed on a usage error. Short because the
// verb is: two forms print, one form checks.
var usage = "usage: herdr-draft skill                   print the spawn skill\n" +
	"       herdr-draft skill <topic>           print one of its references: " + strings.Join(referenceTopics, ", ") + "\n" +
	"       herdr-draft skill " + mapProjectsSkill.verb + "      print the skill that writes the map of your projects\n" +
	"       herdr-draft skill --check <path>    exit 0 if <path> is what this binary would print,\n" +
	"                                           1 if it is stale, 2 if that cannot be answered\n"

// Run is the `skill` verb. With no arguments it writes the rendered spawn
// skill to stdout and returns 0; with a reference topic, that reference; with
// `map-projects`, the map-projects skill. With `--check <path>` it compares
// the file at path against the render of the skill it should be a copy of
// (documentFor) instead (#311), and returns 0 when they match, 1 when they do not, and 2
// for a usage error or a file it could not read.
//
// exe is os.Executable in production and a fake in tests. When it fails,
// the document is still written -- with fallbackBinName -- and the reason
// goes to STDERR, never stdout: the documented install is
// `herdr-draft skill > ~/.claude/skills/spawn/SKILL.md`, so a warning on
// stdout would land inside the skill file, above its frontmatter fence,
// and break the file this verb exists to produce.
//
// readFile is os.ReadFile in production, and is only called for --check.
func Run(args []string, stdout, stderr io.Writer, exe func() (string, error), readFile func(string) ([]byte, error), version string) int {
	var checkPath, topic string
	printed := spawnSkill
	switch {
	case len(args) == 0:
	case len(args) == 1 && args[0] == mapProjectsSkill.verb:
		printed = mapProjectsSkill
	case len(args) == 1 && slices.Contains(referenceTopics, args[0]):
		topic = args[0]
	case len(args) == 2 && args[0] == "--check":
		checkPath = args[1]
	case len(args) == 1 && (args[0] == "-h" || args[0] == "--help" || args[0] == "help"):
		fmt.Fprint(stdout, usage)
		return 0
	default:
		fmt.Fprint(stderr, usage)
		return 2
	}

	bin, err := exe()
	if err != nil && checkPath != "" {
		// Every render names the binary's path, so without it there is
		// nothing to compare against: checking the fallback name would call
		// a correct copy stale and offer to replace its working path with a
		// bare command name. Unknown is not stale.
		fmt.Fprintf(stderr, "herdr-draft skill --check: could not resolve this binary's own path (%v), which the document names -- no verdict\n", err)
		return 2
	}
	if err != nil {
		bin = fallbackBinName
		fmt.Fprintf(stderr,
			"herdr-draft skill: could not resolve this binary's own path (%v) -- the document names %q instead; put the binary on PATH under that name, or edit the path in the installed file\n",
			err, fallbackBinName)
	}
	if topic != "" {
		reference, err := RenderReference(topic, bin, version)
		if err != nil {
			fmt.Fprintf(stderr, "herdr-draft skill: %v\n", err)
			return 2
		}
		fmt.Fprint(stdout, reference)
		return 0
	}
	if checkPath == "" {
		fmt.Fprint(stdout, printed.render(bin, version))
		return 0
	}
	return check(stdout, stderr, readFile, checkPath, bin, version)
}

// stampPattern reads the footer's "Generated from" line back out of an
// installed copy, so a stale verdict can say which part moved. A copy
// that predates #311 has the version and no digest, and does not match.
var stampPattern = regexp.MustCompile(`Generated from herdr-draft (\S+), skill ([0-9a-f]+)`)

// check is `--check`. The verdict itself is a byte comparison with the
// render of the skill the file should be a copy of (documentFor), so nothing
// the stamp misses can make a stale copy pass; the stamp is read only to
// explain a mismatch. documentFor only chooses what to compare with: a file
// installed as one skill and holding the other is stale either way. Both verdicts go to stdout, because
// a stale copy is the answer to the question asked, not an error; stderr
// is for the cases with no answer at all.
func check(stdout, stderr io.Writer, readFile func(string) ([]byte, error), path, bin, version string) int {
	installed, err := readFile(path)
	if err != nil {
		fmt.Fprintf(stderr, "herdr-draft skill --check: %v\n", err)
		return 2
	}
	doc := documentFor(string(installed), path)
	if string(installed) == doc.render(bin, version) {
		fmt.Fprintf(stdout, "%s: current -- it is what %s prints (herdr-draft %s, skill %s)\n",
			path, doc.printCommand(bin), version, doc.digest())
		return 0
	}

	var why []string
	if m := stampPattern.FindStringSubmatch(string(installed)); m == nil {
		why = append(why, "it carries no skill digest, so it was generated before herdr-draft stamped one")
	} else {
		if m[1] != version {
			why = append(why, fmt.Sprintf("it was generated by version %s, and this binary is %s", m[1], version))
		}
		if m[2] != doc.digest() {
			why = append(why, fmt.Sprintf("it was generated from a different skill source (skill %s, and this binary's is %s)", m[2], doc.digest()))
		}
	}
	if !strings.Contains(string(installed), `"`+bin+`"`) {
		why = append(why, fmt.Sprintf("it names a different binary path (this binary is %s)", bin))
	}
	if len(why) == 0 {
		why = append(why, "it has been edited since it was generated")
	}
	fmt.Fprintf(stdout, "%s: stale -- %s. Regenerate it:\n    %s > %s\n",
		path, strings.Join(why, "; "), doc.printCommand(bin), shellQuote(path))
	return 1
}

// shellQuote single-quotes s for a POSIX shell. The regenerate command is
// printed to be pasted, and inside double quotes $ and ` still expand.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
