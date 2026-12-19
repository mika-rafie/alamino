package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/mika-rafie/alamino/internal/core"
	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/handoff"
)

// exitError is a failure printed as it is, with no prefix, that ends the
// program with its own exit code. The helper commands of a role end so, as
// the role files say they do.
type exitError struct {
	code int
	text string
}

func (e *exitError) Error() string { return e.text }

// roleVariable names the role a helper command acts for, as the role files
// say.
const roleVariable = "SWARMFORGE_ROLE"

const (
	sendUsage = "Usage:\n" +
		"  swarm_handoff.sh <draft-file>\n" +
		"  swarm_handoff.sh --help\n\n" +
		"Write the draft under ./tmp/ in the assigned worktree.\n" +
		"Do not use /tmp as scratch.\n\n" +
		"Draft formats:\n\n" +
		"type: git_handoff\n" +
		"to: <role>[,<role>...]\n" +
		"priority: NN\n" +
		"task: <short-stable-task-name>\n\n" +
		"The helper fills priority 50, the commit and the task from the card.\n" +
		"Do not type a SHA. Extra headers (coverage, CRAP) are invalid.\n" +
		"Extra lines after the headers are ignored.\n\n" +
		"type: note\n" +
		"to: <role>[,<role>...]\n" +
		"priority: NN\n" +
		"message: <one line, max 80 chars>"
	readyUsage   = "Usage: ready_for_next.sh"
	doneUsage    = "Usage: done_with_current.sh"
	mergeUsage   = "Usage: merge_and_process.sh <sender> <commit>"
	requestUsage = "Usage:\n  pack_dashboard_request.sh clarify <question-file>"
)

// auditInstruction is what the audit gate asks of a role it challenged.
var auditInstruction = []string{
	"Re-read the complete inbound task payload and every source it references.",
	"Compare the completed work product against every requirement and constraint,",
	"including interactions, boundaries, failure cases, and negative requirements.",
	"Establish requirement-to-evidence traceability appropriate to your role:",
	"every requirement must be covered by the work, supported by relevant verification,",
	"or identified as a gap.",
	"Review the complete committed diff, tests and checks, generated artifacts,",
	"and unrelated working-tree changes. Passing tools or clean formatting alone do",
	"not establish that the task is complete.",
	"Fix every finding, commit the corrections, rerun applicable checks, and repeat",
	"this audit against the revised candidate before running the handoff command again.",
}

func newHandoff() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "handoff",
		Short: "The helper commands a role runs in the worktree of a card",
		Long: "The helper commands a role of a pack runs in the worktree of its card, under the\n" +
			"names its role files give them (ready_for_next.sh and the others), which the app\n" +
			"writes as scripts that run these. The role is named by SWARMFORGE_ROLE.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	cmd.AddCommand(
		helper("ready", "Take the next work of the role: ready_for_next.sh", readyUsage, 0, 0, runReady),
		helper("done", "Complete the work of the role: done_with_current.sh", doneUsage, 0, 0, runDone),
		helper("send", "Hand a draft on: swarm_handoff.sh <draft-file>", sendUsage, 1, 1, runSend),
		helper("merge", "Check the worktree holds a handed-off commit: merge_and_process.sh <sender> <commit>", mergeUsage, 2, 2, runMerge),
		helper("request", "Ask the person a question: pack_dashboard_request.sh clarify <question-file>", requestUsage, 2, 2, runRequest),
		helper("tool", "Ask for a tool: swarm_tool.sh require|ensure <tool>", handoff.ToolUsage, 2, 2, runTool),
	)
	return cmd
}

// helper is one helper command. It reads its arguments as the swarm-forge
// script of its name does: --help or -h anywhere prints its usage, and a
// wrong count of arguments prints it as a failure. Nothing else is read as
// a flag, so a draft whose name starts with a dash is still a draft.
func helper(name, short, usage string, least, most int,
	run func(ctx context.Context, e *handoff.Engine, s helperSeat, args []string, out io.Writer) error,
) *cobra.Command {
	return &cobra.Command{
		Use:                name,
		Short:              short,
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if slices.Contains(args, "--help") || slices.Contains(args, "-h") {
				_, err := fmt.Fprintln(cmd.OutOrStdout(), usage)
				return err
			}
			if len(args) < least || len(args) > most {
				return &exitError{code: 1, text: usage}
			}
			return withCore(cmd, func(ctx context.Context, c *core.Core) error {
				e, err := c.Handoffs()
				if err != nil {
					return err
				}
				dir, err := os.Getwd()
				if err != nil {
					return err
				}
				err = run(ctx, e, helperSeat{dir: dir, role: os.Getenv(roleVariable)}, args, cmd.OutOrStdout())
				return helperFailure(err)
			})
		},
	}
}

// helperSeat is where a helper command was run, and for which role.
type helperSeat struct {
	dir, role string
}

func (h helperSeat) seat(ctx context.Context, e *handoff.Engine) (handoff.Seat, error) {
	return e.SeatAt(ctx, h.dir, h.role)
}

// helperFailure turns what the engine refused into what the helper prints
// and the code it ends with.
func helperFailure(err error) error {
	var refusal *handoff.Refusal
	var invalid *handoff.Invalid
	switch {
	case errors.As(err, &refusal):
		return &exitError{code: refusal.Code, text: refusal.Error()}
	case errors.As(err, &invalid):
		lines := []string{"HANDOFF INVALID: " + invalid.Draft, "", "Errors:"}
		for _, e := range invalid.Errors {
			lines = append(lines, "- "+e)
		}
		lines = append(lines, "", sendUsage)
		return &exitError{code: 2, text: strings.Join(lines, "\n")}
	}
	return err
}

func runReady(ctx context.Context, e *handoff.Engine, h helperSeat, _ []string, out io.Writer) error {
	s, err := h.seat(ctx, e)
	if err != nil {
		return err
	}
	got, err := e.Receive(ctx, s)
	if err != nil {
		return err
	}
	var b strings.Builder
	switch {
	case len(got.Items) == 0:
		b.WriteString("NO_TASK\n")
	case !got.Batch:
		writeItem(&b, got.Items[0])
	default:
		first := got.Items[0]
		fmt.Fprintf(&b, "BATCH: %d\nCOUNT: %d\nTASK_NAME: %s\nPRIORITY: %02d\n",
			first.ID, len(got.Items), printable(first.TaskName), first.Priority)
		for i, item := range got.Items {
			fmt.Fprintf(&b, "\nBATCH_ITEM: %d\n", i+1)
			writeItem(&b, item)
		}
	}
	_, err = io.WriteString(out, b.String())
	return err
}

// writeItem writes an inbox item as swarm-forge's ready_for_next.sh does.
// The task the app gives the entry role is a note from no role.
func writeItem(b *strings.Builder, item handoff.Item) {
	from, kind := item.From, item.Type
	if kind == db.HandoffTask {
		from, kind = "(New Task)", db.HandoffNote
	}
	fmt.Fprintf(b, "TASK: %d\nFROM: %s\nTYPE: %s\nPRIORITY: %02d\nTASK_NAME: %s\nPAYLOAD:\n",
		item.ID, from, kind, item.Priority, printable(item.TaskName))
	b.WriteString(printableLines(item.Payload))
}

func runDone(ctx context.Context, e *handoff.Engine, h helperSeat, _ []string, out io.Writer) error {
	s, err := h.seat(ctx, e)
	if err != nil {
		return err
	}
	done, err := e.Done(ctx, s)
	if err != nil {
		return err
	}
	return writeCompleted(out, done)
}

func writeCompleted(out io.Writer, done handoff.Completed) error {
	var b strings.Builder
	for _, id := range done.Items {
		fmt.Fprintf(&b, "COMPLETED: %d\n", id)
	}
	if done.Batch && len(done.Items) > 0 {
		fmt.Fprintf(&b, "COMPLETED_BATCH: %d\n", done.Items[0])
	}
	if done.MailWaiting {
		b.WriteString("MAIL_WAITING\n")
	} else {
		b.WriteString("NO_TASK\n")
	}
	_, err := io.WriteString(out, b.String())
	return err
}

func runSend(ctx context.Context, e *handoff.Engine, h helperSeat, args []string, out io.Writer) error {
	s, err := h.seat(ctx, e)
	if err != nil {
		return err
	}
	draft := args[0]
	if !filepath.IsAbs(draft) {
		draft = filepath.Join(h.dir, draft)
	}
	if _, err := os.Stat(draft); err != nil {
		return &exitError{code: 1, text: "Draft file not found: " + args[0]}
	}
	sent, err := e.Send(ctx, s, draft)
	if err != nil {
		return err
	}
	if c := sent.Challenge; c != nil {
		_, err := fmt.Fprintf(out, "AUDIT_REQUIRED\nHANDOFF_NOT_QUEUED\nTASK_ID: %d\nCOMMIT: %s\n\n%s\n",
			s.Card.TaskID, c.Commit, strings.Join(auditInstruction, "\n"))
		return err
	}
	if _, err := fmt.Fprintf(out, "HANDOFF QUEUED: %d\n", sent.Handoff); err != nil {
		return err
	}
	if sent.Completed != nil {
		return writeCompleted(out, *sent.Completed)
	}
	return nil
}

func runMerge(ctx context.Context, e *handoff.Engine, h helperSeat, args []string, out io.Writer) error {
	s, err := h.seat(ctx, e)
	if err != nil {
		return err
	}
	commit, err := e.Merged(ctx, s, args[0], args[1])
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "MERGED: %s %s\n", printable(args[0]), commit)
	return err
}

func runRequest(ctx context.Context, e *handoff.Engine, h helperSeat, args []string, out io.Writer) error {
	if args[0] != "clarify" {
		return &exitError{code: 1, text: "alamino asks the person only what a role asks with clarify, and the person answers in alamino.\n\n" + requestUsage}
	}
	s, err := h.seat(ctx, e)
	if err != nil {
		return err
	}
	question := args[1]
	if !filepath.IsAbs(question) {
		question = filepath.Join(h.dir, question)
	}
	if info, err := os.Stat(question); err != nil || !info.Mode().IsRegular() {
		return &exitError{code: 1, text: "Question file not found: " + args[1]}
	}
	id, err := e.Ask(ctx, s, question)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "clar-%d\n", id)
	return err
}

func runTool(_ context.Context, _ *handoff.Engine, _ helperSeat, args []string, _ io.Writer) error {
	if args[0] != "require" && args[0] != "ensure" {
		return &exitError{code: 1, text: handoff.ToolUsage}
	}
	return handoff.Tool(args[0], args[1])
}
