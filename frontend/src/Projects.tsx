// The projects screen, and what the other screens show about the projects.
import { useId, useState, type SyntheticEvent } from "react";

import type { Core, Project, Survey } from "./core";
import { useCore } from "./CoreContext";
import { useRead } from "./read";
import { useWrite } from "./write";

const readProjects = (core: Core): Promise<Project[]> => core.projects();

interface NoProjectProps {
  /** Goes to where a project is added. */
  onAddProject: () => void;
}

/** What a screen shows in place of itself while no project is registered. */
export function NoProject({ onAddProject }: NoProjectProps) {
  return (
    <section className="empty-state" aria-labelledby="no-project-title">
      <h2 id="no-project-title" className="empty-state-title">
        No project yet
      </h2>
      <p className="empty-state-text">
        Add the repository of one of your checkouts, here or by running{" "}
        <code className="command">alamino project add</code> inside it. It appears here as soon as it is added.
      </p>
      <button type="button" className="button button-primary empty-state-action" onClick={onAddProject}>
        Add a project
      </button>
    </section>
  );
}

interface ProjectChoiceProps {
  names: string[];
  /** The project chosen, or "" for every project. */
  chosen: string;
  onChoose: (project: string) => void;
}

/** The choice of one project or every one, as --project is. With one project there is nothing to choose. */
export function ProjectChoice({ names, chosen, onChoose }: ProjectChoiceProps) {
  if (names.length < 2) {
    return null;
  }
  return (
    <label className="field">
      <span className="field-label">Project</span>
      <select
        className="select"
        value={chosen}
        onChange={(event) => {
          onChoose(event.target.value);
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
  );
}

/** The languages of a survey on one line, the largest first, as alamino project list prints them. */
export function languageNames(survey: Survey | null): string {
  if (survey === null) {
    return "Not read yet";
  }
  if (survey.languages.length === 0) {
    return "None found";
  }
  return survey.languages.map((language) => language.name).join(", ");
}

interface ProjectsProps {
  /** The project open in the panel, or "". */
  opened: string;
  onOpen: (project: string) => void;
}

/**
 * The projects: one is added here from a checkout chosen in the system's
 * dialog, and they are listed as alamino project list prints them. Each opens
 * in a panel, where it is changed, refreshed or removed.
 */
export function Projects({ opened, onOpen }: ProjectsProps) {
  const { value: projects, error, again } = useRead(readProjects);

  if (projects === null) {
    if (error !== null) {
      return (
        <section className="empty-state" role="alert" aria-labelledby="projects-error-title">
          <h2 id="projects-error-title" className="empty-state-title">
            The projects could not be read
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
        Reading the projects…
      </p>
    );
  }

  return (
    <div className="screen projects">
      <div className="screen-toolbar">
        <h2 className="screen-title">Projects</h2>
      </div>
      {error !== null && (
        <div className="notice notice-error" role="alert">
          <p>The projects could not be read again, so they may be out of date: {error}</p>
          <button type="button" className="button" onClick={again}>
            Try again
          </button>
        </div>
      )}
      <AddProject onOpen={onOpen} />
      <section className="project-list" aria-label="Registered projects">
        {projects.length === 0 ? (
          <p className="list-empty">No project is registered yet. Add one above.</p>
        ) : (
          <table className="tasks-table projects-table">
            <thead>
              <tr>
                <th scope="col">Project</th>
                <th scope="col" className="projects-repo">
                  Repository
                </th>
                <th scope="col" className="projects-languages">
                  Languages
                </th>
                <th scope="col" className="projects-checkout">
                  Checkout
                </th>
              </tr>
            </thead>
            <tbody>
              {projects.map((project) => (
                <tr key={project.id} className={project.name === opened ? "tasks-row-open" : undefined}>
                  <td className="projects-name">
                    <button
                      type="button"
                      className="link-button tasks-open"
                      aria-current={project.name === opened ? true : undefined}
                      onClick={() => {
                        onOpen(project.name);
                      }}
                    >
                      {project.name}
                    </button>
                    {project.mission !== "" && <span className="projects-mission">{project.mission}</span>}
                  </td>
                  <td className="projects-repo">{project.repo}</td>
                  <td className="projects-languages">{languageNames(project.survey)}</td>
                  <td className="projects-checkout fact-path">{project.checkout}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>
    </div>
  );
}

interface AddProjectProps {
  onOpen: (project: string) => void;
}

/**
 * The form that registers a project, as alamino project add does with --name
 * and --mission. The folder is chosen in the system's dialog, which the Go
 * side opens, so no path is typed or sent from here.
 */
function AddProject({ onOpen }: AddProjectProps) {
  const core = useCore();
  const [name, setName] = useState("");
  const [mission, setMission] = useState("");
  const [added, setAdded] = useState<Project | null>(null);
  const writing = useWrite();
  const formId = useId();

  const submit = (event: SyntheticEvent) => {
    event.preventDefault();
    setAdded(null);
    writing.run(
      () => core.addProject({ name: name.trim(), mission }),
      (project) => {
        // A dialog closed without a choice registers nothing, and keeps what was typed.
        if (project !== null) {
          setName("");
          setMission("");
          setAdded(project);
        }
      },
    );
  };

  return (
    <form className="add-task add-project" aria-labelledby={`${formId}-title`} noValidate onSubmit={submit}>
      <h3 id={`${formId}-title`} className="form-title">
        Add a project
      </h3>
      <p className="form-text">
        Choose a folder of your checkout of a repository on GitHub. alamino makes its own clone of the repository,
        fetches its default branch and reads its structure. Your checkout is only read.
      </p>
      <div className="add-project-fields">
        <label className="field field-stacked" htmlFor={`${formId}-name`}>
          <span className="field-label">Name</span>
          <input
            id={`${formId}-name`}
            className="input"
            type="text"
            placeholder="The name of the repository"
            autoComplete="off"
            spellCheck={false}
            value={name}
            onChange={(event) => {
              setName(event.target.value);
            }}
          />
        </label>
        <label className="field field-stacked add-project-mission" htmlFor={`${formId}-mission`}>
          <span className="field-label">Mission</span>
          <input
            id={`${formId}-mission`}
            className="input"
            type="text"
            placeholder="What the project is for (optional)"
            autoComplete="off"
            spellCheck
            value={mission}
            onChange={(event) => {
              setMission(event.target.value);
            }}
          />
        </label>
      </div>
      <div className="add-task-footer">
        <p className="field-label">{writing.busy ? "Registering. Fetching can take a while…" : ""}</p>
        <button type="submit" className="button button-primary" aria-busy={writing.busy ? true : undefined}>
          {writing.busy ? "Registering…" : "Choose the checkout…"}
        </button>
      </div>
      {writing.failure !== null && (
        <p className="form-failure" role="alert">
          {writing.failure}
        </p>
      )}
      {added !== null && (
        <p className="form-done" role="status">
          Registered{" "}
          <button
            type="button"
            className="link-button"
            onClick={() => {
              onOpen(added.name);
            }}
          >
            {added.name}
          </button>
          , the repository {added.repo}.
        </p>
      )}
    </form>
  );
}
