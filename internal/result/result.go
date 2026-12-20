// Package result writes the title and the text of the pull request a fully
// run card opens, from what was recorded of the card and nothing else.
//
// The text has alamino's sections, in this order: Intent, What Changed,
// Risk Assessment, Testing and Pipeline. A fact that was not recorded is
// said to be missing, never guessed, and there is no agent signature and no
// co-author line.
//
// Text from outside (the task, the paths, the drafted summary, the names in
// the pack and the recipe) is shown as text: a line in a code span and a
// longer text in a fenced block, so it can neither break the structure of
// the body nor render as markup, a link, a mention or a reference.
//
// The package is pure. Its caller fills Facts from the records of the card,
// and nothing here reads a database, runs git or calls an agent.
package result

import (
	"errors"
	"time"

	"github.com/mika-rafie/alamino/internal/quality"
	"github.com/mika-rafie/alamino/internal/scm"
	"github.com/mika-rafie/alamino/internal/setup"
	"github.com/mika-rafie/alamino/internal/title"
)

// Facts are what was recorded of a fully run card.
type Facts struct {
	// Task is the task the card was started from.
	Task Task
	// Convention is the title convention of the project.
	Convention title.Convention
	// Pack is the pack the card went down, and why it was chosen.
	Pack Pack
	// Roles are what each role of the pack did for the card, in the order
	// of the pack.
	Roles []Role
	// Author is the role that writes the change the task asks for. A file
	// changed only by roles after it is named in the Risk Assessment, since
	// the quality work of a card covers the files the card changed. It is
	// empty when that role is not known.
	Author string
	// Updated says the card's branch was updated from the default branch
	// since the card started: its final diff and the measurement before are
	// then of the commit of the default branch it last merged, and not of
	// the one it started from, as GitHub shows its diff.
	Updated bool
	// Changes are the files the final diff changes, against the commit the
	// card started from, or the one it was last updated from.
	Changes []Change
	// WhatChanged is a summary of the final diff drafted for the card, or
	// empty, and the changed files are listed instead.
	WhatChanged string
	// Before is the measurement of the commit the card started from, or the
	// one it was last updated from, and
	// After that of the final commit, which holds the app's own test run.
	// Either is nil when that commit was not measured.
	Before *Measurement
	After  *Measurement
}

// Task is the task the card was started from.
type Task struct {
	// Title becomes the title of the pull request, in the convention of the
	// project.
	Title string
	// Text is the intent of the change, as the person wrote it.
	Text string
}

// Pack is the pack the card went down.
type Pack struct {
	Name string
	// Recommended is the pack recommended for the project, or empty when no
	// recommendation is recorded. A task may be given another pack.
	Recommended string
	// Reasons are the reasons recorded with the recommendation.
	Reasons string
	// FromSurvey is true when the recommendation was made from the
	// structure survey alone, because the agent call failed.
	FromSurvey bool
}

// Role is what one role of the pack did for the card, over all its runs.
type Role struct {
	Name string
	// Agent is the agent the role ran with, as resolved for the run.
	Agent string
	// Commits counts the commits of the role on the card's branch, and
	// Audits the audits its handoffs went through.
	Commits int
	Audits  int
	Tokens  Tokens
	// Wall is the time its runs took, and zero when it was not recorded.
	Wall time.Duration
}

// Tokens are the tokens the runs of a role spent.
type Tokens struct {
	Input  int64
	Output int64
	// Reported is false when a run of the role did not report its tokens,
	// and then the tokens are said to be not recorded.
	Reported bool
}

// Change is one file the final diff changes.
type Change struct {
	// Path is the file, from the top of the repository.
	Path string
	// Added and Deleted count its lines, and Binary is true when git counts
	// none because the file is not text.
	Added   int
	Deleted int
	Binary  bool
	// Roles are the roles whose commits changed the file, in any order.
	Roles []string
}

// Measurement is what the app measured of one commit.
type Measurement struct {
	Commit string
	// Tools is the digest of the tools that measured, and empty when they
	// did not run. Two measurements are compared only when they name the
	// same tools.
	Tools  string
	Scores quality.Scores
	// Survivors are the functions where a mutant lived.
	Survivors []quality.Form
	// Commands are the commands of the recipe the measurement ran, and Runs
	// the runs of the quality tools.
	Commands []setup.Command
	Runs     []ToolRun
}

// ToolRun is what came of one run of a quality tool.
type ToolRun struct {
	Tool    string
	Outcome setup.Outcome
	// Note says, in the words of the program that measured, why a tool
	// did not run, or is empty.
	Note string
}

// ToolsNotSetUp is the note of a tool that did not run because the
// quality tools are not set up, which the body writes as it is.
const ToolsNotSetUp = "the quality tools are not set up"

// PullRequest is the title and the text of a pull request.
type PullRequest struct {
	Title string
	Body  string
}

// Compose writes the pull request of a card from its facts. The body is at
// most scm.MaxPRBodyChars long, and is shortened by the order of its parts
// rather than cut in the middle of its structure.
func Compose(f Facts) (PullRequest, error) {
	return compose(f, scm.MaxPRBodyChars)
}

func compose(f Facts, limit int) (PullRequest, error) {
	t, err := composeTitle(f.Task.Title, f.Convention, f.Changes)
	if err != nil {
		return PullRequest{}, err
	}
	if limit <= 0 {
		return PullRequest{}, errors.New("a pull request needs room for its text")
	}
	return PullRequest{Title: t.text, Body: sections(f, t).fit(limit)}, nil
}
