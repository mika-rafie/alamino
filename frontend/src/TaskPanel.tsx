import { useCallback, useEffect, useId, useRef } from "react";

import type { Core, Task } from "./core";
import { Moment } from "./Moment";
import { useRead } from "./read";
import { TaskControls } from "./TaskControls";

interface TaskPanelProps {
  id: number;
  onClose: () => void;
}

/**
 * One task, beside the screen it was opened from: what was typed, where it
 * stands, and every control with its reason. It is what alamino task show
 * prints, and it is read again whenever the data changes.
 */
export function TaskPanel({ id, onClose }: TaskPanelProps) {
  const read = useCallback((core: Core) => core.task(id), [id]);
  const { value: task, error, again } = useRead(read);
  const panel = useRef<HTMLElement>(null);
  const titleId = useId();

  // A panel that opens takes the focus, so the keyboard is where the eyes go.
  useEffect(() => {
    panel.current?.focus();
  }, [id]);

  return (
    <aside
      ref={panel}
      className="panel"
      tabIndex={-1}
      aria-labelledby={titleId}
      onKeyDown={(event) => {
        if (event.key === "Escape") {
          event.preventDefault();
          onClose();
        }
      }}
    >
      <header className="panel-header">
        <p className="panel-kicker">
          Task <span className="number">#{id}</span>
        </p>
        <button type="button" className="icon-button" aria-label="Close the task" onClick={onClose}>
          <svg viewBox="0 0 16 16" aria-hidden="true" focusable="false">
            <path d="M4 4l8 8M12 4l-8 8" />
          </svg>
        </button>
      </header>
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
        <TaskDetails task={task} titleId={titleId} error={error} again={again} />
      )}
    </aside>
  );
}

interface TaskDetailsProps {
  task: Task;
  titleId: string;
  error: string | null;
  again: () => void;
}

function TaskDetails({ task, titleId, error, again }: TaskDetailsProps) {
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
              <span className="fact-path">{task.from.plan}</span>, item {task.from.itemId}: {task.from.item}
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
