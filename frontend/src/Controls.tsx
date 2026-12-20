import { useId, useState } from "react";

import type { Action, Control } from "./core";
import { messageOf } from "./read";

interface ControlsProps {
  /** Every control of the answer of the Go side, in its order. */
  controls: Control[];
  /** What the group of controls says to a screen reader, such as "What can be done with task 12". */
  label: string;
  /**
   * The call that does each action, or takes the person where it is done,
   * such as the form that starts a task. An action with none is one this
   * place of the window does not do, as in a test of one part of it.
   */
  calls: Partial<Record<Action, () => Promise<unknown>>>;
  /**
   * Draws the controls small, for a card, with the reason of a disabled one
   * shown when it is pressed. Otherwise every reason is written out.
   */
  compact?: boolean;
}

/**
 * The actions the Go side lists that the window does not draw yet. Send back
 * and Update from base are done with the command for now: a follow-up adds
 * their buttons and their calls to the Go side, and until then they are left
 * out here rather than drawn as buttons that do nothing. The status that
 * lists them is not changed for the window.
 */
const notDrawnYet: ReadonlySet<Action> = new Set<Action>(["send-back", "update-from-base"]);

/**
 * The controls of something the Go side gave a status: every one it lists, in
 * its order, enabled or disabled with the reason it gives. Pressing a disabled
 * one sends nothing. Whether a control is enabled is never decided here, and
 * the Go side refuses an action its status disables, so a thing changed
 * meanwhile by the command is refused with the reason the command would print.
 */
export function Controls({ controls: listed, label, calls, compact = false }: ControlsProps) {
  const controls = listed.filter((control) => !notDrawnYet.has(control.action));
  const [acting, setActing] = useState<Action | null>(null);
  const [failure, setFailure] = useState<string | null>(null);
  const [asked, setAsked] = useState<Action | null>(null);
  const id = useId();

  // Two controls disabled for one reason point at one sentence.
  const reasons = [...new Set(controls.filter((c) => !c.enabled).map((c) => c.reason))];
  const reasonId = (reason: string) => `${id}-reason-${String(reasons.indexOf(reason))}`;
  const shown = (reason: string) =>
    !compact || controls.some((c) => c.action === asked && !c.enabled && c.reason === reason);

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
      setFailure(`“${control.label}” is not done from here.`);
      return;
    }
    setActing(control.action);
    setFailure(null);
    call().then(
      () => {
        setActing(null);
      },
      (error: unknown) => {
        setActing(null);
        setFailure(messageOf(error));
      },
    );
  };

  if (controls.length === 0) {
    return null;
  }
  return (
    <div className={compact ? "controls controls-compact" : "controls"}>
      <div className="controls-buttons" role="group" aria-label={label}>
        {controls.map((control) => (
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
