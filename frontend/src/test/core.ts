// A stand-in for the Go side, for the tests of a screen.
import type { About, Board, Core } from "../core";

/** A call that never answers, for a screen that is still waiting. */
export function never<T>(): Promise<T> {
  return new Promise<T>(() => undefined);
}

export interface StandIn {
  core: Core;
  /** Sends the event the Go side sends when the data changed. */
  change(): void;
  /** How many listeners of that event are there now. */
  listeners(): number;
}

/**
 * A Core that answers with what the test gives it. A call the test leaves out
 * never answers, and nothing is opened or recorded.
 */
export function standIn(parts: Partial<Omit<Core, "onChange">> = {}): StandIn {
  const listening = new Set<() => void>();
  const core: Core = {
    about: () => never<About>(),
    board: () => never<Board>(),
    openExternal: () => Promise.resolve(),
    reportViolation: () => Promise.resolve(),
    ...parts,
    onChange: (listener) => {
      const own = () => {
        listener();
      };
      listening.add(own);
      return () => listening.delete(own);
    },
  };
  return {
    core,
    change: () => {
      for (const listener of listening) {
        listener();
      }
    },
    listeners: () => listening.size,
  };
}
