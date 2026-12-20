// The quality screen: the tools that measure, and what they measured in each project.
import { useCallback, useEffect, useId, useRef, useState, type ReactNode } from "react";

import { Controls } from "./Controls";
import type { Core, Project, Quality as ProjectQuality, Sample, Scores, Tools } from "./core";
import { useCore } from "./CoreContext";
import { cancelOnEscape, short } from "./Edit";
import { counted, Moment } from "./Moment";
import { NoProject, ProjectChoice } from "./Projects";
import type { MeasureRun, Measured, SetupRun, ToolRuns } from "./toolruns";
import { useRead } from "./read";
import { sentence, took } from "./Recipes";
import { ListLoading, ReadFailed, ScreenFailed, ScreenLoading } from "./States";
import { useWrite } from "./write";

const readProjects = (core: Core): Promise<Project[]> => core.projects();
const readTools = (core: Core): Promise<Tools> => core.tools();
const readNotice = (core: Core): Promise<string[]> => core.toolsNotice();

/** The CRAP score above which a function counts, as quality.CRAPLimit is. */
const crapLimit = 10;

interface QualityProps {
  /** The project chosen, or "" for every project. */
  project: string;
  onProject: (project: string) => void;
  /** Goes to where a project is added. */
  onAddProject: () => void;
  /** Goes to the recipe of a project, which a measurement runs. */
  onRecipe: (project: string) => void;
  /** The setups and measurements this window started, and the way to start one. */
  runs: ToolRuns;
}

/**
 * The quality tools, as alamino tools status prints them, and the quality of
 * the project chosen, as alamino quality show prints it, with the setup and
 * the measurement alamino tools setup and alamino quality measure make. With
 * no project chosen and more than one registered, it lists the last scores of
 * each.
 */
export function Quality({ project, onProject, onAddProject, onRecipe, runs }: QualityProps) {
  const { value: projects, error, again } = useRead(readProjects);

  if (projects === null) {
    return error === null ? (
      <ScreenLoading>Reading the quality…</ScreenLoading>
    ) : (
      <ScreenFailed title="The quality could not be read" error={error} again={again} />
    );
  }

  if (projects.length === 0) {
    return <NoProject onAddProject={onAddProject} />;
  }

  const names = projects.map((p) => p.name);
  // A project chosen and then removed by the command leaves every project listed.
  const chosen = names.includes(project) ? project : "";
  // With one project there is nothing to choose between.
  const shown = chosen !== "" ? chosen : names.length === 1 ? (names[0] ?? "") : "";

  return (
    <div className="screen quality">
      <div className="screen-toolbar">
        <h2 className="screen-title">Quality</h2>
        <div className="screen-filters">
          <ProjectChoice names={names} chosen={chosen} onChoose={onProject} />
        </div>
      </div>
      {error !== null && (
        <ReadFailed
          what="The projects could not be read again, so they may be out of date"
          error={error}
          again={again}
        />
      )}
      <ToolsSection runs={runs} />
      {shown === "" ? (
        <QualityList names={names} onOpen={onProject} />
      ) : (
        <ProjectQualityView key={shown} project={shown} runs={runs} onRecipe={onRecipe} />
      )}
    </div>
  );
}

interface SectionProps {
  title: ReactNode;
  /** Beside the title, such as where something stands. */
  aside?: ReactNode;
  children: ReactNode;
}

/** A part of the screen under its title, on a surface of its own. */
function Section({ title, aside, children }: SectionProps) {
  const titleId = useId();
  return (
    <section className="recipe-section" aria-labelledby={titleId}>
      <div className="recipe-section-header">
        <h3 id={titleId} className="recipe-section-title">
          {title}
        </h3>
        {aside}
      </div>
      {children}
    </section>
  );
}

/** A light and a few words that say something runs now. */
function RunningNow({ children }: { children: ReactNode }) {
  return (
    <span className="recipe-state recipe-state-checking">
      <span className="recipe-run-light" aria-hidden="true" />
      {children}
    </span>
  );
}

/** Where the quality tools stand, their setup, and the setup this window runs. */
function ToolsSection({ runs }: { runs: ToolRuns }) {
  const core = useCore();
  const { value: tools, error, again } = useRead(readTools);
  const [confirming, setConfirming] = useState(false);

  if (tools === null) {
    return error === null ? (
      <ListLoading>Reading the quality tools…</ListLoading>
    ) : (
      <ReadFailed what="The quality tools could not be read" error={error} again={again} />
    );
  }

  const status = tools.status;
  return (
    <Section
      title="The quality tools"
      aside={
        <span className="quality-tools-state">
          {status.use === "setting-up" && <RunningNow>Setting up now</RunningNow>}
          <span className={`recipe-state quality-tools-${status.state}`}>{status.label}</span>
        </span>
      }
    >
      {error !== null && (
        <ReadFailed what="The tools could not be read again, so this may be out of date" error={error} again={again} />
      )}
      <p className="quality-intro">
        crapper scores each function by its complexity and how much of it the tests run, dryer finds functions shaped like
        another, and mutator changes the code one place at a time to find what the tests do not notice. They are Python
        programs alamino carries, and they fetch nothing when they measure.
      </p>
      <dl className="quality-facts">
        <div>
          <dt>Python</dt>
          <dd className={tools.python === null ? undefined : "quality-python"}>
            {tools.python === null ? (
              <span className="fact-note">None that the tools run on</span>
            ) : (
              <>
                <span>{tools.python.version}</span> <span className="fact-path">{tools.python.path}</span>
              </>
            )}
          </dd>
        </div>
        <div>
          <dt>Grammars</dt>
          <dd>{tools.grammars.length === 0 ? <span className="fact-note">None</span> : tools.grammars.join(", ")}</dd>
        </div>
        <div>
          <dt>Last set up</dt>
          <dd>{tools.setUpAt === null ? <span className="fact-note">Not yet</span> : <Moment moment={tools.setUpAt} />}</dd>
        </div>
        <div>
          <dt>Folder</dt>
          <dd>
            <span className="fact-path">{tools.folder}</span>
          </dd>
        </div>
      </dl>
      {status.missing.length > 0 && (
        <div className="quality-missing">
          <p className="quality-missing-title">What a measurement needs and is not there</p>
          <ul>
            {status.missing.map((missing) => (
              <li key={missing}>{missing}</li>
            ))}
          </ul>
        </div>
      )}
      <Controls
        controls={status.controls}
        label="What can be done with the quality tools"
        calls={{
          setup: () => {
            setConfirming(true);
            return Promise.resolve();
          },
          "stop-setup": () => core.stopSetup(),
        }}
      />
      {confirming && (
        <ConfirmSetup
          runs={runs}
          onDone={() => {
            setConfirming(false);
          }}
        />
      )}
      <SetupProgress tools={tools} run={runs.setup} />
      {tools.log !== "" && !(status.use === "setting-up") && (
        <p className="form-text">
          What the last setup printed is in <span className="fact-path">{tools.log}</span>.
        </p>
      )}
    </Section>
  );
}

/**
 * What a setup does, in the words alamino tools setup prints before it runs,
 * then the button that starts it. It is the one time alamino reaches PyPI and
 * the host of the grammars.
 */
function ConfirmSetup({ runs, onDone }: { runs: ToolRuns; onDone: () => void }) {
  const { value: notice, error, again } = useRead(readNotice);
  const writing = useWrite();
  const box = useRef<HTMLDivElement>(null);
  const titleId = useId();

  useEffect(() => {
    box.current?.focus();
  }, []);

  return (
    <div
      ref={box}
      className="confirm recipe-confirm"
      role="group"
      aria-labelledby={titleId}
      tabIndex={-1}
      onKeyDown={cancelOnEscape(onDone)}
    >
      <h4 id={titleId} className="recipe-confirm-title">
        Before the setup runs
      </h4>
      {notice === null ? (
        error === null ? (
          <ListLoading>Reading what a setup does…</ListLoading>
        ) : (
          <ReadFailed
            what="What a setup does could not be read, so the tools cannot be set up here"
            error={error}
            again={again}
          />
        )
      ) : (
        notice.map((text) => (
          <p key={text} className="confirm-text">
            {text}
          </p>
        ))
      )}
      <div className="edit-actions">
        {notice !== null && (
          <button
            type="button"
            className="button button-primary"
            aria-busy={writing.busy ? true : undefined}
            onClick={() => {
              writing.run(() => runs.setUp(), onDone);
            }}
          >
            {writing.busy ? "Starting…" : "Set up now"}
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

/**
 * The setup this window runs, one line per step as it starts and ends, or how
 * the last one it started ended when it did not end well. What it ran prints
 * to its log, never here.
 */
function SetupProgress({ tools, run }: { tools: Tools; run: SetupRun | undefined }) {
  const runningHere = tools.status.use === "setting-up";
  const failed = !runningHere && run !== undefined && run.ended && run.error !== "";
  if (!runningHere && !failed) {
    return null;
  }
  const shown = run !== undefined && (failed || !run.ended) ? run : undefined;
  return (
    <div
      className={failed ? "recipe-run recipe-run-stopped" : "recipe-run"}
      role="group"
      aria-label={failed ? "The setup that did not end" : "The setup that runs now"}
    >
      {failed ? (
        <p className="recipe-run-title" role="status">
          {sentence(run.error)}
        </p>
      ) : (
        <p className="recipe-run-title" role="status" aria-live="polite">
          <span className="recipe-run-light" aria-hidden="true" />
          Setting the tools up…
        </p>
      )}
      {shown !== undefined && shown.steps.length > 0 && (
        <ol className="quality-steps">
          {shown.steps.map(({ step, running }, index) => (
            <li key={`${String(index)} ${step.name}`} className="quality-step">
              <span className={running ? "quality-step-state recipe-outcome-running" : "quality-step-state"}>
                {running ? "running" : step.done ? "done" : "there"}
              </span>
              <span className="quality-step-name">{step.name}</span>
              <span className="quality-step-took">{step.done ? took(step.millis) : ""}</span>
            </li>
          ))}
        </ol>
      )}
      {shown !== undefined && shown.log !== "" && (
        <p className="form-text">
          What the setup runs prints to <span className="fact-path">{shown.log}</span>, and is not shown here.
        </p>
      )}
    </div>
  );
}

/** The last scores of each project, one row each. */
function QualityList({ names, onOpen }: { names: string[]; onOpen: (project: string) => void }) {
  return (
    <section className="quality-list" aria-label="The last scores of each project">
      <table className="tasks-table quality-table">
        <thead>
          <tr>
            <th scope="col">Project</th>
            <th scope="col" className="quality-when">
              Last measured
            </th>
            <th scope="col" className="quality-number">
              Worst CRAP
            </th>
            <th scope="col" className="quality-number quality-wide">
              Above {crapLimit}
            </th>
            <th scope="col" className="quality-number quality-wide">
              Duplicates
            </th>
            <th scope="col" className="quality-number quality-wide">
              Mutants lived
            </th>
            <th scope="col" className="quality-number">
              Coverage
            </th>
          </tr>
        </thead>
        <tbody>
          {names.map((name) => (
            <QualityRow key={name} project={name} onOpen={onOpen} />
          ))}
        </tbody>
      </table>
    </section>
  );
}

function QualityRow({ project, onOpen }: { project: string; onOpen: (project: string) => void }) {
  const read = useCallback((core: Core) => core.quality(project), [project]);
  const { value: quality, error } = useRead(read);
  const last = quality?.samples[0];

  return (
    <tr>
      <td>
        <button
          type="button"
          className="link-button recipes-open"
          onClick={() => {
            onOpen(project);
          }}
        >
          {project}
        </button>
      </td>
      {quality === null ? (
        <td colSpan={6} className="quality-unread">
          {error === null ? <span aria-busy="true">Reading…</span> : <>Not read: {error}</>}
        </td>
      ) : last === undefined ? (
        <td colSpan={6} className="quality-unread">
          {quality.status.use === "measuring" && quality.status.measured === project ? (
            <span className="recipe-checking">
              <span className="recipe-run-light" aria-hidden="true" />
              Measuring now
            </span>
          ) : (
            "Not measured"
          )}
        </td>
      ) : (
        <>
          <td className="quality-when">
            {last.measuredAt === null ? <code className="recipe-commit">{short(last.commit)}</code> : <Moment moment={last.measuredAt} />}
          </td>
          <td className="quality-number">
            <Taken value={last.scores.crapWorst === null ? null : score(last.scores.crapWorst)} />
          </td>
          <td className="quality-number quality-wide">
            <Taken value={last.scores.crapAbove === null ? null : String(last.scores.crapAbove)} />
          </td>
          <td className="quality-number quality-wide">
            <Taken value={last.scores.duplicates === null ? null : String(last.scores.duplicates)} />
          </td>
          <td className="quality-number quality-wide">
            <Taken value={last.scores.mutation === null ? null : lived(last.scores)} />
          </td>
          <td className="quality-number">
            <Taken value={last.scores.coverage === null ? null : share(last.scores.coverage)} />
          </td>
        </>
      )}
    </tr>
  );
}

/** A score in a table, or that it was not taken: never a zero in its place. */
function Taken({ value }: { value: string | null }) {
  return value === null ? <span className="quality-not-taken">not taken</span> : <>{value}</>;
}

/** The quality of one project, read again whenever the data changes. */
function ProjectQualityView({
  project,
  runs,
  onRecipe,
}: {
  project: string;
  runs: ToolRuns;
  onRecipe: (project: string) => void;
}) {
  const read = useCallback((core: Core) => core.quality(project), [project]);
  const { value: quality, error, again } = useRead(read);

  if (quality === null) {
    return error === null ? (
      <ListLoading>Reading the quality of {project}…</ListLoading>
    ) : (
      <ReadFailed what={<>The quality of {project} could not be read</>} error={error} again={again} />
    );
  }

  const last = quality.samples[0];
  return (
    <article className="quality-project" aria-labelledby="quality-title">
      {error !== null && (
        <ReadFailed what="The quality could not be read again, so it may be out of date" error={error} again={again} />
      )}
      <header className="recipe-head">
        <div className="recipe-title-row">
          <h3 id="quality-title" className="recipe-title">
            The quality of {quality.project}
          </h3>
          {measuringHere(quality) && <RunningNow>Measuring now</RunningNow>}
        </div>
        <p className="recipe-facts">
          {last === undefined ? (
            "Not measured yet."
          ) : (
            <>
              Last measured at commit <code className="recipe-commit">{short(last.commit)}</code>
              {last.measuredAt !== null && (
                <>
                  , <Moment moment={last.measuredAt} />
                </>
              )}
              .{" "}
              {quality.samples.length > 1 && `${counted(quality.samples.length, "measurement")} kept.`}
            </>
          )}
        </p>
      </header>
      <Measure quality={quality} run={runs.measures[quality.project]} runs={runs} onRecipe={onRecipe} />
      {last !== undefined && <LastSample sample={last} log={quality.log} />}
      {quality.samples.length > 1 && <AcrossCommits samples={quality.samples} />}
    </article>
  );
}

/** Whether this window measures the project of a quality now. */
function measuringHere(quality: ProjectQuality): boolean {
  return quality.status.use === "measuring" && quality.status.measured === quality.project;
}

interface MeasureProps {
  quality: ProjectQuality;
  run: MeasureRun | undefined;
  runs: ToolRuns;
  onRecipe: (project: string) => void;
}

/** The controls of a measurement, and the measurement this window runs. */
function Measure({ quality, run, runs, onRecipe }: MeasureProps) {
  const core = useCore();
  const project = quality.project;
  return (
    <Section title="Measure">
      <p className="quality-intro">
        A measurement makes a fresh working tree of the head of the default branch, as alamino last fetched it, and runs
        the confirmed{" "}
        <button
          type="button"
          className="link-button"
          onClick={() => {
            onRecipe(project);
          }}
        >
          recipe of {project}
        </button>{" "}
        there. Then crapper and dryer measure the source files, and mutator changes the ones the commit changed. The tree
        goes when it ends.
      </p>
      <Controls
        controls={quality.status.controls}
        label={`What can be done with the quality of ${project}`}
        calls={{
          measure: () => runs.measure(project),
          "stop-measurement": () => core.stopMeasurement(project),
        }}
      />
      <MeasureProgress quality={quality} run={run} />
    </Section>
  );
}

/**
 * The measurement this window runs, one line per command and run of a tool
 * as it starts and ends, or how the last one it started ended when it kept
 * nothing. A measurement that kept its sample is the last measurement, shown
 * below. What the commands and the tools print is never shown here.
 */
function MeasureProgress({ quality, run }: { quality: ProjectQuality; run: MeasureRun | undefined }) {
  const runningHere = measuringHere(quality);
  const stopped = !runningHere && run !== undefined && run.ended && run.error !== "";
  if (!runningHere && !stopped) {
    return null;
  }
  const shown = run !== undefined && (stopped || !run.ended) ? run : undefined;
  return (
    <div
      className={stopped ? "recipe-run recipe-run-stopped" : "recipe-run"}
      role="group"
      aria-label={stopped ? "The measurement that kept nothing" : "The measurement that runs now"}
    >
      {stopped ? (
        <p className="recipe-run-title" role="status">
          {sentence(run.error)}
        </p>
      ) : (
        <p className="recipe-run-title" role="status" aria-live="polite">
          <span className="recipe-run-light" aria-hidden="true" />
          {shown === undefined || shown.commit === "" ? (
            "Making a fresh working tree…"
          ) : (
            <>
              Measuring a fresh working tree of commit <code className="recipe-commit">{short(shown.commit)}</code>…
            </>
          )}
        </p>
      )}
      {shown !== undefined && shown.ran.length > 0 && <RunTable ran={shown.ran} />}
      {shown !== undefined &&
        shown.log !== "" &&
        (stopped ? (
          <p className="form-text">
            What the commands and the tools printed is in <span className="fact-path">{shown.log}</span>, until the next
            measurement.
          </p>
        ) : (
          <p className="form-text">
            What the commands and the tools print goes to <span className="fact-path">{shown.log}</span>, and is not shown
            here.
          </p>
        ))}
    </div>
  );
}

/** How each outcome looks. */
const outcomeLooks: Record<string, string> = { passed: "passed", skipped: "skipped", running: "running" };

/** The commands of the recipe and the runs of the tools of a measurement, one per line, as alamino quality measure prints them. */
export function RunTable({ ran }: { ran: Measured[] }) {
  return (
    <table className="tasks-table recipe-check-table">
      <thead>
        <tr>
          <th scope="col" className="recipe-check-outcome">
            Outcome
          </th>
          <th scope="col" className="recipe-check-folder">
            Folder
          </th>
          <th scope="col" className="recipe-check-step">
            Step
          </th>
          <th scope="col">Command</th>
          <th scope="col" className="recipe-check-took">
            Took
          </th>
        </tr>
      </thead>
      <tbody>
        {ran.map((item, index) => {
          const row =
            item.command !== null
              ? { ...item.command, step: item.command.step as string }
              : { ...item.tool, folder: "", step: "tool", command: item.tool.tool };
          // One that could not be run has no time, and one that runs has none yet.
          const timed =
            row.outcome !== "skipped" && row.outcome !== "running" && !(row.outcome === "failed" && row.exitCode === 0);
          const look = outcomeLooks[row.outcome] ?? "failed";
          return (
            <tr key={`${String(index)} ${row.step} ${row.command}`}>
              <td className={`recipe-check-outcome recipe-outcome-${look}`}>{row.outcome}</td>
              <td className="recipe-check-folder">
                <code className="recipe-path">{row.folder}</code>
              </td>
              <td className="recipe-check-step">{row.step}</td>
              <td>
                <code className="recipe-command">{row.command}</code>
                {(row.exitCode !== 0 || row.note !== "") && (
                  <span className="recipe-check-note">
                    {row.exitCode !== 0 && `Exit ${String(row.exitCode)}. `}
                    {row.note}
                  </span>
                )}
              </td>
              <td className="recipe-check-took">{timed ? took(row.millis) : ""}</td>
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}

/** A score to one decimal, as the command prints it. */
function score(value: number): string {
  return value.toFixed(1);
}

/** A share between 0 and 1 as a percentage to one decimal. */
function share(value: number): string {
  return `${(value * 100).toFixed(1)}%`;
}

/** The mutants that lived of the ones tried, as the command prints them. */
function lived(scores: Scores): string {
  const m = scores.mutation;
  return m === null ? "" : `${String(m.survived)} of ${String(m.survived + m.killed)}`;
}

/**
 * Why the scores a tool takes are not in a sample: its run did not pass, and
 * what it printed is in the log, or it did not run. on says what it ran on.
 */
function notTaken(sample: Sample, tool: string, on = ""): string {
  const failed = sample.detail.tools.some((run) => run.tool === tool && run.outcome !== "passed");
  return failed
    ? `${tool} did not pass${on === "" ? "" : ` on ${on}`}, and what it printed is in the log.`
    : `${tool} did not run.`;
}

interface Tile {
  label: string;
  /** The score, or null when it was not taken. */
  value: string | null;
  /** What is behind the score, or why it was not taken. */
  detail: string;
}

/** The scores of a sample, one tile each, as alamino quality show prints them. */
function tilesOf(sample: Sample): Tile[] {
  const s = sample.scores;
  const files = counted(sample.detail.mutated.length, "file");
  const crap: Tile =
    s.functions === null || s.crapAbove === null
      ? { label: "CRAP", value: null, detail: notTaken(sample, "crapper") }
      : s.crapWorst === null
        ? { label: "CRAP", value: "none", detail: `${counted(s.functions, "function")} scored, none with coverage.` }
        : {
            label: "Worst CRAP",
            value: score(s.crapWorst),
            detail: `${String(s.crapAbove)} of ${counted(s.functions, "function")} above ${String(crapLimit)}.`,
          };
  const duplicates: Tile =
    s.duplicates === null
      ? { label: "Duplicates", value: null, detail: notTaken(sample, "dryer") }
      : { label: "Duplicates", value: String(s.duplicates), detail: `${counted(s.duplicates, "pair")} of functions alike.` };
  const mutatorRan = sample.detail.tools.some((run) => run.tool === "mutator");
  const mutation: Tile =
    s.mutation === null
      ? mutatorRan
        ? { label: "Mutants lived", value: null, detail: notTaken(sample, "mutator", files) }
        : { label: "Mutants lived", value: "none ran", detail: "No measured file the commit changed was mutated." }
      : {
          label: "Mutants lived",
          value: lived(s),
          detail: `${String(s.mutation.killed)} killed, ${counted(s.mutation.uncovered, "place")} no test runs, in ${files}.`,
        };
  const coverage: Tile =
    s.coverage === null
      ? { label: "Coverage", value: "no report", detail: "No coverage report was found where crapper reads one." }
      : {
          label: "Coverage",
          value: share(s.coverage),
          detail: `${String(s.covered.covered)} of ${String(s.covered.total)} statements and lines.`,
        };
  const total = sample.testsPassed + sample.testsFailed;
  const tests: Tile =
    total === 0
      ? { label: "Tests", value: "none", detail: "The recipe has no test command." }
      : {
          label: "Tests",
          value: `${String(sample.testsPassed)} of ${String(total)}`,
          detail: `Test commands of the recipe that passed.`,
        };
  return [crap, duplicates, mutation, coverage, tests];
}

/** The last sample of a project in full: its scores, then what is behind them. */
function LastSample({ sample, log }: { sample: Sample; log: string }) {
  const worst = sample.detail.worst.slice(0, 10);
  const alike = sample.detail.duplicates.slice(0, 10);
  const ran: Measured[] = [
    ...sample.detail.commands.map((command): Measured => ({ command, tool: null })),
    ...sample.detail.tools.map((tool): Measured => ({ command: null, tool })),
  ];
  return (
    <Section title="Last measurement">
      <p className="recipe-check-result">
        Commit <code className="recipe-commit">{short(sample.commit)}</code>
        {sample.measuredAt !== null && (
          <>
            , measured <Moment moment={sample.measuredAt} />
          </>
        )}
        , {counted(sample.detail.files, "file")} measured.
      </p>
      <ul className="quality-tiles" aria-label="The scores">
        {tilesOf(sample).map((tile) => (
          <li key={tile.label} className="quality-tile">
            <span className="quality-tile-label">{tile.label}</span>
            <span className={tile.value === null ? "quality-tile-value quality-not-taken" : "quality-tile-value"}>
              {tile.value ?? "not taken"}
            </span>
            <span className="quality-tile-detail">{tile.detail}</span>
          </li>
        ))}
      </ul>
      {worst.length > 0 && (
        <Detail title="The worst CRAP scores">
          <table className="tasks-table quality-detail-table">
            <thead>
              <tr>
                <th scope="col" className="quality-number">
                  CRAP
                </th>
                <th scope="col" className="quality-number quality-wide">
                  Complexity
                </th>
                <th scope="col" className="quality-number quality-wide">
                  Coverage
                </th>
                <th scope="col">Function</th>
              </tr>
            </thead>
            <tbody>
              {worst.map((f, index) => (
                <tr key={`${String(index)} ${f.namespace} ${f.name}`}>
                  <td className="quality-number">{f.crap === null ? "-" : score(f.crap)}</td>
                  <td className="quality-number quality-wide">{f.complexity}</td>
                  <td className="quality-number quality-wide">{f.coverage === null ? "-" : `${f.coverage.toFixed(0)}%`}</td>
                  <td>
                    <code className="recipe-path">{f.namespace}</code> <code className="recipe-command">{f.name}</code>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </Detail>
      )}
      {alike.length > 0 && (
        <Detail title="The functions most alike">
          <table className="tasks-table quality-detail-table">
            <thead>
              <tr>
                <th scope="col" className="quality-number">
                  Alike
                </th>
                <th scope="col">One</th>
                <th scope="col">The other</th>
              </tr>
            </thead>
            <tbody>
              {alike.map((d, index) => (
                <tr key={`${String(index)} ${d.left.file} ${d.right.file}`}>
                  <td className="quality-number">{d.score.toFixed(2)}</td>
                  <td>
                    <code className="recipe-path">{`${d.left.file}:${String(d.left.start)}-${String(d.left.end)}`}</code>
                  </td>
                  <td>
                    <code className="recipe-path">{`${d.right.file}:${String(d.right.start)}-${String(d.right.end)}`}</code>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </Detail>
      )}
      {sample.detail.survivors.length > 0 && (
        <Detail title="Where a mutant lived">
          <table className="tasks-table quality-detail-table">
            <thead>
              <tr>
                <th scope="col">Where</th>
                <th scope="col">Function</th>
                <th scope="col" className="quality-number quality-mutants">
                  Mutants
                </th>
              </tr>
            </thead>
            <tbody>
              {sample.detail.survivors.map((f, index) => (
                <tr key={`${String(index)} ${f.source} ${f.id}`}>
                  <td>
                    <code className="recipe-path">{`${f.source}:${String(f.line)}`}</code>
                  </td>
                  <td>
                    <code className="recipe-command">{f.id}</code>
                  </td>
                  <td className="quality-number quality-mutants">
                    {f.survived} lived, {f.killed} killed
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </Detail>
      )}
      {ran.length > 0 && (
        <Detail title="What ran">
          <RunTable ran={ran} />
        </Detail>
      )}
      {log !== "" && (
        <p className="form-text">
          What the last measurement printed is in <span className="fact-path">{log}</span>.
        </p>
      )}
    </Section>
  );
}

/** A part of a sample under its title. */
function Detail({ title, children }: { title: string; children: ReactNode }) {
  const titleId = useId();
  return (
    <section className="quality-detail" aria-labelledby={titleId}>
      <h4 id={titleId} className="quality-detail-title">
        {title}
      </h4>
      {children}
    </section>
  );
}

/** Which way a score is better: a smaller CRAP, fewer duplicates and lived mutants, a larger coverage. */
type Better = "lower" | "higher";

interface Column {
  label: string;
  /** The score of a sample, or null when it was not taken. */
  of: (sample: Sample) => number | null;
  /** The score as it is written. */
  written: (value: number, sample: Sample) => string;
  /** How a change is written, without its sign. */
  change: (by: number) => string;
  better: Better;
  /** Shown only where the screen is wide enough. */
  wide?: boolean;
}

const columns: Column[] = [
  { label: "Worst CRAP", of: (s) => s.scores.crapWorst, written: score, change: (by) => by.toFixed(1), better: "lower" },
  {
    label: `Above ${String(crapLimit)}`,
    of: (s) => s.scores.crapAbove,
    written: String,
    change: String,
    better: "lower",
    wide: true,
  },
  { label: "Duplicates", of: (s) => s.scores.duplicates, written: String, change: String, better: "lower", wide: true },
  {
    label: "Mutants lived",
    of: (s) => s.scores.mutation?.survived ?? null,
    written: (_, s) => lived(s.scores),
    change: String,
    better: "lower",
  },
  {
    label: "Coverage",
    of: (s) => s.scores.coverage,
    written: share,
    change: (by) => `${(by * 100).toFixed(1)} pts`,
    better: "higher",
  },
];

/**
 * The scores of each commit measured, the last first, with how each changed
 * since the commit below. Two samples are compared only when the same tools
 * measured both and both took the score: nothing is worked out that was not
 * measured.
 */
function AcrossCommits({ samples }: { samples: Sample[] }) {
  return (
    <Section title="Across commits">
      <p className="quality-intro">
        Each measurement kept, the last first. A change is against the commit below, when the same tools measured both.
      </p>
      <table className="tasks-table quality-table quality-trend">
        <thead>
          <tr>
            <th scope="col" className="quality-commit">
              Commit
            </th>
            {columns.map((column) => (
              <th key={column.label} scope="col" className={column.wide === true ? "quality-number quality-wide" : "quality-number"}>
                {column.label}
              </th>
            ))}
            <th scope="col" className="quality-number quality-wide">
              Tests
            </th>
          </tr>
        </thead>
        <tbody>
          {samples.map((sample, index) => {
            const before = samples[index + 1];
            const comparable = before?.tools === sample.tools;
            return (
              <tr key={sample.id}>
                <td className="quality-commit">
                  <code className="recipe-commit">{short(sample.commit)}</code>
                  {sample.measuredAt !== null && (
                    <span className="quality-when-note">
                      <Moment moment={sample.measuredAt} />
                    </span>
                  )}
                  {before !== undefined && !comparable && (
                    <span className="quality-when-note">Other tools than below, so not compared</span>
                  )}
                </td>
                {columns.map((column) => (
                  <td key={column.label} className={column.wide === true ? "quality-number quality-wide" : "quality-number"}>
                    <TrendCell column={column} sample={sample} before={comparable ? before : undefined} />
                  </td>
                ))}
                <td className="quality-number quality-wide">
                  {sample.testsPassed + sample.testsFailed === 0
                    ? "none"
                    : `${String(sample.testsPassed)} of ${String(sample.testsPassed + sample.testsFailed)}`}
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </Section>
  );
}

/** One score of one commit, and how it changed since the commit below when the two can be compared. */
function TrendCell({ column, sample, before }: { column: Column; sample: Sample; before: Sample | undefined }) {
  const value = column.of(sample);
  if (value === null) {
    return <span className="quality-not-taken">not taken</span>;
  }
  const earlier = before === undefined ? null : column.of(before);
  const by = earlier === null ? 0 : value - earlier;
  // A change too small to be written is no change.
  const changed = earlier !== null && column.change(Math.abs(by)) !== column.change(0);
  const better = column.better === "lower" ? by < 0 : by > 0;
  return (
    <>
      {column.written(value, sample)}
      {changed && (
        <span
          className={better ? "quality-change quality-change-better" : "quality-change quality-change-worse"}
          title={`${better ? "Better" : "Worse"} than at the commit below`}
        >
          {by > 0 ? "+" : "−"}
          {column.change(Math.abs(by))}
        </span>
      )}
    </>
  );
}
