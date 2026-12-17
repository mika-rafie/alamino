import { useRef, useState } from "react";

import { messageOf } from "./read";

/** A change a screen asks of the Go side, and where it stands. */
export interface Writing {
  /** True while the change is on its way. */
  busy: boolean;
  /** Why the last change failed, or null when it did not. */
  failure: string | null;
  /**
   * Sends a change, unless one is already on its way, and calls done with
   * its answer once it succeeded.
   */
  run: <T>(change: () => Promise<T>, done?: (answer: T) => void) => void;
  /** Forgets why the last change failed. */
  clear: () => void;
}

/**
 * One change at a time from one place of a screen. The Go side refuses what
 * it does not take, and the reason it gives is kept to be shown as text.
 */
export function useWrite(): Writing {
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState<string | null>(null);
  // Two presses before the screen is drawn again both see busy as false.
  const sending = useRef(false);

  return {
    busy,
    failure,
    run: (change, done) => {
      if (sending.current) {
        return;
      }
      sending.current = true;
      setBusy(true);
      setFailure(null);
      change().then(
        (answer) => {
          sending.current = false;
          setBusy(false);
          done?.(answer);
        },
        (error: unknown) => {
          sending.current = false;
          setBusy(false);
          setFailure(messageOf(error));
        },
      );
    },
    clear: () => {
      setFailure(null);
    },
  };
}
