// The forms of the controls of a task that need words of the person before
// they are sent: the start of a task, behind the notice alamino task start
// prints and with the pack it goes down, and the answer to the question a
// role asked. Each is sent only while the control the Go side gave is
// enabled, and says the control's reason while it is not.
import { useEffect, useId, useRef, useState, type SyntheticEvent } from "react";

import type { Action, Control, Core, Task } from "./core";
import { useCore } from "./CoreContext";
import { cancelOnEscape } from "./Edit";
import { useRead } from "./read";
import { ListLoading, ReadFailed } from "./States";
import { useWrite } from "./write";

const readStarting = (core: Core) => core.starting();

/** The control of an action of a task, as its status gives it. */
function controlOf(task: Task, action: Action): Control | undefined {
  return task.status.controls.find((control) => control.action === action);
}

/** The reason of a control that is disabled, said under the button it disables. */
function DisabledReason({ control, id }: { control: Control | undefined; id: string }) {
  if (control === undefined || control.enabled) {
    return null;
  }
  return (
    <p id={id} className="controls-reason">
      {control.reason}
    </p>
  );
}

interface StartFormProps {
  task: Task;
  /** Closes the form, once the task started or when the person cancels. */
  onDone: () => void;
}

/**
 * The start of a task: what starting exposes, in the words alamino task start
 * prints, the pack the card goes down, the one the command takes when none
 * is named chosen first, then the button that starts it.
 */
export function StartForm({ task, onDone }: StartFormProps) {
  const core = useCore();
  const { value: starting, error, again } = useRead(readStarting);
  const [pack, setPack] = useState<string | null>(null);
  const writing = useWrite();
  const box = useRef<HTMLFormElement>(null);
  const titleId = useId();
  const packId = useId();
  const reasonId = useId();
  const control = controlOf(task, "start");
  const enabled = control?.enabled === true;
  const chosen = pack ?? starting?.defaultPack ?? "";

  useEffect(() => {
    box.current?.focus();
  }, []);

  const submit = (event: SyntheticEvent) => {
    event.preventDefault();
    if (!enabled || starting === null) {
      return;
    }
    writing.run(() => core.startTask(task.id, chosen), onDone);
  };

  return (
    <form
      ref={box}
      className="confirm task-confirm"
      aria-labelledby={titleId}
      tabIndex={-1}
      noValidate
      onSubmit={submit}
      onKeyDown={cancelOnEscape(onDone)}
    >
      <h3 id={titleId} className="task-confirm-title">
        Before you start task {task.id}
      </h3>
      {starting === null ? (
        error === null ? (
          <ListLoading>Reading what starting exposes…</ListLoading>
        ) : (
          <ReadFailed
            what="What starting exposes could not be read, so the task cannot be started here"
            error={error}
            again={again}
          />
        )
      ) : (
        <>
          {starting.notice.map((sentence) => (
            <p key={sentence} className="confirm-text">
              {sentence}
            </p>
          ))}
          {starting.packs.length === 1 ? (
            <p className="field-label">
              Its card goes down the pack <span className="task-confirm-pack">{chosen}</span>.
            </p>
          ) : (
            <label className="field" htmlFor={packId}>
              <span className="field-label">Pack</span>
              <select
                id={packId}
                className="select"
                value={chosen}
                onChange={(event) => {
                  setPack(event.target.value);
                }}
              >
                {starting.packs.map((name) => (
                  <option key={name} value={name}>
                    {name}
                  </option>
                ))}
              </select>
            </label>
          )}
        </>
      )}
      <DisabledReason control={control} id={reasonId} />
      <div className="edit-actions">
        {starting !== null && (
          <button
            type="submit"
            className="button button-primary"
            aria-disabled={enabled ? undefined : true}
            aria-describedby={enabled ? undefined : reasonId}
            aria-busy={writing.busy ? true : undefined}
          >
            {writing.busy ? "Starting…" : `Start task ${String(task.id)}`}
          </button>
        )}
        <button type="button" className="button" onClick={onDone}>
          Cancel
        </button>
      </div>
      {writing.failure !== null && (
        <p className="form-failure" role="alert">
          {writing.failure}
        </p>
      )}
    </form>
  );
}

interface AnswerFormProps {
  task: Task;
  /** Counts the presses of Answer, each of which brings the person to the box. */
  asked: number;
}

/**
 * The answer to the first question a role of the card asked, under the
 * question it answers. The question came from outside and is shown above as
 * text; the answer is sent as typed, as alamino card answer sends it, and the
 * Go side checks it.
 */
export function AnswerForm({ task, asked }: AnswerFormProps) {
  const core = useCore();
  const [answer, setAnswer] = useState("");
  const writing = useWrite();
  const box = useRef<HTMLTextAreaElement>(null);
  const answerId = useId();
  const reasonId = useId();
  const control = controlOf(task, "answer");
  const enabled = control?.enabled === true;

  useEffect(() => {
    if (asked > 0) {
      box.current?.focus();
    }
  }, [asked]);

  const submit = (event?: SyntheticEvent) => {
    event?.preventDefault();
    if (!enabled) {
      return;
    }
    writing.run(
      () => core.answerTask(task.id, answer),
      () => {
        setAnswer("");
      },
    );
  };

  return (
    <form
      className="task-answer"
      aria-label={`Answer the question of task ${String(task.id)}`}
      noValidate
      onSubmit={submit}
    >
      <label className="field-label task-answer-label" htmlFor={answerId}>
        Your answer to the first question
      </label>
      <textarea
        ref={box}
        id={answerId}
        className="input task-answer-text"
        rows={3}
        spellCheck
        value={answer}
        onChange={(event) => {
          setAnswer(event.target.value);
        }}
        onKeyDown={(event) => {
          // A new line is what Enter means here, so the shortcut of the form is Ctrl or Cmd with Enter.
          if (event.key === "Enter" && (event.metaKey || event.ctrlKey)) {
            submit();
          }
        }}
      />
      <DisabledReason control={control} id={reasonId} />
      <div className="edit-actions">
        <button
          type="submit"
          className="button button-primary"
          aria-disabled={enabled ? undefined : true}
          aria-describedby={enabled ? undefined : reasonId}
          aria-busy={writing.busy ? true : undefined}
        >
          {writing.busy ? "Sending…" : "Send the answer"}
        </button>
      </div>
      {writing.failure !== null && (
        <p className="form-failure" role="alert">
          {writing.failure}
        </p>
      )}
    </form>
  );
}
