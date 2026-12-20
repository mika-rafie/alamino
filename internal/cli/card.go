package cli

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/mika-rafie/alamino/internal/core"
	"github.com/mika-rafie/alamino/internal/status"
)

// stepMarks is how the state of a step is drawn in a line of steps. The
// help of alamino status says what each means.
var stepMarks = map[status.StepState]string{
	status.StepDone:       "[x]",
	status.StepCurrent:    "[>]",
	status.StepWaiting:    "[?]",
	status.StepFailed:     "[!]",
	status.StepNotReached: "[ ]",
}

// stepLegend says what the marks of a line of steps mean.
const stepLegend = "[x] done, [>] where the card is, [?] waiting on you, [!] failed, [ ] not reached"

// marked is a step as a line of steps writes it: its mark and its name.
func marked(step status.Step) string {
	mark, known := stepMarks[step.State]
	if !known {
		mark = "[" + printable(string(step.State)) + "]"
	}
	return mark + " " + printable(step.Label)
}

// laneName is what a lane is called in a table: its label, and for the lane
// of a role the pack the role is of, since two packs can give a role one
// name.
func laneName(lane core.Lane) string {
	if lane.Pack == "" {
		return printable(lane.Label)
	}
	return fmt.Sprintf("%s (%s)", printable(lane.Label), printable(lane.Pack))
}

// printAttention prints what waits on the person across the projects,
// above the board. When nothing waits it prints nothing.
func printAttention(out io.Writer, list []core.Attention) error {
	if len(list) == 0 {
		return nil
	}
	fmt.Fprintln(out, "Waiting on you")
	for _, entry := range list {
		fmt.Fprintf(out, "  %s  task %d  %s\n", printable(entry.Project), entry.Task, printable(entry.Title))
		if err := printWait(out, "    ", entry.Wait); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintln(out)
	return err
}

// printWait prints one thing that waits: what it is in the words of the
// app, then the text that came with it from outside, each line of it made
// safe for a terminal.
func printWait(out io.Writer, indent string, wait status.Wait) error {
	if _, err := fmt.Fprintf(out, "%s%s: %s\n", indent, printable(wait.Label), printable(wait.What)); err != nil {
		return err
	}
	if wait.Text == "" {
		return nil
	}
	for _, line := range strings.Split(printableLines(wait.Text), "\n") {
		if _, err := fmt.Fprintf(out, "%s  %s\n", indent, line); err != nil {
			return err
		}
	}
	return nil
}

// printCards prints the line of steps of each card of a project, above its
// tasks: the steps on one line, then what each step that has something to
// say says.
func printCards(out io.Writer, band core.ProjectBoard) error {
	if len(band.Cards) == 0 {
		return nil
	}
	fmt.Fprintln(out, "  Cards")
	for _, task := range band.Cards {
		steps := make([]string, len(task.Status.Steps))
		for i, step := range task.Status.Steps {
			steps[i] = marked(step)
		}
		fmt.Fprintf(out, "    %d  %s\n", task.ID, printable(task.Title))
		if _, err := fmt.Fprintf(out, "       %s\n", strings.Join(steps, "  ")); err != nil {
			return err
		}
		for _, step := range task.Status.Steps {
			if step.Note == "" {
				continue
			}
			if _, err := fmt.Fprintf(out, "       %s: %s\n", printable(step.Label), printable(step.Note)); err != nil {
				return err
			}
		}
	}
	return nil
}

// printSteps prints the line of steps of the card of a task, a step per
// line, and then what of the task waits on the person. A task with no card
// has neither.
func printSteps(out io.Writer, s status.Status) error {
	if len(s.Steps) > 0 {
		fmt.Fprintln(out, "\nSteps")
		table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		for _, step := range s.Steps {
			// A step with nothing to say ends at its state, with no cell after.
			if step.Note == "" {
				fmt.Fprintf(table, "  %s\t%s\n", marked(step), printable(step.StateLabel))
				continue
			}
			fmt.Fprintf(table, "  %s\t%s\t%s\n", marked(step), printable(step.StateLabel), printable(step.Note))
		}
		if err := table.Flush(); err != nil {
			return err
		}
	}
	if len(s.Waits) > 0 {
		fmt.Fprintln(out, "\nWaiting on you")
		for _, wait := range s.Waits {
			if err := printWait(out, "  ", wait); err != nil {
				return err
			}
		}
	}
	return nil
}
