package suggest

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/ZviBaratz/herdr-draft/internal/config"
)

// The combinations of settings that refuse every suggestion (suggest spec
// §4). Each would otherwise be paid for by something account_dir was set to
// exclude.
var (
	errCommandWithAccountDir = errors.New("[suggest] sets both command and account_dir, and a command pays for itself")
	errNoPicker              = errors.New("[suggest] account_dir needs [clauth] picker")
	errRelativeAccountDir    = errors.New("[suggest] account_dir is not an absolute path (write it from ~ or /)")
	errClauthOff             = errors.New("[suggest] account_dir needs clauth, and [clauth] enabled is false")
	errBlankCommand          = errors.New("[suggest] command names no program")
	errRelativeCommand       = errors.New("[suggest] command is a relative path: write it from /, or name a program on PATH")
)

// ErrNoAccountFromPicker is a pick that named no account directory, which a
// call paid for by account_dir cannot run without.
var ErrNoAccountFromPicker = errors.New("the account picker named no account directory")

// CheckSettings is the reason cfg can answer no suggestion, or nil. It comes
// before the account picker is asked, so a refused combination spends no pick.
func CheckSettings(cfg config.Config) error {
	settings := cfg.Suggest
	hasCommand := len(settings.Command) > 0
	hasAccountDir := settings.AccountDir != ""
	switch {
	case hasCommand && hasAccountDir:
		return errCommandWithAccountDir
	case hasCommand && strings.TrimSpace(settings.Command[0]) == "":
		// Not the same as leaving it out, which `command = []` is: somebody
		// meant their prompts to go to a program of their own, and the
		// built-in suggester would send them elsewhere.
		return errBlankCommand
	case hasCommand && isRelativePath(settings.Command[0]):
		// It would be looked for where the suggester runs, which is no place
		// the user had in mind.
		return errRelativeCommand
	case hasAccountDir && cfg.Clauth.Enabled != nil && !*cfg.Clauth.Enabled:
		return errClauthOff
	case hasAccountDir && strings.TrimSpace(cfg.Clauth.Picker) == "":
		return errNoPicker
	case hasAccountDir && !filepath.IsAbs(settings.AccountDir):
		return errRelativeAccountDir
	default:
		return nil
	}
}

// isRelativePath reports whether program is a path, and not a name to look up
// on PATH, that does not start at the root. One written from `~` is relative
// too, since no shell expands it.
func isRelativePath(program string) bool {
	return strings.ContainsRune(program, filepath.Separator) && !filepath.IsAbs(program)
}

// New is the suggester cfg asks for, or the reason there is none. stateDir is
// the plugin's state directory, and may be "".
//
// accountConfigDir is the config_dir the account picker gave for account_dir,
// and "" without one. With account_dir set it is required, and there is no
// fallback: a suggestion the chosen pool cannot pay for is refused, and no
// other login is tried (suggest spec §2.1, decision 5).
func New(cfg config.Config, stateDir, accountConfigDir string) (Suggester, error) {
	if err := CheckSettings(cfg); err != nil {
		return nil, err
	}
	if len(cfg.Suggest.Command) > 0 {
		return commandSuggester{argv: cfg.Suggest.Command, stateDir: stateDir}, nil
	}
	if cfg.Suggest.AccountDir == "" {
		return claudeSuggester{stateDir: stateDir}, nil
	}
	if !filepath.IsAbs(accountConfigDir) {
		return nil, ErrNoAccountFromPicker
	}
	return claudeSuggester{stateDir: stateDir, configDir: accountConfigDir, environ: os.Environ()}, nil
}
