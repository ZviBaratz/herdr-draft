package config

import (
	"slices"
	"strings"
	"testing"
)

// Without the key herdr-draft does not know where an account keeps its
// Claude Code files, and `create` makes no folder-trust check: every
// installation that never set it behaves as it did before the key existed.
func TestLoad_ClauthAccountConfigDirDefaultsToUnset(t *testing.T) {
	cfg, err := Load(t.TempDir())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := cfg.Clauth.AccountConfigDir; got != "" {
		t.Errorf("Clauth.AccountConfigDir = %q, want it unset", got)
	}
	if got := cfg.Clauth.AccountConfigDirWarning; got != "" {
		t.Errorf("an unset key warned about itself: %q", got)
	}
}

func TestLoad_ClauthAccountConfigDirAcceptedShapes(t *testing.T) {
	for name, template := range map[string]string{
		"under home, one directory an account":  "~/.local/state/claude-account-dirs/{account}",
		"absolute, one directory an account":    "/var/lib/seats/{account}/claude",
		"no placeholder: every account shares":  "~/.claude-shared",
		"the placeholder inside a path element": "/seats/acct-{account}",
	} {
		t.Run(name, func(t *testing.T) {
			dir := writeConfigBody(t, "[clauth]\naccount_config_dir = \""+template+"\"\n")
			cfg, err := Load(dir)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if got := cfg.Clauth.AccountConfigDir; got != template {
				t.Errorf("Clauth.AccountConfigDir = %q, want %q", got, template)
			}
			if len(cfg.ClauthWarnings()) != 0 {
				t.Errorf("a usable template warned: %v", cfg.ClauthWarnings())
			}
		})
	}
}

// A template herdr-draft cannot use switches the check off and says so, on
// the list both `create` and the popup read: a check pointed at the wrong
// file would answer from some other account's record.
func TestLoad_ClauthAccountConfigDirRejectedShapesSwitchTheCheckOffWithAReason(t *testing.T) {
	for name, tc := range map[string]struct{ template, wantReason string }{
		"a relative path":       {"seats/{account}", "not an absolute path"},
		"the placeholder twice": {"/seats/{account}/{account}", "2 times"},
		"spaces around it":      {" /seats/{account}", "spaces around it"},
		"a tilde that is not ~": {"~other/seats/{account}", "not an absolute path"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := writeConfigBody(t, "[clauth]\naccount_config_dir = \""+tc.template+"\"\n")
			cfg, err := Load(dir)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if got := cfg.Clauth.AccountConfigDir; got != "" {
				t.Errorf("Clauth.AccountConfigDir = %q, want it switched off", got)
			}
			warning := cfg.Clauth.AccountConfigDirWarning
			for _, want := range []string{"account_config_dir", tc.wantReason, tc.template, "will not check folder trust"} {
				if !strings.Contains(warning, want) {
					t.Errorf("warning %q does not say %q", warning, want)
				}
			}
			if !slices.Contains(cfg.ClauthWarnings(), warning) {
				t.Errorf("ClauthWarnings() = %v, which leaves the warning out", cfg.ClauthWarnings())
			}
		})
	}
}

func TestAccountConfigDirFor(t *testing.T) {
	const home = "/home/u"
	for name, tc := range map[string]struct{ template, account, want string }{
		"under home":              {"~/.state/seats/{account}", "alpha-1", "/home/u/.state/seats/alpha-1"},
		"absolute":                {"/seats/{account}/claude", "alpha-1", "/seats/alpha-1/claude"},
		"home itself":             {"~", "alpha-1", "/home/u"},
		"one directory for all":   {"~/.claude-shared", "alpha-1", "/home/u/.claude-shared"},
		"inside a path element":   {"/seats/acct-{account}", "beta", "/seats/acct-beta"},
		"a trailing slash is cut": {"/seats/{account}/", "beta", "/seats/beta"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := AccountConfigDirFor(tc.template, tc.account, home); got != tc.want {
				t.Errorf("AccountConfigDirFor(%q, %q) = %q, want %q", tc.template, tc.account, got, tc.want)
			}
		})
	}
}
