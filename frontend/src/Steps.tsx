// The line of steps of a card and what of a task waits on the person, drawn
// from the status the Go side derived. Which steps there are, their order,
// their names, their states and their controls all come from that answer:
// nothing here decides a step, and no role of a pack is named.
import { useId, type ReactNode } from "react";

import { Controls } from "./Controls";
import type { Step, StepState, Wait } from "./core";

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

interface StepLineProps {
  steps: Step[];
  /** What the line says to a screen reader, such as "Steps of task 12". */
  label: string;
}

/**
 * The steps of a card on one line, each with its mark, then what a step that
 * has something to say says, and the controls the answer gives a step.
 */
export function StepLine({ steps, label }: StepLineProps) {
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
              calls={{}}
              compact
            />
          ),
      )}
    </div>
  );
}

/**
 * The steps of a card a step per row, for the panel of its task: the mark,
 * the name, the state, and what the step says, with every reason of its
 * controls written out.
 */
export function StepList({ steps, titleId }: { steps: Step[]; titleId: string }) {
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
              <Controls controls={step.controls} label={`What can be done at the step ${step.label}`} calls={{}} />
            )}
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

/** What of a task waits on the person, under a heading, in the panel of the task. */
export function Waits({ waits }: { waits: Wait[] }) {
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
    </section>
  );
}
