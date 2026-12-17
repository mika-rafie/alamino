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
 * command of taskCommands does.
 */
export function TaskControls({ task, compact = false }: TaskControlsProps) {
  const core = useCore();
  return (
    <Controls
      controls={task.status.controls}
      label={`What can be done with task ${String(task.id)}`}
      calls={{
        done: () => core.markTaskDone(task.id),
        drop: () => core.dropTask(task.id),
      }}
      compact={compact}
    />
  );
}
