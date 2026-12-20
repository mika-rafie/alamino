// A stand-in for the Go side, for the tests of a screen.
import type {
  About,
  Board,
  Capture,
  CheckStep,
  CopyCandidates,
  Core,
  MeasureStep,
  OpenStep,
  Plan,
  PlanReading,
  Project,
  ProjectRecipe,
  PullRequest,
  Quality,
  Removed,
  Sample,
  SentBack,
  SessionList,
  SetupStep,
  Starting,
  Task,
  Tools,
  Update,
} from "../core";

/** A call that never answers, for a screen that is still waiting. */
export function never<T>(): Promise<T> {
  return new Promise<T>(() => undefined);
}

export interface StandIn {
  core: Core;
  /** Sends the event the Go side sends when the data changed. */
  change(): void;
  /** Sends a step of a check, as the Go side does while a check this window started runs, and a change as it starts and ends. */
  step(step: CheckStep): void;
  /** Sends a step of a setup of the tools this window started, and a change as it starts and ends. */
  setupStep(step: SetupStep): void;
  /** Sends a step of a measurement this window started, and a change as it starts and ends. */
  measureStep(step: MeasureStep): void;
  /** Sends a step of an opening of a pull request or an update from base this window started, and a change as it starts and ends. */
  openStep(step: OpenStep): void;
  /** How many listeners of that event are there now. */
  listeners(): number;
}

/**
 * A Core that answers with what the test gives it. A call the test leaves out
 * never answers, and nothing is opened or recorded.
 *
 * As the real one does, a write that succeeds tells the listeners of a change
 * at once.
 */
type Following = "onChange" | "onCheck" | "onSetup" | "onMeasure" | "onOpen";

export function standIn(parts: Partial<Omit<Core, Following>> = {}): StandIn {
  const listening = new Set<() => void>();
  const following = new Set<(step: CheckStep) => void>();
  const settingUp = new Set<(step: SetupStep) => void>();
  const measuring = new Set<(step: MeasureStep) => void>();
  const opening = new Set<(step: OpenStep) => void>();
  const change = () => {
    for (const listener of listening) {
      listener();
    }
  };
  const written =
    <A extends unknown[], T>(write: (...args: A) => Promise<T>) =>
    (...args: A) =>
      write(...args).then((value) => {
        change();
        return value;
      });
  const given: Omit<Core, Following> = {
    about: () => never<About>(),
    board: () => never<Board>(),
    projects: () => never<Project[]>(),
    project: () => never<Project>(),
    addProject: () => never<Project | null>(),
    refreshProject: () => never<Project>(),
    setProjectMission: () => never<Project>(),
    setProjectTitle: () => never<Project>(),
    setProjectPlanPatterns: () => never<Project>(),
    removeProject: () => never<Removed>(),
    tasks: () => never<Task[]>(),
    task: () => never<Task>(),
    addTask: () => never<Task>(),
    markTaskDone: () => never<Task>(),
    dropTask: () => never<Task>(),
    starting: () => never<Starting>(),
    startTask: () => never<Task>(),
    answerTask: () => never<Task>(),
    retryTask: () => never<Task>(),
    showPullRequest: () => never<PullRequest>(),
    openPullRequest: () => never<PullRequest>(),
    stopOpening: () => never<PullRequest>(),
    approvePullRequest: () => never<PullRequest>(),
    sendBack: () => never<SentBack>(),
    updateFromBase: () => never<Update>(),
    refreshPlans: () => never<PlanReading[]>(),
    plans: () => never<Plan[]>(),
    planItem: () => never<Plan>(),
    addTaskFromPlanItem: () => never<Task>(),
    captureSessions: () => never<Capture>(),
    sessions: () => never<SessionList>(),
    recipe: () => never<ProjectRecipe>(),
    proposedRecipe: () => never<ProjectRecipe>(),
    recipeNotice: () => never<string[]>(),
    setRecipeFolder: () => never<ProjectRecipe>(),
    dropRecipeFolder: () => never<ProjectRecipe>(),
    setRecipeCopy: () => never<ProjectRecipe>(),
    resetRecipe: () => never<ProjectRecipe>(),
    copyCandidates: () => never<CopyCandidates>(),
    confirmRecipe: () => never<ProjectRecipe>(),
    checkRecipe: () => never<ProjectRecipe>(),
    stopCheck: () => never<ProjectRecipe>(),
    tools: () => never<Tools>(),
    toolsNotice: () => never<string[]>(),
    setUpTools: () => never<Tools>(),
    stopSetup: () => never<Tools>(),
    quality: () => never<Quality>(),
    measureQuality: () => never<Sample>(),
    stopMeasurement: () => never<Quality>(),
    openExternal: () => Promise.resolve(),
    reportViolation: () => Promise.resolve(),
    ...parts,
  };
  const core: Core = {
    ...given,
    addProject: written(given.addProject),
    refreshProject: written(given.refreshProject),
    setProjectMission: written(given.setProjectMission),
    setProjectTitle: written(given.setProjectTitle),
    setProjectPlanPatterns: written(given.setProjectPlanPatterns),
    removeProject: written(given.removeProject),
    addTask: written(given.addTask),
    markTaskDone: written(given.markTaskDone),
    dropTask: written(given.dropTask),
    startTask: written(given.startTask),
    answerTask: written(given.answerTask),
    retryTask: written(given.retryTask),
    openPullRequest: written(given.openPullRequest),
    stopOpening: written(given.stopOpening),
    approvePullRequest: written(given.approvePullRequest),
    sendBack: written(given.sendBack),
    updateFromBase: written(given.updateFromBase),
    refreshPlans: written(given.refreshPlans),
    addTaskFromPlanItem: written(given.addTaskFromPlanItem),
    captureSessions: written(given.captureSessions),
    setRecipeFolder: written(given.setRecipeFolder),
    dropRecipeFolder: written(given.dropRecipeFolder),
    setRecipeCopy: written(given.setRecipeCopy),
    resetRecipe: written(given.resetRecipe),
    confirmRecipe: written(given.confirmRecipe),
    checkRecipe: written(given.checkRecipe),
    stopCheck: written(given.stopCheck),
    setUpTools: written(given.setUpTools),
    stopSetup: written(given.stopSetup),
    measureQuality: written(given.measureQuality),
    stopMeasurement: written(given.stopMeasurement),
    onCheck: (listener) => {
      following.add(listener);
      return () => following.delete(listener);
    },
    onSetup: (listener) => {
      settingUp.add(listener);
      return () => settingUp.delete(listener);
    },
    onMeasure: (listener) => {
      measuring.add(listener);
      return () => measuring.delete(listener);
    },
    onOpen: (listener) => {
      opening.add(listener);
      return () => opening.delete(listener);
    },
    onChange: (listener) => {
      const own = () => {
        listener();
      };
      listening.add(own);
      return () => listening.delete(own);
    },
  };
  // As the real one does, a check that starts or ends is a change too.
  const step = (told: CheckStep) => {
    for (const listener of following) {
      listener(told);
    }
    if (told.kind === "started" || told.kind === "ended") {
      change();
    }
  };
  const setupStep = (told: SetupStep) => {
    for (const listener of settingUp) {
      listener(told);
    }
    if (told.kind === "started" || told.kind === "ended") {
      change();
    }
  };
  const measureStep = (told: MeasureStep) => {
    for (const listener of measuring) {
      listener(told);
    }
    if (told.kind === "started" || told.kind === "ended") {
      change();
    }
  };
  const openStep = (told: OpenStep) => {
    for (const listener of opening) {
      listener(told);
    }
    if (told.kind === "begun" || told.kind === "started" || told.kind === "ended") {
      change();
    }
  };
  return { core, change, step, setupStep, measureStep, openStep, listeners: () => listening.size };
}

/**
 * A registered project as the Go side sends it, not read yet unless the test
 * gives it a survey.
 */
export function aProject(name: string, parts: Partial<Project> = {}): Project {
  return {
    id: 1,
    name,
    host: "github.com",
    repo: `acme/${name}`,
    origin: `git@github.com:acme/${name}.git`,
    checkout: `/work/${name}`,
    defaultBranch: "main",
    mission: "",
    title: { kind: "conventional", prefixes: [] },
    survey: null,
    surveyedAt: "0001-01-01T00:00:00Z",
    createdAt: "2026-12-01T09:00:00Z",
    planPatterns: ["*_plan.md", "*next_step*.md"],
    ...parts,
  };
}
