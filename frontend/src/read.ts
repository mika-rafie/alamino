import { useEffect, useState } from "react";

import type { Core } from "./core";
import { useCore } from "./CoreContext";

/** Something a screen reads from the Go side, as it stands now. */
export interface Reading<T> {
  /** The last answer, or null until the first one comes. */
  value: T | null;
  /** Why the last read failed, or null when it did not. */
  error: string | null;
  /** Reads again now. */
  again: () => void;
}

/**
 * Reads something of the Go side, again whenever the data changes, and again
 * when asked. Only the answer to the last read is kept, whatever order the
 * answers come in, and a failed read keeps the last answer beside its error.
 *
 * read keeps its identity while what it reads stays the same (a function of
 * the module, or one from useCallback). A new read starts with nothing read,
 * so a screen never shows the answer to another question as this one's.
 *
 * While paused it reads nothing, not even on a change, and keeps the last
 * answer, such as while what it reads is being removed.
 */
export function useRead<T>(read: (core: Core) => Promise<T>, paused = false): Reading<T> {
  const core = useCore();
  const [state, setState] = useState<{ read: (core: Core) => Promise<T>; value: T | null; error: string | null }>({
    read,
    value: null,
    error: null,
  });
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    if (paused) {
      return;
    }
    let current = true;
    let latest = 0;
    const once = () => {
      const asked = ++latest;
      read(core).then(
        (value) => {
          if (current && asked === latest) {
            setState({ read, value, error: null });
          }
        },
        (error: unknown) => {
          if (current && asked === latest) {
            setState((before) => ({ read, value: before.read === read ? before.value : null, error: messageOf(error) }));
          }
        },
      );
    };
    once();
    const stop = core.onChange(once);
    return () => {
      current = false;
      stop();
    };
  }, [core, read, attempt, paused]);

  const answered = state.read === read;
  return {
    value: answered ? state.value : null,
    error: answered ? state.error : null,
    again: () => {
      setAttempt((count) => count + 1);
    },
  };
}

/** The message of what a call to the Go side failed with. */
export function messageOf(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}
