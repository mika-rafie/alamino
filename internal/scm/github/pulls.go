package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/mika-rafie/alamino/internal/scm"
)

// PRURL is the address GitHub gives a pull request of the repository.
func (h *Host) PRURL(number int) string {
	return fmt.Sprintf("https://%s/%s/pull/%d", h.host, h.Repo(), number)
}

// prNumber reads the number of a pull request of the repository from its
// address, and refuses any other address.
func (h *Host) prNumber(address string) (int, error) {
	prefix := fmt.Sprintf("https://%s/%s/pull/", h.host, h.Repo())
	if len(address) <= len(prefix) || !strings.EqualFold(address[:len(prefix)], prefix) {
		return 0, fmt.Errorf("%q is not the address of a pull request of %s", address, h.Repo())
	}
	number, err := strconv.Atoi(address[len(prefix):])
	if err != nil || number < 1 || strconv.Itoa(number) != address[len(prefix):] {
		return 0, fmt.Errorf("%q is not the address of a pull request of %s", address, h.Repo())
	}
	return number, nil
}

// CreatePR opens a pull request from a branch of the repository into
// another, with a body cut to what GitHub takes, and returns its number.
func (h *Host) CreatePR(ctx context.Context, pr scm.NewPR) (int, error) {
	if err := checkLine("title", pr.Title); err != nil {
		return 0, err
	}
	if err := checkBranch(pr.Base); err != nil {
		return 0, err
	}
	if err := checkBranch(pr.Head); err != nil {
		return 0, err
	}
	if pr.Base == pr.Head {
		return 0, fmt.Errorf("a pull request merges one branch into another, and %s is both", pr.Head)
	}
	body := scm.ClampPRBody(pr.Body, scm.MaxPRBodyChars)
	out, err := h.run(ctx, "pr create", []byte(body),
		"pr", "create", h.repoFlag(), "--base="+pr.Base, "--head="+pr.Head,
		"--title="+pr.Title, "--body-file=-")
	if err != nil {
		return 0, err
	}
	number, err := h.prNumber(strings.TrimSpace(string(out)))
	if err != nil {
		return 0, fmt.Errorf("gh pr create: %w", err)
	}
	return number, nil
}

// EditPR writes the title and the text of a pull request again, with the
// same checks CreatePR makes: the title is one line, and the text is cut to
// what GitHub takes and reaches gh on its standard input.
func (h *Host) EditPR(ctx context.Context, number int, title, body string) error {
	if err := checkNumber(number); err != nil {
		return err
	}
	if err := checkLine("title", title); err != nil {
		return err
	}
	out, err := h.run(ctx, "pr edit", []byte(scm.ClampPRBody(body, scm.MaxPRBodyChars)),
		"pr", "edit", strconv.Itoa(number), h.repoFlag(), "--title="+title, "--body-file=-")
	if err != nil {
		return err
	}
	if address := strings.TrimSpace(string(out)); !strings.EqualFold(address, h.PRURL(number)) {
		return fmt.Errorf("gh pr edit printed %q, which is not the address of #%d", address, number)
	}
	return nil
}

// OpenPR returns the number of the open pull request from a branch of the
// repository, and false when there is none.
func (h *Host) OpenPR(ctx context.Context, head string) (int, bool, error) {
	if err := checkBranch(head); err != nil {
		return 0, false, err
	}
	out, err := h.run(ctx, "pr list", nil,
		"pr", "list", h.repoFlag(), "--head="+head, "--state=open",
		"--json=number,url,headRefName,isCrossRepository", "--limit=30")
	if err != nil {
		return 0, false, err
	}
	var listed []struct {
		Number            *int    `json:"number"`
		URL               *string `json:"url"`
		HeadRefName       *string `json:"headRefName"`
		IsCrossRepository *bool   `json:"isCrossRepository"`
	}
	if err := decode(out, &listed); err != nil || listed == nil {
		return 0, false, fmt.Errorf("gh pr list printed what is not a list of pull requests: %v", err)
	}
	found := 0
	for _, pr := range listed {
		if pr.Number == nil || pr.URL == nil || pr.HeadRefName == nil || pr.IsCrossRepository == nil {
			return 0, false, errors.New("gh pr list printed a pull request with a field missing")
		}
		if number, err := h.prNumber(*pr.URL); err != nil || number != *pr.Number {
			return 0, false, fmt.Errorf("gh pr list printed pull request %d with the address %q", *pr.Number, *pr.URL)
		}
		if *pr.HeadRefName != head || *pr.IsCrossRepository {
			continue
		}
		if found != 0 {
			return 0, false, fmt.Errorf("the branch %s has more than one open pull request: #%d and #%d", head, found, *pr.Number)
		}
		found = *pr.Number
	}
	return found, found != 0, nil
}

// pullRequestQuery reads a pull request with one page of its files. The
// fake gh of internal/fakegh answers it, so a change here changes it too.
const pullRequestQuery = `query($owner:String!,$name:String!,$number:Int!,$cursor:String){repository(owner:$owner,name:$name){pullRequest(number:$number){number url state isCrossRepository title body baseRefName headRefName headRefOid mergeable mergeStateStatus mergeCommit{oid} changedFiles files(first:100,after:$cursor){nodes{path} pageInfo{hasNextPage endCursor}}}}}`

type pullRequestPage struct {
	Data struct {
		Repository *struct {
			PullRequest *struct {
				Number            int     `json:"number"`
				URL               string  `json:"url"`
				State             string  `json:"state"`
				IsCrossRepository bool    `json:"isCrossRepository"`
				Title             *string `json:"title"`
				Body              *string `json:"body"`
				BaseRefName       string  `json:"baseRefName"`
				HeadRefName       string  `json:"headRefName"`
				HeadRefOid        string  `json:"headRefOid"`
				Mergeable         string  `json:"mergeable"`
				MergeStateStatus  string  `json:"mergeStateStatus"`
				MergeCommit       *struct {
					Oid string `json:"oid"`
				} `json:"mergeCommit"`
				ChangedFiles *int `json:"changedFiles"`
				Files        *struct {
					Nodes []struct {
						Path string `json:"path"`
					} `json:"nodes"`
					PageInfo struct {
						HasNextPage bool    `json:"hasNextPage"`
						EndCursor   *string `json:"endCursor"`
					} `json:"pageInfo"`
				} `json:"files"`
			} `json:"pullRequest"`
		} `json:"repository"`
	} `json:"data"`
}

// readAttempts is how many times PR starts a read again when the pull
// request changed between two pages of its files.
const readAttempts = 3

// PR reads a pull request of the repository: its state, title and body,
// branches and head, whether it can be merged, and the files it changes.
// The files come a page at a time, and every page carries the head again,
// so files of two different heads are never given as one list.
func (h *Host) PR(ctx context.Context, number int) (scm.PullRequest, error) {
	if err := checkNumber(number); err != nil {
		return scm.PullRequest{}, err
	}
	for attempt := 0; attempt < readAttempts; attempt++ {
		pr, moved, err := h.readPR(ctx, number)
		if err != nil || !moved {
			return pr, err
		}
	}
	return scm.PullRequest{}, fmt.Errorf("pull request #%d changed while it was read, %d times", number, readAttempts)
}

func (h *Host) readPR(ctx context.Context, number int) (scm.PullRequest, bool, error) {
	var pr scm.PullRequest
	cursor := ""
	for {
		args := []string{"api", "--hostname=" + h.host, "graphql",
			"-f", "query=" + pullRequestQuery,
			"-f", "owner=" + h.owner, "-f", "name=" + h.name,
			"-F", "number=" + strconv.Itoa(number)}
		if cursor != "" {
			args = append(args, "-f", "cursor="+cursor)
		}
		out, err := h.run(ctx, "api graphql pull request", nil, args...)
		if err != nil {
			return scm.PullRequest{}, false, err
		}
		page, err := h.pullRequestPage(out, number)
		if err != nil {
			return scm.PullRequest{}, false, fmt.Errorf("gh api graphql printed what is not pull request #%d: %w", number, err)
		}
		if cursor == "" {
			pr = page.PullRequest
		} else if page.HeadCommit != pr.HeadCommit || page.State != pr.State || page.ChangedFiles != pr.ChangedFiles {
			return scm.PullRequest{}, true, nil
		} else {
			pr.Files = append(pr.Files, page.Files...)
		}
		if page.next == "" {
			return pr, false, nil
		}
		if page.next == cursor {
			return scm.PullRequest{}, false, errors.New("gh api graphql gave the same page of files twice")
		}
		cursor = page.next
	}
}

type prPage struct {
	scm.PullRequest
	next string
}

func (h *Host) pullRequestPage(out []byte, number int) (prPage, error) {
	var page pullRequestPage
	if err := decode(out, &page); err != nil {
		return prPage{}, err
	}
	if page.Data.Repository == nil || page.Data.Repository.PullRequest == nil {
		return prPage{}, errors.New("no pull request")
	}
	p := page.Data.Repository.PullRequest
	if p.Number != number {
		return prPage{}, fmt.Errorf("the number is %d", p.Number)
	}
	if n, err := h.prNumber(p.URL); err != nil || n != number {
		return prPage{}, fmt.Errorf("the address is %q", p.URL)
	}
	if p.IsCrossRepository {
		return prPage{}, errors.New("its head is in another repository")
	}
	if p.Title == nil || p.Body == nil || p.ChangedFiles == nil || p.Files == nil {
		return prPage{}, errors.New("a field is missing")
	}
	if checkBranch(p.BaseRefName) != nil || checkBranch(p.HeadRefName) != nil {
		return prPage{}, fmt.Errorf("the branches %q and %q are not both names of branches", p.BaseRefName, p.HeadRefName)
	}
	if !isCommit(p.HeadRefOid) {
		return prPage{}, fmt.Errorf("the head %q is not a commit", p.HeadRefOid)
	}
	pr := scm.PullRequest{
		Number:       number,
		URL:          p.URL,
		Title:        *p.Title,
		Body:         *p.Body,
		Base:         p.BaseRefName,
		Head:         p.HeadRefName,
		HeadCommit:   p.HeadRefOid,
		ChangedFiles: *p.ChangedFiles,
		Files:        []string{},
	}
	switch p.State {
	case "OPEN":
		pr.State = scm.PRStateOpen
	case "CLOSED":
		pr.State = scm.PRStateClosed
	case "MERGED":
		pr.State = scm.PRStateMerged
		if p.MergeCommit == nil || !isCommit(p.MergeCommit.Oid) {
			return prPage{}, errors.New("it is merged with no merge commit")
		}
		pr.MergeCommit = p.MergeCommit.Oid
	default:
		return prPage{}, fmt.Errorf("the state %q is not one GitHub gives", p.State)
	}
	switch p.Mergeable {
	case "MERGEABLE":
		pr.Mergeable = scm.MergeableOK
		// GitHub says BEHIND only when the base requires branches to be up
		// to date, and CLEAN for a branch that is behind otherwise.
		if p.MergeStateStatus == "BEHIND" {
			pr.Mergeable = scm.MergeableBehind
		}
	case "CONFLICTING":
		pr.Mergeable = scm.MergeableConflict
	case "UNKNOWN":
		pr.Mergeable = scm.MergeablePending
	default:
		return prPage{}, fmt.Errorf("the mergeable state %q is not one GitHub gives", p.Mergeable)
	}
	for _, file := range p.Files.Nodes {
		if file.Path == "" {
			return prPage{}, errors.New("a changed file has no path")
		}
		pr.Files = append(pr.Files, file.Path)
	}
	next := ""
	if p.Files.PageInfo.HasNextPage {
		if p.Files.PageInfo.EndCursor == nil || *p.Files.PageInfo.EndCursor == "" {
			return prPage{}, errors.New("a page of files says there is another with no cursor to it")
		}
		next = *p.Files.PageInfo.EndCursor
	}
	return prPage{PullRequest: pr, next: next}, nil
}

// Comment comments on a pull request of the repository, with a body cut to
// what GitHub takes.
func (h *Host) Comment(ctx context.Context, number int, body string) error {
	if err := checkNumber(number); err != nil {
		return err
	}
	if strings.TrimSpace(body) == "" {
		return errors.New("the comment is empty")
	}
	out, err := h.run(ctx, "pr comment", []byte(scm.ClampPRBody(body, scm.MaxPRBodyChars)),
		"pr", "comment", strconv.Itoa(number), h.repoFlag(), "--body-file=-")
	if err != nil {
		return err
	}
	if address := strings.TrimSpace(string(out)); !strings.HasPrefix(strings.ToLower(address), strings.ToLower(h.PRURL(number))+"#issuecomment-") {
		return fmt.Errorf("gh pr comment printed %q, which is not the address of a comment on #%d", address, number)
	}
	return nil
}

// Comments returns the text of each comment on a pull request that the
// person gh is signed in as wrote, oldest first.
func (h *Host) Comments(ctx context.Context, number int) ([]string, error) {
	if err := checkNumber(number); err != nil {
		return nil, err
	}
	out, err := h.run(ctx, "pr view", nil, "pr", "view", strconv.Itoa(number), h.repoFlag(), "--json=comments")
	if err != nil {
		return nil, err
	}
	var read struct {
		Comments *[]struct {
			Body            *string `json:"body"`
			ViewerDidAuthor *bool   `json:"viewerDidAuthor"`
		} `json:"comments"`
	}
	// gh gives every field of a comment, whichever are asked for, and adds
	// more in time: the two read here are looked for and the others left.
	if err := json.Unmarshal(out, &read); err != nil || read.Comments == nil {
		return nil, fmt.Errorf("gh pr view printed what is not the comments of #%d: %v", number, err)
	}
	bodies := []string{}
	for _, comment := range *read.Comments {
		if comment.Body == nil || comment.ViewerDidAuthor == nil {
			return nil, fmt.Errorf("gh pr view printed a comment of #%d with no text or no author", number)
		}
		if *comment.ViewerDidAuthor {
			bodies = append(bodies, *comment.Body)
		}
	}
	return bodies, nil
}

// Merge squashes a pull request into its base and deletes its branch, only
// at the head and into the base that were approved, and returns the commit
// the merge made on the base.
//
// GitHub itself refuses the merge when the head has moved
// (--match-head-commit). The base is compared by a read just before, since
// gh has no such guard for it. A subject that was approved becomes the
// subject of the squash commit (--subject).
func (h *Host) Merge(ctx context.Context, approved scm.Approved) (string, error) {
	if err := checkNumber(approved.Number); err != nil {
		return "", err
	}
	if err := checkCommit(approved.Head); err != nil {
		return "", err
	}
	if err := checkBranch(approved.Base); err != nil {
		return "", err
	}
	args := []string{"pr", "merge", strconv.Itoa(approved.Number), h.repoFlag(),
		"--squash", "--delete-branch", "--match-head-commit=" + approved.Head}
	if approved.Subject != "" {
		if err := checkLine("subject of the merge", approved.Subject); err != nil {
			return "", err
		}
		args = append(args, "--subject="+approved.Subject)
	}
	before, err := h.PR(ctx, approved.Number)
	if err != nil {
		return "", err
	}
	if err := refusal(before, approved); err != nil {
		return "", err
	}
	_, mergeErr := h.run(ctx, "pr merge", nil, args...)
	after, err := h.PR(ctx, approved.Number)
	if err != nil {
		if mergeErr != nil {
			return "", mergeErr
		}
		return "", fmt.Errorf("pull request #%d was merged, and reading it back failed: %w", approved.Number, err)
	}
	if after.State == scm.PRStateMerged && after.HeadCommit == approved.Head {
		// gh can fail after GitHub merged, when the branch could not be
		// deleted: the merge is what was approved, and it is done.
		return after.MergeCommit, nil
	}
	if mergeErr != nil {
		if err := refusal(after, approved); err != nil {
			return "", errors.Join(err, mergeErr)
		}
		return "", mergeErr
	}
	return "", fmt.Errorf("%w: pull request #%d is %s", scm.ErrNotMerged, approved.Number, strings.ToLower(string(after.State)))
}

// refusal says why a pull request cannot be merged as approved, or nil.
func refusal(pr scm.PullRequest, approved scm.Approved) error {
	switch {
	case pr.State != scm.PRStateOpen:
		return fmt.Errorf("%w: pull request #%d is %s", scm.ErrNotOpen, pr.Number, strings.ToLower(string(pr.State)))
	case pr.Base != approved.Base:
		return fmt.Errorf("%w: pull request #%d merges into %s, and %s was approved", scm.ErrBaseChanged, pr.Number, pr.Base, approved.Base)
	case pr.HeadCommit != approved.Head:
		return fmt.Errorf("%w: pull request #%d is at %s, and %s was approved", scm.ErrHeadChanged, pr.Number, pr.HeadCommit, approved.Head)
	case pr.Mergeable.Conflict():
		return fmt.Errorf("%w: pull request #%d", scm.ErrConflict, pr.Number)
	}
	return nil
}
