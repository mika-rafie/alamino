package core

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// lineBreaks is every character a screen or a terminal reads as the start of
// a new line.
const lineBreaks = "\n\r\v\f\u0085\u2028\u2029"

// checkedLine returns a text that is shown on one line, such as the title of
// a task, with the space around it removed. what names the text in the
// refusal, as in "the title".
func checkedLine(what, text string, most int) (string, error) {
	text = strings.TrimSpace(text)
	if err := checkText(what, text, most); err != nil {
		return "", err
	}
	if strings.ContainsAny(text, lineBreaks) {
		return "", fmt.Errorf("%s is one line, and this one has a line break in it", what)
	}
	return text, nil
}

// checkedBlock returns a text of any number of lines, such as the body of a
// task. The lines are kept as they were typed. Only what no reader sees is
// changed: a line ends with a line feed whatever system it was typed on, and
// the empty lines before the text and the space after it are removed.
func checkedBlock(what, text string, most int) (string, error) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.TrimRight(text, " \t\n\r")
	for {
		first, rest, found := strings.Cut(text, "\n")
		if !found || strings.TrimSpace(first) != "" {
			break
		}
		text = rest
	}
	if err := checkText(what, text, most); err != nil {
		return "", err
	}
	return text, nil
}

// checkText refuses what cannot be kept and passed on as a text: bytes that
// are not text, a NUL, which no program takes inside an argument, and more
// characters than most.
func checkText(what, text string, most int) error {
	if !utf8.ValidString(text) {
		return fmt.Errorf("%s is not valid text", what)
	}
	if strings.ContainsRune(text, 0) {
		return fmt.Errorf("%s has a NUL character in it, which no program takes inside an argument", what)
	}
	if n := utf8.RuneCountInString(text); n > most {
		return fmt.Errorf("%s is %d characters long, and %d is the most", what, n, most)
	}
	return nil
}
