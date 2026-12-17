import { useEffect, useRef, type ReactNode } from "react";

interface PanelProps {
  /** The small line above what the panel shows, such as "Task #3". */
  kicker: ReactNode;
  /** What the close button says to a screen reader. */
  closeLabel: string;
  /** The id of the element that names the panel. */
  labelledBy: string;
  onClose: () => void;
  children: ReactNode;
}

/**
 * A panel beside the screen it was opened from. It takes the focus when it
 * opens, so the keyboard is where the eyes go, and Escape closes it. App
 * gives each thing opened a panel of its own, so it opens once per thing.
 */
export function Panel({ kicker, closeLabel, labelledBy, onClose, children }: PanelProps) {
  const panel = useRef<HTMLElement>(null);

  useEffect(() => {
    panel.current?.focus();
  }, []);

  return (
    <aside
      ref={panel}
      className="panel"
      tabIndex={-1}
      aria-labelledby={labelledBy}
      onKeyDown={(event) => {
        if (event.key === "Escape" && !event.defaultPrevented) {
          event.preventDefault();
          onClose();
        }
      }}
    >
      <header className="panel-header">
        <p className="panel-kicker">{kicker}</p>
        <button type="button" className="icon-button" aria-label={closeLabel} onClick={onClose}>
          <svg viewBox="0 0 16 16" aria-hidden="true" focusable="false">
            <path d="M4 4l8 8M12 4l-8 8" />
          </svg>
        </button>
      </header>
      {children}
    </aside>
  );
}
