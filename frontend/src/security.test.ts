import { afterEach, beforeEach, describe, expect, it } from "vitest";

import type { Core, Violation } from "./core";
import { keepTheWindowInTheApp, reportViolations } from "./security";

function recordingCore() {
  const opened: string[] = [];
  const violations: Violation[] = [];
  const core: Core = {
    about: () => Promise.resolve({ version: "", commit: "", date: "" }),
    openExternal: (address) => {
      opened.push(address);
      return Promise.resolve();
    },
    reportViolation: (violation) => {
      violations.push(violation);
      return Promise.resolve();
    },
  };
  return { core, opened, violations };
}

/** Adds markup the tests own, and returns the element with the given id. */
function page(markup: string, id: string): HTMLElement {
  document.body.innerHTML = markup; // eslint-disable-line no-restricted-syntax -- markup written by this test
  const element = document.getElementById(id);
  if (element === null) {
    throw new Error(`the test markup has no #${id}`);
  }
  return element;
}

/** Clicks the element and reports whether the window would have followed the link. */
function clickFollowsTheLink(element: HTMLElement, type = "click"): boolean {
  let followed = true;
  // This listener runs after the one under test. It reads the verdict, then
  // stops the click itself, because jsdom cannot go to another page.
  const readVerdict = (event: Event) => {
    followed = !event.defaultPrevented;
    event.preventDefault();
  };
  document.addEventListener(type, readVerdict);
  element.dispatchEvent(new MouseEvent(type, { bubbles: true, cancelable: true }));
  document.removeEventListener(type, readVerdict);
  return followed;
}

describe("keepTheWindowInTheApp", () => {
  let stop: () => void;
  let recorded: ReturnType<typeof recordingCore>;

  beforeEach(() => {
    recorded = recordingCore();
    stop = keepTheWindowInTheApp(recorded.core);
  });

  afterEach(() => {
    stop();
    document.body.replaceChildren();
  });

  it("opens an https link in the system browser and keeps the window where it is", () => {
    const link = page('<a id="link" href="https://github.com/mika-rafie/alamino/pull/1">PR</a>', "link");

    expect(clickFollowsTheLink(link)).toBe(false);
    expect(recorded.opened).toEqual(["https://github.com/mika-rafie/alamino/pull/1"]);
  });

  it("handles a click on something inside the link", () => {
    const inner = page('<a href="https://example.org/"><span id="inner">text</span></a>', "inner");

    expect(clickFollowsTheLink(inner)).toBe(false);
    expect(recorded.opened).toEqual(["https://example.org/"]);
  });

  it("handles a middle click the same way", () => {
    const link = page('<a id="link" href="https://example.org/">x</a>', "link");

    expect(clickFollowsTheLink(link, "auxclick")).toBe(false);
    expect(recorded.opened).toEqual(["https://example.org/"]);
  });

  it.each([
    ["a file", "file:///etc/hosts"],
    ["plain http", "http://example.org/"],
    ["a script", "javascript:alert(1)"],
    ["a program scheme", "ms-msdt:/id"],
    ["data", "data:text/html,<p>x</p>"],
    ["another page of the app", "/other"],
    ["an address that cannot be parsed", "https://exa mple.org:port/"],
  ])("does nothing for %s", (_name, address) => {
    const link = page('<a id="link">x</a>', "link");
    link.setAttribute("href", address);

    expect(clickFollowsTheLink(link)).toBe(false);
    expect(recorded.opened).toEqual([]);
  });

  it("lets a link inside the page work", () => {
    const link = page('<a id="link" href="#details">details</a>', "link");

    expect(clickFollowsTheLink(link)).toBe(true);
    expect(recorded.opened).toEqual([]);
  });

  it("leaves a click outside a link alone", () => {
    const button = page('<button id="button">x</button>', "button");

    expect(clickFollowsTheLink(button)).toBe(true);
    expect(recorded.opened).toEqual([]);
  });

  it("refuses a file or a link dropped on the window", () => {
    for (const type of ["dragover", "drop"]) {
      const event = new Event(type, { bubbles: true, cancelable: true });

      expect(document.body.dispatchEvent(event)).toBe(false);
    }
  });

  it("stops when asked", () => {
    stop();
    const link = page('<a id="link" href="https://example.org/">x</a>', "link");

    expect(clickFollowsTheLink(link)).toBe(true);
    expect(recorded.opened).toEqual([]);
  });
});

describe("reportViolations", () => {
  it("sends a violation to the Go side", () => {
    const recorded = recordingCore();
    const stop = reportViolations(recorded.core);

    const event = new Event("securitypolicyviolation");
    Object.assign(event, {
      effectiveDirective: "script-src-elem",
      blockedURI: "inline",
      sourceFile: "wails://localhost/",
      lineNumber: 7,
      disposition: "enforce",
    });
    document.dispatchEvent(event);
    stop();
    document.dispatchEvent(event);

    expect(recorded.violations).toEqual([
      {
        directive: "script-src-elem",
        blockedURI: "inline",
        sourceFile: "wails://localhost/",
        line: 7,
        disposition: "enforce",
      },
    ]);
  });
});
