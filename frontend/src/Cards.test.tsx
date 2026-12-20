// The cards of started tasks on the board and in the task panel: the lanes
// of the roles, the line of steps and what waits on the person, all drawn
// from the answer of the Go side. The pack here is the relay fixture pack of
// internal/pack/packtest, whose roles have names no program knows, so the
// window draws a pack it has never seen.
import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { Board } from "./Board";
import type { Attention, Board as BoardData, Control, Core, Lane, ProjectBoard, Status, Step, Task } from "./core";
import { CoreProvider } from "./CoreContext";
import { TaskPanel } from "./TaskPanel";
import { standIn } from "./test/core";

/** The roles of the relay fixture pack, in their order. */
const roles = ["scout", "maker", "Polisher", "warden", "closer"];

/** A question as a role could write it: markup, commands, and lines. */
const question = '<img src=x onerror="alert(1)"> Which <b>total</b>?\n\t$(touch /tmp/owned) `touch owned`';

const taskControls: Control[] = [
  { action: "done", label: "Done", enabled: true, reason: "" },
  { action: "drop", label: "Drop", enabled: true, reason: "" },
];

/**
 * The line of a relay card, as internal/status gives it: the roles before at
 * done, the role at the place given in the state given with a note, and the
 * rest not reached.
 */
function line(at: number, state: Step["state"], stateLabel: string, note: string, controls: Control[] = []): Step[] {
  const all: Step[] = [
    ...roles.map((role) => ({ id: `role/${role}`, kind: "role" as const, label: role })),
    { id: "pull-request", kind: "pull-request" as const, label: "Pull request" },
    { id: "approve", kind: "approve" as const, label: "Approve" },
  ].map((step, i): Step => ({
    ...step,
    state: i < at ? "done" : i === at ? state : "not-reached",
    stateLabel: i < at ? "Done" : i === at ? stateLabel : "Not reached",
    note: i === at ? note : "",
    controls: i === at ? controls : [],
  }));
  return all;
}

function card(id: number, title: string, status: Omit<Status, "controls">): Task {
  return {
    id,
    project: "shop",
    title,
    body: "",
    createdAt: "2026-12-16T09:00:00Z",
    closedAt: null,
    from: null,
    card: null,
    status: { ...status, controls: taskControls },
  };
}

const asking = card(2, "Show the total in the cart", {
  state: "waiting",
  label: "Waiting on you",
  lane: "relay/maker",
  steps: line(1, "waiting", "Waiting on you", "1 question waits for your answer."),
  waits: [{ kind: "question", label: "Question", what: "maker asks a question.", text: question, question: 7 }],
});

/** A step whose control the Go side disabled, with its reason. */
const retry: Control = {
  action: "retry",
  label: "Retry",
  enabled: false,
  reason: "A turn of warden is running in another alamino program.",
};

const failing = card(3, "Fix the login redirect", {
  state: "failed",
  label: "Failed",
  lane: "relay/warden",
  steps: line(3, "failed", "Failed", "The last turn of warden failed: the agent ended with status 2.", [retry]),
  waits: [
    {
      kind: "failed",
      label: "Failed",
      what: "The last turn of warden failed.",
      text: "the agent ended with status 2",
      question: 0,
    },
  ],
});

function lanes(tasks: Task[]): Lane[] {
  return [
    { id: "backlog", label: "Backlog", pack: "", tasks: [], more: 0 },
    ...roles.map((role) => ({
      id: `relay/${role}`,
      label: role,
      pack: "relay",
      tasks: tasks.filter((task) => task.status.lane === `relay/${role}`),
      more: 0,
    })),
    { id: "done", label: "Done", pack: "", tasks: [], more: 0 },
  ];
}

const shop: ProjectBoard = {
  name: "shop",
  repo: "acme/shop",
  cards: [asking, failing],
  lanes: lanes([asking, failing]),
  captured: [],
  capturedMore: 0,
};

function attentionOf(band: ProjectBoard): Attention[] {
  return band.cards.flatMap((task) =>
    task.status.waits.map((wait) => ({ project: band.name, task: task.id, title: task.title, wait })),
  );
}

const board: BoardData = { attention: attentionOf(shop), projects: [shop] };

function renderBoard(core: Core, onOpen: (task: number) => void = () => undefined) {
  return render(
    <CoreProvider core={core}>
      <Board
        project=""
        onProject={() => undefined}
        opened={null}
        onOpen={onOpen}
        onAddTask={() => undefined}
        onAddProject={() => undefined}
        onSessions={() => undefined}
      />
    </CoreProvider>,
  );
}

/**
 * The lane whose name reads as given. The name of a lane is matched on the
 * text of the element that names it, since the accessible name jsdom
 * computes drops the spaces of the parts only a screen reader reads.
 */
function laneNamed(project: HTMLElement, name: string): HTMLElement {
  const lane = within(project)
    .getAllByRole("region")
    .find((region) => document.getElementById(region.getAttribute("aria-labelledby") ?? "")?.textContent === name);
  if (lane === undefined) {
    throw new Error(`no lane is named ${name}`);
  }
  return lane;
}

describe("The cards on the board", () => {
  it("draws a lane per role of the pack, in its order, between the backlog and done", async () => {
    renderBoard(standIn({ board: () => Promise.resolve(board) }).core);

    const project = await screen.findByRole("region", { name: "shop" });
    const names = within(project)
      .getAllByRole("heading", { level: 4 })
      .map((heading) => heading.querySelector("[id]")?.textContent ?? heading.textContent);
    expect(names).toEqual([
      "Cards",
      "Backlog",
      ...roles.map((role) => `${role}, relay`),
      "Done",
      "Agent work outside alamino",
    ]);

    const maker = laneNamed(project, "maker, relay");
    expect(within(maker).getByRole("button", { name: "Show the total in the cart" })).toBeTruthy();
    expect(within(maker).getByText("Waiting on you")).toBeTruthy();
    const warden = laneNamed(project, "warden, relay");
    expect(within(warden).getByRole("button", { name: "Fix the login redirect" })).toBeTruthy();
  });

  it("draws the line of steps of each card as the Go side gives it", async () => {
    renderBoard(standIn({ board: () => Promise.resolve(board) }).core);

    const steps = await screen.findByRole("list", { name: "Steps of task 2" });
    const items = within(steps).getAllByRole("listitem");
    expect(items.map((item) => item.textContent)).toEqual([
      "scout: Done",
      "maker: Waiting on you",
      "Polisher: Not reached",
      "warden: Not reached",
      "closer: Not reached",
      "Pull request: Not reached",
      "Approve: Not reached",
    ]);
    expect(items.map((item) => item.className)).toEqual([
      "step step-done",
      "step step-waiting",
      "step step-not-reached",
      "step step-not-reached",
      "step step-not-reached",
      "step step-not-reached",
      "step step-not-reached",
    ]);
    expect(items.map((item) => item.getAttribute("aria-current"))).toEqual([
      null,
      "step",
      null,
      null,
      null,
      null,
      null,
    ]);
    const cards = screen.getByRole("region", { name: "Cards" });
    expect(within(cards).getByText("1 question waits for your answer.")).toBeTruthy();
    expect(within(cards).getByText("The last turn of warden failed: the agent ended with status 2.")).toBeTruthy();
  });

  it("draws the control of a step disabled with its reason, and sends nothing when it is pressed", async () => {
    const markTaskDone = vi.fn(() => Promise.resolve(failing));
    const dropTask = vi.fn(() => Promise.resolve(failing));
    renderBoard(standIn({ board: () => Promise.resolve(board), markTaskDone, dropTask }).core);

    const controls = await screen.findByRole("group", { name: "What can be done at the step warden" });
    const control = within(controls).getByRole("button", { name: "Retry" });
    expect(control.getAttribute("aria-disabled")).toBe("true");
    expect(control.getAttribute("title")).toBe(retry.reason);
    await act(async () => {
      fireEvent.click(control);
      await Promise.resolve();
    });

    const described = document.getElementById(control.getAttribute("aria-describedby") ?? "");
    expect(described?.textContent).toBe(retry.reason);
    expect(described?.className).toBe("controls-reason");
    expect(screen.queryByRole("alert")).toBeNull();
    expect(markTaskDone).not.toHaveBeenCalled();
    expect(dropTask).not.toHaveBeenCalled();
  });

  it("lists what waits on the person first, with a question shown as typed", async () => {
    const { container } = renderBoard(standIn({ board: () => Promise.resolve(board) }).core);

    const waiting = await screen.findByRole("region", { name: /^Waiting on you/ });
    expect(within(waiting).getByRole("heading").textContent).toBe("Waiting on you: 2");
    const [asked, failed] = within(waiting).getAllByRole("listitem");
    if (asked === undefined || failed === undefined) {
      throw new Error("two entries wait");
    }
    const entries = [asked, failed];
    expect(entries.map((entry) => within(entry).getByRole("button").textContent)).toEqual([
      "Show the total in the cart",
      "Fix the login redirect",
    ]);
    expect(within(asked).getByText("maker asks a question.")).toBeTruthy();
    const typed = within(asked).getByText((_, element) => element?.className === "wait-text");
    expect(typed.textContent).toBe(question);
    expect(typed.children).toHaveLength(0);
    expect(container.querySelector("img")).toBeNull();
    expect(container.querySelector("b")).toBeNull();
    expect(within(failed).getByText("the agent ended with status 2")).toBeTruthy();

    // It comes before the bands of the projects.
    const project = screen.getByRole("region", { name: "shop" });
    expect(waiting.compareDocumentPosition(project) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it("opens the task an entry of what waits is about", async () => {
    const onOpen = vi.fn();
    renderBoard(standIn({ board: () => Promise.resolve(board) }).core, onOpen);

    const waiting = await screen.findByRole("region", { name: /^Waiting on you/ });
    fireEvent.click(within(waiting).getByRole("button", { name: "Fix the login redirect" }));

    expect(onOpen).toHaveBeenCalledWith(3);
  });

  it("says when nothing waits on the person", async () => {
    const calm: BoardData = { attention: [], projects: [{ ...shop, cards: [], lanes: lanes([]) }] };
    renderBoard(standIn({ board: () => Promise.resolve(calm) }).core);

    const waiting = await screen.findByRole("region", { name: "Waiting on you" });
    expect(within(waiting).getByText("Nothing waits on you.")).toBeTruthy();
    expect(screen.queryByRole("region", { name: "Cards" })).toBeNull();
  });
});

describe("The card in the task panel", () => {
  function renderPanel(task: Task) {
    return render(
      <CoreProvider core={standIn({ task: () => Promise.resolve(task) }).core}>
        <TaskPanel id={task.id} onClose={() => undefined} onOpenItem={() => undefined} />
      </CoreProvider>,
    );
  }

  it("shows the steps of its card, a step per row, with what the step says", async () => {
    renderPanel(failing);

    const steps = await screen.findByRole("list", { name: "Steps" });
    const rows = within(steps).getAllByRole("listitem");
    expect(rows.map((row) => row.querySelector(".step-row-head")?.textContent)).toEqual([
      "scoutDone",
      "makerDone",
      "PolisherDone",
      "wardenFailed",
      "closerNot reached",
      "Pull requestNot reached",
      "ApproveNot reached",
    ]);
    const warden = rows[3];
    if (warden === undefined) {
      throw new Error("the line has no fourth step");
    }
    expect(warden.className).toBe("step-row step-failed");
    expect(within(warden).getByText("The last turn of warden failed: the agent ended with status 2.")).toBeTruthy();
    // In the panel every reason is written out.
    expect(within(warden).getByText(retry.reason).className).toBe("controls-reason");
  });

  it("draws a control the step its card is at holds at that step only", async () => {
    // The Go side gives the task's Retry to the step the card is at too.
    renderPanel({ ...failing, status: { ...failing.status, controls: [...taskControls, retry] } });

    const atStep = await screen.findByRole("group", { name: "What can be done at the step warden" });
    expect(within(atStep).getAllByRole("button").map((button) => button.textContent)).toEqual(["Retry"]);
    const ofTask = screen.getByRole("group", { name: "What can be done with task 3" });
    expect(within(ofTask).getAllByRole("button").map((button) => button.textContent)).toEqual(["Done", "Drop"]);
  });

  it("draws Send back and Update from base at the step that holds them, after Approve", async () => {
    const approve: Control = { action: "approve", label: "Approve", enabled: true, reason: "" };
    const sendBack: Control = { action: "send-back", label: "Send back", enabled: true, reason: "" };
    const update: Control = { action: "update-from-base", label: "Update from base", enabled: true, reason: "" };
    renderPanel(
      card(6, "Show the total", {
        state: "in-review",
        label: "In review",
        lane: "done",
        steps: line(roles.length + 1, "current", "In review", "", [approve, sendBack, update]),
        waits: [],
      }),
    );

    const atStep = await screen.findByRole("group", { name: "What can be done at the step Approve" });
    expect(
      within(atStep)
        .getAllByRole("button")
        .map((button) => button.textContent),
    ).toEqual(["Approve", "Send back", "Update from base"]);
    // They are the step's, and not drawn again with the controls of the task.
    expect(screen.getAllByRole("button", { name: "Send back" })).toHaveLength(1);
    expect(screen.getAllByRole("button", { name: "Update from base" })).toHaveLength(1);
  });

  it("shows what of it waits on the person, a question as typed", async () => {
    const { container } = renderPanel(asking);

    const waiting = await screen.findByRole("region", { name: "Waiting on you" });
    expect(within(waiting).getByText("maker asks a question.")).toBeTruthy();
    const typed = within(waiting).getByText((_, element) => element?.className === "wait-text");
    expect(typed.textContent).toBe(question);
    expect(container.querySelector("img")).toBeNull();
  });

  it("shows no steps and nothing waiting for a task that was not started", async () => {
    renderPanel({ ...asking, status: { ...asking.status, state: "backlog", lane: "backlog", steps: [], waits: [] } });

    expect(await screen.findByRole("heading", { name: "Show the total in the cart" })).toBeTruthy();
    expect(screen.queryByRole("list", { name: "Steps" })).toBeNull();
    expect(screen.queryByRole("region", { name: "Waiting on you" })).toBeNull();
  });
});

describe("The source of the window", () => {
  // Every module of the window that is not a test, as text.
  const sources = import.meta.glob<string>(["./**/*.{ts,tsx}", "!./**/*.test.{ts,tsx}", "!./test/**"], {
    query: "?raw",
    import: "default",
    eager: true,
  });

  it("names no role of the pack the board above drew", () => {
    expect(Object.keys(sources)).toContain("./Board.tsx");
    for (const [path, text] of Object.entries(sources)) {
      for (const role of [...roles, "relay"]) {
        expect(new RegExp(`\\b${role}\\b`, "i").test(text), `${path} names ${role}`).toBe(false);
      }
    }
  });
});
