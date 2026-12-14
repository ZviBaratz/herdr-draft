// settings.go is --settings: a Claude Code settings file this one session
// is started with, handed to the agent as `claude --settings FILE`.
//
// Like --worker it has no form control behind it, and unlike --worker it
// does change how the agent is launched, so it is worth saying why it is
// still not a precedent for a flag that changes what the plan builds. It
// adds nothing to plan.Input and changes no op Build makes: it travels to
// plan.Execute in plan.ExecOpts, which is where the differences between
// the two front ends live (ExecOpts.AgentSettingsFile says which one this
// is). The popup's person starts a session in their repository's own
// settings; a caller starting many sessions hands each a lean profile.
//
// The file is read here, once, before anything is made, so a path that
// names nothing or a file that is not JSON is a usage error rather than an
// agent that exits in a pane nobody watches. That read is not bounded the
// way checks.go bounds git's questions: the file is the caller's own, not
// on the project's mount.
package create

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"

	"github.com/ZviBaratz/herdr-draft/internal/pathx"
	"github.com/ZviBaratz/herdr-draft/internal/policy"
)

// settingsFlagName is the flag's own name on this command line.
const settingsFlagName = "settings"

// agentSettingsArg is Claude Code's flag for an additional settings file:
// what --settings becomes on the agent's command line, and what
// [agents.extra_args] must not already pass beside it.
const agentSettingsArg = "--settings"

// agentSettingsFile is --settings resolved and checked: the absolute path
// plan.ExecOpts hands the agent, or "" when the flag was not given.
//
// A relative path is made absolute against this command's own directory:
// the agent's shell starts in the session's directory, where the same
// relative path would name another file or none. Every refusal is a usage
// error, made before anything is created.
func agentSettingsFile(req request, resolved resolution) (string, error) {
	if !req.set[settingsFlagName] {
		return "", nil
	}
	kind := resolved.input.AgentKind
	if kind != policy.AgentKind {
		return "", fmt.Errorf("--settings does not apply to agent kind %s: it is %s's own --settings flag", kind, policy.AgentKind)
	}
	if resolved.machine.Remote() {
		return "", errors.New("--settings does not apply to a session on another machine: the file is on this one")
	}
	if extraArgsPassSettings(resolved.input.ExtraArgs) {
		return "", errors.New("[agents.extra_args] already passes --settings, and the agent would be handed two: drop one")
	}
	path := pathx.Resolve(req.settings)
	if err := checkSettingsFile(path); err != nil {
		return "", fmt.Errorf("--settings %s: %w", path, err)
	}
	return path, nil
}

// extraArgsPassSettings reports whether [agents.extra_args] already hands
// the agent a settings flag, in either of its spellings.
func extraArgsPassSettings(extraArgs []string) bool {
	return slices.ContainsFunc(extraArgs, func(arg string) bool {
		return arg == agentSettingsArg || strings.HasPrefix(arg, agentSettingsArg+"=")
	})
}

// checkSettingsFile refuses a path that is not a regular file holding one
// JSON object, which is what a Claude Code settings file is.
func checkSettingsFile(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return errors.New("no such file")
		}
		return err
	}
	if !info.Mode().IsRegular() {
		// A directory, and a pipe too: `--settings <(jq ...)` hands this a
		// /proc/self/fd path that names nothing in the agent's own process,
		// and a named pipe with no writer would block the read below.
		return fmt.Errorf("is not a regular file (%s), which a settings file is", describeFileType(info.Mode()))
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var settings map[string]any
	if err := json.Unmarshal(body, &settings); err != nil {
		var typeErr *json.UnmarshalTypeError
		if errors.As(err, &typeErr) {
			return errors.New("is JSON but not a JSON object, which a settings file is")
		}
		return fmt.Errorf("not JSON: %w", err)
	}
	if settings == nil {
		// `null` decodes into a map without an error, and is not one.
		return errors.New("is JSON but not a JSON object, which a settings file is")
	}
	return nil
}

// describeFileType names what a path that is not a regular file is
// instead, for the refusal's message.
func describeFileType(mode fs.FileMode) string {
	switch {
	case mode.IsDir():
		return "a directory"
	case mode&fs.ModeNamedPipe != 0:
		return "a pipe"
	case mode&fs.ModeSocket != 0:
		return "a socket"
	case mode&fs.ModeDevice != 0:
		return "a device"
	default:
		return mode.Type().String()
	}
}
