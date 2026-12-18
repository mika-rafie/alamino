// The sessions screen: the work agents did in the projects, session by session.
import { useCallback, useId, useState } from "react";

import type { Capturing } from "./capture";
import type { Core, Project, Session } from "./core";
import { counted, Moment } from "./Moment";
import { NoProject, ProjectChoice } from "./Projects";
import { useRead } from "./read";
import { ListLoading, ReadFailed, ScreenFailed, ScreenLoading } from "./States";
import { at } from "./time";

const readProjects = (core: Core): Promise<Project[]> => core.projects();

interface SessionsProps {
  /** The project chosen, or "" for every project. */
  project: string;
  onProject: (project: string) => void;
  /** The looks at the sessions the agents kept, which the window makes on its own. */
  capturing: Capturing;
  /** Goes to where a project is added. */
  onAddProject: () => void;
}

/**
 * The sessions of every project, or of the one chosen, the last active first,
 * as alamino session list prints them, with the older ones when asked. Above
 * them is what the last look at the agents found, and a control to look again.
 */
export function Sessions({ project, onProject, capturing, onAddProject }: SessionsProps) {
  const { value: projects, error, again } = useRead(readProjects);
  const [all, setAll] = useState(false);
  const allId = useId();

  if (projects === null) {
    return error === null ? (
      <ScreenLoading>Reading the sessions…</ScreenLoading>
    ) : (
      <ScreenFailed title="The sessions could not be read" error={error} again={again} />
    );
  }

  if (projects.length === 0) {
    return <NoProject onAddProject={onAddProject} />;
  }

  const names = projects.map((p) => p.name);
  // A project chosen and then removed by the command leaves every project shown.
  const chosen = names.includes(project) ? project : "";

  return (
    <div className="screen sessions">
      <div className="screen-toolbar">
        <h2 className="screen-title">Sessions</h2>
        <div className="screen-filters">
          <ProjectChoice names={names} chosen={chosen} onChoose={onProject} />
          <label className="check" htmlFor={allId}>
            <input
              id={allId}
              type="checkbox"
              checked={all}
              onChange={(event) => {
                setAll(event.target.checked);
              }}
            />
            Show older sessions
          </label>
          <button
            type="button"
            className="button"
            aria-busy={capturing.busy ? true : undefined}
            aria-disabled={capturing.busy ? true : undefined}
            onClick={capturing.lookAgain}
          >
            {capturing.busy ? "Looking…" : "Look again"}
          </button>
        </div>
      </div>
      {error !== null && (
        <ReadFailed
          what="The projects could not be read again, so they may be out of date"
          error={error}
          again={again}
        />
      )}
      <LastLook capturing={capturing} />
      <SessionTable
        project={chosen}
        all={all}
        withProject={chosen === "" && names.length > 1}
        capturing={capturing}
        onAll={() => {
          setAll(true);
        }}
      />
    </div>
  );
}

/** What the last look at the sessions of the agents found, as alamino session capture prints it. */
function LastLook({ capturing }: { capturing: Capturing }) {
  const { last, error, busy, lookAgain } = capturing;

  return (
    <>
      {error !== null && (
        <ReadFailed
          what={
            last === null
              ? "The sessions the agents kept could not be looked at"
              : "The sessions the agents kept could not be looked at again, so what is listed may be out of date"
          }
          error={error}
          again={lookAgain}
        />
      )}
      {last === null ? (
        busy && <ListLoading>Looking at the sessions the agents kept…</ListLoading>
      ) : (
        <p className="capture-facts">
          <span>
            Looked <Moment moment={last.at} />
          </span>
          <span>
            {counted(last.capture.found, "session")} since <time dateTime={last.capture.since}>{at(last.capture.since)}</time>
          </span>
          <span>{last.capture.kept} in a registered project</span>
          <span>{last.capture.new} new</span>
        </p>
      )}
      {last?.capture.problems.map((problem) => (
        <div key={problem.agent} className="notice notice-error" role="alert">
          <p>
            The sessions of {problem.agent} were not read: {problem.problem}
          </p>
        </div>
      ))}
    </>
  );
}

interface SessionTableProps {
  /** The project whose sessions are listed, or "" for every project. */
  project: string;
  all: boolean;
  /** Says each session names its project, because more than one is listed. */
  withProject: boolean;
  capturing: Capturing;
  /** Lists every session, however old. */
  onAll: () => void;
}

function SessionTable({ project, all, withProject, capturing, onAll }: SessionTableProps) {
  const read = useCallback((core: Core) => core.sessions(project, all), [project, all]);
  const { value: list, error, again } = useRead(read);

  if (list === null) {
    return error === null ? (
      <ListLoading>Reading the sessions…</ListLoading>
    ) : (
      <ReadFailed what="The sessions could not be read" error={error} again={again} />
    );
  }

  return (
    <section className="session-list" aria-label="Sessions">
      {error !== null && (
        <ReadFailed
          what="The sessions could not be read again, so they may be out of date"
          error={error}
          again={again}
        />
      )}
      {list.sessions.length === 0 ? (
        <p className="list-empty">
          {capturing.last === null && capturing.busy
            ? "No session is stored yet."
            : `No agent was seen working in ${project === "" ? "a registered project" : project} yet.`}{" "}
          alamino looks at the sessions of Claude Code, Codex and Copilot when the window opens and every five
          minutes. It keeps where and when each one ran, never what was said.
        </p>
      ) : (
        <table className="tasks-table sessions-table">
          <thead>
            <tr>
              {withProject && (
                <th scope="col" className="sessions-project">
                  Project
                </th>
              )}
              <th scope="col" className="sessions-agent">
                Agent
              </th>
              <th scope="col">Branch</th>
              <th scope="col" className="sessions-started">
                Started
              </th>
              <th scope="col" className="sessions-active">
                Last active
              </th>
              <th scope="col" className="sessions-file">
                File
              </th>
            </tr>
          </thead>
          <tbody>
            {list.sessions.map((session) => (
              <SessionRow key={session.id} session={session} withProject={withProject} />
            ))}
          </tbody>
        </table>
      )}
      {list.more > 0 && (
        <p className="list-more">
          {counted(list.more, "older session")} not listed.{" "}
          <button type="button" className="link-button" onClick={onAll}>
            List every session
          </button>
        </p>
      )}
    </section>
  );
}

function SessionRow({ session, withProject }: { session: Session; withProject: boolean }) {
  return (
    <tr>
      {withProject && <td className="sessions-project">{session.project}</td>}
      <td className="sessions-agent">{session.agent}</td>
      <td className="sessions-branch">
        {session.branch === "" ? <span className="sessions-none">No branch</span> : session.branch}
      </td>
      <td className="sessions-started">
        {session.startedAt === null ? (
          <span className="sessions-none">Not recorded</span>
        ) : (
          <Moment moment={session.startedAt} />
        )}
      </td>
      <td className="sessions-active">
        <Moment moment={session.lastActivity} />
      </td>
      <td className="sessions-file">
        {session.file === "" ? (
          <span className="sessions-none">Not recorded</span>
        ) : (
          // The name of the file is what tells two sessions apart, and the whole path is on hover.
          <span title={session.file}>{fileName(session.file)}</span>
        )}
      </td>
    </tr>
  );
}

/** The last part of the path of a file, on any system. */
function fileName(path: string): string {
  return path.slice(Math.max(path.lastIndexOf("/"), path.lastIndexOf("\\")) + 1);
}
