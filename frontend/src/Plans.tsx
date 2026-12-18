// The plans screen: the plan files of each project, cut into their items.
import { useEffect, useId, useState } from "react";

import type { Core, Plan, PlanItem, PlanNote, PlanReading, Project } from "./core";
import { useCore } from "./CoreContext";
import { NoProject, ProjectChoice } from "./Projects";
import { messageOf, useRead } from "./read";

const readProjects = (core: Core): Promise<Project[]> => core.projects();

/** The deepest an item is drawn inside the one above it. Deeper headings are drawn at this depth. */
const maxDepth = 5;

interface PlansProps {
  /** The project chosen, or "" for every project. */
  project: string;
  onProject: (project: string) => void;
  /** The item open in the panel, or null. */
  opened: number | null;
  onOpen: (item: number) => void;
  onOpenTask: (task: number) => void;
  onOpenProject: (project: string) => void;
  /** Goes to where a project is added. */
  onAddProject: () => void;
}

/**
 * The plan files of every project, or of the one chosen, each cut into its
 * items, with the tasks made from each. The files are read again when the
 * screen opens and when asked, as alamino plan list reads them, and what was
 * read is shown again whenever the data changes.
 */
export function Plans({ project, onProject, opened, onOpen, onOpenTask, onOpenProject, onAddProject }: PlansProps) {
  const { value: projects, error, again } = useRead(readProjects);

  if (projects === null) {
    if (error !== null) {
      return (
        <section className="empty-state" role="alert" aria-labelledby="plans-error-title">
          <h2 id="plans-error-title" className="empty-state-title">
            The plans could not be read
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
        Reading the plans…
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
    <PlanFiles
      projects={chosen === "" ? projects : projects.filter((p) => p.name === chosen)}
      names={names}
      chosen={chosen}
      projectsError={error}
      againProjects={again}
      onProject={onProject}
      opened={opened}
      onOpen={onOpen}
      onOpenTask={onOpenTask}
      onOpenProject={onOpenProject}
    />
  );
}

interface PlanFilesProps {
  /** The projects whose plans are shown. */
  projects: Project[];
  names: string[];
  chosen: string;
  projectsError: string | null;
  againProjects: () => void;
  onProject: (project: string) => void;
  opened: number | null;
  onOpen: (item: number) => void;
  onOpenTask: (task: number) => void;
  onOpenProject: (project: string) => void;
}

function PlanFiles({
  projects,
  names,
  chosen,
  projectsError,
  againProjects,
  onProject,
  opened,
  onOpen,
  onOpenTask,
  onOpenProject,
}: PlanFilesProps) {
  const files = usePlanFiles(chosen);

  return (
    <div className="screen plans">
      <div className="screen-toolbar">
        <h2 className="screen-title">Plans</h2>
        <div className="screen-filters">
          <ProjectChoice names={names} chosen={chosen} onChoose={onProject} />
          <button
            type="button"
            className="button"
            aria-busy={files.reading ? true : undefined}
            aria-disabled={files.reading ? true : undefined}
            onClick={() => {
              if (!files.reading) {
                files.readAgain();
              }
            }}
          >
            {files.reading ? "Reading the files…" : "Read the files again"}
          </button>
        </div>
      </div>
      {projectsError !== null && (
        <div className="notice notice-error" role="alert">
          <p>The projects could not be read again, so they may be out of date: {projectsError}</p>
          <button type="button" className="button" onClick={againProjects}>
            Try again
          </button>
        </div>
      )}
      {files.plans === null ? (
        files.error === null ? (
          <p className="list-loading" aria-busy="true">
            Reading the plan files…
          </p>
        ) : (
          <div className="notice notice-error" role="alert">
            <p>The plan files could not be read: {files.error}</p>
            <button type="button" className="button" onClick={files.readAgain}>
              Try again
            </button>
          </div>
        )
      ) : (
        <>
          {files.error !== null && (
            <div className="notice notice-error" role="alert">
              <p>The plan files could not be read again, so they may be out of date: {files.error}</p>
              <button type="button" className="button" onClick={files.readAgain}>
                Try again
              </button>
            </div>
          )}
          {projects.map((project) => (
            <ProjectPlans
              key={project.id}
              project={project}
              plans={files.plans?.filter((p) => p.project === project.name) ?? []}
              reading={files.readings.get(project.name) ?? null}
              opened={opened}
              onOpen={onOpen}
              onOpenTask={onOpenTask}
              onOpenProject={onOpenProject}
            />
          ))}
        </>
      )}
    </div>
  );
}

/** The plan files a screen shows, and where the reading of them stands. */
interface PlanFilesState {
  /** The plan files as last read or stored, or null until the files were read once. */
  plans: Plan[] | null;
  /** The last reading of each project: why its checkout could not be read, and what was left out. */
  readings: ReadonlyMap<string, PlanReading>;
  /** Why the last read failed, or null when it did not. */
  error: string | null;
  /** True while the files are being read. */
  reading: boolean;
  /** Reads the files again now. */
  readAgain: () => void;
}

/**
 * Reads the plan files of every project, or of the one named, when the
 * screen opens and when asked, as alamino plan list does. Reading the files
 * stores what was read, and so changes the data, so on a change only what
 * was stored is read again, or each reading would cause the next.
 *
 * Of the answers, the one asked last that has come is kept, whatever order
 * they come in.
 */
function usePlanFiles(project: string): PlanFilesState {
  const core = useCore();
  const [attempt, setAttempt] = useState(0);
  const [state, setState] = useState<{ project: string; plans: Plan[] | null; error: string | null }>({
    project,
    plans: null,
    error: null,
  });
  const [readings, setReadings] = useState<ReadonlyMap<string, PlanReading>>(new Map());
  // The reading of the files that last answered, to tell whether one is under way.
  const [settled, setSettled] = useState<{ project: string; attempt: number } | null>(null);

  useEffect(() => {
    let current = true;
    let asked = 0;
    let shown = 0;
    const keep = (answer: number, plans: Plan[]) => {
      if (current && answer > shown) {
        shown = answer;
        setState({ project, plans, error: null });
      }
    };
    const fail = (answer: number, error: unknown) => {
      if (current && answer > shown) {
        shown = answer;
        setState((before) => ({
          project,
          plans: before.project === project ? before.plans : null,
          error: messageOf(error),
        }));
      }
    };

    const first = ++asked;
    core.refreshPlans(project).then(
      (found) => {
        if (!current) {
          return;
        }
        setReadings((before) => new Map([...before, ...found.map((reading) => [reading.project, reading] as const)]));
        setSettled({ project, attempt });
        keep(
          first,
          found.flatMap((reading) => reading.plans),
        );
      },
      (error: unknown) => {
        if (!current) {
          return;
        }
        setSettled({ project, attempt });
        fail(first, error);
      },
    );
    const stop = core.onChange(() => {
      const answer = ++asked;
      core.plans(project).then(
        (plans) => {
          keep(answer, plans);
        },
        (error: unknown) => {
          fail(answer, error);
        },
      );
    });
    return () => {
      current = false;
      stop();
    };
  }, [core, project, attempt]);

  const answered = state.project === project && settled?.project === project;
  return {
    plans: answered ? state.plans : null,
    readings,
    error: state.project === project ? state.error : null,
    reading: settled?.project !== project || settled.attempt !== attempt,
    readAgain: () => {
      setAttempt((count) => count + 1);
    },
  };
}

interface ProjectPlansProps {
  project: Project;
  plans: Plan[];
  /** The last reading of the project's files, or null before the first. */
  reading: PlanReading | null;
  opened: number | null;
  onOpen: (item: number) => void;
  onOpenTask: (task: number) => void;
  onOpenProject: (project: string) => void;
}

/** The plan files of one project, in a band, as alamino plan list prints them. */
function ProjectPlans({ project, plans, reading, opened, onOpen, onOpenTask, onOpenProject }: ProjectPlansProps) {
  const titleId = useId();
  const problem = reading?.problem ?? "";

  return (
    <section className="band plans-band" aria-labelledby={titleId}>
      <header className="band-header">
        <h3 id={titleId} className="band-name">
          {project.name}
        </h3>
        <span className="band-repo">{project.repo}</span>
      </header>
      {problem !== "" && (
        <div className="notice notice-error" role="alert">
          <p>
            The plan files were not read: {problem}
            {plans.length > 0 && <> What is shown is what was read the last time.</>}
          </p>
        </div>
      )}
      {plans.length === 0 && problem === "" && (
        <p className="band-empty">
          No plan file. alamino looks for{" "}
          {project.planPatterns.map((pattern, index) => (
            <span key={pattern}>
              {index > 0 && ", "}
              <code className="command">{pattern}</code>
            </span>
          ))}
          .{" "}
          <button
            type="button"
            className="link-button"
            onClick={() => {
              onOpenProject(project.name);
            }}
          >
            Change the names
          </button>
        </p>
      )}
      {plans.map((plan) => (
        <PlanFile key={plan.id} plan={plan} opened={opened} onOpen={onOpen} onOpenTask={onOpenTask} />
      ))}
      {reading !== null && reading.notes.length > 0 && <LeftOut notes={reading.notes} />}
    </section>
  );
}

interface PlanFileProps {
  plan: Plan;
  opened: number | null;
  onOpen: (item: number) => void;
  onOpenTask: (task: number) => void;
}

/** One plan file and its items, each drawn inside the heading above it. */
function PlanFile({ plan, opened, onOpen, onOpenTask }: PlanFileProps) {
  const titleId = useId();
  const top = topLevel(plan.items);
  const name = plan.path.slice(plan.path.lastIndexOf("/") + 1);

  return (
    <section className="plan-file" aria-labelledby={titleId}>
      <header className="plan-file-header">
        <h4 id={titleId} className="plan-file-path">
          {plan.path}
        </h4>
        {plan.title !== name && <span className="plan-file-title">{plan.title}</span>}
        {plan.goneAt !== null && <span className="plan-gone">No longer in the checkout</span>}
      </header>
      {plan.items.length === 0 ? (
        <p className="plan-file-empty">Nothing is written in this file.</p>
      ) : (
        <ol className="plan-items">
          {plan.items.map((item) => (
            <PlanItemRow
              key={item.id}
              item={item}
              depth={Math.min(Math.max(item.level - top, 0), maxDepth)}
              open={item.id === opened}
              onOpen={onOpen}
              onOpenTask={onOpenTask}
            />
          ))}
        </ol>
      )}
    </section>
  );
}

/**
 * The level of the highest heading among the items of a file, so the list
 * starts at the margin whatever level the file starts at.
 */
function topLevel(items: PlanItem[]): number {
  const levels = items.map((item) => item.level).filter((level) => level > 0);
  return levels.length === 0 ? 0 : Math.min(...levels);
}

interface PlanItemRowProps {
  item: PlanItem;
  depth: number;
  open: boolean;
  onOpen: (item: number) => void;
  onOpenTask: (task: number) => void;
}

function PlanItemRow({ item, depth, open, onOpen, onOpenTask }: PlanItemRowProps) {
  return (
    <li className={open ? "plan-item plan-item-open" : "plan-item"}>
      <span className="plan-item-number number">{item.id}</span>
      <span className={`plan-item-title plan-item-depth-${String(depth)}`}>
        <button
          type="button"
          className="link-button tasks-open"
          aria-current={open ? true : undefined}
          onClick={() => {
            onOpen(item.id);
          }}
        >
          {item.title}
        </button>
        {item.goneAt !== null && <span className="plan-gone">No longer in the file</span>}
      </span>
      <span className="plan-item-facts">
        {item.missing.length > 0 && (
          <span className="plan-item-missing">
            {item.missing.length === 1 ? "1 path missing" : `${String(item.missing.length)} paths missing`}
          </span>
        )}
        {item.tasks.map((task) => (
          <button
            key={task.id}
            type="button"
            className="link-button plan-item-task"
            aria-label={`Task ${String(task.id)}, ${task.status.label}`}
            onClick={() => {
              onOpenTask(task.id);
            }}
          >
            <span className="number">#{task.id}</span> {task.status.label}
          </button>
        ))}
      </span>
    </li>
  );
}

/** The files a reading left out, and why, as alamino plan list prints them under "Left out". */
function LeftOut({ notes }: { notes: PlanNote[] }) {
  return (
    <details className="plan-notes">
      <summary>
        Left out: {notes.length === 1 ? "1 file" : `${String(notes.length)} files`}
      </summary>
      <ul className="plan-notes-list">
        {notes.map((note) => (
          <li key={`${note.path}\n${note.problem}`}>
            <span className="fact-path">{note.path}</span>: {note.problem}
          </li>
        ))}
      </ul>
    </details>
  );
}
