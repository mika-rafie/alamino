import { useCallback, useId } from "react";

import type { Core, Task } from "./core";
import { Moment } from "./Moment";
import { Panel } from "./Panel";
import { useRead } from "./read";
import { TaskControls } from "./TaskControls";

interface TaskPanelProps {
  id: number;
  onClose: () => void;
  /** Opens the item of a plan the task was made from. */
  onOpenItem: (item: number) => void;
}

/**
 * One task, beside the screen it was opened from: what was typed, where it
 * stands, and every control with its reason. It is what alamino task show
 * prints, and it is read again whenever the data changes.
 */
export function TaskPanel({ id, onClose, onOpenItem }: TaskPanelProps) {
  const read = useCallback((core: Core) => core.task(id), [id]);
  const { value: task, error, again } = useRead(read);
  const titleId = useId();

  return (
    <Panel
      kicker={
        <>
          Task <span className="number">#{id}</span>
        </>
      }
      closeLabel="Close the task"
      labelledBy={titleId}
      onClose={onClose}
    >
      {task === null ? (
        error === null ? (
          <p id={titleId} className="panel-loading" aria-busy="true">
            Reading the task…
          </p>
        ) : (
          <div className="panel-failed" role="alert">
            <h2 id={titleId} className="panel-title">
              The task could not be read
            </h2>
            <p className="panel-text">{error}</p>
            <button type="button" className="button" onClick={again}>
              Try again
            </button>
          </div>
        )
      ) : (
        <TaskDetails task={task} titleId={titleId} error={error} again={again} onOpenItem={onOpenItem} />
      )}
    </Panel>
  );
}

interface TaskDetailsProps {
  task: Task;
  titleId: string;
  error: string | null;
  again: () => void;
  onOpenItem: (item: number) => void;
}

function TaskDetails({ task, titleId, error, again, onOpenItem }: TaskDetailsProps) {
  return (
    <div className="panel-content">
      {error !== null && (
        <div className="notice notice-error" role="alert">
          <p>The task could not be read again, so it may be out of date: {error}</p>
          <button type="button" className="button" onClick={again}>
            Try again
          </button>
        </div>
      )}
      <h2 id={titleId} className="panel-title">
        {task.title}
      </h2>
      <dl className="facts">
        <div className="fact">
          <dt>Project</dt>
          <dd>{task.project}</dd>
        </div>
        <div className="fact">
          <dt>Status</dt>
          <dd>{task.status.label}</dd>
        </div>
        <div className="fact">
          <dt>Added</dt>
          <dd>
            <Moment moment={task.createdAt} />
          </dd>
        </div>
        {task.closedAt !== null && (
          <div className="fact">
            <dt>Closed</dt>
            <dd>
              <Moment moment={task.closedAt} />
            </dd>
          </div>
        )}
        {task.from !== null && (
          <div className="fact">
            <dt>From</dt>
            <dd>
              <span className="fact-path">{task.from.plan}</span>,{" "}
              <button
                type="button"
                className="link-button"
                onClick={() => {
                  if (task.from !== null) {
                    onOpenItem(task.from.itemId);
                  }
                }}
              >
                item {task.from.itemId}
              </button>
              : {task.from.item}
              {task.from.gone && <span className="fact-note"> (no longer in the file)</span>}
            </dd>
          </div>
        )}
      </dl>
      {task.body === "" ? (
        <p className="panel-body panel-body-empty">Nothing more was written about this task.</p>
      ) : (
        <p className="panel-body">{task.body}</p>
      )}
      <TaskControls task={task} />
    </div>
  );
}
