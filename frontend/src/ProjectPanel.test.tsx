import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import type { Core, Project, Removed, Survey, Task, TaskQuery, TitleConvention } from "./core";
import { CoreProvider } from "./CoreContext";
import { ProjectPanel, share } from "./ProjectPanel";
import { aProject, never, standIn } from "./test/core";

const survey: Survey = {
  version: 1,
  commit: "c0ffee0123456789abcdef",
  files: 40,
  languages: [
    { id: "go", name: "Go", files: 30, bytes: 99_600, tests: 12 },
    { id: "javascript", name: "JavaScript", files: 1, bytes: 400, tests: 0 },
  ],
  folders: [{ name: "<cmd>", files: 4, language: "go" }],
  units: [
    {
      path: "services/api",
      language: "go",
      manifest: "services/api/go.mod",
      frameworks: [
        { id: "gin", name: "Gin", kind: "service" },
        { id: "echo", name: "Echo", kind: "service" },
        { id: "cobra", name: "Cobra", kind: "command-line" },
      ],
      sources: 20,
      tests: 10,
      interface: 2,
    },
  ],
  workflows: [{ path: ".github/workflows/ci.yml", name: "CI $(id)" }],
  notes: [{ path: "package.json", problem: "is not JSON" }],
};

const shop = aProject("shop", { survey, surveyedAt: "2026-12-17T09:00:00Z", mission: "Sell <b>things</b>" });

function openTask(id: number): Task {
  return {
    id,
    project: "shop",
    title: `task ${String(id)}`,
    body: "",
    createdAt: "2026-12-16T09:00:00Z",
    closedAt: null,
    from: null,
    card: null,
    status: { state: "backlog", label: "Backlog", lane: "backlog", controls: [], steps: [], waits: [] },
  };
}

function renderPanel(
  core: Core,
  onClose: () => void = () => undefined,
  onOpenRecipe: (name: string) => void = () => undefined,
) {
  return render(
    <CoreProvider core={core}>
      <ProjectPanel name="shop" onClose={onClose} onOpenRecipe={onOpenRecipe} />
    </CoreProvider>,
  );
}

function section(name: string): HTMLElement {
  return screen.getByRole("region", { name });
}

function findSection(name: string): Promise<HTMLElement> {
  return screen.findByRole("region", { name });
}

describe("ProjectPanel", () => {
  it("says it is reading until the project arrives, and takes the focus", () => {
    renderPanel(standIn({ project: () => never<Project>() }).core);

    expect(screen.getByText("Reading the project…").getAttribute("aria-busy")).toBe("true");
    expect(document.activeElement).toBe(screen.getByRole("complementary"));
  });

  it("asks for the project it was opened on, and says why it could not be read", async () => {
    const project = vi
      .fn<(name: string) => Promise<Project>>()
      .mockRejectedValueOnce(new Error(`no such project named "shop"`))
      .mockResolvedValue(shop);
    renderPanel(standIn({ project }).core);

    expect((await screen.findByRole("alert")).textContent).toContain(`no such project named "shop"`);
    expect(project).toHaveBeenCalledWith("shop");
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByRole("heading", { name: "shop" })).toBeTruthy();
  });

  it("shows where the project comes from, and what was read of it, as typed", async () => {
    renderPanel(standIn({ project: () => Promise.resolve(shop) }).core);

    await screen.findByRole("heading", { name: "shop" });
    const facts = Object.fromEntries(
      screen.getAllByRole("term").map((term) => [term.textContent, term.nextElementSibling?.textContent]),
    );
    expect(facts).toMatchObject({
      Repository: "acme/shop on github.com",
      Origin: "git@github.com:acme/shop.git",
      Checkout: "/work/shop",
      "Default branch": "main",
    });
    expect(facts["Structure"]).toMatch(/^Read .+, at commit c0ffee012345$/);
    expect(within(section("Mission")).getByText("Sell <b>things</b>")).toBeTruthy();

    const structure = section("Structure");
    const languages = within(structure).getByRole("table", { name: "Languages" });
    expect(
      within(languages)
        .getAllByRole("row")
        .slice(1)
        .map((row) => row.textContent),
    ).toEqual(["Go100%3012", "JavaScript<1%10"]);
    expect(structure.textContent).toContain("Go, 20 source files (2 of the interface), 10 test files");
    expect(structure.textContent).toContain("service: Gin, Echo");
    expect(structure.textContent).toContain("command-line: Cobra");
    expect(structure.textContent).toContain("<cmd>4 files");
    expect(structure.textContent).toContain("CI $(id)");
    expect(structure.textContent).toContain("package.jsonis not JSON");
    expect(structure.querySelector("b, cmd")).toBeNull();
    expect(structure.textContent).not.toContain("the top of the repository");
  });

  it("says a unit at the top of the repository is there, rather than a lone dot", async () => {
    const survey = shop.survey;
    if (survey === null) {
      throw new Error("shop has a survey");
    }
    const top = { ...survey, units: survey.units.map((unit) => ({ ...unit, path: "." })) };
    renderPanel(standIn({ project: () => Promise.resolve({ ...shop, survey: top }) }).core);

    await screen.findByRole("heading", { name: "shop" });
    expect(section("Structure").textContent).toContain(".the top of the repositoryGo, 20 source files");
  });

  it("says when the repository has not been read yet", async () => {
    renderPanel(standIn({ project: () => Promise.resolve(aProject("shop", { defaultBranch: "" })) }).core);

    await screen.findByRole("heading", { name: "shop" });
    const facts = Object.fromEntries(
      screen.getAllByRole("term").map((term) => [term.textContent, term.nextElementSibling?.textContent]),
    );
    expect(facts).toMatchObject({ "Default branch": "Not read yet", Structure: "Not read yet" });
    expect(section("Structure").textContent).toContain("Refresh reads it.");
    expect(section("Mission").textContent).toContain("No mission is written for this project.");
  });

  it("refreshes the project, and says it is fetching until it ends", async () => {
    let finish: (project: Project) => void = () => undefined;
    const refreshProject = vi.fn(() => new Promise<Project>((resolve) => (finish = resolve)));
    renderPanel(standIn({ project: () => Promise.resolve(shop), refreshProject }).core);

    fireEvent.click(await screen.findByRole("button", { name: "Refresh" }));
    expect(refreshProject).toHaveBeenCalledWith("shop");
    const busy = screen.getByRole("button", { name: "Fetching…" });
    expect(busy.getAttribute("aria-busy")).toBe("true");
    expect(screen.getByText(/Fetching main from the origin/)).toBeTruthy();
    fireEvent.click(busy);
    expect(refreshProject).toHaveBeenCalledTimes(1);

    await act(async () => {
      finish(shop);
      await Promise.resolve();
    });
    expect(screen.getByRole("button", { name: "Refresh" })).toBeTruthy();
  });

  it("shows why a refresh failed, as text", async () => {
    renderPanel(
      standIn({
        project: () => Promise.resolve(shop),
        refreshProject: () => Promise.reject(new Error("fetch origin: <host> could not be reached")),
      }).core,
    );

    fireEvent.click(await screen.findByRole("button", { name: "Refresh" }));
    expect((await screen.findByRole("alert")).textContent).toBe("fetch origin: <host> could not be reached");
  });

  it("edits the mission in place", async () => {
    const setProjectMission = vi.fn((_: string, mission: string) => Promise.resolve({ ...shop, mission }));
    renderPanel(standIn({ project: () => Promise.resolve(shop), setProjectMission }).core);

    fireEvent.click(await screen.findByRole("button", { name: "Edit the mission" }));
    const field = within(section("Mission")).getByRole("textbox", { name: "Mission" });
    expect((field as HTMLTextAreaElement).value).toBe("Sell <b>things</b>");
    expect(document.activeElement).toBe(field);
    fireEvent.change(field, { target: { value: "Sell $(things)" } });
    fireEvent.click(within(section("Mission")).getByRole("button", { name: "Save" }));

    expect(setProjectMission).toHaveBeenCalledWith("shop", "Sell $(things)");
    expect(await within(section("Mission")).findByRole("button", { name: "Edit the mission" })).toBeTruthy();
  });

  it("ends an edit on Escape without closing the panel, and keeps nothing of it", async () => {
    const onClose = vi.fn();
    const setProjectMission = vi.fn(() => Promise.resolve(shop));
    renderPanel(standIn({ project: () => Promise.resolve(shop), setProjectMission }).core, onClose);

    fireEvent.click(await screen.findByRole("button", { name: "Edit the mission" }));
    const field = screen.getByRole("textbox", { name: "Mission" });
    fireEvent.change(field, { target: { value: "something else" } });
    fireEvent.keyDown(field, { key: "Escape" });

    expect(onClose).not.toHaveBeenCalled();
    expect(setProjectMission).not.toHaveBeenCalled();
    expect(screen.queryByRole("textbox", { name: "Mission" })).toBeNull();
    expect(within(section("Mission")).getByText("Sell <b>things</b>")).toBeTruthy();

    fireEvent.keyDown(screen.getByRole("complementary"), { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("shows why a change was refused, and stays in the edit", async () => {
    renderPanel(
      standIn({
        project: () => Promise.resolve(shop),
        setProjectMission: () => Promise.reject(new Error("the mission is longer than 1000 characters")),
      }).core,
    );

    fireEvent.click(await screen.findByRole("button", { name: "Edit the mission" }));
    fireEvent.click(within(section("Mission")).getByRole("button", { name: "Save" }));

    expect((await screen.findByRole("alert")).textContent).toBe("the mission is longer than 1000 characters");
    expect(screen.getByRole("textbox", { name: "Mission" })).toBeTruthy();
  });

  it("changes the title convention to prefixes, with an area typed and not yet added", async () => {
    const setProjectTitle = vi.fn((_: string, title: TitleConvention) => Promise.resolve({ ...shop, title }));
    renderPanel(standIn({ project: () => Promise.resolve(shop), setProjectTitle }).core);

    fireEvent.click(await screen.findByRole("button", { name: "Edit the title convention" }));
    const titles = section("Pull request titles");
    fireEvent.click(within(titles).getByRole("radio", { name: /An area, then the summary/ }));
    const area = within(titles).getByRole("textbox", { name: "Add an area" });
    fireEvent.change(area, { target: { value: " web " } });
    fireEvent.keyDown(area, { key: "Enter" });
    fireEvent.change(area, { target: { value: "web" } });
    fireEvent.keyDown(area, { key: "Enter" });
    fireEvent.change(area, { target: { value: "api" } });
    fireEvent.click(within(titles).getByRole("button", { name: "Save" }));

    expect(setProjectTitle).toHaveBeenCalledWith("shop", { kind: "prefix", prefixes: ["web", "api"] });
  });

  it("shows the areas of a prefix convention, and goes back to conventional commits with none", async () => {
    const prefixed = { ...shop, title: { kind: "prefix" as const, prefixes: ["web", "api"] } };
    const setProjectTitle = vi.fn((_: string, title: TitleConvention) => Promise.resolve({ ...shop, title }));
    renderPanel(standIn({ project: () => Promise.resolve(prefixed), setProjectTitle }).core);

    const areas = await screen.findByRole("list", { name: "Areas" });
    expect(within(areas).getAllByRole("listitem").map((item) => item.textContent)).toEqual(["web", "api"]);

    fireEvent.click(screen.getByRole("button", { name: "Edit the title convention" }));
    const titles = section("Pull request titles");
    fireEvent.click(within(titles).getByRole("button", { name: "Remove the area web" }));
    expect(within(titles).queryByText("web")).toBeNull();
    fireEvent.click(within(titles).getByRole("radio", { name: /Conventional commits/ }));
    fireEvent.click(within(titles).getByRole("button", { name: "Save" }));

    expect(setProjectTitle).toHaveBeenCalledWith("shop", { kind: "conventional", prefixes: [] });
  });

  it("changes the plan file names, and goes back to the default names", async () => {
    const setProjectPlanPatterns = vi.fn(() => Promise.resolve(shop));
    renderPanel(standIn({ project: () => Promise.resolve(shop), setProjectPlanPatterns }).core);

    const names = await screen.findByRole("list", { name: "Plan file names" });
    expect(within(names).getAllByRole("listitem").map((item) => item.textContent)).toEqual([
      "*_plan.md",
      "*next_step*.md",
    ]);

    fireEvent.click(screen.getByRole("button", { name: "Edit the plan file names" }));
    const plans = section("Plan files");
    fireEvent.click(within(plans).getByRole("button", { name: "Remove the pattern *next_step*.md" }));
    fireEvent.change(within(plans).getByRole("textbox", { name: "Add a pattern" }), {
      target: { value: "docs/plans/*.md" },
    });
    fireEvent.click(within(plans).getByRole("button", { name: "Add" }));
    fireEvent.click(within(plans).getByRole("button", { name: "Save" }));
    expect(setProjectPlanPatterns).toHaveBeenLastCalledWith("shop", ["*_plan.md", "docs/plans/*.md"]);

    fireEvent.click(await screen.findByRole("button", { name: "Edit the plan file names" }));
    fireEvent.click(within(section("Plan files")).getByRole("button", { name: "Use the default names" }));
    expect(setProjectPlanPatterns).toHaveBeenLastCalledWith("shop", []);
  });

  it("goes to the setup recipe of the project", async () => {
    const onOpenRecipe = vi.fn();
    renderPanel(standIn({ project: () => Promise.resolve(shop) }).core, undefined, onOpenRecipe);

    fireEvent.click(await within(await findSection("Setup recipe")).findByRole("button", { name: "Open the recipe" }));
    expect(onOpenRecipe).toHaveBeenCalledWith("shop");
  });

  it("removes a project with open tasks only after saying how many go with it", async () => {
    const tasks = vi.fn<(query: TaskQuery) => Promise<Task[]>>(() => Promise.resolve([openTask(1), openTask(2)]));
    const removeProject = vi.fn(() => Promise.resolve<Removed>({ project: shop, tasks: 3 }));
    renderPanel(standIn({ project: () => Promise.resolve(shop), tasks, removeProject }).core);

    fireEvent.click(await screen.findByRole("button", { name: "Remove the project…" }));
    const confirm = await screen.findByRole("group", { name: "Remove shop" });
    expect(tasks).toHaveBeenCalledWith({ project: "shop", closed: false });
    expect(confirm.textContent).toContain("2 tasks are still open, and they go too.");
    expect(confirm.textContent).toContain("Your checkout at /work/shop is left as it is.");
    expect(removeProject).not.toHaveBeenCalled();

    fireEvent.click(within(confirm).getByRole("button", { name: "Remove it and its 2 open tasks" }));
    expect(removeProject).toHaveBeenCalledWith("shop", true);
    expect(await screen.findByRole("heading", { name: "shop was removed" })).toBeTruthy();
    expect(screen.getByRole("status").textContent).toContain("Its 3 tasks went with it.");
  });

  it("reads nothing while a removal is on its way, and reads again when it is refused", async () => {
    const project = vi.fn(() => Promise.resolve(shop));
    let refuse: (error: Error) => void = () => undefined;
    const stand = standIn({
      project,
      tasks: () => Promise.resolve([]),
      removeProject: () => new Promise<Removed>((_, reject) => (refuse = reject)),
    });
    renderPanel(stand.core);

    fireEvent.click(await screen.findByRole("button", { name: "Remove the project…" }));
    fireEvent.click(within(await screen.findByRole("group", { name: "Remove shop" })).getByRole("button", { name: "Remove it" }));
    const reads = project.mock.calls.length;
    expect(stand.listeners()).toBe(0);
    act(() => {
      stand.change();
    });
    expect(project).toHaveBeenCalledTimes(reads);

    await act(async () => {
      refuse(new Error("a task was added to shop while it was being removed"));
      await Promise.resolve();
    });
    expect((await screen.findByRole("alert")).textContent).toContain("a task was added");
    expect(project.mock.calls.length).toBeGreaterThan(reads);
    expect(screen.getByRole("heading", { name: "shop" })).toBeTruthy();
  });

  it("no longer reads a project once it is removed", async () => {
    const project = vi.fn(() => Promise.resolve(shop));
    const stand = standIn({
      project,
      tasks: () => Promise.resolve([]),
      removeProject: () => Promise.resolve<Removed>({ project: shop, tasks: 0 }),
    });
    renderPanel(stand.core);

    fireEvent.click(await screen.findByRole("button", { name: "Remove the project…" }));
    fireEvent.click(within(await screen.findByRole("group", { name: "Remove shop" })).getByRole("button", { name: "Remove it" }));
    await screen.findByRole("heading", { name: "shop was removed" });
    const reads = project.mock.calls.length;
    act(() => {
      stand.change();
    });
    expect(project).toHaveBeenCalledTimes(reads);
    expect(stand.listeners()).toBe(0);
  });

  it("removes a project with no open task without saying that tasks go, and can be called off", async () => {
    const removeProject = vi.fn(() => Promise.resolve<Removed>({ project: shop, tasks: 0 }));
    const onClose = vi.fn();
    renderPanel(
      standIn({ project: () => Promise.resolve(shop), tasks: () => Promise.resolve([]), removeProject }).core,
      onClose,
    );

    fireEvent.click(await screen.findByRole("button", { name: "Remove the project…" }));
    fireEvent.click(within(await screen.findByRole("group", { name: "Remove shop" })).getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("group", { name: "Remove shop" })).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Remove the project…" }));
    const confirm = await screen.findByRole("group", { name: "Remove shop" });
    expect(confirm.textContent).not.toContain("still open");
    fireEvent.click(within(confirm).getByRole("button", { name: "Remove it" }));
    expect(removeProject).toHaveBeenCalledWith("shop", false);

    fireEvent.click(await screen.findByRole("button", { name: "Close" }));
    expect(onClose).toHaveBeenCalled();
  });

  it("shows why a removal was refused", async () => {
    const reason = "shop has 1 open task, which would be deleted with it";
    renderPanel(
      standIn({
        project: () => Promise.resolve(shop),
        tasks: () => Promise.resolve([]),
        removeProject: () => Promise.reject(new Error(reason)),
      }).core,
    );

    fireEvent.click(await screen.findByRole("button", { name: "Remove the project…" }));
    fireEvent.click(within(await screen.findByRole("group", { name: "Remove shop" })).getByRole("button", { name: "Remove it" }));
    expect((await screen.findByRole("alert")).textContent).toBe(reason);
    expect(screen.getByRole("heading", { name: "shop" })).toBeTruthy();
  });

  it("reads the project again when the data changes", async () => {
    const project = vi
      .fn<(name: string) => Promise<Project>>()
      .mockResolvedValueOnce(shop)
      .mockResolvedValue({ ...shop, mission: "Sell more" });
    const stand = standIn({ project });
    renderPanel(stand.core);

    await screen.findByText("Sell <b>things</b>");
    act(() => {
      stand.change();
    });
    expect(await screen.findByText("Sell more")).toBeTruthy();
  });
});

describe("share", () => {
  it("writes a part of a total as the command does", () => {
    expect(share(0, 100)).toBe("0%");
    expect(share(1, 0)).toBe("0%");
    expect(share(1, 1000)).toBe("<1%");
    expect(share(5, 1000)).toBe("1%");
    expect(share(1, 3)).toBe("33%");
    expect(share(100, 100)).toBe("100%");
  });
});
