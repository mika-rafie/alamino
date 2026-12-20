import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { App } from "./App";
import type { About, Core, ProjectBoard, ProjectRecipe, Task } from "./core";
import { CoreProvider } from "./CoreContext";
import { aProject, never, standIn } from "./test/core";
import { aMadeTask, anItem, aPlan, aReading, taken } from "./test/plans";

function coreThatAnswers(about: Promise<About>): Core {
  return standIn({ about: () => about }).core;
}

function renderApp(core: Core) {
  return render(
    <CoreProvider core={core}>
      <App />
    </CoreProvider>,
  );
}

describe("App", () => {
  it("shows the build the Go side reports", async () => {
    renderApp(coreThatAnswers(Promise.resolve({ version: "v2.0.0", commit: "abc1234", date: "2026-12-16" })));

    expect(await screen.findByText("Version v2.0.0")).toBeTruthy();
    expect(screen.getByText("commit abc1234")).toBeTruthy();
    expect(screen.getByText("built 2026-12-16")).toBeTruthy();
  });

  it("leaves out what the build does not know", async () => {
    renderApp(coreThatAnswers(Promise.resolve({ version: "dev", commit: "", date: "" })));

    expect(await screen.findByText("Version dev")).toBeTruthy();
    expect(screen.queryByText(/^commit /)).toBeNull();
    expect(screen.queryByText(/^built /)).toBeNull();
  });

  it("says so when the version cannot be read", async () => {
    renderApp(coreThatAnswers(Promise.reject(new Error("the Go side is gone"))));

    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toBe("The version could not be read: the Go side is gone");
  });

  it("shows a version text that holds markup as text", async () => {
    const version = '<img src=x onerror="alert(1)">';
    const { container } = renderApp(coreThatAnswers(Promise.resolve({ version, commit: "", date: "" })));

    expect(await screen.findByText(`Version ${version}`)).toBeTruthy();
    expect(container.querySelector("img")).toBeNull();
  });

  it("links to the source", () => {
    renderApp(coreThatAnswers(never<About>()));

    const link = screen.getByRole("link", { name: "Source" });
    expect(link.getAttribute("href")).toBe("https://github.com/mika-rafie/alamino");
  });

  it("shows the board", async () => {
    renderApp(standIn({ board: () => Promise.resolve({ attention: [], projects: [] }) }).core);

    expect(await screen.findByRole("heading", { name: "No project yet" })).toBeTruthy();
  });

  it("goes from one screen to another", async () => {
    renderApp(
      standIn({
        board: () => Promise.resolve({ attention: [], projects: [] }),
        projects: () => Promise.resolve([aProject("shop")]),
        tasks: () => Promise.resolve([]),
      }).core,
    );
    const screens = screen.getByRole("navigation", { name: "Screens" });
    expect(within(screens).getByRole("button", { name: "Board" }).getAttribute("aria-current")).toBe("page");
    await screen.findByRole("heading", { name: "No project yet" });

    fireEvent.click(within(screens).getByRole("button", { name: "Backlog" }));

    expect(await screen.findByRole("heading", { name: "Backlog" })).toBeTruthy();
    expect(within(screens).getByRole("button", { name: "Backlog" }).getAttribute("aria-current")).toBe("page");
    expect(within(screens).getByRole("button", { name: "Board" }).getAttribute("aria-current")).toBeNull();
  });

  it("opens a task beside the screen, and gives the focus back when it closes", async () => {
    const shop = band("shop", [task(2, "Fix the login redirect")]);
    renderApp(
      standIn({
        board: () => Promise.resolve({ attention: [], projects: [shop] }),
        task: (id) => Promise.resolve(task(id, "Fix the login redirect")),
      }).core,
    );
    const card = await screen.findByRole("button", { name: "Fix the login redirect" });
    card.focus();

    fireEvent.click(card);

    const panel = await screen.findByRole("complementary", { name: "Fix the login redirect" });
    expect(document.activeElement).toBe(panel);
    fireEvent.click(within(panel).getByRole("button", { name: "Close the task" }));

    expect(screen.queryByRole("complementary")).toBeNull();
    expect(document.activeElement).toBe(card);
  });

  it("goes to the projects to add one when none is registered", async () => {
    renderApp(
      standIn({ board: () => Promise.resolve({ attention: [], projects: [] }), projects: () => Promise.resolve([]) }).core,
    );

    fireEvent.click(await screen.findByRole("button", { name: "Add a project" }));

    expect(await screen.findByRole("heading", { name: "Projects" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Choose the checkout…" })).toBeTruthy();
    const screens = screen.getByRole("navigation", { name: "Screens" });
    expect(within(screens).getByRole("button", { name: "Projects" }).getAttribute("aria-current")).toBe("page");
  });

  it("opens a project beside the projects, and one panel at a time", async () => {
    const shop = aProject("shop");
    renderApp(
      standIn({
        board: () => Promise.resolve({ attention: [], projects: [band("shop", [task(2, "Fix the login redirect")])] }),
        task: (id) => Promise.resolve(task(id, "Fix the login redirect")),
        projects: () => Promise.resolve([shop]),
        project: () => Promise.resolve(shop),
      }).core,
    );
    fireEvent.click(await screen.findByRole("button", { name: "Fix the login redirect" }));
    expect(await screen.findByRole("complementary", { name: "Fix the login redirect" })).toBeTruthy();

    fireEvent.click(within(screen.getByRole("navigation", { name: "Screens" })).getByRole("button", { name: "Projects" }));
    const row = await screen.findByRole("button", { name: "shop" });
    row.focus();
    fireEvent.click(row);

    const panel = await screen.findByRole("complementary", { name: "shop" });
    expect(screen.getAllByRole("complementary")).toHaveLength(1);
    expect(row.getAttribute("aria-current")).toBe("true");
    fireEvent.click(within(panel).getByRole("button", { name: "Close the project" }));
    expect(screen.queryByRole("complementary")).toBeNull();
  });

  it("goes from a project to its recipe, and closes the panel", async () => {
    const blog = aProject("blog", { id: 2 });
    const recipe = vi.fn<Core["recipe"]>(() => never<ProjectRecipe>());
    renderApp(
      standIn({
        board: () => Promise.resolve({ attention: [], projects: [] }),
        projects: () => Promise.resolve([aProject("shop"), blog]),
        project: () => Promise.resolve(blog),
        recipe,
      }).core,
    );

    fireEvent.click(within(screen.getByRole("navigation", { name: "Screens" })).getByRole("button", { name: "Projects" }));
    fireEvent.click(await screen.findByRole("button", { name: "blog" }));
    const panel = await screen.findByRole("complementary", { name: "blog" });
    fireEvent.click(within(panel).getByRole("button", { name: "Open the recipe" }));

    expect(await screen.findByRole("heading", { name: "Recipes" })).toBeTruthy();
    const screens = screen.getByRole("navigation", { name: "Screens" });
    expect(within(screens).getByRole("button", { name: "Recipes" }).getAttribute("aria-current")).toBe("page");
    expect(screen.queryByRole("complementary")).toBeNull();
    expect(screen.getByRole<HTMLSelectElement>("combobox", { name: "Project" }).value).toBe("blog");
    // The recipe of the project is read by an effect of the screen, which
    // can run after the screen is drawn on a slow machine.
    await waitFor(() => {
      expect(recipe).toHaveBeenCalledWith("blog");
    });
  });

  it("opens an item of a plan beside the plans, then the task made from it, and the item again from the task", async () => {
    const free = anItem(2, "The cart");
    const made = aMadeTask(9, free, "docs/shop_plan.md");
    const item = anItem(2, "The cart", { tasks: [made], controls: [taken(9)] });
    const plan = aPlan(1, "shop", "docs/shop_plan.md", [item]);
    renderApp(
      standIn({
        board: () => Promise.resolve({ attention: [], projects: [] }),
        projects: () => Promise.resolve([aProject("shop")]),
        refreshPlans: () => Promise.resolve([aReading("shop", [plan])]),
        planItem: () => Promise.resolve(plan),
        task: () => Promise.resolve(made),
      }).core,
    );

    fireEvent.click(within(screen.getByRole("navigation", { name: "Screens" })).getByRole("button", { name: "Plans" }));
    fireEvent.click(await screen.findByRole("button", { name: "The cart" }));
    const itemPanel = await screen.findByRole("complementary", { name: "The cart" });
    expect(within(itemPanel).getByText("Plan item")).toBeTruthy();

    fireEvent.click(within(itemPanel).getByRole("button", { name: "Task #9" }));
    const taskPanel = await screen.findByRole("complementary", { name: "The cart" });
    expect(within(taskPanel).getByText("Task")).toBeTruthy();
    expect(screen.getAllByRole("complementary")).toHaveLength(1);

    fireEvent.click(within(taskPanel).getByRole("button", { name: "item 2" }));
    expect(within(await screen.findByRole("complementary", { name: "The cart" })).getByText("Plan item")).toBeTruthy();
  });

  it("goes to the backlog of a project that has no task, to add one", async () => {
    renderApp(
      standIn({
        board: () => Promise.resolve({ attention: [], projects: [band("shop"), band("blog")] }),
        projects: () =>
Promise.resolve([aProject("shop"), aProject("blog", { id: 2 })]),
        tasks: () => Promise.resolve([]),
      }).core,
    );
    const blog = await screen.findByRole("region", { name: "blog" });

    fireEvent.click(within(blog).getByRole("button", { name: "Add one in the backlog" }));

    const form = await screen.findByRole("form", { name: "Add a task" });
    expect(within(form).getByRole<HTMLSelectElement>("combobox", { name: "For" }).value).toBe("blog");
    expect(screen.getByRole<HTMLSelectElement>("combobox", { name: "Project" }).value).toBe("blog");
  });

  it("looks at the sessions of the agents when it opens, and the board shows what was stored", async () => {
    let shop = band("shop");
    const captureSessions = vi.fn(() => {
      shop = {
        ...band("shop"),
        captured: [
          { branch: "cart", agents: ["claude"], sessions: 1, startedAt: null, lastActivity: "2026-12-16T11:00:00Z", file: "" },
        ],
      };
      return Promise.resolve({ since: "2026-12-09T12:00:00Z", found: 1, kept: 1, new: 1, problems: [] });
    });
    renderApp(standIn({ board: () => Promise.resolve({ attention: [], projects: [shop] }), captureSessions }).core);

    const work = await screen.findByRole("region", { name: "Agent work outside alamino" });
    expect(await within(work).findByText("cart")).toBeTruthy();
    expect(captureSessions).toHaveBeenCalledTimes(1);
  });

  it("goes from the older work of the agents on the board to the sessions of its project", async () => {
    const shop = { ...band("shop"), capturedMore: 3 };
    const sessions = vi.fn(() => Promise.resolve({ sessions: [], more: 0 }));
    renderApp(
      standIn({
        board: () => Promise.resolve({ attention: [], projects: [shop, band("blog")] }),
        projects: () => Promise.resolve([aProject("shop"), aProject("blog", { id: 2 })]),
        sessions,
      }).core,
    );

    fireEvent.click(await screen.findByRole("button", { name: "See the sessions" }));

    expect(await screen.findByRole("heading", { name: "Sessions" })).toBeTruthy();
    expect(screen.getByRole<HTMLSelectElement>("combobox", { name: "Project" }).value).toBe("shop");
    await waitFor(() => {
      expect(sessions).toHaveBeenCalledWith("shop", false);
    });
    const screens = screen.getByRole("navigation", { name: "Screens" });
    expect(within(screens).getByRole("button", { name: "Sessions" }).getAttribute("aria-current")).toBe("page");
  });

  it("refuses to work without a core", () => {
    expect(() => render(<App />)).toThrow("useCore is used outside a CoreProvider");
  });
});

function task(id: number, title: string): Task {
  return {
    id,
    project: "shop",
    title,
    body: "",
    createdAt: "2026-12-16T09:00:00Z",
    closedAt: null,
    from: null,
    card: null,
    status: {
      state: "backlog",
      label: "Backlog",
      lane: "backlog",
      steps: [],
      waits: [],
      controls: [
        { action: "done", label: "Done", enabled: true, reason: "" },
        { action: "drop", label: "Drop", enabled: true, reason: "" },
      ],
    },
  };
}

function band(name: string, backlog: Task[] = []): ProjectBoard {
  return {
    name,
    repo: `acme/${name}`,
    cards: [],
    lanes: [
      { id: "backlog", label: "Backlog", pack: "", tasks: backlog, more: 0 },
      { id: "done", label: "Done", pack: "", tasks: [], more: 0 },
    ],
    captured: [],
    capturedMore: 0,
  };
}
