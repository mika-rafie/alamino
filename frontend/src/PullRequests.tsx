// The pull requests screen: the cards of each project, and the pull request
// of one as alamino pr show prints it, with what alamino pr open, pr
// send-back, pr update and pr approve do. GitHub is asked when a pull
// request is shown, when the person asks and after the screen's own actions,
// never in the background.
import { useCallback, useEffect, useId, useRef, useState, type ReactNode, type SyntheticEvent } from "react";

import { Controls } from "./Controls";
import type { Board, Core, Project, PullRequest, Sample, SentBack, Update } from "./core";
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
import { written } from "./written";

const readProjects = (core: Core): Promise<Project[]> => core.projects();
const readBoard = (core: Core): Promise<Board> => core.board();

/** The form of a send back asked for by the control of the line of a card, counted so each press brings the person to it. */
export interface PullAsked {
  task: number;
  count: number;
}

interface PullRequestsProps {
  /** The project chosen, or "" for every project. */
  project: string;
  onProject: (project: string) => void;
  /** Goes to where a project is added. */
  onAddProject: () => void;
  /** The task whose pull request is shown, or null for the list of cards. */
  task: number | null;
  onTask: (task: number | null) => void;
  /** The openings and the updates this window started, and the ways to start one. */
  openings: Openings;
  /** The form of a send back the line of a card asked for, or null. */
  asked?: PullAsked | null;
  /** Says the form asked for was closed. */
  onTaken?: () => void;
  /** Why an update from base pressed on the line of a card was refused, with its task, or null. */
  refused?: { task: number; reason: string } | null;
  /** Says that refusal was dismissed, or that something else was started on the pull request, so it says nothing any more. */
  onRefusalDone?: () => void;
}

/**
 * The pull requests of the cards: with no card chosen, the started cards of
 * the project chosen, read from the board and again whenever the data
 * changes; with one chosen, its pull request.
 */
export function PullRequests({
  project,
  onProject,
  onAddProject,
  task,
  onTask,
  openings,
  asked = null,
  onTaken,
  refused = null,
  onRefusalDone,
}: PullRequestsProps) {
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
          asked={asked?.task === task ? asked : null}
          onTaken={onTaken}
          refused={refused?.task === task ? refused.reason : null}
          onRefusalDone={onRefusalDone}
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
  /** The last opening or update this window started for the task, once it started. */
  run: OpenRun | undefined;
  openings: Openings;
  /** The form of a send back the line of the card asked for, or null. */
  asked: PullAsked | null;
  onTaken: (() => void) | undefined;
  /** Why an update from base pressed on the line of the card was refused, or null. */
  refused: string | null;
  onRefusalDone: (() => void) | undefined;
  onBack: () => void;
}

/** The pull request of the card of one task, as alamino pr show prints it, and what can be done with it. */
function PullRequestView({ task, run, openings, asked, onTaken, refused, onRefusalDone, onBack }: PullRequestViewProps) {
  // An opening that did not open the pull request says nothing once it is opened.
  const { value: pr, readAt, error, reading, again, keep } = usePullRequest(task, openings.forget);
  const titleId = useId();
  useReadAsRunsGo(pr, run, again);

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
        <Act
          pr={pr}
          run={run}
          openings={openings}
          keep={keep}
          again={again}
          asked={asked}
          onTaken={onTaken}
          refused={refused}
          onRefusalDone={onRefusalDone}
        />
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
            {pr.status.fromBase
              ? "Updating from base now"
              : pr.number !== 0
                ? "Bringing up to date now"
                : "Opening now"}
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

/**
 * Reads the pull request again, which asks GitHub, as an opening or an update
 * this window runs for an opened pull request begins and ends: the status
 * then says this program does it, and its stop can be pressed, and once it
 * ended GitHub shows what it pushed. A pull request not opened is read again
 * on every change, which an opening tells as it begins and ends.
 */
function useReadAsRunsGo(pr: PullRequest | null, run: OpenRun | undefined, again: () => void) {
  const phase = run === undefined ? "" : `${String(run.seq)} ${String(run.ended)}`;
  const seen = useRef(phase);
  const opened = pr !== null && pr.number !== 0;
  useEffect(() => {
    if (phase === seen.current) {
      return;
    }
    seen.current = phase;
    if (phase !== "" && opened) {
      again();
    }
  }, [phase, opened, again]);
}

interface ActProps {
  pr: PullRequest;
  run: OpenRun | undefined;
  openings: Openings;
  keep: (pr: PullRequest) => void;
  /** Reads the pull request again, which asks GitHub. */
  again: () => void;
  asked: PullAsked | null;
  onTaken: (() => void) | undefined;
  refused: string | null;
  onRefusalDone: (() => void) | undefined;
}

/** A send back that went through, with the comment the person wrote. */
interface Sent {
  sent: SentBack;
  comment: string;
}

/**
 * What can be done with the pull request, as its status says: open it, which
 * runs the recipe on the final commit first, send its card back with a
 * comment, update it from its base, stop the opening or the update this
 * window started, and approve it behind a confirmation of what is merged.
 * The line of a card leads here for a send back, with its form open, and
 * for an update from base, which the app started and which is followed here.
 */
function Act({ pr, run, openings, keep, again, asked, onTaken, refused, onRefusalDone }: ActProps) {
  const core = useCore();
  const [confirming, setConfirming] = useState(false);
  const [sendingHere, setSendingHere] = useState(false);
  const [sent, setSent] = useState<Sent | null>(null);
  const sending = sendingHere || asked !== null;
  // Why Update from base pressed on the line of the card was refused says
  // nothing of what is started here afterwards.
  const forgetRefusal = () => {
    if (refused !== null) {
      onRefusalDone?.();
    }
  };

  return (
    <Section title="What can be done">
      <Controls
        controls={pr.status.controls}
        label={`What can be done with the pull request of task ${String(pr.task)}`}
        calls={{
          "open-pr": () => {
            forgetRefusal();
            return openings.start(pr.task, pr.number !== 0);
          },
          approve: () => {
            forgetRefusal();
            setConfirming(true);
            return Promise.resolve();
          },
          "send-back": () => {
            forgetRefusal();
            setSendingHere(true);
            return Promise.resolve();
          },
          "update-from-base": () => {
            forgetRefusal();
            setSent(null);
            return openings.update(pr.task);
          },
          "stop-open": () => core.stopOpening(pr.task).then(keep),
        }}
      />
      {refused !== null && (
        <div className="notice notice-error" role="alert">
          <p>{refused}</p>
          <button type="button" className="button" onClick={forgetRefusal}>
            Dismiss
          </button>
        </div>
      )}
      {sending && (
        <SendBackForm
          pr={pr}
          onSent={(answer, comment) => {
            setSent({ sent: answer, comment });
            keep(answer.pullRequest);
            // The comment is on GitHub now, which the screen reads again.
            again();
          }}
          onDone={() => {
            setSendingHere(false);
            if (asked !== null) {
              onTaken?.();
            }
          }}
        />
      )}
      {sent !== null && (
        <SentBackNotice
          sent={sent}
          onDismiss={() => {
            setSent(null);
          }}
        />
      )}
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
      <RunOutcome
        pr={pr}
        run={run}
        onDismiss={() => {
          openings.dismiss(pr.task);
        }}
      />
    </Section>
  );
}

interface SendBackFormProps {
  pr: PullRequest;
  /** Called with what the send back did and the comment sent, once it went through. */
  onSent: (sent: SentBack, comment: string) => void;
  /** Closes the form, once the card was sent back or when the person cancels. */
  onDone: () => void;
}

/**
 * The comment of a send back, which is posted on the pull request and given
 * to the first role of the pack, and what that does. The comment is sent as
 * typed, as alamino pr send-back sends it: the Go side checks it, refuses an
 * empty one, and passes it to gh on its standard input and to the role as
 * data. It is sent only while Send back is enabled, and says its reason while
 * it is not.
 */
function SendBackForm({ pr, onSent, onDone }: SendBackFormProps) {
  const core = useCore();
  const [comment, setComment] = useState("");
  const writing = useWrite();
  const box = useRef<HTMLTextAreaElement>(null);
  const titleId = useId();
  const commentId = useId();
  const reasonId = useId();
  const control = pr.status.controls.find((c) => c.action === "send-back");
  const enabled = control?.enabled === true;

  useEffect(() => {
    box.current?.focus();
  }, []);

  const submit = (event?: SyntheticEvent) => {
    event?.preventDefault();
    if (!enabled) {
      return;
    }
    writing.run(
      () => core.sendBack(pr.task, comment),
      (answer) => {
        onSent(answer, comment);
        onDone();
      },
    );
  };

  return (
    <form
      className="confirm pull-request-confirm"
      aria-labelledby={titleId}
      noValidate
      onSubmit={submit}
      onKeyDown={cancelOnEscape(onDone)}
    >
      <h5 id={titleId} className="recipe-confirm-title">
        Send task {pr.task} back to its pack
      </h5>
      <p className="confirm-text">
        Your comment is posted on pull request #{pr.number} of {pr.repo}, then given to the first role of the pack as
        what it is to change. The card goes down its whole pack again on the same branch, and the pull request stays
        open.
      </p>
      <p className="confirm-text">
        Approve waits until the card went down its pack again and the pull request was brought up to date.
      </p>
      <label className="field-label pull-request-comment-label" htmlFor={commentId}>
        Your comment
      </label>
      <textarea
        ref={box}
        id={commentId}
        className="input pull-request-comment"
        rows={5}
        spellCheck
        value={comment}
        onChange={(event) => {
          setComment(event.target.value);
        }}
        onKeyDown={(event) => {
          // A new line is what Enter means here, so the shortcut of the form is Ctrl or Cmd with Enter.
          if (event.key === "Enter" && (event.metaKey || event.ctrlKey)) {
            submit();
          }
        }}
      />
      {control !== undefined && !control.enabled && (
        <p id={reasonId} className="controls-reason">
          {control.reason}
        </p>
      )}
      <div className="edit-actions">
        <button
          type="submit"
          className="button button-primary"
          aria-disabled={enabled ? undefined : true}
          aria-describedby={enabled ? undefined : reasonId}
          aria-busy={writing.busy ? true : undefined}
        >
          {writing.busy ? "Sending back…" : "Post the comment and send back"}
        </button>
        <button type="button" className="button" onClick={onDone}>
          Cancel
        </button>
      </div>
      {writing.failure !== null && (
        <p className="form-failure" role="alert">
          {writing.failure}
        </p>
      )}
    </form>
  );
}

/** Where the roles of a card run, which a send back or a conflict gives it back to. */
const whereCardsRun =
  "It goes down its pack again where the cards run: in this app while it is open, or with alamino card run.";

/** What a send back did: the comment posted, or found posted by an earlier try, and the comment as the person wrote it. */
function SentBackNotice({ sent: { sent, comment }, onDismiss }: { sent: Sent; onDismiss: () => void }) {
  const pr = sent.pullRequest;
  return (
    <div className="notice pull-request-done" role="status" aria-label="What the send back did">
      {sent.undid !== "" && <p>{sent.undid}</p>}
      <p>
        {sent.foundPosted
          ? `Found your comment on pull request #${String(pr.number)} already, from an earlier try that gh did not confirm, so it was not posted again, and sent task ${String(pr.task)} back to its pack.`
          : `Commented on pull request #${String(pr.number)} and sent task ${String(pr.task)} back to its pack.`}{" "}
        {whereCardsRun}
      </p>
      <p className="form-text">Your comment, as the first role is given it:</p>
      <p className="pull-request-comment-text">{written(comment.trim())}</p>
      <div className="edit-actions">
        <button type="button" className="button" onClick={onDismiss}>
          Dismiss
        </button>
      </div>
    </div>
  );
}

/**
 * What the last update from base this window ran did, once it ended: the
 * merge brought into the pull request, the conflict given to a role, nothing
 * to merge, or a pull request brought up to date with what an earlier update
 * merged; or why it did not end well, and why the last opening that was to
 * bring an opened pull request up to date did not. It stays until it is
 * dismissed or another opening or update begins.
 */
function RunOutcome({ pr, run, onDismiss }: { pr: PullRequest; run: OpenRun | undefined; onDismiss: () => void }) {
  if (run === undefined || !(run.fromBase || run.opened) || !run.ended) {
    return null;
  }
  const dismiss = (
    <div className="edit-actions">
      <button type="button" className="button" onClick={onDismiss}>
        Dismiss
      </button>
    </div>
  );
  if (run.error !== "") {
    const log = run.measurements.at(-1)?.log ?? "";
    return (
      <div
        className="recipe-run recipe-run-stopped pull-request-done"
        role="group"
        aria-label={
          run.fromBase
            ? "The update that did not end well"
            : "The bringing of the pull request up to date that did not end well"
        }
      >
        <p className="recipe-run-title" role="status">
          {sentence(run.error)}
        </p>
        {log !== "" && (
          <p className="form-text">
            What the commands and the tools printed is in <span className="fact-path">{log}</span>, until the next
            measurement.
          </p>
        )}
        {dismiss}
      </div>
    );
  }
  if (!run.fromBase || run.outcome === null) {
    return null;
  }
  return (
    <div className="notice pull-request-done" role="status" aria-label="What the update did">
      <UpdateSaid done={run.outcome} base={run.outcome.pullRequest.base || pr.base} />
      {dismiss}
    </div>
  );
}

/** What an update did, in the words alamino pr update prints. */
function UpdateSaid({ done, base }: { done: Update; base: string }) {
  const pr = done.pullRequest;
  const commit = <code className="recipe-commit">{short(done.merged)}</code>;
  const branch = <code className="recipe-path">{base}</code>;
  return (
    <>
      {done.undid !== "" && <p>{done.undid}</p>}
      {done.broughtUpToDate ? (
        <p>
          The branch of task {pr.task} had commit {commit} of {branch} already, from an earlier update whose pull
          request was not brought up to date, so nothing was merged, and pull request #{pr.number} shows the branch now.
        </p>
      ) : done.upToDate ? (
        <p>
          The branch of task {pr.task} has commit {commit} of {branch} already: nothing was merged.
        </p>
      ) : done.conflicts.length > 0 ? (
        <>
          <p>
            Merging commit {commit} of {branch} into the branch of task {pr.task} conflicts in{" "}
            {counted(done.conflicts.length, "file")}:
          </p>
          <ul className="pull-request-files">
            {done.conflicts.map((file) => (
              <li key={file}>
                <code className="recipe-path">{file}</code>
              </li>
            ))}
          </ul>
          <p>
            The merge is left in the card&apos;s worktree for {done.role}, and the card goes down its pack again from
            there, where the cards run: in this app while it is open, or with alamino card run.
          </p>
        </>
      ) : (
        <p>
          Merged commit {commit} of {branch} into the branch of task {pr.task} as{" "}
          <code className="recipe-commit">{short(done.made)}</code>, and pull request #{pr.number} shows it now.
        </p>
      )}
    </>
  );
}

/**
 * The opening or the update this window runs, each measurement with one line
 * per command and run of a tool as it starts and ends, then the push, or how
 * the last opening it started ended when it did not open the pull request.
 * What the commands and the tools print is never shown here: it stays in the
 * logs.
 */
function OpenProgress({ pr, run }: { pr: PullRequest; run: OpenRun | undefined }) {
  const openingHere = pr.status.opening;
  // How the last opening failed is said here only while nothing opened the pull request since.
  const stopped =
    !openingHere &&
    pr.number === 0 &&
    run !== undefined &&
    !run.fromBase &&
    !run.opened &&
    run.ended &&
    run.error !== "";
  if (!openingHere && !stopped) {
    return null;
  }
  const shown = run !== undefined && (stopped || !run.ended) ? run : undefined;
  const fromBase = pr.status.fromBase || shown?.fromBase === true;
  const last = shown?.measurements.at(-1);
  return (
    <div
      className={stopped ? "recipe-run recipe-run-stopped" : "recipe-run"}
      role="group"
      aria-label={
        stopped
          ? "The opening that did not open the pull request"
          : fromBase
            ? "The update that runs now"
            : "The opening that runs now"
      }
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
              Pushing the branch <code className="recipe-path">{shown.pushing}</code> and{" "}
              {pr.number !== 0
                ? `writing pull request #${String(pr.number)} on GitHub again…`
                : "opening the pull request on GitHub…"}
            </>
          ) : last === undefined || last.commit === "" ? (
            fromBase ? (
              <>
                Fetching <code className="recipe-path">{pr.base}</code> and merging it into the branch of the card…
              </>
            ) : pr.number !== 0 ? (
              "Getting ready to bring the pull request up to date…"
            ) : (
              "Getting the opening ready…"
            )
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
