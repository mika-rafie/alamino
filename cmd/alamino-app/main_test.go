package main

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

// A problem of no one card, a read of GitHub or a sweep that failed as a
// whole, is not logged as a problem of a card.
func TestAProblemOfTheRunIsNotLoggedAsOneOfACard(t *testing.T) {
	var out bytes.Buffer
	problem := cardProblem(slog.New(slog.NewTextHandler(&out, nil)))
	problem(0, errors.New("the cards that ended could not be read"))
	problem(3, errors.New("the worktree cannot be made"))
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("logged %q", out.String())
	}
	if strings.Contains(lines[0], "a card could not go on") || strings.Contains(lines[0], "card=") || !strings.Contains(lines[0], "the run of the cards") {
		t.Errorf("a problem of the run is logged as %q", lines[0])
	}
	if !strings.Contains(lines[1], `msg="a card could not go on" card=3`) {
		t.Errorf("a problem of card 3 is logged as %q", lines[1])
	}
}
