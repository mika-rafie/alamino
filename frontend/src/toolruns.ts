// The setups of the quality tools and the measurements this window starts,
// and how each goes as it runs.
import { useCallback, useEffect, useRef, useState } from "react";

import { startRun } from "./check";
import type { CheckedCommand, MeasureStep, SetupStep, ToolRun, ToolsSetupStep } from "./core";
import { useCore } from "./CoreContext";

/** A setup this window started, as the Go side told it step by step. Nothing a program printed is in it. */
export interface SetupRun {
  /** The file the setup prints to. */
  log: string;
  /** Each step told so far, in the order they run, with whether it ran and how it stands now. */
  steps: { step: ToolsSetupStep; running: boolean }[];
  /** True once the setup ended. */
  ended: boolean;
  /** Why the setup did not end well, once it ended, and "" when it did. */
  error: string;
}

/** One thing a measurement ran: a command of the recipe, or a run of a tool. */
export type Measured = { command: CheckedCommand; tool: null } | { command: null; tool: ToolRun };

/** A measurement this window started, as the Go side told it step by step. Nothing a program printed is in it. */
export interface MeasureRun {
  /** The commit the working tree holds. */
  commit: string;
  /** The file the commands and the tools print to. */
  log: string;
  /** Each command and run of a tool told so far, in the order they run: "running" while it runs, then what came of it. */
  ran: Measured[];
  /** True once the measurement ended and its working tree is gone. */
  ended: boolean;
  /** Why the measurement kept nothing, once it ended, and "" when it kept its sample. */
  error: string;
}

/** The setups and measurements this window started, and the way to start one. */
export interface ToolRuns {
  /** The last setup this window started, once it started. */
  setup: SetupRun | undefined;
  /** The last measurement this window started of each project, by the name of the project, once it started. */
  measures: Partial<Record<string, MeasureRun>>;
  /**
   * Starts a setup of the tools, as alamino tools setup does. It answers
   * once the setup has started, or fails with why the Go side refused it.
   */
  setUp: () => Promise<void>;
  /**
   * Starts a measurement of a project, as alamino quality measure does. It
   * answers once the measurement has started, or fails with why the Go side
   * refused it.
   */
  measure: (project: string) => Promise<void>;
}

/** The run of a setup after one more step. */
function afterSetup(run: SetupRun | undefined, told: SetupStep): SetupRun {
  const before = run ?? { log: "", steps: [], ended: false, error: "" };
  switch (told.kind) {
    case "started":
      return { log: told.log, steps: [], ended: false, error: "" };
    case "running":
    case "ran": {
      if (told.step === null) {
        return before;
      }
      const steps = [...before.steps];
      steps[told.index] = { step: told.step, running: told.kind === "running" };
      return { ...before, steps };
    }
    case "ended":
      return { ...before, ended: true, error: told.error };
  }
}

/** The run of a measurement after one more step. */
function afterMeasure(run: MeasureRun | undefined, told: MeasureStep): MeasureRun {
  const before = run ?? { commit: "", log: "", ran: [], ended: false, error: "" };
  switch (told.kind) {
    case "started":
      return { commit: told.commit, log: told.log, ran: [], ended: false, error: "" };
    case "running":
    case "ran": {
      const item: Measured | null =
        told.command !== null
          ? { command: told.command, tool: null }
          : told.tool !== null
            ? { command: null, tool: told.tool }
            : null;
      if (item === null) {
        return before;
      }
      const ran = [...before.ran];
      ran[told.index] = item;
      return { ...before, ran };
    }
    case "ended":
      return { ...before, ended: true, error: told.error };
  }
}

/** The key of the start of a setup, which no project is named. */
const setupKey = "";

/**
 * Follows the setups and measurements this window starts, from the steps the
 * Go side tells. The app holds it, whichever screen is shown, so one that
 * runs while another screen is open is still followed when the quality is
 * shown again.
 */
export function useToolRuns(): ToolRuns {
  const core = useCore();
  const [setup, setSetup] = useState<SetupRun | undefined>(undefined);
  const [measures, setMeasures] = useState<Partial<Record<string, MeasureRun>>>({});
  // The start of each run that was asked for and has not started yet: the
  // setup under "", a measurement under the name of its project.
  const settingUp = useRef(new Map<string, () => void>());
  const measuring = useRef(new Map<string, () => void>());

  useEffect(() => {
    const stopSetup = core.onSetup((told) => {
      setSetup((before) => afterSetup(before, told));
      if (told.kind === "started") {
        settingUp.current.get(setupKey)?.();
      }
    });
    const stopMeasure = core.onMeasure((told) => {
      setMeasures((before) => ({ ...before, [told.project]: afterMeasure(before[told.project], told) }));
      if (told.kind === "started") {
        measuring.current.get(told.project)?.();
      }
    });
    return () => {
      stopSetup();
      stopMeasure();
    };
  }, [core]);

  const setUp = useCallback(() => startRun(settingUp.current, setupKey, () => core.setUpTools()), [core]);
  const measure = useCallback(
    (project: string) => startRun(measuring.current, project, () => core.measureQuality(project)),
    [core],
  );

  return { setup, measures, setUp, measure };
}
