import { useEffect, useState } from "react";

import type { About } from "./core";
import { useCore } from "./CoreContext";

const sourceAddress = "https://github.com/mika-rafie/alamino";

export function App() {
  return (
    <div className="app">
      <header className="app-header">
        <Mark />
        <h1 className="app-name">alamino</h1>
      </header>
      <main className="app-main">
        <section className="empty-state" aria-labelledby="empty-state-title">
          <h2 id="empty-state-title" className="empty-state-title">
            No project yet
          </h2>
          <p className="empty-state-text">
            Projects, the board and the backlog come next. This window is the base they are built on.
          </p>
        </section>
      </main>
      <footer className="app-footer">
        <BuildLine />
        <a className="app-footer-link" href={sourceAddress}>
          Source
        </a>
      </footer>
    </div>
  );
}

/** The app's mark: three lanes of a board, each holding a different amount of work. */
function Mark() {
  return (
    <svg className="app-mark" viewBox="0 0 20 20" aria-hidden="true" focusable="false">
      <rect className="app-mark-lane" x="2" y="3" width="4" height="14" rx="1.5" />
      <rect className="app-mark-lane" x="8" y="3" width="4" height="9" rx="1.5" />
      <rect className="app-mark-lane" x="14" y="3" width="4" height="5" rx="1.5" />
    </svg>
  );
}

type AboutState =
  | { status: "loading" }
  | { status: "ready"; about: About }
  | { status: "failed"; reason: string };

function useAbout(): AboutState {
  const core = useCore();
  const [state, setState] = useState<AboutState>({ status: "loading" });

  useEffect(() => {
    let current = true;
    core.about().then(
      (about) => {
        if (current) {
          setState({ status: "ready", about });
        }
      },
      (error: unknown) => {
        if (current) {
          setState({ status: "failed", reason: error instanceof Error ? error.message : String(error) });
        }
      },
    );
    return () => {
      current = false;
    };
  }, [core]);

  return state;
}

function BuildLine() {
  const state = useAbout();

  switch (state.status) {
    case "loading":
      return <p className="build-line" aria-busy="true" />;
    case "failed":
      return (
        <p className="build-line build-line-failed" role="alert">
          The version could not be read: {state.reason}
        </p>
      );
    case "ready":
      return (
        <p className="build-line">
          <span>Version {state.about.version}</span>
          {state.about.commit !== "" && <span>commit {state.about.commit}</span>}
          {state.about.date !== "" && <span>built {state.about.date}</span>}
        </p>
      );
  }
}
