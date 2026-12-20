// Every screen of the window in its four states: reading, nothing to show,
// could not be read, and what it read. Each screen's own tests cover what it
// shows in detail; these hold the screens to one way of drawing each state.
import { fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { App } from "./App";
import type { Board, Core, ProjectBoard, ProjectRecipe, Quality, Session, Task, Tools, Wait } from "./core";
import { CoreProvider } from "./CoreContext";
import { aProject, never, standIn } from "./test/core";
import { aMadeTask, anItem, aPlan, aReading } from "./test/plans";

/** What the window says when the data of alamino could not be opened, as cmd/alamino-app words it. */
const startFailure =
  "alamino could not open its data: the database has schema version 9 and this program knows 6: update alamino";

/** A reason of the Go side holding markup, which a screen shows as typed. */
const markupFailure = '<img src=x onerror="alert(1)"> $(touch /tmp/owned)';

const item = anItem(1, "Fix the login redirect");
const task = aMadeTask(2, item, "shop_plan.md");

const shop: ProjectBoard = {
  name: "shop",
  repo: "acme/shop",
  cards: [],
  lanes: [
    { id: "backlog", label: "Backlog", pack: "", tasks: [task], more: 0 },
    { id: "done", label: "Done", pack: "", tasks: [], more: 0 },
  ],
  captured: [],
  capturedMore: 0,
};

/** A question a role asked, holding markup, which the board shows as typed. */
const asked: Wait = { kind: "question", label: "Question", what: "maker asks a question.", text: markupFailure, question: 1 };

/** A started task of web, whose card goes down the pair fixture pack and waits on a question of its first role. */
const started: Task = {
  id: 3,
  project: "web",
  title: "Count to three",
  body: "",
  createdAt: "2026-12-16T09:00:00Z",
  closedAt: null,
  from: null,
  card: null,
  status: {
    state: "waiting",
    label: "Waiting on you",
    lane: "pair/maker",
    controls: [],
    steps: [
      { id: "role/maker", kind: "role", label: "maker", state: "waiting", stateLabel: "Waiting on you", note: "", controls: [] },
      { id: "role/checker", kind: "role", label: "checker", state: "not-reached", stateLabel: "Not reached", note: "", controls: [] },
      { id: "pull-request", kind: "pull-request", label: "Pull request", state: "not-reached", stateLabel: "Not reached", note: "", controls: [] },
      { id: "approve", kind: "approve", label: "Approve", state: "not-reached", stateLabel: "Not reached", note: "", controls: [] },
    ],
    waits: [asked],
  },
};

const web: ProjectBoard = {
  name: "web",
  repo: "acme/web",
  cards: [started],
  lanes: [
    { id: "backlog", label: "Backlog", pack: "", tasks: [], more: 0 },
    { id: "pair/maker", label: "maker", pack: "pair", tasks: [started], more: 0 },
    { id: "pair/checker", label: "checker", pack: "pair", tasks: [], more: 0 },
    { id: "done", label: "Done", pack: "", tasks: [], more: 0 },
  ],
  captured: [],
  capturedMore: 0,
};

const board: Board = {
  attention: [{ project: "web", task: 3, title: "Count to three", wait: asked }],
  projects: [shop, web],
};

const session: Session = {
  id: 1,
  project: "shop",
  agent: "claude",
  sessionId: "s1",
  branch: "cart-total",
  folder: "/work/shop",
  file: "/home/me/.claude/projects/-work-shop/s1.jsonl",
  startedAt: "2026-12-16T10:00:00Z",
  lastActivity: "2026-12-16T11:00:00Z",
};

function aRecipe(project: string): ProjectRecipe {
  return {
    project,
    recipe: { version: 1, folders: [{ path: ".", install: [], test: ["go test ./..."], lint: [] }], copy: [] },
    proposed: true,
    commit: "c0ffee0123456789",
    updatedAt: null,
    notInCheckout: [],
    fingerprint: "0123456789abcdef",
    confirmedAt: null,
    status: {
      state: "unconfirmed",
      label: "Not confirmed",
      checking: "",
      controls: [{ action: "confirm", label: "Confirm", enabled: true, reason: "" }],
    },
    check: null,
  };
}

const tools: Tools = {
  python: { path: "/usr/bin/python3", version: "3.12.4" },
  setUpAt: "2026-12-16T09:00:00Z",
  grammars: ["go", "python"],
  folder: "/home/me/.alamino/tools",
  log: "",
  status: {
    state: "ready",
    label: "Set up",
    missing: [],
    use: "",
    controls: [
      { action: "setup", label: "Set up the tools", enabled: false, reason: "The tools are set up, and nothing is missing." },
      { action: "stop-setup", label: "Stop the setup", enabled: false, reason: "No setup of the tools is running." },
    ],
  },
};

function aQuality(project: string): Quality {
  return {
    project,
    status: {
      use: "",
      measured: "",
      controls: [
        { action: "measure", label: "Measure", enabled: true, reason: "" },
        {
          action: "stop-measurement",
          label: "Stop the measurement",
          enabled: false,
          reason: "No measurement of this project is running.",
        },
      ],
    },
    samples: [],
    log: "",
  };
}

/** A core with two projects, shop holding one task made from an item of its plan, and one session. */
function filled(parts: Partial<Core> = {}): Core {
  const plans = [aPlan(1, "shop", "shop_plan.md", [{ ...item, tasks: [task] }])];
  return standIn({
    board: () => Promise.resolve(board),
    projects: () => Promise.resolve([aProject("shop"), aProject("web", { id: 2 })]),
    tasks: () => Promise.resolve([task]),
    refreshPlans: () => Promise.resolve([aReading("shop", plans), aReading("web", [])]),
    plans: () => Promise.resolve(plans),
    captureSessions: () => Promise.resolve({ since: "2026-12-09T12:00:00Z", found: 1, kept: 1, new: 0, problems: [] }),
    sessions: () => Promise.resolve({ sessions: [session], more: 0 }),
    recipe: (project) => Promise.resolve(aRecipe(project)),
    tools: () => Promise.resolve(tools),
    quality: (project) => Promise.resolve(aQuality(project)),
    ...parts,
  }).core;
}

/** A core whose every read fails with the reason given, as when its data could not be opened. */
function failing(reason: string, parts: Partial<Core> = {}): Core {
  const fail = () => Promise.reject(new Error(reason));
  return standIn({
    board: fail,
    projects: fail,
    tasks: fail,
    refreshPlans: fail,
    plans: fail,
    captureSessions: fail,
    sessions: fail,
    recipe: fail,
    tools: fail,
    quality: fail,
    ...parts,
  }).core;
}

interface ScreenCase {
  /** The name of the screen in the header. */
  name: string;
  /** What it says while it reads. */
  reading: string;
  /** What it says when it could not be read. */
  failed: string;
  /** The first read of the screen, which decides which of the four states it is in. */
  first: "board" | "projects";
  /** Finds what the screen read and drew, once it is filled. */
  shows: () => Promise<unknown>;
}

const screens: ScreenCase[] = [
  {
    name: "Board",
    reading: "Reading the board…",
    failed: "The board could not be read",
    first: "board",
    shows: async () => {
      await screen.findByRole("button", { name: "Fix the login redirect" });
      return screen.findByRole("list", { name: "Steps of task 3" });
    },
  },
  {
    name: "Backlog",
    reading: "Reading the backlog…",
    failed: "The backlog could not be read",
    first: "projects",
    shows: () => screen.findByRole("button", { name: "Fix the login redirect" }),
  },
  {
    name: "Pull requests",
    reading: "Reading the pull requests…",
    failed: "The pull requests could not be read",
    first: "projects",
    shows: () => screen.findByRole("button", { name: "Count to three" }),
  },
  {
    name: "Plans",
    reading: "Reading the plans…",
    failed: "The plans could not be read",
    first: "projects",
    shows: () => screen.findByRole("button", { name: "Fix the login redirect" }),
  },
  {
    name: "Sessions",
    reading: "Reading the sessions…",
    failed: "The sessions could not be read",
    first: "projects",
    shows: () => screen.findByText("cart-total"),
  },
  {
    name: "Recipes",
    reading: "Reading the recipes…",
    failed: "The recipes could not be read",
    first: "projects",
    shows: () => screen.findAllByRole("cell", { name: "Not confirmed" }),
  },
  {
    name: "Quality",
    reading: "Reading the quality…",
    failed: "The quality could not be read",
    first: "projects",
    shows: () => screen.findAllByRole("cell", { name: "Not measured" }),
  },
  {
    name: "Projects",
    reading: "Reading the projects…",
    failed: "The projects could not be read",
    first: "projects",
    shows: () => screen.findByRole("button", { name: "web" }),
  },
];

function renderScreen(core: Core, name: string) {
  const rendered = render(
    <CoreProvider core={core}>
      <App />
    </CoreProvider>,
  );
  fireEvent.click(within(screen.getByRole("navigation", { name: "Screens" })).getByRole("button", { name }));
  return rendered;
}

describe.each(screens)("$name", ({ name, reading, failed, first, shows }) => {
  it("says it is reading, in the middle of the screen, until its first answer comes", () => {
    renderScreen(standIn().core, name);

    const busy = screen.getByText(reading);
    expect(busy.getAttribute("aria-busy")).toBe("true");
    expect(busy.className).toBe("screen-loading");
    expect(screen.queryByRole("heading", { name })).toBeNull();
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("says what to do while no project is registered", async () => {
    const none = standIn({ board: () => Promise.resolve({ attention: [], projects: [] }), projects: () => Promise.resolve([]) });
    renderScreen(none.core, name);

    if (name === "Projects") {
      expect(await screen.findByText("No project is registered yet. Add one above.")).toBeTruthy();
      expect(screen.getByRole("button", { name: "Choose the checkout…" })).toBeTruthy();
    } else {
      expect(await screen.findByRole("heading", { name: "No project yet" })).toBeTruthy();
      expect(screen.getByRole("button", { name: "Add a project" })).toBeTruthy();
    }
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("says why it could not be read, as text, and shows what it read once it is read again", async () => {
    let reads = 0;
    const read = () => (++reads === 1 ? Promise.reject(new Error(markupFailure)) : filled()[first]());
    // The window's own look at the sessions stores, which would read again before the failure is seen.
    const { container } = renderScreen(filled({ [first]: read, captureSessions: never }), name);

    const alert = await screen.findByRole("alert");
    expect(within(alert).getByRole("heading", { name: failed })).toBeTruthy();
    expect(within(alert).getByText(markupFailure)).toBeTruthy();
    expect(container.querySelector("img")).toBeNull();

    fireEvent.click(within(alert).getByRole("button", { name: "Try again" }));

    expect(await shows()).toBeTruthy();
    expect(reads).toBeGreaterThan(1);
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("says why when the data of alamino could not be opened, in place of the screen", async () => {
    renderScreen(failing(startFailure), name);

    const alert = await screen.findByRole("alert");
    expect(within(alert).getByRole("heading", { name: failed })).toBeTruthy();
    expect(within(alert).getByText(startFailure)).toBeTruthy();
    expect(screen.queryByRole("heading", { name })).toBeNull();
    expect(screen.queryByRole("heading", { name: "No project yet" })).toBeNull();
  });

  it("shows what it read under its title, with nothing to say about it", async () => {
    renderScreen(filled(), name);

    expect(await shows()).toBeTruthy();
    expect(screen.getByRole("heading", { name, level: 2 })).toBeTruthy();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.getByRole("main").querySelector("[aria-busy='true']")).toBeNull();
  });
});

describe("A panel", () => {
  it("says why what it was opened on could not be read when the data of alamino could not be opened", async () => {
    const core = filled({ task: () => Promise.reject(new Error(startFailure)) });
    renderScreen(core, "Board");

    fireEvent.click(await screen.findByRole("button", { name: "Fix the login redirect" }));

    const panel = await screen.findByRole("complementary", { name: "The task could not be read" });
    expect(within(panel).getByText(startFailure)).toBeTruthy();
    expect(within(panel).getByRole("button", { name: "Try again" })).toBeTruthy();
  });

  it("says it is reading until its first answer comes", async () => {
    renderScreen(filled({ task: () => never() }), "Board");

    fireEvent.click(await screen.findByRole("button", { name: "Fix the login redirect" }));

    const panel = await screen.findByRole("complementary", { name: "Reading the task…" });
    expect(within(panel).getByText("Reading the task…").getAttribute("aria-busy")).toBe("true");
  });
});
