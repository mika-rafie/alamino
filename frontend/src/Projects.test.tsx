import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import type { Core, NewProject, Project, Survey } from "./core";
import { CoreProvider } from "./CoreContext";
import { Projects } from "./Projects";
import { aProject, never, standIn } from "./test/core";

const survey: Survey = {
  version: 1,
  commit: "c0ffee",
  files: 12,
  languages: [
    { id: "go", name: "Go", files: 8, bytes: 9000, tests: 3 },
    { id: "typescript", name: "TypeScript", files: 4, bytes: 1000, tests: 1 },
  ],
  folders: [],
  units: [],
  workflows: [],
  notes: [],
};

function renderProjects(core: Core, onOpen: (project: string) => void = () => undefined, opened = "") {
  return render(
    <CoreProvider core={core}>
      <Projects opened={opened} onOpen={onOpen} />
    </CoreProvider>,
  );
}

function deferred<T>() {
  let settle: (value: T) => void = () => undefined;
  let fail: (error: Error) => void = () => undefined;
  const promise = new Promise<T>((resolve, reject) => {
    settle = resolve;
    fail = reject;
  });
  return { promise, settle, fail };
}

describe("Projects", () => {
  it("says it is reading until the projects arrive", () => {
    renderProjects(standIn({ projects: () => never<Project[]>() }).core);

    expect(screen.getByText("Reading the projects…").getAttribute("aria-busy")).toBe("true");
  });

  it("says why the projects could not be read, and reads them again when asked", async () => {
    const projects = vi
      .fn<() => Promise<Project[]>>()
      .mockRejectedValueOnce(new Error("the database is newer than this program"))
      .mockResolvedValue([aProject("shop")]);
    renderProjects(standIn({ projects }).core);

    expect((await screen.findByRole("alert")).textContent).toContain("the database is newer than this program");
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByRole("button", { name: "shop" })).toBeTruthy();
  });

  it("offers the form when no project is registered", async () => {
    renderProjects(standIn({ projects: () => Promise.resolve([]) }).core);

    expect(await screen.findByText("No project is registered yet. Add one above.")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Choose the checkout…" })).toBeTruthy();
  });

  it("lists each project with its repository, its languages and its checkout, as typed", async () => {
    const mission = `<img src=x onerror="alert(1)"> $(rm -rf ~)`;
    renderProjects(
      standIn({
        projects: () => Promise.resolve([aProject("blog", { id: 2 }), aProject("shop", { mission, survey })]),
      }).core,
    );

    const table = await screen.findByRole("table");
    const rows = within(table).getAllByRole("row").slice(1);
    expect(rows.map((row) => within(row).getAllByRole("cell").map((cell) => cell.textContent))).toEqual([
      ["blog", "acme/blog", "Not read yet", "/work/blog"],
      ["shop" + mission, "acme/shop", "Go, TypeScript", "/work/shop"],
    ]);
    expect(table.querySelector("img")).toBeNull();
  });

  it("opens a project from its row, and marks the one open", async () => {
    const onOpen = vi.fn();
    renderProjects(standIn({ projects: () => Promise.resolve([aProject("shop")]) }).core, onOpen, "shop");

    const name = await screen.findByRole("button", { name: "shop" });
    expect(name.getAttribute("aria-current")).toBe("true");
    fireEvent.click(name);
    expect(onOpen).toHaveBeenCalledWith("shop");
  });

  it("registers a project from the checkout chosen in the dialog, with what was typed", async () => {
    const addProject = vi.fn((typed: NewProject) => Promise.resolve(aProject(typed.name, { mission: typed.mission })));
    const onOpen = vi.fn();
    renderProjects(standIn({ projects: () => Promise.resolve([]), addProject }).core, onOpen);

    fireEvent.change(await screen.findByRole("textbox", { name: "Name" }), { target: { value: " store " } });
    fireEvent.change(screen.getByRole("textbox", { name: "Mission" }), { target: { value: "Sell <b>things</b>" } });
    fireEvent.click(screen.getByRole("button", { name: "Choose the checkout…" }));

    const done = await screen.findByRole("status");
    expect(addProject).toHaveBeenCalledWith({ name: "store", mission: "Sell <b>things</b>" });
    expect(done.textContent).toBe("Registered store, the repository acme/store.");
    expect(screen.getByRole<HTMLInputElement>("textbox", { name: "Name" }).value).toBe("");
    fireEvent.click(within(done).getByRole("button", { name: "store" }));
    expect(onOpen).toHaveBeenCalledWith("store");
  });

  it("registers nothing and keeps what was typed when the dialog is closed", async () => {
    const addProject = vi.fn(() => Promise.resolve(null));
    renderProjects(standIn({ projects: () => Promise.resolve([]), addProject }).core);

    fireEvent.change(await screen.findByRole("textbox", { name: "Name" }), { target: { value: "store" } });
    fireEvent.click(screen.getByRole("button", { name: "Choose the checkout…" }));

    await act(async () => {
      await Promise.resolve();
    });
    expect(addProject).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole("status")).toBeNull();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.getByRole<HTMLInputElement>("textbox", { name: "Name" }).value).toBe("store");
  });

  it("says it is registering while the fetch lasts, and sends one registration at a time", async () => {
    const answer = deferred<Project | null>();
    const addProject = vi.fn(() => answer.promise);
    renderProjects(standIn({ projects: () => Promise.resolve([]), addProject }).core);

    fireEvent.click(await screen.findByRole("button", { name: "Choose the checkout…" }));
    const busy = screen.getByRole("button", { name: "Registering…" });
    expect(busy.getAttribute("aria-busy")).toBe("true");
    fireEvent.click(busy);
    expect(addProject).toHaveBeenCalledTimes(1);

    await act(async () => {
      answer.settle(null);
      await answer.promise;
    });
    expect(screen.getByRole("button", { name: "Choose the checkout…" })).toBeTruthy();
  });

  it("shows why a registration was refused, as text", async () => {
    const reason = `acme/shop is already registered, as <b>shop</b>`;
    renderProjects(
      standIn({ projects: () => Promise.resolve([]), addProject: () => Promise.reject(new Error(reason)) }).core,
    );

    fireEvent.click(await screen.findByRole("button", { name: "Choose the checkout…" }));
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toBe(reason);
    expect(alert.querySelector("b")).toBeNull();
  });

  it("reads the projects again when the data changes", async () => {
    const projects = vi
      .fn<() => Promise<Project[]>>()
      .mockResolvedValueOnce([aProject("shop")])
      .mockResolvedValue([aProject("shop"), aProject("blog", { id: 2 })]);
    const stand = standIn({ projects });
    renderProjects(stand.core);

    await screen.findByRole("button", { name: "shop" });
    act(() => {
      stand.change();
    });
    expect(await screen.findByRole("button", { name: "blog" })).toBeTruthy();
  });
});
