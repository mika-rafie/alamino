import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import type { Core, Plan, PlanReading, Project } from "./core";
import { CoreProvider } from "./CoreContext";
import { Plans } from "./Plans";
import { aProject, never, standIn } from "./test/core";
import { aMadeTask, anItem, aPlan, aReading } from "./test/plans";

interface Handlers {
  project?: string;
  onProject?: (project: string) => void;
  opened?: number | null;
  onOpen?: (item: number) => void;
  onOpenTask?: (task: number) => void;
  onOpenProject?: (project: string) => void;
}

function renderPlans(core: Core, handlers: Handlers = {}) {
  return render(
    <CoreProvider core={core}>
      <Plans
        project={handlers.project ?? ""}
        onProject={handlers.onProject ?? (() => undefined)}
        opened={handlers.opened ?? null}
        onOpen={handlers.onOpen ?? (() => undefined)}
        onOpenTask={handlers.onOpenTask ?? (() => undefined)}
        onOpenProject={handlers.onOpenProject ?? (() => undefined)}
        onAddProject={() => undefined}
      />
    </CoreProvider>,
  );
}

const cart = anItem(2, "The cart", { level: 2, missing: ["docs/cart/total.md", "web/cart.ts"] });
const total = anItem(3, "The total", { level: 3 });
const shopPlan = aPlan(1, "shop", "docs/shop_plan.md", [anItem(1, "The shop plan", { level: 1 }), cart, total], {
  title: "The shop plan",
});

function onlyShop(parts: Partial<Omit<Core, "onChange">> = {}) {
  return standIn({
    projects: () => Promise.resolve([aProject("shop")]),
    refreshPlans: () => Promise.resolve([aReading("shop", [shopPlan])]),
    ...parts,
  });
}

describe("Plans", () => {
  it("reads the plan files when it opens, and lists each file with its items inside their headings", async () => {
    const refreshPlans = vi.fn(() => Promise.resolve([aReading("shop", [shopPlan])]));
    const plans = vi.fn(() => never<Plan[]>());
    renderPlans(onlyShop({ refreshPlans, plans }).core);

    const file = await screen.findByRole("region", { name: "docs/shop_plan.md" });
    expect(refreshPlans).toHaveBeenCalledWith("");
    expect(refreshPlans).toHaveBeenCalledTimes(1);
    // Reading the files is not repeated on the change it causes: only what was stored is read again.
    expect(plans).toHaveBeenCalledWith("");
    expect(within(file).getByText("The shop plan", { selector: ".plan-file-title" })).toBeTruthy();
    const rows = within(file).getAllByRole("listitem");
    expect(rows.map((row) => row.querySelector(".plan-item-title")?.className)).toEqual([
      "plan-item-title plan-item-depth-0",
      "plan-item-title plan-item-depth-1",
      "plan-item-title plan-item-depth-2",
    ]);
    expect(rows.map((row) => row.querySelector(".plan-item-number")?.textContent)).toEqual(["1", "2", "3"]);
    expect(rows.map((row) => row.querySelector(".plan-item-missing")?.textContent)).toEqual([
      undefined,
      "2 paths missing",
      undefined,
    ]);
  });

  it("says it is reading the files until they are read", async () => {
    renderPlans(onlyShop({ refreshPlans: () => never<PlanReading[]>() }).core);

    expect((await screen.findByText("Reading the plan files…")).getAttribute("aria-busy")).toBe("true");
    const again = screen.getByRole("button", { name: "Reading the files…" });
    expect(again.getAttribute("aria-disabled")).toBe("true");
  });

  it("reads the files again when asked, and only once at a time", async () => {
    let answer: (readings: PlanReading[]) => void = () => undefined;
    const refreshPlans = vi
      .fn<Core["refreshPlans"]>()
      .mockResolvedValueOnce([aReading("shop", [shopPlan])])
      .mockReturnValue(
        new Promise<PlanReading[]>((resolve) => {
          answer = resolve;
        }),
      );
    renderPlans(onlyShop({ refreshPlans, plans: () => never<Plan[]>() }).core);
    await screen.findByRole("region", { name: "docs/shop_plan.md" });

    fireEvent.click(screen.getByRole("button", { name: "Read the files again" }));
    const busy = await screen.findByRole("button", { name: "Reading the files…" });
    fireEvent.click(busy);

    expect(refreshPlans).toHaveBeenCalledTimes(2);
    // What was read stays on the screen while the files are read again.
    expect(screen.getByRole("region", { name: "docs/shop_plan.md" })).toBeTruthy();

    const renamed = aPlan(1, "shop", "docs/shop_plan.md", [anItem(1, "The new plan", { level: 1 })]);
    await act(async () => {
      answer([aReading("shop", [renamed])]);
      await Promise.resolve();
    });
    expect(await screen.findByRole("button", { name: "The new plan" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Read the files again" })).toBeTruthy();
  });

  it("shows what was stored again whenever the data changes", async () => {
    const plans = vi.fn<Core["plans"]>().mockResolvedValue([shopPlan]);
    const stand = onlyShop({ plans });
    renderPlans(stand.core);
    await screen.findByRole("region", { name: "docs/shop_plan.md" });

    const withTask = aPlan(1, "shop", "docs/shop_plan.md", [
      anItem(2, "The cart", { tasks: [aMadeTask(7, cart, "docs/shop_plan.md")] }),
    ]);
    plans.mockResolvedValue([withTask]);
    act(() => {
      stand.change();
    });

    expect(await screen.findByRole("button", { name: "Task 7, Backlog" })).toBeTruthy();
  });

  it("opens an item, and the task made from it", async () => {
    const onOpen = vi.fn();
    const onOpenTask = vi.fn();
    const withTask = aPlan(1, "shop", "docs/shop_plan.md", [
      anItem(2, "The cart", { tasks: [aMadeTask(7, cart, "docs/shop_plan.md")] }),
    ]);
    renderPlans(onlyShop({ refreshPlans: () => Promise.resolve([aReading("shop", [withTask])]) }).core, {
      opened: 2,
      onOpen,
      onOpenTask,
    });

    const item = await screen.findByRole("button", { name: "The cart" });
    expect(item.getAttribute("aria-current")).toBe("true");
    expect(item.closest("li")?.className).toBe("plan-item plan-item-open");
    fireEvent.click(item);
    fireEvent.click(screen.getByRole("button", { name: "Task 7, Backlog" }));

    expect(onOpen).toHaveBeenCalledWith(2);
    expect(onOpenTask).toHaveBeenCalledWith(7);
  });

  it("says which names a plan file goes by when a project has none, and where to change them", async () => {
    const onOpenProject = vi.fn();
    renderPlans(
      onlyShop({
        projects: () => Promise.resolve([aProject("shop", { planPatterns: ["docs/plans/*.md"] })]),
        refreshPlans: () => Promise.resolve([aReading("shop", [], { patterns: ["docs/plans/*.md"] })]),
      }).core,
      { onOpenProject },
    );

    const empty = await screen.findByText(/^No plan file\./);
    expect(empty.textContent).toBe("No plan file. alamino looks for docs/plans/*.md. Change the names");
    fireEvent.click(within(empty).getByRole("button", { name: "Change the names" }));

    expect(onOpenProject).toHaveBeenCalledWith("shop");
  });

  it("says why a checkout could not be read, and shows what was read the time before", async () => {
    const problem = "the checkout of shop cannot be read: open /work/shop: no such file or directory";
    renderPlans(onlyShop({ refreshPlans: () => Promise.resolve([aReading("shop", [shopPlan], { problem })]) }).core);

    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toBe(
      `The plan files were not read: ${problem} What is shown is what was read the last time.`,
    );
    expect(screen.getByRole("region", { name: "docs/shop_plan.md" })).toBeTruthy();
    expect(screen.queryByText(/^No plan file/)).toBeNull();
  });

  it("lists what the reading left out", async () => {
    const notes = [
      { path: "docs/huge_plan.md", problem: "it is too large to be a plan" },
      { path: "vendor", problem: "it is deeper than alamino looks" },
    ];
    renderPlans(onlyShop({ refreshPlans: () => Promise.resolve([aReading("shop", [shopPlan], { notes })]) }).core);

    const summary = await screen.findByText("Left out: 2 files");
    const items = within(summary.closest("details") as HTMLElement).getAllByRole("listitem");
    expect(items.map((item) => item.textContent)).toEqual([
      "docs/huge_plan.md: it is too large to be a plan",
      "vendor: it is deeper than alamino looks",
    ]);
  });

  it("says a plan file or an item is no longer there", async () => {
    const gone = aPlan(
      1,
      "shop",
      "docs/old_plan.md",
      [anItem(4, "The old cart", { goneAt: "2026-12-16T10:00:00Z", tasks: [aMadeTask(7, cart, "docs/old_plan.md")] })],
      { goneAt: "2026-12-16T10:00:00Z" },
    );
    renderPlans(onlyShop({ refreshPlans: () => Promise.resolve([aReading("shop", [gone])]) }).core);

    const file = await screen.findByRole("region", { name: "docs/old_plan.md" });
    expect(within(file).getByText("No longer in the checkout")).toBeTruthy();
    expect(within(file).getByText("No longer in the file")).toBeTruthy();
  });

  it("reads the plans of the project chosen, and of every one when it is gone", async () => {
    const projects = [aProject("shop"), aProject("blog", { id: 2 })];
    const refreshPlans = vi.fn((project: string) =>
      Promise.resolve(
        [aReading("shop", [shopPlan]), aReading("blog", [])].filter((r) => project === "" || r.project === project),
      ),
    );
    const onProject = vi.fn();
    const core = standIn({ projects: () => Promise.resolve(projects), refreshPlans }).core;
    const { rerender } = renderPlans(core, { project: "blog", onProject });

    expect(await screen.findByRole("heading", { name: "blog" })).toBeTruthy();
    expect(refreshPlans).toHaveBeenLastCalledWith("blog");
    expect(screen.queryByRole("heading", { name: "shop" })).toBeNull();
    fireEvent.change(screen.getByRole("combobox", { name: "Project" }), { target: { value: "shop" } });
    expect(onProject).toHaveBeenCalledWith("shop");

    rerender(
      <CoreProvider core={core}>
        <Plans
          project="removed"
          onProject={onProject}
          opened={null}
          onOpen={() => undefined}
          onOpenTask={() => undefined}
          onOpenProject={() => undefined}
          onAddProject={() => undefined}
        />
      </CoreProvider>,
    );
    expect(await screen.findByRole("heading", { name: "shop" })).toBeTruthy();
    expect(refreshPlans).toHaveBeenLastCalledWith("");
  });

  it("shows text from a plan as it was typed", async () => {
    const markup = `<img src=x onerror="alert(1)"> $(rm -rf ~) \`id\` & "quoted"`;
    const plan = aPlan(1, "shop", `${markup}/shop_plan.md`, [anItem(1, markup, { level: 1, missing: [markup] })], {
      title: markup,
    });
    const notes = [{ path: markup, problem: markup }];
    const { container } = renderPlans(
      onlyShop({ refreshPlans: () => Promise.resolve([aReading("shop", [plan], { notes, problem: markup })]) }).core,
    );

    expect(await screen.findByRole("heading", { name: `${markup}/shop_plan.md` })).toBeTruthy();
    expect(screen.getByRole("button", { name: markup })).toBeTruthy();
    expect(screen.getByText(markup, { selector: ".plan-file-title" })).toBeTruthy();
    expect(screen.getByRole("alert").textContent).toContain(markup);
    expect(container.querySelector("img")).toBeNull();
  });

  it("says why the files could not be read, and tries again when asked", async () => {
    const refreshPlans = vi
      .fn<Core["refreshPlans"]>()
      .mockRejectedValueOnce(new Error("the database was written by a newer alamino"))
      .mockResolvedValue([aReading("shop", [shopPlan])]);
    renderPlans(onlyShop({ refreshPlans }).core);

    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("The plan files could not be read: the database was written by a newer alamino");
    fireEvent.click(within(alert).getByRole("button", { name: "Try again" }));

    expect(await screen.findByRole("region", { name: "docs/shop_plan.md" })).toBeTruthy();
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("asks for a project when none is registered", async () => {
    renderPlans(standIn({ projects: () => Promise.resolve([] as Project[]) }).core);

    expect(await screen.findByRole("heading", { name: "No project yet" })).toBeTruthy();
  });
});
