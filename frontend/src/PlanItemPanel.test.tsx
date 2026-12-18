import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import type { Core, Plan, PlanItem, Task } from "./core";
import { CoreProvider } from "./CoreContext";
import { PlanItemPanel } from "./PlanItemPanel";
import { never, standIn } from "./test/core";
import { aMadeTask, anItem, aPlan, taken } from "./test/plans";

const text = "Show the total under the lines.\n\tWith the taxes.";

function planOf(item: PlanItem, parts: Partial<Plan> = {}): Plan {
  return aPlan(1, "shop", "docs/shop_plan.md", [item], { title: "The shop plan", ...parts });
}

function renderPanel(core: Core, onOpenTask: (task: number) => void = () => undefined) {
  return render(
    <CoreProvider core={core}>
      <PlanItemPanel id={2} onClose={() => undefined} onOpenTask={onOpenTask} />
    </CoreProvider>,
  );
}

describe("PlanItemPanel", () => {
  it("says it is reading until the item arrives, and takes the focus", () => {
    renderPanel(standIn({ planItem: () => never<Plan>() }).core);

    expect(screen.getByText("Reading the plan item…").getAttribute("aria-busy")).toBe("true");
    expect(document.activeElement).toBe(screen.getByRole("complementary"));
  });

  it("shows the item as it was last read, inside its plan file", async () => {
    const planItem = vi.fn(() => Promise.resolve(planOf(anItem(2, "The cart", { line: 7, text }))));
    renderPanel(standIn({ planItem }).core);

    expect(await screen.findByRole("heading", { name: "The cart" })).toBeTruthy();
    expect(planItem).toHaveBeenCalledWith(2);
    const facts = Object.fromEntries(
      screen.getAllByRole("term").map((term) => [term.textContent, term.nextElementSibling?.textContent]),
    );
    expect(facts).toMatchObject({
      Project: "shop",
      Plan: "docs/shop_plan.md: The shop plan",
      Line: "7",
      Read: "1 hour ago",
      Tasks: "None made from it yet",
    });
    expect(screen.getByText((_, element) => element?.className === "panel-body").textContent).toBe(text);
    expect(screen.queryByRole("heading", { name: "Not in the checkout" })).toBeNull();
  });

  it("lists the paths the item names that are not in the checkout", async () => {
    const missing = ["docs/cart/total.md", "web/cart.ts"];
    renderPanel(standIn({ planItem: () => Promise.resolve(planOf(anItem(2, "The cart", { missing }))) }).core);

    const section = await screen.findByRole("region", { name: "Not in the checkout" });
    expect(within(section).getAllByRole("listitem").map((item) => item.textContent)).toEqual(missing);
  });

  it("says an item and its file are no longer there, and when nothing is written under it", async () => {
    const item = anItem(2, "The cart", { goneAt: "2026-12-16T10:00:00Z" });
    renderPanel(standIn({ planItem: () => Promise.resolve(planOf(item, { goneAt: "2026-12-16T10:00:00Z" })) }).core);

    expect(await screen.findByText(/^This item is no longer in its plan file\./)).toBeTruthy();
    expect(screen.getByText("(no longer in the checkout)", { exact: false })).toBeTruthy();
    expect(screen.getByText("Nothing is written under this heading.")).toBeTruthy();
  });

  it("makes a task from the item, says so, and shows the item as it then stands", async () => {
    let item = anItem(2, "The cart", { text });
    const addTaskFromPlanItem = vi.fn((id: number) => {
      const task: Task = aMadeTask(9, item, "docs/shop_plan.md");
      item = anItem(id, "The cart", { text, tasks: [task], controls: [taken(9)] });
      return Promise.resolve(task);
    });
    const onOpenTask = vi.fn();
    renderPanel(standIn({ planItem: () => Promise.resolve(planOf(item)), addTaskFromPlanItem }).core, onOpenTask);

    const controls = await screen.findByRole("group", { name: "What can be done with plan item 2" });
    const add = within(controls).getByRole("button", { name: "Add to backlog" });
    expect(add.getAttribute("aria-disabled")).toBeNull();
    fireEvent.click(add);

    const done = await screen.findByRole("status");
    expect(addTaskFromPlanItem).toHaveBeenCalledWith(2);
    expect(done.textContent).toBe("Added task #9 to the backlog of shop.");
    expect(await screen.findByText("Task 9 was made from this item and is still open.")).toBeTruthy();
    expect(add.getAttribute("aria-disabled")).toBe("true");

    fireEvent.click(within(done).getByRole("button", { name: "task #9" }));
    expect(onOpenTask).toHaveBeenCalledWith(9);
  });

  it("draws a disabled control with its reason, and sends nothing when it is pressed", async () => {
    const addTaskFromPlanItem = vi.fn(() => never<Task>());
    const onOpenTask = vi.fn();
    const item = anItem(2, "The cart", {
      tasks: [aMadeTask(9, anItem(2, "The cart"), "docs/shop_plan.md")],
      controls: [taken(9)],
    });
    renderPanel(standIn({ planItem: () => Promise.resolve(planOf(item)), addTaskFromPlanItem }).core, onOpenTask);

    const add = await screen.findByRole("button", { name: "Add to backlog" });
    expect(add.getAttribute("aria-disabled")).toBe("true");
    expect(document.getElementById(add.getAttribute("aria-describedby") ?? "")?.textContent).toBe(
      "Task 9 was made from this item and is still open.",
    );
    fireEvent.click(add);
    expect(addTaskFromPlanItem).not.toHaveBeenCalled();

    const facts = Object.fromEntries(
      screen.getAllByRole("term").map((term) => [term.textContent, term.nextElementSibling]),
    );
    fireEvent.click(within(facts["Tasks"] as HTMLElement).getByRole("button", { name: "Task #9" }));
    expect(onOpenTask).toHaveBeenCalledWith(9);
  });

  it("shows why the Go side refused to make the task", async () => {
    const addTaskFromPlanItem = vi.fn(() =>
      Promise.reject(new Error("item 2 of docs/shop_plan.md: Task 9 was made from this item and is still open.")),
    );
    renderPanel(
      standIn({ planItem: () => Promise.resolve(planOf(anItem(2, "The cart"))), addTaskFromPlanItem }).core,
    );

    fireEvent.click(await screen.findByRole("button", { name: "Add to backlog" }));

    expect((await screen.findByRole("alert")).textContent).toBe(
      "item 2 of docs/shop_plan.md: Task 9 was made from this item and is still open.",
    );
    expect(screen.queryByRole("status")).toBeNull();
  });

  it("shows text from the plan as it was typed", async () => {
    const markup = `<img src=x onerror="alert(1)"> $(rm -rf ~) \`id\` & "quoted"`;
    const item = anItem(2, markup, { text: `${markup}\n${markup}`, missing: [markup] });
    const { container } = renderPanel(
      standIn({ planItem: () => Promise.resolve(planOf(item, { path: markup, title: markup, project: markup })) })
        .core,
    );

    expect(await screen.findByRole("heading", { name: markup })).toBeTruthy();
    expect(screen.getByText((_, element) => element?.className === "panel-body").textContent).toBe(
      `${markup}\n${markup}`,
    );
    expect(screen.getAllByText(markup).length).toBeGreaterThanOrEqual(3);
    expect(container.querySelector("img")).toBeNull();
  });

  it("reads the item again when the data changes", async () => {
    let title = "The cart";
    const stand = standIn({ planItem: () => Promise.resolve(planOf(anItem(2, title))) });
    renderPanel(stand.core);
    await screen.findByRole("heading", { name: "The cart" });

    title = "The basket";
    act(() => {
      stand.change();
    });

    expect(await screen.findByRole("heading", { name: "The basket" })).toBeTruthy();
  });

  it("says why the item could not be read", async () => {
    renderPanel(standIn({ planItem: () => Promise.reject(new Error("no such plan item with the number 2")) }).core);

    const alert = await screen.findByRole("alert");
    expect(within(alert).getByRole("heading", { name: "The plan item could not be read" })).toBeTruthy();
    expect(alert.textContent).toContain("no such plan item with the number 2");
  });
});
