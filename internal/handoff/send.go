package handoff

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/git"
	"github.com/mika-rafie/alamino/internal/pack"
	"github.com/mika-rafie/alamino/internal/paths"
)

// reserved are the headers the helper writes, which a draft may not.
var reserved = []string{
	"id", "from", "role", "recipient", "created_at", "enqueued_at", "dequeued_at", "completed_at",
	"task_base_commit", "non-forwarding", "task_id",
}

// allowedFor are the headers a draft of each type may hold. A git_handoff
// may name a commit, which the helper replaces with the worktree's HEAD, and
// a task, which it replaces with the card's.
var allowedFor = map[string][]string{
	db.HandoffGit:  {"type", "to", "priority", "task", "commit"},
	db.HandoffNote: {"type", "to", "priority", "message"},
}

// known are the headers a draft may hold at all.
var known = []string{"type", "to", "priority", "task", "commit", "message"}

// maxMessage bounds the message of a note, in characters.
const maxMessage = 80

var twoDigits = regexp.MustCompile(`^[0-9][0-9]$`)

// draft is a draft handoff as read.
type draft struct {
	headers map[string]string
	ordered []string
	errors  []string
}

// parseDraft reads the headers of a draft. They end at the first line that
// is blank or holds no ": ", and what follows is not read.
func parseDraft(text string) draft {
	d := draft{headers: map[string]string{}}
	for n, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		field, value, ok := strings.Cut(line, ": ")
		if strings.TrimSpace(line) == "" || !ok {
			break
		}
		at := n + 1
		switch {
		case strings.TrimSpace(field) == "" || strings.TrimSpace(value) == "":
			d.errors = append(d.errors, fmt.Sprintf("Line %d: field and value must both be non-empty.", at))
		case slices.Contains(reserved, field):
			d.errors = append(d.errors, fmt.Sprintf("Line %d: header '%s' is reserved and must not be written by agents.", at, field))
		case !slices.Contains(known, field):
			d.errors = append(d.errors, fmt.Sprintf("Line %d: unknown header '%s'.", at, field))
		case d.has(field):
			d.errors = append(d.errors, fmt.Sprintf("Line %d: duplicate header '%s'.", at, field))
		default:
			d.headers[field] = value
			d.ordered = append(d.ordered, field)
		}
	}
	return d
}

func (d draft) has(field string) bool {
	_, ok := d.headers[field]
	return ok
}

// Invalid is a draft swarm_handoff.sh refused, with every error found in it.
// The helper ends with exit code 2.
type Invalid struct {
	Draft  string
	Errors []string
}

func (i *Invalid) Error() string {
	return "HANDOFF INVALID: " + i.Draft + "\n" + strings.Join(i.Errors, "\n")
}

// Challenge is the audit gate's answer to a candidate it has not seen: the
// handoff is not queued, and the role is to audit its work and hand off
// again.
type Challenge struct {
	TaskName string
	Commit   string
}

// Sent is what swarm_handoff.sh tells a role.
type Sent struct {
	// Challenge is set when the audit gate challenged the handoff, and
	// nothing was queued.
	Challenge *Challenge
	// Handoff is the number of the handoff queued, and 0 when none was.
	Handoff int64
	// Completed is the role's work the git_handoff completed, and nil when it
	// completed none.
	Completed *Completed
}

// candidate is everything a handoff is made of when the role asks for it.
// The audit gate compares candidates by their digest, so a handoff passes
// only when it is the one that was challenged.
type candidate struct {
	Type       string   `json:"type"`
	Recipients []string `json:"recipients"`
	Priority   string   `json:"priority"`
	Commit     string   `json:"commit"`
	Base       string   `json:"base"`
	Path       string   `json:"path"`
	Draft      string   `json:"draft"`
}

func (c candidate) digest() string {
	data, _ := json.Marshal(c)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Send hands a role's draft on, as swarm_handoff.sh: it validates the draft,
// passes a git_handoff through the audit gate, and queues it, with a
// merge-only copy to each earlier role the propagation of the sender names.
//
// The audit gate challenges the first call with a candidate: nothing is
// queued and the role's audit count rises. Calling again with the same
// candidate queues it and completes the work the role has in process. A
// changed candidate, or a draft of another handoff, drops the challenge
// before anything else is checked, so it is challenged again.
//
// A note is queued at once and completes nothing. The draft is removed once
// its handoff is queued.
func (e *Engine) Send(ctx context.Context, s Seat, draftPath string) (Sent, error) {
	if err := checkDraftPlace(s.Dir, draftPath); err != nil {
		return Sent{}, err
	}
	data, err := readSmall(draftPath, "Draft file")
	if err != nil {
		return Sent{}, err
	}
	d := parseDraft(string(data))
	if !utf8.Valid(data) {
		d.errors = append(d.errors, "The draft is not UTF-8 text.")
	}
	kind := d.headers["type"]
	priority := d.headers["priority"]
	if !twoDigits.MatchString(priority) {
		priority = "50"
	}
	var recipients []string
	if to, ok := d.headers["to"]; ok {
		recipients = strings.Split(to, ",")
	}
	commit, err := head(ctx, s.Dir)
	if err != nil {
		return Sent{}, err
	}
	if kind != db.HandoffGit {
		commit = ""
	}
	sum := sha256.Sum256(data)

	var out Sent
	var refusal error
	err = e.db.ChangeCard(ctx, s.Card.ID, func(r db.CardRecords, c *db.CardChange) error {
		mine := inProcess(r, s.Role.Name)
		var base string
		if len(mine) > 0 {
			base = mine[0].BaseCommit
		}
		asked := candidate{
			Type: kind, Recipients: recipients, Priority: priority,
			Commit: commit, Base: base, Path: filepath.Clean(draftPath), Draft: hex.EncodeToString(sum[:]),
		}.digest()
		// Any other invocation drops the role's challenge, even one that is
		// refused below.
		if pending, ok := pendingAudit(r, s.Role.Name); ok && pending.Candidate != asked {
			if err := c.Settle(s.Role.Name, e.now()); err != nil {
				return err
			}
		}
		if kind == db.HandoffGit {
			if err := onCardBranch(ctx, s); err != nil {
				refusal = err
				return nil
			}
		}
		if errs := e.validate(ctx, s, r, d, recipients, commit, mine); len(errs) > 0 {
			refusal = &Invalid{Draft: draftPath, Errors: errs}
			return nil
		}
		if kind == db.HandoffGit {
			if merge := unmerged(ctx, s.Dir, r, mine); merge != "" {
				refusal = refuse(1, "Result commit %s does not hold commit %s of the default branch, which the update from base merged into the card: run git merge %s, resolve the conflict, commit the merge, and hand the card on.", shortCommit(commit), shortCommit(merge), merge)
				return nil
			}
			changed, err := git.Run(ctx, s.Dir, "diff", "--name-only", s.Card.BaseCommit, commit)
			if err != nil {
				return fmt.Errorf("compare the card with where it started: %w", err)
			}
			if changed == "" {
				refusal = refuse(1, "Result commit %s has no changed files: it is where the card started.", shortCommit(commit))
				return nil
			}
			if pending, ok := pendingAudit(r, s.Role.Name); !ok || pending.Candidate != asked {
				out.Challenge = &Challenge{TaskName: r.Task.Title, Commit: shortCommit(commit)}
				return c.Challenge(s.Role.Name, asked, commit, e.now())
			}
		}
		n, _ := strconv.Atoi(priority)
		id, err := c.Send(db.NewHandoff{
			Sender: s.Role.Name, Type: kind, Recipients: recipients, Priority: n,
			Commit: commit, Message: d.headers["message"], Items: deliveries(s.Pack, s.Role.Name, kind, recipients),
		}, e.now())
		if err != nil {
			return err
		}
		out.Handoff = id
		if kind != db.HandoffGit {
			return nil
		}
		if err := c.Settle(s.Role.Name, e.now()); err != nil {
			return err
		}
		done, err := e.complete(r, c, s.Role)
		if err != nil {
			return err
		}
		out.Completed = &done
		return nil
	})
	if err != nil {
		return Sent{}, err
	}
	if refusal != nil {
		return Sent{}, refusal
	}
	if out.Handoff != 0 {
		if err := os.Remove(draftPath); err != nil {
			return out, fmt.Errorf("the handoff was queued, and its draft could not be removed: %w", err)
		}
	}
	return out, nil
}

// checkDraftPlace refuses a draft that is not under tmp in the card's
// worktree, as the role files say it must be.
func checkDraftPlace(dir, draft string) error {
	scratch := filepath.Join(dir, "tmp")
	if !filepath.IsAbs(draft) || !paths.Contains(scratch, draft) || paths.Canonical(draft) == paths.Canonical(scratch) {
		return refuse(1, "Draft must live in ./tmp/ in the assigned worktree; got %s", draft)
	}
	return nil
}

// onCardBranch refuses a git_handoff from a worktree that is not on the
// card's branch, since its commit would not be the card's.
func onCardBranch(ctx context.Context, s Seat) error {
	ref, err := git.Run(ctx, s.Dir, "symbolic-ref", "--quiet", "HEAD")
	if err != nil || ref != "refs/heads/"+s.Card.Branch {
		return refuse(1, "The worktree is not on the card's branch %s: check it out again before handing off.", s.Card.Branch)
	}
	return nil
}

func pendingAudit(r db.CardRecords, role string) (db.Audit, bool) {
	for _, a := range r.Audits {
		if a.Role == role && a.SettledAt.IsZero() {
			return a, true
		}
	}
	return db.Audit{}, false
}

// validate returns every error of a draft and of the state it is sent in.
func (e *Engine) validate(ctx context.Context, s Seat, r db.CardRecords, d draft, recipients []string, commit string, mine []db.InboxItem) []string {
	errs := slices.Clone(d.errors)
	kind := d.headers["type"]
	switch {
	case kind == "":
		errs = append(errs, "Missing required header 'type'.")
	case allowedFor[kind] == nil:
		errs = append(errs, fmt.Sprintf("Header 'type' must be one of git_handoff or note; got '%s'.", kind))
	}
	if !d.has("to") {
		errs = append(errs, "Missing required header 'to'.")
	}
	seen := map[string]bool{}
	for _, to := range recipients {
		switch {
		case to == "":
			errs = append(errs, "Header 'to' contains an empty recipient.")
		case seen[to]:
			errs = append(errs, fmt.Sprintf("Duplicate recipient '%s'.", to))
		case to == s.Role.Name:
			errs = append(errs, fmt.Sprintf("Recipient '%s' is the sender: a role does not hand off to itself.", to))
		default:
			if _, ok := s.Pack.Role(to); !ok {
				errs = append(errs, fmt.Sprintf("Unknown recipient role '%s'.", to))
			}
		}
		seen[to] = true
	}
	if allowed := allowedFor[kind]; allowed != nil {
		for _, field := range d.ordered {
			if !slices.Contains(allowed, field) {
				errs = append(errs, fmt.Sprintf("Header '%s' is not allowed for type '%s'.", field, kind))
			}
		}
	}
	if kind == db.HandoffNote {
		message := d.headers["message"]
		switch n := utf8.RuneCountInString(message); {
		case message == "":
			errs = append(errs, "Missing required header 'message' for note.")
		case n > maxMessage:
			errs = append(errs, fmt.Sprintf("Header 'message' must be no longer than %d characters; got %d.", maxMessage, n))
		}
	}
	if len(mine) == 0 {
		errs = append(errs, fmt.Sprintf("Nothing is in process for %s on this card: a role hands off while it works on an item. Run ready_for_next.sh.", s.Role.Name))
	}
	if kind != db.HandoffGit {
		return errs
	}
	if len(mine) > 0 && mine[0].BaseCommit != "" && !holdsFrom(ctx, s.Dir, mine[0].BaseCommit, commit) {
		errs = append(errs, fmt.Sprintf("Result commit %s is not a descendant of task base %s.", shortCommit(commit), shortCommit(mine[0].BaseCommit)))
	}
	if dup, ok := activeDuplicate(r, s.Role.Name, recipients, commit); ok {
		errs = append(errs, fmt.Sprintf("Duplicate active handoff for the same recipients and commit: handoff %d.", dup))
	}
	return errs
}

// holdsFrom says the history of commit holds base.
func holdsFrom(ctx context.Context, dir, base, commit string) bool {
	_, err := git.Run(ctx, dir, "merge-base", "--is-ancestor", base, commit)
	return err == nil
}

// activeDuplicate finds a git_handoff of the same role, commit and
// recipients that a recipient has not completed yet.
func activeDuplicate(r db.CardRecords, sender string, recipients []string, commit string) (int64, bool) {
	want := slices.Sorted(slices.Values(recipients))
	for _, h := range r.Handoffs {
		if h.Type != db.HandoffGit || h.Sender != sender || h.Commit != commit ||
			!slices.Equal(slices.Sorted(slices.Values(h.Recipients)), want) {
			continue
		}
		for _, item := range r.Items {
			if item.HandoffID == h.ID && item.CompletedAt.IsZero() {
				return h.ID, true
			}
		}
	}
	return 0, false
}

// deliveries are the inbox items a handoff makes. Every recipient gets one.
// A git_handoff of the last role is the terminal broadcast, and each of its
// items is merge-only. Any other git_handoff also gives a merge-only copy to
// each earlier role the propagation of the sender names, unless that role
// is a recipient.
func deliveries(p *pack.Pack, sender, kind string, recipients []string) []db.NewItem {
	terminal := kind == db.HandoffGit && sender == p.Last().Name
	items := make([]db.NewItem, 0, len(recipients))
	for _, to := range recipients {
		items = append(items, db.NewItem{Role: to, MergeOnly: terminal})
	}
	if kind != db.HandoffGit {
		return items
	}
	for _, back := range p.CopiesBack(sender) {
		if !slices.Contains(recipients, back.Name) {
			items = append(items, db.NewItem{Role: back.Name, MergeOnly: true})
		}
	}
	return items
}

// unmerged returns the commit of the default branch that a conflicting
// update from base gave the role with one of the items in process, and that
// the worktree's HEAD does not hold, or empty. A role given a conflict hands
// the card on with the merge in its commit: one it aborted would send the
// card down its pack as if it were updated.
func unmerged(ctx context.Context, dir string, r db.CardRecords, mine []db.InboxItem) string {
	for _, item := range mine {
		if ret, ok := r.ReturnOf(item.HandoffID); ok && ret.Kind == db.ReturnUpdate && ret.Made == "" && !holds(ctx, dir, ret.Merged) {
			return ret.Merged
		}
	}
	return ""
}
