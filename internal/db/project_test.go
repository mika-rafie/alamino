package db

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"
)

func openTemp(t *testing.T) *DB {
	t.Helper()
	d, err := Open(filepath.Join(t.TempDir(), "alamino.sqlite"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

var registered = time.Date(2026, 3, 4, 5, 6, 7, 123_000_000, time.UTC)

func widgets() NewProject {
	return NewProject{
		Name:      "widgets",
		Host:      "github.com",
		Repo:      "acme/widgets",
		Origin:    "https://github.com/acme/widgets.git",
		Checkout:  "/work/widgets",
		Mission:   "Sell widgets",
		CreatedAt: registered,
	}
}

func TestAProjectIsStoredAndReadBack(t *testing.T) {
	d, ctx := openTemp(t), context.Background()

	created, err := d.CreateProject(ctx, widgets())
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	want := Project{
		ID: created.ID, Name: "widgets", Host: "github.com", Repo: "acme/widgets",
		Origin: "https://github.com/acme/widgets.git", Checkout: "/work/widgets", Mission: "Sell widgets",
		TitleKind: "conventional", TitlePrefixes: []string{}, Survey: []byte{}, CreatedAt: registered,
	}
	if created.ID == 0 || !sameProject(created, want) {
		t.Errorf("created\n%+v\nwant\n%+v", created, want)
	}
	read, err := d.Project(ctx, created.ID)
	if err != nil || !sameProject(read, want) {
		t.Errorf("read back\n%+v (err %v)\nwant\n%+v", read, err, want)
	}
}

func sameProject(a, b Project) bool {
	return a.ID == b.ID && a.Name == b.Name && a.Host == b.Host && a.Repo == b.Repo && a.Origin == b.Origin &&
		a.Checkout == b.Checkout && a.DefaultBranch == b.DefaultBranch && a.Mission == b.Mission &&
		a.TitleKind == b.TitleKind && slices.Equal(a.TitlePrefixes, b.TitlePrefixes) &&
		string(a.Survey) == string(b.Survey) && a.SurveyedAt.Equal(b.SurveyedAt) && a.CreatedAt.Equal(b.CreatedAt)
}

func TestAProjectThatDoesNotExistIsNotFound(t *testing.T) {
	d, ctx := openTemp(t), context.Background()
	if _, err := d.Project(ctx, 7); !errors.Is(err, ErrNotFound) {
		t.Errorf("Project(7) = %v, want ErrNotFound", err)
	}
	for name, change := range map[string]func() error{
		"SetProjectSurvey":  func() error { return d.SetProjectSurvey(ctx, 7, ProjectSurvey{}) },
		"SetProjectTitle":   func() error { return d.SetProjectTitle(ctx, 7, "prefix", nil) },
		"SetProjectMission": func() error { return d.SetProjectMission(ctx, 7, "x") },
		"DeleteProject":     func() error { return d.DeleteProject(ctx, 7) },
	} {
		if err := change(); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s on a missing project = %v, want ErrNotFound", name, err)
		}
	}
}

func TestProjectsAreListedByNameWhateverTheirCase(t *testing.T) {
	d, ctx := openTemp(t), context.Background()
	for _, name := range []string{"zeta", "Alpha", "beta"} {
		n := widgets()
		n.Name, n.Repo = name, "acme/"+name
		if _, err := d.CreateProject(ctx, n); err != nil {
			t.Fatal(err)
		}
	}
	projects, err := d.Projects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range projects {
		names = append(names, p.Name)
	}
	if want := []string{"Alpha", "beta", "zeta"}; !slices.Equal(names, want) {
		t.Errorf("listed %v, want %v", names, want)
	}
}

func TestARepositoryAndANameAreRegisteredOnce(t *testing.T) {
	d, ctx := openTemp(t), context.Background()
	if _, err := d.CreateProject(ctx, widgets()); err != nil {
		t.Fatal(err)
	}

	sameRepo := widgets()
	sameRepo.Name = "another-name"
	if _, err := d.CreateProject(ctx, sameRepo); err == nil {
		t.Error("the same repository was registered twice")
	}
	sameName := widgets()
	sameName.Repo = "other/widgets"
	if _, err := d.CreateProject(ctx, sameName); err == nil {
		t.Error("the same name was given to two projects")
	}
	// The same owner and name on another host is another repository.
	otherHost := widgets()
	otherHost.Name, otherHost.Host = "widgets-enterprise", "github.example.com"
	if _, err := d.CreateProject(ctx, otherHost); err != nil {
		t.Errorf("the same repository path on another host was refused: %v", err)
	}
}

func TestTheSurveyTheTitleAndTheMissionAreChanged(t *testing.T) {
	d, ctx := openTemp(t), context.Background()
	p, err := d.CreateProject(ctx, widgets())
	if err != nil {
		t.Fatal(err)
	}
	surveyed := registered.Add(time.Minute)

	if err := d.SetProjectSurvey(ctx, p.ID, ProjectSurvey{DefaultBranch: "trunk", Survey: []byte(`{"files":3}`), At: surveyed}); err != nil {
		t.Fatal(err)
	}
	if err := d.SetProjectTitle(ctx, p.ID, "prefix", []string{"api", "web"}); err != nil {
		t.Fatal(err)
	}
	if err := d.SetProjectMission(ctx, p.ID, "Sell more widgets"); err != nil {
		t.Fatal(err)
	}

	got, err := d.Project(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.DefaultBranch != "trunk" || string(got.Survey) != `{"files":3}` || !got.SurveyedAt.Equal(surveyed) {
		t.Errorf("survey: branch %q, survey %s, at %s", got.DefaultBranch, got.Survey, got.SurveyedAt)
	}
	if got.TitleKind != "prefix" || !slices.Equal(got.TitlePrefixes, []string{"api", "web"}) {
		t.Errorf("title: %s %v", got.TitleKind, got.TitlePrefixes)
	}
	if got.Mission != "Sell more widgets" {
		t.Errorf("mission: %q", got.Mission)
	}
}

// The folder of the app's clone is named after the id, so the id of a removed
// project is never given to the next one.
func TestTheIDOfARemovedProjectIsNotUsedAgain(t *testing.T) {
	d, ctx := openTemp(t), context.Background()
	first, err := d.CreateProject(ctx, widgets())
	if err != nil {
		t.Fatal(err)
	}
	if err := d.DeleteProject(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Project(ctx, first.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("the removed project is still read: %v", err)
	}
	second, err := d.CreateProject(ctx, widgets())
	if err != nil {
		t.Fatal(err)
	}
	if second.ID <= first.ID {
		t.Errorf("the new project got id %d after id %d was removed", second.ID, first.ID)
	}
}

func TestTextIsStoredAsTyped(t *testing.T) {
	d, ctx := openTemp(t), context.Background()
	n := widgets()
	n.Mission = "<script>alert(1)</script> '; DROP TABLE project; -- $(rm -r ~) `id` \x00 \u202e"
	p, err := d.CreateProject(ctx, n)
	if err != nil {
		t.Fatal(err)
	}
	if p.Mission != n.Mission {
		t.Errorf("mission read back as %q, want %q", p.Mission, n.Mission)
	}
	if all, err := d.Projects(ctx); err != nil || len(all) != 1 {
		t.Errorf("the table holds %d projects (err %v), want 1", len(all), err)
	}
}

func TestAMomentKeepsItsMillisecondsAndZeroMeansNever(t *testing.T) {
	for _, moment := range []time.Time{
		registered,
		time.Date(2026, 12, 31, 23, 59, 59, 999_000_000, time.FixedZone("east", 3*3600)),
	} {
		back, err := parseTime(timeText(moment))
		if err != nil || !back.Equal(moment) {
			t.Errorf("%s came back as %s (err %v)", moment, back, err)
		}
	}
	if timeText(time.Time{}) != "" {
		t.Errorf("the zero time is stored as %q, want an empty text", timeText(time.Time{}))
	}
	if back, err := parseTime(""); err != nil || !back.IsZero() {
		t.Errorf("an empty text is read as %s (err %v), want the zero time", back, err)
	}
	if _, err := parseTime("yesterday"); err == nil {
		t.Error("a text that is not a time was read as one")
	}
	if a, b := timeText(registered), timeText(registered.Add(time.Millisecond)); a >= b {
		t.Errorf("%s does not sort before %s", a, b)
	}
}

// The database holds what a person types about their work. It must be
// readable by its owner only even in a home that lets others in, and so must
// the files SQLite keeps next to it.
func TestTheDatabaseFilesAreReadableByTheirOwnerOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no permission bits: the folder's access list decides")
	}
	dir := filepath.Join(t.TempDir(), "open-home")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	d, err := Open(filepath.Join(dir, "alamino.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.CreateProject(context.Background(), widgets()); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 2 {
		t.Errorf("the folder holds %d files, want the database and its write-ahead log", len(files))
	}
	for _, file := range files {
		info, err := file.Info()
		if err != nil {
			t.Fatal(err)
		}
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Errorf("%s has the permissions %o, want 600", file.Name(), mode)
		}
	}
}
