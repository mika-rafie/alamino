package handoff

import (
	"fmt"
	"strings"

	"github.com/mika-rafie/alamino/internal/db"
)

// NewTaskSender is the sender ready_for_next.sh names for the task the app
// gives the entry role, which no role sent.
const NewTaskSender = "(New Task)"

// Text is what ready_for_next.sh prints for the work it gave a role, in
// swarm-forge's TASK or BATCH shape, or NO_TASK when it gave none. The text
// is the same each time the same work is given, resumed or not, so a run
// of a role is given the item exactly as ready_for_next.sh prints it in
// that run. It holds text from outside the app: the title and body of the
// task.
func (r Received) Text() string {
	var b strings.Builder
	switch {
	case len(r.Items) == 0:
		b.WriteString("NO_TASK\n")
	case !r.Batch:
		writeItem(&b, r.Items[0])
	default:
		first := r.Items[0]
		fmt.Fprintf(&b, "BATCH: %d\nCOUNT: %d\nTASK_NAME: %s\nPRIORITY: %02d\n",
			first.ID, len(r.Items), first.TaskName, first.Priority)
		for i, item := range r.Items {
			fmt.Fprintf(&b, "\nBATCH_ITEM: %d\n", i+1)
			writeItem(&b, item)
		}
	}
	return b.String()
}

// writeItem writes an inbox item as swarm-forge's ready_for_next.sh does.
// The task the app gives the entry role is a note from no role, and so is
// the item of a return, from the return it is.
func writeItem(b *strings.Builder, item Item) {
	from, kind := item.From, item.Type
	if kind == db.HandoffTask {
		from, kind = NewTaskSender, db.HandoffNote
		switch {
		case item.Return == nil:
		case item.Return.Kind == db.ReturnSendBack:
			from = SendBackSender
		default:
			from = UpdateSender
		}
	}
	fmt.Fprintf(b, "TASK: %d\nFROM: %s\nTYPE: %s\nPRIORITY: %02d\nTASK_NAME: %s\nPAYLOAD:\n",
		item.ID, from, kind, item.Priority, item.TaskName)
	b.WriteString(item.Payload)
}

// Text is what done_with_current.sh prints for the work it completed, and
// what swarm_handoff.sh prints after a git_handoff completed it.
func (c Completed) Text() string {
	var b strings.Builder
	for _, id := range c.Items {
		fmt.Fprintf(&b, "COMPLETED: %d\n", id)
	}
	if c.Batch && len(c.Items) > 0 {
		fmt.Fprintf(&b, "COMPLETED_BATCH: %d\n", c.Items[0])
	}
	if c.MailWaiting {
		b.WriteString("MAIL_WAITING\n")
	} else {
		b.WriteString("NO_TASK\n")
	}
	return b.String()
}
