// The checks of a recipe this window starts, and how each goes as it runs.
import { useCallback, useEffect, useRef, useState } from "react";

import type { CheckedCommand, CheckStep } from "./core";
import { useCore } from "./CoreContext";

/** A check this window started, as the Go side told it step by step. Nothing a command printed is in it. */
export interface CheckRun {
  /** The commit the working tree holds. */
  commit: string;
  /** The file the commands print to. */
  log: string;
  /** Each command told so far, in the order they run: "running" while it runs, then what came of it. */
  commands: CheckedCommand[];
  /** True once the check ended and its working tree is gone. */
  ended: boolean;
  /** Why the check kept nothing, once it ended, and "" when it kept its outcome. */
  error: string;
}

/** The checks this window started, and the way to start one. */
export interface Checks {
  /** The last check this window started of each project, by the name of the project, once it started. */
  runs: Partial<Record<string, CheckRun>>;
  /**
   * Starts a check of the recipe of a project, as alamino recipe check does.
   * It answers once the check has started, so that its stop can be pressed
   * while it runs, or fails with why the Go side refused it. How the check
   * goes and how it ends arrive in runs.
   */
  start: (project: string) => Promise<void>;
}

/** The run of a check after one more step. */
function after(run: CheckRun | undefined, step: CheckStep): CheckRun {
  const before = run ?? { commit: "", log: "", commands: [], ended: false, error: "" };
  switch (step.kind) {
    case "started":
      return { commit: step.commit, log: step.log, commands: [], ended: false, error: "" };
    case "running":
    case "ran": {
      if (step.command === null) {
        return before;
      }
      const commands = [...before.commands];
      commands[step.index] = step.command;
      return { ...before, commands };
    }
    case "ended":
      return { ...before, ended: true, error: step.error };
  }
}

/**
 * Follows the checks this window starts, from the steps the Go side tells.
 * The app holds it, whichever screen is shown, so a check that runs while
 * another screen is open is still followed when the recipes are shown again.
 */
export function useChecks(): Checks {
  const core = useCore();
  const [runs, setRuns] = useState<Partial<Record<string, CheckRun>>>({});
  // The start of each project whose check was asked for and has not started yet.
  const starting = useRef(new Map<string, () => void>());

  useEffect(
    () =>
      core.onCheck((step) => {
        setRuns((before) => ({ ...before, [step.project]: after(before[step.project], step) }));
        if (step.kind === "started") {
          starting.current.get(step.project)?.();
        }
      }),
    [core],
  );

  const start = useCallback(
    (project: string) =>
      new Promise<void>((resolve, reject) => {
        // Only this start is forgotten, and not one asked for after it.
        const forget = () => {
          if (starting.current.get(project) === started) {
            starting.current.delete(project);
          }
        };
        const started = () => {
          forget();
          resolve();
        };
        starting.current.set(project, started);
        // A check that started has already answered: how it ended is told
        // by its last step, whatever the call answers then.
        core.checkRecipe(project).then(started, (error: unknown) => {
          forget();
          reject(error instanceof Error ? error : new Error(String(error)));
        });
      }),
    [core],
  );

  return { runs, start };
}
