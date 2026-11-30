package plan

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ZviBaratz/herdr-draft/internal/herdrc"
)

// --- #371: a stall can leave the prompt in the input box -------------------
//
// Live on 2026-11-16 (docs/manual-smoke.md, "Recorded runs"), a first send
// stalled with its text still in Claude Code's input box: herdr's Enter,
// 300 ms after the text, was not acted on. The retry typed a second copy
// behind it and the pane submitted both as one turn, reported `sent`.
//
// The screens below are shaped like that session's own `agent read
// --source detection --format text`: the transcript, then the input box
// between two rules, then the footer.

const inputBoxRuleLine = "────────────────────────────────────────────────────────────"

// claudeScreen draws a Claude Code screen whose input box holds box, which
// may span lines.
func claudeScreen(transcript, box string) string {
	return " ▐▛███▛█   Claude Code v2.1.325\n▝▜██████▀  Haiku 5.5 · Claude Ultra\n\n" +
		transcript + "\n" +
		inputBoxRuleLine + "\n" +
		"❯ " + box + "\n" +
		inputBoxRuleLine + "\n" +
		"  ⏵⏵ auto mode on (shift+tab to cycle)\n"
}

// emptyInputBoxScreen is Claude Code idle with nothing typed: an input box
// showing only its ghost text. It is what a stall retry needs to see before
// it types the prompt again (#373), so every test of a retype carries it.
var emptyInputBoxScreen = claudeScreen("", `Try "write a test for create_test.go"`)

func TestPromptLeftInInputBox(t *testing.T) {
	const prompt = "implement the fix for the stalled retry"
	// Numbered so that no stretch of it looks like its start.
	var numbered []string
	for i := 1; i <= 150; i++ {
		numbered = append(numbered, fmt.Sprintf("w%d", i))
	}
	longPrompt := "Start of the handoff: " + strings.Join(numbered, " ") + " and stop there."
	wrapped := wrapForBox(longPrompt, 60)
	// Only the end of the prompt in a box shown from its marker. Claude Code
	// does scroll a box, but it says so on the box's top edge (#380), and a
	// box that starts on screen, ends like the prompt and does not start like
	// it may hold part of it: Enter would submit that part.
	endOnly := "  " + strings.Join(strings.Split(wrapped, "\n  ")[3:], "\n  ")
	// The input box gone, a dialog in its place, and the prompt already in
	// the transcript above it -- carrying the same marker the box does.
	transcriptOverDialog := " ▐▛███▛█   Claude Code v2.1.325\n\n" +
		"❯ " + prompt + "\n\n" +
		"  Run a dynamic workflow?\n  1. Yes\n  2. No\n\n  Esc to cancel\n"
	// An empty box, and text under its bottom edge that begins like the
	// prompt: under the box is not in it.
	promptUnderTheBox := claudeScreen("", "") + prompt + "\n"
	// An earlier frame of the box, holding the prompt, left above the live
	// one, which is empty: the live box is the last.
	staleFrameAbove := claudeScreen(inputBoxRuleLine+"\n❯ "+prompt+"\n"+inputBoxRuleLine, "")

	for _, tc := range []struct {
		name   string
		screen string
		text   string
		want   bool
	}{
		{"the prompt, inline", claudeScreen("", prompt), prompt, true},
		{"a long prompt, wrapped across the box", claudeScreen("", wrapped), longPrompt, true},
		{"only the end of a long prompt in the box", claudeScreen("", endOnly), longPrompt, false},
		{"a dialog where the box was, the prompt in the transcript", transcriptOverDialog, prompt, false},
		{"the prompt under an empty box", promptUnderTheBox, prompt, false},
		{"an earlier frame of the box above an empty live one", staleFrameAbove, prompt, false},
		{"a large paste, collapsed with its line count", claudeScreen("", "[Pasted text #1 +59 lines]"), "line\n" + prompt, true},
		{"a long single-line paste, collapsed without one", claudeScreen("", "[Pasted text #2]"), longPrompt, true},
		// The ghost text Claude Code shows in an empty box reads, in plain
		// text, exactly like something typed.
		{"an empty box showing ghost text", claudeScreen("", `Try "write a test for create_test.go"`), prompt, false},
		{"an empty box", claudeScreen("", ""), prompt, false},
		// A submitted prompt carries the same marker in the transcript; the
		// input box is the LAST one.
		{"the prompt already submitted, box empty", claudeScreen("❯ "+prompt+"\n\n● On it.", ""), prompt, false},
		{"something else in the box", claudeScreen("", "a different request entirely"), prompt, false},
		{"no input box at all", "> Sonnet 5 · claude-code\n  Type your message...\n", prompt, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := promptLeftInInputBox(tc.screen, tc.text); got != tc.want {
				t.Errorf("promptLeftInInputBox = %v, want %v for screen:\n%s", got, tc.want, tc.screen)
			}
		})
	}
}

// --- #380: a long prompt in a box that scrolls ------------------------------
//
// Claude Code 2.1.332 shows a long prompt inline, in an input box that
// scrolls to its end, with the prompt's start and the box's marker above the
// screen. Four real screens, read by the agents whose creates stalled on
// them (2026-11-26 to 11-30), all have this shape: a top edge counting the
// rows above the first one shown, the prompt's last lines, a plain bottom
// edge, the footer. The two largest had their middle replaced, mid-line, by
// "[...Truncated text #1 +309 lines...]". In all four the count on the edge
// equals the line breaks the prompt has before the first line shown, and a
// live box whose prompt had a line wider than the box counted one more.

// scrolledBoxTopEdge draws the top edge of a box with rowsAbove rows above
// the first one it shows.
func scrolledBoxTopEdge(rowsAbove int) string {
	return fmt.Sprintf("─── ↑ %d more %s", rowsAbove, inputBoxRuleLine)
}

// scrolledClaudeScreen draws a Claude Code screen whose input box shows the
// lines shown, with rowsAbove more rows above them.
func scrolledClaudeScreen(rowsAbove int, shown []string) string {
	return " ▐▛███▛█   Claude Code v2.1.332\n▝▜██████▀  Opus 5.5 with high effort · Claude Ultra\n\n" +
		scrolledBoxTopEdge(rowsAbove) + "\n" +
		"  " + strings.Join(shown, "\n  ") + "\n" +
		inputBoxRuleLine + "\n" +
		"  Opus 5.5 (high) | /path/to/the/worktree\n" +
		"  ⏵⏵ auto mode on (shift+tab to cycle)\n"
}

// numberedHandoff is a prompt shaped like the real ones: a title, a blank
// line, then steps lines, numbered so that no line reads like another.
func numberedHandoff(steps int) []string {
	lines := []string{"# Handoff: the scrolled input box", ""}
	for i := 1; i <= steps; i++ {
		lines = append(lines, fmt.Sprintf("- step %d of the handoff, in its own words", i))
	}
	return lines
}

func TestPromptLeftInScrolledInputBox(t *testing.T) {
	const shownLines = 12
	lines := numberedHandoff(60)
	prompt := strings.Join(lines, "\n")
	firstShown := len(lines) - shownLines
	end := lines[firstShown:]

	// The middle of the prompt replaced mid-line, as Claude Code does for a
	// very large one: the box shows steps 3 and 4, step 5 up to "of the ",
	// the placeholder, the rest of step 47, and steps 48 to 60.
	const truncatedFrom, truncatedTo = 6, 48 // lines 6 to 48: steps 5 to 47
	stepFiveStart := strings.TrimSuffix(lines[truncatedFrom], "handoff, in its own words")
	truncated := slices.Concat(lines[4:truncatedFrom],
		[]string{stepFiveStart + "[...Truncated text #1 +42 lines...]in its own words"},
		lines[truncatedTo+1:])
	// The part before the placeholder is in the prompt, but only inside the
	// part after it, not ahead of it.
	lastLine := lines[len(lines)-1]
	truncatedOutOfOrder := []string{strings.TrimSuffix(lastLine, ", in its own words"),
		"[...Truncated text #1 +1 lines...]", lastLine}
	// The placeholder last, so that only a few words of the prompt's end are
	// shown to compare.
	truncatedAtTheEnd := slices.Concat(lines[4:truncatedFrom],
		[]string{stepFiveStart + "[...Truncated text #1 +55 lines...]words"})
	// Two placeholders: herdr-draft typed one text, and Claude Code numbers a
	// placeholder per paste. Drawn with every line of the prompt counted
	// above, so that only the second placeholder can refuse it.
	twoPlaceholders := slices.Concat(lines[4:truncatedFrom],
		[]string{stepFiveStart + "[...Truncated text #1 +20 lines...]in its own words",
			"[...Truncated text #2 +20 lines...]"},
		lines[truncatedTo+1:])
	// The placeholder first, so that nothing shown is placed in the prompt
	// for the count of rows above to be checked against.
	placeholderFirst := slices.Concat([]string{"[...Truncated text #1 +44 lines...]in its own words"},
		lines[truncatedTo+1:])
	// An earlier frame of the box, shown from its marker and holding the
	// prompt, left above a live scrolled box that shows something else.
	staleFrameAbove := " ▐▛███▛█   Claude Code v2.1.332\n\n" +
		inputBoxRuleLine + "\n❯ " + prompt + "\n" + inputBoxRuleLine + "\n" +
		scrolledBoxTopEdge(3) + "\n  a different request\n  entirely\n" + inputBoxRuleLine + "\n"
	// The prompt's last lines, and a bottom edge saying the box holds more
	// below them: the box is not showing its own end.
	scrolledAtBothEnds := strings.Replace(scrolledClaudeScreen(firstShown, end),
		"\n"+inputBoxRuleLine+"\n", "\n─── ↓ 1 more "+inputBoxRuleLine+"\n", 1)

	for _, tc := range []struct {
		name   string
		screen string
		want   bool
	}{
		{"the prompt's end, every line above it counted", scrolledClaudeScreen(firstShown, end), true},
		{"more rows above than the prompt has line breaks, as a line wider than the box makes",
			scrolledClaudeScreen(firstShown+5, end), true},
		// What a box would show had the agent lost the prompt's first five
		// lines: the same end, and five fewer rows above it.
		{"the prompt's end, too few rows above it for its start", scrolledClaudeScreen(firstShown-5, end), false},
		{"a blank line shown first, counted neither above nor shown",
			scrolledClaudeScreen(1, lines[1:]), true},
		// Every line of the prompt counted above, so that only its end can
		// refuse this one.
		{"lines of the prompt that are not its end", scrolledClaudeScreen(len(lines), lines[firstShown-3:len(lines)-3]), false},
		{"the prompt's middle truncated", scrolledClaudeScreen(4, truncated), true},
		{"the prompt's middle truncated, too few rows above", scrolledClaudeScreen(2, truncated), false},
		{"a truncated box whose parts are out of order", scrolledClaudeScreen(len(lines)-1, truncatedOutOfOrder), false},
		{"a truncated box showing a few words of the prompt's end", scrolledClaudeScreen(4, truncatedAtTheEnd), false},
		{"a box with two truncation placeholders", scrolledClaudeScreen(len(lines), twoPlaceholders), false},
		{"a truncated box shown from its placeholder", scrolledClaudeScreen(4, placeholderFirst), false},
		{"something else in a scrolled box", scrolledClaudeScreen(3, []string{"a different request", "entirely"}), false},
		{"a stale frame holding the prompt above a scrolled live box", staleFrameAbove, false},
		{"a box scrolled at both ends", scrolledAtBothEnds, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := promptLeftInInputBox(tc.screen, prompt); got != tc.want {
				t.Errorf("promptLeftInInputBox = %v, want %v for screen:\n%s", got, tc.want, tc.screen)
			}
		})
	}
}

// wrapForBox breaks text into lines of at most width runes, indenting every
// line after the first by two spaces, the way Claude Code continues its
// input box. It splits mid-word, as a terminal wrap does.
func wrapForBox(text string, width int) string {
	runes := []rune(text)
	var lines []string
	for len(runes) > width {
		lines = append(lines, string(runes[:width]))
		runes = runes[width:]
	}
	lines = append(lines, string(runes))
	return strings.Join(lines, "\n  ")
}

// stalledOnceMock is a run whose first send stalls, and whose pane, from
// the retry's guard read on, shows afterStall.
func stalledOnceMock(afterStall string) *mockRunner {
	return &mockRunner{
		topo:               herdrc.CreatedTopology{WorkspaceID: "ws-1", PaneID: "pane-1"},
		failAt:             "AgentPrompt",
		failErr:            stalledPromptErr(),
		failCount:          1,
		readText:           afterStall,
		readTextShowsAfter: 1,
	}
}

// isReactionWait reports whether a wait is the one after an Enter: the
// statuses AgentPrompt's own `--until` names, with a real budget.
func isReactionWait(timeout time.Duration, until []herdrc.AgentStatus) bool {
	return timeout > 0 && slices.Equal(until, herdrc.PromptLandedStatuses())
}

// TestExecuteStallWithThePromptLeftInTheBoxPressesEnter is #371's fix: the
// text is already in front of the agent, so the retry submits it rather
// than typing a second copy behind it.
func TestExecuteStallWithThePromptLeftInTheBoxPressesEnter(t *testing.T) {
	withPromptRetrySettle(t, 0)
	in := validInput()
	in.UseWorktree = true
	in.Prompt = "implement the fix"
	ops, err := Build(in)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	m := stalledOnceMock(claudeScreen("", "implement the fix"))
	m.agentWait = func(timeout time.Duration, until []herdrc.AgentStatus) (bool, error) {
		return isReactionWait(timeout, until), nil
	}

	result := Execute(context.Background(), m, ops, ExecOpts{}, nil)

	if result.FailedIndex != -1 {
		t.Fatalf("FailedIndex = %d, want -1: %+v", result.FailedIndex, result)
	}
	if n := countCallsWithPrefix(m.calls, "AgentPrompt"); n != 1 {
		t.Errorf("AgentPrompt called %d times, want 1 -- a second send types a second copy: %v", n, m.calls)
	}
	if !containsCall(m.calls, "PaneSendKeys(pane-1,Enter)") {
		t.Errorf("calls = %v, want Enter pressed on the pane", m.calls)
	}
	if !containsCall(m.calls, "AgentWait(pane-1,5s,working|blocked)") {
		t.Errorf("calls = %v, want the reaction watched for with the prompt's own statuses", m.calls)
	}
	if result.PromptUnconfirmed || result.PromptText != "" {
		t.Errorf("PromptUnconfirmed = %v, PromptText = %q; want a delivered prompt", result.PromptUnconfirmed, result.PromptText)
	}
}

// TestExecuteStallWithAPasteLeftInTheBoxPressesEnter: a large prompt is not
// on the screen at all, only Claude Code's placeholder for it.
func TestExecuteStallWithAPasteLeftInTheBoxPressesEnter(t *testing.T) {
	withPromptRetrySettle(t, 0)
	in := validInput()
	in.UseWorktree = true
	in.Prompt = strings.Repeat("a line of the handoff\n", 60)
	ops, err := Build(in)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	m := stalledOnceMock(claudeScreen("", "[Pasted text #1 +59 lines]"))
	m.agentWait = func(timeout time.Duration, until []herdrc.AgentStatus) (bool, error) {
		return isReactionWait(timeout, until), nil
	}

	result := Execute(context.Background(), m, ops, ExecOpts{}, nil)

	if result.FailedIndex != -1 {
		t.Fatalf("FailedIndex = %d, want -1: %+v", result.FailedIndex, result)
	}
	if n := countCallsWithPrefix(m.calls, "AgentPrompt"); n != 1 {
		t.Errorf("AgentPrompt called %d times, want 1: %v", n, m.calls)
	}
	if !containsCall(m.calls, "PaneSendKeys(pane-1,Enter)") {
		t.Errorf("calls = %v, want Enter pressed on the pane", m.calls)
	}
}

// TestExecuteStallWithThePromptLeftInTheBoxAndNoReaction: Enter pressed and
// nothing happened either. The text is in the box, so typing it again is
// still wrong; the user is told where it is and what to press.
func TestExecuteStallWithThePromptLeftInTheBoxAndNoReaction(t *testing.T) {
	withPromptRetrySettle(t, 0)
	in := validInput()
	in.UseWorktree = true
	in.Prompt = "implement the fix"
	ops, err := Build(in)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	m := stalledOnceMock(claudeScreen("", "implement the fix"))

	var progressed []Progress
	result := Execute(context.Background(), m, ops, ExecOpts{},
		func(p Progress) { progressed = append(progressed, p) })

	if want := indexOfKind(ops, OpAgentPrompt); result.FailedIndex != want {
		t.Fatalf("FailedIndex = %d, want %d (the prompt op): %+v", result.FailedIndex, want, result)
	}
	if n := countCallsWithPrefix(m.calls, "AgentPrompt"); n != 1 {
		t.Errorf("AgentPrompt called %d times, want 1: %v", n, m.calls)
	}
	if !result.PromptUnconfirmed {
		t.Errorf("PromptUnconfirmed = false, want true: the text was typed")
	}
	if result.promptUnconfirmedCause != causeLeftInInputBox {
		t.Errorf("cause = %q, want %q", result.promptUnconfirmedCause, causeLeftInInputBox)
	}
	msg := progressed[len(progressed)-1].Err.Error()
	for _, want := range []string{"input box", "press Enter"} {
		if !strings.Contains(msg, want) {
			t.Errorf("step message = %q, want it to say %q", msg, want)
		}
	}
	decision := CleanCheck(context.Background(), in, result)
	if decision.Allowed {
		t.Errorf("CleanCheck allowed a clean over a prompt in the input box")
	}
	if !strings.Contains(decision.Reason, "input box") {
		t.Errorf("clean reason = %q, want it to say where the prompt is", decision.Reason)
	}
}

// TestExecuteStallWhoseFirstSendLandedLateIsNotSentAgain: herdr stops
// watching after five seconds, and an Enter acted on after that is a
// prompt delivered, not one to send again. The box is empty and the agent
// is working.
func TestExecuteStallWhoseFirstSendLandedLateIsNotSentAgain(t *testing.T) {
	withPromptRetrySettle(t, 0)
	in := validInput()
	in.UseWorktree = true
	in.Prompt = "implement the fix"
	ops, err := Build(in)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	m := stalledOnceMock(claudeScreen("❯ implement the fix\n\n● On it.", ""))
	m.agentWait = func(timeout time.Duration, until []herdrc.AgentStatus) (bool, error) {
		return timeout == 0 && slices.Equal(until, []herdrc.AgentStatus{herdrc.AgentWorking}), nil
	}

	result := Execute(context.Background(), m, ops, ExecOpts{}, nil)

	if result.FailedIndex != -1 {
		t.Fatalf("FailedIndex = %d, want -1: %+v", result.FailedIndex, result)
	}
	if n := countCallsWithPrefix(m.calls, "AgentPrompt"); n != 1 {
		t.Errorf("AgentPrompt called %d times, want 1 -- the agent is already on it: %v", n, m.calls)
	}
	if n := countCallsWithPrefix(m.calls, "PaneSendKeys"); n != 0 {
		t.Errorf("PaneSendKeys called %d times, want 0: %v", n, m.calls)
	}
}

// TestExecuteStallWithAnEmptyBoxTypesThePromptAgain is #132's own case, and
// it keeps its retry: nothing in the box, nothing happening, so the one
// copy that goes in is the retry's.
func TestExecuteStallWithAnEmptyBoxTypesThePromptAgain(t *testing.T) {
	withPromptRetrySettle(t, 0)
	in := validInput()
	in.UseWorktree = true
	in.Prompt = "implement the fix"
	ops, err := Build(in)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	m := stalledOnceMock(emptyInputBoxScreen)

	result := Execute(context.Background(), m, ops, ExecOpts{}, nil)

	if result.FailedIndex != -1 {
		t.Fatalf("FailedIndex = %d, want -1: %+v", result.FailedIndex, result)
	}
	if n := countCallsWithPrefix(m.calls, "AgentPrompt"); n != 2 {
		t.Errorf("AgentPrompt called %d times, want 2 -- one stall, one retry: %v", n, m.calls)
	}
	if n := countCallsWithPrefix(m.calls, "PaneSendKeys"); n != 0 {
		t.Errorf("PaneSendKeys called %d times, want 0: %v", n, m.calls)
	}
	// One guard read before each send and one check after the one that
	// landed: the retry's guard read is the one the box was judged from,
	// not an extra read in front of it.
	if n := countCallsWithPrefix(m.calls, "AgentRead"); n != 3 {
		t.Errorf("AgentRead called %d times, want 3: %v", n, m.calls)
	}
}

// dialogInPlaceOfTheBox is a screen with Claude Code's banner and a dialog
// where its input box should be. #373's dialog was about a connectivity
// error and its text was not captured, so this is its shape rather than its
// words. It matches no promptDialogSignatures entry, so the guard lets it
// through, as it let the real one through. Its option marker is the box's
// own glyph with no edge above it: not a box.
const dialogInPlaceOfTheBox = " ▐▛███▛█   Claude Code v2.1.330\n▝▜██████▀  Fable 5.2 · Claude Team\n\n" +
	"  Could not reach the service.\n\n" +
	"  ❯ 1. Try again\n" +
	"    2. Exit\n"

// TestExecuteStallWithNoInputBoxOnScreenDoesNotTypeAgain is #373: a dialog
// drawn where the box was hides whether the first copy is waiting behind
// it. Claude Code queued it there, and a retype queued a second one.
func TestExecuteStallWithNoInputBoxOnScreenDoesNotTypeAgain(t *testing.T) {
	withPromptRetrySettle(t, 0)
	in := validInput()
	in.UseWorktree = true
	in.Prompt = "implement the fix"
	ops, err := Build(in)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	m := stalledOnceMock(dialogInPlaceOfTheBox)

	var progressed []Progress
	result := Execute(context.Background(), m, ops, ExecOpts{},
		func(p Progress) { progressed = append(progressed, p) })

	if want := indexOfKind(ops, OpAgentPrompt); result.FailedIndex != want {
		t.Fatalf("FailedIndex = %d, want %d (the prompt op): %+v", result.FailedIndex, want, result)
	}
	if n := countCallsWithPrefix(m.calls, "AgentPrompt"); n != 1 {
		t.Errorf("AgentPrompt called %d times, want 1 -- no box, no second copy: %v", n, m.calls)
	}
	if n := countCallsWithPrefix(m.calls, "PaneSendKeys"); n != 0 {
		t.Errorf("PaneSendKeys called %d times, want 0 -- Enter would answer the dialog: %v", n, m.calls)
	}
	if !result.PromptUnconfirmed {
		t.Errorf("PromptUnconfirmed = false, want true: the text was typed once")
	}
	if result.promptUnconfirmedCause != causeInputBoxNotOnScreen {
		t.Errorf("cause = %q, want %q", result.promptUnconfirmedCause, causeInputBoxNotOnScreen)
	}
	if result.PromptText != in.Prompt {
		t.Errorf("PromptText = %q, want the prompt handed back", result.PromptText)
	}
	msg := progressed[len(progressed)-1].Err.Error()
	for _, want := range []string{"input box", "press Enter"} {
		if !strings.Contains(msg, want) {
			t.Errorf("step message = %q, want it to say %q", msg, want)
		}
	}
	decision := CleanCheck(context.Background(), in, result)
	if decision.Allowed {
		t.Errorf("CleanCheck allowed a clean over a prompt that may be queued behind a dialog")
	}
	if !strings.Contains(decision.Reason, "input box") {
		t.Errorf("clean reason = %q, want it to say where the prompt may be", decision.Reason)
	}
}

// TestExecuteStallWithNoInputBoxButTheAgentWorkingIsDelivered keeps the
// order of the retry's questions: an agent that is working took the first
// copy, whatever is on its screen, and that is a delivery, not a refusal.
func TestExecuteStallWithNoInputBoxButTheAgentWorkingIsDelivered(t *testing.T) {
	withPromptRetrySettle(t, 0)
	in := validInput()
	in.UseWorktree = true
	in.Prompt = "implement the fix"
	ops, err := Build(in)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	m := stalledOnceMock(dialogInPlaceOfTheBox)
	m.agentWait = func(timeout time.Duration, until []herdrc.AgentStatus) (bool, error) {
		return timeout == 0 && slices.Equal(until, []herdrc.AgentStatus{herdrc.AgentWorking}), nil
	}

	result := Execute(context.Background(), m, ops, ExecOpts{}, nil)

	if result.FailedIndex != -1 {
		t.Fatalf("FailedIndex = %d, want -1: %+v", result.FailedIndex, result)
	}
	if n := countCallsWithPrefix(m.calls, "AgentPrompt"); n != 1 {
		t.Errorf("AgentPrompt called %d times, want 1: %v", n, m.calls)
	}
}

// TestExecuteStallWithALongPromptInAScrolledBoxPressesEnter is #380: the
// prompt's start and the box's marker are above the screen, and the box shows
// the prompt's end. That is the prompt left in the box, so the retry presses
// Enter on it rather than refusing a screen it took for one with no box.
func TestExecuteStallWithALongPromptInAScrolledBoxPressesEnter(t *testing.T) {
	withPromptRetrySettle(t, 0)
	lines := numberedHandoff(60)
	in := validInput()
	in.UseWorktree = true
	in.Prompt = strings.Join(lines, "\n")
	ops, err := Build(in)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	const shownLines = 12
	firstShown := len(lines) - shownLines
	m := stalledOnceMock(scrolledClaudeScreen(firstShown, lines[firstShown:]))
	m.agentWait = func(timeout time.Duration, until []herdrc.AgentStatus) (bool, error) {
		return isReactionWait(timeout, until), nil
	}

	result := Execute(context.Background(), m, ops, ExecOpts{}, nil)

	if result.FailedIndex != -1 {
		t.Fatalf("FailedIndex = %d, want -1: %+v", result.FailedIndex, result)
	}
	if n := countCallsWithPrefix(m.calls, "AgentPrompt"); n != 1 {
		t.Errorf("AgentPrompt called %d times, want 1: %v", n, m.calls)
	}
	if !containsCall(m.calls, "PaneSendKeys(pane-1,Enter)") {
		t.Errorf("calls = %v, want Enter pressed on the pane", m.calls)
	}
	if result.PromptUnconfirmed {
		t.Errorf("PromptUnconfirmed = true, want a delivered prompt")
	}
}

// TestExecuteStallWithAScrolledBoxNotShowingThePromptsEndTypesNothing: a box
// that scrolls holds more than the screen shows, and what it shows is not the
// prompt's end. The box may hold part of the prompt, so Enter could submit
// that part and a retype could add a copy behind it: neither happens.
func TestExecuteStallWithAScrolledBoxNotShowingThePromptsEndTypesNothing(t *testing.T) {
	withPromptRetrySettle(t, 0)
	lines := numberedHandoff(60)
	in := validInput()
	in.UseWorktree = true
	in.Prompt = strings.Join(lines, "\n")
	ops, err := Build(in)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	// Twelve lines from the prompt's middle, with its last three missing.
	const firstShown, lastShown = 47, 59
	m := stalledOnceMock(scrolledClaudeScreen(firstShown, lines[firstShown:lastShown]))

	var progressed []Progress
	result := Execute(context.Background(), m, ops, ExecOpts{},
		func(p Progress) { progressed = append(progressed, p) })

	if want := indexOfKind(ops, OpAgentPrompt); result.FailedIndex != want {
		t.Fatalf("FailedIndex = %d, want %d (the prompt op): %+v", result.FailedIndex, want, result)
	}
	if n := countCallsWithPrefix(m.calls, "AgentPrompt"); n != 1 {
		t.Errorf("AgentPrompt called %d times, want 1 -- a retype puts a copy behind what the box holds: %v", n, m.calls)
	}
	if n := countCallsWithPrefix(m.calls, "PaneSendKeys"); n != 0 {
		t.Errorf("PaneSendKeys called %d times, want 0 -- Enter may submit part of the prompt: %v", n, m.calls)
	}
	if !result.PromptUnconfirmed {
		t.Errorf("PromptUnconfirmed = false, want true: the text was typed once")
	}
	if result.promptUnconfirmedCause != causeScrolledInputBoxUnverified {
		t.Errorf("cause = %q, want %q", result.promptUnconfirmedCause, causeScrolledInputBoxUnverified)
	}
	msg := progressed[len(progressed)-1].Err.Error()
	for _, want := range []string{"input box", "read the pane", "whole prompt"} {
		if !strings.Contains(msg, want) {
			t.Errorf("step message = %q, want it to say %q", msg, want)
		}
	}
	decision := CleanCheck(context.Background(), in, result)
	if decision.Allowed {
		t.Errorf("CleanCheck allowed a clean over a prompt that may be in the input box")
	}
	if decision.Reason != unconfirmedCleanReason(causeScrolledInputBoxUnverified) {
		t.Errorf("clean reason = %q, want the scrolled box's own", decision.Reason)
	}
}

// TestExecuteStallThenEnterFailsIsUnconfirmed: pressing Enter is itself a
// herdr call that can fail. The text is in the pane either way, so the
// posture stays unconfirmed and nothing is typed again.
func TestExecuteStallThenEnterFailsIsUnconfirmed(t *testing.T) {
	withPromptRetrySettle(t, 0)
	in := validInput()
	in.UseWorktree = true
	in.Prompt = "implement the fix"
	ops, err := Build(in)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	m := stalledOnceMock(claudeScreen("", "implement the fix"))
	// The agent WOULD be seen reacting, so an Enter failure that was
	// swallowed would end as a delivered prompt rather than pass this test
	// as "no reaction" -- which is unconfirmed too, and was how it did.
	m.agentWait = func(timeout time.Duration, until []herdrc.AgentStatus) (bool, error) {
		return isReactionWait(timeout, until), nil
	}
	failing := &failingSendKeys{mockRunner: m}

	result := Execute(context.Background(), failing, ops, ExecOpts{}, nil)

	if want := indexOfKind(ops, OpAgentPrompt); result.FailedIndex != want {
		t.Fatalf("FailedIndex = %d, want %d: %+v", result.FailedIndex, want, result)
	}
	if !result.PromptUnconfirmed {
		t.Error("PromptUnconfirmed = false, want true")
	}
	if result.promptUnconfirmedCause != causeFailedAfterSending {
		t.Errorf("cause = %q, want %q", result.promptUnconfirmedCause, causeFailedAfterSending)
	}
	if n := countCallsWithPrefix(m.calls, "AgentPrompt"); n != 1 {
		t.Errorf("AgentPrompt called %d times, want 1: %v", n, m.calls)
	}
	if containsCall(m.calls, "AgentWait(pane-1,5s,working|blocked)") {
		t.Errorf("calls = %v, want no reaction watched for after a failed Enter", m.calls)
	}
}

// TestExecuteStallWithThePromptInTheBoxAndTheAgentBlockedDoesNotPressEnter:
// the screen passed the guard, but herdr's manifest knows dialogs dialog.go
// does not, and Enter into one answers it. A blocked agent gets no Enter.
func TestExecuteStallWithThePromptInTheBoxAndTheAgentBlockedDoesNotPressEnter(t *testing.T) {
	withPromptRetrySettle(t, 0)
	in := validInput()
	in.UseWorktree = true
	in.Prompt = "implement the fix"
	ops, err := Build(in)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	m := stalledOnceMock(claudeScreen("", "implement the fix"))
	m.agentWait = func(timeout time.Duration, until []herdrc.AgentStatus) (bool, error) {
		return timeout == 0 && slices.Equal(until, []herdrc.AgentStatus{herdrc.AgentBlocked}), nil
	}

	result := Execute(context.Background(), m, ops, ExecOpts{}, nil)

	if want := indexOfKind(ops, OpAgentPrompt); result.FailedIndex != want {
		t.Fatalf("FailedIndex = %d, want %d: %+v", result.FailedIndex, want, result)
	}
	if n := countCallsWithPrefix(m.calls, "PaneSendKeys"); n != 0 {
		t.Errorf("PaneSendKeys called %d times, want 0 -- Enter into a blocked agent: %v", n, m.calls)
	}
	if n := countCallsWithPrefix(m.calls, "AgentPrompt"); n != 1 {
		t.Errorf("AgentPrompt called %d times, want 1: %v", n, m.calls)
	}
	if !result.PromptUnconfirmed {
		t.Error("PromptUnconfirmed = false, want true: the text was typed")
	}
}

// failingSendKeys is a mockRunner whose PaneSendKeys fails, which the
// shared failAt dial cannot say while AgentPrompt holds it.
type failingSendKeys struct{ *mockRunner }

func (f *failingSendKeys) PaneSendKeys(ctx context.Context, paneID string, keys ...string) error {
	f.record("PaneSendKeys", append([]string{paneID}, keys...)...)
	return errors.New("herdr pane send-keys pane-1 Enter: exit status 1")
}

// TestExecuteStallWithThePromptInTheBoxAndNoStatusDoesNotPressEnter: when
// herdr cannot say whether the agent is blocked, the answer is the guard's
// own for an unreadable pane -- nothing pressed.
func TestExecuteStallWithThePromptInTheBoxAndNoStatusDoesNotPressEnter(t *testing.T) {
	withPromptRetrySettle(t, 0)
	in := validInput()
	in.UseWorktree = true
	in.Prompt = "implement the fix"
	ops, err := Build(in)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	m := stalledOnceMock(claudeScreen("", "implement the fix"))
	m.agentWait = func(timeout time.Duration, until []herdrc.AgentStatus) (bool, error) {
		if slices.Equal(until, []herdrc.AgentStatus{herdrc.AgentBlocked}) {
			return false, errors.New("herdr agent wait pane-1: exit status 1")
		}
		return isReactionWait(timeout, until), nil
	}

	result := Execute(context.Background(), m, ops, ExecOpts{}, nil)

	if want := indexOfKind(ops, OpAgentPrompt); result.FailedIndex != want {
		t.Fatalf("FailedIndex = %d, want %d: %+v", result.FailedIndex, want, result)
	}
	if n := countCallsWithPrefix(m.calls, "PaneSendKeys"); n != 0 {
		t.Errorf("PaneSendKeys called %d times, want 0: %v", n, m.calls)
	}
	if !result.PromptUnconfirmed {
		t.Error("PromptUnconfirmed = false, want true: the text was typed")
	}
}
