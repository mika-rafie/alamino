import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { useState } from "react";
import { describe, expect, it, vi } from "vitest";

import { Backlog } from "./Backlog";
import type { Core, NewTask, Project, Status, Task, TaskQuery } from "./core";
import { CoreProvider } from "./CoreContext";
import { aProject, never, standIn } from "./test/core";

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

function task(id: number, title: string, project = "shop", status: Status = open): Task {
  return {
    id,
    project,
    title,
    body: "",
    createdAt: "2026-12-16T09:00:00Z",
    closedAt: status === open ? null : "2026-12-16T10:00:00Z",
    from: null,
    card: null,
    status,
  };
}

function projects(...names: string[]): Project[] {
  return names.map((name, index) => aProject(name, { id: index + 1 }));
}

interface Around {
  project?: string;
  onOpen?: (task: number) => void;
  opened?: number | null;
}

/** The backlog as the app holds it, with the choice of a project kept. */
function Holder({ project: first = "", onOpen = () => undefined, opened = null }: Around) {
  const [project, setProject] = useState(first);
  return (
    <Backlog project={project} onProject={setProject} opened={opened} onOpen={onOpen} onAddProject={() => undefined} />
  );
}

function renderBacklog(core: Core, around: Around = {}) {
  return render(
    <CoreProvider core={core}>
      <Holder {...around} />
    </CoreProvider>,
  );
}

/** A Go side with these projects and these tasks, which lists them as the core does. */
function holding(names: string[], tasks: Task[], parts: Partial<Core> = {}) {
  const asked: TaskQuery[] = [];
  const side = standIn({
    projects: () => Promise.resolve(projects(...names)),
    tasks: (query) => {
      asked.push(query);
      return Promise.resolve(
        tasks.filter(
          (t) => (query.project === "" || t.project === query.project) && (query.closed || t.status === open),
        ),
      );
    },
    ...parts,
  });
  return { ...side, asked };
}

function listed(): string[] {
  const table = screen.getByRole("table");
  return within(table)
    .getAllByRole("row")
    .slice(1)
    .map((row) =>
      within(row)
        .getAllByRole("cell")
        .slice(0, 4)
        .map((cell) => cell.textContent)
        .join(" | "),
    );
}

describe("Backlog", () => {
  it("says it is reading until the projects arrive", () => {
    renderBacklog(standIn({ projects: () => never<Project[]>() }).core);

    expect(screen.getByText("Reading the backlog…").getAttribute("aria-busy")).toBe("true");
  });

  it("says how to register a project when there is none", async () => {
    renderBacklog(holding([], []).core);

    expect(await screen.findByRole("heading", { name: "No project yet" })).toBeTruthy();
    expect(screen.queryByRole("textbox")).toBeNull();
  });

  it("lists the open tasks of every project, as the command does", async () => {
    const side = holding(
      ["shop", "blog"],
      [task(1, "Start the shop", "shop", done), task(2, "Fix the login redirect"), task(3, "Write the first post", "blog")],
    );
    renderBacklog(side.core);

    await screen.findByRole("table");
    expect(listed()).toEqual(["2 | Fix the login redirect | shop | Backlog", "3 | Write the first post | blog | Backlog"]);
    expect(side.asked).toEqual([{ project: "", closed: false }]);
  });

  it("lists the closed tasks too when asked", async () => {
    const side = holding(["shop"], [task(1, "Start the shop", "shop", done), task(2, "Fix the login redirect")]);
    renderBacklog(side.core);
    await screen.findByRole("table");

    fireEvent.click(screen.getByRole("checkbox", { name: "Show closed tasks" }));

    expect(await screen.findByText("Start the shop")).toBeTruthy();
    expect(side.asked.at(-1)).toEqual({ project: "", closed: true });
    expect(listed()).toContain("1 | Start the shop | shop | Done");
  });

  it("lists the tasks of the project chosen", async () => {
    const side = holding(["shop", "blog"], [task(2, "Fix the login redirect"), task(3, "Write the first post", "blog")]);
    renderBacklog(side.core);
    await screen.findByRole("table");

    fireEvent.change(screen.getByRole("combobox", { name: "Project" }), { target: { value: "blog" } });

    await screen.findByText("Write the first post");
    expect(screen.queryByText("Fix the login redirect")).toBeNull();
    expect(side.asked.at(-1)).toEqual({ project: "blog", closed: false });
  });

  it("says when there is no open task", async () => {
    renderBacklog(holding(["shop"], [task(1, "Start the shop", "shop", done)]).core);

    expect(await screen.findByText("No open task. Add one above.")).toBeTruthy();
  });

  it("opens a task from its row, and marks the one that is open", async () => {
    const onOpen = vi.fn();
    renderBacklog(holding(["shop"], [task(2, "Fix the login redirect")]).core, { onOpen, opened: 2 });

    const title = await screen.findByRole("button", { name: "Fix the login redirect" });
    expect(title.getAttribute("aria-current")).toBe("true");
    fireEvent.click(title);

    expect(onOpen).toHaveBeenCalledWith(2);
  });

  it("adds a task to the one project, and lists it", async () => {
    const tasks: Task[] = [];
    const addTask = vi.fn((n: NewTask) => {
      const added = { ...task(tasks.length + 1, n.title, n.project), body: n.body };
      tasks.push(added);
      return Promise.resolve(added);
    });
    renderBacklog(holding(["shop"], tasks, { addTask }).core);
    await screen.findByText("No open task. Add one above.");
    expect(screen.getByText("shop", { selector: ".add-task-project" })).toBeTruthy();
    expect(screen.queryByRole("combobox")).toBeNull();

    const title = screen.getByRole("textbox", { name: "Title" });
    const body = screen.getByRole("textbox", { name: "More about it" });
    fireEvent.change(title, { target: { value: "Show the total in the cart" } });
    fireEvent.change(body, { target: { value: "a\n\tb" } });
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Add task" }));
      await Promise.resolve();
    });

    expect(addTask).toHaveBeenCalledWith({ project: "shop", title: "Show the total in the cart", body: "a\n\tb" });
    expect((await screen.findByRole("status")).textContent).toBe("Added task #1 to shop.");
    expect(await screen.findByRole("button", { name: "Show the total in the cart" })).toBeTruthy();
    expect((title as HTMLInputElement).value).toBe("");
    expect((body as HTMLTextAreaElement).value).toBe("");
    expect(document.activeElement).toBe(title);
  });

  it("adds a task with Ctrl or Cmd and Enter in the text", async () => {
    const addTask = vi.fn(() => never<Task>());
    renderBacklog(holding(["shop"], [], { addTask }).core);
    const body = await screen.findByRole("textbox", { name: "More about it" });
    fireEvent.change(screen.getByRole("textbox", { name: "Title" }), { target: { value: "A title" } });

    fireEvent.keyDown(body, { key: "Enter" });
    expect(addTask).not.toHaveBeenCalled();
    fireEvent.keyDown(body, { key: "Enter", metaKey: true });

    expect(addTask).toHaveBeenCalledWith({ project: "shop", title: "A title", body: "" });
  });

  it("adds a task to the project chosen for the screen unless another is picked", async () => {
    const addTask = vi.fn(() => never<Task>());
    renderBacklog(holding(["shop", "blog"], [], { addTask }).core, { project: "blog" });
    await screen.findByText("No open task. Add one above.");
    const form = screen.getByRole("form", { name: "Add a task" });
    const target = within(form).getByRole<HTMLSelectElement>("combobox", { name: "For" });
    expect(target.value).toBe("blog");

    fireEvent.change(target, { target: { value: "shop" } });
    fireEvent.change(within(form).getByRole("textbox", { name: "Title" }), { target: { value: "A title" } });
    fireEvent.submit(form);

    expect(addTask).toHaveBeenCalledWith({ project: "shop", title: "A title", body: "" });
  });

  it("asks for a project before it adds to one of many", async () => {
    const addTask = vi.fn(() => never<Task>());
    renderBacklog(holding(["shop", "blog"], [], { addTask }).core);
    await screen.findByText("No open task. Add one above.");

    fireEvent.change(screen.getByRole("textbox", { name: "Title" }), { target: { value: "A title" } });
    fireEvent.click(screen.getByRole("button", { name: "Add task" }));

    expect(addTask).not.toHaveBeenCalled();
    expect(screen.getByRole("alert").textContent).toBe("Choose the project the task is for.");
  });

  it("says why the Go side refused a task, and keeps what was typed", async () => {
    renderBacklog(holding(["shop"], [], { addTask: () => Promise.reject(new Error("a task needs a title")) }).core);
    const body = await screen.findByRole("textbox", { name: "More about it" });
    fireEvent.change(body, { target: { value: "Only a body" } });

    fireEvent.click(screen.getByRole("button", { name: "Add task" }));

    expect((await screen.findByRole("alert")).textContent).toBe("a task needs a title");
    expect((body as HTMLTextAreaElement).value).toBe("Only a body");
  });

  it("shows text from outside as it was typed", async () => {
    const markup = `<img src=x onerror="alert(1)"> $(rm -rf ~) \`id\``;
    const planned = { ...task(1, markup, markup), from: { plan: markup, itemId: 1, item: markup, gone: false } };
    const { container } = renderBacklog(holding([markup], [planned]).core);

    expect(await screen.findByRole("button", { name: markup })).toBeTruthy();
    expect(screen.getByText(`from ${markup}`)).toBeTruthy();
    expect(container.querySelector("img")).toBeNull();
  });

  it("reads the tasks again when the data changes", async () => {
    const tasks = [task(1, "Fix the login redirect")];
    const side = holding(["shop"], tasks);
    renderBacklog(side.core);
    await screen.findByText("Fix the login redirect");

    tasks.push(task(2, "Added by the command"));
    await act(async () => {
      side.change();
      await Promise.resolve();
    });

    expect(await screen.findByText("Added by the command")).toBeTruthy();
  });

  it("says why the tasks could not be read", async () => {
    renderBacklog(
      holding(["shop"], [], { tasks: () => Promise.reject(new Error("the database is newer than this program")) }).core,
    );

    expect((await screen.findByRole("alert")).textContent).toContain("the database is newer than this program");
  });
});
