package plan

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ZviBaratz/herdr-draft/internal/herdrc"
)

// A stall does not always leave an empty input box (#371).
//
// #132 measured the stall's dominant cause on 2026-09-09: for a second or so
// after a trust dialog clears, Claude Code reports ready while its TUI is not
// accepting input, herdr's typing goes nowhere, and the pane is left with an
// empty buffer. Sending again then delivers the prompt exactly once. On
// 2026-11-16 a stall left the opposite: the TEXT was accepted and herdr's
// Enter, sent 300 ms after it (AGENT_PROMPT_SUBMIT_DELAY,
// https://github.com/herdrdev/herdr/blob/v0.9.0/src/app/api/agents.rs#L13),
// was not. Typing again put a second copy behind the first, and the agent got
// one turn with the prompt in it twice. `create` reported it `sent`.
//
// So the retry reads the input box before it types. Measured live against
// Claude Code 2.1.325 in a herdr 0.9.1 pane on 2026-11-16:
//
//   - text left in the box shows there inline, after the box's marker and
//     wrapped onto indented lines, or, for a large paste, as a placeholder:
//     "[Pasted text #1 +59 lines]" for 60 lines, "[Pasted text #2]" for one
//     line of 1,963 characters;
//   - `pane send-keys <pane> Enter` submits it, and `agent wait --until
//     working --until blocked` saw the agent react 0.42 s later;
//   - Enter on an empty box starts no turn;
//   - an empty box shows ghost text ("Try \"write a test for …\"") that a
//     plain-text read cannot tell from typed text, which is why the box is
//     matched against the prompt itself and never judged by being non-empty;
//   - ctrl+c does clear the box, and also arms Claude Code's "Press Ctrl-C
//     again to exit", which is why the text is submitted and never cleared
//     and typed again.
//
// Claude Code 2.1.332 draws a long prompt differently (#380). Read by the
// agents whose creates stalled on it, four screens from 2026-11-26 to 11-30,
// prompts of 6 to 27 KB:
//
//   - the prompt is shown inline, in a box that scrolls to its end, so its
//     start and the box's marker are above the screen;
//   - the box's top edge counts its rows above the first one shown,
//     "─── ↑ 54 more ───". Every line of those four prompts fit the box, and
//     on all four screens the count was exactly the line breaks the prompt
//     has before that first row. Live on 2026-11-30, a prompt whose first
//     line was wider than the box counted one more;
//   - the largest two had their middle replaced, mid-line, by
//     "[...Truncated text #1 +309 lines...]";
//   - `pane send-keys <pane> Enter` submitted each one, once.
//
// The same box can be drawn on demand: Claude Code collapses a pasted
// prompt to "[Pasted text #2 +403 lines]" and offers "paste again to
// expand", and pasting it again draws the scrolled box, holding one copy.
// retryStalledPrompt pressed Enter on one drawn that way, live, and the agent
// answered that one copy.

// inputBoxMarker is the glyph Claude Code starts its input box with. Every
// submitted prompt in its transcript starts with it too, which is why the
// box is the LAST line carrying it.
const inputBoxMarker = "❯"

// inputBoxEdge is the box-drawing rune Claude Code draws its input box's top
// and bottom edges with.
const inputBoxEdge = '─'

// scrolledInputBoxTopEdge is the top edge Claude Code draws over an input box
// holding more rows than it shows, with the number of rows above the first
// one shown: "─── ↑ 54 more ───" (#380).
var scrolledInputBoxTopEdge = regexp.MustCompile(`^─+ ↑ (\d+) more ─+$`)

// truncatedTextPlaceholder is what Claude Code shows in place of the middle
// of a very large prompt, "[...Truncated text #1 +309 lines...]", matched with
// its whitespace removed, as the box's text is when it is compared.
var truncatedTextPlaceholder = regexp.MustCompile(`\[\.\.\.Truncatedtext#\d+\+\d+lines\.\.\.\]`)

// pastedTextPlaceholder opens what Claude Code shows in its input box in
// place of a large paste, with or without a line count after the number.
// herdr-draft is the only thing that has typed into the pane at this point,
// so a placeholder in the box is its prompt.
const pastedTextPlaceholder = "[Pasted text #"

// enterKey is herdr's name for the Enter key in `pane send-keys`.
const enterKey = "Enter"

// promptReactionWait is how long the agent gets to react once Enter is
// pressed on a prompt left in its box: the same five seconds herdr gives a
// send before it calls it a stall (AGENT_PROMPT_EFFECT_TIMEOUT_MS,
// https://github.com/herdrdev/herdr/blob/v0.9.0/src/api/wait.rs#L20). The
// reaction measured live took 0.42 s.
const promptReactionWait = 5 * time.Second

// statusNow is AgentWait's budget for asking which status the agent is in
// now, rather than waiting for one.
const statusNow time.Duration = 0

// errPromptLeftInInputBox is the retry's own verdict when Enter on a prompt
// left in the box got no reaction either. Text was typed once and is most
// likely still there, so it takes the unconfirmed posture
// (causeLeftInInputBox), and it is never answered by typing the prompt again.
var errPromptLeftInInputBox = errors.New("the prompt is most likely still in the agent's input box, unsubmitted")

// errInputBoxNotOnScreen is the retry's verdict on a screen with no input box
// on it at all (#373). Text was typed once, and where it went cannot be seen,
// so it takes the unconfirmed posture (causeInputBoxNotOnScreen) and nothing
// is typed again.
var errInputBoxNotOnScreen = errors.New("the agent's input box was not on screen, so the prompt was not typed again")

// errScrolledInputBoxUnverified is the retry's verdict on an input box that
// scrolls without showing the prompt's end, or without room above what it
// shows for the prompt's start (#380). Its start is out of sight, so it may
// hold all of the prompt or only part: Enter could submit the part, and a
// retype would put a copy behind it. It takes the unconfirmed posture
// (causeScrolledInputBoxUnverified), with nothing pressed or typed again.
var errScrolledInputBoxUnverified = errors.New("the agent's input box holds more than the screen shows, " +
	"and what it shows could not be matched to the whole prompt, so nothing was pressed or typed again")

// retryStalledPrompt is the one retry a stalled send gets, and it decides
// from the pane what that retry is.
//
//   - The prompt is still in the input box: press Enter on it, unless herdr
//     reports the agent blocked, and watch for the reaction
//     (submitPromptLeftInInputBox). Typing it again is #371. A box that
//     scrolls counts when it shows the prompt's end with room above for its
//     start (#380).
//   - It is not, and the agent is working: the first send's Enter was acted
//     on after herdr stopped watching. The prompt is delivered, and a second
//     copy would be queued behind it as a second turn.
//   - There is no input box on the screen: type nothing (#373). A dialog or
//     an error drawn where the box was hides whether the first copy is
//     waiting behind it. Claude Code was seen holding it there (#373): once
//     the dialog cleared, the retype's copy sat behind the first. This also covers every
//     agent that does not draw Claude Code's box, whose first copy is just
//     as invisible.
//   - The input box scrolls and does not show the prompt that way: press
//     nothing and type nothing (#380). Its start is out of sight, so it may
//     hold part of the prompt, which Enter would submit and a retype would
//     put a copy behind.
//   - Otherwise, an input box shown from its start that does not hold the
//     prompt: type it again (#132's case), with retype.
//
// The guard read runs first and refuses exactly as the first send's does,
// worded for text that has already gone out (textAlreadySent). The box is
// judged from that same read.
func retryStalledPrompt(ctx context.Context, r herdrc.Runner, req herdrc.AgentPromptReq,
	textAlreadySent bool, retype func() error) error {
	screen, err := guardPromptScreen(ctx, r, req.Target, textAlreadySent)
	if err != nil {
		return err
	}
	if promptLeftInInputBox(screen, req.Text) {
		return submitPromptLeftInInputBox(ctx, r, req)
	}
	// An error here is no evidence either way, so the retry goes on as it
	// would have before the question was asked.
	if landedLate, err := r.AgentWait(ctx, req.Target, statusNow, herdrc.AgentWorking); err == nil && landedLate {
		return confirmPromptLanded(ctx, r, req)
	}
	box, found := findInputBox(screen)
	switch {
	case !found:
		return fmt.Errorf("%w -- the agent is showing something else, a dialog or an error, and may be "+
			"holding the prompt behind it: read the pane, and once its input box is back, press Enter "+
			"on the prompt there rather than pasting it", errInputBoxNotOnScreen)
	case box.scrolled:
		return fmt.Errorf("%w -- read the pane, and press Enter there only once you have seen the "+
			"whole prompt in the input box", errScrolledInputBoxUnverified)
	}
	return retype()
}

// submitPromptLeftInInputBox presses Enter on the prompt a stall left in the
// agent's input box, unless herdr reports the agent blocked, and watches
// for the same reaction AgentPrompt's own wait looks for
// (herdrc.PromptLandedStatuses). A reaction is followed by the post-send
// check every delivered prompt gets.
func submitPromptLeftInInputBox(ctx context.Context, r herdrc.Runner, req herdrc.AgentPromptReq) error {
	// `pane send-keys` is raw, with none of `agent prompt`'s own refusal of
	// a blocked agent, and herdr's manifest knows dialogs dialog.go does
	// not: so ask it. A question herdr cannot answer gets the guard's own
	// treatment of an unreadable pane -- nothing typed.
	blocked, err := r.AgentWait(ctx, req.Target, statusNow, herdrc.AgentBlocked)
	if err != nil {
		return fmt.Errorf("the prompt is in the agent's input box, and herdr could not say whether the "+
			"agent is waiting on a dialog, so Enter was not pressed -- read the pane: %w", err)
	}
	if blocked {
		return fmt.Errorf("%w (herdr reports the agent blocked) -- Enter was not pressed on the prompt "+
			"in its input box -- read the pane", errAgentOnDialog)
	}
	if err := r.PaneSendKeys(ctx, req.Target, enterKey); err != nil {
		return fmt.Errorf("could not press Enter on the prompt a stalled send left in the agent's input "+
			"box -- read the pane: %w", err)
	}
	reacted, err := r.AgentWait(ctx, req.Target, promptReactionWait, herdrc.PromptLandedStatuses()...)
	if err != nil {
		return fmt.Errorf("pressed Enter on the prompt a stalled send left in the agent's input box, "+
			"and could not watch for the agent's reaction -- read the pane: %w", err)
	}
	if !reacted {
		return fmt.Errorf("the agent did not react to the prompt or to Enter pressed on it again -- "+
			"read the pane, and if the prompt is in its input box, press Enter there rather than "+
			"pasting it: %w", errPromptLeftInInputBox)
	}
	return confirmPromptLanded(ctx, r, req)
}

// promptLeftInInputBox reports whether screen's input box holds the prompt:
// its start, inline, or Claude Code's placeholder for a large paste, or, in
// a box that scrolls, its end (#380).
//
// It answers only on positive evidence, and its errors run toward "no":
// that is a retype into a box seen empty, or nothing at all where no box is
// seen (#373) or a scrolled box cannot be matched (#380), and never Enter
// pressed into an input box holding something else.
func promptLeftInInputBox(screen, text string) bool {
	box, found := findInputBox(screen)
	return found && box.holds(text)
}

// inputBox is Claude Code's input box as one screen shows it: from its
// start, or scrolled, with its start above the screen.
type inputBox struct {
	// text is the box from its first line on screen. For a box shown from
	// its start that is the text after its marker and every line below it,
	// the footer included: only its beginning is compared, and anything after
	// the bottom edge follows a run of inputBoxEdge, which no prompt starts
	// with. For a scrolled box it is the lines between its two edges.
	text string
	// scrolled reports a box whose start, marker and all, is above the
	// screen, which is judged by its end instead (showsEndOf).
	scrolled bool
	// rowsAbove is how many of a scrolled box's rows are above the first one
	// shown, as its top edge counts them.
	rowsAbove int
	// endShown reports a scrolled box's plain bottom edge on screen. Without
	// it the box is not showing its own end, which is all it can be judged by.
	endShown bool
}

// findInputBox finds Claude Code's input box on screen. found is false for a
// screen with no input box on it, which includes every agent that does not
// draw one this way.
//
// A box shown from its start is found by its marker on the line under its
// top edge. The edge is what makes the marker the box's. A submitted prompt
// in the transcript carries the same marker, and with a dialog drawn where
// the box was, the last marker on the screen is that prompt: taken for the
// box, it would have Enter pressed into the dialog. A scrolled box is found
// by its top edge (scrolledInputBoxTopEdge). The LAST box on the screen is
// taken, of either kind, because a redraw can leave an earlier frame of the
// box above the live one.
func findInputBox(screen string) (box inputBox, found bool) {
	lines := strings.Split(screen, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if box, found := scrolledInputBoxAt(lines, i); found {
			return box, true
		}
		if i == 0 {
			break
		}
		first, isBoxLine := strings.CutPrefix(strings.TrimLeft(lines[i], " "), inputBoxMarker)
		if isBoxLine && isInputBoxEdge(lines[i-1]) {
			return inputBox{text: strings.Join(append([]string{first}, lines[i+1:]...), "\n")}, true
		}
	}
	return inputBox{}, false
}

// scrolledInputBoxAt reads the scrolled input box whose top edge is
// lines[top], if that line is one. The box's lines run from under that edge
// to the first line that starts at the screen's left edge with inputBoxEdge:
// the lines inside the box are indented, and its bottom edge is not.
func scrolledInputBoxAt(lines []string, top int) (box inputBox, found bool) {
	match := scrolledInputBoxTopEdge.FindStringSubmatch(strings.TrimSpace(lines[top]))
	if match == nil {
		return inputBox{}, false
	}
	rowsAbove, err := strconv.Atoi(match[1])
	if err != nil {
		// A count too large for an int is not an edge Claude Code drew.
		return inputBox{}, false
	}
	box = inputBox{scrolled: true, rowsAbove: rowsAbove}
	shown := lines[top+1:]
	for i, line := range shown {
		if strings.HasPrefix(line, string(inputBoxEdge)) {
			box.endShown = isInputBoxEdge(line)
			shown = shown[:i]
			break
		}
	}
	box.text = strings.Join(shown, "\n")
	return box, true
}

// holds reports whether the box holds prompt: by its start for a box shown
// from its start, by its end for one that scrolls.
func (b inputBox) holds(prompt string) bool {
	if b.scrolled {
		return b.showsEndOf(prompt)
	}
	boxText := squeezeSpace(b.text)
	if strings.HasPrefix(boxText, squeezeSpace(pastedTextPlaceholder)) {
		return true
	}
	promptRunes := []rune(squeezeSpace(prompt))
	if len(promptRunes) == 0 {
		return false
	}
	promptStart := string(promptRunes[:min(len(promptRunes), promptProbeRunes)])
	// Not matched by the prompt's END: a box shown from its start that ends
	// like the prompt without starting like it may hold only part of it,
	// which Enter would submit.
	return strings.HasPrefix(boxText, promptStart)
}

// showsEndOf reports whether a scrolled box holds prompt, judged by the most
// its screen shows of it (#380), with the prompt's start out of sight:
//
//   - the box's bottom edge is on screen, and the lines it shows end
//     exactly like the prompt, with at least promptProbeRunes of it to
//     compare;
//   - with a truncation placeholder among them, the part before it is in
//     the prompt, ahead of the part after it;
//   - the rows above the first one shown, as the top edge counts them, are
//     at least the line breaks the prompt has before that row, because every
//     line takes at least one row: exactly that many on four real screens,
//     and one more where a line was wider than the box. A box that lost the
//     prompt's start shows the same end with fewer rows above it. A blank
//     row shown first is the prompt's, but not above the box's first row,
//     so it is taken off the count.
//
// Whitespace is removed from both sides before they are compared, as in
// promptOnScreen, which is what lets a line the box wrapped match the
// prompt's.
func (b inputBox) showsEndOf(prompt string) bool {
	if !b.endShown {
		return false
	}
	// herdr-draft typed one text, so a box with two placeholders is not it.
	const maxShownParts = 2
	parts := truncatedTextPlaceholder.Split(squeezeSpace(b.text), maxShownParts+1)
	if len(parts) > maxShownParts {
		return false
	}
	whole := squeezeSpace(prompt)
	lastPart := parts[len(parts)-1]
	if utf8.RuneCountInString(lastPart) < promptProbeRunes || !strings.HasSuffix(whole, lastPart) {
		return false
	}
	beforeLastPart := whole[:len(whole)-len(lastPart)]
	firstShownAt := len(beforeLastPart)
	if len(parts) == maxShownParts {
		firstPart := parts[0]
		firstShownAt = strings.Index(beforeLastPart, firstPart)
		if firstPart == "" || firstShownAt < 0 {
			return false
		}
	}
	return b.rowsAbove+leadingBlankLines(b.text) >= lineBreaksBefore(prompt, firstShownAt)
}

// leadingBlankLines counts the lines at the start of text with nothing but
// whitespace on them.
func leadingBlankLines(text string) int {
	blank := 0
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) != "" {
			break
		}
		blank++
	}
	return blank
}

// lineBreaksBefore counts the line breaks in text ahead of the point that
// squeezeSpace(text) reaches at byte offset squeezedOffset.
func lineBreaksBefore(text string, squeezedOffset int) int {
	breaks, squeezedBytes := 0, 0
	for _, r := range text {
		if unicode.IsSpace(r) {
			if r == '\n' {
				breaks++
			}
			continue
		}
		if squeezedBytes >= squeezedOffset {
			break
		}
		squeezedBytes += utf8.RuneLen(r)
	}
	return breaks
}

// isInputBoxEdge reports whether line is an edge of the input box: a line of
// inputBoxEdge and nothing else.
func isInputBoxEdge(line string) bool {
	trimmed := strings.TrimSpace(line)
	return trimmed != "" && strings.Trim(trimmed, string(inputBoxEdge)) == ""
}
