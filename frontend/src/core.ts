// The one module that talks to the Go side.
//
// Every screen reaches the Go side through the Core below, taken from
// useCore(), so no screen depends on how a call is made and a test can give a
// screen a Core of its own. The lint rules refuse an import of the generated
// bindings or of the Wails runtime anywhere else.
import { Service } from "../bindings/github.com/mika-rafie/alamino/internal/bridge";
import type { About, Violation } from "../bindings/github.com/mika-rafie/alamino/internal/bridge";

export type { About, Violation };

export interface Core {
  /** The version of the running program. */
  about(): Promise<About>;
  /** Opens an https address in the system browser. Any other address is refused. */
  openExternal(address: string): Promise<void>;
  /** Records a content security policy violation in the app log. */
  reportViolation(violation: Violation): Promise<void>;
}

export const core: Core = {
  about: () => Service.About(),
  openExternal: (address) => Service.OpenExternal(address),
  reportViolation: (violation) => Service.ReportViolation(violation),
};
