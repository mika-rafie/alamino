package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/core"
)

// markup is text from outside that a window or a shell would obey.
const markup = `<img src=x onerror="alert(1)"> $(rm -rf ~) ` + "`id`"

// shopWithAPlan registers the project shop from a checkout that holds a plan
// file, and returns the folder of the checkout.
func shopWithAPlan(t *testing.T) string {
	t.Helper()
	checkout := shopCheckout(t)
	if err := os.MkdirAll(filepath.Join(checkout, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	plan := "# The shop plan\n\n" +
		"## The cart\n\nShow the total in `docs/cart/total.md`.\n\n" +
		"### " + markup + "\n\n" + markup + "\n\n" +
		"## Pay at the door\n\nTake cash.\n"
	if err := os.WriteFile(filepath.Join(checkout, "docs", "shop_plan.md"), []byte(plan), 0o644); err != nil {
		t.Fatal(err)
	}
	command(t, "project", "add", checkout)
	return checkout
}

// The window reads the plan files as the command does, and gets each item as
// the command shows it, because both call the same functions.
func TestTheWindowGetsThePlansTheCommandPrints(t *testing.T) {
	useHome(t)
	shopWithAPlan(t)
	service := New(Options{Core: openCore(t)})
	ctx := context.Background()

	readings, err := service.RefreshPlans(ctx, "")
	if err != nil {
		t.Fatalf("RefreshPlans: %v", err)
	}
	if len(readings) != 1 || readings[0].Project != "shop" || readings[0].Problem != "" {
		t.Fatalf("RefreshPlans = %+v, want one reading of shop without a problem", readings)
	}
	plans := readings[0].Plans
	if len(plans) != 1 || plans[0].Path != "docs/shop_plan.md" || len(plans[0].Items) != 3 {
		t.Fatalf("the window read %+v, want docs/shop_plan.md with its three sections", plans)
	}
	if got := plans[0].Items[1].Title; got != markup {
		t.Errorf("the title of the second item is %q, want it as typed", got)
	}
	if got := plans[0].Items[0].Missing; !reflect.DeepEqual(got, []string{"docs/cart/total.md"}) {
		t.Errorf("the first item misses %q, want the path it names", got)
	}

	// What the window read is what the command then shows of each item.
	for _, item := range plans[0].Items {
		number := strconv.FormatInt(item.ID, 10)
		alone := plans[0]
		alone.Items = []core.PlanItem{item}
		sameAsPrinted(t, "item "+number+" as the window read it", alone, command(t, "plan", "show", number, "--json"))

		shown, err := service.PlanItem(ctx, item.ID)
		if err != nil {
			t.Fatalf("PlanItem(%s): %v", number, err)
		}
		sameAsPrinted(t, "item "+number, shown, command(t, "plan", "show", number, "--json"))
	}

	// What the command read is what the window then lists, without reading
	// the files itself.
	printed := command(t, "plan", "list", "--json")
	stored, err := service.Plans(ctx, "")
	if err != nil {
		t.Fatalf("Plans: %v", err)
	}
	text, err := json.Marshal(stored)
	if err != nil {
		t.Fatal(err)
	}
	read := asData(t, []byte(printed)).([]any)[0].(map[string]any)["plans"]
	if got := asData(t, text); !reflect.DeepEqual(got, read) {
		t.Fatalf("the window lists\n%s\nwhere the command read\n%s", text, printed)
	}

	only, err := service.Plans(ctx, "shop")
	if err != nil || !reflect.DeepEqual(only, stored) {
		t.Errorf("Plans(shop) = %+v, %v, want the plans of every project, as shop is the only one", only, err)
	}
	if _, err := service.Plans(ctx, "blog"); !errors.Is(err, core.ErrNoSuchProject) {
		t.Errorf("Plans of a project that does not exist returned %v", err)
	}
	if _, err := service.RefreshPlans(ctx, "blog"); !errors.Is(err, core.ErrNoSuchProject) {
		t.Errorf("RefreshPlans of a project that does not exist returned %v", err)
	}
}

// A checkout that cannot be read is told in its reading, which keeps what
// was read before, and is not an error of the call.
func TestTheWindowIsToldOfACheckoutThatCannotBeRead(t *testing.T) {
	useHome(t)
	checkout := shopWithAPlan(t)
	service := New(Options{Core: openCore(t)})
	ctx := context.Background()
	if _, err := service.RefreshPlans(ctx, "shop"); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(checkout); err != nil {
		t.Fatal(err)
	}

	readings, err := service.RefreshPlans(ctx, "shop")
	if err != nil {
		t.Fatalf("RefreshPlans of a checkout that is gone returned %v, want its reading", err)
	}
	if len(readings) != 1 || !strings.Contains(readings[0].Problem, "cannot be read") {
		t.Fatalf("RefreshPlans = %+v, want a reading that says the checkout cannot be read", readings)
	}
	if len(readings[0].Plans) != 1 {
		t.Errorf("the reading holds %d plans, want the one read before", len(readings[0].Plans))
	}
}

// A task made from an item in the window is the task the command shows, and
// the window is refused a second one while the first is open, with the
// reason the command prints.
func TestATaskIsMadeInTheWindowFromAnItemOfAPlan(t *testing.T) {
	useHome(t)
	shopWithAPlan(t)
	service := New(Options{Core: openCore(t)})
	ctx := context.Background()
	readings, err := service.RefreshPlans(ctx, "shop")
	if err != nil {
		t.Fatal(err)
	}
	item := readings[0].Plans[0].Items[1]

	made, err := service.AddTaskFromPlanItem(ctx, item.ID)
	if err != nil {
		t.Fatalf("AddTaskFromPlanItem: %v", err)
	}
	if made.Title != markup || made.Body != markup || made.From == nil || made.From.ItemID != item.ID {
		t.Fatalf("AddTaskFromPlanItem made %+v, want the title and the text of the item, and where it came from", made)
	}
	sameAsPrinted(t, "the task made from the item", made, command(t, "task", "show", strconv.FormatInt(made.ID, 10), "--json"))

	_, err = service.AddTaskFromPlanItem(ctx, item.ID)
	var refusal *core.Refusal
	if !errors.As(err, &refusal) {
		t.Fatalf("a second task from the item returned %v, want a refusal", err)
	}
	if want := "Task " + strconv.FormatInt(made.ID, 10) + " was made from this item and is still open."; !strings.Contains(err.Error(), want) {
		t.Errorf("the second task was refused with %q, which does not give the reason of the status", err)
	}

	// Once the task is closed, the item is free again, as it is for the
	// command.
	command(t, "task", "done", strconv.FormatInt(made.ID, 10))
	again, err := service.AddTaskFromPlanItem(ctx, item.ID)
	if err != nil || again.ID == made.ID {
		t.Fatalf("AddTaskFromPlanItem after the first task was done = %+v, %v", again, err)
	}

	if _, err := service.AddTaskFromPlanItem(ctx, 999); !errors.Is(err, core.ErrNoSuchPlanItem) {
		t.Errorf("AddTaskFromPlanItem of an item that does not exist returned %v", err)
	}
	if _, err := service.PlanItem(ctx, 999); !errors.Is(err, core.ErrNoSuchPlanItem) {
		t.Errorf("PlanItem of an item that does not exist returned %v", err)
	}
}
