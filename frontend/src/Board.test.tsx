import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { useState } from "react";
import { describe, expect, it, vi } from "vitest";

import { Board } from "./Board";
import type { Board as BoardData, Core, ProjectBoard, Status, Task } from "./core";
import { CoreProvider } from "./CoreContext";
import { never, standIn } from "./test/core";

interface Around {
  onOpen?: (task: number) => void;
  onAddTask?: (project: string) => void;
  onSessions?: (project: string) => void;
  opened?: number | null;
}

/** The board as the app holds it, with the choice of a project kept. */
function Holder({
  onOpen = () => undefined,
  onAddTask = () => undefined,
  onSessions = () => undefined,
  opened = null,
}: Around) {
  const [project, setProject] = useState("");
  return (
    <Board
      project={project}
      onProject={setProject}
      opened={opened}
      onOpen={onOpen}
      onAddTask={onAddTask}
      onAddProject={() => undefined}
      onSessions={onSessions}
    />
  );
}

function renderBoard(core: Core, around: Around = {}) {
  return render(
    <CoreProvider core={core}>
      <Holder {...around} />
    </CoreProvider>,
  );
}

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

const done: Status = {
  state: "done",
  label: "Done",
  lane: "done",
  steps: [],
  waits: [],
  controls: [
    { action: "done", label: "Done", enabled: false, reason: "This task is already done." },
    { action: "drop", label: "Drop", enabled: false, reason: "This task is already done." },
  ],
};

function task(id: number, title: string, status: Status = open): Task {
  return {
    id,
    project: "shop",
    title,
    body: "",
    createdAt: "2026-12-16T09:00:00Z",
    closedAt: status === open ? null : "2026-12-16T10:00:00Z",
    from: null,
    card: null,
    status,
  };
}

function band(name: string, tasks: { backlog?: Task[]; done?: Task[]; olderDone?: number } = {}): ProjectBoard {
  return {
    name,
    repo: `acme/${name}`,
    cards: [],
    lanes: [
      { id: "backlog", label: "Backlog", pack: "", tasks: tasks.backlog ?? [], more: 0 },
      { id: "done", label: "Done", pack: "", tasks: tasks.done ?? [], more: tasks.olderDone ?? 0 },
    ],
    captured: [],
    capturedMore: 0,
  };
}

function answering(board: BoardData) {
  return standIn({ board: () => Promise.resolve(board) });
}

describe("Board", () => {
  it("says it is reading until the board arrives", () => {
    renderBoard(standIn({ board: () => never<BoardData>() }).core);

    expect(screen.getByText("Reading the board…").getAttribute("aria-busy")).toBe("true");
  });

  it("says how to register a project when there is none", async () => {
    renderBoard(answering({ attention: [], projects: [] }).core);

    expect(await screen.findByRole("heading", { name: "No project yet" })).toBeTruthy();
    expect(screen.getByText("alamino project add")).toBeTruthy();
  });

  it("shows each lane with its tasks", async () => {
    const shop = band("shop", {
      backlog: [task(2, "Fix the login redirect"), task(3, "Show the total in the cart")],
      done: [task(1, "Start the shop", done)],
      olderDone: 4,
    });
    renderBoard(answering({ attention: [], projects: [shop] }).core);

    const project = await screen.findByRole("region", { name: "shop" });
    expect(within(project).getByText("acme/shop")).toBeTruthy();

    const backlog = within(project).getByRole("region", { name: "Backlog" });
    const titles = within(backlog)
      .getAllByRole("listitem")
      .map((card) => within(card).getAllByRole("button")[0]?.textContent);
    expect(titles).toEqual(["Fix the login redirect", "Show the total in the cart"]);
    expect(within(backlog).getByText("#2")).toBeTruthy();

    expect(within(backlog).getByRole("heading").textContent).toBe("Backlog: 2 tasks");

    const doneLane = within(project).getByRole("region", { name: "Done" });
    expect(within(doneLane).getByText("Start the shop")).toBeTruthy();
    const closed = within(doneLane).getByRole("button", { name: "Start the shop" }).nextElementSibling;
    expect(closed?.textContent).toMatch(/^#1closed .+ ago$/);
    expect(closed?.querySelector("time")?.getAttribute("datetime")).toBe("2026-12-16T10:00:00Z");
    expect(within(doneLane).getByText("4 older tasks not shown")).toBeTruthy();
  });

  it("names a status only where the lane does not already say it", async () => {
    const dropped: Status = { ...done, state: "dropped", label: "Dropped", lane: "" };
    renderBoard(answering({ attention: [], projects: [band("shop", { backlog: [task(1, "Open"), task(2, "Gone", dropped)] })] }).core);

    const backlog = await screen.findByRole("region", { name: "Backlog" });
    expect(within(backlog).queryByText("Backlog", { selector: ".card-meta span" })).toBeNull();
    expect(within(backlog).getByText("Dropped")).toBeTruthy();
  });

  it("says how to add a task to a project that has none", async () => {
    renderBoard(answering({ attention: [], projects: [band("shop")] }).core);

    expect(await screen.findByText("alamino task add --project shop")).toBeTruthy();
    expect(screen.queryByRole("region", { name: /^Backlog/ })).toBeNull();
  });

  it("offers to add a task in the backlog of a project that has none", async () => {
    const onAddTask = vi.fn();
    renderBoard(answering({ attention: [], projects: [band("shop")] }).core, { onAddTask });

    fireEvent.click(await screen.findByRole("button", { name: "Add one in the backlog" }));

    expect(onAddTask).toHaveBeenCalledWith("shop");
  });

  it("opens a task from its card, and marks the one that is open", async () => {
    const onOpen = vi.fn();
    renderBoard(answering({ attention: [], projects: [band("shop", { backlog: [task(2, "Fix the login redirect")] })] }).core, {
      onOpen,
      opened: 2,
    });

    const title = await screen.findByRole("button", { name: "Fix the login redirect" });
    expect(title.getAttribute("aria-current")).toBe("true");
    fireEvent.click(title);

    expect(onOpen).toHaveBeenCalledWith(2);
  });

  it("does what an enabled control of a card says", async () => {
    const markTaskDone = vi.fn((id: number) => Promise.resolve({ ...task(id, "Fix the login redirect"), status: done }));
    const dropTask = vi.fn(() => never<Task>());
    const side = standIn({
      board: () => Promise.resolve({ attention: [], projects: [band("shop", { backlog: [task(2, "Fix the login redirect")] })] }),
      markTaskDone,
      dropTask,
    });
    renderBoard(side.core);

    const controls = await screen.findByRole("group", { name: "What can be done with task 2" });
    expect(within(controls).getAllByRole("button").map((b) => b.textContent)).toEqual(["Done", "Drop"]);
    await act(async () => {
      fireEvent.click(within(controls).getByRole("button", { name: "Done" }));
      await Promise.resolve();
    });

    expect(markTaskDone).toHaveBeenCalledWith(2);
    expect(dropTask).not.toHaveBeenCalled();
  });

  it("draws a disabled control with its reason, and sends nothing when it is pressed", async () => {
    const markTaskDone = vi.fn(() => never<Task>());
    const dropTask = vi.fn(() => never<Task>());
    const side = standIn({
      board: () => Promise.resolve({ attention: [], projects: [band("shop", { done: [task(1, "Start the shop", done)] })] }),
      markTaskDone,
      dropTask,
    });
    renderBoard(side.core);

    const controls = await screen.findByRole("group", { name: "What can be done with task 1" });
    for (const name of ["Done", "Drop"]) {
      const control = within(controls).getByRole("button", { name });
      expect(control.getAttribute("aria-disabled")).toBe("true");
      expect(control.getAttribute("title")).toBe("This task is already done.");
      const described = document.getElementById(control.getAttribute("aria-describedby") ?? "");
      expect(described?.textContent).toBe("This task is already done.");
      fireEvent.click(control);
    }

    expect(markTaskDone).not.toHaveBeenCalled();
    expect(dropTask).not.toHaveBeenCalled();
    expect(screen.getByText("This task is already done.").className).toBe("controls-reason");
  });

  it("says why the Go side refused what a control asked", async () => {
    const side = standIn({
      board: () => Promise.resolve({ attention: [], projects: [band("shop", { backlog: [task(2, "Fix the login redirect")] })] }),
      dropTask: () => Promise.reject(new Error("Drop is not possible for task 2. This task is already done.")),
    });
    renderBoard(side.core);

    fireEvent.click(await screen.findByRole("button", { name: "Drop" }));

    expect((await screen.findByRole("alert")).textContent).toBe(
      "Drop is not possible for task 2. This task is already done.",
    );
  });

  it("shows the work of the agents branch by branch", async () => {
    const shop = band("shop");
    shop.captured = [
      {
        branch: "cart",
        agents: ["claude", "copilot"],
        sessions: 2,
        startedAt: null,
        lastActivity: "2026-12-16T10:00:00Z",
        file: "",
      },
      { branch: "", agents: ["claude"], sessions: 1, startedAt: null, lastActivity: "2026-12-15T10:00:00Z", file: "" },
    ];
    shop.capturedMore = 1;
    const onSessions = vi.fn();
    renderBoard(answering({ attention: [], projects: [shop] }).core, { onSessions });

    const work = await screen.findByRole("region", { name: "Agent work outside alamino" });
    const rows = within(work)
      .getAllByRole("row")
      .slice(1)
      .map((row) => within(row).getAllByRole("cell").slice(0, 3).map((cell) => cell.textContent));
    expect(rows).toEqual([
      ["cart", "claude, copilot", "2"],
      ["No branch", "claude", "1"],
    ]);
    expect(within(work).getByText(/^1 older branch not shown\./)).toBeTruthy();
    const moment = work.querySelector("time");
    expect(moment?.getAttribute("datetime")).toBe("2026-12-16T10:00:00Z");

    fireEvent.click(within(work).getByRole("button", { name: "See the sessions" }));
    expect(onSessions).toHaveBeenCalledWith("shop");
  });

  it("says when no work of the agents was captured", async () => {
    renderBoard(answering({ attention: [], projects: [band("shop")] }).core);

    expect(await screen.findByText(/^None captured\. alamino looks at the sessions/)).toBeTruthy();
    expect(screen.queryByRole("table")).toBeNull();
    expect(screen.queryByRole("button", { name: "See the sessions" })).toBeNull();
  });

  it("shows text from outside as it was typed", async () => {
    const markup = `<img src=x onerror="alert(1)"> $(rm -rf ~) \`id\``;
    const planned = { ...task(1, markup), from: { plan: markup, itemId: 1, item: markup, gone: false } };
    const shop = band(markup, { backlog: [planned] });
    shop.repo = markup;
    shop.captured = [
      { branch: markup, agents: [markup], sessions: 1, startedAt: null, lastActivity: "2026-12-16T10:00:00Z", file: "" },
    ];
    const { container } = renderBoard(answering({ attention: [], projects: [shop] }).core);

    expect(await screen.findByRole("heading", { name: markup })).toBeTruthy();
    expect(screen.getAllByText(markup).length).toBeGreaterThanOrEqual(4);
    expect(screen.getByText(`from ${markup}`)).toBeTruthy();
    expect(container.querySelector("img")).toBeNull();
  });

  it("reads the board again when the data changes", async () => {
    let board: BoardData = { attention: [], projects: [band("shop")] };
    const side = standIn({ board: () => Promise.resolve(board) });
    renderBoard(side.core);
    expect(await screen.findByText("alamino task add --project shop")).toBeTruthy();

    board = { attention: [], projects: [band("shop", { backlog: [task(1, "Added by the command")] })] };
    await act(async () => {
      side.change();
      await Promise.resolve();
    });

    expect(await screen.findByText("Added by the command")).toBeTruthy();
  });

  it("shows only the answer to the last read", async () => {
    const answers: ((board: BoardData) => void)[] = [];
    const side = standIn({
      board: () =>
        new Promise<BoardData>((resolve) => {
          answers.push(resolve);
        }),
    });
    renderBoard(side.core);
    act(() => {
      side.change();
    });
    expect(answers).toHaveLength(2);

    const [first, second] = answers;
    await act(async () => {
      second?.({ attention: [], projects: [band("newer")] });
      await Promise.resolve();
    });
    await act(async () => {
      first?.({ attention: [], projects: [band("older")] });
      await Promise.resolve();
    });

    expect(screen.getByRole("region", { name: "newer" })).toBeTruthy();
    expect(screen.queryByRole("region", { name: "older" })).toBeNull();
  });

  it("stops listening when it is gone", async () => {
    const side = answering({ attention: [], projects: [] });
    const { unmount } = renderBoard(side.core);
    await screen.findByRole("heading", { name: "No project yet" });
    expect(side.listeners()).toBe(1);

    unmount();

    expect(side.listeners()).toBe(0);
  });

  it("says why the board could not be read, and reads it again when asked", async () => {
    let fail = true;
    const side = standIn({
      board: () =>
        fail
          ? Promise.reject(new Error("alamino could not open its data: the database is newer than this program"))
          : Promise.resolve({ attention: [], projects: [] }),
    });
    renderBoard(side.core);

    const alert = await screen.findByRole("alert");
    expect(within(alert).getByRole("heading", { name: "The board could not be read" })).toBeTruthy();
    expect(within(alert).getByText("alamino could not open its data: the database is newer than this program")).toBeTruthy();

    fail = false;
    fireEvent.click(within(alert).getByRole("button", { name: "Try again" }));

    expect(await screen.findByRole("heading", { name: "No project yet" })).toBeTruthy();
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("keeps the board it has when a later read fails", async () => {
    let fail = false;
    const side = standIn({
      board: () => (fail ? Promise.reject(new Error("the disk is gone")) : Promise.resolve({ attention: [], projects: [band("shop")] })),
    });
    renderBoard(side.core);
    await screen.findByRole("region", { name: "shop" });

    fail = true;
    await act(async () => {
      side.change();
      await Promise.resolve();
    });

    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("the disk is gone");
    expect(screen.getByRole("region", { name: "shop" })).toBeTruthy();
  });

  it("shows one project when it is chosen", async () => {
    renderBoard(answering({ attention: [], projects: [band("shop"), band("blog")] }).core);
    await screen.findByRole("region", { name: "shop" });

    fireEvent.change(screen.getByRole("combobox", { name: "Project" }), { target: { value: "blog" } });

    expect(screen.queryByRole("region", { name: "shop" })).toBeNull();
    expect(screen.getByRole("region", { name: "blog" })).toBeTruthy();
  });

  it("offers no choice of project when there is one", async () => {
    renderBoard(answering({ attention: [], projects: [band("shop")] }).core);
    await screen.findByRole("region", { name: "shop" });

    expect(screen.queryByRole("combobox")).toBeNull();
  });
});
