package core

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/mika-rafie/alamino/internal/plan"
	"github.com/mika-rafie/alamino/internal/status"
)

// write writes a file of a checkout that is a plain folder, given by its
// slash path.
func write(t *testing.T, dir, file, content string) {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(file))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

const shopPlanText = `# Shop revamp

Why we do this.

## Context

The cart is slow, see ` + "`web/src/Cart.jsx`" + ` and ` + "`web/src/Old.jsx`" + `.

## Delivery

### Phase 1: the cart

Show the total.
Leave ` + "`api/app/main.py`" + ` alone, and ` + "`application/json`" + ` too.

### Phase 2: the checkout

Later.
`

// planned is a checkout, as a plain folder, with a plan file and the files
// it names, registered as the project shop.
func planned(t *testing.T, c *Core) string {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, "shop_plan.md", shopPlanText)
	write(t, dir, "web/src/Cart.jsx", "export default () => null\n")
	write(t, dir, "api/app/main.py", "print('shop')\n")
	project(t, c, "shop", dir)
	return dir
}

// readPlans reads the plan files of one project, whose checkout is there.
func readPlans(t *testing.T, c *Core, project string) PlanReading {
	t.Helper()
	readings, err := c.RefreshPlans(ctx, project)
	if err != nil {
		t.Fatalf("RefreshPlans: %v", err)
	}
	if len(readings) != 1 || readings[0].Project != project || readings[0].Problem != "" {
		t.Fatalf("the readings are %+v, want the one of %s with no problem", readings, project)
	}
	return readings[0]
}

func itemTitles(p Plan) []string {
	titles := []string{}
	for _, item := range p.Items {
		titles = append(titles, item.Title)
	}
	return titles
}

func itemOf(t *testing.T, plans []Plan, file, anchor string) PlanItem {
	t.Helper()
	for _, p := range plans {
		for _, item := range p.Items {
			if p.Path == file && item.Anchor == anchor {
				return item
			}
		}
	}
	t.Fatalf("no item %s in %s", anchor, file)
	return PlanItem{}
}

func TestThePlanFilesOfACheckoutAreReadIntoTheirItems(t *testing.T) {
	c, _ := newCore(t)
	dir := planned(t, c)
	write(t, dir, "docs/next_steps.md", "No heading here, only a note on `web/src`.\n")
	write(t, dir, "README.md", "# Not a plan\n")

	reading := readPlans(t, c, "shop")
	if len(reading.Notes) != 0 {
		t.Errorf("notes %+v, want none", reading.Notes)
	}
	if len(reading.Plans) != 2 {
		t.Fatalf("%d plans were read, want 2", len(reading.Plans))
	}
	note, shop := reading.Plans[0], reading.Plans[1]

	// A file with no title and no heading goes by its name, as one item.
	if note.Path != "docs/next_steps.md" || note.Title != "next_steps.md" || !reflect.DeepEqual(itemTitles(note), []string{"next_steps.md"}) {
		t.Errorf("the file with no heading reads %+v", note)
	}
	if shop.Path != "shop_plan.md" || shop.Title != "Shop revamp" || shop.Project != "shop" || !shop.ReadAt.Equal(clock) || shop.GoneAt != nil {
		t.Errorf("the plan reads %+v", shop)
	}
	if want := []string{"Context", "Delivery", "Phase 1: the cart", "Phase 2: the checkout"}; !reflect.DeepEqual(itemTitles(shop), want) {
		t.Errorf("the items are %q, want %q", itemTitles(shop), want)
	}

	context := itemOf(t, reading.Plans, "shop_plan.md", "context")
	want := PlanItem{
		ID: context.ID, Anchor: "context", Level: 2, Line: 5, Title: "Context",
		Text:    "The cart is slow, see `web/src/Cart.jsx` and `web/src/Old.jsx`.",
		Missing: []string{"web/src/Old.jsx"}, Tasks: []Task{},
		Controls: []status.Control{{Action: status.AddToBacklog, Label: "Add to backlog", Enabled: true}},
	}
	if !reflect.DeepEqual(context, want) {
		t.Errorf("the item reads\n%+v\nwant\n%+v", context, want)
	}
	// application/json is no path of the project, and is not reported.
	if phase := itemOf(t, reading.Plans, "shop_plan.md", "delivery/phase-1-the-cart"); len(phase.Missing) != 0 || phase.Missing == nil {
		t.Errorf("phase 1 is missing %v, want nothing and never null", phase.Missing)
	}

	// What was stored is what the reading returned.
	stored, err := c.Plans(ctx, "shop")
	if err != nil || !reflect.DeepEqual(stored, reading.Plans) {
		t.Errorf("Plans = %+v, %v, want what RefreshPlans returned", stored, err)
	}
	if every, err := c.Plans(ctx, ""); err != nil || !reflect.DeepEqual(every, reading.Plans) {
		t.Errorf("the plans of every project = %+v, %v", every, err)
	}
}

func TestReadingThePlansLeavesTheCheckoutAsItWas(t *testing.T) {
	c, _ := newCore(t)
	dir := planned(t, c)
	before := snapshot(t, dir)
	readPlans(t, c, "shop")
	sameSnapshot(t, "after reading the plans", before, snapshot(t, dir))
}

func TestAPlanIsReadAgainAfterItWasEdited(t *testing.T) {
	c, _ := newCore(t)
	dir := planned(t, c)
	first := readPlans(t, c, "shop")
	phase := itemOf(t, first.Plans, "shop_plan.md", "delivery/phase-1-the-cart")

	// The plan grows at the top, one item is rewritten, one is removed, and
	// the file it missed is written.
	edited := strings.Replace(shopPlanText, "## Context", "## Background\n\nNew.\n\n## Context", 1)
	edited = strings.Replace(edited, "Show the total.", "Show the total, with tax.", 1)
	edited = edited[:strings.Index(edited, "### Phase 2")]
	write(t, dir, "shop_plan.md", edited)
	write(t, dir, "web/src/Old.jsx", "export default () => null\n")
	later(c, time.Hour)

	second := readPlans(t, c, "shop")
	if want := []string{"Background", "Context", "Delivery", "Phase 1: the cart"}; !reflect.DeepEqual(itemTitles(second.Plans[0]), want) {
		t.Errorf("the items are %q, want %q", itemTitles(second.Plans[0]), want)
	}
	again := itemOf(t, second.Plans, "shop_plan.md", "delivery/phase-1-the-cart")
	if again.ID != phase.ID || !strings.HasPrefix(again.Text, "Show the total, with tax.") {
		t.Errorf("the edited item reads %+v, want the same number %d and the new text", again, phase.ID)
	}
	if context := itemOf(t, second.Plans, "shop_plan.md", "context"); len(context.Missing) != 0 {
		t.Errorf("the path that was written is still missing: %v", context.Missing)
	}
	if !second.Plans[0].ReadAt.Equal(c.now()) {
		t.Errorf("read at %s, want %s", second.Plans[0].ReadAt, c.now())
	}
}

func TestATaskIsMadeFromAnItemOfAPlan(t *testing.T) {
	c, _ := newCore(t)
	planned(t, c)
	reading := readPlans(t, c, "shop")
	phase := itemOf(t, reading.Plans, "shop_plan.md", "delivery/phase-1-the-cart")

	task, err := c.AddTaskFromPlanItem(ctx, phase.ID)
	if err != nil {
		t.Fatalf("AddTaskFromPlanItem: %v", err)
	}
	from := &TaskOrigin{Plan: "shop_plan.md", ItemID: phase.ID, Item: "Phase 1: the cart"}
	want := Task{
		ID: 1, Project: "shop", Title: "Phase 1: the cart",
		Body:      "Show the total.\nLeave `api/app/main.py` alone, and `application/json` too.",
		CreatedAt: clock, From: from, Status: status.Of(status.Facts{}),
	}
	if !reflect.DeepEqual(task, want) {
		t.Errorf("the task reads\n%+v\nwant\n%+v", task, want)
	}
	// Wherever the task is read, it says where it came from.
	listed, _ := c.Tasks(ctx, TaskQuery{})
	board, _ := c.Board(ctx, "shop")
	if len(listed) != 1 || !reflect.DeepEqual(listed[0], want) || !reflect.DeepEqual(board.Projects[0].Lanes[0].Tasks[0], want) {
		t.Errorf("the task in the list is %+v, and on the board %+v", listed, board.Projects[0].Lanes[0].Tasks)
	}

	// The item now shows its task, and a second one is refused while the
	// first is open.
	plans, err := c.Plans(ctx, "shop")
	if err != nil {
		t.Fatal(err)
	}
	item := itemOf(t, plans, "shop_plan.md", "delivery/phase-1-the-cart")
	if !reflect.DeepEqual(item.Tasks, []Task{want}) {
		t.Errorf("the item lists the tasks %+v", item.Tasks)
	}
	disabled := status.Control{Action: status.AddToBacklog, Label: "Add to backlog", Reason: "Task 1 was made from this item and is still open."}
	if !reflect.DeepEqual(item.Controls, []status.Control{disabled}) {
		t.Errorf("the item's controls are %+v", item.Controls)
	}
	_, err = c.AddTaskFromPlanItem(ctx, phase.ID)
	var refusal *Refusal
	if !errors.As(err, &refusal) || refusal.Control != disabled ||
		err.Error() != "Add to backlog is not possible for item "+strconv.FormatInt(phase.ID, 10)+" of shop_plan.md. Task 1 was made from this item and is still open." {
		t.Errorf("a second task from the same item: %v", err)
	}
	if all, _ := c.Tasks(ctx, TaskQuery{Closed: true}); len(all) != 1 {
		t.Errorf("the refusal left %d tasks, want 1", len(all))
	}

	// Once the task is closed, the item can become a task again.
	if _, err := c.MarkTaskDone(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	second, err := c.AddTaskFromPlanItem(ctx, phase.ID)
	if err != nil || second.ID != 2 {
		t.Fatalf("a task from the item after the first was done: %+v, %v", second, err)
	}
	plans, _ = c.Plans(ctx, "shop")
	if item := itemOf(t, plans, "shop_plan.md", "delivery/phase-1-the-cart"); len(item.Tasks) != 2 || item.Tasks[0].ID != 1 || item.Controls[0].Reason != "Task 2 was made from this item and is still open." {
		t.Errorf("the item after two tasks reads %+v", item)
	}

	if _, err := c.AddTaskFromPlanItem(ctx, 999); !errors.Is(err, ErrNoSuchPlanItem) {
		t.Errorf("a task from an item nobody has: %v", err)
	}
}

// A task keeps pointing at the item it was made from after the item left
// the file, and the item says that it is gone.
func TestAnItemThatLeftItsFileIsKeptForItsTask(t *testing.T) {
	c, _ := newCore(t)
	dir := planned(t, c)
	reading := readPlans(t, c, "shop")
	phase := itemOf(t, reading.Plans, "shop_plan.md", "delivery/phase-2-the-checkout")
	task, err := c.AddTaskFromPlanItem(ctx, phase.ID)
	if err != nil {
		t.Fatal(err)
	}

	write(t, dir, "shop_plan.md", shopPlanText[:strings.Index(shopPlanText, "### Phase 2")])
	later(c, time.Hour)
	missed := c.now()
	after := readPlans(t, c, "shop")
	gone := itemOf(t, after.Plans, "shop_plan.md", "delivery/phase-2-the-checkout")
	if gone.ID != phase.ID || gone.GoneAt == nil || !gone.GoneAt.Equal(missed) || gone.Text != "Later." {
		t.Errorf("the item that left reads %+v, want it kept and gone at %s", gone, missed)
	}
	if got := gone.Controls[0]; got.Enabled || got.Reason != "This item is no longer in the plan file." {
		t.Errorf("the control of the gone item is %+v", got)
	}
	read, err := c.Task(ctx, task.ID)
	if err != nil || read.From == nil || !read.From.Gone || read.From.Item != "Phase 2: the checkout" {
		t.Errorf("the task reads %+v, %v, want its origin marked gone", read.From, err)
	}

	// The whole file goes: the plan is kept for the task, and says so.
	if err := os.Remove(filepath.Join(dir, "shop_plan.md")); err != nil {
		t.Fatal(err)
	}
	later(c, time.Hour)
	last := readPlans(t, c, "shop")
	if len(last.Plans) != 1 || last.Plans[0].GoneAt == nil || !reflect.DeepEqual(itemTitles(last.Plans[0]), []string{"Phase 2: the checkout"}) {
		t.Errorf("after the file was removed the plans are %+v", last.Plans)
	}
	if got := last.Plans[0].Items[0].GoneAt; got == nil || !got.Equal(missed) {
		t.Errorf("the item is gone since %v, want %s still", got, missed)
	}
}

func TestALongItemMakesATaskThatSaysWhereTheRestIs(t *testing.T) {
	c, _ := newCore(t)
	dir := t.TempDir()
	line := strings.Repeat("\u00e9", 99) + "\n"
	write(t, dir, "long_plan.md", "# Long\n\n## Everything\n\n"+strings.Repeat(line, 300))
	project(t, c, "shop", dir)
	reading := readPlans(t, c, "shop")
	task, err := c.AddTaskFromPlanItem(ctx, reading.Plans[0].Items[0].ID)
	if err != nil {
		t.Fatalf("AddTaskFromPlanItem: %v", err)
	}
	if n := utf8.RuneCountInString(task.Body); n > maxBodyLength || n < maxBodyLength-200 {
		t.Errorf("the body is %d characters long, want it just under %d", n, maxBodyLength)
	}
	if want := "\n\n(The rest is in long_plan.md, under \"Everything\".)"; !strings.HasSuffix(task.Body, strings.Repeat("\u00e9", 99)+want) {
		t.Errorf("the body ends with %q, want a whole line and then %q", task.Body[len(task.Body)-80:], want)
	}
}

func TestThePatternsOfAProjectDecideWhichFilesArePlans(t *testing.T) {
	c, _ := newCore(t)
	dir := planned(t, c)
	write(t, dir, "docs/plans/alpha.md", "# Alpha\n")
	write(t, dir, "TODO.md", "# Todo\n")

	p, err := c.Project(ctx, "shop")
	if err != nil || !reflect.DeepEqual(p.PlanPatterns, plan.DefaultPatterns()) {
		t.Errorf("a new project looks for %v, %v, want the default names", p.PlanPatterns, err)
	}
	p, err = c.SetProjectPlanPatterns(ctx, "shop", []string{" docs/plans/*.md ", "todo.md"})
	if err != nil || !reflect.DeepEqual(p.PlanPatterns, []string{"docs/plans/*.md", "todo.md"}) {
		t.Fatalf("SetProjectPlanPatterns = %v, %v", p.PlanPatterns, err)
	}
	reading := readPlans(t, c, "shop")
	var files []string
	for _, p := range reading.Plans {
		files = append(files, p.Path)
	}
	if want := []string{"TODO.md", "docs/plans/alpha.md"}; !reflect.DeepEqual(files, want) {
		t.Errorf("the plans are %q, want %q", files, want)
	}

	if _, err := c.SetProjectPlanPatterns(ctx, "shop", []string{"[bad"}); err == nil {
		t.Error("a pattern that is none was stored")
	}
	if kept, _ := c.Project(ctx, "shop"); !reflect.DeepEqual(kept.PlanPatterns, []string{"docs/plans/*.md", "todo.md"}) {
		t.Errorf("the refused patterns changed the project: %v", kept.PlanPatterns)
	}
	// No pattern means the default names again.
	if p, err := c.SetProjectPlanPatterns(ctx, "shop", nil); err != nil || !reflect.DeepEqual(p.PlanPatterns, plan.DefaultPatterns()) {
		t.Errorf("no pattern gives %v, %v, want the default names", p.PlanPatterns, err)
	}
	if _, err := c.SetProjectPlanPatterns(ctx, "nope", nil); !errors.Is(err, ErrNoSuchProject) {
		t.Errorf("the patterns of a project nobody has: %v", err)
	}
}

func TestWhatCannotBeReadIsSaidAndTheRestIsStillRead(t *testing.T) {
	c, _ := newCore(t)
	dir := planned(t, c)
	write(t, dir, "huge_plan.md", strings.Repeat("x", plan.MaxFileSize+1))

	reading := readPlans(t, c, "shop")
	if len(reading.Plans) != 1 || reading.Plans[0].Path != "shop_plan.md" {
		t.Errorf("the plans are %+v, want the one that can be read", reading.Plans)
	}
	if want := []plan.Note{{Path: "huge_plan.md", Problem: "it is larger than 1024 KB, which no plan is"}}; !reflect.DeepEqual(reading.Notes, want) {
		t.Errorf("notes %+v, want %+v", reading.Notes, want)
	}
}

// A link in the checkout must not lead the reading out of it: what a plan
// file is, and whether a path is there, is decided inside the checkout.
func TestALinkOutOfTheCheckoutIsNotFollowed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("making a link needs a privilege on Windows")
	}
	c, _ := newCore(t)
	dir := planned(t, c)
	outside := t.TempDir()
	write(t, outside, "secret_plan.md", "# Secret\n\n## Outside\n")
	write(t, outside, "folder/inner_plan.md", "# Inner\n")
	if err := os.Symlink(filepath.Join(outside, "secret_plan.md"), filepath.Join(dir, "linked_plan.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "folder"), filepath.Join(dir, "linked")); err != nil {
		t.Fatal(err)
	}

	reading := readPlans(t, c, "shop")
	if len(reading.Plans) != 1 || reading.Plans[0].Path != "shop_plan.md" {
		t.Errorf("the plans are %+v, want only the file of the checkout", reading.Plans)
	}
	if want := []plan.Note{{Path: "linked_plan.md", Problem: "it is not a regular file"}}; !reflect.DeepEqual(reading.Notes, want) {
		t.Errorf("notes %+v, want %+v", reading.Notes, want)
	}
}

// A checkout that moved is said for its project, and it costs neither the
// plans of the other projects nor what was read of it before.
func TestACheckoutThatCannotBeReadIsAProblemOfItsReadingOnly(t *testing.T) {
	c, _ := newCore(t)
	planned(t, c)
	moving := filepath.Join(t.TempDir(), "gears")
	write(t, moving, "gears_plan.md", "# Gears\n\n## Teeth\n")
	project(t, c, "gears", moving)

	first, err := c.RefreshPlans(ctx, "")
	if err != nil || len(first) != 2 || first[0].Project != "gears" || first[1].Project != "shop" {
		t.Fatalf("the readings of every project are %+v, %v, want gears and then shop", first, err)
	}
	if first[0].Problem != "" || len(first[0].Plans) != 1 || !reflect.DeepEqual(first[0].Patterns, plan.DefaultPatterns()) {
		t.Errorf("the reading of gears is %+v", first[0])
	}

	if err := os.Rename(moving, moving+"-moved"); err != nil {
		t.Fatal(err)
	}
	later(c, time.Hour)
	second, err := c.RefreshPlans(ctx, "")
	if err != nil || len(second) != 2 {
		t.Fatalf("the readings after a checkout moved are %+v, %v", second, err)
	}
	gears, shop := second[0], second[1]
	if !strings.HasPrefix(gears.Problem, "the checkout of gears cannot be read: ") || !strings.Contains(gears.Problem, "gears") {
		t.Errorf("the problem of gears is %q", gears.Problem)
	}
	if !reflect.DeepEqual(gears.Plans, first[0].Plans) || gears.Notes == nil || len(gears.Notes) != 0 {
		t.Errorf("gears reads %+v, want the plans of the reading before and no note", gears)
	}
	if shop.Problem != "" || len(shop.Plans) != 1 || !shop.Plans[0].ReadAt.Equal(c.now()) {
		t.Errorf("shop reads %+v, want it read again", shop)
	}

	if _, err := c.RefreshPlans(ctx, "nope"); !errors.Is(err, ErrNoSuchProject) {
		t.Errorf("reading the plans of a project nobody has: %v", err)
	}
}

func TestAProjectWithNoPlanFileReadsAsEmptyLists(t *testing.T) {
	c, _ := newCore(t)
	project(t, c, "bare", t.TempDir())
	reading := readPlans(t, c, "bare")
	written, err := json.Marshal(reading)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"project":"bare","patterns":["*_plan.md","*next_step*.md"],"plans":[],"notes":[],"problem":""}`; string(written) != want {
		t.Errorf("the reading is written as\n%s\nwant\n%s", written, want)
	}
	if plans, err := c.Plans(ctx, "bare"); err != nil || plans == nil || len(plans) != 0 {
		t.Errorf("the plans of a project with none = %v, %v, want an empty list", plans, err)
	}
}

func TestAnItemIsShownAloneWithItsPlan(t *testing.T) {
	c, _ := newCore(t)
	planned(t, c)
	reading := readPlans(t, c, "shop")
	context := itemOf(t, reading.Plans, "shop_plan.md", "context")
	p, err := c.PlanItem(ctx, context.ID)
	if err != nil || p.Path != "shop_plan.md" || p.Title != "Shop revamp" || !reflect.DeepEqual(p.Items, []PlanItem{context}) {
		t.Errorf("PlanItem = %+v, %v", p, err)
	}
	if _, err := c.PlanItem(ctx, 999); !errors.Is(err, ErrNoSuchPlanItem) || err.Error() != "no such plan item with the number 999" {
		t.Errorf("an item nobody has: %v", err)
	}
}
