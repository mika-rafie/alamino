package agent

import (
	"github.com/mika-rafie/alamino/internal/git"
	"github.com/mika-rafie/alamino/internal/runenv"
)

// CompactAdviserDisableEnvVar is set to "1" in the environment of every
// spawned agent subprocess, including managed agent servers that can load host
// plugins, so the compact-adviser plugin stays inert during an unattended run.
// The process that spawns the agents is unchanged; only agent children receive
// the flag. The values compact-adviser recognizes as true are 1, true, yes and
// on. It is appended last so an overlay or an ambient value cannot drop or
// weaken it.
const CompactAdviserDisableEnvVar = "COMPACT_ADVISER_DISABLE"

// subprocessContext centralizes environment policy shared by every agent
// adapter, including persistent server-backed adapters.
type subprocessContext struct {
	environment runenv.Overlay
}

func newSubprocessContext(environment runenv.Overlay) subprocessContext {
	return subprocessContext{environment: environment.Clone()}
}

func (c subprocessContext) gitSafeEnv(dir string, extra ...[]string) []string {
	return gitSafeEnvWithOverlay(dir, c.environment, extra...)
}

func (c subprocessContext) overlay() runenv.Overlay {
	return c.environment.Clone()
}

// gitSafeEnv returns the environment for a spawned agent subprocess with git
// forced into non-interactive mode. Agents shell out to git directly (for
// example `git rebase --continue` during conflict resolution), which would
// otherwise open $EDITOR and hang in the headless subprocess until the agent
// times out.
//
// It also drops inherited Git identity and config-injection variables (see
// git.SubprocessEnvironment) and sets CompactAdviserDisableEnvVar, which is
// appended last so it wins over any ambient or overlay value.
//
// dir must be the value assigned to cmd.Dir so PWD stays coupled to the working
// directory; see git.NonInteractiveEnv for why this matters.
func gitSafeEnv(dir string, extra ...[]string) []string {
	return gitSafeEnvWithOverlay(dir, runenv.Overlay{}, extra...)
}

func gitSafeEnvWithOverlay(dir string, overlay runenv.Overlay, extra ...[]string) []string {
	base := overlay.Apply(nil)
	env := git.NonInteractiveEnvFrom(base, dir)
	if len(extra) > 0 {
		env = append(env, extra[0]...)
	}
	return append(git.SubprocessEnvironment(env), CompactAdviserDisableEnvVar+"=1")
}
