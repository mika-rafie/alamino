import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { useState } from "react";
import { describe, expect, it, vi } from "vitest";

import type { CheckedCommand, CheckStep, CopyCandidates, Core, ProjectRecipe, RecipeCheck } from "./core";
import { useChecks } from "./check";
import { CoreProvider } from "./CoreContext";
import { Recipes, took } from "./Recipes";
import { aProject, never, standIn } from "./test/core";

const noCheckRuns = "No check of this recipe is running.";

const notConfirmed: ProjectRecipe["status"] = {
  state: "unconfirmed",
  label: "Not confirmed",
  checking: "",
  controls: [
    { action: "confirm", label: "Confirm", enabled: true, reason: "" },
    {
      action: "check",
      label: "Check",
      enabled: false,
      reason: "This recipe is not confirmed. A shell runs its commands, so you read them and confirm them first.",
    },
    { action: "stop", label: "Stop the check", enabled: false, reason: noCheckRuns },
  ],
};

const confirmedStatus: ProjectRecipe["status"] = {
  state: "confirmed",
  label: "Confirmed",
  checking: "",
  controls: [
    { action: "confirm", label: "Confirm", enabled: false, reason: "This recipe is confirmed as it is." },
    { action: "check", label: "Check", enabled: true, reason: "" },
    { action: "stop", label: "Stop the check", enabled: false, reason: noCheckRuns },
  ],
};

/** The status of a confirmed recipe while this window checks it. */
const checkingHere: ProjectRecipe["status"] = {
  state: "confirmed",
  label: "Confirmed",
  checking: "here",
  controls: [
    { action: "confirm", label: "Confirm", enabled: false, reason: "This recipe is confirmed as it is." },
    { action: "check", label: "Check", enabled: false, reason: "A check of this recipe is running. One check runs at a time." },
    { action: "stop", label: "Stop the check", enabled: true, reason: "" },
  ],
};

/** The status of a confirmed recipe while the alamino command checks it. */
const checkingElsewhere: ProjectRecipe["status"] = {
  state: "confirmed",
  label: "Confirmed",
  checking: "elsewhere",
  controls: [
    { action: "confirm", label: "Confirm", enabled: false, reason: "This recipe is confirmed as it is." },
    {
      action: "check",
      label: "Check",
      enabled: false,
      reason: "A check of this recipe is running in another alamino program. One check runs at a time.",
    },
    {
      action: "stop",
      label: "Stop the check",
      enabled: false,
      reason: "The check of this recipe runs in another alamino program, and only that program can stop it.",
    },
  ],
};

/** The recipe of shop as the Go side sends it: proposed, two folders, nothing confirmed or checked. */
function aRecipe(parts: Partial<ProjectRecipe> = {}): ProjectRecipe {
  return {
    project: "shop",
    recipe: {
      version: 1,
      folders: [
        { path: ".", install: ["go mod download"], test: ["go test ./..."], lint: [] },
        { path: "web", install: ["pnpm install --frozen-lockfile"], test: ["pnpm test"], lint: ["pnpm lint"] },
      ],
      copy: [],
    },
    proposed: true,
    commit: "c0ffee0123456789",
    updatedAt: null,
    notInCheckout: [],
    fingerprint: "0123456789abcdef",
    confirmedAt: null,
    status: notConfirmed,
    check: null,
    ...parts,
  };
}

/** The recipe of shop once the person changed it and confirmed it. */
function yours(parts: Partial<ProjectRecipe> = {}): ProjectRecipe {
  return aRecipe({
    proposed: false,
    commit: "",
    updatedAt: "2026-12-16T09:00:00Z",
    confirmedAt: "2026-12-16T10:00:00Z",
    fingerprint: "fedcba9876543210",
    status: confirmedStatus,
    ...parts,
  });
}

const notice = [
  "Confirming lets alamino run the commands of this recipe with a shell, as you.",
  "A change to the recipe asks for the confirmation again.",
];

/** The recipes screen as the app holds it, with the choice of project and the checks the app keeps. */
function Holder({ start = "" }: { start?: string }) {
  const [project, setProject] = useState(start);
  const checks = useChecks();
  return <Recipes project={project} onProject={setProject} onAddProject={() => undefined} checks={checks} />;
}

function renderRecipes(core: Core, start = "") {
  return render(
    <CoreProvider core={core}>
      <Holder start={start} />
    </CoreProvider>,
  );
}

/** The screen of the one project shop, whose recipe is the one given. */
function shopWith(recipe: ProjectRecipe | (() => Promise<ProjectRecipe>), parts: Partial<Core> = {}) {
  return standIn({
    projects: () => Promise.resolve([aProject("shop")]),
    recipe: typeof recipe === "function" ? recipe : () => Promise.resolve(recipe),
    recipeNotice: () => Promise.resolve(notice),
    ...parts,
  });
}

/** A step of a check of shop, as the Go side tells it: the parts given, and nothing in the others. */
function aStep(kind: CheckStep["kind"], parts: Partial<CheckStep> = {}): CheckStep {
  return { project: "shop", kind, commit: "", log: "", index: 0, command: null, error: "", ...parts };
}

function section(name: string): HTMLElement {
  return screen.getByRole("region", { name });
}

/** The card of a folder of the recipe, found by its name. */
function folderCard(path: string): HTMLElement {
  const name = within(section("Folders"))
    .getAllByRole("heading", { level: 5 })
    .find((heading) => heading.querySelector("code")?.textContent === path);
  const card = name?.closest(".recipe-folder");
  if (!(card instanceof HTMLElement)) {
    throw new Error(`no folder ${path}`);
  }
  return card;
}

/** What each step of a folder runs, as the screen shows it. */
function stepsOf(card: HTMLElement): Record<string, string[]> {
  return Object.fromEntries(
    within(card)
      .getAllByRole("term")
      .map((term) => {
        const commands = term.nextElementSibling?.querySelectorAll("code") ?? [];
        return [
          term.textContent,
          commands.length === 0 ? [term.nextElementSibling?.textContent ?? ""] : [...commands].map((c) => c.textContent),
        ];
      }),
  );
}

describe("Recipes", () => {
  it("lists where the recipe of each project stands, and opens the one chosen", async () => {
    const checked: RecipeCheck = {
      commit: "c0ffee0123456789",
      checkedAt: "2026-12-16T11:00:00Z",
      passed: false,
      commands: [],
      log: "/home/me/.alamino/logs/check-2.log",
    };
    const recipes: Record<string, ProjectRecipe> = {
      shop: aRecipe(),
      blog: yours({ project: "blog", check: checked }),
      cafe: yours({ project: "cafe", check: checked, status: checkingElsewhere }),
    };
    const recipe = vi.fn((project: string) => Promise.resolve(recipes[project] ?? aRecipe()));
    renderRecipes(
      standIn({ projects: () => Promise.resolve([aProject("shop"), aProject("blog"), aProject("cafe")]), recipe }).core,
    );

    const table = await screen.findByRole("table");
    await waitFor(() => {
      expect(within(table).getAllByText("Yours")).toHaveLength(2);
    });
    expect(
      within(table)
        .getAllByRole("row")
        .slice(1)
        .map((row) => within(row).getAllByRole("cell").map((cell) => cell.textContent)),
    ).toEqual([
      ["shop", "Proposed", "Not confirmed", "Not checked"],
      ["blog", "Yours", "Confirmed", "Did not pass, 1 hour ago"],
      ["cafe", "Yours", "Confirmed", "Checking now"],
    ]);

    fireEvent.click(within(table).getByRole("button", { name: "blog" }));
    expect(await screen.findByRole("heading", { name: "The recipe of blog" })).toBeTruthy();
    expect(recipe).toHaveBeenLastCalledWith("blog");
  });

  it("says in the list why the recipe of a project could not be read", async () => {
    renderRecipes(
      standIn({
        projects: () => Promise.resolve([aProject("shop"), aProject("blog")]),
        recipe: (project) =>
          project === "shop"
            ? Promise.resolve(aRecipe())
            : Promise.reject(new Error("the repository of blog has not been read yet: refresh the project")),
      }).core,
    );

    expect(await screen.findByText("Not read: the repository of blog has not been read yet: refresh the project")).toBeTruthy();
  });

  it("shows the recipe of the only project, every command as typed, and runs nothing", async () => {
    const typed = `echo "<img src=x onerror=alert(1)>" && rm -rf ~ $(whoami)`;
    renderRecipes(
      shopWith(
        aRecipe({
          recipe: {
            version: 1,
            folders: [{ path: ".", install: [], test: [typed, typed], lint: ["<b>lint</b>"] }],
            copy: [],
          },
        }),
      ).core,
    );

    expect(await screen.findByRole("heading", { name: "The recipe of shop" })).toBeTruthy();
    expect(screen.getByText("Not confirmed", { selector: ".recipe-state" })).toBeTruthy();
    expect(screen.getByText(/Proposed from commit/).textContent).toBe(
      "Proposed from commit c0ffee012345. You changed nothing, so it follows the repository.",
    );
    expect(stepsOf(folderCard("."))).toEqual({ Install: ["No command"], Test: [typed, typed], Lint: ["<b>lint</b>"] });
    expect(document.querySelector("img, b")).toBeNull();
    expect(screen.getByText("the top of the repository")).toBeTruthy();
  });

  it("says why the recipe could not be read, and reads it again when asked", async () => {
    const recipe = vi
      .fn<() => Promise<ProjectRecipe>>()
      .mockRejectedValueOnce(new Error("the repository of shop has not been read yet: refresh the project"))
      .mockResolvedValue(aRecipe());
    renderRecipes(shopWith(recipe).core);

    expect((await screen.findByRole("alert")).textContent).toContain(
      "The recipe of shop could not be read: the repository of shop has not been read yet: refresh the project",
    );
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByRole("heading", { name: "The recipe of shop" })).toBeTruthy();
  });

  it("changes the commands of a folder, one per line, as alamino recipe set --folder does", async () => {
    const setRecipeFolder = vi.fn<Core["setRecipeFolder"]>(() => Promise.resolve(yours()));
    renderRecipes(shopWith(aRecipe(), { setRecipeFolder }).core);

    fireEvent.click(await screen.findByRole("button", { name: "Edit the commands of web" }));
    const card = folderCard("web");
    expect(within(card).getByText(/A change makes the whole recipe yours/)).toBeTruthy();
    expect(within(card).getByLabelText<HTMLTextAreaElement>("Lint").value).toBe("pnpm lint");
    fireEvent.change(within(card).getByLabelText("Test"), { target: { value: "pnpm test\npnpm test:e2e" } });
    fireEvent.change(within(card).getByLabelText("Lint"), { target: { value: "" } });
    fireEvent.click(within(card).getByRole("button", { name: "Save" }));

    expect(setRecipeFolder).toHaveBeenCalledWith("shop", "web", {
      install: ["pnpm install --frozen-lockfile"],
      test: ["pnpm test", "pnpm test:e2e"],
      lint: [""],
    });
    expect(await within(folderCard("web")).findByRole("button", { name: "Edit the commands of web" })).toBeTruthy();
  });

  it("ends an edit on Escape and sends nothing, and shows why a change was refused", async () => {
    const setRecipeFolder = vi.fn(() =>
      Promise.reject(new Error(`the install commands of web: the command "a" holds a line break: a command is one line`)),
    );
    renderRecipes(shopWith(yours(), { setRecipeFolder }).core);

    fireEvent.click(await screen.findByRole("button", { name: "Edit the commands of web" }));
    expect(within(folderCard("web")).getByText("A change asks for the confirmation again.")).toBeTruthy();
    fireEvent.keyDown(within(folderCard("web")).getByLabelText("Install"), { key: "Escape" });
    expect(within(folderCard("web")).queryByRole("textbox")).toBeNull();
    expect(setRecipeFolder).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: "Edit the commands of web" }));
    fireEvent.click(within(folderCard("web")).getByRole("button", { name: "Save" }));
    expect((await screen.findByRole("alert")).textContent).toBe(
      `the install commands of web: the command "a" holds a line break: a command is one line`,
    );
    expect(within(folderCard("web")).getByLabelText("Install")).toBeTruthy();
  });

  it("adds a folder with its commands", async () => {
    const setRecipeFolder = vi.fn<Core["setRecipeFolder"]>(() => Promise.resolve(yours()));
    renderRecipes(shopWith(aRecipe(), { setRecipeFolder }).core);

    fireEvent.click(await screen.findByRole("button", { name: "Add a folder" }));
    const form = screen.getByLabelText("Folder, from the top of the repository").closest("form");
    if (form === null) {
      throw new Error("no form");
    }
    expect(document.activeElement).toBe(screen.getByLabelText("Folder, from the top of the repository"));
    fireEvent.change(screen.getByLabelText("Folder, from the top of the repository"), { target: { value: "api" } });
    fireEvent.change(within(form).getByLabelText("Test"), { target: { value: "uv run pytest" } });
    fireEvent.click(within(form).getByRole("button", { name: "Add the folder" }));

    expect(setRecipeFolder).toHaveBeenCalledWith("shop", "api", { install: [""], test: ["uv run pytest"], lint: [""] });
    await screen.findByRole("button", { name: "Add a folder" });
  });

  it("takes a folder out only once that is confirmed", async () => {
    const dropRecipeFolder = vi.fn(() => Promise.resolve(yours()));
    renderRecipes(shopWith(aRecipe(), { dropRecipeFolder }).core);

    fireEvent.click(await screen.findByRole("button", { name: "Take web out of the recipe" }));
    fireEvent.click(screen.getByRole("button", { name: "Keep it" }));
    expect(dropRecipeFolder).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: "Take web out of the recipe" }));
    const asked = screen.getByRole("group", { name: "Take web out of the recipe" });
    expect(within(asked).getByText(/Its commands go with it/)).toBeTruthy();
    fireEvent.click(within(asked).getByRole("button", { name: "Take it out" }));
    expect(dropRecipeFolder).toHaveBeenCalledWith("shop", "web");
  });

  it("lists the files it copies, says which are not in the checkout, and stops copying one", async () => {
    const setRecipeCopy = vi.fn(() => Promise.resolve(yours()));
    renderRecipes(
      shopWith(
        yours({ recipe: { ...aRecipe().recipe, copy: [".env", "api/config/roles.py"] }, notInCheckout: ["api/config/roles.py"] }),
        { setRecipeCopy },
      ).core,
    );

    const files = await screen.findByRole("region", { name: "Files copied from your checkout" });
    expect(within(files).getAllByRole("listitem").map((item) => item.textContent)).toEqual([
      ".env",
      "api/config/roles.pyNot in your checkout now",
    ]);
    fireEvent.click(within(files).getByRole("button", { name: "Stop copying .env" }));
    expect(setRecipeCopy).toHaveBeenCalledWith("shop", ["api/config/roles.py"]);
  });

  it("adds a file to copy from those git ignores, or one typed by its exact path", async () => {
    const candidates: CopyCandidates = {
      project: "shop",
      files: [
        { path: ".env", inRecipe: true },
        { path: "api/.env.local", inRecipe: false },
        { path: "web/<b>.env</b>", inRecipe: false },
      ],
      more: 3,
    };
    const setRecipeCopy = vi.fn<Core["setRecipeCopy"]>(() => Promise.resolve(yours()));
    const copyCandidates = vi.fn(() => Promise.resolve(candidates));
    renderRecipes(
      shopWith(yours({ recipe: { ...aRecipe().recipe, copy: [".env"] } }), { setRecipeCopy, copyCandidates }).core,
    );

    fireEvent.click(await screen.findByRole("button", { name: "Add a file" }));
    const picker = screen.getByRole("group", { name: "Add a file to copy" });
    const offered = await within(picker).findByRole("list", { name: "Files git ignores in your checkout" });
    // A file the recipe copies already is not offered again.
    expect(within(offered).getAllByRole("button").map((button) => button.textContent)).toEqual([
      "api/.env.local",
      "web/<b>.env</b>",
    ]);
    expect(within(picker).getByText("3 more files are not listed.")).toBeTruthy();
    expect(copyCandidates).toHaveBeenCalledWith("shop");

    fireEvent.change(within(picker).getByLabelText("Find a file, or type its exact path"), { target: { value: "API" } });
    expect(within(offered).getAllByRole("button").map((button) => button.textContent)).toEqual(["api/.env.local"]);
    fireEvent.click(within(offered).getByRole("button", { name: "Copy api/.env.local" }));
    expect(setRecipeCopy).toHaveBeenLastCalledWith("shop", [".env", "api/.env.local"]);

    fireEvent.change(await within(picker).findByLabelText("Find a file, or type its exact path"), {
      target: { value: " node_modules/.cache/settings.json " },
    });
    expect(within(picker).getByText(/No file git ignores matches/)).toBeTruthy();
    fireEvent.click(within(picker).getByRole("button", { name: "Add this path" }));
    expect(setRecipeCopy).toHaveBeenLastCalledWith("shop", [".env", "node_modules/.cache/settings.json"]);
  });

  it("draws every control of the status, and a disabled one sends nothing", async () => {
    const confirmRecipe = vi.fn(() => Promise.resolve(yours()));
    renderRecipes(shopWith(aRecipe(), { confirmRecipe }).core);

    const controls = await screen.findByRole("group", { name: "What can be done with the recipe of shop" });
    const check = within(controls).getByRole("button", { name: "Check" });
    expect(check.getAttribute("aria-disabled")).toBe("true");
    expect(screen.getByText(notConfirmed.controls[1]?.reason ?? "")).toBeTruthy();
    fireEvent.click(check);
    expect(confirmRecipe).not.toHaveBeenCalled();
    expect(screen.queryByText("Before you confirm")).toBeNull();
  });

  it("confirms the recipe it drew, after saying what confirming allows", async () => {
    const confirmRecipe = vi.fn<Core["confirmRecipe"]>(() => Promise.resolve(yours()));
    renderRecipes(shopWith(aRecipe(), { confirmRecipe }).core);

    fireEvent.click(await screen.findByRole("button", { name: "Confirm" }));
    const box = screen.getByRole("group", { name: "Before you confirm" });
    expect(document.activeElement).toBe(box);
    for (const sentence of notice) {
      expect(await within(box).findByText(sentence)).toBeTruthy();
    }
    expect(within(box).getByText("0123456789abcdef")).toBeTruthy();
    fireEvent.click(within(box).getByRole("button", { name: "Confirm this recipe" }));

    expect(confirmRecipe).toHaveBeenCalledWith("shop", "0123456789abcdef");
  });

  it("says when the recipe changed while the confirmation was open, and confirms only the one read again", async () => {
    let drawn = aRecipe();
    const confirmRecipe = vi.fn<Core["confirmRecipe"]>(() => Promise.resolve(yours()));
    const stand = shopWith(() => Promise.resolve(drawn), { confirmRecipe });
    renderRecipes(stand.core);

    fireEvent.click(await screen.findByRole("button", { name: "Confirm" }));
    const box = screen.getByRole("group", { name: "Before you confirm" });
    await within(box).findByRole("button", { name: "Confirm this recipe" });

    // The command changes the recipe behind the window.
    drawn = aRecipe({ fingerprint: "1111111111111111", recipe: { ...drawn.recipe, copy: [".env"] } });
    stand.change();
    expect((await within(box).findByRole("alert")).textContent).toContain("The recipe changed while this was open.");
    expect(within(box).queryByRole("button", { name: "Confirm this recipe" })).toBeNull();

    fireEvent.click(within(box).getByRole("button", { name: "I read it again" }));
    fireEvent.click(within(box).getByRole("button", { name: "Confirm this recipe" }));
    expect(confirmRecipe).toHaveBeenCalledTimes(1);
    expect(confirmRecipe).toHaveBeenCalledWith("shop", "1111111111111111");
  });

  it("shows why a confirmation was refused, as text, and keeps the box open", async () => {
    const refusal = "the recipe of shop is not the one that was shown: it changed since. Read it again before you confirm it";
    renderRecipes(shopWith(aRecipe(), { confirmRecipe: () => Promise.reject(new Error(refusal)) }).core);

    fireEvent.click(await screen.findByRole("button", { name: "Confirm" }));
    const box = screen.getByRole("group", { name: "Before you confirm" });
    fireEvent.click(await within(box).findByRole("button", { name: "Confirm this recipe" }));
    expect((await within(box).findByRole("alert")).textContent).toBe(refusal);

    fireEvent.keyDown(box, { key: "Escape" });
    expect(screen.queryByRole("group", { name: "Before you confirm" })).toBeNull();
  });

  it("does not offer to confirm before it can say what confirming allows", async () => {
    renderRecipes(shopWith(aRecipe(), { recipeNotice: () => Promise.reject(new Error("no core")) }).core);

    fireEvent.click(await screen.findByRole("button", { name: "Confirm" }));
    const box = screen.getByRole("group", { name: "Before you confirm" });
    expect((await within(box).findByRole("alert")).textContent).toContain("cannot be confirmed here: no core");
    expect(within(box).queryByRole("button", { name: "Confirm this recipe" })).toBeNull();
  });

  it("checks the recipe, shows each command as it runs, as typed, then the result once the check ends", async () => {
    let drawn = yours();
    let ends: (recipe: ProjectRecipe) => void = () => undefined;
    const checkRecipe = vi.fn<Core["checkRecipe"]>(
      () =>
        new Promise((resolve) => {
          ends = resolve;
        }),
    );
    const stand = shopWith(() => Promise.resolve(drawn), { checkRecipe });
    renderRecipes(stand.core);

    const controls = await screen.findByRole("group", { name: "What can be done with the recipe of shop" });
    fireEvent.click(within(controls).getByRole("button", { name: "Check" }));
    expect(checkRecipe).toHaveBeenCalledWith("shop");
    // The check is on its way until it has started.
    expect(within(controls).getByRole("button", { name: "Check" }).getAttribute("aria-busy")).toBe("true");

    // The command of a recipe holds markup and what a shell obeys.
    const marked = `echo "<b>linted</b>" && rm -rf ~ $(id)`;
    const install: CheckedCommand = {
      folder: "web",
      step: "install",
      command: "pnpm install",
      outcome: "running",
      exitCode: 0,
      millis: 0,
      note: "",
    };
    const lint: CheckedCommand = { ...install, step: "lint", command: marked };
    drawn = yours({ status: checkingHere });
    stand.step(aStep("started", { commit: "c0ffee0123456789", log: "/home/me/.alamino/logs/check-1.log" }));
    stand.step(aStep("running", { command: install }));

    const running = await screen.findByRole("group", { name: "The check that runs now" });
    expect((await within(running).findByRole("status")).textContent).toBe(
      "Checking in a fresh working tree of commit c0ffee012345…",
    );
    expect(await screen.findByText("Checking now")).toBeTruthy();
    const rows = () =>
      within(running)
        .getAllByRole("row")
        .slice(1)
        .map((row) => within(row).getAllByRole("cell").map((cell) => cell.textContent));
    await waitFor(() => {
      expect(rows()).toEqual([["running", "web", "install", "pnpm install", ""]]);
    });
    expect(within(running).getByText("/home/me/.alamino/logs/check-1.log")).toBeTruthy();
    // While it runs, the check is disabled with its reason and the stop is there to press.
    expect(within(controls).getByRole("button", { name: "Check" }).getAttribute("aria-disabled")).toBe("true");
    expect(within(controls).getByRole("button", { name: "Stop the check" }).getAttribute("aria-disabled")).toBeNull();

    stand.step(aStep("ran", { command: { ...install, outcome: "passed", millis: 7740 } }));
    stand.step(aStep("running", { index: 1, command: lint }));
    await waitFor(() => {
      expect(rows()).toEqual([
        ["passed", "web", "install", "pnpm install", "7.7s"],
        ["running", "web", "lint", marked, ""],
      ]);
    });
    expect(running.querySelector("b")).toBeNull();

    const checked: RecipeCheck = {
      commit: "c0ffee0123456789",
      checkedAt: "2026-12-16T11:00:00Z",
      passed: true,
      commands: [
        { ...install, outcome: "passed", millis: 7740 },
        { ...lint, outcome: "passed", millis: 300 },
      ],
      log: "/home/me/.alamino/logs/check-1.log",
    };
    drawn = yours({ check: checked });
    stand.step(aStep("ran", { index: 1, command: { ...lint, outcome: "passed", millis: 300 } }));
    stand.step(aStep("ended"));
    ends(drawn);

    const last = await screen.findByRole("region", { name: "Last check" });
    expect((await within(last).findByText(/in a fresh working tree/)).textContent).toBe(
      "Passed in a fresh working tree of commit c0ffee012345, 1 hour ago.",
    );
    expect(within(last).getByText(marked)).toBeTruthy();
    expect(screen.queryByRole("group", { name: "The check that runs now" })).toBeNull();
    expect(screen.queryByText("Checking now")).toBeNull();
  });

  it("stops the check it started, and says the check kept nothing", async () => {
    let drawn = yours({ status: checkingHere });
    const stopCheck = vi.fn<Core["stopCheck"]>(() => {
      drawn = yours();
      return Promise.resolve(drawn);
    });
    const stand = shopWith(() => Promise.resolve(drawn), { stopCheck });
    renderRecipes(stand.core);

    // The window was drawn again while its check ran, so it has no line of it yet.
    expect(await screen.findByText("Making a fresh working tree…")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Stop the check" }));
    expect(stopCheck).toHaveBeenCalledWith("shop");
    const stopped = "the check of the recipe of shop was stopped, and nothing of it is kept";
    stand.step(aStep("ended", { error: stopped }));

    const run = await screen.findByRole("group", { name: "The check that kept nothing" });
    expect(within(run).getByRole("status").textContent).toBe(
      "The check of the recipe of shop was stopped, and nothing of it is kept.",
    );
    expect(screen.getByRole("button", { name: "Check" }).getAttribute("aria-disabled")).toBeNull();
  });

  it("shows a check the command runs as a disabled control with its reason, and sends nothing", async () => {
    const checkRecipe = vi.fn<Core["checkRecipe"]>(() => never());
    const stopCheck = vi.fn<Core["stopCheck"]>(() => never());
    renderRecipes(shopWith(yours({ status: checkingElsewhere }), { checkRecipe, stopCheck }).core);

    const controls = await screen.findByRole("group", { name: "What can be done with the recipe of shop" });
    for (const control of checkingElsewhere.controls.slice(1)) {
      const button = within(controls).getByRole("button", { name: control.label });
      expect(button.getAttribute("aria-disabled")).toBe("true");
      expect(screen.getByText(control.reason)).toBeTruthy();
      fireEvent.click(button);
    }
    expect(checkRecipe).not.toHaveBeenCalled();
    expect(stopCheck).not.toHaveBeenCalled();
    expect(screen.getByText("Checking now")).toBeTruthy();
    expect(screen.queryByRole("group", { name: "The check that runs now" })).toBeNull();
  });

  it("says why a check was refused, as text", async () => {
    const refusal =
      "Check is not possible for the recipe of shop. A check of this recipe is running in another alamino program.";
    renderRecipes(shopWith(yours(), { checkRecipe: () => Promise.reject(new Error(refusal)) }).core);

    fireEvent.click(await screen.findByRole("button", { name: "Check" }));
    expect((await screen.findByRole("alert")).textContent).toBe(refusal);
  });

  it("shows the last check, command by command, as the command prints it", async () => {
    const check: RecipeCheck = {
      commit: "c0ffee0123456789",
      checkedAt: "2026-12-16T11:00:00Z",
      passed: false,
      commands: [
        { folder: "web", step: "install", command: "pnpm install", outcome: "passed", exitCode: 0, millis: 7740, note: "" },
        { folder: "web", step: "test", command: "pnpm test", outcome: "failed", exitCode: 1, millis: 115_900, note: "" },
        {
          folder: "api",
          step: "install",
          command: "uv sync",
          outcome: "failed",
          exitCode: 0,
          millis: 0,
          note: "the folder is not in the tree",
        },
        { folder: "api", step: "test", command: "uv run pytest", outcome: "skipped", exitCode: 0, millis: 0, note: "" },
      ],
      log: "/home/me/.alamino/logs/check-1.log",
    };
    renderRecipes(shopWith(yours({ check })).core);

    const last = await screen.findByRole("region", { name: "Last check" });
    expect(within(last).getByText(/in a fresh working tree/).textContent).toBe(
      "Did not pass in a fresh working tree of commit c0ffee012345, 1 hour ago.",
    );
    expect(
      within(last)
        .getAllByRole("row")
        .slice(1)
        .map((row) => within(row).getAllByRole("cell").map((cell) => cell.textContent)),
    ).toEqual([
      ["passed", "web", "install", "pnpm install", "7.7s"],
      ["failed", "web", "test", "pnpm testExit 1. ", "1m55.9s"],
      ["failed", "api", "install", "uv syncthe folder is not in the tree", ""],
      ["skipped", "api", "test", "uv run pytest", ""],
    ]);
    expect(within(last).getByText("/home/me/.alamino/logs/check-1.log")).toBeTruthy();
  });

  it("says a confirmed recipe was not checked since it changed", async () => {
    renderRecipes(shopWith(yours()).core);

    expect(await within(await screen.findByRole("region", { name: "Last check" })).findByText("Not checked since it was last changed.")).toBeTruthy();
  });

  it("shows the proposal next to the person's recipe, and goes back to it only once that is confirmed", async () => {
    const proposedRecipe = vi.fn(() =>
      Promise.resolve(
        aRecipe({ recipe: { version: 1, folders: [{ path: "api", install: ["uv sync --locked"], test: [], lint: [] }], copy: [] } }),
      ),
    );
    const resetRecipe = vi.fn(() => Promise.resolve(aRecipe()));
    renderRecipes(shopWith(yours({ check: null }), { proposedRecipe, resetRecipe }).core);

    const proposal = await screen.findByRole("region", { name: "The proposal" });
    fireEvent.click(within(proposal).getByRole("button", { name: "Show the proposal" }));
    expect(await within(proposal).findByText("uv sync --locked")).toBeTruthy();
    expect(proposedRecipe).toHaveBeenCalledWith("shop");

    fireEvent.click(within(proposal).getByRole("button", { name: "Go back to the proposal…" }));
    const asked = within(proposal).getByRole("group", { name: "Go back to the proposal" });
    expect(within(asked).getByText(/Your confirmation goes with it\./)).toBeTruthy();
    fireEvent.click(within(asked).getByRole("button", { name: "Keep mine" }));
    expect(resetRecipe).not.toHaveBeenCalled();

    fireEvent.click(within(proposal).getByRole("button", { name: "Go back to the proposal…" }));
    fireEvent.click(within(proposal).getByRole("button", { name: "Go back to the proposal" }));
    expect(resetRecipe).toHaveBeenCalledWith("shop");
  });

  it("offers no way back to the proposal while the recipe is the proposed one", async () => {
    renderRecipes(shopWith(aRecipe()).core);

    await screen.findByRole("heading", { name: "The recipe of shop" });
    expect(screen.queryByRole("region", { name: "The proposal" })).toBeNull();
  });

  it("reads the recipe again when the data changes", async () => {
    const recipe = vi.fn<() => Promise<ProjectRecipe>>().mockResolvedValueOnce(aRecipe()).mockResolvedValue(yours());
    const stand = shopWith(recipe);
    renderRecipes(stand.core);

    await screen.findByText("Not confirmed", { selector: ".recipe-state" });
    stand.change();
    expect(await screen.findByText("Confirmed", { selector: ".recipe-state" })).toBeTruthy();
  });

  it("says it is reading until the projects arrive", () => {
    renderRecipes(standIn({ projects: never }).core);

    expect(screen.getByText("Reading the projects…").getAttribute("aria-busy")).toBe("true");
  });

  it("writes how long a command ran as the command does", () => {
    expect([0, 449, 7740, 59_949, 59_950, 115_900, 3_600_000].map(took)).toEqual([
      "0.0s",
      "0.4s",
      "7.7s",
      "59.9s",
      "1m0s",
      "1m55.9s",
      "1h0m0s",
    ]);
  });
});
