import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { ActsProvider } from "./acts";
import type { Core, Status, Task } from "./core";
import { CoreProvider } from "./CoreContext";
import { TaskPanel } from "./TaskPanel";
import { never, standIn } from "./test/core";

const open: Status = {
  state: "backlog",
  label: "Backlog",
  lane: "backlog",
  steps: [],
  waits: [],
  controls: [
    { action: "done", label: "Done", enabled: true, reason: "" },
    { action: "drop", label: "Drop", enabled: true, reason: "" },
  ],
};

const dropped: Status = {
  state: "dropped",
  label: "Dropped",
  lane: "",
  steps: [],
  waits: [],
  controls: [
    { action: "done", label: "Done", enabled: false, reason: "This task was dropped." },
    { action: "drop", label: "Drop", enabled: false, reason: "This task was dropped." },
  ],
};

function task(changes: Partial<Task> = {}): Task {
  return {
    id: 12,
    project: "shop",
    title: "Show the total in the cart",
    body: "",
    createdAt: "2026-12-16T09:00:00Z",
    closedAt: null,
    from: null,
    card: null,
    status: open,
    ...changes,
  };
}

function renderPanel(
  core: Core,
  onClose: () => void = () => undefined,
  onOpenItem: (item: number) => void = () => undefined,
) {
  return render(
    <CoreProvider core={core}>
      <TaskPanel id={12} onClose={onClose} onOpenItem={onOpenItem} />
    </CoreProvider>,
  );
}

describe("TaskPanel", () => {
  it("says it is reading until the task arrives, and takes the focus", () => {
    renderPanel(standIn({ task: () => never<Task>() }).core);

    expect(screen.getByText("Reading the task…").getAttribute("aria-busy")).toBe("true");
    expect(document.activeElement).toBe(screen.getByRole("complementary"));
  });

  it("asks for the task it was opened on", async () => {
    const read = vi.fn(() => Promise.resolve(task()));
    renderPanel(standIn({ task: read }).core);

    expect(await screen.findByRole("heading", { name: "Show the total in the cart" })).toBeTruthy();
    expect(read).toHaveBeenCalledWith(12);
    expect(screen.getByRole("complementary", { name: "Show the total in the cart" })).toBeTruthy();
  });

  it("shows where the task stands and what was written about it", async () => {
    const body = "It shows the price of each line.\n\tThe total is missing.";
    const from = { plan: "docs/plan.md", itemId: 3, item: "The cart", gone: true };
    renderPanel(
      standIn({ task: () => Promise.resolve(task({ body, from, status: dropped, closedAt: "2026-12-16T10:00:00Z" })) })
        .core,
    );

    await screen.findByRole("heading", { name: "Show the total in the cart" });
    const facts = Object.fromEntries(
      screen.getAllByRole("term").map((term) => [term.textContent, term.nextElementSibling?.textContent]),
    );
    expect(facts).toMatchObject({
      Project: "shop",
      Status: "Dropped",
      From: "docs/plan.md, item 3: The cart (no longer in the file)",
    });
    expect(facts["Added"]).toMatch(/ago$/);
    expect(facts["Closed"]).toMatch(/ago$/);
    expect(screen.getByText((_, element) => element?.className === "panel-body").textContent).toBe(body);
  });

  it("opens the item of a plan the task was made from", async () => {
    const onOpenItem = vi.fn();
    const from = { plan: "docs/plan.md", itemId: 3, item: "The cart", gone: false };
    renderPanel(standIn({ task: () => Promise.resolve(task({ from })) }).core, undefined, onOpenItem);

    fireEvent.click(await screen.findByRole("button", { name: "item 3" }));

    expect(onOpenItem).toHaveBeenCalledWith(3);
  });

  it("says when nothing more was written", async () => {
    renderPanel(standIn({ task: () => Promise.resolve(task()) }).core);

    expect(await screen.findByText("Nothing more was written about this task.")).toBeTruthy();
    expect(screen.queryByText("Closed")).toBeNull();
  });

  it("shows text from outside as it was typed", async () => {
    const markup = `<img src=x onerror="alert(1)"> $(rm -rf ~) \`id\` & "quoted"`;
    const from = { plan: markup, itemId: 1, item: markup, gone: false };
    const { container } = renderPanel(
      standIn({ task: () => Promise.resolve(task({ title: markup, project: markup, body: `${markup}\n${markup}`, from })) })
        .core,
    );

    expect(await screen.findByRole("heading", { name: markup })).toBeTruthy();
    expect(screen.getByText((_, element) => element?.className === "panel-body").textContent).toBe(
      `${markup}\n${markup}`,
    );
    expect(screen.getAllByText(markup).length).toBeGreaterThanOrEqual(2);
    expect(container.querySelector("img")).toBeNull();
  });

  it("draws every control with the reason of a disabled one, and sends nothing when it is pressed", async () => {
    const markTaskDone = vi.fn(() => never<Task>());
    const dropTask = vi.fn(() => never<Task>());
    renderPanel(standIn({ task: () => Promise.resolve(task({ status: dropped })), markTaskDone, dropTask }).core);

    const controls = await screen.findByRole("group", { name: "What can be done with task 12" });
    const buttons = within(controls).getAllByRole("button");
    expect(buttons.map((button) => button.textContent)).toEqual(["Done", "Drop"]);
    // One reason for both is written once, and both point at it.
    expect(screen.getAllByText("This task was dropped.")).toHaveLength(1);
    for (const button of buttons) {
      expect(button.getAttribute("aria-disabled")).toBe("true");
      expect(document.getElementById(button.getAttribute("aria-describedby") ?? "")?.textContent).toBe(
        "This task was dropped.",
      );
      fireEvent.click(button);
    }

    expect(markTaskDone).not.toHaveBeenCalled();
    expect(dropTask).not.toHaveBeenCalled();
  });

  it("draws the Drop of a started task as its status gives it, and drops it once nothing holds it", async () => {
    const turnRuns =
      "A turn of this task is running, and closing the task would leave the turn with no card: wait for it to end.";
    const byMerge = "A started task is done when its pull request is merged: approve it, or drop the task.";
    const started = (drop: Status["controls"][number]): Status => ({
      state: "working",
      label: "Working",
      lane: "two-pack/coder",
      steps: [],
      waits: [],
      controls: [{ action: "done", label: "Done", enabled: false, reason: byMerge }, drop],
    });
    let current = task({ status: started({ action: "drop", label: "Drop", enabled: false, reason: turnRuns }) });
    const dropTask = vi.fn(() => never<Task>());
    const { unmount } = renderPanel(standIn({ task: () => Promise.resolve(current), dropTask }).core);

    const controls = await screen.findByRole("group", { name: "What can be done with task 12" });
    const drop = within(controls).getByRole("button", { name: "Drop" });
    expect(document.getElementById(drop.getAttribute("aria-describedby") ?? "")?.textContent).toBe(turnRuns);
    expect(screen.getByText(byMerge)).toBeTruthy();
    fireEvent.click(drop);
    expect(dropTask).not.toHaveBeenCalled();
    unmount();

    current = task({ status: started({ action: "drop", label: "Drop", enabled: true, reason: "" }) });
    renderPanel(standIn({ task: () => Promise.resolve(current), dropTask }).core);
    const again = await screen.findByRole("group", { name: "What can be done with task 12" });
    fireEvent.click(within(again).getByRole("button", { name: "Drop" }));
    expect(dropTask).toHaveBeenCalledWith(12);
  });

  it("says a task dropped by the closing of its pull request on GitHub was not merged, and leads to it", async () => {
    const closed: Status = { ...dropped, state: "not-merged", label: "Pull request closed" };
    const pullRequest = vi.fn();
    const ended = task({ status: closed, closedAt: "2026-12-16T10:00:00Z" });
    render(
      <CoreProvider core={standIn({ task: () => Promise.resolve(ended) }).core}>
        <ActsProvider value={{ ask: () => undefined, pullRequest }}>
          <TaskPanel id={12} onClose={() => undefined} onOpenItem={() => undefined} />
        </ActsProvider>
      </CoreProvider>,
    );

    expect(await screen.findByText("Pull request closed")).toBeTruthy();
    expect(screen.getByText(/^Its pull request was closed on GitHub without being merged\./)).toBeTruthy();
    expect(screen.queryByText(/was merged/)).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "See the pull request" }));
    expect(pullRequest).toHaveBeenCalledWith(12);
  });

  it("does what an enabled control says, and shows the task as it then stands", async () => {
    let current = task();
    const dropTask = vi.fn((id: number) => {
      current = task({ id, status: dropped, closedAt: "2026-12-16T10:00:00Z" });
      return Promise.resolve(current);
    });
    renderPanel(standIn({ task: () => Promise.resolve(current), dropTask }).core);

    const drop = await screen.findByRole("button", { name: "Drop" });
    expect(drop.getAttribute("aria-disabled")).toBeNull();
    await act(async () => {
      fireEvent.click(drop);
      await Promise.resolve();
    });

    expect(dropTask).toHaveBeenCalledWith(12);
    expect(await screen.findByText("This task was dropped.")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Drop" }).getAttribute("aria-disabled")).toBe("true");
  });

  it("sends an action once while it is under way", async () => {
    const markTaskDone = vi.fn(() => never<Task>());
    renderPanel(standIn({ task: () => Promise.resolve(task()), markTaskDone }).core);

    const done = await screen.findByRole("button", { name: "Done" });
    fireEvent.click(done);
    fireEvent.click(done);
    fireEvent.click(screen.getByRole("button", { name: "Drop" }));

    expect(markTaskDone).toHaveBeenCalledTimes(1);
    expect(done.getAttribute("aria-busy")).toBe("true");
  });

  it("says why the Go side refused what a control asked", async () => {
    const refusal = "Done is not possible for task 12. This task was dropped.";
    renderPanel(
      standIn({ task: () => Promise.resolve(task()), markTaskDone: () => Promise.reject(new Error(refusal)) }).core,
    );

    fireEvent.click(await screen.findByRole("button", { name: "Done" }));

    expect((await screen.findByRole("alert")).textContent).toBe(refusal);
    expect(screen.getByRole("button", { name: "Done" }).getAttribute("aria-busy")).toBeNull();
  });

  it("reads the task again when the data changes", async () => {
    let current = task();
    const side = standIn({ task: () => Promise.resolve(current) });
    renderPanel(side.core);
    await screen.findByRole("heading", { name: "Show the total in the cart" });

    current = task({ title: "Closed by the command", status: dropped });
    await act(async () => {
      side.change();
      await Promise.resolve();
    });

    expect(await screen.findByRole("heading", { name: "Closed by the command" })).toBeTruthy();
  });

  it("closes with its button and with Escape", async () => {
    const onClose = vi.fn();
    renderPanel(standIn({ task: () => Promise.resolve(task()) }).core, onClose);
    await screen.findByRole("heading", { name: "Show the total in the cart" });

    fireEvent.click(screen.getByRole("button", { name: "Close the task" }));
    fireEvent.keyDown(screen.getByRole("button", { name: "Done" }), { key: "Escape" });

    expect(onClose).toHaveBeenCalledTimes(2);
  });

  it("says why the task could not be read, and reads it again when asked", async () => {
    let fail = true;
    renderPanel(
      standIn({
        task: () => (fail ? Promise.reject(new Error("no such task with the number 12")) : Promise.resolve(task())),
      }).core,
    );

    const alert = await screen.findByRole("alert");
    expect(within(alert).getByRole("heading", { name: "The task could not be read" })).toBeTruthy();
    expect(within(alert).getByText("no such task with the number 12")).toBeTruthy();

    fail = false;
    fireEvent.click(within(alert).getByRole("button", { name: "Try again" }));

    expect(await screen.findByRole("heading", { name: "Show the total in the cart" })).toBeTruthy();
  });
});
