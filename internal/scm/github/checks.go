package github

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/mika-rafie/alamino/internal/scm"
)

// checksQuery reads the checks GitHub reports on a commit. A check run
// carries the slug of the app that reported it, which tells a check of
// GitHub Actions from another app's without matching names. The fake gh of
// internal/fakegh answers it, so a change here changes it too.
const checksQuery = `query($owner:String!,$name:String!,$oid:GitObjectID!,$cursor:String){repository(owner:$owner,name:$name){object(oid:$oid){... on Commit{statusCheckRollup{contexts(first:100,after:$cursor){nodes{__typename ... on CheckRun{databaseId name status conclusion startedAt completedAt detailsUrl checkSuite{app{slug databaseId}}} ... on StatusContext{id context state targetUrl}} pageInfo{hasNextPage endCursor}}}}}}}`

type checksPage struct {
	Data struct {
		Repository *struct {
			Object *struct {
				Rollup *struct {
					Contexts struct {
						Nodes []struct {
							Type        string `json:"__typename"`
							DatabaseID  int64  `json:"databaseId"`
							Name        string `json:"name"`
							Status      string `json:"status"`
							Conclusion  string `json:"conclusion"`
							StartedAt   string `json:"startedAt"`
							CompletedAt string `json:"completedAt"`
							DetailsURL  string `json:"detailsUrl"`
							CheckSuite  *struct {
								App *struct {
									Slug       string `json:"slug"`
									DatabaseID int64  `json:"databaseId"`
								} `json:"app"`
							} `json:"checkSuite"`
							ID        string `json:"id"`
							Context   string `json:"context"`
							State     string `json:"state"`
							TargetURL string `json:"targetUrl"`
						} `json:"nodes"`
						PageInfo struct {
							HasNextPage bool    `json:"hasNextPage"`
							EndCursor   *string `json:"endCursor"`
						} `json:"pageInfo"`
					} `json:"contexts"`
				} `json:"statusCheckRollup"`
			} `json:"object"`
		} `json:"repository"`
	} `json:"data"`
}

// Checks reads the checks GitHub reports on a commit: its check runs and
// commit statuses, and the workflow runs started for it that made no check,
// such as a workflow GitHub could not start. A check that ran again on the
// same commit is given once, at its latest run.
//
// The checks are those of the commit and not of a pull request, so a caller
// that shows them next to a pull request's head reads them for that head and
// can never pair the head of one moment with the checks of another.
func (h *Host) Checks(ctx context.Context, commit string) ([]scm.Check, error) {
	if err := checkCommit(commit); err != nil {
		return nil, err
	}
	checks, err := h.rollup(ctx, commit)
	if err != nil {
		return nil, err
	}
	runs, err := h.WorkflowRuns(ctx, commit)
	if err != nil {
		return nil, err
	}
	checks = h.withRunsWithoutChecks(checks, runs)
	return h.latestByName(checks), nil
}

func (h *Host) rollup(ctx context.Context, commit string) ([]scm.Check, error) {
	checks := []scm.Check{}
	cursor := ""
	for {
		args := []string{"api", "--hostname=" + h.host, "graphql",
			"-f", "query=" + checksQuery,
			"-f", "owner=" + h.owner, "-f", "name=" + h.name, "-f", "oid=" + commit}
		if cursor != "" {
			args = append(args, "-f", "cursor="+cursor)
		}
		out, err := h.run(ctx, "api graphql checks", nil, args...)
		if err != nil {
			return nil, err
		}
		var page checksPage
		if err := decode(out, &page); err != nil {
			return nil, fmt.Errorf("gh api graphql printed what is not the checks of a commit: %w", err)
		}
		if page.Data.Repository == nil || page.Data.Repository.Object == nil {
			return nil, fmt.Errorf("GitHub has no commit %s in %s", commit, h.Repo())
		}
		rollup := page.Data.Repository.Object.Rollup
		if rollup == nil {
			return checks, nil
		}
		for _, node := range rollup.Contexts.Nodes {
			check := scm.Check{}
			switch node.Type {
			case "CheckRun":
				check.Kind = scm.CheckKindRun
				check.Name = strings.TrimSpace(node.Name)
				check.State = strings.ToUpper(node.Conclusion)
				check.Bucket = bucket(node.Conclusion)
				if check.State == "" {
					check.State = strings.ToUpper(node.Status)
					check.Bucket = bucket(node.Status)
				}
				check.Link = node.DetailsURL
				if node.CheckSuite != nil && node.CheckSuite.App != nil {
					check.App = node.CheckSuite.App.Slug
				}
				check.StartedAt = timestamp(node.StartedAt)
				check.CompletedAt = timestamp(node.CompletedAt)
			case "StatusContext":
				check.Kind = scm.CheckKindStatus
				check.Name = strings.TrimSpace(node.Context)
				check.State = strings.ToUpper(node.State)
				check.Bucket = bucket(node.State)
				check.Link = node.TargetURL
			default:
				return nil, fmt.Errorf("GitHub reported a check of the kind %q", node.Type)
			}
			if check.Name == "" || check.Bucket == "" {
				return nil, fmt.Errorf("GitHub reported a check with no name or an outcome %q it does not give", check.State)
			}
			checks = append(checks, check)
		}
		info := rollup.Contexts.PageInfo
		if !info.HasNextPage {
			return checks, nil
		}
		if info.EndCursor == nil || *info.EndCursor == "" || *info.EndCursor == cursor {
			return nil, errors.New("gh api graphql gave a page of checks with no cursor to the next")
		}
		cursor = *info.EndCursor
	}
}

// runLimit is the most workflow runs read for one commit. A commit with more
// is refused rather than read in part.
const runLimit = 100

// WorkflowRuns lists the workflow runs GitHub Actions started for a commit,
// such as those a merge started on the base.
func (h *Host) WorkflowRuns(ctx context.Context, commit string) ([]scm.WorkflowRun, error) {
	if err := checkCommit(commit); err != nil {
		return nil, err
	}
	out, err := h.run(ctx, "run list", nil,
		"run", "list", h.repoFlag(), "--commit="+commit, "--limit="+strconv.Itoa(runLimit+1),
		"--json=databaseId,workflowDatabaseId,workflowName,displayTitle,event,status,conclusion,headSha,url,startedAt,createdAt")
	if err != nil {
		return nil, err
	}
	var listed []struct {
		DatabaseID         int64  `json:"databaseId"`
		WorkflowDatabaseID int64  `json:"workflowDatabaseId"`
		WorkflowName       string `json:"workflowName"`
		DisplayTitle       string `json:"displayTitle"`
		Event              string `json:"event"`
		Status             string `json:"status"`
		Conclusion         string `json:"conclusion"`
		HeadSha            string `json:"headSha"`
		URL                string `json:"url"`
		StartedAt          string `json:"startedAt"`
		CreatedAt          string `json:"createdAt"`
	}
	if err := decode(out, &listed); err != nil || listed == nil {
		return nil, fmt.Errorf("gh run list printed what is not a list of workflow runs: %v", err)
	}
	if len(listed) > runLimit {
		return nil, fmt.Errorf("GitHub started more than %d workflow runs for %s", runLimit, commit)
	}
	runs := make([]scm.WorkflowRun, 0, len(listed))
	for _, r := range listed {
		if r.DatabaseID < 1 || r.HeadSha != commit || r.URL != h.runURL(r.DatabaseID) || r.Status == "" {
			return nil, fmt.Errorf("gh run list printed a run %d that is not one of %s at %s", r.DatabaseID, h.Repo(), commit)
		}
		run := scm.WorkflowRun{
			ID:         r.DatabaseID,
			WorkflowID: r.WorkflowDatabaseID,
			Name:       r.WorkflowName,
			Title:      r.DisplayTitle,
			Event:      r.Event,
			Status:     r.Status,
			Conclusion: r.Conclusion,
			Bucket:     bucket(r.Conclusion),
			Commit:     commit,
			URL:        r.URL,
			StartedAt:  timestamp(r.StartedAt),
		}
		if run.Name == "" {
			// GitHub gives no workflow name for a run of a ruleset's workflow.
			run.Name = "GitHub Actions workflow"
		}
		if run.Bucket == "" {
			run.Bucket = bucket(r.Status)
		}
		if run.Bucket == "" {
			// A run in a state not known here is not taken for a pass.
			run.Bucket = scm.CheckBucketPending
		}
		if run.StartedAt.IsZero() {
			run.StartedAt = timestamp(r.CreatedAt)
		}
		runs = append(runs, run)
	}
	return runs, nil
}

func (h *Host) runURL(id int64) string {
	return fmt.Sprintf("https://%s/%s/actions/runs/%d", h.host, h.Repo(), id)
}

// runID returns the workflow run a link of a check points into, such as
// .../actions/runs/<run>/job/<job>, or "".
func (h *Host) runID(link string) string {
	prefix := fmt.Sprintf("https://%s/%s/actions/runs/", h.host, h.Repo())
	if len(link) <= len(prefix) || !strings.EqualFold(link[:len(prefix)], prefix) {
		return ""
	}
	id, _, _ := strings.Cut(link[len(prefix):], "/")
	if _, err := strconv.ParseUint(id, 10, 64); err != nil {
		return ""
	}
	return id
}

// withRunsWithoutChecks adds to the checks of a commit each workflow run
// that none of them points into. A workflow that GitHub could not start
// fails with no job, so it reports no check run, and without it a broken
// workflow would leave the commit looking green.
func (h *Host) withRunsWithoutChecks(checks []scm.Check, runs []scm.WorkflowRun) []scm.Check {
	represented := map[string][]int{}
	jobs := map[string]bool{}
	for i, check := range checks {
		if id := h.runID(check.Link); id != "" {
			represented[id] = append(represented[id], i)
			if check.Kind == scm.CheckKindRun {
				jobs[id] = true
			}
		}
	}
	for _, run := range runs {
		id := strconv.FormatInt(run.ID, 10)
		if indices := represented[id]; len(indices) > 0 {
			for _, i := range indices {
				if checks[i].StartedAt.IsZero() {
					checks[i].StartedAt = run.StartedAt
				}
				checks[i].WorkflowID = run.WorkflowID
			}
			continue
		}
		// A run cancelled before any job has no job name to be replaced by
		// in latestByName. It is left out only when a later run of the same
		// workflow, with jobs, replaced it.
		if run.Bucket == scm.CheckBucketCancel && run.WorkflowID != 0 && replaced(run, runs, jobs) {
			continue
		}
		state := strings.ToUpper(run.Conclusion)
		if state == "" {
			state = strings.ToUpper(run.Status)
		}
		checks = append(checks, scm.Check{
			Name: run.Name, Kind: scm.CheckKindRun, Bucket: run.Bucket, State: state,
			Link: run.URL, App: "github-actions", WorkflowID: run.WorkflowID, StartedAt: run.StartedAt,
		})
		represented[id] = []int{len(checks) - 1}
	}
	return checks
}

func replaced(run scm.WorkflowRun, runs []scm.WorkflowRun, jobs map[string]bool) bool {
	for _, later := range runs {
		if later.WorkflowID != run.WorkflowID || later.ID == run.ID || !jobs[strconv.FormatInt(later.ID, 10)] {
			continue
		}
		if !later.StartedAt.IsZero() && !run.StartedAt.IsZero() && !later.StartedAt.Equal(run.StartedAt) {
			if later.StartedAt.After(run.StartedAt) {
				return true
			}
			continue
		}
		if later.ID > run.ID {
			return true
		}
	}
	return false
}

// latestByName keeps, of the check runs of one workflow that share a name
// and come from different runs of it, only the one that started last. GitHub
// keeps every check run a commit ever had, so a workflow run again on the
// same commit keeps its old failure next to its new pass, and the commit
// could never read green without this. Checks of independent workflows,
// commit statuses and checks whose order cannot be told are all kept.
//
// It runs after withRunsWithoutChecks, which matches runs to checks by the
// run they point into: run before, it would drop the run of a replaced check
// from that match and bring the old failure back as a run of its own.
func (h *Host) latestByName(checks []scm.Check) []scm.Check {
	kept := make([]scm.Check, 0, len(checks))
	for _, check := range checks {
		keep := true
		for i := 0; i < len(kept); {
			other := kept[i]
			if !h.reruns(check, other) {
				i++
				continue
			}
			after, ordered := h.startedAfter(check, other)
			if !ordered {
				i++
				continue
			}
			if !after {
				keep = false
				break
			}
			kept = append(kept[:i], kept[i+1:]...)
		}
		if keep {
			kept = append(kept, check)
		}
	}
	return kept
}

// reruns reports whether two checks are the same check of the same known
// workflow in two of its runs.
func (h *Host) reruns(a, b scm.Check) bool {
	if a.Kind != scm.CheckKindRun || b.Kind != scm.CheckKindRun || a.Name != b.Name {
		return false
	}
	aRun, bRun := h.runID(a.Link), h.runID(b.Link)
	return a.WorkflowID != 0 && a.WorkflowID == b.WorkflowID && aRun != "" && bRun != "" && aRun != bRun
}

// startedAfter reports whether a started after b, and whether what GitHub
// gave tells their order at all.
func (h *Host) startedAfter(a, b scm.Check) (after, ordered bool) {
	if !a.StartedAt.IsZero() && !b.StartedAt.IsZero() && !a.StartedAt.Equal(b.StartedAt) {
		return a.StartedAt.After(b.StartedAt), true
	}
	if aID, err := strconv.ParseUint(h.runID(a.Link), 10, 64); err == nil {
		if bID, err := strconv.ParseUint(h.runID(b.Link), 10, 64); err == nil && aID != bID {
			return aID > bID, true
		}
	}
	if a.StartedAt.IsZero() != b.StartedAt.IsZero() {
		return false, false
	}
	if !a.CompletedAt.IsZero() && !b.CompletedAt.IsZero() && !a.CompletedAt.Equal(b.CompletedAt) {
		return a.CompletedAt.After(b.CompletedAt), true
	}
	return false, false
}

// bucket puts an outcome GitHub gives into a bucket, or "" for an outcome
// not known here.
func bucket(state string) scm.CheckBucket {
	switch strings.ToUpper(strings.TrimSpace(state)) {
	case "SUCCESS":
		return scm.CheckBucketPass
	case "FAILURE", "ERROR", "TIMED_OUT", "ACTION_REQUIRED", "STARTUP_FAILURE":
		return scm.CheckBucketFail
	case "PENDING", "QUEUED", "IN_PROGRESS", "WAITING", "REQUESTED", "EXPECTED":
		return scm.CheckBucketPending
	case "CANCELLED":
		return scm.CheckBucketCancel
	case "SKIPPED", "NEUTRAL", "STALE":
		return scm.CheckBucketSkip
	}
	return ""
}

func timestamp(text string) time.Time {
	t, err := time.Parse(time.RFC3339, text)
	if err != nil {
		return time.Time{}
	}
	return t
}
