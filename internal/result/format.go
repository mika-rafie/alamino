package result

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// count is n and a noun, plural unless n is one.
func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return strconv.Itoa(n) + " " + noun + "s"
}

// thousands writes n with a comma between each group of three digits.
func thousands(n int64) string {
	digits := strconv.FormatInt(n, 10)
	sign := ""
	if n < 0 {
		sign, digits = "-", digits[1:]
	}
	var b strings.Builder
	for i, d := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(d)
	}
	return sign + b.String()
}

// took is how long something ran, to a tenth of a second, in seconds below
// a minute, as the command-line program writes it: 0.5s, 7.7s, 1m55.9s.
func took(millis int64) string {
	ran := (time.Duration(millis) * time.Millisecond).Round(100 * time.Millisecond)
	if ran < time.Minute {
		return fmt.Sprintf("%.1fs", ran.Seconds())
	}
	return ran.String()
}

// capital starts a sentence with a text of the package's own.
func capital(text string) string {
	if text == "" {
		return text
	}
	return strings.ToUpper(text[:1]) + text[1:]
}
