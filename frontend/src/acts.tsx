// Where a control that needs more than a press takes the person: the form
// that starts a task or answers its question, in the panel of the task, and
// the screen of the pull request of a card, where a send back is written and
// an update from base is followed. The app gives them, so a card on
// the board, an entry of what waits and a step of a card all lead to the same
// place. Nothing here decides whether something can be done: that is the
// control's, which the Go side gave.
import { createContext, useContext } from "react";

/** What of a task asks for words of the person before it is sent: its start, or the answer to its question. */
export type Ask = "start" | "answer";

/**
 * What a control of the line of a card asks of the screen of its pull
 * request: the form of a send back, which needs the person's comment, or an
 * update from base, which runs there, where how it goes is shown.
 */
export type PullAct = "send-back" | "update-from-base";

export interface TaskActs {
  /** Opens the panel of a task with the form that starts it or answers its question. */
  ask: (task: number, act: Ask) => void;
  /** Shows the pull request of the card of a task, and opens the form of a send back or starts an update from base there. */
  pullRequest: (task: number, act?: PullAct) => void;
}

const ActsContext = createContext<TaskActs | null>(null);

export const ActsProvider = ActsContext.Provider;

/** Where the controls of a task lead, or null where the app gave none, as in a test of one part. */
export function useActs(): TaskActs | null {
  return useContext(ActsContext);
}
