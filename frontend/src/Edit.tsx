// What every form that edits something in place shares.
import type { KeyboardEvent, ReactNode } from "react";

/** Ends an edit on Escape, before a panel around it hears the key and closes. */
export function cancelOnEscape(cancel: () => void) {
  return (event: KeyboardEvent) => {
    if (event.key === "Escape") {
      event.preventDefault();
      cancel();
    }
  };
}

interface EditActionsProps {
  busy: boolean;
  onCancel: () => void;
  /** What the button that saves says, "Save" unless told. */
  save?: string;
  /** Controls beside Save and Cancel. */
  children?: ReactNode;
}

/** The buttons under a form that edits something: Save, which sends the form, and Cancel. */
export function EditActions({ busy, onCancel, save = "Save", children }: EditActionsProps) {
  return (
    <div className="edit-actions">
      <button type="submit" className="button button-primary" aria-busy={busy ? true : undefined}>
        {busy ? "Saving…" : save}
      </button>
      {children}
      <button type="button" className="button" onClick={onCancel}>
        Cancel
      </button>
    </div>
  );
}

/** The first twelve characters of a commit id, enough to find it, as the command prints it. */
export function short(commit: string): string {
  return commit.slice(0, 12);
}
