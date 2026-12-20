import { useCallback, useId } from "react";

import { useActs, type Ask } from "./acts";
import type { Core, Task } from "./core";
import { Moment } from "./Moment";
import { Panel } from "./Panel";
import { useRead } from "./read";
import { PanelFailed, PanelLoading, ReadFailed } from "./States";
import { StepList, Waits } from "./Steps";
import { TaskControls } from "./TaskControls";
import { AnswerForm, StartForm } from "./TaskForms";

/** The form of the panel that was asked for, and how often, so that each press of its control brings the person to it. */
export interface Asked {
  act: Ask;
  count: number;
}

interface TaskPanelProps {
  id: number;
  onClose: () => void;
  /** Opens the item of a plan the task was made from. */
  onOpenItem: (item: number) => void;
  /** The form asked for, by a control here or elsewhere, or null. */
  asked?: Asked | null;
  /** Asks for a form, or closes the one shown with null. */
  onAsk?: (act: Ask | null) => void;
}

/**
 * One task, beside the screen it was opened from: what was typed, where it
 * stands, and every control with its reason, and for a started task what of
 * it waits on the person and the line of steps of its card. It is what
 * alamino task show prints, and it is read again whenever the data changes.
 */
export function TaskPanel({ id, onClose, onOpenItem, asked = null, onAsk }: TaskPanelProps) {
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
          <PanelLoading titleId={titleId}>Reading the task…</PanelLoading>
        ) : (
          <PanelFailed titleId={titleId} title="The task could not be read" error={error} again={again} />
        )
      ) : (
        <TaskDetails
          task={task}
          titleId={titleId}
          error={error}
          again={again}
          onOpenItem={onOpenItem}
          asked={asked}
          onAsk={onAsk}
        />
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
  asked: Asked | null;
  onAsk: ((act: Ask | null) => void) | undefined;
}

function TaskDetails({ task, titleId, error, again, onOpenItem, asked, onAsk }: TaskDetailsProps) {
  const stepsId = useId();
  const acts = useActs();
  const questioned = task.status.waits.some((wait) => wait.kind === "question");
  const ask =
    onAsk === undefined
      ? undefined
      : (act: Ask) => {
          onAsk(act);
        };

  return (
    <div className="panel-content">
      {error !== null && (
        <ReadFailed what="The task could not be read again, so it may be out of date" error={error} again={again} />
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
      <Waits waits={task.status.waits}>
        {questioned && <AnswerForm task={task} asked={asked?.act === "answer" ? asked.count : 0} />}
      </Waits>
      {task.status.steps.length > 0 && (
        <section className="panel-section" aria-labelledby={stepsId}>
          <h3 id={stepsId} className="panel-section-title">
            Steps
          </h3>
          <StepList task={task.id} steps={task.status.steps} titleId={stepsId} onAsk={ask} />
        </section>
      )}
      {(task.status.state === "merged" || task.status.state === "not-merged") && acts !== null && (
        <p className="panel-text">
          {task.status.state === "merged"
            ? "Its pull request was merged."
            : "Its pull request was closed on GitHub without being merged."}{" "}
          <button
            type="button"
            className="link-button"
            onClick={() => {
              acts.pullRequest(task.id);
            }}
          >
            See the pull request
          </button>
        </p>
      )}
      {task.body === "" ? (
        <p className="panel-body panel-body-empty">Nothing more was written about this task.</p>
      ) : (
        <p className="panel-body">{task.body}</p>
      )}
      {asked?.act === "start" && onAsk !== undefined && (
        <StartForm
          key={asked.count}
          task={task}
          onDone={() => {
            onAsk(null);
          }}
        />
      )}
      <TaskControls task={task} onAsk={ask} />
    </div>
  );
}
