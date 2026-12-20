// The Markdown of the window check, which cmd/windowcheck serves beside the
// real page and its probe draws there.
//
// The component has no screen yet, so the app's own bundle does not carry
// it. This entry is built only by the window check step (vite build --mode
// windowcheck), into bin/, and never ships: the app's interface is the one
// in dist, which this entry is not part of.
import { flushSync } from "react-dom";
import { createRoot } from "react-dom/client";

import { CoreProvider } from "../CoreContext";
import { Markdown } from "../Markdown";
import { standIn } from "./core";

export { hostileMarkdown, hostileMarkup, openableAddresses, ranFlag } from "./hostileMarkdown";
export { outsideTheAllowList } from "./markdownAllowed";

/**
 * Draws a Markdown text into an element of the page, with a core that calls
 * open with each address the text asks to open and does nothing else.
 */
export function drawMarkdown(container: HTMLElement, text: string, open: (address: string) => void): void {
  const { core } = standIn({
    openExternal: (address) => {
      open(address);
      return Promise.resolve();
    },
  });
  flushSync(() => {
    createRoot(container).render(
      <CoreProvider core={core}>
        <Markdown text={text} />
      </CoreProvider>,
    );
  });
}
