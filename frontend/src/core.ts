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
import type * as planModels from "../bindings/github.com/mika-rafie/alamino/internal/plan";
import type * as statusModels from "../bindings/github.com/mika-rafie/alamino/internal/status";
import type * as surveyModels from "../bindings/github.com/mika-rafie/alamino/internal/survey";
import { Kind as TitleKind } from "../bindings/github.com/mika-rafie/alamino/internal/title";
import type * as titleModels from "../bindings/github.com/mika-rafie/alamino/internal/title";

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

/** What a look at the sessions of the agents found, as alamino session capture --json prints it. */
export type Capture = Listed<models.Capture>;
/** Why the sessions of one agent could not be read. */
export type CaptureProblem = Listed<models.CaptureProblem>;
/** A stretch of work an agent did in a project on one branch: where, when, and the file it is kept in. */
export type Session = Listed<models.Session>;
/** Stored sessions, the last active first, and how many older ones are not listed. */
export type SessionList = Listed<models.SessionList>;

/** A plan file of a project as it was last read, with its items. Its lists are never null. */
export type Plan = Listed<models.Plan>;
/** One section of a plan file, with the tasks made from it and every control. */
export type PlanItem = Listed<models.PlanItem>;
/** What a reading of the plan files of a project found, as alamino plan list --json prints it. */
export type PlanReading = Listed<models.PlanReading>;
/** A file a reading left out, and why. */
export type PlanNote = Listed<planModels.Note>;

/**
 * A registered project, as alamino project show --json prints it. Its survey
 * is null until the repository has been read, and its lists are never null
 * (TestAProjectIsWrittenAsJSONTheWindowCanLoopOver in internal/core).
 */
export type Project = Listed<models.Project>;
export type Survey = Listed<surveyModels.Survey>;
export type Unit = Listed<surveyModels.Unit>;
/** How the title of a pull request of a project is written. */
export type TitleConvention = Listed<titleModels.Convention>;
/** What removing a project deleted: the project and how many tasks went with it. */
export type Removed = Listed<models.Removed>;

/** What a person types to register a project. The folder is chosen in the system's dialog. */
export interface NewProject {
  /** The short name the project goes by, or "" for the name of the repository. */
  name: string;
  /** A short text on what the project is for, which may be empty. */
  mission: string;
}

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

/** The enum of the bindings for each text a title kind arrives as. */
const titleKinds: Record<TitleConvention["kind"], TitleKind> = {
  "": TitleKind.$zero,
  conventional: TitleKind.Conventional,
  prefix: TitleKind.Prefix,
};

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
  /** One project with the structure read from its repository, as alamino project show prints it. */
  project(name: string): Promise<Project>;
  /**
   * Asks for the folder of a checkout in the system's dialog and registers the
   * repository it was cloned from, as alamino project add does. Null when the
   * dialog was closed without a choice.
   */
  addProject(project: NewProject): Promise<Project | null>;
  /** Fetches the default branch again and reads the structure it has now, as alamino project refresh does. */
  refreshProject(name: string): Promise<Project>;
  /** Stores the mission of a project, as alamino project set --mission does. */
  setProjectMission(name: string, mission: string): Promise<Project>;
  /** Stores the title convention of a project, as alamino project set --title does with its --prefix. */
  setProjectTitle(name: string, convention: TitleConvention): Promise<Project>;
  /** Stores the names a plan file goes by, as --plans does. No pattern is the default names, as --default-plans is. */
  setProjectPlanPatterns(name: string, patterns: string[]): Promise<Project>;
  /**
   * Forgets a project and deletes alamino's clone of it and its tasks, as
   * alamino project remove does. A project with open tasks is removed only
   * with withOpenTasks, as with --with-tasks.
   */
  removeProject(name: string, withOpenTasks: boolean): Promise<Removed>;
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
   * Reads the plan files in the checkout of every project, or of the one
   * named, and stores what was found, as alamino plan list does. A checkout
   * that cannot be read is the problem of its reading, not a failure.
   */
  refreshPlans(project: string): Promise<PlanReading[]>;
  /**
   * The plan files of every project, or of the one named, as they were last
   * read. It reads no file, so a screen can ask it on every change.
   */
  plans(project: string): Promise<Plan[]>;
  /** One item of a plan inside its plan file, as alamino plan show prints it. */
  planItem(id: number): Promise<Plan>;
  /** Makes a task from an item of a plan, as alamino task add --plan-item does. Refused when its control is disabled. */
  addTaskFromPlanItem(id: number): Promise<Task>;
  /**
   * Looks at the sessions the agents kept in the last seven days and stores
   * the ones that worked in a registered project, as alamino session capture
   * does. An agent that cannot be read is a problem of the capture, not a
   * failure.
   */
  captureSessions(): Promise<Capture>;
  /**
   * The stored sessions of every project, or of the one named, the last
   * active first, as alamino session list prints them: the last ones, or
   * every one when all is true, as --all does. It reads no session file.
   */
  sessions(project: string, all: boolean): Promise<SessionList>;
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
  project: (name) => Service.Project(name) as Promise<Project>,
  // Registering writes only once a folder was chosen, and a closed dialog
  // changed nothing, but telling the screens then too costs one read.
  addProject: ({ name, mission }) => written(Service.AddProject(name, mission) as Promise<Project | null>),
  refreshProject: (name) => written(Service.RefreshProject(name) as Promise<Project>),
  setProjectMission: (name, mission) => written(Service.SetProjectMission(name, mission) as Promise<Project>),
  setProjectTitle: (name, { kind, prefixes }) =>
    written(Service.SetProjectTitle(name, { kind: titleKinds[kind], prefixes }) as Promise<Project>),
  setProjectPlanPatterns: (name, patterns) =>
    written(Service.SetProjectPlanPatterns(name, patterns) as Promise<Project>),
  removeProject: (name, withOpenTasks) => written(Service.RemoveProject(name, withOpenTasks) as Promise<Removed>),
  tasks: ({ project, closed }) => Service.Tasks(project, closed) as Promise<Task[]>,
  task: (id) => Service.Task(id) as Promise<Task>,
  addTask: ({ project, title, body }) => written(Service.AddTask(project, title, body) as Promise<Task>),
  markTaskDone: (id) => written(Service.MarkTaskDone(id) as Promise<Task>),
  dropTask: (id) => written(Service.DropTask(id) as Promise<Task>),
  // Reading the files stores what was read, so the screens hear of it.
  refreshPlans: (project) => written(Service.RefreshPlans(project) as Promise<PlanReading[]>),
  plans: (project) => Service.Plans(project) as Promise<Plan[]>,
  planItem: (id) => Service.PlanItem(id) as Promise<Plan>,
  addTaskFromPlanItem: (id) => written(Service.AddTaskFromPlanItem(id) as Promise<Task>),
  // A capture stores what it found, so the screens hear of it.
  captureSessions: () => written(Service.CaptureSessions() as Promise<Capture>),
  sessions: (project, all) => Service.Sessions(project, all) as Promise<SessionList>,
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
