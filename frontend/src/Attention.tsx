import { useId } from "react";

import { useActs } from "./acts";
import type { Attention as Entry } from "./core";
import { WaitText } from "./Steps";

interface AttentionProps {
  /** What waits on the person across the projects, as the board holds it. */
  list: Entry[];
  /** The task open in the panel, or null. */
  opened: number | null;
  onOpen: (task: number) => void;
}

/**
 * What waits on the person, across every project, at the top of the board:
 * a question a role asked, a card that cannot go on by itself, a pull request
 * that can be approved, or one that can be updated with the card's new
 * commits. Each entry opens its task, a question leads to the box that
 * answers it in the panel of the task, and an approval or an update to the
 * pull request, where each is done. The list is the board's, so a project chosen on the board does not
 * hide what waits in another one.
 */
export function Attention({ list, opened, onOpen }: AttentionProps) {
  const titleId = useId();
  const acts = useActs();

  return (
    <section className={list.length === 0 ? "attention" : "attention attention-waiting"} aria-labelledby={titleId}>
      <h3 id={titleId} className="attention-title">
        Waiting on you
        {list.length > 0 && (
          <span className="attention-count">
            <span className="visually-hidden">: </span>
            {list.length}
          </span>
        )}
      </h3>
      {list.length === 0 ? (
        <p className="attention-empty">Nothing waits on you.</p>
      ) : (
        <ul className="attention-list">
          {list.map((entry, i) => (
            <li
              key={`${String(entry.task)}-${entry.wait.kind}-${String(entry.wait.question)}-${String(i)}`}
              className={entry.task === opened ? "attention-entry attention-entry-open" : "attention-entry"}
            >
              <p className="attention-where">
                <span className="attention-project">{entry.project}</span>
                <span className="number">#{entry.task}</span>
                <button
                  type="button"
                  className="attention-task"
                  aria-current={entry.task === opened ? true : undefined}
                  onClick={() => {
                    onOpen(entry.task);
                  }}
                >
                  {entry.title}
                </button>
              </p>
              <WaitText wait={entry.wait} />
              {acts !== null && entry.wait.kind === "question" && (
                <p className="attention-act">
                  <button
                    type="button"
                    className="link-button"
                    onClick={() => {
                      acts.ask(entry.task, "answer");
                    }}
                  >
                    Answer it
                    <span className="visually-hidden"> (task {entry.task})</span>
                  </button>
                </p>
              )}
              {acts !== null && (entry.wait.kind === "approval" || entry.wait.kind === "update") && (
                <p className="attention-act">
                  <button
                    type="button"
                    className="link-button"
                    onClick={() => {
                      acts.pullRequest(entry.task);
                    }}
                  >
                    See the pull request
                    <span className="visually-hidden"> (task {entry.task})</span>
                  </button>
                </p>
              )}
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
