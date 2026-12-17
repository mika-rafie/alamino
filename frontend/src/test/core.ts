// A stand-in for the Go side, for the tests of a screen.
import type { About, Board, Core, Project, Task } from "../core";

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
 *
 * As the real one does, a write that succeeds tells the listeners of a change
 * at once.
 */
export function standIn(parts: Partial<Omit<Core, "onChange">> = {}): StandIn {
  const listening = new Set<() => void>();
  const change = () => {
    for (const listener of listening) {
      listener();
    }
  };
  const written =
    <A extends unknown[], T>(write: (...args: A) => Promise<T>) =>
    (...args: A) =>
      write(...args).then((value) => {
        change();
        return value;
      });
  const given: Omit<Core, "onChange"> = {
    about: () => never<About>(),
    board: () => never<Board>(),
    projects: () => never<Project[]>(),
    tasks: () => never<Task[]>(),
    task: () => never<Task>(),
    addTask: () => never<Task>(),
    markTaskDone: () => never<Task>(),
    dropTask: () => never<Task>(),
    openExternal: () => Promise.resolve(),
    reportViolation: () => Promise.resolve(),
    ...parts,
  };
  const core: Core = {
    ...given,
    addTask: written(given.addTask),
    markTaskDone: written(given.markTaskDone),
    dropTask: written(given.dropTask),
    onChange: (listener) => {
      const own = () => {
        listener();
      };
      listening.add(own);
      return () => listening.delete(own);
    },
  };
  return { core, change, listeners: () => listening.size };
}
