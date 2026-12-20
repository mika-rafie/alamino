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
import type * as qualityModels from "../bindings/github.com/mika-rafie/alamino/internal/quality";
import type * as recipeModels from "../bindings/github.com/mika-rafie/alamino/internal/recipe";
import type * as setupModels from "../bindings/github.com/mika-rafie/alamino/internal/setup";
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
 *
 * A lane is the one such constant that is not only its constants: besides the
 * backlog and done, a lane is a role of a pack, named from the pack data
 * (status.RoleLane), so it is any text, and no screen names the lane of a role.
 */
export type Listed<T> = [T] extends [(infer Item)[] | null]
  ? Listed<Item>[]
  : [T] extends [statusModels.Lane]
    ? string
    : T extends string
      ? `${T}`
      : T extends object
        ? { [Key in keyof T]: Listed<T[Key]> }
        : T;

/** The board: what waits on the person across the projects, then a band per project. */
export type Board = Listed<models.Board>;
/** The band of a project: its started cards with their steps, its lanes, and the work captured in it. */
export type ProjectBoard = Listed<models.ProjectBoard>;
/** A lane: the backlog, a role of a pack (with the pack it is of), or done. */
export type Lane = Listed<models.Lane>;
export type Task = Listed<models.Task>;
export type CapturedWork = Listed<models.CapturedWork>;
export type Status = Listed<statusModels.Status>;
export type Control = Listed<statusModels.Control>;
export type Action = Listed<statusModels.Action>;
export type TaskOrigin = Listed<models.TaskOrigin>;
/** One step of the line of a card: a role of its pack, the pull request, or the approval. */
export type Step = Listed<statusModels.Step>;
/** Where a step stands: done, current, waiting on the person, failed, or not reached. */
export type StepState = Listed<statusModels.StepState>;
/** One thing about a task that waits on the person, as its status says it. */
export type Wait = Listed<statusModels.Wait>;
/** One thing that waits on the person, with the project and the task it is about. */
export type Attention = Listed<models.Attention>;
/** What a person is shown before they start a task: the packs, the default one, and the notice the command prints. */
export type Starting = Listed<models.Starting>;

/**
 * The pull request of the card of a task, as alamino pr show --json prints
 * it: what the app recorded, what GitHub said when it was asked (null when
 * it was not), where it stands and every control. Its lists are never null.
 */
export type PullRequest = Listed<models.PullRequest>;
/** What GitHub said of a pull request at one moment. All of it is text from outside. */
export type OnGitHub = Listed<models.OnGitHub>;
/** One check GitHub reports on the head of a pull request. */
export type PullRequestCheck = Listed<models.Check>;
/** One workflow run GitHub started for the merge commit. */
export type WorkflowRun = Listed<models.WorkflowRun>;
/** What a send back did, as alamino pr send-back --json prints it, with the pull request after it. */
export type SentBack = Listed<models.SentBack>;
/**
 * What an update of a card from its base did, as alamino pr update --json
 * prints it: what it merged, or that it had nothing to merge, the files of a
 * conflict and the role given it, and the pull request after it.
 */
export type Update = Listed<models.Update>;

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

/**
 * The setup recipe of a project, as alamino recipe show --json prints it: the
 * person's, or the proposed one while they changed nothing, with its status,
 * every control and its last check. Its lists are never null
 * (TestARecipeIsWrittenAsJSONTheWindowCanLoopOver in internal/core).
 */
export type ProjectRecipe = Listed<models.ProjectRecipe>;
/** The folders of a recipe with their commands, and the files it copies. */
export type Recipe = Listed<recipeModels.Recipe>;
/** The install, test and lint commands of one folder of a recipe. */
export type RecipeFolder = Listed<recipeModels.Folder>;
/** The last check of a recipe: what came of each command in a fresh working tree. */
export type RecipeCheck = Listed<models.RecipeCheck>;
/** One command of a check as it ran. What it printed is in the log only. */
export type CheckedCommand = Listed<setupModels.Command>;
/**
 * One step of a check of a recipe that this window started, told by the Go
 * side as it happens: the check started, a command started or ended, or the
 * check ended, with why nothing was kept when nothing was. Nothing a command
 * printed is in it. It is bridge.CheckStep, whose shape
 * TestACheckStepIsWrittenAsThePageReadsIt pins, typed here by hand because
 * the bindings do not see an event.
 */
export interface CheckStep {
  /** The project whose recipe is checked. */
  project: string;
  kind: "started" | "running" | "ran" | "ended";
  /** The commit the working tree holds, told when the check started. */
  commit: string;
  /** The file the commands print to, told when the check started. */
  log: string;
  /** The place of the command in the order the commands run, from 0. */
  index: number;
  /** The command that started or ended, with the outcome "running" while it runs, and null for the other steps. */
  command: CheckedCommand | null;
  /** Why the check kept nothing, told when it ended, and "" when its outcome was kept. */
  error: string;
}
/**
 * Where the quality tools stand, as alamino tools status --json prints it:
 * the Python they run on, the grammars that are there, what a measurement
 * needs that is not, and every control. Its lists are never null.
 */
export type Tools = Listed<models.Tools>;
/**
 * One step of a setup of the tools: what it does, whether it ran (false for
 * a step that had nothing to do, or one that runs now), and how long it took.
 * It is qualitytools.Step, which only an event carries, so it is typed here
 * by hand and pinned by TestASetupStepAndAMeasureStepAreWrittenAsThePageReadsIt.
 */
export interface ToolsSetupStep {
  name: string;
  done: boolean;
  millis: number;
}
/**
 * Whether a project can be measured now and its last samples, the last
 * measured first, as alamino quality show --json prints it.
 */
export type Quality = Listed<models.Quality>;
/** What one measurement found at one commit. A score that was not taken is null, never 0. */
export type Sample = Listed<models.Sample>;
/** The scores of a sample. */
export type Scores = Listed<qualityModels.Scores>;
/** What came of one run of a quality tool. */
export type ToolRun = Listed<models.ToolRun>;
/** A function with its CRAP score. */
export type ScoredFunction = Listed<qualityModels.Function>;
/** Two pieces of code shaped alike. */
export type Duplicate = Listed<qualityModels.Duplicate>;
/** A function where mutator tried its mutants. */
export type MutatedForm = Listed<qualityModels.Form>;

/**
 * One step of a setup of the tools that this window started, told by the Go
 * side as it happens: the setup started, a step started or ended, or the
 * setup ended, with why it did not end well when it did not. Nothing a
 * program printed is in it. It is bridge.SetupStep, whose shape
 * TestASetupStepAndAMeasureStepAreWrittenAsThePageReadsIt pins, typed here by
 * hand because the bindings do not see an event.
 */
export interface SetupStep {
  kind: "started" | "running" | "ran" | "ended";
  /** The file the setup prints to, told when it started. */
  log: string;
  /** The place of the step in the order the steps run, from 0. */
  index: number;
  /** The step that started or ended, and null for the other kinds. */
  step: ToolsSetupStep | null;
  /** Why the setup did not end well, told when it ended, and "" when it did. */
  error: string;
}

/**
 * One step of a measurement that this window started, told by the Go side as
 * it happens: a command of the recipe, then a run of each tool, as each
 * starts and ends. Nothing a command or a tool printed is in it. It is
 * bridge.MeasureStep, pinned by the same test.
 */
export interface MeasureStep {
  /** The project measured. */
  project: string;
  kind: "started" | "running" | "ran" | "ended";
  /** The commit the working tree holds, told when the measurement started. */
  commit: string;
  /** The file the commands and the tools print to, told when the measurement started. */
  log: string;
  /** The place of the command or the run in the order they run, the commands first, from 0. */
  index: number;
  /** The command of the recipe that started or ended, or null. */
  command: CheckedCommand | null;
  /** The run of a tool that started or ended, with the outcome "running" while it runs, or null. */
  tool: ToolRun | null;
  /** Why the measurement kept nothing, told when it ended, and "" when it kept its sample. */
  error: string;
}

/**
 * One step of an opening of a pull request that this window started, or of
 * an update of a card from its base, told by the Go side as it happens: a
 * measurement started (the commit the card started from when it is measured,
 * then the final commit), a command of the recipe or a run of a tool started
 * or ended, the push started, or the opening ended, with why the pull request
 * was not opened when it was not. Nothing a command or a tool printed is in
 * it. It is bridge.OpenStep, whose shape TestAnOpenStepIsWrittenAsThePageReadsIt
 * pins.
 */
export interface OpenStep {
  /** The task whose pull request is opened. */
  task: number;
  /** True for a step of an update of the card from its base, which merges the default branch into it first. */
  fromBase: boolean;
  /**
   * "begun" first, once the opening is under way and before any measurement,
   * as a retry that takes the run of its first try measures nothing; then
   * "started" as each measurement starts, "running" and "ran", "pushing",
   * and "ended" for every opening that began.
   */
  kind: "begun" | "started" | "running" | "ran" | "pushing" | "ended";
  /** The commit the working tree of a measurement holds, told when it started. */
  commit: string;
  /** The file the commands and the tools of a measurement print to, told when it started. */
  log: string;
  /** The place of the command or the run in the order they run in one measurement, from 0. */
  index: number;
  /** The command of the recipe that started or ended, or null. */
  command: CheckedCommand | null;
  /** The run of a tool that started or ended, or null. */
  tool: ToolRun | null;
  /** The branch pushed, told when the push started. */
  branch: string;
  /** Why the pull request was not opened, or the card not updated, told when it ended, and "" when it was. */
  error: string;
}

/** The files git ignores in the checkout of a project, which a recipe could copy. */
export type CopyCandidates = Listed<models.CopyCandidates>;
export type CopyCandidate = Listed<models.CopyCandidate>;

/** The commands of each step of a folder of a recipe, each one line for a shell. */
export interface FolderCommands {
  install: string[];
  test: string[];
  lint: string[];
}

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

/**
 * The event the Go side sends for each step of a check this window started.
 * It is desktop.CheckEvent, kept the same by the same test.
 */
const checkEvent = "alamino:check";

/**
 * The events the Go side sends for each step of a setup of the tools and of
 * a measurement this window started. They are desktop.SetupEvent and
 * desktop.MeasureEvent, kept the same by the same test.
 */
const setupEvent = "alamino:setup";
const measureEvent = "alamino:measure";

/**
 * The event the Go side sends for each step of an opening of a pull request
 * this window started, and of an update of a card from its base. It is
 * desktop.OpenEvent, kept the same by the same test.
 */
const openEvent = "alamino:open";

/** The kinds of step that start or end a check, a setup, a measurement or an opening, which change what the screens show. */
function startsOrEnds(step: { kind: string }): boolean {
  return step.kind === "begun" || step.kind === "started" || step.kind === "ended";
}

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
  /** What a person is shown before they start a task: the packs this program carries, the default one, and the notice alamino task start prints. */
  starting(): Promise<Starting>;
  /**
   * Starts a task with a pack, as alamino task start does with --pack. An
   * empty pack is the one the command takes when none is named. Refused when
   * its control is disabled.
   */
  startTask(id: number, pack: string): Promise<Task>;
  /** Answers the first question a role of a started task asked, as alamino card answer does. Refused when its control is disabled. */
  answerTask(id: number, answer: string): Promise<Task>;
  /** Runs again the step of a started task that failed, as alamino card retry does. Refused when its control is disabled. */
  retryTask(id: number): Promise<Task>;
  /**
   * The pull request of the card of a task as GitHub has it now, as alamino
   * pr show prints it. Once the pull request is opened it asks GitHub, so a
   * screen calls it when it opens and when asked, never on every change.
   */
  showPullRequest(task: number): Promise<PullRequest>;
  /**
   * Opens the pull request of a card that went down its whole pack, as
   * alamino pr open does, and answers once the opening has ended. Each step
   * is told to onOpen as it happens. Refused when its control is disabled.
   */
  openPullRequest(task: number): Promise<PullRequest>;
  /**
   * Stops the opening or the update from base this window started, and
   * answers once the working tree of its measurement is gone.
   */
  stopOpening(task: number): Promise<PullRequest>;
  /** Calls listener with each step of an opening or an update from base this window started, and returns the function that stops it. */
  onOpen(listener: (step: OpenStep) => void): () => void;
  /**
   * Posts the person's comment on the pull request of the card of a task and
   * gives the card back to its pack with it, as alamino pr send-back does.
   * The Go side refuses an empty comment, and the whole send back when its
   * control is disabled.
   */
  sendBack(task: number, comment: string): Promise<SentBack>;
  /**
   * Merges the default branch into the card of an open pull request, as
   * alamino pr update does, and answers once the update has ended, with what
   * it did. Each step is told to onOpen as an opening's is, marked fromBase.
   * Refused when its control is disabled.
   */
  updateFromBase(task: number): Promise<Update>;
  /**
   * Merges the pull request of the card of a task, as alamino pr approve
   * --yes does, at the head and under the subject the window showed. A pull
   * request that changed since is refused.
   */
  approvePullRequest(task: number, head: string, subject: string): Promise<PullRequest>;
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
  /** The setup recipe of a project, as alamino recipe show prints it. */
  recipe(project: string): Promise<ProjectRecipe>;
  /** What alamino proposes for a project now, whatever the person made of it, as --proposed shows. */
  proposedRecipe(project: string): Promise<ProjectRecipe>;
  /** What a person is told before they confirm a recipe, sentence by sentence, as alamino recipe confirm prints it. */
  recipeNotice(): Promise<string[]>;
  /**
   * Gives a folder of a recipe the commands of each step, in place of the ones
   * it had, as alamino recipe set --folder does with --install, --test and
   * --lint. A folder the recipe does not have is added.
   */
  setRecipeFolder(project: string, folder: string, commands: FolderCommands): Promise<ProjectRecipe>;
  /** Takes a folder out of a recipe, as alamino recipe set --drop-folder does. */
  dropRecipeFolder(project: string, folder: string): Promise<ProjectRecipe>;
  /** Names the files a recipe copies, in place of the ones named before, as alamino recipe set --copy does. */
  setRecipeCopy(project: string, files: string[]): Promise<ProjectRecipe>;
  /** Forgets the person's recipe, so the project has the proposed one again, as alamino recipe reset does. */
  resetRecipe(project: string): Promise<ProjectRecipe>;
  /** The files git ignores in the checkout of a project, as alamino recipe files prints them. Only names are read. */
  copyCandidates(project: string): Promise<CopyCandidates>;
  /**
   * Lets a recipe be run as it is, as alamino recipe confirm does with the
   * fingerprint of the recipe that was shown. A recipe that changed since is
   * refused.
   */
  confirmRecipe(project: string, fingerprint: string): Promise<ProjectRecipe>;
  /**
   * Tries the confirmed recipe in a fresh working tree that is removed
   * afterwards, as alamino recipe check does, and answers once the check has
   * ended, with the check it kept. Each step is told to onCheck as it
   * happens. Refused while a check of the project runs, here or in the
   * command, and for a recipe that is not confirmed as it is.
   */
  checkRecipe(project: string): Promise<ProjectRecipe>;
  /**
   * Stops the check this window started, and answers once it has ended and
   * its working tree is gone. A stopped check keeps nothing. Refused for a
   * check the command runs, which only the command stops.
   */
  stopCheck(project: string): Promise<ProjectRecipe>;
  /** Calls listener with each step of a check this window started, and returns the function that stops it. */
  onCheck(listener: (step: CheckStep) => void): () => void;
  /** Where the quality tools stand, as alamino tools status prints it. */
  tools(): Promise<Tools>;
  /** What a person is told before a setup of the tools, sentence by sentence, as alamino tools setup prints it. */
  toolsNotice(): Promise<string[]>;
  /**
   * Sets the quality tools up, as alamino tools setup does: the one call that
   * reaches PyPI and the host of the grammars. It answers once the setup has
   * ended, with where the tools stand, and each step is told to onSetup as it
   * happens. Refused when the status disables it.
   */
  setUpTools(): Promise<Tools>;
  /** Stops the setup this window started, and answers once it has ended. What it finished is kept. */
  stopSetup(): Promise<Tools>;
  /** Calls listener with each step of a setup this window started, and returns the function that stops it. */
  onSetup(listener: (step: SetupStep) => void): () => void;
  /** Whether a project can be measured and its last samples, as alamino quality show prints them. */
  quality(project: string): Promise<Quality>;
  /**
   * Measures a project at the head of its default branch, as alamino quality
   * measure does, and answers once the measurement has ended, with the sample
   * it kept. Each step is told to onMeasure as it happens. Refused when the
   * status disables it.
   */
  measureQuality(project: string): Promise<Sample>;
  /** Stops the measurement this window started, and answers once its working tree is gone. It keeps nothing. */
  stopMeasurement(project: string): Promise<Quality>;
  /** Calls listener with each step of a measurement this window started, and returns the function that stops it. */
  onMeasure(listener: (step: MeasureStep) => void): () => void;
  /**
   * Calls listener each time something the window shows may have changed,
   * by the alamino command or by this window, and returns the function that
   * stops it. A write made in this window calls it as soon as it succeeds,
   * and so does a check, a setup, a measurement or an opening this window
   * started as it starts and as it ends.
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
  starting: () => Service.Starting() as Promise<Starting>,
  startTask: (id, pack) => written(Service.StartTask(id, pack) as Promise<Task>),
  answerTask: (id, answer) => written(Service.AnswerTask(id, answer) as Promise<Task>),
  retryTask: (id) => written(Service.RetryTask(id) as Promise<Task>),
  // Showing records a merge GitHub reports, which the Go side's look at the
  // database tells of: telling the screens here would read again a screen
  // that shows it.
  showPullRequest: (task) => Service.ShowPullRequest(task) as Promise<PullRequest>,
  // An opening keeps its pull request, so the screens hear of it.
  openPullRequest: (task) => written(Service.OpenPullRequest(task) as Promise<PullRequest>),
  stopOpening: (task) => written(Service.StopOpening(task) as Promise<PullRequest>),
  onOpen: (listener) =>
    Events.On(openEvent, (event) => {
      listener(event.data as OpenStep);
    }),
  // A send back and an update change what is recorded of the card, so the screens hear of it.
  sendBack: (task, comment) => written(Service.SendBack(task, comment) as Promise<SentBack>),
  updateFromBase: (task) => written(Service.UpdateFromBase(task) as Promise<Update>),
  approvePullRequest: (task, head, subject) =>
    written(Service.ApprovePullRequest(task, head, subject) as Promise<PullRequest>),
  // Reading the files stores what was read, so the screens hear of it.
  refreshPlans: (project) => written(Service.RefreshPlans(project) as Promise<PlanReading[]>),
  plans: (project) => Service.Plans(project) as Promise<Plan[]>,
  planItem: (id) => Service.PlanItem(id) as Promise<Plan>,
  addTaskFromPlanItem: (id) => written(Service.AddTaskFromPlanItem(id) as Promise<Task>),
  // A capture stores what it found, so the screens hear of it.
  captureSessions: () => written(Service.CaptureSessions() as Promise<Capture>),
  sessions: (project, all) => Service.Sessions(project, all) as Promise<SessionList>,
  recipe: (project) => Service.Recipe(project) as Promise<ProjectRecipe>,
  proposedRecipe: (project) => Service.ProposedRecipe(project) as Promise<ProjectRecipe>,
  recipeNotice: () => Service.RecipeNotice() as Promise<string[]>,
  setRecipeFolder: (project, folder, { install, test, lint }) =>
    written(Service.SetRecipeFolder(project, folder, install, test, lint) as Promise<ProjectRecipe>),
  dropRecipeFolder: (project, folder) => written(Service.DropRecipeFolder(project, folder) as Promise<ProjectRecipe>),
  setRecipeCopy: (project, files) => written(Service.SetRecipeCopy(project, files) as Promise<ProjectRecipe>),
  resetRecipe: (project) => written(Service.ResetRecipe(project) as Promise<ProjectRecipe>),
  copyCandidates: (project) => Service.CopyCandidates(project) as Promise<CopyCandidates>,
  confirmRecipe: (project, fingerprint) =>
    written(Service.ConfirmRecipe(project, fingerprint) as Promise<ProjectRecipe>),
  // A check keeps what came of it, so the screens hear of it.
  checkRecipe: (project) => written(Service.CheckRecipe(project) as Promise<ProjectRecipe>),
  stopCheck: (project) => written(Service.StopCheck(project) as Promise<ProjectRecipe>),
  onCheck: (listener) =>
    Events.On(checkEvent, (event) => {
      listener(event.data as CheckStep);
    }),
  tools: () => Service.Tools() as Promise<Tools>,
  toolsNotice: () => Service.ToolsNotice() as Promise<string[]>,
  // A setup changes what the tools are, so the screens hear of it.
  setUpTools: () => written(Service.SetUpTools() as Promise<Tools>),
  stopSetup: () => written(Service.StopSetup() as Promise<Tools>),
  onSetup: (listener) =>
    Events.On(setupEvent, (event) => {
      listener(event.data as SetupStep);
    }),
  quality: (project) => Service.Quality(project) as Promise<Quality>,
  // A measurement keeps its sample, so the screens hear of it.
  measureQuality: (project) => written(Service.MeasureQuality(project) as Promise<Sample>),
  stopMeasurement: (project) => written(Service.StopMeasurement(project) as Promise<Quality>),
  onMeasure: (listener) =>
    Events.On(measureEvent, (event) => {
      listener(event.data as MeasureStep);
    }),
  onChange: (listener) => {
    const own = () => {
      listener();
    };
    changedHere.add(own);
    const stop = Events.On(changedEvent, own);
    // A check, a setup, a measurement or an opening this window started that
    // starts or ends changes a status at once, and the Go side's look at the locks
    // would tell of it only later.
    const stopSteps = [checkEvent, setupEvent, measureEvent, openEvent].map((name) =>
      Events.On(name, (event) => {
        if (startsOrEnds(event.data as { kind: string })) {
          own();
        }
      }),
    );
    return () => {
      changedHere.delete(own);
      stop();
      for (const stopStep of stopSteps) {
        stopStep();
      }
    };
  },
  openExternal: (address) => Service.OpenExternal(address),
  reportViolation: (violation) => Service.ReportViolation(violation),
};
