import { useActs, type Ask } from "./acts";
import { Controls } from "./Controls";
import type { Action, Task } from "./core";
import { useCore } from "./CoreContext";

/**
 * The calls of the controls of a task and of the steps of its card. Start
 * and Answer ask for words first, so they open their form, in the panel of
 * the task when onAsk is not given; Approve shows the pull request, where it
 * is confirmed, Send back shows it with the form of the comment, and Update
 * from base shows it and runs there, where how it goes is shown. The others
 * are sent as they are pressed.
 */
export function useTaskCalls(
  task: number,
  onAsk?: (act: Ask) => void,
): Partial<Record<Action, () => Promise<unknown>>> {
  const core = useCore();
  const acts = useActs();
  const calls: Partial<Record<Action, () => Promise<unknown>>> = {
    retry: () => core.retryTask(task),
    done: () => core.markTaskDone(task),
    drop: () => core.dropTask(task),
  };
  const ask =
    onAsk ??
    (acts === null
      ? undefined
      : (act: Ask) => {
          acts.ask(task, act);
        });
  if (ask !== undefined) {
    calls.start = () => {
      ask("start");
      return Promise.resolve();
    };
    calls.answer = () => {
      ask("answer");
      return Promise.resolve();
    };
  }
  if (acts !== null) {
    calls.approve = () => {
      acts.pullRequest(task);
      return Promise.resolve();
    };
    calls["send-back"] = () => {
      acts.pullRequest(task, "send-back");
      return Promise.resolve();
    };
    calls["update-from-base"] = () => {
      acts.pullRequest(task, "update-from-base");
      return Promise.resolve();
    };
  }
  return calls;
}

interface TaskControlsProps {
  task: Task;
  /**
   * Draws the controls small, for a card, with the reason of a disabled one
   * shown when it is pressed. Otherwise every reason is written out.
   */
  compact?: boolean;
  /** Opens the form of Start or Answer where the controls are, instead of in the panel of the task. */
  onAsk?: ((act: Ask) => void) | undefined;
}

/**
 * The controls of a task, as its status lists them, each doing what the
 * command of taskCommands does. A control the step of its card holds, such
 * as Answer or Retry, is drawn at that step and not again here.
 */
export function TaskControls({ task, compact = false, onAsk }: TaskControlsProps) {
  const calls = useTaskCalls(task.id, onAsk);
  const atStep = new Set(task.status.steps.flatMap((step) => step.controls.map((control) => control.action)));
  return (
    <Controls
      controls={task.status.controls.filter((control) => !atStep.has(control.action))}
      label={`What can be done with task ${String(task.id)}`}
      calls={calls}
      compact={compact}
    />
  );
}
