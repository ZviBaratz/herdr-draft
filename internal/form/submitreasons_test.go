package form

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/ZviBaratz/herdr-draft/internal/plan"
)

// The failure screen's two reasons in full (#395): the failed step's, which
// its row cuts, and the one remove is unavailable for.

// swallowedStepReason and swallowedCleanReason are the two sentences
// internal/plan writes when a dialog took the prompt, each ending in what
// the user is to do or know.
const (
	swallowedStepReason = "keep this session and answer the dialog, then read the pane before pasting the prompt -- " +
		`the agent is showing "Quick safety check": the prompt was typed, and none of it is on the screen`
	swallowedCleanReason = "a dialog was up after the prompt was typed, with no trace of the prompt on the screen, " +
		"so its Enter may have answered that dialog and whether any of it reached the agent is unknown. " +
		"Read the pane before removing anything."
	shortPromptPath = "/state/herdr/zvibaratz.draft/unsent-prompt.txt"
	longPromptPath  = "/home/somebody/.local/state/herdr/plugins/zvibaratz.draft/a-long-state-directory/unsent-prompt.txt"
)

// swallowedPromptView is the failure screen for a prompt a dialog took,
// with the prompt saved at promptPath.
func swallowedPromptView(promptPath string) *SubmitView {
	v := newSubmitTestView()
	v.SetSteps([]Step{
		{Label: "workspace", Detail: "Fix login redirect loop", State: plan.StepDone},
		{Label: "claude", Detail: "fix-login-redirect-loop", State: plan.StepDone},
		{Label: "prompt", Detail: swallowedStepReason, State: plan.StepFailed},
	})
	v.SetFailure(
		plan.ExecResult{FailedIndex: 2, PromptText: "Work on ENG-101", PromptUnconfirmed: true},
		plan.CleanDecision{Allowed: false, Reason: swallowedCleanReason})
	v.SetUnsentPrompt(promptPath, nil)
	return v
}

// explanationLines is what the view draws under its second rule, without
// the indent or the padding. The caller's window must be tall enough to
// draw that rule and the one closing the card.
func explanationLines(t *testing.T, v *SubmitView, w, h int) []string {
	t.Helper()
	lines := strippedFrameLines(v, w, h)
	var rules []int
	for i, line := range lines {
		if strings.Contains(line, "──") {
			rules = append(rules, i)
		}
	}
	const rulesWithAnExplanation = 3
	if len(rules) != rulesWithAnExplanation {
		t.Fatalf("ViewAt(%d,%d) draws %d rules, want %d:\n%s", w, h, len(rules), rulesWithAnExplanation, strings.Join(lines, "\n"))
	}
	var body []string
	for _, line := range lines[rules[1]+1 : rules[2]] {
		body = append(body, strings.TrimSpace(line))
	}
	return body
}

// regionText is every line between the step rows and the card's closing
// rule, blank ones and the second rule included, without the indent or the
// padding: what explanationLines reads, at a size too short for that rule.
func regionText(v *SubmitView, w, h int) []string {
	f := layoutFrame(h, len(v.steps))
	rows := f.Region
	if f.Rule2 {
		rows++
	}
	end := regionLastLine(f, h) + 1
	var text []string
	for _, line := range strippedFrameLines(v, w, h)[end-rows : end] {
		text = append(text, strings.TrimSpace(line))
	}
	return text
}

// TestSubmitView_FailureSaysBothReasonsInFull is #395's own "after" sketch
// at the size the popup ships at, and the same screen at 80x24 and at
// 57x18, the popup herdr leaves on a 60x20 terminal.
func TestSubmitView_FailureSaysBothReasonsInFull(t *testing.T) {
	v := swallowedPromptView(shortPromptPath)

	want := []string{
		"prompt: keep this session and answer the dialog, then read the pane before pasting the prompt --",
		`the agent is showing "Quick safety check": the prompt was typed, and none of it is on the screen`,
		"delivery unconfirmed — read the pane, then paste from:",
		shortPromptPath,
		"remove unavailable  a dialog was up after the prompt was typed, with no trace of the prompt on",
		"the screen, so its Enter may have answered that dialog and whether any of it reached the agent is",
		"unknown. Read the pane before removing anything.",
	}
	if got := explanationLines(t, v, 101, 30); !reflect.DeepEqual(got, want) {
		t.Errorf("the explanation at 101x30 =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	for _, size := range [][2]int{{80, 24}, {57, 18}} {
		got := strings.Join(regionText(v, size[0], size[1]), " ")
		for _, whole := range []string{"prompt: " + swallowedStepReason, shortPromptPath, "remove unavailable  " + swallowedCleanReason} {
			if !strings.Contains(got, whole) {
				t.Errorf("at %dx%d the explanation does not say %q whole:\n%s", size[0], size[1], whole, got)
			}
		}
	}
}

// TestSubmitView_ReasonIsRepeatedExactlyWhenItsRowCutsIt walks a reason
// across the value column's width, so the repeat and the row's own cut
// cannot disagree by a cell: the row ends in its marker if and only if the
// explanation repeats the reason.
func TestSubmitView_ReasonIsRepeatedExactlyWhenItsRowCutsIt(t *testing.T) {
	const w, h = 80, 24
	_, inner := contentBox(w)
	_, valueW := labelCol(inner)
	for _, reasonWidth := range []int{valueW - 1, valueW, valueW + 1} {
		for _, filler := range []string{"x", "é", "界"} {
			reason := strings.Repeat(filler, reasonWidth/ansi.StringWidth(filler))
			reason += strings.Repeat("x", reasonWidth-ansi.StringWidth(reason))
			v := newSubmitTestView()
			v.SetSteps([]Step{{Label: "claude", Detail: reason, State: plan.StepFailed}})
			v.SetFailure(plan.ExecResult{}, plan.CleanDecision{Allowed: true})

			frame := strippedFrame(v, w, h)
			isCut := strings.Contains(frame, "…")
			isRepeated := strings.Contains(frame, "claude: ")
			wantCut := reasonWidth > valueW
			if isCut != wantCut || isRepeated != wantCut {
				t.Errorf("%d cells of %q in a %d-cell row: cut = %t, repeated = %t, want both %t:\n%s",
					reasonWidth, filler, valueW, isCut, isRepeated, wantCut, frame)
			}
		}
	}
}

// TestSubmitView_EveryStoppedScreenRepeatsACutReason covers the screens
// failureBody returns early for. The repeat goes above everything else
// each of them says.
func TestSubmitView_EveryStoppedScreenRepeatsACutReason(t *testing.T) {
	const reason = "linked_worktree_source: New and open worktree actions start from the repo parent workspace."
	for _, tc := range []struct {
		name string
		stop func(v *SubmitView)
		// next is how the line under the repeat starts.
		next string
	}{
		{"a dead end", func(v *SubmitView) {
			v.SetDeadEnd(plan.ExecResult{NothingCreated: true}, "")
		}, "nothing was created"},
		{"a dead end with an unsent prompt", func(v *SubmitView) {
			v.SetDeadEnd(plan.ExecResult{PromptText: "Work on ENG-101"}, "")
			v.SetUnsentPrompt(shortPromptPath, nil)
		}, "prompt not sent"},
		{"a remove that kept the branch", func(v *SubmitView) {
			v.SetFailure(plan.ExecResult{}, plan.CleanDecision{Allowed: true, Branch: plan.BranchDeleted})
			v.SetCleanedKeepingBranch("zvi/fix-login-redirect-loop", "it holds 1 commit(s) nothing else does")
		}, "removed the worktree"},
		{"a choice with a failed remove", func(v *SubmitView) {
			v.SetFailure(plan.ExecResult{}, plan.CleanDecision{Allowed: true})
			v.SetCleanFailed(errors.New("herdr: workspace not found"))
		}, "remove failed: "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := newSubmitTestView()
			v.SetSteps([]Step{
				{Label: "worktree", Detail: reason, State: plan.StepFailed},
				{Label: "claude", State: plan.StepPending},
			})
			tc.stop(v)
			body := explanationLines(t, v, 80, 24)
			const repeatLines = 2
			if len(body) <= repeatLines {
				t.Fatalf("the explanation is %q, want the %d lines of the repeat and then %q", body, repeatLines, tc.next)
			}
			if got, want := strings.Join(body[:repeatLines], " "), "worktree: "+reason; got != want {
				t.Errorf("the explanation starts %q, want %q", got, want)
			}
			if !strings.HasPrefix(body[repeatLines], tc.next) {
				t.Errorf("the line under the repeat = %q, want it to start %q", body[repeatLines], tc.next)
			}
		})
	}
}

// TestSubmitView_FailedRemoveIsWrapped: herdr's reason for failing a remove
// is as long as it likes, and was cut mid-word at the edge.
func TestSubmitView_FailedRemoveIsWrapped(t *testing.T) {
	const reason = "herdr worktree remove --workspace ws-1: exit status 1: the checkout could not be deleted " +
		"because a process in it is still running; stop it and try again"
	v := newSubmitTestView()
	v.SetSteps(sampleStepsFailed())
	v.SetFailure(plan.ExecResult{FailedIndex: 2}, plan.CleanDecision{Allowed: true})
	v.SetCleanFailed(errors.New(reason))

	got := strings.Join(explanationLines(t, v, 80, 24), " ")
	if want := "remove failed: " + reason + " remove undoes everything this create made"; got != want {
		t.Errorf("the explanation = %q, want %q", got, want)
	}
}

// TestSubmitView_ShortPopupNeverBeheadsAReason sweeps the sizes at which
// the explanation does not fit. Whatever is given up:
//
//   - some of the remove reason on screen means its "remove unavailable"
//     is too, and a reason with its end cut off says so with a marker;
//   - the saved prompt keeps its lead and its path wherever a one-line
//     remove reason would have left them room, as it did before the reason
//     wrapped (v2 spec §12: "The unsent-prompt path keeps its own row");
//   - the step's reason is the first to go, so any line of it on screen
//     means everything below it is whole.
func TestSubmitView_ShortPopupNeverBeheadsAReason(t *testing.T) {
	const (
		minHeight, maxHeight = 3, 32
		removeLead           = "remove unavailable"
		promptLead           = "delivery unconfirmed"
		pathStart            = "/"
	)
	for _, promptPath := range []string{shortPromptPath, longPromptPath} {
		v := swallowedPromptView(promptPath)
		for _, w := range []int{30, 37, 44, 51, 57, 64, 72, 80, 93, 101, 110} {
			for h := minHeight; h <= maxHeight; h++ {
				size := fmt.Sprintf("%dx%d, path %s", w, h, promptPath)
				lines := strippedFrameLines(v, w, h)
				body := regionText(v, w, h)

				removeAt := indexWithPrefix(body, removeLead)
				if removeAt < 0 {
					t.Fatalf("%s: %q is not on screen:\n%s", size, removeLead, strings.Join(lines, "\n"))
				}
				shownReason := strings.TrimPrefix(strings.Join(body[removeAt:], " "), removeLead+"  ")
				isWhole := shownReason == swallowedCleanReason
				head, isMarked := strings.CutSuffix(shownReason, "…")
				if !isWhole && !(isMarked && strings.HasPrefix(swallowedCleanReason, head)) {
					t.Fatalf("%s: the remove reason is neither whole nor a marked head of itself: %q", size, shownReason)
				}

				const promptAndOneRemoveLine = 3
				if len(body) >= promptAndOneRemoveLine {
					if removeAt < 2 || !strings.HasPrefix(body[removeAt-2], promptLead) || !strings.HasPrefix(body[removeAt-1], pathStart) {
						t.Fatalf("%s: the saved prompt lost its lines to the remove reason:\n%s", size, strings.Join(lines, "\n"))
					}
				}
				hasStepReason := strings.Contains(strings.Join(body, " "), "safety check")
				if hasStepReason && !isWhole {
					t.Fatalf("%s: the step's reason is on screen above a cut remove reason:\n%s", size, strings.Join(lines, "\n"))
				}
			}
		}
	}
}

// indexWithPrefix is the index of the first line starting with prefix, or
// -1.
func indexWithPrefix(lines []string, prefix string) int {
	for i, line := range lines {
		if strings.HasPrefix(line, prefix) {
			return i
		}
	}
	return -1
}

// TestSubmitView_ShortPopupKeepsWhatFailedWithItsReason is the same rule
// for a failed remove, which is clipped before the saved prompt: the tail
// of herdr's message without "remove failed" reads as the step's.
func TestSubmitView_ShortPopupKeepsWhatFailedWithItsReason(t *testing.T) {
	const reason = "alpha bravo charlie delta echo foxtrot golf hotel india juliett kilo lima mike november oscar " +
		"papa quebec romeo sierra tango uniform victor whiskey xray yankee zulu"
	v := newSubmitTestView()
	v.SetSteps(sampleStepsFailed())
	v.SetFailure(plan.ExecResult{FailedIndex: 2}, plan.CleanDecision{Allowed: true})
	v.SetCleanFailed(errors.New(reason))

	for h := 5; h <= 24; h++ {
		frame := strippedFrame(v, 57, h)
		hasTail := strings.Contains(frame, "zulu")
		hasSome := strings.Contains(frame, "alpha")
		hasLead := strings.Contains(frame, "remove failed: ")
		if hasLead != hasSome || (hasTail && !hasLead) {
			t.Errorf("at 57x%d the reason is on screen without its lead:\n%s", h, frame)
		}
		if hasLead && !hasTail && !strings.Contains(frame, "…") {
			t.Errorf("at 57x%d the reason is cut with no mark:\n%s", h, frame)
		}
	}
}

// TestSubmitView_AWordWiderThanThePopupIsMarkedWhereItIsCut: a path with no
// space in it cannot be wrapped at one, and an unmarked cut reads as the
// path's end.
func TestSubmitView_AWordWiderThanThePopupIsMarkedWhereItIsCut(t *testing.T) {
	widePath := "/wt/" + strings.Repeat("herdr-draft/", 10)
	v := newSubmitTestView()
	v.SetSteps([]Step{{Label: "worktree", Detail: "fatal: " + widePath + " already exists", State: plan.StepFailed}})
	v.SetDeadEnd(plan.ExecResult{NothingCreated: true}, "")

	body := explanationLines(t, v, 80, 24)
	if len(body) < 3 || !strings.HasPrefix(body[1], "/wt/") || !strings.HasSuffix(body[1], "…") || body[2] != "already exists" {
		t.Errorf("the explanation = %q, want the path cut with a mark on its own line and the words after it", body)
	}
}

// TestWrapAtSpaces_BreaksASpanThatCannotFit: a backticked command is kept
// on one line to be copied, but one wider than the line was clipped there,
// and so was everything after a lone backtick, which git and others use to
// open a `quoted' name.
func TestWrapAtSpaces_BreaksASpanThatCannotFit(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		want       []string
	}{
		{"a command wider than the line", "remove it with `git worktree remove /wt/fix-login` by hand",
			[]string{"remove it with `git worktree", "remove /wt/fix-login` by", "hand"}},
		{"a backtick that never closes", "unknown option `foo' was given to the command here",
			[]string{"unknown option `foo' was", "given to the command here"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const limit = 28
			if got := wrapAtSpaces(tc.text, limit); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("wrapAtSpaces = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestSubmitView_RemoveLineIsWholeAtTheSmallestPopup: an allowed remove's
// line ends in what happens to the branch, and at 57 cells lost it.
func TestSubmitView_RemoveLineIsWholeAtTheSmallestPopup(t *testing.T) {
	v := newSubmitTestView()
	v.SetSteps(sampleStepsFailed())
	v.SetFailure(plan.ExecResult{FailedIndex: 2}, plan.CleanDecision{Allowed: true, Branch: plan.BranchKept})

	got := strings.Join(explanationLines(t, v, 57, 18), " ")
	if want := "remove deletes the worktree and its workspace, but keeps the branch"; got != want {
		t.Errorf("the explanation = %q, want %q", got, want)
	}
}

// TestSubmitView_ReasonsCarryNoControlCharacters: the three wrapped reasons
// can quote another program, down to the last lines of a pane.
func TestSubmitView_ReasonsCarryNoControlCharacters(t *testing.T) {
	// Past the row's cut, so only the explanation draws the end of it.
	// The row is checked too: ansi.Truncate keeps an escape past its cut.
	hostile := strings.Repeat("word ", 20) + "end\x1b[2J\u009b\aed"
	v := newSubmitTestView()
	v.SetSteps([]Step{{Label: "claude", Detail: hostile, State: plan.StepFailed}})
	v.SetFailure(plan.ExecResult{}, plan.CleanDecision{Allowed: false, Reason: hostile})
	v.SetCleanFailed(errors.New(hostile))

	raw := v.ViewAt(101, 30)
	for _, bad := range []string{"\x1b[2J", "\u009b", "\a"} {
		if strings.Contains(raw, bad) {
			t.Errorf("the render carries %q", bad)
		}
	}
	const wrappedReasons = 3
	if got := strings.Count(ansi.Strip(raw), "end[2Jed"); got != wrappedReasons {
		t.Errorf("%d of the %d reasons reach their end:\n%s", got, wrappedReasons, ansi.Strip(raw))
	}
}

// TestSubmitView_AFailedRemoveIsAlwaysVisible: `c` that failed must change
// the screen wherever there is a row for it, or it looks like a dead key.
// Wrapping the line that says what remove does took that row in a short
// popup (#400's review). The row count is the one the screen had when
// neither line wrapped: one each for the two, and the saved prompt's.
func TestSubmitView_AFailedRemoveIsAlwaysVisible(t *testing.T) {
	const minHeight, maxHeight = 3, 32
	for _, fate := range []plan.BranchFate{plan.BranchDeleted, plan.BranchKept} {
		for _, prompt := range []string{"", "Work on ENG-101"} {
			v := newSubmitTestView()
			v.SetSteps(sampleStepsFailed())
			v.SetFailure(plan.ExecResult{FailedIndex: 2, PromptText: prompt}, plan.CleanDecision{Allowed: true, Branch: fate})
			v.SetUnsentPrompt(shortPromptPath, nil)
			v.SetCleanFailed(errors.New("workspace not found"))
			rowsNeeded := 2
			if prompt != "" {
				rowsNeeded += 2
			}
			for _, w := range []int{30, 38, 44, 57, 70, 80, 101, 110} {
				for h := minHeight; h <= maxHeight; h++ {
					body := regionText(v, w, h)
					if len(body) < rowsNeeded {
						continue
					}
					failedAt := indexWithPrefix(body, "remove failed: ")
					if failedAt < 0 {
						t.Fatalf("%dx%d, prompt %q: nothing says the remove failed:\n%s", w, h, prompt, strippedFrame(v, w, h))
					}
					removeAt := indexWithPrefix(body, "remove deletes")
					promptAt := indexWithPrefix(body, "prompt not sent")
					if removeAt < failedAt || (prompt != "" && (promptAt < failedAt || promptAt > removeAt)) {
						t.Fatalf("%dx%d: want the failed remove, the saved prompt, then the remove line:\n%s", w, h, strippedFrame(v, w, h))
					}
				}
			}
		}
	}
}

// TestSubmitView_AClippedRepeatSaysWhoseItIs: a reason longer than the room
// for it keeps its end, and its first line on screen carries the step's
// label and a marker, on each screen that repeats it. Without them the
// explanation opened mid-sentence (#400's review).
func TestSubmitView_AClippedRepeatSaysWhoseItIs(t *testing.T) {
	const minHeight, maxHeight = 3, 32
	reason := "first " + strings.Repeat("several more words of it ", 60) + "last"
	for _, tc := range []struct {
		name string
		stop func(v *SubmitView)
	}{
		{"a dead end", func(v *SubmitView) { v.SetDeadEnd(plan.ExecResult{PromptText: "x"}, "zvi/fix") }},
		{"a kept branch", func(v *SubmitView) {
			v.SetFailure(plan.ExecResult{}, plan.CleanDecision{Allowed: true, Branch: plan.BranchDeleted})
			v.SetCleanedKeepingBranch("zvi/fix", "it holds 1 commit(s) nothing else does")
		}},
		{"a failed remove", func(v *SubmitView) {
			v.SetFailure(plan.ExecResult{PromptText: "x"}, plan.CleanDecision{Allowed: true})
			v.SetCleanFailed(errors.New("workspace not found"))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := newSubmitTestView()
			v.SetSteps([]Step{{Label: "prompt", Detail: reason, State: plan.StepFailed}})
			tc.stop(v)
			for _, w := range []int{30, 57, 80, 101} {
				for h := minHeight; h <= maxHeight; h++ {
					body := regionText(v, w, h)
					endsAt := -1
					for i, line := range body {
						if strings.HasSuffix(line, "last") {
							endsAt = i
						}
					}
					if endsAt < 0 {
						continue // no room for any of it
					}
					if !strings.HasPrefix(body[0], "prompt: … ") {
						t.Fatalf("%dx%d: the clipped repeat opens %q, want the label and a marker:\n%s", w, h, body[0], strippedFrame(v, w, h))
					}
				}
			}
			if body := regionText(v, 101, 30); !strings.Contains(strings.Join(body, " "), "last") {
				t.Errorf("at 101x30 the repeat lost its end:\n%s", strippedFrame(v, 101, 30))
			}
		})
	}
}

// TestSubmitView_AClippedRepeatIsAnUnbrokenEndOfItsReason: the words that
// make way for the label and its marker are the first ones on their line, so
// the marker stands for everything missing. A word dropped anywhere else
// would leave a hole in the sentence with nothing to show it.
//
// The widths from 50 to 57 are eight in a row because a word and its space
// take eight cells here, so the marked line fits exactly at one of them. If
// the screen allowed it a cell too many, that is where it would be cut, with
// a second marker.
func TestSubmitView_AClippedRepeatIsAnUnbrokenEndOfItsReason(t *testing.T) {
	const (
		minHeight, maxHeight = 3, 32
		mark                 = "prompt: … "
		// wordCount words are more than the tallest, widest window here holds.
		wordCount = 600
	)
	words := make([]string, wordCount)
	for i := range words {
		// Each word differs, so a hole cannot pass for the text around it.
		words[i] = fmt.Sprintf("word%d", i)
	}
	reason := strings.Join(words, " ")
	lastWord := words[wordCount-1]

	v := newSubmitTestView()
	v.SetSteps([]Step{{Label: "prompt", Detail: reason, State: plan.StepFailed}})
	v.SetDeadEnd(plan.ExecResult{NothingCreated: true}, "")
	for _, w := range []int{30, 50, 51, 52, 53, 54, 55, 56, 57, 80, 101} {
		clippedRepeats := 0
		for h := minHeight; h <= maxHeight; h++ {
			repeat, _, hasEnd := strings.Cut(strings.Join(regionText(v, w, h), " "), lastWord)
			if !hasEnd {
				continue // no room for any of it
			}
			clippedRepeats++
			shown, isMarked := strings.CutPrefix(repeat+lastWord, mark)
			if !isMarked || !strings.HasSuffix(reason, " "+shown) {
				t.Fatalf("%dx%d: the repeat is not %q and an unbroken end of the reason:\n%s", w, h, mark, strippedFrame(v, w, h))
			}
			markedLine := regionText(v, w, h)[0]
			if markedLine == mark+shown {
				continue // the reason's last line, which may have had room to spare
			}
			// The mark is wider than a word, so it costs a full line its
			// first one: the word just before what is shown.
			missing := strings.Fields(strings.TrimSuffix(reason, shown))
			lastMissing := missing[len(missing)-1]
			if _, inner := contentBox(w); ansi.StringWidth(markedLine+" "+lastMissing) <= inner {
				t.Fatalf("%dx%d: %q made way for the mark, and the line has room for it:\n%s", w, h, lastMissing, strippedFrame(v, w, h))
			}
		}
		if clippedRepeats == 0 {
			t.Errorf("no height at width %d shows a clipped repeat, so nothing was checked", w)
		}
	}
}

// TestContinuedLine_DropsOnlyTheWordsThatDoNotFit: a line that fits exactly
// behind its mark keeps every word, and one cell less costs it the first.
func TestContinuedLine_DropsOnlyTheWordsThatDoNotFit(t *testing.T) {
	const mark, line = "prompt: …", "one two three"
	exactFit := ansi.StringWidth(mark + " " + line)
	for _, tc := range []struct {
		name  string
		limit int
		want  string
	}{
		{"an exact fit", exactFit, "prompt: … one two three"},
		{"one cell too few", exactFit - 1, "prompt: … two three"},
		{"room for the mark alone", ansi.StringWidth(mark), mark},
	} {
		if got := continuedLine(mark, line, tc.limit); got != tc.want {
			t.Errorf("%s: continuedLine(%q, %q, %d) = %q, want %q", tc.name, mark, line, tc.limit, got, tc.want)
		}
	}
}

// TestSubmitView_UnavailableReasonKeepsItsCommandWhole: plan.CleanCheck's
// refusal for a reused space carries a command to copy, which a wrap at any
// space would split.
func TestSubmitView_UnavailableReasonKeepsItsCommandWhole(t *testing.T) {
	const command = "`git worktree remove /wt/herdr-draft/fix-login`"
	v := newSubmitTestView()
	v.SetSteps(sampleStepsFailed())
	v.SetFailure(plan.ExecResult{FailedIndex: 2}, plan.CleanDecision{
		Reason: "this session joined a workspace that was already open; remove it yourself with " + command + " if unwanted",
	})
	for _, w := range []int{57, 80, 101} {
		if frame := strippedFrame(v, w, 24); !strings.Contains(frame, command) {
			t.Errorf("at %dx24 the command is split:\n%s", w, frame)
		}
	}
}

// TestSubmitView_AFailureDoesNotRepeatAnEarlierWarning: only the step the
// plan stopped on is repeated. An earlier step's warning keeps its row.
func TestSubmitView_AFailureDoesNotRepeatAnEarlierWarning(t *testing.T) {
	steps := sampleStepsDoneWithWarning()
	steps[2] = Step{Label: "prompt", Detail: swallowedStepReason, State: plan.StepFailed}
	v := newSubmitTestView()
	v.SetSteps(steps)
	v.SetFailure(plan.ExecResult{FailedIndex: 2}, plan.CleanDecision{Allowed: true})

	body := explanationLines(t, v, 80, 24)
	if !strings.HasPrefix(body[0], "prompt: ") || indexWithPrefix(body, "worktree: ") >= 0 {
		t.Errorf("the explanation = %q, want the failed step's reason and not the warning", body)
	}
}

// TestWrapAtSpaces_KeepsASpanExactlyAsWideAsTheLine is the edge of
// TestWrapAtSpaces_BreaksASpanThatCannotFit.
func TestWrapAtSpaces_KeepsASpanExactlyAsWideAsTheLine(t *testing.T) {
	const span = "`git branch -D fix-login`"
	want := []string{"run", span, "now"}
	if got := wrapAtSpaces("run "+span+" now", ansi.StringWidth(span)); !reflect.DeepEqual(got, want) {
		t.Errorf("wrapAtSpaces = %q, want %q", got, want)
	}
}
