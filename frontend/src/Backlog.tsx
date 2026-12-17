import { useCallback, useId, useRef, useState, type SyntheticEvent } from "react";

import type { Core, Project, Task } from "./core";
import { useCore } from "./CoreContext";
import { Moment } from "./Moment";
import { NoProject, ProjectChoice } from "./Projects";
import { messageOf, useRead } from "./read";

const readProjects = (core: Core): Promise<Project[]> => core.projects();

interface BacklogProps {
  /** The project chosen, or "" for every project. */
  project: string;
  onProject: (project: string) => void;
  /** The task open in the panel, or null. */
  opened: number | null;
  onOpen: (task: number) => void;
  /** Goes to where a project is added. */
  onAddProject: () => void;
}

/**
 * The backlog: a task is added here, and the tasks are listed as alamino task
 * list prints them, of every project or of the one chosen, with the closed
 * ones when asked.
 */
export function Backlog({ project, onProject, opened, onOpen, onAddProject }: BacklogProps) {
  const { value: projects, error, again } = useRead(readProjects);
  const [closed, setClosed] = useState(false);
  const closedId = useId();

  if (projects === null) {
    if (error !== null) {
      return (
        <section className="empty-state" role="alert" aria-labelledby="backlog-error-title">
          <h2 id="backlog-error-title" className="empty-state-title">
            The backlog could not be read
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
        Reading the backlog…
      </p>
    );
  }

  if (projects.length === 0) {
    return <NoProject onAddProject={onAddProject} />;
  }

  const names = projects.map((p) => p.name);
  // A project chosen and then removed by the command leaves every project shown.
  const chosen = names.includes(project) ? project : "";

  return (
    <div className="screen backlog">
      <div className="screen-toolbar">
        <h2 className="screen-title">Backlog</h2>
        <div className="screen-filters">
          <ProjectChoice names={names} chosen={chosen} onChoose={onProject} />
          <label className="check" htmlFor={closedId}>
            <input
              id={closedId}
              type="checkbox"
              checked={closed}
              onChange={(event) => {
                setClosed(event.target.checked);
              }}
            />
            Show closed tasks
          </label>
        </div>
      </div>
      {error !== null && (
        <div className="notice notice-error" role="alert">
          <p>The projects could not be read again, so they may be out of date: {error}</p>
          <button type="button" className="button" onClick={again}>
            Try again
          </button>
        </div>
      )}
      <AddTask names={names} chosen={chosen} onOpen={onOpen} />
      <TaskList project={chosen} closed={closed} opened={opened} onOpen={onOpen} />
    </div>
  );
}

interface AddTaskProps {
  names: string[];
  /** The project chosen for the screen, which a new task goes to unless another is picked. */
  chosen: string;
  onOpen: (task: number) => void;
}

/** The form that adds a task, as alamino task add does with --project and --body. */
function AddTask({ names, chosen, onOpen }: AddTaskProps) {
  const core = useCore();
  const [title, setTitle] = useState("");
  const [body, setBody] = useState("");
  // A project picked here holds until the project of the screen changes.
  const [picked, setPicked] = useState({ along: chosen, name: chosen });
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState<string | null>(null);
  const [added, setAdded] = useState<Task | null>(null);
  const titleInput = useRef<HTMLInputElement>(null);
  const formId = useId();

  const only = names.length === 1 ? (names[0] ?? "") : "";
  const target = only !== "" ? only : picked.along === chosen ? picked.name : chosen;

  const submit = (event?: SyntheticEvent) => {
    event?.preventDefault();
    if (busy) {
      return;
    }
    if (target === "") {
      setFailure("Choose the project the task is for.");
      return;
    }
    setBusy(true);
    setFailure(null);
    setAdded(null);
    core.addTask({ project: target, title, body }).then(
      (task) => {
        setBusy(false);
        setTitle("");
        setBody("");
        setAdded(task);
        titleInput.current?.focus();
      },
      (error: unknown) => {
        setBusy(false);
        setFailure(messageOf(error));
      },
    );
  };

  return (
    <form className="add-task" aria-labelledby={`${formId}-title`} noValidate onSubmit={submit}>
      <h3 id={`${formId}-title`} className="visually-hidden">
        Add a task
      </h3>
      <label className="visually-hidden" htmlFor={`${formId}-task`}>
        Title
      </label>
      <input
        ref={titleInput}
        id={`${formId}-task`}
        className="input add-task-title"
        type="text"
        placeholder="What is there to do?"
        autoComplete="off"
        spellCheck
        value={title}
        onChange={(event) => {
          setTitle(event.target.value);
        }}
      />
      <label className="visually-hidden" htmlFor={`${formId}-body`}>
        More about it
      </label>
      <textarea
        id={`${formId}-body`}
        className="input add-task-body"
        placeholder="More about it, on as many lines as it takes (optional)"
        rows={3}
        spellCheck
        value={body}
        onChange={(event) => {
          setBody(event.target.value);
        }}
        onKeyDown={(event) => {
          // A new line is what Enter means here, so the shortcut of the form is Ctrl or Cmd with Enter.
          if (event.key === "Enter" && (event.metaKey || event.ctrlKey)) {
            submit();
          }
        }}
      />
      <div className="add-task-footer">
        {only === "" ? (
          <label className="field">
            <span className="field-label">For</span>
            <select
              className="select"
              value={target}
              onChange={(event) => {
                setPicked({ along: chosen, name: event.target.value });
              }}
            >
              <option value="" disabled>
                Choose a project
              </option>
              {names.map((name) => (
                <option key={name} value={name}>
                  {name}
                </option>
              ))}
            </select>
          </label>
        ) : (
          <p className="field-label">
            For <span className="add-task-project">{only}</span>
          </p>
        )}
        <button type="submit" className="button button-primary" aria-busy={busy ? true : undefined}>
          {busy ? "Adding…" : "Add task"}
        </button>
      </div>
      {failure !== null && (
        <p className="form-failure" role="alert">
          {failure}
        </p>
      )}
      {added !== null && (
        <p className="form-done" role="status">
          Added{" "}
          <button
            type="button"
            className="link-button"
            onClick={() => {
              onOpen(added.id);
            }}
          >
            task #{added.id}
          </button>{" "}
          to {added.project}.
        </p>
      )}
    </form>
  );
}

interface TaskListProps {
  /** The project whose tasks are listed, or "" for every project. */
  project: string;
  closed: boolean;
  opened: number | null;
  onOpen: (task: number) => void;
}

function TaskList({ project, closed, opened, onOpen }: TaskListProps) {
  const read = useCallback((core: Core) => core.tasks({ project, closed }), [project, closed]);
  const { value: tasks, error, again } = useRead(read);

  if (tasks === null) {
    if (error !== null) {
      return (
        <div className="notice notice-error" role="alert">
          <p>The tasks could not be read: {error}</p>
          <button type="button" className="button" onClick={again}>
            Try again
          </button>
        </div>
      );
    }
    return (
      <p className="list-loading" aria-busy="true">
        Reading the tasks…
      </p>
    );
  }

  return (
    <section className="task-list" aria-label={closed ? "Tasks" : "Open tasks"}>
      {error !== null && (
        <div className="notice notice-error" role="alert">
          <p>The tasks could not be read again, so they may be out of date: {error}</p>
          <button type="button" className="button" onClick={again}>
            Try again
          </button>
        </div>
      )}
      {tasks.length === 0 ? (
        <p className="list-empty">{closed ? "No task yet." : "No open task. Add one above."}</p>
      ) : (
        <table className="tasks-table">
          <thead>
            <tr>
              <th scope="col" className="tasks-number">
                #
              </th>
              <th scope="col">Task</th>
              <th scope="col" className="tasks-project">
                Project
              </th>
              <th scope="col" className="tasks-status">
                Status
              </th>
              <th scope="col" className="tasks-added">
                Added
              </th>
            </tr>
          </thead>
          <tbody>
            {tasks.map((task) => (
              <tr key={task.id} className={task.id === opened ? "tasks-row-open" : undefined}>
                <td className="tasks-number number">{task.id}</td>
                <td className="tasks-title">
                  <button
                    type="button"
                    className="link-button tasks-open"
                    aria-current={task.id === opened ? true : undefined}
                    onClick={() => {
                      onOpen(task.id);
                    }}
                  >
                    {task.title}
                  </button>
                  {task.from !== null && <span className="tasks-from">from {task.from.plan}</span>}
                </td>
                <td className="tasks-project">{task.project}</td>
                <td className="tasks-status">{task.status.label}</td>
                <td className="tasks-added">
                  <Moment moment={task.createdAt} />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </section>
  );
}
