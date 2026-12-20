// The openings of pull requests this window starts, and the updates of a
// card from its base, and how each goes as it runs.
import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { startRun } from "./check";
import type { OpenStep, Update } from "./core";
import { useCore } from "./CoreContext";
import type { Measured } from "./toolruns";

/** One measurement of an opening: the commit of a fresh working tree, and what ran in it. */
export interface OpenMeasurement {
  /** The commit the working tree holds. */
  commit: string;
  /** The file the commands and the tools print to. */
  log: string;
  /** Each command and run of a tool told so far, in the order they run: "running" while it runs, then what came of it. */
  ran: Measured[];
}

/**
 * An opening this window started, or an update of a card from its base, as
 * the Go side told it step by step. Nothing a program printed is in it.
 */
export interface OpenRun {
  /** Counts the runs of the task this window followed, so a run that begins afresh is told from the one before it. */
  seq: number;
  /** True for an update of the card from its base, which merges the default branch into it first. */
  fromBase: boolean;
  /** True for an opening that brings an opened pull request up to date, as the window started it. */
  opened: boolean;
  /**
   * The measurements told so far, in the order they ran: the last one runs
   * while the push has not started. A retry that takes the run of its first
   * try has none, and so has an update that merged nothing or met a conflict.
   */
  measurements: OpenMeasurement[];
  /** The branch pushed once the measurements ended, and "" until then. */
  pushing: string;
  /** True once the run ended and the working tree of its measurement is gone. */
  ended: boolean;
  /** Why the pull request was not opened, or the card not updated, once the run ended, and "" when it was. */
  error: string;
  /** What an update did, once the Go side answered it, and null until then and for an opening. */
  outcome: Update | null;
}

/** The openings and the updates this window started, and the ways to start one. */
export interface Openings {
  /** The last opening or update this window started for each task, by its number, once it started. */
  runs: Partial<Record<number, OpenRun>>;
  /**
   * Opens the pull request of the card of a task, as alamino pr open does,
   * or brings it up to date when opened says it is opened. It answers once
   * the opening has begun, so that its stop can be pressed while it runs, or
   * fails with why the Go side refused it. How the opening goes and how it
   * ends arrive in runs.
   */
  start: (task: number, opened?: boolean) => Promise<void>;
  /**
   * Merges the default branch into the card of a task, as alamino pr update
   * does. It answers once the update has begun, so that its stop can be
   * pressed while it runs, or fails with why the Go side refused it. How it
   * goes, how it ends and what it did arrive in runs.
   */
  update: (task: number) => Promise<void>;
  /**
   * Forgets the last opening of a task once it ended, for a pull request
   * that turned up opened, by a retry or by the command: how an opening
   * before it ended says nothing of it any more. How an update, or an
   * opening that brought an opened pull request up to date, ended is kept
   * until it is dismissed, since its pull request was opened all along.
   */
  forget: (task: number) => void;
  /** Forgets the last opening or update of a task once it ended, whatever it was. */
  dismiss: (task: number) => void;
}

/**
 * The run of an opening or an update after one more step. opened says the
 * pull request was opened when the window started the run, and seq counts
 * the runs of the task that began, this one with them.
 */
function after(run: OpenRun | undefined, told: OpenStep, opened: boolean, seq: number): OpenRun {
  // Each run begins afresh, whatever the one before it left.
  const now: OpenRun =
    run === undefined || told.kind === "begun"
      ? {
          seq,
          fromBase: told.fromBase,
          opened: !told.fromBase && opened,
          measurements: [],
          pushing: "",
          ended: false,
          error: "",
          outcome: null,
        }
      : run;
  switch (told.kind) {
    case "begun":
      return now;
    case "started":
      return {
        ...now,
        measurements: [...now.measurements, { commit: told.commit, log: told.log, ran: [] }],
      };
    case "running":
    case "ran": {
      const last = now.measurements.at(-1);
      const item: Measured | null =
        told.command !== null
          ? { command: told.command, tool: null }
          : told.tool !== null
            ? { command: null, tool: told.tool }
            : null;
      if (last === undefined || item === null) {
        return now;
      }
      const ran = [...last.ran];
      ran[told.index] = item;
      return {
        ...now,
        measurements: [...now.measurements.slice(0, -1), { ...last, ran }],
      };
    }
    case "pushing":
      return { ...now, pushing: told.branch };
    case "ended":
      return { ...now, ended: true, error: told.error };
  }
}

/** The runs without the one of a task, when goes says it goes. */
function without(
  runs: Partial<Record<number, OpenRun>>,
  task: number,
  goes: (run: OpenRun) => boolean,
): Partial<Record<number, OpenRun>> {
  const run = runs[task];
  if (run === undefined || !goes(run)) {
    return runs;
  }
  return Object.fromEntries(Object.entries(runs).filter(([told]) => told !== String(task)));
}

/** What the Go side answered for an update of a task, and how many runs of the task had begun when it was asked. */
interface Answer {
  since: number;
  done: Update;
}

/** The answers without the one of a task. */
function withoutAnswer(answers: Partial<Record<number, Answer>>, task: number): Partial<Record<number, Answer>> {
  if (answers[task] === undefined) {
    return answers;
  }
  return Object.fromEntries(Object.entries(answers).filter(([asked]) => asked !== String(task)));
}

/**
 * Follows the openings and the updates this window starts, from the steps the
 * Go side tells. The app holds it, whichever screen is shown, so a run that
 * goes on while another screen is open is still followed when its pull
 * request is shown again.
 */
export function useOpenings(): Openings {
  const core = useCore();
  const [told, setTold] = useState<Partial<Record<number, OpenRun>>>({});
  // The answer of the last update of each task, which belongs to the first
  // update that began after it was asked, whether its answer or its first
  // step came first.
  const [answers, setAnswers] = useState<Partial<Record<number, Answer>>>({});
  // How many runs of each task began.
  const begun = useRef(new Map<number, number>());
  // The start of each task whose run was asked for and has not begun yet.
  const starting = useRef(new Map<string, () => void>());
  // Whether the pull request of each task was opened when the window last started its opening.
  const opened = useRef(new Map<number, boolean>());

  useEffect(
    () =>
      core.onOpen((step) => {
        const wasOpened = opened.current.get(step.task) ?? false;
        if (step.kind === "begun") {
          begun.current.set(step.task, (begun.current.get(step.task) ?? 0) + 1);
        }
        const seq = begun.current.get(step.task) ?? 0;
        setTold((before) => ({
          ...before,
          [step.task]: after(before[step.task], step, wasOpened, seq),
        }));
        if (step.kind === "begun") {
          starting.current.get(String(step.task))?.();
        }
      }),
    [core],
  );

  const start = useCallback(
    (task: number, wasOpened = false) => {
      opened.current.set(task, wasOpened);
      return startRun(starting.current, String(task), () => core.openPullRequest(task));
    },
    [core],
  );

  const update = useCallback(
    (task: number) => {
      const since = begun.current.get(task) ?? 0;
      setAnswers((before) => withoutAnswer(before, task));
      return startRun(starting.current, String(task), () =>
        core.updateFromBase(task).then((done) => {
          // The answer comes once the update ended, and its steps may still
          // be on their way, its first one too: it is kept apart, and
          // joined to the run it began.
          setAnswers((before) => ({ ...before, [task]: { since, done } }));
          return done;
        }),
      );
    },
    [core],
  );

  const runs = useMemo(() => {
    const joined = { ...told };
    for (const [task, answer] of Object.entries(answers)) {
      const run = joined[Number(task)];
      if (answer !== undefined && run?.fromBase === true && run.seq > answer.since) {
        joined[Number(task)] = { ...run, outcome: answer.done };
      }
    }
    return joined;
  }, [told, answers]);

  const forget = useCallback((task: number) => {
    setTold((before) => without(before, task, (run) => run.ended && !run.fromBase && !run.opened));
  }, []);

  const dismiss = useCallback((task: number) => {
    setTold((before) => without(before, task, (run) => run.ended));
    setAnswers((before) => withoutAnswer(before, task));
  }, []);

  return { runs, start, update, forget, dismiss };
}
