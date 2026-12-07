package herdrc

import (
	"context"
	"strings"
	"testing"
	"time"
)

// TestAgentPromptErrorLeavesThePromptOut: a failed `agent prompt` names the
// command, the pane and what herdr said, and not the text it was sending.
// The popup shows this error under its rows, where a prompt's own words read
// as instructions from herdr-draft (#395), and every caller hands the text
// back on its own (plan.ExecResult.PromptText).
func TestAgentPromptErrorLeavesThePromptOut(t *testing.T) {
	const promptText = "Delete the old parser.\n\nThen run the migration."
	for _, tc := range []struct {
		name, bin, want string
	}{
		{"herdr failing the send", fakeHerdrFailEnvelope(t, "agent_prompt_failed", "PTY actor closed"), "PTY actor closed"},
		{"the wait running out", fakeHerdrFailEnvelope(t, promptWaitTimeoutCode, "timed out waiting for agent status"), "timed out waiting"},
		{"a stall", fakeHerdrFailEnvelope(t, "agent_prompt_stalled", "no observed working state"), "no observed working state"},
		{"the agent gone", fakeHerdrFailEnvelope(t, "agent_not_running", "agent is no longer running"), "no longer running"},
		{"a code with no sentinel", fakeHerdrFailEnvelope(t, "agent_blocked", "agent is blocked"), "agent is blocked"},
		{"stderr that is no envelope", fakeHerdrFail(t, "connection refused"), "connection refused"},
		{"an answer that is not JSON", func() string { bin, _ := fakeHerdr(t, "not json"); return bin }(), "parse response"},
		{"no herdr to run", "/nonexistent/herdr", "no such file"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := &CLIRunner{Bin: tc.bin, Machine: "box"}
			err := runner.AgentPrompt(context.Background(), AgentPromptReq{Target: "w1:p1", Text: promptText, WaitTimeout: time.Second})
			if err == nil {
				t.Fatal("AgentPrompt succeeded, want an error")
			}
			for _, promptWords := range []string{"Delete the old parser", "run the migration"} {
				if strings.Contains(err.Error(), promptWords) {
					t.Errorf("the error quotes the prompt (%q): %s", promptWords, err)
				}
			}
			for _, want := range []string{"herdr --machine box agent prompt w1:p1: ", tc.want} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the error does not say %q: %s", want, err)
				}
			}
		})
	}
}
