// The pull requests screen: the cards of each project, and the pull request
// of one as alamino pr show prints it, with what alamino pr open and alamino
// pr approve do. GitHub is asked when a pull request is shown and when the
// person asks, never in the background.
import { useCallback, useEffect, useId, useRef, useState, type ReactNode } from "react";

import { Controls } from "./Controls";
import type { Board, Core, Project, PullRequest, Sample } from "./core";
import { useCore } from "./CoreContext";
import { cancelOnEscape, short } from "./Edit";
import { Markdown } from "./Markdown";
import { counted, Moment } from "./Moment";
import type { OpenRun, Openings } from "./opens";
import { NoProject, ProjectChoice } from "./Projects";
import { RunTable } from "./Quality";
import { messageOf, useRead } from "./read";
import { sentence } from "./Recipes";
import { ListLoading, ReadFailed, ScreenFailed, ScreenLoading } from "./States";
import type { Measured } from "./toolruns";
import { useWrite } from "./write";

const readProjects = (core: Core): Promise<Project[]> => core.projects();
const readBoard = (core: Core): Promise<Board> => core.board();

interface PullRequestsProps {
  /** The project chosen, or "" for every project. */
  project: string;
  onProject: (project: string) => void;
  /** Goes to where a project is added. */
  onAddProject: () => void;
  /** The task whose pull request is shown, or null for the list of cards. */
  task: number | null;
  onTask: (task: number | null) => void;
  /** The openings this window started, and the way to start one. */
  openings: Openings;
}

/**
 * The pull requests of the cards: with no card chosen, the started cards of
 * the project chosen, read from the board and again whenever the data
 * changes; with one chosen, its pull request.
 */
export function PullRequests({ project, onProject, onAddProject, task, onTask, openings }: PullRequestsProps) {
  const { value: projects, error, again } = useRead(readProjects);

  if (projects === null) {
    return error === null ? (
      <ScreenLoading>Reading the pull requests…</ScreenLoading>
    ) : (
      <ScreenFailed title="The pull requests could not be read" error={error} again={again} />
    );
  }

  if (projects.length === 0) {
    return <NoProject onAddProject={onAddProject} />;
  }

  const names = projects.map((p) => p.name);
  // A project chosen and then removed by the command leaves every project shown.
  const chosen = names.includes(project) ? project : "";

  return (
    <div className="screen pull-requests">
      <div className="screen-toolbar">
        <h2 className="screen-title">Pull requests</h2>
        {task === null && (
          <div className="screen-filters">
            <ProjectChoice names={names} chosen={chosen} onChoose={onProject} />
          </div>
        )}
      </div>
      {error !== null && (
        <ReadFailed
          what="The projects could not be read again, so they may be out of date"
          error={error}
          again={again}
        />
      )}
      {task === null ? (
        <CardList project={chosen} onOpen={onTask} />
      ) : (
        <PullRequestView
          key={task}
          task={task}
          run={openings.runs[task]}
          openings={openings}
          onBack={() => {
            onTask(null);
          }}
        />
      )}
    </div>
  );
}

/**
 * The started cards of the project chosen, or of every project, one row
 * each, each opening its pull request. They are read from the board, which
 * asks GitHub nothing, again whenever the data changes.
 */
function CardList({ project, onOpen }: { project: string; onOpen: (task: number) => void }) {
  const { value: board, error, again } = useRead(readBoard);
  const cards =
    board?.projects.filter((band) => project === "" || band.name === project).flatMap((band) => band.cards) ?? [];
  return (
    <section className="recipe-list" aria-label="The cards">
      <p className="recipe-intro">
        The pull request of a card is opened once the card has gone down its whole pack. alamino runs the recipe on its
        final commit first, and merges it only when you approve it. GitHub is read when a pull request is shown and when
        you ask, never in the background.
      </p>
      {error !== null && (
        <ReadFailed
          what={
            board === null
              ? "The cards could not be read"
              : "The cards could not be read again, so they may be out of date"
          }
          error={error}
          again={again}
        />
      )}
      {board === null ? (
        error === null && <ListLoading>Reading the cards…</ListLoading>
      ) : cards.length === 0 ? (
        <p className="list-empty">
          No card is started. A task of the backlog becomes a card when it is started, and a merged card is shown from
          the panel of its task.
        </p>
      ) : (
        <table className="tasks-table pull-requests-table">
          <thead>
            <tr>
              <th scope="col">Card</th>
              <th scope="col" className="pull-requests-project">
                Project
              </th>
              <th scope="col" className="pull-requests-status">
                Status
              </th>
            </tr>
          </thead>
          <tbody>
            {cards.map((card) => (
              <tr key={card.id}>
                <td>
                  <span className="number">#{card.id}</span>{" "}
                  <button
                    type="button"
                    className="link-button recipes-open"
                    onClick={() => {
                      onOpen(card.id);
                    }}
                  >
                    {card.title}
                  </button>
                </td>
                <td className="pull-requests-project">{card.project}</td>
                <td className="pull-requests-status">{card.status.label}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </section>
  );
}

/** The pull request of a card as the Go side last gave it, and when GitHub was asked for it. */
interface Shown {
  value: PullRequest | null;
  /** When the answer came, which is when GitHub was asked once the pull request is opened. */
  readAt: string | null;
  error: string | null;
}

interface PullRequestReading extends Shown {
  /** True while a read is on its way. */
  reading: boolean;
  /** Reads again now, which asks GitHub once the pull request is opened. */
  again: () => void;
  /** Keeps the pull request an action answered with, as a read would. */
  keep: (pr: PullRequest) => void;
}

/**
 * Reads the pull request of the card of a task when the screen opens and
 * when asked. Once the pull request is opened each read asks GitHub, so a
 * change of the data reads it again only while it is not, when the Go side
 * asks GitHub nothing: never in the background. onOpened is called with
 * each pull request read or kept that is opened.
 */
function usePullRequest(task: number, onOpened: (task: number) => void): PullRequestReading {
  const core = useCore();
  const [shown, setShown] = useState<Shown>({
    value: null,
    readAt: null,
    error: null,
  });
  const [reading, setReading] = useState(true);
  const latest = useRef(0);
  const current = useRef(true);

  useEffect(() => {
    current.current = true;
    return () => {
      current.current = false;
    };
  }, []);

  const read = useCallback(() => {
    const asked = ++latest.current;
    core.showPullRequest(task).then(
      (value) => {
        if (current.current && asked === latest.current) {
          setShown({ value, readAt: new Date().toISOString(), error: null });
          setReading(false);
          if (value.number !== 0) {
            onOpened(task);
          }
        }
      },
      (error: unknown) => {
        if (current.current && asked === latest.current) {
          setShown((before) => ({ ...before, error: messageOf(error) }));
          setReading(false);
        }
      },
    );
  }, [core, task, onOpened]);

  useEffect(() => {
    read();
  }, [read]);

  const unopened = shown.value?.number === 0;
  useEffect(() => (unopened ? core.onChange(read) : undefined), [core, read, unopened]);

  const keep = useCallback(
    (value: PullRequest) => {
      // A read on its way would answer with what was before the action.
      latest.current++;
      setShown({ value, readAt: new Date().toISOString(), error: null });
      setReading(false);
      if (value.number !== 0) {
        onOpened(value.task);
      }
    },
    [onOpened],
  );

  const again = useCallback(() => {
    setReading(true);
    read();
  }, [read]);

  return { ...shown, reading, again, keep };
}

interface PullRequestViewProps {
  task: number;
  /** The last opening this window started for the task, once it started. */
  run: OpenRun | undefined;
  openings: Openings;
  onBack: () => void;
}

/** The pull request of the card of one task, as alamino pr show prints it, and what can be done with it. */
function PullRequestView({ task, run, openings, onBack }: PullRequestViewProps) {
  // An opening that did not open the pull request says nothing once it is opened.
  const { value: pr, readAt, error, reading, again, keep } = usePullRequest(task, openings.forget);
  const titleId = useId();

  const back = (
    <p className="pull-request-back">
      <button type="button" className="link-button" onClick={onBack}>
        All the cards
      </button>
    </p>
  );

  if (pr === null) {
    return (
      <>
        {back}
        {error === null ? (
          <ListLoading>Reading the pull request of task {task}…</ListLoading>
        ) : (
          <ReadFailed what={<>The pull request of task {task} could not be read</>} error={error} again={again} />
        )}
      </>
    );
  }

  const gh = pr.github;
  return (
    <>
      {back}
      <article className="recipe pull-request" aria-labelledby={titleId}>
        {error !== null && (
          <ReadFailed
            what="The pull request could not be read again, so it may be out of date"
            error={error}
            again={again}
          />
        )}
        <Head pr={pr} titleId={titleId} readAt={readAt} reading={reading} again={again} />
        {pr.waits !== "" && (
          <div className="notice" role="status">
            <p>{pr.waits}</p>
          </div>
        )}
        {pr.unfinished !== "" && (
          <div className="notice notice-error" role="status">
            <p>{pr.unfinished}</p>
            <button type="button" className="button" onClick={again}>
              Read it again
            </button>
          </div>
        )}
        <Act pr={pr} run={run} openings={openings} keep={keep} />
        {gh !== null && pr.status.state === "open" && <Checks pr={pr} />}
        {gh !== null && pr.status.state === "merged" && <Runs pr={pr} />}
        <TestRun sample={pr.testRun} />
        {gh !== null && (
          <Section title={`Files changed: ${String(gh.changedFiles)}`}>
            {gh.files.length === 0 ? (
              <p className="recipe-empty">GitHub lists no file it changes.</p>
            ) : (
              <>
                <ul className="pull-request-files">
                  {gh.files.map((file) => (
                    <li key={file}>
                      <code className="recipe-path">{file}</code>
                    </li>
                  ))}
                </ul>
                {gh.changedFiles > gh.files.length && (
                  <p className="form-text">
                    {counted(gh.changedFiles - gh.files.length, "more file")} not listed by GitHub.
                  </p>
                )}
              </>
            )}
          </Section>
        )}
        {gh !== null && (
          <Section title="Description">
            {gh.body.trim() === "" ? (
              <p className="recipe-empty">The pull request has no description.</p>
            ) : (
              <div className="pull-request-body">
                <Markdown text={gh.body} headingLevel={5} />
              </div>
            )}
          </Section>
        )}
      </article>
    </>
  );
}

/** A part of a pull request under its title. */
function Section({ title, children }: { title: string; children: ReactNode }) {
  const titleId = useId();
  return (
    <section className="recipe-section" aria-labelledby={titleId}>
      <div className="recipe-section-header">
        <h4 id={titleId} className="recipe-section-title">
          {title}
        </h4>
      </div>
      {children}
    </section>
  );
}

/**
 * An address on GitHub, opened in the system browser by the Go side, which
 * checks it again. Only an https address is offered; any other is shown as
 * the text it is.
 */
function OnGitHub({ address, children }: { address: string; children: ReactNode }) {
  const core = useCore();
  if (!address.startsWith("https://")) {
    return <>{children}</>;
  }
  return (
    <button
      type="button"
      className="link-button pull-request-link"
      title={address}
      onClick={() => {
        core.openExternal(address).catch(() => {
          // The Go side has logged why the address was not opened.
        });
      }}
    >
      {children}
    </button>
  );
}

/** How GitHub's word for whether a pull request can be merged reads. */
const mergeableWords: Record<string, string> = {
  MERGEABLE: "Yes",
  CONFLICTING: "No, it conflicts with its base",
  BEHIND: "Not yet, its branch is behind its base",
  PENDING: "Not known yet, GitHub is working it out",
};

interface HeadProps {
  pr: PullRequest;
  titleId: string;
  readAt: string | null;
  reading: boolean;
  again: () => void;
}

/** What the pull request is, where it stands, and when GitHub was asked. */
function Head({ pr, titleId, readAt, reading, again }: HeadProps) {
  const gh = pr.github;
  return (
    <header className="recipe-head">
      <div className="recipe-title-row">
        <h3 id={titleId} className="recipe-title">
          {gh !== null && gh.title !== "" ? gh.title : `The pull request of task ${String(pr.task)}`}
        </h3>
        <span className={`recipe-state pull-request-state-${pr.status.state === "" ? "none" : pr.status.state}`}>
          {pr.status.label}
        </span>
        {pr.status.opening && (
          <span className="recipe-state recipe-state-checking">
            <span className="recipe-run-light" aria-hidden="true" />
            Opening now
          </span>
        )}
      </div>
      <dl className="facts pull-request-facts">
        <div className="fact">
          <dt>Task</dt>
          <dd>
            <span className="number">#{pr.task}</span> of {pr.project}
          </dd>
        </div>
        <div className="fact">
          <dt>On GitHub</dt>
          <dd>
            {pr.number === 0 ? (
              "Not opened"
            ) : (
              <OnGitHub address={pr.url}>
                #{pr.number} of {pr.repo}
              </OnGitHub>
            )}
          </dd>
        </div>
        {pr.branch !== "" && (
          <div className="fact">
            <dt>Branch</dt>
            <dd>
              <code className="recipe-path">{pr.branch}</code>
              {pr.base !== "" && (
                <>
                  {" "}
                  into <code className="recipe-path">{pr.base}</code>
                </>
              )}
            </dd>
          </div>
        )}
        {pr.shown !== "" && (
          <div className="fact">
            <dt>Head</dt>
            <dd>
              {gh === null || gh.head === pr.shown ? (
                <>
                  <code className="recipe-commit">{short(pr.shown)}</code>, the commit alamino showed and tested
                </>
              ) : (
                <>
                  <code className="recipe-commit">{short(gh.head)}</code>, and the commit alamino showed and tested is{" "}
                  <code className="recipe-commit">{short(pr.shown)}</code>
                </>
              )}
            </dd>
          </div>
        )}
        {gh !== null && pr.status.state === "open" && (
          <div className="fact">
            <dt>Mergeable</dt>
            <dd>{mergeableWords[gh.mergeable] ?? gh.mergeable}</dd>
          </div>
        )}
        {pr.openedAt !== null && (
          <div className="fact">
            <dt>Opened</dt>
            <dd>
              <Moment moment={pr.openedAt} />
            </dd>
          </div>
        )}
        {pr.mergedAt !== null && (
          <div className="fact">
            <dt>Merged</dt>
            <dd>
              <Moment moment={pr.mergedAt} />, as <code className="recipe-commit">{short(pr.mergeCommit)}</code>
            </dd>
          </div>
        )}
        {pr.closedAt !== null && (
          <div className="fact">
            <dt>Closed</dt>
            <dd>
              <Moment moment={pr.closedAt} />
            </dd>
          </div>
        )}
      </dl>
      {pr.number > 0 && (
        <p className="recipe-facts pull-request-read">
          {gh !== null && readAt !== null ? (
            <span>
              As GitHub had it <Moment moment={readAt} />.
            </span>
          ) : (
            <span>GitHub was not asked.</span>
          )}{" "}
          <button type="button" className="link-button" aria-busy={reading ? true : undefined} onClick={again}>
            {reading ? "Reading GitHub…" : "Read GitHub again"}
          </button>
        </p>
      )}
    </header>
  );
}

interface ActProps {
  pr: PullRequest;
  run: OpenRun | undefined;
  openings: Openings;
  keep: (pr: PullRequest) => void;
}

/**
 * What can be done with the pull request, as its status says: open it, which
 * runs the recipe on the final commit first, stop the opening this window
 * started, and approve it behind a confirmation of what is merged.
 */
function Act({ pr, run, openings, keep }: ActProps) {
  const core = useCore();
  const [confirming, setConfirming] = useState(false);

  return (
    <Section title="Open and approve">
      <Controls
        controls={pr.status.controls}
        label={`What can be done with the pull request of task ${String(pr.task)}`}
        calls={{
          "open-pr": () => openings.start(pr.task),
          approve: () => {
            setConfirming(true);
            return Promise.resolve();
          },
          "stop-open": () => core.stopOpening(pr.task).then(keep),
          // Send back and Update from base are in the status, and Controls
          // leaves them out until a follow-up adds their calls here.
        }}
      />
      {confirming && (
        <ApproveConfirm
          pr={pr}
          onMerged={keep}
          onDone={() => {
            setConfirming(false);
          }}
        />
      )}
      <OpenProgress pr={pr} run={run} />
    </Section>
  );
}

/**
 * The opening this window runs, each measurement with one line per command
 * and run of a tool as it starts and ends, then the push, or how the last one
 * it started ended when it did not open the pull request. What the commands
 * and the tools print is never shown here: it stays in the logs.
 */
function OpenProgress({ pr, run }: { pr: PullRequest; run: OpenRun | undefined }) {
  const openingHere = pr.status.opening;
  // How the last opening failed is said only while nothing opened the pull request since.
  const stopped = !openingHere && pr.number === 0 && run !== undefined && run.ended && run.error !== "";
  if (!openingHere && !stopped) {
    return null;
  }
  const shown = run !== undefined && (stopped || !run.ended) ? run : undefined;
  const last = shown?.measurements.at(-1);
  return (
    <div
      className={stopped ? "recipe-run recipe-run-stopped" : "recipe-run"}
      role="group"
      aria-label={stopped ? "The opening that did not open the pull request" : "The opening that runs now"}
    >
      {stopped ? (
        <p className="recipe-run-title" role="status">
          {sentence(run.error)}
        </p>
      ) : (
        <p className="recipe-run-title" role="status" aria-live="polite">
          <span className="recipe-run-light" aria-hidden="true" />
          {shown !== undefined && shown.pushing !== "" ? (
            <>
              Pushing the branch <code className="recipe-path">{shown.pushing}</code> and opening the pull request on
              GitHub…
            </>
          ) : last === undefined || last.commit === "" ? (
            "Getting the opening ready…"
          ) : (
            <>
              Measuring a fresh working tree of commit <code className="recipe-commit">{short(last.commit)}</code>…
            </>
          )}
        </p>
      )}
      {shown?.measurements.map(
        (measurement, index) =>
          measurement.ran.length > 0 && (
            <div key={`${String(index)} ${measurement.commit}`} className="pull-request-measurement">
              {/* With one measurement, the line above names its commit. */}
              {shown.measurements.length > 1 && (
                <p className="form-text">
                  Commit <code className="recipe-commit">{short(measurement.commit)}</code>
                </p>
              )}
              <RunTable ran={measurement.ran} />
            </div>
          ),
      )}
      {last !== undefined &&
        last.log !== "" &&
        (stopped ? (
          <p className="form-text">
            What the commands and the tools printed is in <span className="fact-path">{last.log}</span>, until the next
            measurement.
          </p>
        ) : (
          <p className="form-text">
            What the commands and the tools print goes to <span className="fact-path">{last.log}</span>, and is not
            shown here.
          </p>
        ))}
    </div>
  );
}

/** What the person approves: the head and the subject shown, and where it goes. */
interface Approved {
  head: string;
  subject: string;
  base: string;
  branch: string;
}

function approvedOf(pr: PullRequest): Approved {
  return {
    head: pr.shown,
    subject: pr.subject,
    base: pr.base,
    branch: pr.branch,
  };
}

interface ApproveConfirmProps {
  pr: PullRequest;
  onMerged: (pr: PullRequest) => void;
  onDone: () => void;
}

/**
 * The confirmation of Approve: the branch it merges into and the subject of
 * the one commit it makes, exactly as the pull request was shown when this
 * opened, then the button that merges that head under that subject. A pull
 * request read again with another head or subject is said to have changed,
 * and the Go side, which asks GitHub again first, refuses one that changed
 * behind the confirmation.
 */
function ApproveConfirm({ pr, onMerged, onDone }: ApproveConfirmProps) {
  const core = useCore();
  const [approved, setApproved] = useState<Approved>(() => approvedOf(pr));
  const writing = useWrite();
  const box = useRef<HTMLDivElement>(null);
  const titleId = useId();
  const reasonId = useId();
  const now = approvedOf(pr);
  const changed =
    now.head !== approved.head ||
    now.subject !== approved.subject ||
    now.base !== approved.base ||
    now.branch !== approved.branch;
  const control = pr.status.controls.find((c) => c.action === "approve");
  const enabled = control?.enabled === true;

  useEffect(() => {
    box.current?.focus();
  }, []);

  return (
    <div
      ref={box}
      className="confirm pull-request-confirm"
      role="group"
      aria-labelledby={titleId}
      tabIndex={-1}
      onKeyDown={cancelOnEscape(onDone)}
    >
      <h5 id={titleId} className="recipe-confirm-title">
        Before you approve
      </h5>
      <p className="confirm-text">
        Approve merges pull request #{pr.number} of {pr.repo} into <strong>{approved.base}</strong> as one commit, and
        deletes its branch on GitHub.
      </p>
      <dl className="facts">
        <div className="fact">
          <dt>Subject</dt>
          <dd className="pull-request-subject">{approved.subject}</dd>
        </div>
        <div className="fact">
          <dt>Head</dt>
          <dd>
            <code className="recipe-commit">{short(approved.head)}</code>, the commit alamino showed and tested
          </dd>
        </div>
        <div className="fact">
          <dt>Into</dt>
          <dd>
            <code className="recipe-path">{approved.base}</code>, from{" "}
            <code className="recipe-path">{approved.branch}</code>
          </dd>
        </div>
      </dl>
      <p className="confirm-text">A merge can start a deploy.</p>
      {changed && (
        <div className="notice notice-error" role="alert">
          <p>The pull request changed while this was open. Read it again above before you approve it.</p>
          <button
            type="button"
            className="button"
            onClick={() => {
              setApproved(now);
              writing.clear();
            }}
          >
            I read it again
          </button>
        </div>
      )}
      {control !== undefined && !control.enabled && (
        <p id={reasonId} className="controls-reason">
          {control.reason}
        </p>
      )}
      <div className="edit-actions">
        {!changed && (
          <button
            type="button"
            className="button button-primary"
            aria-disabled={enabled ? undefined : true}
            aria-describedby={enabled ? undefined : reasonId}
            aria-busy={writing.busy ? true : undefined}
            onClick={() => {
              if (!enabled) {
                return;
              }
              writing.run(
                () => core.approvePullRequest(pr.task, approved.head, approved.subject),
                (merged) => {
                  onMerged(merged);
                  onDone();
                },
              );
            }}
          >
            {writing.busy ? "Merging…" : `Merge into ${approved.base}`}
          </button>
        )}
        <button type="button" className="button" onClick={onDone}>
          Cancel
        </button>
      </div>
      {writing.failure !== null && (
        <p className="form-failure" role="alert">
          {writing.failure}
        </p>
      )}
    </div>
  );
}

/** How a bucket of a check or a run reads. */
const bucketWords: Record<string, string> = {
  pass: "Passed",
  fail: "Failed",
  pending: "Running",
  cancel: "Cancelled",
  skipping: "Skipped",
};

/** The checks GitHub reports on the head of an open pull request. */
function Checks({ pr }: { pr: PullRequest }) {
  const checks = pr.github?.checks ?? [];
  return (
    <Section title="Checks on the head">
      {checks.length === 0 ? (
        <p className="recipe-empty">No check runs on the head.</p>
      ) : (
        <table className="tasks-table pull-request-table">
          <thead>
            <tr>
              <th scope="col" className="pull-request-outcome">
                Outcome
              </th>
              <th scope="col">Check</th>
            </tr>
          </thead>
          <tbody>
            {checks.map((check, index) => (
              <tr key={`${String(index)} ${check.name}`}>
                <td className={`pull-request-outcome pull-request-bucket-${check.bucket}`}>
                  {bucketWords[check.bucket] ?? check.state}
                </td>
                <td>
                  <OnGitHub address={check.link}>{check.name}</OnGitHub>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </Section>
  );
}

/** The workflow runs GitHub started for the merge commit of a merged pull request. */
function Runs({ pr }: { pr: PullRequest }) {
  const runs = pr.github?.runs ?? [];
  return (
    <Section title="Workflow runs of the merge commit">
      {runs.length === 0 ? (
        <p className="recipe-empty">No workflow run of the merge commit yet.</p>
      ) : (
        <table className="tasks-table pull-request-table">
          <thead>
            <tr>
              <th scope="col" className="pull-request-outcome">
                Outcome
              </th>
              <th scope="col">Workflow</th>
              <th scope="col" className="pull-request-event">
                Event
              </th>
            </tr>
          </thead>
          <tbody>
            {runs.map((run) => (
              <tr key={run.id}>
                <td className={`pull-request-outcome pull-request-bucket-${run.bucket}`}>
                  {bucketWords[run.bucket] ?? run.status}
                </td>
                <td>
                  <OnGitHub address={run.url}>{run.name}</OnGitHub>
                  {run.title !== "" && <span className="recipe-check-note">{run.title}</span>}
                </td>
                <td className="pull-request-event">{run.event}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </Section>
  );
}

/** alamino's own run of the recipe on the commit it showed, as alamino pr show says it. */
function TestRun({ sample }: { sample: Sample | null }) {
  if (sample === null) {
    return (
      <Section title="alamino's test run">
        <p className="recipe-empty">
          None yet. alamino runs the recipe on the final commit of the card before it opens the pull request.
        </p>
      </Section>
    );
  }
  const failed = sample.detail.commands.filter((command) => command.outcome !== "passed").length;
  const ran: Measured[] = [
    ...sample.detail.commands.map((command): Measured => ({
      command,
      tool: null,
    })),
    ...sample.detail.tools.map((tool): Measured => ({ command: null, tool })),
  ];
  return (
    <Section title="alamino's test run">
      <p className="recipe-check-result">
        {failed === 0 ? (
          <>Every command of the recipe passed on </>
        ) : (
          <>
            <span className="recipe-outcome recipe-outcome-failed">
              {counted(failed, "command")} of {sample.detail.commands.length} did not pass
            </span>{" "}
            on{" "}
          </>
        )}
        <code className="recipe-commit">{short(sample.commit)}</code>
        {sample.measuredAt !== null && (
          <>
            , <Moment moment={sample.measuredAt} />
          </>
        )}
        .
      </p>
      {ran.length > 0 && <RunTable ran={ran} />}
    </Section>
  );
}
