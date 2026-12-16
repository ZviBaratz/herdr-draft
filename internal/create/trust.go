package create

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ZviBaratz/herdr-draft/internal/config"
	"github.com/ZviBaratz/herdr-draft/internal/gitx"
	"github.com/ZviBaratz/herdr-draft/internal/seattrust"
)

// This file is `create`'s folder-trust check. Claude Code asks, once per
// account and folder, whether the folder is trusted. In the popup a person
// answers; a session `create` starts has nobody there, so it stops at the
// question with an empty pane and its prompt unsent, after the worktree and
// the pane were made. The check reads the account's own record first and
// refuses a create that would stop there, naming the accounts that would not.
//
// It reads and grants nothing: trust is a person's answer, given in Claude
// Code. It is also `create`'s alone and adds nothing to plan.Input, the way
// plan.ExecOpts.TrustWait is the popup's alone: only one of the two has a
// person to wait for.
//
// The check is off until `[clauth] account_config_dir` says where an account
// keeps its files, since nothing here can work that out from a launcher. It
// also makes no check for a session that names no account, which is every
// session of an agent other than Claude and every session on another
// machine.

// SeatTrustSource is what the folder-trust check reads: an account's file,
// and the git questions that name the repository behind a checkout.
// Production reads the disk and runs git; every test replaces it.
type SeatTrustSource interface {
	// ReadFile reads a whole file, as os.ReadFile does.
	ReadFile(path string) ([]byte, error)
	// CommonDir is gitx.CommonDir: the git directory every checkout of
	// dir's repository shares, "" outside a repository.
	CommonDir(ctx context.Context, dir string) (string, error)
	// MainCheckoutTop is gitx.MainCheckoutTop: the top of the checkout dir
	// is in when that is the repository's own, "" for a linked worktree.
	MainCheckoutTop(ctx context.Context, dir string) (string, error)
	// RealPath is filepath.EvalSymlinks: path with every link in it
	// resolved.
	RealPath(path string) (string, error)
}

// hostSeatTrust is the production SeatTrustSource.
type hostSeatTrust struct{}

func (hostSeatTrust) ReadFile(path string) ([]byte, error) { return os.ReadFile(path) }

func (hostSeatTrust) CommonDir(ctx context.Context, dir string) (string, error) {
	return gitx.CommonDir(ctx, dir)
}

func (hostSeatTrust) MainCheckoutTop(ctx context.Context, dir string) (string, error) {
	return gitx.MainCheckoutTop(ctx, dir)
}

func (hostSeatTrust) RealPath(path string) (string, error) { return filepath.EvalSymlinks(path) }

func (d Deps) seatTrust() SeatTrustSource {
	if d.SeatTrust != nil {
		return d.SeatTrust
	}
	return hostSeatTrust{}
}

// trustCheck is one create's folder-trust check: the question Claude Code
// would ask of the session, and how to read any account's answer to it. A
// nil *trustCheck is a create the check does not apply to, and every method
// is safe to call on one.
type trustCheck struct {
	question seattrust.Question
	// typedStartDir is the start folder as the create was given it, when
	// that path runs through a link and so differs from question.StartDir.
	typedStartDir string
	// configDirTemplate is `[clauth] account_config_dir`, already validated.
	configDirTemplate string
	home              string
	source            SeatTrustSource
	deadline          time.Duration
	// knownAccounts is every account clauth reports, and why not when it
	// cannot say: the accounts a refusal looks through for ones to name.
	knownAccounts func(ctx context.Context) (accounts []string, whyUnknown string)
}

// How a refusal ends, and what a person does about it. One wording, so the
// three refusals cannot drift apart.
const (
	trustNothingCreated = "nothing was created"
	trustHowToGive      = "start a session there from the popup, which waits for the answer, " +
		"or open Claude Code in it once on that account"
	trustKeyHint = "`[clauth] account_config_dir` in config.toml says where each account's answers are"
)

// newTrustCheck is the folder-trust check for resolved, or nil when the
// check does not apply to it. An error is a question about the folder that
// could not be answered, which refuses the create like any other.
func newTrustCheck(ctx context.Context, resolved resolution, deps Deps, cl *clauthOnce) (*trustCheck, error) {
	in := resolved.input
	template := resolved.tiers.cfg.Clauth.AccountConfigDir
	// No account covers the two sessions whose record is not here to read:
	// plan.Build, which ran before this, refuses an account for an agent
	// other than Claude and for a session on another machine, which uses
	// that machine's own login.
	if template == "" || in.AccountPin == "" {
		return nil, nil
	}
	check := &trustCheck{
		configDirTemplate: template,
		home:              deps.home(),
		source:            deps.seatTrust(),
		deadline:          deps.checks().deadline,
		knownAccounts: func(ctx context.Context) ([]string, string) {
			return accountsClauthReports(ctx, resolved, deps, cl)
		},
	}
	if resolved.tiers.isGitRepo {
		repository, err := check.repositoryAskedAbout(ctx, in.ProjectDir, in.UseWorktree)
		if err != nil {
			return nil, fmt.Errorf("cannot tell which folder Claude Code's folder-trust question is about: %w", err)
		}
		check.question.MainRepository = repository
	}
	// A new worktree's own path is herdr's to choose, and is not known
	// until it is made: the question is then about the repository alone.
	if !in.UseWorktree {
		realDir, err := check.realStartDir(ctx, in.ProjectDir)
		if err != nil {
			return nil, err
		}
		check.question.StartDir = realDir
		if realDir != filepath.Clean(in.ProjectDir) {
			check.typedStartDir = in.ProjectDir
		}
	}
	return check, nil
}

// repositoryAskedAbout is the folder Claude Code records the answer under for
// a session in projectDir's repository. In the repository's own checkout that
// is the checkout's top. In a linked worktree, the one this create is about to
// make among them, it is the folder the shared git directory names. The two
// differ for a submodule, whose git directory is in its superproject's.
func (c *trustCheck) repositoryAskedAbout(ctx context.Context, projectDir string, isNewWorktree bool) (string, error) {
	if !isNewWorktree {
		checkoutTop, err := boundedErr(ctx, c.deadline, "finding the checkout "+projectDir+" is in",
			func(ctx context.Context) (string, error) { return c.source.MainCheckoutTop(ctx, projectDir) })
		if err != nil || checkoutTop != "" {
			return checkoutTop, err
		}
	}
	commonDir, err := boundedErr(ctx, c.deadline, "finding the git directory of "+projectDir,
		func(ctx context.Context) (string, error) { return c.source.CommonDir(ctx, projectDir) })
	if err != nil {
		return "", err
	}
	return seattrust.RecordFolder(commonDir), nil
}

// realStartDir is the folder a session given projectDir starts in, as
// Claude Code sees it: with every link resolved. Claude Code starts in the
// real folder and files its answers under real folders only, so a path
// through a link (`~/handoffs` for `~/Projects/handoffs`) would be judged on
// records that are never written, and the account's real answer missed. The
// project folder reaches here as typed, or as $PWD, which keeps the link.
//
// A path that cannot be resolved is judged as typed. Pre-flight has already
// found the folder, so that is a race with its removal or a permission on
// the way to it, and the session itself would fail at the same place. A
// resolve that never answers is a timeout, like every other bounded check.
func (c *trustCheck) realStartDir(ctx context.Context, projectDir string) (string, error) {
	realDir, err := boundedErr(ctx, c.deadline, "resolving the links in "+projectDir,
		func(context.Context) (string, error) { return c.source.RealPath(projectDir) })
	switch {
	case errors.Is(err, errCheckTimedOut):
		return "", err
	case err != nil:
		return filepath.Clean(projectDir), nil
	}
	return realDir, nil
}

// accountsClauthReports is the name of every account clauth's status lists,
// or why they are not known. A degraded status still carries the names, and
// names are all this reads.
func accountsClauthReports(ctx context.Context, resolved resolution, deps Deps, cl *clauthOnce) ([]string, string) {
	if deps.Clauth == nil || !clauthEnabled(resolved) {
		return nil, "clauth is not in use"
	}
	status, err := cl.get(ctx)
	switch {
	case errors.Is(err, exec.ErrNotFound):
		return nil, "clauth is not installed"
	case err != nil:
		return nil, fmt.Sprintf("clauth's status could not be read: %v", err)
	}
	if len(status.Profiles) == 0 {
		// An empty list is no more a reading of every account's record
		// than a status that could not be read.
		return nil, "clauth lists no accounts"
	}
	names := make([]string, 0, len(status.Profiles))
	for _, profile := range status.Profiles {
		names = append(names, profile.Name)
	}
	slices.Sort(names)
	return names, ""
}

// folder is the folder a refusal names: where the session starts, or for a
// worktree still to be made, the repository it is made from. A start folder
// reached through a link is named by its real path, which is the one an
// account's record must hold, and then by the path the create was given.
func (c *trustCheck) folder() string {
	if c.question.StartDir == "" {
		return c.question.MainRepository
	}
	if c.typedStartDir != "" {
		return c.question.StartDir + " (the real path of " + c.typedStartDir + ")"
	}
	return c.question.StartDir
}

// trusts reports whether account would start the session without being
// asked. An error is a record that could not be read, and never a no.
func (c *trustCheck) trusts(ctx context.Context, account string) (bool, error) {
	configDir := config.AccountConfigDirFor(c.configDirTemplate, account, c.home)
	what := "reading the folder-trust answers of " + account
	answers, err := boundedErr(ctx, c.deadline, what, func(context.Context) (seattrust.Answers, error) {
		return seattrust.Read(configDir, c.source.ReadFile)
	})
	if err != nil {
		return false, err
	}
	return answers.Trusts(c.question), nil
}

// survey sorts accounts into those that would not be asked and those whose
// record could not be read.
func (c *trustCheck) survey(ctx context.Context, accounts []string) (trusting, unread []string) {
	for _, account := range accounts {
		trusted, err := c.trusts(ctx, account)
		switch {
		case err != nil:
			unread = append(unread, account)
		case trusted:
			trusting = append(trusting, account)
		}
	}
	return trusting, unread
}

// beforePick is the check made before any account is picked. A named
// account is settled here. For `auto` it refuses only what no pick could
// fix: every account clauth reports was read, and none would get past the
// question. Anything less is left to the pick's own check.
func (c *trustCheck) beforePick(ctx context.Context, accountPin string) error {
	if c == nil {
		return nil
	}
	if accountPin != clauthAuto {
		return c.refusalFor(ctx, accountPin, false)
	}
	accounts, whyUnknown := c.knownAccounts(ctx)
	if whyUnknown != "" {
		return nil
	}
	trusting, unread := c.survey(ctx, accounts)
	if len(trusting) > 0 || len(unread) > 0 {
		return nil
	}
	return fmt.Errorf("no account has accepted Claude Code's folder-trust question for %s, so whichever one "+
		"the account picker chose, the session would stop at it with nobody to answer; %s, and no pick was made. "+
		"To give an account the folder, %s",
		c.folder(), trustNothingCreated, trustHowToGive)
}

// refusalFor is why a create on account must stop, or nil when the account
// would not be asked. isPickSpent says the account came from a pick that
// wrote the picker's ledger, which the refusal then owns up to: the protocol
// has no verb for handing one back.
func (c *trustCheck) refusalFor(ctx context.Context, account string, isPickSpent bool) error {
	if c == nil {
		return nil
	}
	outcome := trustNothingCreated
	if isPickSpent {
		outcome += ", and the account picker's pick of " + account + " is spent"
	}
	trusted, err := c.trusts(ctx, account)
	switch {
	case err != nil:
		// A read that ran out of time is wrapped like any other, and
		// refuse still finds it and answers ExitCheckTimedOut.
		return fmt.Errorf("cannot tell whether account %s has accepted Claude Code's folder-trust question for %s: "+
			"%w; %s. %s", account, c.folder(), err, outcome, trustKeyHint)
	case trusted:
		return nil
	}
	return fmt.Errorf("account %s has not accepted Claude Code's folder-trust question for %s, so the session "+
		"would stop at it with nobody to answer; %s. %s To give %s the folder, %s",
		account, c.folder(), outcome, c.othersSentence(ctx), account, trustHowToGive)
}

// othersSentence says which accounts would not be asked: the ones a caller
// can repeat the command with. The refused account is never among them.
func (c *trustCheck) othersSentence(ctx context.Context) string {
	accounts, whyUnknown := c.knownAccounts(ctx)
	if whyUnknown != "" {
		return "Which accounts have is not known: " + whyUnknown + "."
	}
	trusting, unread := c.survey(ctx, accounts)
	sentence := "No other account has."
	switch {
	case len(trusting) > 0:
		sentence = "Accounts that have: " + strings.Join(trusting, ", ") +
			"; pass one this project may bill with --account."
	case len(unread) > 0:
		// "No other" would be a claim about records nobody read.
		sentence = "No account that could be read has."
	}
	if len(unread) > 0 {
		sentence += " Could not read: " + strings.Join(unread, ", ") + "."
	}
	return sentence
}
