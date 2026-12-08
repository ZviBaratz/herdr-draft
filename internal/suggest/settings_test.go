package suggest

import (
	"errors"
	"testing"

	"github.com/ZviBaratz/herdr-draft/internal/config"
)

// TestNew_Refusals: a combination that cannot be paid for as configured gives
// a reason and no suggester, so nothing can fall back to another login.
func TestNew_Refusals(t *testing.T) {
	const accountDir, configDir = "/home/you/src", "/accounts/pool"
	withPicker := config.ClauthConfig{Picker: "my-picker"}
	for _, tc := range []struct {
		name             string
		suggest          config.SuggestConfig
		clauth           config.ClauthConfig
		accountConfigDir string
		want             error
		isSettingsFault  bool
	}{
		{"command and account_dir", config.SuggestConfig{Command: []string{"x"}, AccountDir: accountDir}, withPicker, configDir, errCommandWithAccountDir, true},
		{"account_dir and no picker", config.SuggestConfig{AccountDir: accountDir}, config.ClauthConfig{}, configDir, errNoPicker, true},
		{"a relative account_dir", config.SuggestConfig{AccountDir: "src"}, withPicker, configDir, errRelativeAccountDir, true},
		{"a blank command", config.SuggestConfig{Command: []string{" "}}, config.ClauthConfig{}, "", errBlankCommand, true},
		{"a command in the directory it runs in", config.SuggestConfig{Command: []string{"./x"}}, config.ClauthConfig{}, "", errRelativeCommand, true},
		{"a command from ~, which no shell expands", config.SuggestConfig{Command: []string{"~/bin/x"}}, config.ClauthConfig{}, "", errRelativeCommand, true},
		{"a blank account_dir", config.SuggestConfig{AccountDir: "  "}, withPicker, configDir, errRelativeAccountDir, true},
		{"clauth turned off", config.SuggestConfig{AccountDir: accountDir}, config.ClauthConfig{Picker: "my-picker", Enabled: ptr(false)}, configDir, errClauthOff, true},
		{"the picker gave no directory", config.SuggestConfig{AccountDir: accountDir}, withPicker, "", errNoAccountFromPicker, false},
		{"the picker gave a relative directory", config.SuggestConfig{AccountDir: accountDir}, withPicker, "pool", errNoAccountFromPicker, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.Config{Suggest: tc.suggest, Clauth: tc.clauth}
			suggester, err := New(cfg, t.TempDir(), tc.accountConfigDir)
			if suggester != nil || !errors.Is(err, tc.want) {
				t.Errorf("New = %v, %v; want %v", suggester, err, tc.want)
			}
			if err := CheckSettings(cfg); (err != nil) != tc.isSettingsFault {
				t.Errorf("CheckSettings = %v", err)
			}
		})
	}
}

// TestNew_PicksTheSuggester: `command = []` is the same as leaving it out.
func TestNew_PicksTheSuggester(t *testing.T) {
	for name, command := range map[string][]string{"no command": nil, "an empty command": {}} {
		if _, isClaude := mustNew(t, commandConfig(command...), "", "").(claudeSuggester); !isClaude {
			t.Errorf("%s: not the built-in suggester", name)
		}
	}
	if _, isCommand := mustNew(t, commandConfig("x"), "", "").(commandSuggester); !isCommand {
		t.Error("a command did not replace the built-in suggester")
	}
}
