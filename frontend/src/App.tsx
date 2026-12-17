import { useEffect, useRef, useState } from "react";

import { Backlog } from "./Backlog";
import { Board } from "./Board";
import type { About } from "./core";
import { useCore } from "./CoreContext";
import { TaskPanel } from "./TaskPanel";

const sourceAddress = "https://github.com/mika-rafie/alamino";

/** The screens, in the order the header lists them. */
const screens = [
  { id: "board", label: "Board" },
  { id: "backlog", label: "Backlog" },
] as const;

type Screen = (typeof screens)[number]["id"];

export function App() {
  const [screen, setScreen] = useState<Screen>("board");
  // One choice of project for every screen, as --project is for every command.
  const [project, setProject] = useState("");
  const [opened, setOpened] = useState<number | null>(null);
  // Where the focus was when the panel opened, to give it back when it closes.
  const opener = useRef<HTMLElement | null>(null);

  const open = (task: number) => {
    if (opened === null && document.activeElement instanceof HTMLElement) {
      opener.current = document.activeElement;
    }
    setOpened(task);
  };
  const close = () => {
    setOpened(null);
    const back = opener.current;
    opener.current = null;
    if (back?.isConnected === true) {
      back.focus();
    }
  };

  return (
    <div className="app">
      <header className="app-header">
        <Mark />
        <h1 className="app-name">alamino</h1>
        <nav className="app-nav" aria-label="Screens">
          {screens.map(({ id, label }) => (
            <button
              key={id}
              type="button"
              className="app-nav-item"
              aria-current={screen === id ? "page" : undefined}
              onClick={() => {
                setScreen(id);
              }}
            >
              {label}
            </button>
          ))}
        </nav>
      </header>
      <div className={opened === null ? "app-body" : "app-body app-body-panel"}>
        <main className="app-main">
          {screen === "board" ? (
            <Board
              project={project}
              onProject={setProject}
              opened={opened}
              onOpen={open}
              onAddTask={(name) => {
                setProject(name);
                setScreen("backlog");
              }}
            />
          ) : (
            <Backlog project={project} onProject={setProject} opened={opened} onOpen={open} />
          )}
        </main>
        {opened !== null && <TaskPanel key={opened} id={opened} onClose={close} />}
      </div>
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
