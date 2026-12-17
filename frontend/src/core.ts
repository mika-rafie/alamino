// The one module that talks to the Go side.
//
// Every screen reaches the Go side through the Core below, taken from
// useCore(), so no screen depends on how a call is made and a test can give a
// screen a Core of its own. The lint rules refuse an import of the generated
// bindings or of the Wails runtime anywhere else.
import { Events } from "@wailsio/runtime";

import { Service } from "../bindings/github.com/mika-rafie/alamino/internal/bridge";
import type { About, Violation } from "../bindings/github.com/mika-rafie/alamino/internal/bridge";
import type * as models from "../bindings/github.com/mika-rafie/alamino/internal/core";
import type * as statusModels from "../bindings/github.com/mika-rafie/alamino/internal/status";

export type { About, Violation };

/**
 * A value of the Go side as a screen reads it.
 *
 * The bindings type every Go slice as "or null", but what the window loops
 * over is never null (TestTheBoardIsWrittenAsJSONTheWindowCanLoopOver in
 * internal/core), so a list is typed as a list and a screen loops without a
 * check of its own. A value that can be missing, such as the moment an open
 * task was closed, stays "or null".
 *
 * The bindings type a Go string constant, such as a lane, as an enum. Here it
 * is the union of its texts, which is what arrives, so a screen and a test
 * write "done" without importing the bindings.
 */
export type Listed<T> = [T] extends [(infer Item)[] | null]
  ? Listed<Item>[]
  : T extends string
    ? `${T}`
    : T extends object
      ? { [Key in keyof T]: Listed<T[Key]> }
      : T;

export type Board = Listed<models.Board>;
export type ProjectBoard = Listed<models.ProjectBoard>;
export type Lane = Listed<models.Lane>;
export type Task = Listed<models.Task>;
export type CapturedWork = Listed<models.CapturedWork>;
export type Status = Listed<statusModels.Status>;
export type Control = Listed<statusModels.Control>;
export type Action = Listed<statusModels.Action>;
export type TaskOrigin = Listed<models.TaskOrigin>;

/**
 * A registered project, as far as the screens read it so far. The Go side
 * sends the whole project, as alamino project list --json prints it.
 */
export type Project = Pick<Listed<models.Project>, "name" | "repo">;

/** Which tasks to list: of one project or of every one, and the closed ones too or not. */
export interface TaskQuery {
  /** The name of a project, or "" for every project. */
  project: string;
  /** Lists the tasks that are done or dropped after the open ones, as --all does. */
  closed: boolean;
}

/** What a person types to add a task. */
export interface NewTask {
  project: string;
  title: string;
  body: string;
}

/**
 * The event the Go side sends when something the window shows may have
 * changed, here or by the alamino command. It is desktop.ChangedEvent, and a
 * test of internal/desktop keeps the two the same.
 */
const changedEvent = "alamino:changed";

export interface Core {
  /** The version of the running program. */
  about(): Promise<About>;
  /** Every project with its lanes of tasks and the work of its agents, as alamino status --json prints it. */
  board(): Promise<Board>;
  /** Every registered project, as alamino project list prints them. */
  projects(): Promise<Project[]>;
  /** The tasks, as alamino task list prints them: the open ones, the oldest first, then the closed ones if asked. */
  tasks(query: TaskQuery): Promise<Task[]>;
  /** One task with its status and every control, as alamino task show prints it. */
  task(id: number): Promise<Task>;
  /** Adds a task to the backlog of a project, as alamino task add does. */
  addTask(task: NewTask): Promise<Task>;
  /** Closes a task as done, as alamino task done does. Refused when its control is disabled. */
  markTaskDone(id: number): Promise<Task>;
  /** Closes a task that will not be done, as alamino task drop does. Refused when its control is disabled. */
  dropTask(id: number): Promise<Task>;
  /**
   * Calls listener each time something the window shows may have changed,
   * by the alamino command or by this window, and returns the function that
   * stops it. A write made in this window calls it as soon as it succeeds.
   */
  onChange(listener: () => void): () => void;
  /** Opens an https address in the system browser. Any other address is refused. */
  openExternal(address: string): Promise<void>;
  /** Records a content security policy violation in the app log. */
  reportViolation(violation: Violation): Promise<void>;
}

/**
 * The listeners of a change made in this window. The Go side tells of it too,
 * but only when it next looks at the database, so a write made here tells the
 * screens at once and they do not show the old answer meanwhile.
 */
const changedHere = new Set<() => void>();

/** Tells every screen that a write made here succeeded, and passes its answer on. */
function written<T>(answer: Promise<T>): Promise<T> {
  return answer.then((value) => {
    for (const listener of changedHere) {
      listener();
    }
    return value;
  });
}

export const core: Core = {
  about: () => Service.About(),
  board: () => Service.Board() as Promise<Board>,
  projects: () => Service.Projects() as Promise<Project[]>,
  tasks: ({ project, closed }) => Service.Tasks(project, closed) as Promise<Task[]>,
  task: (id) => Service.Task(id) as Promise<Task>,
  addTask: ({ project, title, body }) => written(Service.AddTask(project, title, body) as Promise<Task>),
  markTaskDone: (id) => written(Service.MarkTaskDone(id) as Promise<Task>),
  dropTask: (id) => written(Service.DropTask(id) as Promise<Task>),
  onChange: (listener) => {
    const own = () => {
      listener();
    };
    changedHere.add(own);
    const stop = Events.On(changedEvent, own);
    return () => {
      changedHere.delete(own);
      stop();
    };
  },
  openExternal: (address) => Service.OpenExternal(address),
  reportViolation: (violation) => Service.ReportViolation(violation),
};
