// How every screen and panel draws what it reads while it is not there yet,
// and when it could not be read, so each says so the same way.
//
// A whole screen or panel waits and fails in its middle or at its top, under
// a title that says what could not be read. A part of one that still shows
// what it has, or a list inside it, says so on one line with Try again, and
// keeps the rest of the screen where it was.
import { useId, type ReactNode } from "react";

interface LoadingProps {
  /** What is being read, such as "Reading the board…". */
  children: ReactNode;
}

/**
 * What a screen shows in its middle until its first answer comes. It appears
 * only once the read takes long enough to notice, so a quick one does not
 * flash.
 */
export function ScreenLoading({ children }: LoadingProps) {
  return (
    <p className="screen-loading" aria-busy="true">
      {children}
    </p>
  );
}

/** What a part of a screen shows in its place until its first answer comes. */
export function ListLoading({ children }: LoadingProps) {
  return (
    <p className="list-loading" aria-busy="true">
      {children}
    </p>
  );
}

interface FailedProps {
  /** What could not be read, such as "The board could not be read". */
  title: string;
  /** Why, as the Go side said it, shown as text. */
  error: string;
  /** Reads again. */
  again: () => void;
}

/**
 * What a screen shows in its middle when it could not be read at all, such as
 * when the data of alamino could not be opened: what, why, and Try again.
 */
export function ScreenFailed({ title, error, again }: FailedProps) {
  const titleId = useId();
  return (
    <section className="empty-state" role="alert" aria-labelledby={titleId}>
      <h2 id={titleId} className="empty-state-title">
        {title}
      </h2>
      <p className="empty-state-text">{error}</p>
      <button type="button" className="button empty-state-action" onClick={again}>
        Try again
      </button>
    </section>
  );
}

interface ReadFailedProps {
  /**
   * What could not be read, such as "The tasks could not be read", or "The
   * tasks could not be read again, so they may be out of date" while what was
   * read before is still shown.
   */
  what: ReactNode;
  error: string;
  again: () => void;
}

/** One line in a screen that says what could not be read and why, with Try again. */
export function ReadFailed({ what, error, again }: ReadFailedProps) {
  return (
    <div className="notice notice-error" role="alert">
      <p>
        {what}: {error}
      </p>
      <button type="button" className="button" onClick={again}>
        Try again
      </button>
    </div>
  );
}

interface PanelLoadingProps extends LoadingProps {
  /** The id that names the panel, which this names until the answer comes. */
  titleId: string;
}

/** What a panel shows until its first answer comes. */
export function PanelLoading({ titleId, children }: PanelLoadingProps) {
  return (
    <p id={titleId} className="panel-loading" aria-busy="true">
      {children}
    </p>
  );
}

interface PanelFailedProps extends FailedProps {
  /** The id that names the panel, which the title then is. */
  titleId: string;
}

/** What a panel shows when what it was opened on could not be read. */
export function PanelFailed({ titleId, title, error, again }: PanelFailedProps) {
  return (
    <div className="panel-failed" role="alert">
      <h2 id={titleId} className="panel-title">
        {title}
      </h2>
      <p className="panel-text">{error}</p>
      <button type="button" className="button" onClick={again}>
        Try again
      </button>
    </div>
  );
}
