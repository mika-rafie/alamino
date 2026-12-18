import { useId } from "react";

import type { Board as BoardData, CapturedWork, Core, Lane, ProjectBoard, Task } from "./core";
import { counted, Moment } from "./Moment";
import { NoProject, ProjectChoice } from "./Projects";
import { useRead } from "./read";
import { TaskControls } from "./TaskControls";

const readBoard = (core: Core): Promise<BoardData> => core.board();

interface BoardProps {
  /** The project chosen, or "" for every project. */
  project: string;
  onProject: (project: string) => void;
  /** The task open in the panel, or null. */
  opened: number | null;
  onOpen: (task: number) => void;
  /** Goes to where a task is added to a project. */
  onAddTask: (project: string) => void;
  /** Goes to where a project is added. */
  onAddProject: () => void;
  /** Goes to the sessions of a project. */
  onSessions: (project: string) => void;
}

/**
 * The board: for each project its lanes of tasks, then the work agents did in
 * it outside alamino. It shows what the Go side returns, which is what
 * alamino status prints, and reads it again whenever the data changes.
 */
export function Board({ project, onProject, opened, onOpen, onAddTask, onAddProject, onSessions }: BoardProps) {
  const { value: board, error, again } = useRead(readBoard);

  if (board === null) {
    if (error !== null) {
      return (
        <section className="empty-state" role="alert" aria-labelledby="board-error-title">
          <h2 id="board-error-title" className="empty-state-title">
            The board could not be read
          </h2>
          <p className="empty-state-text">{error}</p>
          <button type="button" className="button empty-state-action" onClick={again}>
            Try again
          </button>
        </section>
      );
    }
    return (
      <p className="screen-loading" aria-busy="true">
        Reading the board…
      </p>
    );
  }

  if (board.projects.length === 0) {
    return <NoProject onAddProject={onAddProject} />;
  }

  const names = board.projects.map((band) => band.name);
  // A project chosen and then removed by the command leaves every project shown.
  const chosen = names.includes(project) ? project : "";
  const bands = chosen === "" ? board.projects : board.projects.filter((band) => band.name === chosen);

  return (
    <div className="screen board">
      <div className="screen-toolbar">
        <h2 className="screen-title">Board</h2>
        <ProjectChoice names={names} chosen={chosen} onChoose={onProject} />
      </div>
      {error !== null && (
        <div className="notice notice-error" role="alert">
          <p>The board could not be read again, so it may be out of date: {error}</p>
          <button type="button" className="button" onClick={again}>
            Try again
          </button>
        </div>
      )}
      {bands.map((band) => (
        <Band
          key={band.name}
          band={band}
          opened={opened}
          onOpen={onOpen}
          onAddTask={onAddTask}
          onSessions={onSessions}
        />
      ))}
    </div>
  );
}

interface TaskOpening {
  opened: number | null;
  onOpen: (task: number) => void;
}

interface BandProps extends TaskOpening {
  band: ProjectBoard;
  onAddTask: (project: string) => void;
  onSessions: (project: string) => void;
}

function Band({ band, opened, onOpen, onAddTask, onSessions }: BandProps) {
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
          No task yet.{" "}
          <button
            type="button"
            className="link-button"
            onClick={() => {
              onAddTask(band.name);
            }}
          >
            Add one in the backlog
          </button>{" "}
          or with <code className="command">alamino task add --project {band.name}</code>.
        </p>
      ) : (
        <div className="lanes">
          {band.lanes.map((lane) => (
            <LaneColumn key={lane.id} lane={lane} opened={opened} onOpen={onOpen} />
          ))}
        </div>
      )}
      <Captured band={band} onSessions={onSessions} />
    </section>
  );
}

function LaneColumn({ lane, opened, onOpen }: { lane: Lane } & TaskOpening) {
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
            <TaskCard key={task.id} task={task} lane={lane} open={task.id === opened} onOpen={onOpen} />
          ))}
        </ol>
      )}
      {lane.more > 0 && <p className="lane-more">{counted(lane.more, "older task")} not shown</p>}
    </section>
  );
}

interface TaskCardProps {
  task: Task;
  lane: Lane;
  /** Says the task is the one open in the panel. */
  open: boolean;
  onOpen: (task: number) => void;
}

function TaskCard({ task, lane, open, onOpen }: TaskCardProps) {
  return (
    <li className={open ? "card card-open" : "card"}>
      <button
        type="button"
        className="card-title"
        aria-current={open ? true : undefined}
        onClick={() => {
          onOpen(task.id);
        }}
      >
        {task.title}
      </button>
      <p className="card-meta">
        <span className="number">#{task.id}</span>
        {/* The lane already says what the status of most tasks is. */}
        {task.status.label !== lane.label && <span>{task.status.label}</span>}
        {task.from !== null && <span className="card-from">from {task.from.plan}</span>}
        {task.closedAt !== null && (
          <span>
            closed <Moment moment={task.closedAt} />
          </span>
        )}
      </p>
      <TaskControls task={task} compact />
    </li>
  );
}

function Captured({ band, onSessions }: { band: ProjectBoard; onSessions: (project: string) => void }) {
  const titleId = useId();

  return (
    <section className="captured" aria-labelledby={titleId}>
      <h4 id={titleId} className="captured-title">
        Agent work outside alamino
      </h4>
      {band.captured.length === 0 ? (
        <p className="captured-empty">
          None captured. alamino looks at the sessions of Claude Code, Codex and Copilot when the window opens and
          every five minutes.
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
        <p className="captured-more">
          {counted(band.capturedMore, "older branch", "older branches")} not shown.{" "}
          <button
            type="button"
            className="link-button"
            onClick={() => {
              onSessions(band.name);
            }}
          >
            See the sessions
          </button>
        </p>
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
