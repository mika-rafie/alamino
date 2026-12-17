import { useCallback, useId, useState } from "react";

import { Controls } from "./Controls";
import type { Core, Plan, Task } from "./core";
import { useCore } from "./CoreContext";
import { Moment } from "./Moment";
import { Panel } from "./Panel";
import { useRead } from "./read";

interface PlanItemPanelProps {
  id: number;
  onClose: () => void;
  onOpenTask: (task: number) => void;
}

/**
 * One item of a plan, beside the screen it was opened from: its text as it
 * was last read, the tasks made from it, the paths it names that are not in
 * the checkout, and every control with its reason. It is what alamino plan
 * show prints, and it is read again whenever the data changes.
 */
export function PlanItemPanel({ id, onClose, onOpenTask }: PlanItemPanelProps) {
  const read = useCallback((core: Core) => core.planItem(id), [id]);
  const { value: plan, error, again } = useRead(read);
  const titleId = useId();

  return (
    <Panel
      kicker={
        <>
          Plan item <span className="number">#{id}</span>
        </>
      }
      closeLabel="Close the plan item"
      labelledBy={titleId}
      onClose={onClose}
    >
      {plan === null ? (
        error === null ? (
          <p id={titleId} className="panel-loading" aria-busy="true">
            Reading the plan item…
          </p>
        ) : (
          <div className="panel-failed" role="alert">
            <h2 id={titleId} className="panel-title">
              The plan item could not be read
            </h2>
            <p className="panel-text">{error}</p>
            <button type="button" className="button" onClick={again}>
              Try again
            </button>
          </div>
        )
      ) : (
        <ItemDetails plan={plan} titleId={titleId} error={error} again={again} onOpenTask={onOpenTask} />
      )}
    </Panel>
  );
}

interface ItemDetailsProps {
  /** The plan file, holding the one item. */
  plan: Plan;
  titleId: string;
  error: string | null;
  again: () => void;
  onOpenTask: (task: number) => void;
}

function ItemDetails({ plan, titleId, error, again, onOpenTask }: ItemDetailsProps) {
  const core = useCore();
  const [made, setMade] = useState<Task | null>(null);
  const item = plan.items[0];
  if (item === undefined) {
    // The Go side always sends the item inside its plan.
    return null;
  }
  const name = plan.path.slice(plan.path.lastIndexOf("/") + 1);

  return (
    <div className="panel-content">
      {error !== null && (
        <div className="notice notice-error" role="alert">
          <p>The plan item could not be read again, so it may be out of date: {error}</p>
          <button type="button" className="button" onClick={again}>
            Try again
          </button>
        </div>
      )}
      <h2 id={titleId} className="panel-title">
        {item.title}
      </h2>
      {item.goneAt !== null && (
        <p className="panel-text">
          This item is no longer in its plan file. It is kept because a task was made from it.
        </p>
      )}
      <dl className="facts">
        <div className="fact">
          <dt>Project</dt>
          <dd>{plan.project}</dd>
        </div>
        <div className="fact">
          <dt>Plan</dt>
          <dd>
            <span className="fact-path">{plan.path}</span>
            {plan.title !== name && <>: {plan.title}</>}
            {plan.goneAt !== null && <span className="fact-note"> (no longer in the checkout)</span>}
          </dd>
        </div>
        <div className="fact">
          <dt>Line</dt>
          <dd>{item.line}</dd>
        </div>
        <div className="fact">
          <dt>Read</dt>
          <dd>
            <Moment moment={plan.readAt} />
          </dd>
        </div>
        <div className="fact">
          <dt>Tasks</dt>
          <dd>
            {item.tasks.length === 0 ? (
              <span className="fact-note">None made from it yet</span>
            ) : (
              <ul className="made-tasks">
                {item.tasks.map((task) => (
                  <li key={task.id}>
                    <button
                      type="button"
                      className="link-button"
                      onClick={() => {
                        onOpenTask(task.id);
                      }}
                    >
                      Task <span className="number">#{task.id}</span>
                    </button>{" "}
                    <span className="fact-note">{task.status.label}</span>
                  </li>
                ))}
              </ul>
            )}
          </dd>
        </div>
      </dl>
      {item.text === "" ? (
        <p className="panel-body panel-body-empty">Nothing is written under this heading.</p>
      ) : (
        <p className="panel-body">{item.text}</p>
      )}
      <Controls
        controls={item.controls}
        label={`What can be done with plan item ${String(item.id)}`}
        calls={{
          add: () =>
            core.addTaskFromPlanItem(item.id).then((task) => {
              setMade(task);
            }),
        }}
      />
      {made !== null && (
        <p className="form-done" role="status">
          Added{" "}
          <button
            type="button"
            className="link-button"
            onClick={() => {
              onOpenTask(made.id);
            }}
          >
            task #{made.id}
          </button>{" "}
          to the backlog of {made.project}.
        </p>
      )}
      {item.missing.length > 0 && (
        <section className="panel-section" aria-labelledby={`${titleId}-missing`}>
          <h3 id={`${titleId}-missing`} className="panel-section-title">
            Not in the checkout
          </h3>
          <p className="panel-text">
            The text names these paths, which are not in the checkout: gone since the plan was written, or not made
            yet.
          </p>
          <ul className="missing-paths">
            {item.missing.map((path) => (
              <li key={path} className="fact-path">
                {path}
              </li>
            ))}
          </ul>
        </section>
      )}
    </div>
  );
}
