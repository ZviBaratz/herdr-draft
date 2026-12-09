package app

import (
	"strings"

	"github.com/ZviBaratz/herdr-draft/internal/form"
)

// The line after a landing (suggest spec §9.5): what the suggestion did to
// the project row, the model's reason, and what ⌃G does next.
//
// The words before the reason are herdr-draft's, and the model cannot write
// them: it names a project, and the line says what the form did with it. The
// reason arrives already on one line, its quotation marks made single and
// nothing in it that cannot be seen (suggest.Answer.Reason).

// The line's words (suggest spec §9.5).
const (
	landedMark          = "✦ "
	landedPartSeparator = " · "
	movedToWords        = "moved to "
	backToWords         = "back to "
	staysInWords        = "stays in "
	noneStandsOutWords  = "no project stands out"
	noMapWords          = "no project map yet"
	soItStaysWords      = ", so it stays "
	landedUndoKey       = "⌃G undo"
	landedAskAgainKey   = "⌃G suggest again"
	reasonQuote         = `"`
	cutPathPrefix       = "…/"
)

// landedKind is what a landing did to the project row.
type landedKind int

const (
	// landedMoved moved the row to another project than the user's own.
	landedMoved landedKind = iota
	// landedBack took the row back to the user's own project, after an
	// earlier suggestion had moved it. The row then carries no mark, so the
	// line has to say it.
	landedBack
	// landedStays named the project the row was on, or one the user had
	// chosen, which no answer moves.
	landedStays
	// landedNoneStandsOut named no project.
	landedNoneStandsOut
	// landedNoMap named no project, with no project map to choose from.
	landedNoMap
)

// landedLine is the footer after s landed, with rowBefore the project the
// row was on before it did.
func (m Model) landedLine(s suggestion, rowBefore string) form.FooterStatus {
	project := m.dir.Value()
	kind := landedStays
	var named, reason string
	mapFound := true
	if s.asked != nil {
		named, reason, mapFound = s.asked.named, s.asked.answer.Reason, s.asked.mapFound
	}
	switch {
	case project != m.landing.own.project:
		kind = landedMoved
	case rowBefore != project:
		kind = landedBack
	case named != "":
		kind = landedStays
	case !mapFound:
		kind = landedNoMap
	default:
		kind = landedNoneStandsOut
	}
	key := landedUndoKey
	if m.prompt.Value() != m.ask.landedPrompt {
		// Edited during the wait: ⌃G asks about the new text (suggest spec
		// §9.5).
		key = landedAskAgainKey
	}
	return landedLineRungs(kind, form.CollapseHome(project, m.homeDir), reason, key)
}

// landedLineRungs are the line's forms, widest first (suggest spec §9.5). In
// a narrow popup the reason goes first. Then the path is cut from its left,
// keeping the directory's own name, and `so it stays …` goes whole. The key
// is the status's Tail, which the footer keeps whole even past the last
// rung; for a project the session moved to or back to, so is its name, and
// the words before it go first.
func landedLineRungs(kind landedKind, path, reason, key string) form.FooterStatus {
	tail := landedPartSeparator + key
	line := func(head string, withReason bool) string {
		parts := landedMark + head
		if withReason && reason != "" {
			parts += landedPartSeparator + reasonQuote + reason + reasonQuote
		}
		return parts + tail
	}

	var heads []string
	switch kind {
	case landedNoneStandsOut, landedNoMap:
		words := noneStandsOutWords
		if kind == landedNoMap {
			words = noMapWords
		}
		heads = []string{words + soItStaysWords + path, words}
	default:
		words := map[landedKind]string{landedMoved: movedToWords, landedBack: backToWords, landedStays: staysInWords}[kind]
		for _, shown := range pathsCutFromTheLeft(path) {
			heads = append(heads, words+shown)
		}
	}

	rungs := []string{line(heads[0], true)}
	for _, head := range heads {
		rungs = append(rungs, line(head, false))
	}
	if kind == landedMoved || kind == landedBack {
		cut := pathsCutFromTheLeft(path)
		name := cut[len(cut)-1]
		rungs = append(rungs, landedMark+name+tail)
		tail = name + tail
	}
	return form.FooterStatus{Rungs: rungs, Tail: tail}
}

// pathsCutFromTheLeft is path, then path with one more leading directory
// cut each time, down to `…/` and its own name.
func pathsCutFromTheLeft(path string) []string {
	shown := []string{path}
	segments := strings.Split(strings.TrimSuffix(path, "/"), "/")
	for i := 1; i < len(segments); i++ {
		rest := strings.Join(segments[i:], "/")
		if rest == "" {
			continue
		}
		shown = append(shown, cutPathPrefix+rest)
	}
	return shown
}
