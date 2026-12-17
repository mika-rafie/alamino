// The one module that talks to the Go side.
//
// Every screen reaches the Go side through the Core below, taken from
// useCore(), so no screen depends on how a call is made and a test can give a
// screen a Core of its own. The lint rules refuse an import of the generated
// bindings or of the Wails runtime anywhere else.
import { Events } from "@wailsio/runtime";

import { Service } from "../bindings/github.com/mika-rafie/alamino/internal/bridge";
import type { About, Violation } from "../bindings/github.com/mika-rafie/alamino/internal/bridge";
import type * as models from "../bindings/github.com/mika-rafie/alamino/internal/core";
import type * as statusModels from "../bindings/github.com/mika-rafie/alamino/internal/status";

export type { About, Violation };

/**
 * A value of the Go side as a screen reads it.
 *
 * The bindings type every Go slice as "or null", but what the window loops
 * over is never null (TestTheBoardIsWrittenAsJSONTheWindowCanLoopOver in
 * internal/core), so a list is typed as a list and a screen loops without a
 * check of its own. A value that can be missing, such as the moment an open
 * task was closed, stays "or null".
 *
 * The bindings type a Go string constant, such as a lane, as an enum. Here it
 * is the union of its texts, which is what arrives, so a screen and a test
 * write "done" without importing the bindings.
 */
export type Listed<T> = [T] extends [(infer Item)[] | null]
  ? Listed<Item>[]
  : T extends string
    ? `${T}`
    : T extends object
      ? { [Key in keyof T]: Listed<T[Key]> }
      : T;

export type Board = Listed<models.Board>;
export type ProjectBoard = Listed<models.ProjectBoard>;
export type Lane = Listed<models.Lane>;
export type Task = Listed<models.Task>;
export type CapturedWork = Listed<models.CapturedWork>;
export type Status = Listed<statusModels.Status>;
export type Control = Listed<statusModels.Control>;

/**
 * The event the Go side sends when something the window shows may have
 * changed, here or by the alamino command. It is desktop.ChangedEvent, and a
 * test of internal/desktop keeps the two the same.
 */
const changedEvent = "alamino:changed";

export interface Core {
  /** The version of the running program. */
  about(): Promise<About>;
  /** Every project with its lanes of tasks and the work of its agents, as alamino status --json prints it. */
  board(): Promise<Board>;
  /**
   * Calls listener each time something the window shows may have changed,
   * and returns the function that stops it.
   */
  onChange(listener: () => void): () => void;
  /** Opens an https address in the system browser. Any other address is refused. */
  openExternal(address: string): Promise<void>;
  /** Records a content security policy violation in the app log. */
  reportViolation(violation: Violation): Promise<void>;
}

export const core: Core = {
  about: () => Service.About(),
  board: () => Service.Board() as Promise<Board>,
  onChange: (listener) =>
    Events.On(changedEvent, () => {
      listener();
    }),
  openExternal: (address) => Service.OpenExternal(address),
  reportViolation: (violation) => Service.ReportViolation(violation),
};
