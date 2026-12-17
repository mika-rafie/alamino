package db

import (
	"fmt"
	"time"
)

// timeLayout is how a moment is stored: UTC, to the millisecond, always the
// same width, so the text sorts in the order of the moments.
const timeLayout = "2006-01-02T15:04:05.000Z"

// timeText is the stored form of a moment. The zero time is stored as an
// empty text, which is how "never" is kept.
func timeText(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(timeLayout)
}

func parseTime(text string) (time.Time, error) {
	if text == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(timeLayout, text)
	if err != nil {
		return time.Time{}, fmt.Errorf("the database holds the time %q, which is not in its own format: %w", text, err)
	}
	return t, nil
}
