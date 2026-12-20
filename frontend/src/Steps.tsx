// The line of steps of a card and what of a task waits on the person, drawn
// from the status the Go side derived. Which steps there are, their order,
// their names, their states and their controls all come from that answer:
// nothing here decides a step, and no role of a pack is named.
import { useId, type ReactNode } from "react";

import { useActs, type Ask } from "./acts";
import { Controls } from "./Controls";
import type { Step, StepState, Wait } from "./core";
import { useTaskCalls } from "./TaskControls";

/**
 * What is drawn inside the ring of a step, by its state: a check for done, a
 * dot for current, a bar for waiting on the person and a cross for failed. A
 * step not reached, or in a state this window does not know, has an empty ring.
 */
function markOf(state: StepState): ReactNode {
  switch (state) {
    case "done":
      return <path d="M5 8.25l2 2 4-4.5" />;
    case "current":
      return <circle className="step-dot" cx="8" cy="8" r="2.25" />;
    case "waiting":
      return <path d="M8 4.75v3.75M8 11.25v.01" />;
    case "failed":
      return <path d="M5.75 5.75l4.5 4.5M10.25 5.75l-4.5 4.5" />;
    default:
      return null;
  }
}

function StepMark({ state }: { state: StepState }) {
  return (
    <svg className="step-mark" viewBox="0 0 16 16" aria-hidden="true" focusable="false">
      <circle className="step-ring" cx="8" cy="8" r="6.5" />
      {markOf(state)}
    </svg>
  );
}

/**
 * Says the card reached its pull request: the step that opens it or the one
 * that approves it is behind the card or is where it stands, so the screen of
 * the pull request has something to show.
 */
function reachedThePullRequest(steps: Step[]): boolean {
  return steps.some(
    (step) => (step.kind === "pull-request" || step.kind === "approve") && step.state !== "not-reached",
  );
}

/** The way to the screen of the pull request of the card of a task, where it is opened, read and approved. */
function ToThePullRequest({ task }: { task: number }) {
  const acts = useActs();
  if (acts === null) {
    return null;
  }
  return (
    <button
      type="button"
      className="link-button step-pull-request"
      onClick={() => {
        acts.pullRequest(task);
      }}
    >
      See the pull request
      <span className="visually-hidden"> (task {task})</span>
    </button>
  );
}

interface StepLineProps {
  /** The task whose card the steps are of. */
  task: number;
  steps: Step[];
  /** What the line says to a screen reader, such as "Steps of task 12". */
  label: string;
}

/**
 * The steps of a card on one line, each with its mark, then what a step that
 * has something to say says, the controls the answer gives a step, and the
 * way to the pull request once the card reached it.
 */
export function StepLine({ task, steps, label }: StepLineProps) {
  const calls = useTaskCalls(task);
  return (
    <div className="step-line">
      <ol className="steps" aria-label={label}>
        {steps.map((step) => (
          <li
            key={step.id}
            className={`step step-${step.state}`}
            aria-current={step.state === "done" || step.state === "not-reached" ? undefined : "step"}
          >
            <StepMark state={step.state} />
            <span className="step-label">{step.label}</span>
            <span className="visually-hidden">: {step.stateLabel}</span>
          </li>
        ))}
      </ol>
      {steps.map(
        (step) =>
          step.note !== "" && (
            <p key={step.id} className={`step-note step-note-${step.state}`}>
              <span className="step-note-label">{step.label}:</span> {step.note}
            </p>
          ),
      )}
      {steps.map(
        (step) =>
          step.controls.length > 0 && (
            <Controls
              key={step.id}
              controls={step.controls}
              label={`What can be done at the step ${step.label}`}
              calls={calls}
              compact
            />
          ),
      )}
      {reachedThePullRequest(steps) && <ToThePullRequest task={task} />}
    </div>
  );
}

interface StepListProps {
  /** The task whose card the steps are of. */
  task: number;
  steps: Step[];
  titleId: string;
  /** Opens the form of Start or Answer beside the steps. */
  onAsk?: ((act: Ask) => void) | undefined;
}

/**
 * The steps of a card a step per row, for the panel of its task: the mark,
 * the name, the state, and what the step says, with every reason of its
 * controls written out. The steps of the pull request lead to its screen
 * once the card reached them.
 */
export function StepList({ task, steps, titleId, onAsk }: StepListProps) {
  const calls = useTaskCalls(task, onAsk);
  return (
    <ol className="step-list" aria-labelledby={titleId}>
      {steps.map((step) => (
        <li key={step.id} className={`step-row step-${step.state}`}>
          <StepMark state={step.state} />
          <div className="step-row-text">
            <p className="step-row-head">
              <span className="step-label">{step.label}</span>
              <span className="step-state">{step.stateLabel}</span>
            </p>
            {step.note !== "" && <p className="step-row-note">{step.note}</p>}
            {step.controls.length > 0 && (
              <Controls controls={step.controls} label={`What can be done at the step ${step.label}`} calls={calls} />
            )}
            {step.kind === "pull-request" && reachedThePullRequest(steps) && <ToThePullRequest task={task} />}
          </div>
        </li>
      ))}
    </ol>
  );
}

/**
 * One thing that waits on the person: what it is in the words of the app, and
 * the text that came with it from outside, such as a question a role asked,
 * shown as typed.
 */
export function WaitText({ wait }: { wait: Wait }) {
  return (
    <>
      <p className="wait-what">
        <span className={`wait-kind wait-kind-${wait.kind}`}>{wait.label}</span> {wait.what}
      </p>
      {wait.text !== "" && <p className="wait-text">{wait.text}</p>}
    </>
  );
}

/** What of a task waits on the person, under a heading, in the panel of the task, then what answers it there. */
export function Waits({ waits, children }: { waits: Wait[]; children?: ReactNode }) {
  const titleId = useId();
  if (waits.length === 0) {
    return null;
  }
  return (
    <section className="panel-section" aria-labelledby={titleId}>
      <h3 id={titleId} className="panel-section-title">
        Waiting on you
      </h3>
      <ul className="waits">
        {waits.map((wait, i) => (
          <li key={`${wait.kind}-${String(wait.question)}-${String(i)}`} className="wait">
            <WaitText wait={wait} />
          </li>
        ))}
      </ul>
      {children}
    </section>
  );
}
