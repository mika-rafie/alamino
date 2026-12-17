import { useId, useState } from "react";

import type { Action, Control, Core, Task } from "./core";
import { useCore } from "./CoreContext";
import { messageOf } from "./read";

/** The call that does each action on a task, as taskCommands does in the command. */
const calls: Partial<Record<Action, (core: Core, id: number) => Promise<Task>>> = {
  done: (core, id) => core.markTaskDone(id),
  drop: (core, id) => core.dropTask(id),
};

interface TaskControlsProps {
  task: Task;
  /**
   * Draws the controls small, for a card, with the reason of a disabled one
   * shown when it is pressed. Otherwise every reason is written out.
   */
  compact?: boolean;
}

/**
 * The controls of a task: every one its status lists, in its order, enabled
 * or disabled with the reason the status gives. Pressing a disabled one sends
 * nothing. Whether a control is enabled is never decided here, and the Go side
 * refuses an action its status disables, so a task changed meanwhile by the
 * command is refused with the reason the command would print.
 */
export function TaskControls({ task, compact = false }: TaskControlsProps) {
  const core = useCore();
  const [acting, setActing] = useState<Action | null>(null);
  const [failure, setFailure] = useState<string | null>(null);
  const [asked, setAsked] = useState<Action | null>(null);
  const id = useId();

  // Two controls disabled for one reason point at one sentence.
  const reasons = [...new Set(task.status.controls.filter((c) => !c.enabled).map((c) => c.reason))];
  const reasonId = (reason: string) => `${id}-reason-${String(reasons.indexOf(reason))}`;
  const shown = (reason: string) =>
    !compact || task.status.controls.some((c) => c.action === asked && !c.enabled && c.reason === reason);

  const press = (control: Control) => {
    if (!control.enabled) {
      setAsked(control.action);
      return;
    }
    if (acting !== null) {
      return;
    }
    const call = calls[control.action];
    if (call === undefined) {
      setFailure(`This window cannot do “${control.label}” yet. The alamino command can.`);
      return;
    }
    setActing(control.action);
    setFailure(null);
    call(core, task.id).then(
      () => {
        setActing(null);
      },
      (error: unknown) => {
        setActing(null);
        setFailure(messageOf(error));
      },
    );
  };

  return (
    <div className={compact ? "controls controls-compact" : "controls"}>
      <div className="controls-buttons" role="group" aria-label={`What can be done with task ${String(task.id)}`}>
        {task.status.controls.map((control) => (
          <button
            key={control.action}
            type="button"
            className="button control"
            aria-disabled={control.enabled ? undefined : true}
            aria-describedby={control.enabled ? undefined : reasonId(control.reason)}
            aria-busy={acting === control.action ? true : undefined}
            title={control.enabled ? undefined : control.reason}
            onClick={() => {
              press(control);
            }}
          >
            {control.label}
          </button>
        ))}
      </div>
      {reasons.map((reason) => (
        <p key={reason} id={reasonId(reason)} className={shown(reason) ? "controls-reason" : "visually-hidden"}>
          {reason}
        </p>
      ))}
      {failure !== null && (
        <p className="controls-failure" role="alert">
          {failure}
        </p>
      )}
    </div>
  );
}
