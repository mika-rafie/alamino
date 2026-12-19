package pack

import (
	"bufio"
	"bytes"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/mika-rafie/alamino/internal/agentcfg"
	"github.com/mika-rafie/alamino/internal/types"
)

// ConfigFile is the name of a pack's configuration, as swarm-forge names it.
const ConfigFile = "swarmforge.conf"

// Receive is how a role takes the items queued for it.
type Receive string

const (
	// ReceiveTask takes one item at a time. It is the mode of a line that
	// names none.
	ReceiveTask Receive = "task"
	// ReceiveBatch takes every item queued at the same priority as one batch.
	ReceiveBatch Receive = "batch"
)

// Propagation is where a role's handoff goes besides the next role.
type Propagation string

const (
	// ForwardOnly sends a handoff to the next role only. It is the
	// propagation of a line that names none.
	ForwardOnly Propagation = "forward-only"
	// BackOne also sends a merge-only copy to the role just before.
	BackOne Propagation = "back-one"
	// BackAll also sends a merge-only copy to every role before.
	BackAll Propagation = "back-all"
)

// DefaultAgent is the agent a line names when it leaves the choice to the
// person: the agent the app is set to use by default.
const DefaultAgent types.AgentName = "default"

// The two worktree names with a meaning of their own. Master is the
// person's checkout in swarm-forge, and the role that has it is the one a
// new card starts with. None is a role with no worktree.
const (
	WorktreeMaster = "master"
	WorktreeNone   = "none"
)

// Role is one line of a pack's configuration.
type Role struct {
	// Name is the role's name as written, and the name of its role file.
	Name string
	// Agent is the agent the line names, in lower case, or DefaultAgent.
	Agent types.AgentName
	// Provider is the NAME of a provider=NAME token, or empty. Only a claude
	// role, or a role on the default agent, may name one.
	Provider string
	// Worktree is the worktree the line names. alamino runs every role of a
	// card in one worktree of its own, so only WorktreeMaster has a meaning:
	// it marks the role a card starts with.
	Worktree string
	// Visible is whether the line said "window" rather than
	// "window-invisible". alamino opens no terminal window for a role.
	Visible bool
	// Receive is the receive mode, ReceiveTask when the line names none.
	Receive Receive
	// Propagation is the propagation, ForwardOnly when the line names none.
	Propagation Propagation
	// ExtraArgs are the arguments the line gives the agent, one per token.
	// They go to the agent as arguments, never through a shell.
	ExtraArgs []string
}

const (
	directiveWindow    = "window"
	directiveInvisible = "window-invisible"
	providerPrefix     = "provider="
	lineShape          = "<window|window-invisible> <role> <agent> <worktree> [task|batch] [forward-only|back-one|back-all] [provider=NAME] [extra arguments...]"
)

var (
	roleName     = regexp.MustCompile(`^[A-Za-z0-9]+(-[A-Za-z0-9]+)*$`)
	worktreeName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	providerName = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
)

// ConfigError is a line of a configuration that the grammar does not allow.
// Line is 0 for an error about the file as a whole.
type ConfigError struct {
	Line    int
	Message string
}

func (e *ConfigError) Error() string {
	if e.Line == 0 {
		return e.Message
	}
	return fmt.Sprintf("line %d: %s", e.Line, e.Message)
}

// ParseConfig reads a pack's configuration and returns its roles in the
// order of its lines, which is the order of the pack.
//
// A line is blank, a comment that starts with "#", or a role:
//
//	<window|window-invisible> <role> <agent> <worktree> [task|batch] [forward-only|back-one|back-all] [extra arguments...]
//
// A provider=NAME token may stand anywhere after the worktree. The parse is
// strict: it refuses an unknown directive, an agent alamino does not know,
// a mode out of its place or given twice, a comment after a role, a role or
// a worktree named twice, and a configuration that does not give exactly
// one role the master worktree.
func ParseConfig(data []byte) ([]Role, error) {
	if !utf8.Valid(data) {
		return nil, &ConfigError{Message: "the configuration is not UTF-8 text"}
	}
	var roles []Role
	roleLine := map[string]int{}
	worktreeLine := map[string]int{}
	scanner := bufio.NewScanner(bytes.NewReader(data))
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		role, err := parseLine(line)
		if err != nil {
			return nil, &ConfigError{Line: lineNo, Message: err.Error()}
		}
		key := strings.ToLower(role.Name)
		if first, ok := roleLine[key]; ok {
			return nil, &ConfigError{Line: lineNo, Message: fmt.Sprintf("role %q is already named on line %d", role.Name, first)}
		}
		roleLine[key] = lineNo
		if role.Worktree != WorktreeNone {
			key := strings.ToLower(role.Worktree)
			if first, ok := worktreeLine[key]; ok {
				return nil, &ConfigError{Line: lineNo, Message: fmt.Sprintf("worktree %q of role %q is already given on line %d", role.Worktree, role.Name, first)}
			}
			worktreeLine[key] = lineNo
		}
		roles = append(roles, role)
	}
	if err := scanner.Err(); err != nil {
		return nil, &ConfigError{Line: lineNo + 1, Message: err.Error()}
	}
	if len(roles) == 0 {
		return nil, &ConfigError{Message: "the configuration names no role"}
	}
	if _, ok := worktreeLine[WorktreeMaster]; !ok {
		return nil, &ConfigError{Message: "no role has the master worktree, and exactly one must"}
	}
	return roles, nil
}

func parseLine(line string) (Role, error) {
	fields := strings.Fields(line)
	if len(fields) < 4 {
		return Role{}, fmt.Errorf("a role line is %s", lineShape)
	}
	role := Role{Name: fields[1], Worktree: fields[3], Receive: ReceiveTask, Propagation: ForwardOnly}
	switch fields[0] {
	case directiveWindow:
		role.Visible = true
	case directiveInvisible:
	default:
		return Role{}, fmt.Errorf("unknown directive %q: a role line starts with %q or %q", fields[0], directiveWindow, directiveInvisible)
	}
	if !roleName.MatchString(role.Name) {
		return Role{}, fmt.Errorf("role name %q may hold only letters, digits and single hyphens between them", role.Name)
	}
	agent, err := parseAgent(fields[2])
	if err != nil {
		return Role{}, fmt.Errorf("role %q: %w", role.Name, err)
	}
	role.Agent = agent
	if !worktreeName.MatchString(role.Worktree) {
		return Role{}, fmt.Errorf("role %q: worktree %q may hold only letters, digits, '.', '_' and '-', and may not start with '.', '_' or '-'", role.Name, role.Worktree)
	}
	if err := parseTrailing(&role, fields[4:]); err != nil {
		return Role{}, fmt.Errorf("role %q: %w", role.Name, err)
	}
	return role, nil
}

func parseAgent(token string) (types.AgentName, error) {
	agent := types.AgentName(strings.ToLower(token))
	if agent == DefaultAgent || agentcfg.Known(agent) {
		return agent, nil
	}
	return "", fmt.Errorf("unknown agent %q: name one alamino runs, or %q for the app's default", token, DefaultAgent)
}

// parseTrailing reads the tokens after the worktree: the receive mode, the
// propagation, a provider and the extra arguments.
func parseTrailing(role *Role, tokens []string) error {
	receiveSet, propagationSet := false, false
	for _, token := range tokens {
		switch {
		case strings.HasPrefix(token, "#"):
			return fmt.Errorf("%q starts a comment, and a comment must be on a line of its own", token)
		case strings.HasPrefix(token, providerPrefix):
			if role.Provider != "" {
				return fmt.Errorf("a role names one provider at most, and this one names %q and %q", role.Provider, strings.TrimPrefix(token, providerPrefix))
			}
			name := strings.TrimPrefix(token, providerPrefix)
			if !providerName.MatchString(name) {
				return fmt.Errorf("provider %q may hold only letters, digits, '.', '_' and '-'", name)
			}
			role.Provider = name
		case isReceive(token):
			if receiveSet || propagationSet || len(role.ExtraArgs) > 0 {
				return outOfPlace(token)
			}
			role.Receive, receiveSet = Receive(token), true
		case isPropagation(token):
			if propagationSet || len(role.ExtraArgs) > 0 {
				return outOfPlace(token)
			}
			role.Propagation, propagationSet = Propagation(token), true
		default:
			role.ExtraArgs = append(role.ExtraArgs, token)
		}
	}
	if role.Provider != "" && role.Agent != types.AgentClaude && role.Agent != DefaultAgent {
		return fmt.Errorf("provider %q is only for claude, and the role's agent is %q", role.Provider, role.Agent)
	}
	return nil
}

func outOfPlace(token string) error {
	return fmt.Errorf("%q is out of place or given twice: a role line is %s", token, lineShape)
}

func isReceive(token string) bool {
	return token == string(ReceiveTask) || token == string(ReceiveBatch)
}

func isPropagation(token string) bool {
	switch Propagation(token) {
	case ForwardOnly, BackOne, BackAll:
		return true
	}
	return false
}
