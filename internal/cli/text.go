package cli

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

// printable returns a text that is safe to print on a terminal, on one line.
//
// What the command prints comes from outside: a task typed by a person, a
// file name of a repository, the name a workflow gives itself. A terminal
// reads control characters in such a text as commands (move the cursor,
// change the title, hide what follows), and characters that reverse the
// reading direction make one text read as another. They are printed the way
// Go writes them in a string, such as \x1b and \u202e, so the text is shown
// as it was typed and does nothing.
//
// Letters of every script, signs and emoji are left alone, and so are the
// characters that mean something to a shell or to HTML: printing them runs
// nothing.
func printable(text string) string {
	var b strings.Builder
	for _, r := range text {
		if unicode.IsPrint(r) {
			b.WriteRune(r)
			continue
		}
		quoted := strconv.QuoteRune(r) // 'x' with x escaped
		b.WriteString(quoted[1 : len(quoted)-1])
	}
	return b.String()
}

// printableLines is printable for a text of several lines, such as the body
// of a task. The lines and the tabs are kept, so the text reads as it was
// typed, and each stretch between them is made safe on its own.
func printableLines(text string) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i, line := range lines {
		cells := strings.Split(line, "\t")
		for j, cell := range cells {
			cells[j] = printable(cell)
		}
		lines[i] = strings.Join(cells, "\t")
	}
	return strings.Join(lines, "\n")
}

// counted is a number with its noun, in the singular for one: "1 file",
// "3 files".
func counted(n int, noun string) string {
	return countedAs(n, noun, noun+"s")
}

// countedAs is counted for a noun whose plural is not its singular with an
// s: "1 branch", "3 branches".
func countedAs(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}
