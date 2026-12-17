import type { Core } from "./core";

type Stop = () => void;

/**
 * Sends every content security policy violation to the app log.
 *
 * A violation means a bug in the window or markup that should not be there.
 * The window has no console anyone reads, so without this nobody would see it.
 */
export function reportViolations(core: Core, page: Document = document): Stop {
  const report = (event: SecurityPolicyViolationEvent) => {
    core
      .reportViolation({
        directive: event.effectiveDirective,
        blockedURI: event.blockedURI,
        sourceFile: event.sourceFile,
        line: event.lineNumber,
        disposition: event.disposition,
      })
      .catch(() => {
        // The report is the last resort, so there is nowhere left to say it failed.
      });
  };
  page.addEventListener("securitypolicyviolation", report);
  return () => {
    page.removeEventListener("securitypolicyviolation", report);
  };
}

/**
 * Keeps the window inside the app.
 *
 * The window never follows a link: an https link opens in the system browser,
 * and any other link does nothing. A link inside the page (#section) still
 * works. A file or a link dropped on the window is refused, because the
 * webview would replace the app with it.
 */
export function keepTheWindowInTheApp(core: Core, page: Document = document): Stop {
  const onClick = (event: MouseEvent) => {
    const address = linkAddress(event.target);
    if (address === null) {
      return;
    }
    const destination = parse(address, page.baseURI);
    if (destination !== null && staysOnThePage(destination, page)) {
      return;
    }
    event.preventDefault();
    if (destination?.protocol === "https:") {
      core.openExternal(destination.href).catch(() => {
        // The Go side has logged why the address was not opened.
      });
    }
  };
  const refuseDrop = (event: DragEvent) => {
    event.preventDefault();
  };

  page.addEventListener("click", onClick, true);
  page.addEventListener("auxclick", onClick, true);
  page.addEventListener("dragover", refuseDrop);
  page.addEventListener("drop", refuseDrop);
  return () => {
    page.removeEventListener("click", onClick, true);
    page.removeEventListener("auxclick", onClick, true);
    page.removeEventListener("dragover", refuseDrop);
    page.removeEventListener("drop", refuseDrop);
  };
}

function linkAddress(target: EventTarget | null): string | null {
  if (!(target instanceof Element)) {
    return null;
  }
  return target.closest("a[href], area[href]")?.getAttribute("href") ?? null;
}

function parse(address: string, base: string): URL | null {
  try {
    return new URL(address, base);
  } catch {
    return null;
  }
}

function staysOnThePage(destination: URL, page: Document): boolean {
  const here = parse(page.baseURI, page.baseURI);
  return here !== null && withoutFragment(destination) === withoutFragment(here);
}

function withoutFragment(address: URL): string {
  const copy = new URL(address.href);
  copy.hash = "";
  return copy.href;
}
