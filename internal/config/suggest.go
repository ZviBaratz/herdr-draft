package config

// SuggestConfig is the optional `[suggest]` table (suggest spec §4): whether
// the popup may ask a model to fill in the form from the prompt, and who
// answers and pays.
//
// config.toml-only, and never remembered. A repository cannot set any of it
// (repo.go's repoDeniedKeys): it decides where the user's prompts are sent,
// and names a command to run.
type SuggestConfig struct {
	// Configured is whether the file has a [suggest] table at all, even an
	// empty one. The table is the switch, as [machine] is.
	Configured bool `toml:"-"`
	// OnTab makes ⇥ out of the prompt ask too. Off by default, so a key
	// people press out of habit never starts a model call they did not ask
	// for.
	OnTab bool `toml:"on_tab"`
	// AccountDir is the directory whose account, from the account picker,
	// pays for every suggestion. Load expands its `~`. "" is whatever login
	// the popup's environment gives.
	//
	// Nothing here checks it against the other keys. suggest.CheckSettings
	// does, because a combination that cannot work refuses each suggestion
	// with a reason rather than the popup.
	AccountDir string `toml:"account_dir"`
	// Command is a program (argv, no shell) that answers in place of the
	// built-in suggester (docs/suggester.md). Empty is the same as leaving it
	// out.
	Command []string `toml:"command"`
}
