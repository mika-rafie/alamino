import { useEffect, useMemo, useRef, useState } from "react";

import { ActsProvider, type Ask, type PullAct, type TaskActs } from "./acts";
import { Backlog } from "./Backlog";
import { Board } from "./Board";
import { useCapture } from "./capture";
import { useChecks } from "./check";
import type { About } from "./core";
import { useCore } from "./CoreContext";
import { messageOf } from "./read";
import { useOpenings } from "./opens";
import { PlanItemPanel } from "./PlanItemPanel";
import { Plans } from "./Plans";
import { ProjectPanel } from "./ProjectPanel";
import { Projects } from "./Projects";
import { type PullAsked, PullRequests } from "./PullRequests";
import { Quality } from "./Quality";
import { useToolRuns } from "./toolruns";
import { Recipes } from "./Recipes";
import { Sessions } from "./Sessions";
import { type Asked, TaskPanel } from "./TaskPanel";

const sourceAddress = "https://github.com/mika-rafie/alamino";

/** The screens, in the order the header lists them. */
const screens = [
  { id: "board", label: "Board" },
  { id: "backlog", label: "Backlog" },
  { id: "pulls", label: "Pull requests" },
  { id: "plans", label: "Plans" },
  { id: "sessions", label: "Sessions" },
  { id: "recipes", label: "Recipes" },
  { id: "quality", label: "Quality" },
  { id: "projects", label: "Projects" },
] as const;

type Screen = (typeof screens)[number]["id"];

/** What the panel beside the screen shows: a task, a project, an item of a plan, or nothing. */
type Opened = { kind: "task"; id: number } | { kind: "project"; name: string } | { kind: "item"; id: number } | null;

export function App() {
  const [screen, setScreen] = useState<Screen>("board");
  // One choice of project for every screen, as --project is for every command.
  const [project, setProject] = useState("");
  const [opened, setOpened] = useState<Opened>(null);
  // Where the focus was when the panel opened, to give it back when it closes.
  const opener = useRef<HTMLElement | null>(null);
  // The window looks at the sessions of the agents on its own, whichever screen is shown.
  const capturing = useCapture();
  // The checks the window starts are followed whichever screen is shown.
  const checks = useChecks();
  // So are the setups of the tools and the measurements.
  const toolRuns = useToolRuns();
  // And the openings of pull requests.
  const openings = useOpenings();
  // The task whose pull request the screen of the pull requests shows, or null for the list of its cards.
  const [pullTask, setPullTask] = useState<number | null>(null);
  // The form of a send back a control of the line of a card asked for there, until it closes.
  const [pullAsked, setPullAsked] = useState<PullAsked | null>(null);
  // Why an update from base pressed on the line of a card was refused, said on the screen of its pull request.
  const [pullRefused, setPullRefused] = useState<{ task: number; reason: string } | null>(null);
  const { update } = openings;
  // The form asked for in the panel of the task open, by a control there or elsewhere.
  const [asked, setAsked] = useState<Asked | null>(null);

  const open = (what: NonNullable<Opened>) => {
    if (opened === null && document.activeElement instanceof HTMLElement) {
      opener.current = document.activeElement;
    }
    if (what.kind !== "task" || opened?.kind !== "task" || opened.id !== what.id) {
      setAsked(null);
    }
    setOpened(what);
  };
  const openTask = (id: number) => {
    open({ kind: "task", id });
  };
  const openProject = (name: string) => {
    open({ kind: "project", name });
  };
  const openItem = (id: number) => {
    open({ kind: "item", id });
  };
  const toProjects = () => {
    setScreen("projects");
  };
  const openedTask = opened?.kind === "task" ? opened.id : null;
  const close = () => {
    setOpened(null);
    setAsked(null);
    const back = opener.current;
    opener.current = null;
    if (back?.isConnected === true) {
      back.focus();
    }
  };

  // Where a control that needs more than a press takes the person, from any screen.
  const acts = useMemo<TaskActs>(
    () => ({
      ask: (task: number, act: Ask) => {
        if (document.activeElement instanceof HTMLElement && opener.current === null) {
          opener.current = document.activeElement;
        }
        setOpened({ kind: "task", id: task });
        setAsked((before) => ({ act, count: (before?.count ?? 0) + 1 }));
      },
      pullRequest: (task: number, act?: PullAct) => {
        setOpened(null);
        setAsked(null);
        opener.current = null;
        setPullTask(task);
        setPullAsked(act === "send-back" ? { task } : null);
        setPullRefused(null);
        setScreen("pulls");
        // The update runs from here, and its screen follows it from the steps it tells.
        if (act === "update-from-base") {
          update(task).catch((error: unknown) => {
            setPullRefused({ task, reason: messageOf(error) });
          });
        }
      },
    }),
    [update],
  );

  const page = (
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
                if (id === "pulls") {
                  setPullTask(null);
                  setPullAsked(null);
                  setPullRefused(null);
                }
              }}
            >
              {label}
            </button>
          ))}
        </nav>
      </header>
      <div className={opened === null ? "app-body" : "app-body app-body-panel"}>
        <main className="app-main">
          {screen === "board" && (
            <Board
              project={project}
              onProject={setProject}
              opened={openedTask}
              onOpen={openTask}
              onAddTask={(name) => {
                setProject(name);
                setScreen("backlog");
              }}
              onAddProject={toProjects}
              onSessions={(name) => {
                setProject(name);
                setScreen("sessions");
              }}
            />
          )}
          {screen === "backlog" && (
            <Backlog
              project={project}
              onProject={setProject}
              opened={openedTask}
              onOpen={openTask}
              onAddProject={toProjects}
            />
          )}
          {screen === "pulls" && (
            <PullRequests
              project={project}
              onProject={setProject}
              onAddProject={toProjects}
              task={pullTask}
              onTask={(task) => {
                // What the line of a card asked of its pull request is done once the person leaves it.
                setPullTask(task);
                setPullAsked(null);
                setPullRefused(null);
              }}
              openings={openings}
              asked={pullAsked}
              onTaken={() => {
                setPullAsked(null);
              }}
              refused={pullRefused}
              onRefusalDone={() => {
                setPullRefused(null);
              }}
            />
          )}
          {screen === "plans" && (
            <Plans
              project={project}
              onProject={setProject}
              opened={opened?.kind === "item" ? opened.id : null}
              onOpen={openItem}
              onOpenTask={openTask}
              onOpenProject={openProject}
              onAddProject={toProjects}
            />
          )}
          {screen === "sessions" && (
            <Sessions project={project} onProject={setProject} capturing={capturing} onAddProject={toProjects} />
          )}
          {screen === "recipes" && (
            <Recipes project={project} onProject={setProject} onAddProject={toProjects} checks={checks} />
          )}
          {screen === "quality" && (
            <Quality
              project={project}
              onProject={setProject}
              onAddProject={toProjects}
              onRecipe={(name) => {
                setProject(name);
                setScreen("recipes");
              }}
              runs={toolRuns}
            />
          )}
          {screen === "projects" && (
            <Projects opened={opened?.kind === "project" ? opened.name : ""} onOpen={openProject} />
          )}
        </main>
        {opened?.kind === "task" && (
          <TaskPanel
            key={`task ${String(opened.id)}`}
            id={opened.id}
            onClose={close}
            onOpenItem={openItem}
            asked={asked}
            onAsk={(act) => {
              setAsked((before) => (act === null ? null : { act, count: (before?.count ?? 0) + 1 }));
            }}
          />
        )}
        {opened?.kind === "item" && (
          <PlanItemPanel key={`item ${String(opened.id)}`} id={opened.id} onClose={close} onOpenTask={openTask} />
        )}
        {opened?.kind === "project" && (
          <ProjectPanel
            key={`project ${opened.name}`}
            name={opened.name}
            onClose={close}
            onOpenRecipe={(name) => {
              close();
              setProject(name);
              setScreen("recipes");
            }}
          />
        )}
      </div>
      <footer className="app-footer">
        <BuildLine />
        <a className="app-footer-link" href={sourceAddress}>
          Source
        </a>
      </footer>
    </div>
  );

  return <ActsProvider value={acts}>{page}</ActsProvider>;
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

type AboutState = { status: "loading" } | { status: "ready"; about: About } | { status: "failed"; reason: string };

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
          setState({
            status: "failed",
            reason: error instanceof Error ? error.message : String(error),
          });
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
