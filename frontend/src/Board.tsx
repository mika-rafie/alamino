import { useEffect, useId, useState } from "react";

import type { Board as BoardData, CapturedWork, Lane, ProjectBoard, Task } from "./core";
import { useCore } from "./CoreContext";
import { ago, at } from "./time";

/**
 * The board: for each project its lanes of tasks, then the work agents did in
 * it outside alamino. It shows what the Go side returns, which is what
 * alamino status prints, and reads it again whenever the data changes.
 */
export function Board() {
  const { board, error, retry } = useBoard();
  const [only, setOnly] = useState("");

  if (board === null) {
    if (error !== null) {
      return (
        <section className="empty-state" role="alert" aria-labelledby="board-error-title">
          <h2 id="board-error-title" className="empty-state-title">
            The board could not be read
          </h2>
          <p className="empty-state-text">{error}</p>
          <button type="button" className="button empty-state-action" onClick={retry}>
            Try again
          </button>
        </section>
      );
    }
    return (
      <p className="board-loading" aria-busy="true">
        Reading the board…
      </p>
    );
  }

  if (board.projects.length === 0) {
    return (
      <section className="empty-state" aria-labelledby="board-empty-title">
        <h2 id="board-empty-title" className="empty-state-title">
          No project yet
        </h2>
        <p className="empty-state-text">
          Register one by running <code className="command">alamino project add</code> inside its checkout. It
          appears here as soon as it is added.
        </p>
      </section>
    );
  }

  const names = board.projects.map((band) => band.name);
  // A project chosen and then removed by the command leaves every project shown.
  const chosen = names.includes(only) ? only : "";
  const bands = chosen === "" ? board.projects : board.projects.filter((band) => band.name === chosen);

  return (
    <div className="board">
      <div className="board-toolbar">
        <h2 className="board-title">Board</h2>
        {names.length > 1 && (
          <label className="field">
            <span className="field-label">Project</span>
            <select
              className="select"
              value={chosen}
              onChange={(event) => {
                setOnly(event.target.value);
              }}
            >
              <option value="">All projects</option>
              {names.map((name) => (
                <option key={name} value={name}>
                  {name}
                </option>
              ))}
            </select>
          </label>
        )}
      </div>
      {error !== null && (
        <div className="notice notice-error" role="alert">
          <p>The board could not be read again, so it may be out of date: {error}</p>
          <button type="button" className="button" onClick={retry}>
            Try again
          </button>
        </div>
      )}
      {bands.map((band) => (
        <Band key={band.name} band={band} />
      ))}
    </div>
  );
}

interface BoardState {
  board: BoardData | null;
  error: string | null;
}

/** Reads the board, again on every change, and again when asked. */
function useBoard(): BoardState & { retry: () => void } {
  const core = useCore();
  const [state, setState] = useState<BoardState>({ board: null, error: null });
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    let current = true;
    // Only the answer to the last read is shown, whatever order they come in.
    let latest = 0;
    const read = () => {
      const asked = ++latest;
      core.board().then(
        (board) => {
          if (current && asked === latest) {
            setState({ board, error: null });
          }
        },
        (error: unknown) => {
          if (current && asked === latest) {
            setState((before) => ({ board: before.board, error: messageOf(error) }));
          }
        },
      );
    };
    read();
    const stop = core.onChange(read);
    return () => {
      current = false;
      stop();
    };
  }, [core, attempt]);

  return {
    ...state,
    retry: () => {
      setAttempt((count) => count + 1);
    },
  };
}

function messageOf(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}

function Band({ band }: { band: ProjectBoard }) {
  const titleId = useId();
  const listed = band.lanes.reduce((count, lane) => count + lane.tasks.length + lane.more, 0);

  return (
    <section className="band" aria-labelledby={titleId}>
      <header className="band-header">
        <h3 id={titleId} className="band-name">
          {band.name}
        </h3>
        <span className="band-repo">{band.repo}</span>
      </header>
      {listed === 0 ? (
        <p className="band-empty">
          No task yet. Add one with <code className="command">alamino task add --project {band.name}</code>.
        </p>
      ) : (
        <div className="lanes">
          {band.lanes.map((lane) => (
            <LaneColumn key={lane.id} lane={lane} />
          ))}
        </div>
      )}
      <Captured band={band} />
    </section>
  );
}

function LaneColumn({ lane }: { lane: Lane }) {
  const titleId = useId();

  return (
    <section className="lane" aria-labelledby={titleId}>
      <h4 className="lane-header">
        <span id={titleId}>{lane.label}</span>
        <span className="lane-count">
          <span className="visually-hidden">: </span>
          {lane.tasks.length + lane.more}
          <span className="visually-hidden"> {lane.tasks.length + lane.more === 1 ? "task" : "tasks"}</span>
        </span>
      </h4>
      {lane.tasks.length === 0 ? (
        <p className="lane-empty">No task</p>
      ) : (
        <ol className="cards">
          {lane.tasks.map((task) => (
            <TaskCard key={task.id} task={task} lane={lane} />
          ))}
        </ol>
      )}
      {lane.more > 0 && <p className="lane-more">{counted(lane.more, "older task")} not shown</p>}
    </section>
  );
}

function TaskCard({ task, lane }: { task: Task; lane: Lane }) {
  return (
    <li className="card">
      <p className="card-title">{task.title}</p>
      <p className="card-meta">
        <span className="card-id">#{task.id}</span>
        {/* The lane already says what the status of most tasks is. */}
        {task.status.label !== lane.label && <span>{task.status.label}</span>}
        {task.from !== null && <span className="card-from">from {task.from.plan}</span>}
        {task.closedAt !== null && (
          <span>
            closed <Moment moment={task.closedAt} />
          </span>
        )}
      </p>
    </li>
  );
}

function Captured({ band }: { band: ProjectBoard }) {
  const titleId = useId();

  return (
    <section className="captured" aria-labelledby={titleId}>
      <h4 id={titleId} className="captured-title">
        Agent work outside alamino
      </h4>
      {band.captured.length === 0 ? (
        <p className="captured-empty">
          None captured. <code className="command">alamino session capture</code> looks at what the agents kept.
        </p>
      ) : (
        <table className="captured-table">
          <thead>
            <tr>
              <th scope="col">Branch</th>
              <th scope="col">Agents</th>
              <th scope="col" className="captured-number">
                Sessions
              </th>
              <th scope="col">Last active</th>
            </tr>
          </thead>
          <tbody>
            {band.captured.map((work) => (
              <CapturedRow key={work.branch} work={work} />
            ))}
          </tbody>
        </table>
      )}
      {band.capturedMore > 0 && (
        <p className="captured-more">{counted(band.capturedMore, "older branch", "older branches")} not shown</p>
      )}
    </section>
  );
}

function CapturedRow({ work }: { work: CapturedWork }) {
  return (
    <tr>
      <td className="captured-branch">
        {work.branch === "" ? <span className="captured-none">No branch</span> : work.branch}
      </td>
      <td>{work.agents.join(", ")}</td>
      <td className="captured-number">{work.sessions}</td>
      <td>
        <Moment moment={work.lastActivity} />
      </td>
    </tr>
  );
}

function Moment({ moment }: { moment: string }) {
  return (
    <time dateTime={moment} title={at(moment)}>
      {ago(moment)}
    </time>
  );
}

function counted(count: number, one: string, many = `${one}s`): string {
  return `${String(count)} ${count === 1 ? one : many}`;
}
