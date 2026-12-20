// The openings of pull requests this window starts, and how each goes as it
// runs.
import { useCallback, useEffect, useRef, useState } from "react";

import { startRun } from "./check";
import type { OpenStep } from "./core";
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

/** An opening this window started, as the Go side told it step by step. Nothing a program printed is in it. */
export interface OpenRun {
  /**
   * The measurements told so far, in the order they ran: the last one runs
   * while the push has not started. A retry that takes the run of its first
   * try has none.
   */
  measurements: OpenMeasurement[];
  /** The branch pushed once the measurements ended, and "" until then. */
  pushing: string;
  /** True once the opening ended and the working tree of its measurement is gone. */
  ended: boolean;
  /** Why the pull request was not opened, once the opening ended, and "" when it was. */
  error: string;
}

/** The openings this window started, and the way to start one. */
export interface Openings {
  /** The last opening this window started for each task, by its number, once it started. */
  runs: Partial<Record<number, OpenRun>>;
  /**
   * Opens the pull request of the card of a task, as alamino pr open does.
   * It answers once the opening has begun, so that its stop can be pressed
   * while it runs, or fails with why the Go side refused it. How the opening
   * goes and how it ends arrive in runs.
   */
  start: (task: number) => Promise<void>;
  /**
   * Forgets the last opening of a task once it ended, for a pull request
   * that turned up opened, by a retry or by the command: how an opening
   * before it ended says nothing of it any more.
   */
  forget: (task: number) => void;
}

/** The run of an opening after one more step. */
function after(run: OpenRun | undefined, told: OpenStep): OpenRun {
  // Each opening begins afresh, whatever the one before it left.
  const now: OpenRun =
    run === undefined || told.kind === "begun"
      ? {
          measurements: [],
          pushing: "",
          ended: false,
          error: "",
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

/**
 * Follows the openings this window starts, from the steps the Go side tells.
 * The app holds it, whichever screen is shown, so an opening that runs while
 * another screen is open is still followed when its pull request is shown
 * again.
 */
export function useOpenings(): Openings {
  const core = useCore();
  const [runs, setRuns] = useState<Partial<Record<number, OpenRun>>>({});
  // The start of each task whose opening was asked for and has not started yet.
  const starting = useRef(new Map<string, () => void>());

  useEffect(
    () =>
      core.onOpen((told) => {
        setRuns((before) => ({
          ...before,
          [told.task]: after(before[told.task], told),
        }));
        if (told.kind === "begun") {
          starting.current.get(String(told.task))?.();
        }
      }),
    [core],
  );

  const start = useCallback(
    (task: number) => startRun(starting.current, String(task), () => core.openPullRequest(task)),
    [core],
  );

  const forget = useCallback((task: number) => {
    setRuns((before) => {
      if (before[task]?.ended !== true) {
        return before;
      }
      return Object.fromEntries(Object.entries(before).filter(([told]) => told !== String(task)));
    });
  }, []);

  return { runs, start, forget };
}
