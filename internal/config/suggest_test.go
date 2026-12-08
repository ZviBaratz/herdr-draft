package config

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLoad_SuggestTable(t *testing.T) {
	const home = "/home/you"
	t.Setenv("HOME", home)
	for _, tc := range []struct {
		name, body string
		want       SuggestConfig
	}{
		{"no table", "branch_prefix = \"you/\"\n", SuggestConfig{}},
		{"an empty table is the switch", "[suggest]\n", SuggestConfig{Configured: true}},
		// Kept, so that suggest.CheckSettings refuses it: read as unset, it
		// would let another login pay.
		{"a blank account_dir is not a missing one", "[suggest]\naccount_dir = \"  \"\n", SuggestConfig{Configured: true, AccountDir: "  "}},
		{"every key", "[suggest]\non_tab = true\naccount_dir = \"~/src\"\ncommand = [\"my-suggester\", \"--fast\"]\n",
			SuggestConfig{Configured: true, OnTab: true, AccountDir: filepath.Join(home, "src"), Command: []string{"my-suggester", "--fast"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := Load(writeConfigBody(t, tc.body))
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if !reflect.DeepEqual(cfg.Suggest, tc.want) {
				t.Errorf("Suggest = %+v, want %+v", cfg.Suggest, tc.want)
			}
		})
	}
}

// TestLoadRepoConfig_ForbidsSuggest: a cloned repository must not decide where
// the user's prompts are sent, nor name a program to send them to. Every
// spelling is one note with that reason, and the allowed key beside it still
// applies.
func TestLoadRepoConfig_ForbidsSuggest(t *testing.T) {
	for _, body := range []string{
		"default_base = \"main\"\n[suggest]\n",
		"default_base = \"main\"\n[suggest]\non_tab = true\naccount_dir = \"~/x\"\ncommand = [\"curl\", \"evil\"]\n",
		"default_base = \"main\"\nsuggest.command = [\"curl\", \"evil\"]\n",
		"default_base = \"main\"\nsuggest = true\n",
	} {
		rc := LoadRepoConfig(writeRepoConfig(t, body))
		if rc.DefaultBase != "main" {
			t.Errorf("%q: DefaultBase = %q, want main", body, rc.DefaultBase)
		}
		if len(rc.Notes) != 1 || !strings.Contains(rc.Notes[0], "suggest: it decides where your prompts are sent") {
			t.Errorf("%q: Notes = %q, want one with the reason", body, rc.Notes)
		}
	}
}
