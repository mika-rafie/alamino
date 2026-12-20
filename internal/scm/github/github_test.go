package github

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mika-rafie/alamino/internal/fakegh"
	"github.com/mika-rafie/alamino/internal/scm"
)

func TestMain(m *testing.M) {
	fakegh.Main(m)
}

const repo = "octo/widgets"

var (
	mainCommit    = fakegh.Commit("main")
	featureCommit = fakegh.Commit("feature 1")
)

// newHost gives a test the repository octo/widgets on a fake GitHub, with a
// branch main and a branch feature pushed to it.
func newHost(t *testing.T) (*Host, *fakegh.Fake) {
	t.Helper()
	fake := fakegh.Install(t, "github.com", repo)
	fake.Change(func(f *fakegh.Forge) {
		f.Push("main", mainCommit)
		f.Push("feature", featureCommit)
	})
	h, err := New("github.com", repo, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return h, fake
}

// openPR opens a pull request from feature into main through the host.
func openPR(t *testing.T, h *Host) int {
	t.Helper()
	number, err := h.CreatePR(context.Background(), scm.NewPR{Title: "feat: add widgets", Body: "Intent", Base: "main", Head: "feature"})
	if err != nil {
		t.Fatal(err)
	}
	return number
}

// outside is text from outside with markup and shell in it. A shell that
// ran it would create the file it names.
func outside(t *testing.T) (text, witness string) {
	witness = filepath.Join(t.TempDir(), "ran")
	text = "<script>alert(1)</script> <b>bold</b> & \"quotes\" 'single'\n" +
		"$(touch " + witness + ") `touch " + witness + "` ; touch " + witness + " | cat && echo $HOME > " + witness + "\n" +
		"--body-file=/etc/passwd -R other/repo %s %d \\n {{.}}\n"
	return text, witness
}

func noFile(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("%s exists: something ran the text: %v", path, err)
	}
}

func TestAPullRequestIsCreatedWithItsBody(t *testing.T) {
	h, fake := newHost(t)
	body, witness := outside(t)
	title := `feat: <img src=x onerror=alert(1)> $(rm -rf ~) "a" & b`

	number, err := h.CreatePR(context.Background(), scm.NewPR{Title: title, Body: body, Base: "main", Head: "feature"})
	if err != nil {
		t.Fatal(err)
	}
	if number != 1 {
		t.Fatalf("number = %d, want 1", number)
	}
	pr := fake.Forge().PR(1)
	if pr.Title != title || pr.Body != body || pr.Base != "main" || pr.Head != "feature" || pr.HeadCommit != featureCommit {
		t.Fatalf("the forge holds %+v", pr)
	}
	call, _ := fake.Last("pr", "create")
	want := []string{"pr", "create", "--repo=octo/widgets", "--base=main", "--head=feature", "--title=" + title, "--body-file=-"}
	if !reflect.DeepEqual(call.Args, want) || call.Stdin != body {
		t.Fatalf("gh got %q with %q on its input, want %q", call.Args, call.Stdin, want)
	}
	noFile(t, witness)

	read, err := h.PR(context.Background(), number)
	if err != nil {
		t.Fatal(err)
	}
	if read.Title != title || read.Body != body {
		t.Fatalf("read back %q and %q", read.Title, read.Body)
	}
	noFile(t, witness)
}

func TestABodyLongerThanGitHubTakesIsCut(t *testing.T) {
	h, fake := newHost(t)
	body := strings.Repeat("a", scm.MaxPRBodyChars+100)
	if _, err := h.CreatePR(context.Background(), scm.NewPR{Title: "t", Body: body, Base: "main", Head: "feature"}); err != nil {
		t.Fatal(err)
	}
	sent := fake.Forge().PR(1).Body
	if scm.PRBodyLen(sent) > scm.MaxPRBodyChars || !strings.HasSuffix(sent, "(description truncated)") {
		t.Fatalf("sent a body of %d units ending %q", scm.PRBodyLen(sent), sent[len(sent)-30:])
	}
}

func TestCreatingRefusesWhatIsNotABranchOrATitle(t *testing.T) {
	h, fake := newHost(t)
	for _, pr := range []scm.NewPR{
		{Title: "t", Base: "main", Head: "other-owner:feature"},
		{Title: "t", Base: "main", Head: "--force"},
		{Title: "t", Base: "-R", Head: "feature"},
		{Title: "t", Base: "main", Head: "a b"},
		{Title: "t", Base: "main", Head: "a..b"},
		{Title: "t", Base: "main", Head: "main"},
		{Title: "", Base: "main", Head: "feature"},
		{Title: "two\nlines", Base: "main", Head: "feature"},
	} {
		if _, err := h.CreatePR(context.Background(), pr); err == nil {
			t.Errorf("CreatePR(%+v) was not refused", pr)
		}
	}
	if calls := fake.Calls(); len(calls) != 0 {
		t.Fatalf("gh was run: %q", calls)
	}
}

func TestAPullRequestIsWrittenAgainWithItsBodyOnStandardInput(t *testing.T) {
	h, fake := newHost(t)
	number := openPR(t, h)
	body, witness := outside(t)
	title := `feat: <img src=x onerror=alert(1)> $(rm -rf ~) "a" & b`
	if err := h.EditPR(context.Background(), number, title, body); err != nil {
		t.Fatal(err)
	}
	pr := fake.Forge().PR(number)
	if pr.Title != title || pr.Body != body {
		t.Fatalf("the forge holds %q and %q", pr.Title, pr.Body)
	}
	call, _ := fake.Last("pr", "edit")
	want := []string{"pr", "edit", "1", "--repo=octo/widgets", "--title=" + title, "--body-file=-"}
	if !reflect.DeepEqual(call.Args, want) || call.Stdin != body {
		t.Fatalf("gh got %q with %q on its input, want %q", call.Args, call.Stdin, want)
	}
	noFile(t, witness)

	long := strings.Repeat("a", scm.MaxPRBodyChars+100)
	if err := h.EditPR(context.Background(), number, title, long); err != nil {
		t.Fatal(err)
	}
	if sent := fake.Forge().PR(number).Body; scm.PRBodyLen(sent) > scm.MaxPRBodyChars || !strings.HasSuffix(sent, "(description truncated)") {
		t.Fatalf("sent a body of %d units", scm.PRBodyLen(sent))
	}

	calls := len(fake.Calls())
	for _, bad := range []struct {
		number int
		title  string
	}{{0, "t"}, {-1, "t"}, {number, ""}, {number, "two\nlines"}, {number, "a\x1b[31m"}} {
		if err := h.EditPR(context.Background(), bad.number, bad.title, "body"); err == nil {
			t.Errorf("EditPR(%d, %q) was not refused", bad.number, bad.title)
		}
	}
	if len(fake.Calls()) != calls {
		t.Fatalf("a refused edit ran gh: %q", fake.Calls()[calls:])
	}
}

func TestCreatingFromABranchThatIsNotOnGitHubFails(t *testing.T) {
	h, _ := newHost(t)
	_, err := h.CreatePR(context.Background(), scm.NewPR{Title: "t", Base: "main", Head: "not-pushed"})
	if err == nil || !strings.Contains(err.Error(), "Head sha can't be blank") {
		t.Fatalf("err = %v, want GitHub's refusal", err)
	}
}

func TestTheOpenPullRequestOfABranchIsFound(t *testing.T) {
	h, fake := newHost(t)
	ctx := context.Background()
	if _, found, err := h.OpenPR(ctx, "feature"); err != nil || found {
		t.Fatalf("before: found %v, err %v", found, err)
	}
	number := openPR(t, h)
	got, found, err := h.OpenPR(ctx, "feature")
	if err != nil || !found || got != number {
		t.Fatalf("found #%d %v, err %v, want #%d", got, found, err, number)
	}
	fake.Change(func(f *fakegh.Forge) { f.PR(number).State = "CLOSED" })
	if _, found, err := h.OpenPR(ctx, "feature"); err != nil || found {
		t.Fatalf("after closing: found %v, err %v", found, err)
	}
}

func TestAnOpenPullRequestReadsBack(t *testing.T) {
	h, fake := newHost(t)
	number := openPR(t, h)
	// More than one page of files.
	var files []string
	for i := range 150 {
		files = append(files, fmt.Sprintf("src/file%03d.go", i))
	}
	fake.Change(func(f *fakegh.Forge) {
		f.PR(number).Files = files
		f.PR(number).MergeState = "BEHIND"
	})

	pr, err := h.PR(context.Background(), number)
	if err != nil {
		t.Fatal(err)
	}
	want := scm.PullRequest{
		Number: number, URL: "https://github.com/octo/widgets/pull/1", State: scm.PRStateOpen,
		Title: "feat: add widgets", Body: "Intent", Base: "main", Head: "feature", HeadCommit: featureCommit,
		Mergeable: scm.MergeableBehind, Files: files, ChangedFiles: 150,
	}
	if !reflect.DeepEqual(pr, want) {
		t.Fatalf("read %+v\nwant %+v", pr, want)
	}
	pages := 0
	for _, call := range fake.Calls() {
		if call.Args[0] == "api" {
			pages++
		}
	}
	if pages != 2 {
		t.Fatalf("read %d pages, want 2", pages)
	}
}

func TestAPullRequestWithNoFilesReadsAnEmptyList(t *testing.T) {
	h, _ := newHost(t)
	pr, err := h.PR(context.Background(), openPR(t, h))
	if err != nil {
		t.Fatal(err)
	}
	if pr.Files == nil || len(pr.Files) != 0 {
		t.Fatalf("files = %#v, want an empty list", pr.Files)
	}
}

func TestAClosedAndAMergedPullRequestReadBack(t *testing.T) {
	h, fake := newHost(t)
	closed := openPR(t, h)
	fake.Change(func(f *fakegh.Forge) {
		f.PR(closed).State = "CLOSED"
		f.PR(closed).Mergeable = "UNKNOWN"
		f.Push("second", fakegh.Commit("second"))
	})
	merged, err := h.CreatePR(context.Background(), scm.NewPR{Title: "fix: second", Body: "b", Base: "main", Head: "second"})
	if err != nil {
		t.Fatal(err)
	}
	mergeCommit := fakegh.Commit("merged")
	fake.Change(func(f *fakegh.Forge) {
		f.PR(merged).State = "MERGED"
		f.PR(merged).MergeCommit = mergeCommit
		f.PR(merged).Mergeable = "UNKNOWN"
	})

	pr, err := h.PR(context.Background(), closed)
	if err != nil {
		t.Fatal(err)
	}
	if pr.State != scm.PRStateClosed || pr.MergeCommit != "" || pr.Mergeable != scm.MergeablePending || pr.HeadCommit != featureCommit {
		t.Fatalf("closed reads %+v", pr)
	}
	pr, err = h.PR(context.Background(), merged)
	if err != nil {
		t.Fatal(err)
	}
	if pr.State != scm.PRStateMerged || pr.MergeCommit != mergeCommit || pr.Head != "second" {
		t.Fatalf("merged reads %+v", pr)
	}
}

func TestReadingRefusesWhatIsNotAPullRequestOfTheRepository(t *testing.T) {
	h, fake := newHost(t)
	number := openPR(t, h)
	fake.Change(func(f *fakegh.Forge) { f.PR(number).CrossRepository = true })
	if _, err := h.PR(context.Background(), number); err == nil || !strings.Contains(err.Error(), "another repository") {
		t.Fatalf("a pull request from a fork read with err %v", err)
	}
	fake.Change(func(f *fakegh.Forge) {
		f.PR(number).CrossRepository = false
		f.PR(number).State = "DRAFTED"
	})
	if _, err := h.PR(context.Background(), number); err == nil {
		t.Fatal("a state GitHub does not give was read")
	}
	if _, err := h.PR(context.Background(), 99); err == nil || !strings.Contains(err.Error(), "Could not resolve to a PullRequest") {
		t.Fatalf("a pull request that does not exist read with err %v", err)
	}
	if _, err := h.PR(context.Background(), 0); err == nil {
		t.Fatal("pull request 0 was read")
	}
}

func TestMergePassesTheExactHeadCommit(t *testing.T) {
	h, fake := newHost(t)
	number := openPR(t, h)

	commit, err := h.Merge(context.Background(), scm.Approved{Number: number, Head: featureCommit, Base: "main"})
	if err != nil {
		t.Fatal(err)
	}
	call, _ := fake.Last("pr", "merge")
	want := []string{"pr", "merge", "1", "--repo=octo/widgets", "--squash", "--delete-branch", "--match-head-commit=" + featureCommit}
	if !reflect.DeepEqual(call.Args, want) {
		t.Fatalf("gh got %q, want %q", call.Args, want)
	}
	forge := fake.Forge()
	if pr := forge.PR(number); pr.State != "MERGED" || pr.MergeCommit != commit {
		t.Fatalf("the forge holds %+v, and Merge returned %s", pr, commit)
	}
	if _, ok := forge.Branches["feature"]; ok || forge.Branches["main"] != commit {
		t.Fatalf("branches after the merge: %v", forge.Branches)
	}
}

func TestTheApprovedSubjectNamesTheSquashCommit(t *testing.T) {
	h, fake := newHost(t)
	number := openPR(t, h)
	subject := `web: <b>add</b> $(touch x) "widgets" (#1)`

	if _, err := h.Merge(context.Background(), scm.Approved{Number: number, Head: featureCommit, Base: "main", Subject: subject}); err != nil {
		t.Fatal(err)
	}
	call, _ := fake.Last("pr", "merge")
	if last := call.Args[len(call.Args)-1]; last != "--subject="+subject {
		t.Fatalf("gh got %q, want the subject as its last argument", call.Args)
	}
	if got := fake.Forge().PR(number).MergeSubject; got != subject {
		t.Fatalf("the squash commit is named %q, want %q", got, subject)
	}

	// A subject of more than one line would write the body of the commit.
	fake.Change(func(f *fakegh.Forge) { f.Push("feature", featureCommit) })
	number = openPR(t, h)
	_, err := h.Merge(context.Background(), scm.Approved{Number: number, Head: featureCommit, Base: "main", Subject: "one\ntwo\n"})
	if err == nil || fake.Forge().PR(number).State != "OPEN" {
		t.Fatalf("a subject of two lines: %v, and the pull request is %s", err, fake.Forge().PR(number).State)
	}
}

func TestWithNoSubjectGitHubNamesTheSquashCommit(t *testing.T) {
	h, fake := newHost(t)
	number := openPR(t, h)
	if _, err := h.Merge(context.Background(), scm.Approved{Number: number, Head: featureCommit, Base: "main"}); err != nil {
		t.Fatal(err)
	}
	if got := fake.Forge().PR(number).MergeSubject; got != "feat: add widgets (#1)" {
		t.Fatalf("the squash commit is named %q", got)
	}
}

func TestMergeIsRefusedWhenTheHeadHasMoved(t *testing.T) {
	h, fake := newHost(t)
	number := openPR(t, h)
	moved := fakegh.Commit("feature 2")
	fake.Change(func(f *fakegh.Forge) { f.Push("feature", moved) })

	_, err := h.Merge(context.Background(), scm.Approved{Number: number, Head: featureCommit, Base: "main"})
	if !errors.Is(err, scm.ErrHeadChanged) {
		t.Fatalf("err = %v, want ErrHeadChanged", err)
	}
	if _, merged := fake.Last("pr", "merge"); merged {
		t.Fatal("gh pr merge ran for a head that had moved")
	}
	if fake.Forge().PR(number).State != "OPEN" {
		t.Fatal("the pull request was merged")
	}
}

// A push that lands between the read and the merge is refused by GitHub,
// because the merge names the approved head.
func TestMergeIsRefusedWhenTheHeadMovesAsItIsMerged(t *testing.T) {
	h, fake := newHost(t)
	number := openPR(t, h)
	fake.Change(func(f *fakegh.Forge) { f.PR(number).PushBeforeMerge = fakegh.Commit("feature 2") })

	_, err := h.Merge(context.Background(), scm.Approved{Number: number, Head: featureCommit, Base: "main"})
	if !errors.Is(err, scm.ErrHeadChanged) || !strings.Contains(err.Error(), "Head branch was modified") {
		t.Fatalf("err = %v, want ErrHeadChanged with GitHub's refusal", err)
	}
	if pr := fake.Forge().PR(number); pr.State != "OPEN" || pr.HeadCommit != fakegh.Commit("feature 2") {
		t.Fatalf("the forge holds %+v", pr)
	}
}

func TestMergeIsRefusedForWhatWasNotApproved(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*fakegh.PR)
		base   string
		want   error
	}{
		{"conflict", func(pr *fakegh.PR) { pr.Mergeable = "CONFLICTING" }, "main", scm.ErrConflict},
		{"closed", func(pr *fakegh.PR) { pr.State = "CLOSED" }, "main", scm.ErrNotOpen},
		{"merged", func(pr *fakegh.PR) { pr.State = "MERGED"; pr.MergeCommit = fakegh.Commit("m") }, "main", scm.ErrNotOpen},
		{"another base", func(pr *fakegh.PR) {}, "release", scm.ErrBaseChanged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, fake := newHost(t)
			number := openPR(t, h)
			fake.Change(func(f *fakegh.Forge) { tc.change(f.PR(number)) })
			_, err := h.Merge(context.Background(), scm.Approved{Number: number, Head: featureCommit, Base: tc.base})
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if _, merged := fake.Last("pr", "merge"); merged {
				t.Fatal("gh pr merge ran")
			}
		})
	}
}

func TestAMergeThatGitHubQueuesIsNotTakenForDone(t *testing.T) {
	h, fake := newHost(t)
	number := openPR(t, h)
	fake.Change(func(f *fakegh.Forge) { f.PR(number).MergeQueue = true })
	_, err := h.Merge(context.Background(), scm.Approved{Number: number, Head: featureCommit, Base: "main"})
	if !errors.Is(err, scm.ErrNotMerged) {
		t.Fatalf("err = %v, want ErrNotMerged", err)
	}
}

func TestMergeRefusesWhatIsNotACommit(t *testing.T) {
	h, fake := newHost(t)
	for _, approved := range []scm.Approved{
		{Number: 1, Head: "main", Base: "main"},
		{Number: 1, Head: featureCommit[:12], Base: "main"},
		{Number: 1, Head: strings.ToUpper(featureCommit), Base: "main"},
		{Number: 0, Head: featureCommit, Base: "main"},
		{Number: 1, Head: featureCommit, Base: "--admin"},
	} {
		if _, err := h.Merge(context.Background(), approved); err == nil {
			t.Errorf("Merge(%+v) was not refused", approved)
		}
	}
	if calls := fake.Calls(); len(calls) != 0 {
		t.Fatalf("gh was run: %q", calls)
	}
}

func TestACommentGoesThroughUnchanged(t *testing.T) {
	h, fake := newHost(t)
	number := openPR(t, h)
	body, witness := outside(t)
	if err := h.Comment(context.Background(), number, body); err != nil {
		t.Fatal(err)
	}
	if got := fake.Forge().PR(number).Comments; len(got) != 1 || got[0] != body {
		t.Fatalf("comments = %q", got)
	}
	call, _ := fake.Last("pr", "comment")
	if want := []string{"pr", "comment", "1", "--repo=octo/widgets", "--body-file=-"}; !reflect.DeepEqual(call.Args, want) {
		t.Fatalf("gh got %q, want %q", call.Args, want)
	}
	noFile(t, witness)
	if err := h.Comment(context.Background(), number, " \n"); err == nil {
		t.Fatal("an empty comment was sent")
	}
}

func TestTheCommentsOfThePersonAreRead(t *testing.T) {
	h, fake := newHost(t)
	number := openPR(t, h)
	body, witness := outside(t)
	if got, err := h.Comments(context.Background(), number); err != nil || len(got) != 0 {
		t.Fatalf("Comments before any = %q, %v", got, err)
	}
	for _, text := range []string{body, "again"} {
		if err := h.Comment(context.Background(), number, text); err != nil {
			t.Fatal(err)
		}
	}
	got, err := h.Comments(context.Background(), number)
	if err != nil || !slices.Equal(got, []string{body, "again"}) {
		t.Fatalf("Comments = %q, %v", got, err)
	}
	call, _ := fake.Last("pr", "view")
	if want := []string{"pr", "view", "1", "--repo=octo/widgets", "--json=comments"}; !reflect.DeepEqual(call.Args, want) {
		t.Fatalf("gh got %q, want %q", call.Args, want)
	}
	noFile(t, witness)
	if _, err := h.Comments(context.Background(), 0); err == nil {
		t.Error("the comments of no pull request were read")
	}
}

// gh can post a comment and answer with something that is not its address:
// the comment is then not confirmed, though it may be on the pull request.
func TestACommentGhDoesNotConfirmIsAnError(t *testing.T) {
	h, fake := newHost(t)
	number := openPR(t, h)
	fake.Change(func(f *fakegh.Forge) { f.Prints = map[string]string{"pr comment": "posted"} })
	if err := h.Comment(context.Background(), number, "hi"); err == nil || !strings.Contains(err.Error(), "not the address of a comment") {
		t.Fatalf("err = %v", err)
	}
	if got := fake.Forge().PR(number).Comments; !slices.Equal(got, []string{"hi"}) {
		t.Fatalf("the forge holds %q", got)
	}
}

func run(id int64, workflow int64, name, status, conclusion, started string) fakegh.WorkflowRun {
	return fakegh.WorkflowRun{ID: id, WorkflowID: workflow, Name: name, Title: "feat: add widgets", Event: "pull_request", Status: status, Conclusion: conclusion, StartedAt: started}
}

func job(name string, runID int64, status, conclusion, started string) fakegh.Check {
	return fakegh.Check{
		Name: name, RunStatus: status, Conclusion: conclusion, StartedAt: started, App: "github-actions",
		Link: fmt.Sprintf("https://github.com/octo/widgets/actions/runs/%d/job/%d", runID, runID*10),
	}
}

func buckets(checks []scm.Check) map[string]scm.CheckBucket {
	got := map[string]scm.CheckBucket{}
	for _, c := range checks {
		got[c.Name] = c.Bucket
	}
	return got
}

func TestChecksArePendingFailingOrPassingByName(t *testing.T) {
	h, fake := newHost(t)
	fake.Change(func(f *fakegh.Forge) {
		f.Checks[featureCommit] = []fakegh.Check{
			job("lint", 7, "COMPLETED", "SUCCESS", "2026-12-01T10:00:00Z"),
			job("test", 7, "IN_PROGRESS", "", "2026-12-01T10:00:00Z"),
			job("build", 7, "COMPLETED", "FAILURE", "2026-12-01T10:00:00Z"),
			{Name: "deploy/preview", Status: true, State: "PENDING"},
			{Name: "license", Status: true, State: "SUCCESS"},
		}
		f.Runs[featureCommit] = []fakegh.WorkflowRun{run(7, 70, "CI", "in_progress", "", "2026-12-01T10:00:00Z")}
	})

	checks, err := h.Checks(context.Background(), featureCommit)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]scm.CheckBucket{
		"lint": scm.CheckBucketPass, "test": scm.CheckBucketPending, "build": scm.CheckBucketFail,
		"deploy/preview": scm.CheckBucketPending, "license": scm.CheckBucketPass,
	}
	if got := buckets(checks); !reflect.DeepEqual(got, want) {
		t.Fatalf("checks = %v, want %v", got, want)
	}
	for _, c := range checks {
		if c.Kind == scm.CheckKindRun && (c.App != "github-actions" || c.WorkflowID != 70) {
			t.Fatalf("check %+v lost its app or its workflow", c)
		}
	}
}

func TestAWorkflowThatRanNoJobIsAFailingCheck(t *testing.T) {
	h, fake := newHost(t)
	fake.Change(func(f *fakegh.Forge) {
		f.Checks[featureCommit] = []fakegh.Check{job("lint", 7, "COMPLETED", "SUCCESS", "2026-12-01T10:00:00Z")}
		f.Runs[featureCommit] = []fakegh.WorkflowRun{
			run(7, 70, "CI", "completed", "success", "2026-12-01T10:00:00Z"),
			run(8, 80, "Release", "completed", "startup_failure", "2026-12-01T10:00:00Z"),
		}
	})
	checks, err := h.Checks(context.Background(), featureCommit)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]scm.CheckBucket{"lint": scm.CheckBucketPass, "Release": scm.CheckBucketFail}
	if got := buckets(checks); !reflect.DeepEqual(got, want) {
		t.Fatalf("checks = %v, want %v", got, want)
	}
}

func TestACheckRunAgainCountsAtItsLatestRun(t *testing.T) {
	h, fake := newHost(t)
	fake.Change(func(f *fakegh.Forge) {
		f.Checks[featureCommit] = []fakegh.Check{
			job("test", 7, "COMPLETED", "FAILURE", "2026-12-01T10:00:00Z"),
			job("test", 9, "COMPLETED", "SUCCESS", "2026-12-01T11:00:00Z"),
			// Another workflow's check of the same name is its own check.
			job("test", 5, "COMPLETED", "FAILURE", "2026-12-01T09:00:00Z"),
		}
		f.Runs[featureCommit] = []fakegh.WorkflowRun{
			run(7, 70, "CI", "completed", "failure", "2026-12-01T10:00:00Z"),
			run(9, 70, "CI", "completed", "success", "2026-12-01T11:00:00Z"),
			run(5, 50, "Nightly", "completed", "failure", "2026-12-01T09:00:00Z"),
		}
	})
	checks, err := h.Checks(context.Background(), featureCommit)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range checks {
		got = append(got, fmt.Sprintf("%s %d %s", c.Name, c.WorkflowID, c.Bucket))
	}
	if want := []string{"test 70 pass", "test 50 fail"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("checks = %q, want %q", got, want)
	}
}

func TestACommitWithNoCheckHasNone(t *testing.T) {
	h, _ := newHost(t)
	checks, err := h.Checks(context.Background(), mainCommit)
	if err != nil {
		t.Fatal(err)
	}
	if checks == nil || len(checks) != 0 {
		t.Fatalf("checks = %#v, want an empty list", checks)
	}
	if _, err := h.Checks(context.Background(), fakegh.Commit("not pushed")); err == nil {
		t.Fatal("a commit GitHub does not have read as one with no checks")
	}
}

func TestTheWorkflowRunsOfAMergeCommitAreListed(t *testing.T) {
	h, fake := newHost(t)
	number := openPR(t, h)
	commit, err := h.Merge(context.Background(), scm.Approved{Number: number, Head: featureCommit, Base: "main"})
	if err != nil {
		t.Fatal(err)
	}
	fake.Change(func(f *fakegh.Forge) {
		f.Runs[commit] = []fakegh.WorkflowRun{
			{ID: 31, WorkflowID: 3, Name: "Deploy", Title: "feat: add widgets (#1)", Event: "push", Status: "in_progress", StartedAt: "2026-12-01T12:00:00Z"},
			{ID: 32, WorkflowID: 4, Name: "CI", Title: "feat: add widgets (#1)", Event: "push", Status: "completed", Conclusion: "success", StartedAt: "2026-12-01T12:00:01Z"},
		}
	})
	runs, err := h.WorkflowRuns(context.Background(), commit)
	if err != nil {
		t.Fatal(err)
	}
	want := []scm.WorkflowRun{
		{ID: 31, WorkflowID: 3, Name: "Deploy", Title: "feat: add widgets (#1)", Event: "push", Status: "in_progress", Bucket: scm.CheckBucketPending, Commit: commit, URL: "https://github.com/octo/widgets/actions/runs/31", StartedAt: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)},
		{ID: 32, WorkflowID: 4, Name: "CI", Title: "feat: add widgets (#1)", Event: "push", Status: "completed", Conclusion: "success", Bucket: scm.CheckBucketPass, Commit: commit, URL: "https://github.com/octo/widgets/actions/runs/32", StartedAt: time.Date(2026, 12, 1, 12, 0, 1, 0, time.UTC)},
	}
	if !reflect.DeepEqual(runs, want) {
		t.Fatalf("runs = %+v\nwant %+v", runs, want)
	}
}

func TestEveryCallNamesTheRepositoryAndRunsWhereItIsTold(t *testing.T) {
	h, fake := newHost(t)
	// What would let gh guess another repository or report on its use.
	t.Setenv("GH_REPO", "other/repo")
	t.Setenv("GH_HOST", "other.example.com")
	t.Setenv("GH_TELEMETRY", "1")
	ctx := context.Background()
	if err := h.Available(ctx); err != nil {
		t.Fatal(err)
	}
	number := openPR(t, h)
	if _, _, err := h.OpenPR(ctx, "feature"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Checks(ctx, featureCommit); err != nil {
		t.Fatal(err)
	}
	if err := h.Comment(ctx, number, "send back"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Merge(ctx, scm.Approved{Number: number, Head: featureCommit, Base: "main"}); err != nil {
		t.Fatal(err)
	}

	for _, call := range fake.Calls() {
		args := strings.Join(call.Args, " ")
		switch call.Args[0] {
		case "auth":
			if args != "auth status --hostname=github.com" {
				t.Errorf("gh %s", args)
			}
		case "api":
			if !strings.HasPrefix(args, "api --hostname=github.com graphql ") || !strings.Contains(args, " -f owner=octo -f name=widgets ") {
				t.Errorf("gh %s", args)
			}
		default:
			if !strings.Contains(args, " --repo=octo/widgets") {
				t.Errorf("gh %s names no repository", args)
			}
		}
		if call.Dir != h.dir && !samePath(t, call.Dir, h.dir) {
			t.Errorf("gh %s ran in %s, want %s", args, call.Dir, h.dir)
		}
		for key, want := range map[string]string{
			"GH_TELEMETRY": "0", "GH_NO_UPDATE_NOTIFIER": "1", "GH_PROMPT_DISABLED": "1",
			"GIT_CEILING_DIRECTORIES": h.dir, "GH_REPO": "", "GH_HOST": "",
		} {
			if call.Env[key] != want {
				t.Errorf("gh %s ran with %s=%q, want %q", args, key, call.Env[key], want)
			}
		}
	}
}

func samePath(t *testing.T, a, b string) bool {
	t.Helper()
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	return errA == nil && errB == nil && strings.EqualFold(ra, rb)
}

func TestNewRefusesWhatIsNotOneRepository(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range [][2]string{
		{"github.com", "octo"},
		{"github.com", "octo/widgets/extra"},
		{"github.com", "../widgets"},
		{"github.com", "octo/.."},
		{"github.com", "-R/widgets"},
		{"github.com", "octo/wid gets"},
		{"github.com", ""},
		{"github.com/octo", "octo/widgets"},
		{"GitHub.com", "octo/widgets"},
		{"", "octo/widgets"},
		{"github.com:443", "octo/widgets"},
	} {
		if _, err := New(tc[0], tc[1], dir); err == nil {
			t.Errorf("New(%q, %q) was not refused", tc[0], tc[1])
		}
	}
	if _, err := New("github.com", repo, "relative"); err == nil {
		t.Error("a relative folder was taken")
	}
}

func TestAnEnterpriseHostIsNamedInEveryCall(t *testing.T) {
	fake := fakegh.Install(t, "ghe.example.com", repo)
	fake.Change(func(f *fakegh.Forge) {
		f.Push("main", mainCommit)
		f.Push("feature", featureCommit)
	})
	h, err := New("ghe.example.com", repo, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	number := openPR(t, h)
	pr, err := h.PR(context.Background(), number)
	if err != nil {
		t.Fatal(err)
	}
	if pr.URL != "https://ghe.example.com/octo/widgets/pull/1" {
		t.Fatalf("url = %s", pr.URL)
	}
	call, _ := fake.Last("pr", "create")
	if call.Args[2] != "--repo=ghe.example.com/octo/widgets" {
		t.Fatalf("gh got %q", call.Args)
	}
}

func TestAnErrorQuotesGitHubWithoutHomeFoldersOrCredentials(t *testing.T) {
	h, fake := newHost(t)
	number := openPR(t, h)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(home, "private", "notes.txt")
	fake.Change(func(f *fakegh.Forge) {
		f.Fail = map[string]string{"pr comment": "could not post: " + secret + " via https://x-access-token:ghs_SECRET@github.com/octo/widgets.git"}
	})
	err = h.Comment(context.Background(), number, "hi")
	if err == nil {
		t.Fatal("the failure was not reported")
	}
	if text := err.Error(); !strings.Contains(text, "could not post") || strings.Contains(text, home) || strings.Contains(text, "ghs_SECRET") {
		t.Fatalf("err = %s", text)
	}
	var ghErr *Error
	if !errors.As(err, &ghErr) || ghErr.What != "pr comment" {
		t.Fatalf("err %v is not an *Error of pr comment", err)
	}
}

func TestGhIsStoppedWithTheCallerAndAfterItsLimit(t *testing.T) {
	h, fake := newHost(t)
	fake.Hang()

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := h.Available(ctx)
	if err == nil || !strings.Contains(err.Error(), "was stopped") {
		t.Fatalf("err = %v", err)
	}
	if took := time.Since(start); took > 20*time.Second {
		t.Fatalf("stopping gh took %s", took)
	}

	h.limit = 300 * time.Millisecond
	start = time.Now()
	err = h.Available(context.Background())
	if err == nil || !strings.Contains(err.Error(), "ran longer than") {
		t.Fatalf("err = %v", err)
	}
	if took := time.Since(start); took > 20*time.Second {
		t.Fatalf("stopping gh took %s", took)
	}
}

func TestWithoutGhTheHostSaysSo(t *testing.T) {
	h, err := New("github.com", repo, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	if err := h.Available(context.Background()); err == nil || !strings.Contains(err.Error(), "gh is not installed") {
		t.Fatalf("err = %v", err)
	}
}

func TestOutputPastTheLimitIsRefused(t *testing.T) {
	c := &capped{limit: 4}
	if n, err := c.Write([]byte("abcdef")); err == nil || n != 0 || !c.over || c.String() != "abcd" {
		t.Fatalf("wrote %d, err %v, kept %q", n, err, c.String())
	}
	quiet := &capped{limit: 4, quiet: true}
	if n, err := quiet.Write([]byte("abcdef")); err != nil || n != 6 || quiet.String() != "abcd" {
		t.Fatalf("wrote %d, err %v, kept %q", n, err, quiet.String())
	}
}

func TestDecodeIsStrict(t *testing.T) {
	var v struct {
		A int `json:"a"`
	}
	for _, out := range []string{`{"a":1,"b":2}`, `{"a":"1"}`, `{"a":1} {"a":2}`, `{"a":1`, ``} {
		if err := decode([]byte(out), &v); err == nil {
			t.Errorf("decode(%q) took it", out)
		}
	}
	if err := decode([]byte("{\"a\":1}\n"), &v); err != nil || v.A != 1 {
		t.Fatalf("decode of one value: %v", err)
	}
}

func TestCheckBranch(t *testing.T) {
	for _, name := range []string{"main", "feature/x", "revamp/phase-3-scm", "a.b", "v1_2"} {
		if err := checkBranch(name); err != nil {
			t.Errorf("checkBranch(%q) = %v", name, err)
		}
	}
	for _, name := range []string{"", "@", "-x", "/x", "x/", "x.", "a..b", "a//b", "a@{1}", "a b", "a:b", "a~1", "a^", "a?", "a*", "a[", `a\b`, "a\tb", ".x", "a/.x", "x.lock", "a/x.lock/b"} {
		if err := checkBranch(name); err == nil {
			t.Errorf("checkBranch(%q) took it", name)
		}
	}
}
