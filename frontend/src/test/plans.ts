// Plans and their items as the Go side sends them, for the tests of a screen.
import type { Control, Plan, PlanItem, PlanReading, Task } from "../core";

/** The control of an item nobody made a task from. */
export const free: Control = { action: "add", label: "Add to backlog", enabled: true, reason: "" };

/** The control of an item while a task made from it is open. */
export function taken(task: number): Control {
  return {
    action: "add",
    label: "Add to backlog",
    enabled: false,
    reason: `Task ${String(task)} was made from this item and is still open.`,
  };
}

/** An item of a plan, under a heading of the second level, that is still in its file. */
export function anItem(id: number, title: string, parts: Partial<PlanItem> = {}): PlanItem {
  return {
    id,
    anchor: title.toLowerCase().replaceAll(" ", "-"),
    level: 2,
    line: 3,
    title,
    text: "",
    missing: [],
    goneAt: null,
    tasks: [],
    controls: [free],
    ...parts,
  };
}

/** A plan file of a project, still in its checkout. */
export function aPlan(id: number, project: string, path: string, items: PlanItem[], parts: Partial<Plan> = {}): Plan {
  return {
    id,
    project,
    path,
    title: path.slice(path.lastIndexOf("/") + 1),
    readAt: "2026-12-16T11:00:00Z",
    goneAt: null,
    items,
    ...parts,
  };
}

/** A reading of the plan files of a project, with nothing left out and no problem. */
export function aReading(project: string, plans: Plan[], parts: Partial<PlanReading> = {}): PlanReading {
  return { project, patterns: ["*_plan.md", "*next_step*.md"], plans, notes: [], problem: "", ...parts };
}

/** A task made from an item of a plan, still open. */
export function aMadeTask(id: number, item: PlanItem, plan: string): Task {
  return {
    id,
    project: "shop",
    title: item.title,
    body: item.text,
    createdAt: "2026-12-16T10:00:00Z",
    closedAt: null,
    from: { plan, itemId: item.id, item: item.title, gone: false },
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
