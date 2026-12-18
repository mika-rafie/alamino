// The window's look at the sessions the agents kept.
import { useEffect, useState } from "react";

import type { Capture } from "./core";
import { useCore } from "./CoreContext";
import { messageOf } from "./read";

/**
 * How long the window waits after a look at the sessions before the next one.
 * A look reads the files of seven days of sessions, which takes about a second.
 */
export const captureEvery = 5 * 60 * 1000;

/** The looks at the sessions of the agents, and where they stand. */
export interface Capturing {
  /** What the last look that answered found, and the moment it answered, or null before the first. */
  last: { capture: Capture; at: string } | null;
  /** Why the last look failed, or null when it did not. */
  error: string | null;
  /** True while a look is under way. */
  busy: boolean;
  /** Looks again now, unless a look is under way. */
  lookAgain: () => void;
}

/**
 * Looks at the sessions the agents kept, as alamino session capture does,
 * when the window opens, then each captureEvery after the last look ended,
 * and when asked. One look at a time: a look stores what it found, and the
 * screens that show sessions read again when it has.
 */
export function useCapture(): Capturing {
  const core = useCore();
  const [round, setRound] = useState(0);
  const [state, setState] = useState<{ last: Capturing["last"]; error: string | null; settled: number }>({
    last: null,
    error: null,
    settled: -1,
  });

  useEffect(() => {
    let current = true;
    let next: ReturnType<typeof setTimeout> | undefined;
    const later = () => {
      next = setTimeout(() => {
        setRound((count) => count + 1);
      }, captureEvery);
    };
    core.captureSessions().then(
      (capture) => {
        if (current) {
          setState({ last: { capture, at: new Date().toISOString() }, error: null, settled: round });
          later();
        }
      },
      (error: unknown) => {
        if (current) {
          setState((before) => ({ last: before.last, error: messageOf(error), settled: round }));
          later();
        }
      },
    );
    return () => {
      current = false;
      clearTimeout(next);
    };
  }, [core, round]);

  const busy = state.settled !== round;
  return {
    last: state.last,
    error: state.error,
    busy,
    lookAgain: () => {
      if (!busy) {
        setRound((count) => count + 1);
      }
    },
  };
}
