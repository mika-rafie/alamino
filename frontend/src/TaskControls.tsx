import { Controls } from "./Controls";
import type { Task } from "./core";
import { useCore } from "./CoreContext";

interface TaskControlsProps {
  task: Task;
  /**
   * Draws the controls small, for a card, with the reason of a disabled one
   * shown when it is pressed. Otherwise every reason is written out.
   */
  compact?: boolean;
}

/**
 * The controls of a task, as its status lists them, each doing what the
 * command of taskCommands does. A control the step of its card holds, such
 * as Answer or Retry, is drawn at that step and not again here.
 */
export function TaskControls({ task, compact = false }: TaskControlsProps) {
  const core = useCore();
  const atStep = new Set(task.status.steps.flatMap((step) => step.controls.map((control) => control.action)));
  return (
    <Controls
      controls={task.status.controls.filter((control) => !atStep.has(control.action))}
      label={`What can be done with task ${String(task.id)}`}
      calls={{
        done: () => core.markTaskDone(task.id),
        drop: () => core.dropTask(task.id),
      }}
      compact={compact}
    />
  );
}
