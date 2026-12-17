package db

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

var read = time.Date(2026, 3, 6, 10, 0, 0, 0, time.UTC)

func shopPlan() ReadPlan {
	return ReadPlan{
		Path: "shop_plan.md", Title: "Shop revamp",
		Items: []ReadItem{
			{Anchor: "context", Level: 2, Line: 3, Title: "Context", Text: "The cart is slow."},
			{Anchor: "delivery", Level: 2, Line: 7, Title: "Delivery"},
			{Anchor: "delivery/phase-1", Level: 3, Line: 9, Title: "Phase 1", Text: "Show the total.", Missing: []string{"web/src/Old.jsx", "api/old"}},
		},
	}
}

func store(t *testing.T, d *DB, projectID int64, at time.Time, plans ...ReadPlan) {
	t.Helper()
	if err := d.StorePlans(context.Background(), projectID, plans, at); err != nil {
		t.Fatalf("StorePlans: %v", err)
	}
}

func plansOf(t *testing.T, d *DB, projectID int64) []Plan {
	t.Helper()
	plans, err := d.Plans(context.Background(), projectID)
	if err != nil {
		t.Fatalf("Plans: %v", err)
	}
	return plans
}

func itemsOf(t *testing.T, d *DB, projectID int64) []PlanItem {
	t.Helper()
	items, err := d.PlanItems(context.Background(), projectID)
	if err != nil {
		t.Fatalf("PlanItems: %v", err)
	}
	return items
}

// byAnchor returns the items by their anchor, and fails on one that is
// there twice.
func byAnchor(t *testing.T, items []PlanItem) map[string]PlanItem {
	t.Helper()
	found := map[string]PlanItem{}
	for _, item := range items {
		if _, twice := found[item.Anchor]; twice {
			t.Errorf("the anchor %q is stored twice", item.Anchor)
		}
		found[item.Anchor] = item
	}
	return found
}

func anchors(items []PlanItem) []string {
	list := []string{}
	for _, item := range items {
		list = append(list, item.Anchor)
	}
	return list
}

func TestPlansAreStoredAndReadBackInTheOrderOfTheirFiles(t *testing.T) {
	d, p := withProject(t)
	other := ReadPlan{Path: "docs/api_plan.md", Title: "API", Items: []ReadItem{{Anchor: "plan", Line: 1, Title: "API", Text: "One item."}}}
	store(t, d, p.ID, read, shopPlan(), other)

	plans := plansOf(t, d, p.ID)
	if len(plans) != 2 || plans[0].Path != "docs/api_plan.md" || plans[1].Path != "shop_plan.md" {
		t.Fatalf("the plans are %+v, want the two files by path", plans)
	}
	if got := plans[1]; got.Title != "Shop revamp" || got.ProjectID != p.ID || !got.IndexedAt.Equal(read) || !got.GoneAt.IsZero() {
		t.Errorf("the plan reads %+v", got)
	}

	items := itemsOf(t, d, p.ID)
	if want := []string{"plan", "context", "delivery", "delivery/phase-1"}; !reflect.DeepEqual(anchors(items), want) {
		t.Errorf("the items are %q, want %q", anchors(items), want)
	}
	phase := items[3]
	want := PlanItem{
		ID: phase.ID, PlanID: plans[1].ID, Anchor: "delivery/phase-1", Level: 3, Line: 9, Title: "Phase 1", Text: "Show the total.",
		Missing: []string{"web/src/Old.jsx", "api/old"},
	}
	if !reflect.DeepEqual(phase, want) {
		t.Errorf("the item reads\n%+v\nwant\n%+v", phase, want)
	}
	// A list a screen loops over is never null.
	if items[1].Missing == nil {
		t.Error("an item that names no missing path has a null list")
	}

	item, plan, err := d.PlanItem(context.Background(), phase.ID)
	if err != nil || !reflect.DeepEqual(item, want) || plan.Path != "shop_plan.md" {
		t.Errorf("PlanItem = %+v, %+v, %v", item, plan, err)
	}
	if _, _, err := d.PlanItem(context.Background(), 999); !errors.Is(err, ErrNotFound) {
		t.Errorf("an item nobody stored = %v, want ErrNotFound", err)
	}
}

// A section that is read again is the same section: it keeps its id, and so
// the tasks made from it.
func TestASectionReadAgainKeepsItsRow(t *testing.T) {
	d, p := withProject(t)
	store(t, d, p.ID, read, shopPlan())
	before := byAnchor(t, itemsOf(t, d, p.ID))

	edited := shopPlan()
	edited.Title = "Shop revamp, second draft"
	edited.Items = []ReadItem{
		{Anchor: "why", Level: 2, Line: 3, Title: "Why", Text: "New at the top."},
		{Anchor: "context", Level: 2, Line: 6, Title: "Context", Text: "The cart is slow, still."},
		{Anchor: "delivery", Level: 2, Line: 9, Title: "Delivery"},
		{Anchor: "delivery/phase-1", Level: 3, Line: 11, Title: "Phase 1", Text: "Show the total.", Missing: nil},
	}
	later := read.Add(time.Hour)
	store(t, d, p.ID, later, edited)

	items := itemsOf(t, d, p.ID)
	if want := []string{"why", "context", "delivery", "delivery/phase-1"}; !reflect.DeepEqual(anchors(items), want) {
		t.Fatalf("the items are %q, want %q", anchors(items), want)
	}
	after := byAnchor(t, items)
	for anchor, was := range before {
		if after[anchor].ID != was.ID {
			t.Errorf("%s had the id %d and has %d now", anchor, was.ID, after[anchor].ID)
		}
	}
	if got := after["context"]; got.Text != "The cart is slow, still." || got.Line != 6 {
		t.Errorf("the edited item reads %+v", got)
	}
	if got := after["delivery/phase-1"].Missing; got == nil || len(got) != 0 {
		t.Errorf("the paths that came back are still listed: %v", got)
	}
	if plans := plansOf(t, d, p.ID); len(plans) != 1 || plans[0].Title != "Shop revamp, second draft" || !plans[0].IndexedAt.Equal(later) {
		t.Errorf("the plan reads %+v", plans)
	}
}

func taskFrom(t *testing.T, d *DB, projectID, itemID int64, title string) Task {
	t.Helper()
	task, err := d.CreateTaskFromPlanItem(context.Background(), NewTask{ProjectID: projectID, Title: title, CreatedAt: typed}, itemID)
	if err != nil {
		t.Fatalf("CreateTaskFromPlanItem: %v", err)
	}
	return task
}

func TestASectionThatIsGoneIsDeletedUnlessATaskWasMadeFromIt(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	store(t, d, p.ID, read, shopPlan())
	first := byAnchor(t, itemsOf(t, d, p.ID))
	task := taskFrom(t, d, p.ID, first["delivery/phase-1"].ID, "Do phase 1")

	// The file loses two sections. One of them has a task.
	shorter := shopPlan()
	shorter.Items = shorter.Items[1:2]
	missed := read.Add(time.Hour)
	store(t, d, p.ID, missed, shorter)

	items := byAnchor(t, itemsOf(t, d, p.ID))
	if _, kept := items["context"]; kept {
		t.Error("a section with no task is still stored after it left the file")
	}
	gone, kept := items["delivery/phase-1"]
	if !kept || gone.ID != first["delivery/phase-1"].ID || !gone.GoneAt.Equal(missed) || gone.Text != "Show the total." {
		t.Fatalf("the section with a task reads %+v, want it kept as it was and gone at %s", gone, missed)
	}
	if still := items["delivery"]; !still.GoneAt.IsZero() {
		t.Errorf("a section that is still in the file is marked gone: %+v", still)
	}
	// What is in the file comes first, and what left it after.
	if want := []string{"delivery", "delivery/phase-1"}; !reflect.DeepEqual(anchors(itemsOf(t, d, p.ID)), want) {
		t.Errorf("the sections are read in the order %q, want %q", anchors(itemsOf(t, d, p.ID)), want)
	}

	// It stays gone since the first time it was missed.
	store(t, d, p.ID, missed.Add(time.Hour), shorter)
	if again := byAnchor(t, itemsOf(t, d, p.ID))["delivery/phase-1"]; !again.GoneAt.Equal(missed) {
		t.Errorf("gone at %s after a second reading, want %s still", again.GoneAt, missed)
	}

	// When the section is written back, it is the same section again.
	store(t, d, p.ID, missed.Add(2*time.Hour), shopPlan())
	if back := byAnchor(t, itemsOf(t, d, p.ID))["delivery/phase-1"]; back.ID != gone.ID || !back.GoneAt.IsZero() {
		t.Errorf("the section that came back reads %+v", back)
	}

	// Without its task a gone section has no reason to stay.
	store(t, d, p.ID, missed.Add(3*time.Hour), shorter)
	if _, err := d.sql.ExecContext(ctx, `DELETE FROM task WHERE id = ?`, task.ID); err != nil {
		t.Fatal(err)
	}
	store(t, d, p.ID, missed.Add(4*time.Hour), shorter)
	if _, kept := byAnchor(t, itemsOf(t, d, p.ID))["delivery/phase-1"]; kept {
		t.Error("a gone section is still stored after its task was deleted")
	}
}

func TestAPlanFileThatIsGoneIsDeletedUnlessATaskWasMadeFromIt(t *testing.T) {
	d, p := withProject(t)
	plain := ReadPlan{Path: "a_plan.md", Title: "A", Items: []ReadItem{{Anchor: "plan", Line: 1, Title: "A"}}}
	linked := ReadPlan{Path: "b_plan.md", Title: "B", Items: []ReadItem{
		{Anchor: "one", Level: 2, Line: 2, Title: "One"},
		{Anchor: "two", Level: 2, Line: 4, Title: "Two"},
	}}
	store(t, d, p.ID, read, plain, linked, shopPlan())
	taskFrom(t, d, p.ID, byAnchor(t, itemsOf(t, d, p.ID))["two"].ID, "Do two")

	// Another project's plans are not this reading's business.
	other := widgets()
	other.Name, other.Repo = "gears", "acme/gears"
	gears, err := d.CreateProject(context.Background(), other)
	if err != nil {
		t.Fatal(err)
	}
	store(t, d, gears.ID, read, plain)

	missed := read.Add(time.Hour)
	store(t, d, p.ID, missed, shopPlan())

	plans := plansOf(t, d, p.ID)
	if len(plans) != 2 || plans[0].Path != "b_plan.md" || !plans[0].GoneAt.Equal(missed) || !plans[1].GoneAt.IsZero() {
		t.Fatalf("the plans are %+v, want b_plan.md gone and shop_plan.md there", plans)
	}
	items := byAnchor(t, itemsOf(t, d, p.ID))
	if _, kept := items["one"]; kept {
		t.Error("a section with no task outlived its file")
	}
	if two := items["two"]; !two.GoneAt.Equal(missed) {
		t.Errorf("the section with a task reads %+v, want it gone at %s", two, missed)
	}
	if theirs := plansOf(t, d, gears.ID); len(theirs) != 1 || !theirs[0].GoneAt.IsZero() {
		t.Errorf("the other project's plans are %+v, want its one file untouched", theirs)
	}
	if every := plansOf(t, d, 0); len(every) != 3 {
		t.Errorf("every project together has %d plans, want 3", len(every))
	}

	// The file comes back: it is there again, with its section.
	store(t, d, p.ID, missed.Add(time.Hour), linked, shopPlan())
	if back := plansOf(t, d, p.ID)[0]; back.Path != "b_plan.md" || !back.GoneAt.IsZero() {
		t.Errorf("the file that came back reads %+v", back)
	}

	// A reading that finds no plan file at all leaves only what a task
	// holds on to.
	store(t, d, p.ID, missed.Add(2*time.Hour))
	if left := plansOf(t, d, p.ID); len(left) != 1 || left[0].Path != "b_plan.md" || left[0].GoneAt.IsZero() {
		t.Errorf("after a reading with no file: %+v", left)
	}
}

func TestATaskMadeFromASectionIsStoredWithItsLinkOrNotAtAll(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	store(t, d, p.ID, read, shopPlan())
	items := byAnchor(t, itemsOf(t, d, p.ID))
	phase, intro := items["delivery/phase-1"], items["context"]

	first := taskFrom(t, d, p.ID, phase.ID, "Do phase 1")
	if first.ID == 0 || first.Title != "Do phase 1" || first.ClosedAs != "" || !first.CreatedAt.Equal(typed) {
		t.Errorf("the task made from a section reads %+v", first)
	}
	if err := d.CloseTask(ctx, first.ID, "done", typed.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	second := taskFrom(t, d, p.ID, phase.ID, "Do the rest of phase 1")
	third := taskFrom(t, d, p.ID, intro.ID, "Read the context")
	plain := addTask(t, d, p.ID, "typed by hand")

	if _, err := d.CreateTaskFromPlanItem(ctx, NewTask{ProjectID: p.ID, Title: "From nowhere", CreatedAt: typed}, 999); !errors.Is(err, ErrNotFound) {
		t.Errorf("a task from a section that does not exist: %v, want ErrNotFound", err)
	}
	if open, _ := d.OpenTasks(ctx, p.ID); len(open) != 3 {
		t.Errorf("%d open tasks are stored, want 3: the refused one must leave nothing", len(open))
	}

	origins, err := d.TaskOrigins(ctx, p.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := map[int64]string{}
	for _, origin := range origins {
		got[origin.TaskID] = origin.Plan.Path + "#" + origin.Item.Anchor
	}
	want := map[int64]string{
		first.ID:  "shop_plan.md#delivery/phase-1",
		second.ID: "shop_plan.md#delivery/phase-1",
		third.ID:  "shop_plan.md#context",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the origins are %v, want %v (and none for task %d)", got, want, plain.ID)
	}
	if one, err := d.TaskOrigins(ctx, 0, third.ID); err != nil || len(one) != 1 || one[0].Item.ID != intro.ID || one[0].Plan.Title != "Shop revamp" {
		t.Errorf("the origin of one task: %+v, %v", one, err)
	}
	if none, err := d.TaskOrigins(ctx, 0, plain.ID); err != nil || len(none) != 0 {
		t.Errorf("a task typed by hand has the origins %+v, %v", none, err)
	}
}

// The rule that a section becomes a task once at a time is the core's, and
// the condition is in the statement so that it holds between two programs.
func TestATaskIsMadeFromASectionOnlyWhileItIsFree(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	store(t, d, p.ID, read, shopPlan())
	phase := byAnchor(t, itemsOf(t, d, p.ID))["delivery/phase-1"]
	again := NewTask{ProjectID: p.ID, Title: "Do phase 1 again", CreatedAt: typed}

	first := taskFrom(t, d, p.ID, phase.ID, "Do phase 1")
	if _, err := d.CreateTaskFromPlanItem(ctx, again, phase.ID); !errors.Is(err, ErrPlanItemNotFree) {
		t.Errorf("a second task while the first is open: %v, want ErrPlanItemNotFree", err)
	}

	// A closed task frees the section, however it was closed.
	if err := d.CloseTask(ctx, first.ID, "dropped", typed.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	second := taskFrom(t, d, p.ID, phase.ID, "Do phase 1 after all")

	// A section that left its file makes no task, with or without one open.
	shorter := shopPlan()
	shorter.Items = shorter.Items[:2]
	store(t, d, p.ID, read.Add(time.Hour), shorter)
	if err := d.CloseTask(ctx, second.ID, "done", typed.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := d.CreateTaskFromPlanItem(ctx, again, phase.ID); !errors.Is(err, ErrPlanItemNotFree) {
		t.Errorf("a task from a section that left its file: %v, want ErrPlanItemNotFree", err)
	}

	counts, err := d.CountTasks(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if counts.Open != 0 || counts.Closed["done"]+counts.Closed["dropped"] != 2 {
		t.Errorf("the tasks stored are %+v, want the two that were made and nothing of the refused ones", counts)
	}
}

func TestThePlansOfARemovedProjectGoWithIt(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	store(t, d, p.ID, read, shopPlan())
	item := itemsOf(t, d, p.ID)[0]
	taskFrom(t, d, p.ID, item.ID, "Do it")

	if err := d.DeleteProject(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if plans := plansOf(t, d, 0); len(plans) != 0 {
		t.Errorf("%d plans outlived their project", len(plans))
	}
	if items := itemsOf(t, d, 0); len(items) != 0 {
		t.Errorf("%d sections outlived their project", len(items))
	}
	if origins, _ := d.TaskOrigins(ctx, 0, 0); len(origins) != 0 {
		t.Errorf("%d links outlived their project", len(origins))
	}
}

func TestThePlanPatternsOfAProjectAreStored(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	if p.PlanPatterns == nil || len(p.PlanPatterns) != 0 {
		t.Errorf("a new project has the plan patterns %v, want an empty list", p.PlanPatterns)
	}
	if err := d.SetProjectPlanPatterns(ctx, p.ID, []string{"*_plan.md", "docs/plans/*.md"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := d.Project(ctx, p.ID); !reflect.DeepEqual(got.PlanPatterns, []string{"*_plan.md", "docs/plans/*.md"}) {
		t.Errorf("the patterns read back as %v", got.PlanPatterns)
	}
	if err := d.SetProjectPlanPatterns(ctx, p.ID, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := d.Project(ctx, p.ID); got.PlanPatterns == nil || len(got.PlanPatterns) != 0 {
		t.Errorf("no pattern reads back as %v, want an empty list", got.PlanPatterns)
	}
	if err := d.SetProjectPlanPatterns(ctx, 999, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("the patterns of a project nobody has = %v, want ErrNotFound", err)
	}
}

// A database made by the program before plans existed is brought up to
// date with what it holds kept.
func TestADatabaseFromBeforePlansKeepsItsRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "alamino.sqlite")
	ctx := context.Background()
	old, err := open(path, migrations[:2])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.sql.ExecContext(ctx,
		`INSERT INTO project (name, host, repo, origin, checkout, created_at) VALUES ('widgets', 'github.com', 'acme/widgets', 'o', '/work/widgets', ?)`,
		timeText(registered)); err != nil {
		t.Fatal(err)
	}
	if _, err := old.sql.ExecContext(ctx, `INSERT INTO task (project_id, title, created_at) VALUES (1, 'kept', ?)`, timeText(typed)); err != nil {
		t.Fatal(err)
	}
	old.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer d.Close()
	p, err := d.Project(ctx, 1)
	if err != nil || p.Name != "widgets" || p.PlanPatterns == nil || len(p.PlanPatterns) != 0 {
		t.Errorf("the project reads %+v, %v", p, err)
	}
	if task, err := d.Task(ctx, 1); err != nil || task.Title != "kept" {
		t.Errorf("the task reads %+v, %v", task, err)
	}
	store(t, d, 1, read, shopPlan())
	if items := itemsOf(t, d, 1); len(items) != 3 {
		t.Errorf("%d sections were stored in the updated database, want 3", len(items))
	}
}
