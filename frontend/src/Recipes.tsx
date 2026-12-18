// The recipes screen: how a fresh working tree of each project is made ready.
import { useCallback, useEffect, useId, useRef, useState, type ReactNode } from "react";

import type { CheckRun, Checks } from "./check";
import { Controls } from "./Controls";
import type {
  CheckedCommand,
  Core,
  FolderCommands,
  Project,
  ProjectRecipe,
  Recipe,
  RecipeCheck,
  RecipeFolder,
} from "./core";
import { useCore } from "./CoreContext";
import { cancelOnEscape, EditActions, short } from "./Edit";
import { counted, Moment } from "./Moment";
import { NoProject, ProjectChoice } from "./Projects";
import { useRead } from "./read";
import { useWrite } from "./write";

const readProjects = (core: Core): Promise<Project[]> => core.projects();
const readNotice = (core: Core): Promise<string[]> => core.recipeNotice();

/** The steps of a folder, in the order they run and the command prints them. */
const steps = ["install", "test", "lint"] as const;
type Step = (typeof steps)[number];
const stepNames: Record<Step, string> = { install: "Install", test: "Test", lint: "Lint" };

interface RecipesProps {
  /** The project chosen, or "" for every project. */
  project: string;
  onProject: (project: string) => void;
  /** Goes to where a project is added. */
  onAddProject: () => void;
  /** The checks this window started, and the way to start one. */
  checks: Checks;
}

/**
 * The setup recipe of the project chosen, as alamino recipe show prints it,
 * with every change alamino recipe set, reset and confirm make. With no
 * project chosen and more than one registered, it lists where the recipe of
 * each stands.
 */
export function Recipes({ project, onProject, onAddProject, checks }: RecipesProps) {
  const { value: projects, error, again } = useRead(readProjects);

  if (projects === null) {
    if (error !== null) {
      return (
        <section className="empty-state" role="alert" aria-labelledby="recipes-error-title">
          <h2 id="recipes-error-title" className="empty-state-title">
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

  if (projects.length === 0) {
    return <NoProject onAddProject={onAddProject} />;
  }

  const names = projects.map((p) => p.name);
  // A project chosen and then removed by the command leaves every project listed.
  const chosen = names.includes(project) ? project : "";
  // With one project there is nothing to choose between.
  const shown = chosen !== "" ? chosen : names.length === 1 ? (names[0] ?? "") : "";

  return (
    <div className="screen recipes">
      <div className="screen-toolbar">
        <h2 className="screen-title">Recipes</h2>
        <div className="screen-filters">
          <ProjectChoice names={names} chosen={chosen} onChoose={onProject} />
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
      {shown === "" ? <RecipeList names={names} onOpen={onProject} /> : <ProjectRecipeView key={shown} project={shown} checks={checks} />}
    </div>
  );
}

/** Where the recipe of each project stands, one row each. */
function RecipeList({ names, onOpen }: { names: string[]; onOpen: (project: string) => void }) {
  return (
    <section className="recipe-list" aria-label="The recipe of each project">
      <p className="recipe-intro">
        A setup recipe says how a fresh working tree of a project is made ready: the commands that install, test and
        lint each of its folders, and the files copied in from your checkout. alamino proposes one from the lockfiles
        and the CI workflows, and nothing of it runs until you confirm it.
      </p>
      <table className="tasks-table recipes-table">
        <thead>
          <tr>
            <th scope="col">Project</th>
            <th scope="col" className="recipes-kind">
              Recipe
            </th>
            <th scope="col" className="recipes-state">
              Confirmation
            </th>
            <th scope="col" className="recipes-check">
              Last check
            </th>
          </tr>
        </thead>
        <tbody>
          {names.map((name) => (
            <RecipeRow key={name} project={name} onOpen={onOpen} />
          ))}
        </tbody>
      </table>
    </section>
  );
}

function RecipeRow({ project, onOpen }: { project: string; onOpen: (project: string) => void }) {
  const read = useCallback((core: Core) => core.recipe(project), [project]);
  const { value: recipe, error } = useRead(read);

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
      {recipe === null ? (
        <td colSpan={3} className="recipes-unread">
          {error === null ? <span aria-busy="true">Reading…</span> : <>Not read: {error}</>}
        </td>
      ) : (
        <>
          <td className="recipes-kind">{recipe.proposed ? "Proposed" : "Yours"}</td>
          <td className="recipes-state">{recipe.status.label}</td>
          <td className="recipes-check">
            {recipe.status.checking !== "" ? (
              <span className="recipe-checking">
                <span className="recipe-run-light" aria-hidden="true" />
                Checking now
              </span>
            ) : recipe.check === null ? (
              <span className="recipe-none">Not checked</span>
            ) : (
              <>
                {recipe.check.passed ? "Passed" : "Did not pass"}
                {recipe.check.checkedAt !== null && (
                  <>
                    , <Moment moment={recipe.check.checkedAt} />
                  </>
                )}
              </>
            )}
          </td>
        </>
      )}
    </tr>
  );
}

/** The recipe of one project, read again whenever the data changes. */
function ProjectRecipeView({ project, checks }: { project: string; checks: Checks }) {
  const read = useCallback((core: Core) => core.recipe(project), [project]);
  const { value: recipe, error, again } = useRead(read);

  if (recipe === null) {
    if (error !== null) {
      return (
        <div className="notice notice-error" role="alert">
          <p>The recipe of {project} could not be read: {error}</p>
          <button type="button" className="button" onClick={again}>
            Try again
          </button>
        </div>
      );
    }
    return (
      <p className="list-loading" aria-busy="true">
        Reading the recipe of {project}…
      </p>
    );
  }

  return (
    <article className="recipe" aria-labelledby="recipe-title">
      {error !== null && (
        <div className="notice notice-error" role="alert">
          <p>The recipe could not be read again, so it may be out of date: {error}</p>
          <button type="button" className="button" onClick={again}>
            Try again
          </button>
        </div>
      )}
      <RecipeHead recipe={recipe} />
      <Folders recipe={recipe} />
      <Copies recipe={recipe} />
      <Run recipe={recipe} checks={checks} />
      <LastCheck recipe={recipe} />
      {!recipe.proposed && <Proposal recipe={recipe} />}
    </article>
  );
}

/** Whose the recipe is, and whether it may run. */
function RecipeHead({ recipe }: { recipe: ProjectRecipe }) {
  return (
    <header className="recipe-head">
      <div className="recipe-title-row">
        <h3 id="recipe-title" className="recipe-title">
          The recipe of {recipe.project}
        </h3>
        <span className={`recipe-state recipe-state-${recipe.status.state}`}>{recipe.status.label}</span>
        {recipe.status.checking !== "" && (
          <span className="recipe-state recipe-state-checking">
            <span className="recipe-run-light" aria-hidden="true" />
            Checking now
          </span>
        )}
      </div>
      <p className="recipe-facts">
        {recipe.proposed ? (
          <span>
            Proposed from commit <code className="recipe-commit">{short(recipe.commit)}</code>. You changed nothing, so it
            follows the repository.
          </span>
        ) : (
          <span>
            Yours, last changed{" "}
            {recipe.updatedAt === null ? "at a moment not recorded" : <Moment moment={recipe.updatedAt} />}. It stays as you
            left it.
          </span>
        )}{" "}
        {recipe.confirmedAt === null ? (
          <span>Not confirmed: nothing of it runs until you confirm it.</span>
        ) : (
          <span>
            Confirmed <Moment moment={recipe.confirmedAt} />.
          </span>
        )}
      </p>
    </header>
  );
}

interface RecipeSectionProps {
  title: string;
  /** Controls beside the title, such as "Add a folder". */
  actions?: ReactNode;
  children: ReactNode;
}

/** A part of a recipe under its title. */
function RecipeSection({ title, actions, children }: RecipeSectionProps) {
  const titleId = useId();
  return (
    <section className="recipe-section" aria-labelledby={titleId}>
      <div className="recipe-section-header">
        <h4 id={titleId} className="recipe-section-title">
          {title}
        </h4>
        {actions}
      </div>
      {children}
    </section>
  );
}

/** What a change does to a recipe beyond the change itself, said where the change is made. */
function ChangeNote({ recipe }: { recipe: ProjectRecipe }) {
  const notes = [
    recipe.proposed ? "A change makes the whole recipe yours, and it no longer follows the repository." : "",
    recipe.confirmedAt === null ? "" : "A change asks for the confirmation again.",
  ].filter((note) => note !== "");
  if (notes.length === 0) {
    return null;
  }
  return <p className="form-text">{notes.join(" ")}</p>;
}

/** The folders of the recipe with their commands, each changed by itself, as alamino recipe set --folder does. */
function Folders({ recipe }: { recipe: ProjectRecipe }) {
  const [adding, setAdding] = useState(false);

  return (
    <RecipeSection
      title="Folders"
      actions={
        !adding && (
          <button
            type="button"
            className="link-button"
            onClick={() => {
              setAdding(true);
            }}
          >
            Add a folder
          </button>
        )
      }
    >
      {recipe.recipe.folders.length === 0 && !adding && <p className="recipe-empty">No folder has a command.</p>}
      {adding && (
        <AddFolder
          recipe={recipe}
          onDone={() => {
            setAdding(false);
          }}
        />
      )}
      {recipe.recipe.folders.length > 0 && (
        <ul className="recipe-folders">
          {recipe.recipe.folders.map((folder) => (
            <li key={folder.path}>
              <FolderCard recipe={recipe} folder={folder} />
            </li>
          ))}
        </ul>
      )}
    </RecipeSection>
  );
}

/** The name of a folder as a person reads it. */
function FolderName({ path }: { path: string }) {
  return (
    <>
      <code className="recipe-path">{path}</code>
      {path === "." && <span className="recipe-path-note">the top of the repository</span>}
    </>
  );
}

/** The commands of each step of a folder, as they are. */
function FolderSteps({ folder }: { folder: RecipeFolder }) {
  return (
    <dl className="recipe-steps">
      {steps.map((step) => (
        <div key={step} className="recipe-step">
          <dt>{stepNames[step]}</dt>
          <dd>
            {folder[step].length === 0 ? (
              <span className="recipe-none">No command</span>
            ) : (
              <ol className="recipe-commands">
                {folder[step].map((command, index) => (
                  // A folder can run one command twice, so its place tells the two apart.
                  <li key={`${String(index)} ${command}`}>
                    <code className="recipe-command">{command}</code>
                  </li>
                ))}
              </ol>
            )}
          </dd>
        </div>
      ))}
    </dl>
  );
}

type Drafts = Record<Step, string>;

/** The commands of a folder as the fields of a form hold them: one per line. */
function draftsOf(folder: RecipeFolder | null): Drafts {
  return {
    install: folder?.install.join("\n") ?? "",
    test: folder?.test.join("\n") ?? "",
    lint: folder?.lint.join("\n") ?? "",
  };
}

/**
 * The commands a form holds, one per line. Empty lines and spaces around a
 * command are the Go side's to drop, as the command does with --lint "".
 */
function commandsOf(drafts: Drafts): FolderCommands {
  const lines = (text: string) => text.split(/\r?\n/);
  return { install: lines(drafts.install), test: lines(drafts.test), lint: lines(drafts.lint) };
}

function StepFields({ drafts, onDrafts }: { drafts: Drafts; onDrafts: (drafts: Drafts) => void }) {
  const id = useId();
  return (
    <div className="recipe-fields">
      {steps.map((step) => (
        <label key={step} className="field field-stacked" htmlFor={`${id}-${step}`}>
          <span className="field-label">{stepNames[step]}</span>
          <textarea
            id={`${id}-${step}`}
            className="input input-code"
            rows={Math.max(2, drafts[step].split("\n").length)}
            spellCheck={false}
            autoComplete="off"
            wrap="off"
            value={drafts[step]}
            onChange={(event) => {
              onDrafts({ ...drafts, [step]: event.target.value });
            }}
          />
        </label>
      ))}
      <p className="form-text recipe-fields-hint">
        One command per line, in the order they run. A shell runs each one in the folder, once you confirm the recipe.
      </p>
    </div>
  );
}

/** One folder of the recipe: its commands, changed in place, or taken out. */
function FolderCard({ recipe, folder }: { recipe: ProjectRecipe; folder: RecipeFolder }) {
  const core = useCore();
  const [drafts, setDrafts] = useState<Drafts | null>(null);
  const [dropping, setDropping] = useState(false);
  const writing = useWrite();

  const cancel = () => {
    setDrafts(null);
    setDropping(false);
    writing.clear();
  };
  const save = (event: { preventDefault: () => void }) => {
    event.preventDefault();
    if (drafts === null) {
      return;
    }
    writing.run(
      () => core.setRecipeFolder(recipe.project, folder.path, commandsOf(drafts)),
      () => {
        setDrafts(null);
      },
    );
  };

  return (
    <div className="recipe-folder">
      <div className="recipe-folder-header">
        <h5 className="recipe-folder-name">
          <FolderName path={folder.path} />
        </h5>
        {drafts === null && !dropping && (
          <div className="recipe-folder-actions">
            <button
              type="button"
              className="link-button"
              aria-label={`Edit the commands of ${folder.path}`}
              onClick={() => {
                setDrafts(draftsOf(folder));
              }}
            >
              Edit
            </button>
            <button
              type="button"
              className="link-button"
              aria-label={`Take ${folder.path} out of the recipe`}
              onClick={() => {
                setDropping(true);
              }}
            >
              Take out
            </button>
          </div>
        )}
      </div>
      {drafts === null ? (
        <FolderSteps folder={folder} />
      ) : (
        <form className="edit" noValidate onSubmit={save} onKeyDown={cancelOnEscape(cancel)}>
          <StepFields drafts={drafts} onDrafts={setDrafts} />
          <ChangeNote recipe={recipe} />
          <EditActions busy={writing.busy} onCancel={cancel} />
          {writing.failure !== null && (
            <p className="form-failure" role="alert">
              {writing.failure}
            </p>
          )}
        </form>
      )}
      {dropping && (
        <div
          className="confirm"
          role="group"
          aria-label={`Take ${folder.path} out of the recipe`}
          onKeyDown={cancelOnEscape(cancel)}
        >
          <p className="confirm-text">
            Take {folder.path} out of the recipe? Its commands go with it, and nothing of it is installed, tested or
            linted.
          </p>
          <ChangeNote recipe={recipe} />
          <div className="edit-actions">
            <button
              type="button"
              className="button button-danger-strong"
              aria-busy={writing.busy ? true : undefined}
              onClick={() => {
                writing.run(() => core.dropRecipeFolder(recipe.project, folder.path));
              }}
            >
              {writing.busy ? "Taking it out…" : "Take it out"}
            </button>
            <button type="button" className="button" onClick={cancel}>
              Keep it
            </button>
          </div>
          {writing.failure !== null && (
            <p className="form-failure" role="alert">
              {writing.failure}
            </p>
          )}
        </div>
      )}
    </div>
  );
}

/** A folder added to the recipe with its commands, as alamino recipe set --folder does for a new one. */
function AddFolder({ recipe, onDone }: { recipe: ProjectRecipe; onDone: () => void }) {
  const core = useCore();
  const [path, setPath] = useState("");
  const [drafts, setDrafts] = useState<Drafts>(draftsOf(null));
  const writing = useWrite();
  const pathId = useId();

  const cancel = () => {
    writing.clear();
    onDone();
  };
  const save = (event: { preventDefault: () => void }) => {
    event.preventDefault();
    writing.run(() => core.setRecipeFolder(recipe.project, path, commandsOf(drafts)), onDone);
  };

  return (
    <form className="edit recipe-folder recipe-folder-new" noValidate onSubmit={save} onKeyDown={cancelOnEscape(cancel)}>
      <label className="field field-stacked" htmlFor={pathId}>
        <span className="field-label">Folder, from the top of the repository</span>
        <input
          id={pathId}
          className="input input-code"
          type="text"
          placeholder="api, or . for the top"
          autoComplete="off"
          spellCheck={false}
          // The form appears because Add a folder was pressed, so it takes the focus.
          autoFocus
          value={path}
          onChange={(event) => {
            setPath(event.target.value);
          }}
        />
      </label>
      <StepFields drafts={drafts} onDrafts={setDrafts} />
      <ChangeNote recipe={recipe} />
      <EditActions busy={writing.busy} onCancel={cancel} save="Add the folder" />
      {writing.failure !== null && (
        <p className="form-failure" role="alert">
          {writing.failure}
        </p>
      )}
    </form>
  );
}

/** The files the recipe copies from the checkout, as alamino recipe set --copy names them. */
function Copies({ recipe }: { recipe: ProjectRecipe }) {
  const core = useCore();
  const [picking, setPicking] = useState(false);
  const writing = useWrite();
  const copy = recipe.recipe.copy;

  return (
    <RecipeSection
      title="Files copied from your checkout"
      actions={
        !picking && (
          <button
            type="button"
            className="link-button"
            onClick={() => {
              setPicking(true);
            }}
          >
            Add a file
          </button>
        )
      }
    >
      {copy.length === 0 ? (
        <p className="recipe-empty">No file is copied from your checkout.</p>
      ) : (
        <ul className="recipe-files">
          {copy.map((file) => (
            <li key={file} className="recipe-file">
              <code className="recipe-path">{file}</code>
              {recipe.notInCheckout.includes(file) && <span className="recipe-missing">Not in your checkout now</span>}
              <button
                type="button"
                className="icon-button recipe-file-remove"
                aria-label={`Stop copying ${file}`}
                onClick={() => {
                  writing.run(() =>
                    core.setRecipeCopy(
                      recipe.project,
                      copy.filter((other) => other !== file),
                    ),
                  );
                }}
              >
                <svg viewBox="0 0 16 16" aria-hidden="true" focusable="false">
                  <path d="M4 4l8 8M12 4l-8 8" />
                </svg>
              </button>
            </li>
          ))}
        </ul>
      )}
      {writing.failure !== null && (
        <p className="form-failure" role="alert">
          {writing.failure}
        </p>
      )}
      {picking && (
        <CopyPicker
          recipe={recipe}
          onDone={() => {
            setPicking(false);
          }}
        />
      )}
    </RecipeSection>
  );
}

/**
 * Picks a file to copy from those git ignores in the checkout, as alamino
 * recipe files lists them, or takes one typed by its exact path. Each file
 * picked is one change of the recipe.
 */
function CopyPicker({ recipe, onDone }: { recipe: ProjectRecipe; onDone: () => void }) {
  const core = useCore();
  const read = useCallback((core: Core) => core.copyCandidates(recipe.project), [recipe.project]);
  const { value: candidates, error, again } = useRead(read);
  const [typed, setTyped] = useState("");
  const writing = useWrite();
  const fieldId = useId();

  const add = (file: string) => {
    writing.run(
      () => core.setRecipeCopy(recipe.project, [...recipe.recipe.copy, file]),
      () => {
        setTyped("");
      },
    );
  };
  const wanted = typed.trim().toLowerCase();
  const offered = candidates?.files.filter((file) => !file.inRecipe && file.path.toLowerCase().includes(wanted)) ?? [];

  return (
    <div className="recipe-picker" role="group" aria-label="Add a file to copy" onKeyDown={cancelOnEscape(onDone)}>
      <p className="form-text">
        These are the files git ignores in your checkout, which a fresh working tree lacks. Only their names are read. A
        folder git ignores as a whole is not looked into: type the exact path of a file inside one.
      </p>
      <form
        className="recipe-picker-add"
        noValidate
        onSubmit={(event) => {
          event.preventDefault();
          if (typed.trim() !== "") {
            add(typed.trim());
          }
        }}
      >
        <label className="visually-hidden" htmlFor={fieldId}>
          Find a file, or type its exact path
        </label>
        <input
          id={fieldId}
          className="input input-code"
          type="text"
          placeholder="Find a file, or type its exact path"
          autoComplete="off"
          spellCheck={false}
          // The picker appears because Add a file was pressed, so it takes the focus.
          autoFocus
          value={typed}
          onChange={(event) => {
            setTyped(event.target.value);
          }}
        />
        <button type="submit" className="button" aria-busy={writing.busy ? true : undefined}>
          Add this path
        </button>
      </form>
      {candidates === null ? (
        error === null ? (
          <p className="list-loading" aria-busy="true">
            Reading the files git ignores…
          </p>
        ) : (
          <div className="notice notice-error" role="alert">
            <p>The files git ignores in the checkout could not be listed: {error}</p>
            <button type="button" className="button" onClick={again}>
              Try again
            </button>
          </div>
        )
      ) : offered.length === 0 ? (
        <p className="recipe-empty">
          {candidates.files.length === 0
            ? "Git ignores no file in your checkout, apart from folders it ignores as a whole."
            : wanted === ""
              ? "The recipe copies every file git ignores in your checkout."
              : "No file git ignores matches what is typed. Add this path takes it as it is typed."}
        </p>
      ) : (
        <ul className="recipe-candidates" aria-label="Files git ignores in your checkout">
          {offered.map((file) => (
            <li key={file.path}>
              <button
                type="button"
                className="recipe-candidate"
                aria-label={`Copy ${file.path}`}
                onClick={() => {
                  add(file.path);
                }}
              >
                <code>{file.path}</code>
              </button>
            </li>
          ))}
        </ul>
      )}
      {candidates !== null && candidates.more > 0 && (
        <p className="list-more">{counted(candidates.more, "more file is", "more files are")} not listed.</p>
      )}
      <ChangeNote recipe={recipe} />
      {writing.failure !== null && (
        <p className="form-failure" role="alert">
          {writing.failure}
        </p>
      )}
      <div className="edit-actions">
        <button type="button" className="button" onClick={onDone}>
          Done
        </button>
      </div>
    </div>
  );
}

/**
 * What can be done with the recipe, as its status says: confirm it, behind
 * the notice the command prints, check it, and stop the check this window
 * started.
 */
function Run({ recipe, checks }: { recipe: ProjectRecipe; checks: Checks }) {
  const core = useCore();
  const [confirming, setConfirming] = useState(false);
  const run = checks.runs[recipe.project];

  return (
    <RecipeSection title="Confirm and check">
      <Controls
        controls={recipe.status.controls}
        label={`What can be done with the recipe of ${recipe.project}`}
        calls={{
          confirm: () => {
            setConfirming(true);
            return Promise.resolve();
          },
          check: () => checks.start(recipe.project),
          stop: () => core.stopCheck(recipe.project),
        }}
      />
      {confirming && (
        <ConfirmRecipe
          recipe={recipe}
          onDone={() => {
            setConfirming(false);
          }}
        />
      )}
      <CheckProgress recipe={recipe} run={run} />
    </RecipeSection>
  );
}

/**
 * The check this window runs, one line per command as it starts and ends,
 * or how the last one it started ended when it kept nothing. A check that
 * kept its outcome is the last check, shown below. What the commands print
 * is never shown here: it stays in the log.
 */
function CheckProgress({ recipe, run }: { recipe: ProjectRecipe; run: CheckRun | undefined }) {
  const runningHere = recipe.status.checking === "here";
  // A check that kept its outcome is shown as the last check.
  const stopped = !runningHere && run !== undefined && run.ended && run.error !== "";
  if (!runningHere && !stopped) {
    return null;
  }
  // The steps of the check that runs now, once it told the first one.
  const shown = run !== undefined && (stopped || !run.ended) ? run : undefined;
  return (
    <div
      className={stopped ? "recipe-run recipe-run-stopped" : "recipe-run"}
      role="group"
      aria-label={stopped ? "The check that kept nothing" : "The check that runs now"}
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
              Checking in a fresh working tree of commit <code className="recipe-commit">{short(shown.commit)}</code>…
            </>
          )}
        </p>
      )}
      {shown !== undefined && shown.commands.length > 0 && <CommandTable commands={shown.commands} />}
      {shown !== undefined &&
        shown.log !== "" &&
        (stopped ? (
          <p className="form-text">
            What the commands printed is in <span className="fact-path">{shown.log}</span>, until the next check.
          </p>
        ) : (
          <p className="form-text">
            What the commands print goes to <span className="fact-path">{shown.log}</span>, and is not shown here.
          </p>
        ))}
    </div>
  );
}

/** An error of the core as a sentence: its first letter up and a full stop. */
function sentence(error: string): string {
  const said = error.charAt(0).toUpperCase() + error.slice(1);
  return /[.!?]$/.test(said) ? said : `${said}.`;
}

/**
 * The confirmation of a recipe: what it allows, in the words of the command,
 * then the button that confirms the recipe as it was drawn when this opened.
 * A recipe changed meanwhile, here or by the command, is said to have changed,
 * and the Go side refuses a fingerprint that is not the recipe's any more.
 */
function ConfirmRecipe({ recipe, onDone }: { recipe: ProjectRecipe; onDone: () => void }) {
  const core = useCore();
  const { value: notice, error, again } = useRead(readNotice);
  // The fingerprint of the recipe the person read, kept from when this opened.
  const [read, setRead] = useState(recipe.fingerprint);
  const writing = useWrite();
  const box = useRef<HTMLDivElement>(null);
  const titleId = useId();
  const changed = recipe.fingerprint !== read;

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
      <h5 id={titleId} className="recipe-confirm-title">
        Before you confirm
      </h5>
      {notice === null ? (
        error === null ? (
          <p className="list-loading" aria-busy="true">
            Reading what confirming allows…
          </p>
        ) : (
          <div className="notice notice-error" role="alert">
            <p>What confirming allows could not be read, so the recipe cannot be confirmed here: {error}</p>
            <button type="button" className="button" onClick={again}>
              Try again
            </button>
          </div>
        )
      ) : (
        notice.map((sentence) => (
          <p key={sentence} className="confirm-text">
            {sentence}
          </p>
        ))
      )}
      {changed ? (
        <div className="notice notice-error" role="alert">
          <p>The recipe changed while this was open. Read it again above before you confirm it.</p>
          <button
            type="button"
            className="button"
            onClick={() => {
              setRead(recipe.fingerprint);
              writing.clear();
            }}
          >
            I read it again
          </button>
        </div>
      ) : (
        <p className="recipe-fingerprint">
          You confirm the recipe shown above, whose fingerprint is <code>{read}</code>.
        </p>
      )}
      <div className="edit-actions">
        {notice !== null && !changed && (
          <button
            type="button"
            className="button button-primary"
            aria-busy={writing.busy ? true : undefined}
            onClick={() => {
              writing.run(() => core.confirmRecipe(recipe.project, read), onDone);
            }}
          >
            {writing.busy ? "Confirming…" : "Confirm this recipe"}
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

/** The last check of the recipe as it is, as alamino recipe show prints it. */
function LastCheck({ recipe }: { recipe: ProjectRecipe }) {
  const check = recipe.check;
  return (
    <RecipeSection title="Last check">
      {check === null ? (
        <p className="recipe-empty">
          {recipe.confirmedAt === null
            ? "Not checked. A recipe is checked once it is confirmed."
            : "Not checked since it was last changed."}
        </p>
      ) : (
        <CheckResult check={check} />
      )}
    </RecipeSection>
  );
}

function CheckResult({ check }: { check: RecipeCheck }) {
  return (
    <>
      <p className="recipe-check-result">
        <span className={check.passed ? "recipe-outcome recipe-outcome-passed" : "recipe-outcome recipe-outcome-failed"}>
          {check.passed ? "Passed" : "Did not pass"}
        </span>{" "}
        in a fresh working tree of commit <code className="recipe-commit">{short(check.commit)}</code>
        {check.checkedAt !== null && (
          <>
            , <Moment moment={check.checkedAt} />
          </>
        )}
        .
      </p>
      {check.commands.length > 0 && <CommandTable commands={check.commands} />}
      <p className="form-text">
        What the commands printed is in <span className="fact-path">{check.log}</span>, until the next check.
      </p>
    </>
  );
}

/** The commands of a check, one per line, as alamino recipe check prints them. */
function CommandTable({ commands }: { commands: CheckedCommand[] }) {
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
        {commands.map((command, index) => (
          <CommandRow key={`${String(index)} ${command.folder} ${command.command}`} command={command} />
        ))}
      </tbody>
    </table>
  );
}

/** How each outcome looks. */
const outcomeLooks: Record<string, string> = { passed: "passed", skipped: "skipped", running: "running" };

function CommandRow({ command }: { command: CheckedCommand }) {
  // A command that could not be run, such as one of a folder that is not there, has no time, and one that runs has none yet.
  const ran =
    command.outcome !== "skipped" &&
    command.outcome !== "running" &&
    !(command.outcome === "failed" && command.exitCode === 0);
  const look = outcomeLooks[command.outcome] ?? "failed";
  return (
    <tr>
      <td className={`recipe-check-outcome recipe-outcome-${look}`}>{command.outcome}</td>
      <td className="recipe-check-folder">
        <code className="recipe-path">{command.folder}</code>
      </td>
      <td className="recipe-check-step">{command.step}</td>
      <td>
        <code className="recipe-command">{command.command}</code>
        {(command.exitCode !== 0 || command.note !== "") && (
          <span className="recipe-check-note">
            {command.exitCode !== 0 && `Exit ${String(command.exitCode)}. `}
            {command.note}
          </span>
        )}
      </td>
      <td className="recipe-check-took">{ran ? took(command.millis) : ""}</td>
    </tr>
  );
}

/** How long a command ran, to a tenth of a second, in seconds below a minute: 0.5s, 7.7s, 1m55.9s, as the command prints it. */
export function took(millis: number): string {
  const tenths = Math.round(millis / 100);
  if (tenths < 600) {
    return `${(tenths / 10).toFixed(1)}s`;
  }
  const minutes = Math.floor(tenths / 600);
  const rest = (tenths % 600) / 10;
  const hours = Math.floor(minutes / 60);
  const seconds = `${String(Number(rest.toFixed(1)))}s`;
  return hours > 0 ? `${String(hours)}h${String(minutes % 60)}m${seconds}` : `${String(minutes)}m${seconds}`;
}

/**
 * The recipe alamino proposes now, next to the person's, and the way back to
 * it, as alamino recipe show --proposed and alamino recipe reset do.
 */
function Proposal({ recipe }: { recipe: ProjectRecipe }) {
  const core = useCore();
  const [shown, setShown] = useState(false);
  const [asked, setAsked] = useState(false);
  const writing = useWrite();
  const cancel = () => {
    setAsked(false);
    writing.clear();
  };

  return (
    <RecipeSection title="The proposal">
      <p className="form-text">
        alamino proposes a recipe from the lockfiles and the CI workflows of the repository. You changed this one, so it
        is yours and stays as you left it.
      </p>
      {!asked && (
        <div className="edit-actions">
          <button
            type="button"
            className="button"
            aria-expanded={shown}
            onClick={() => {
              setShown(!shown);
            }}
          >
            {shown ? "Hide the proposal" : "Show the proposal"}
          </button>
          <button
            type="button"
            className="button button-danger"
            onClick={() => {
              setAsked(true);
            }}
          >
            Go back to the proposal…
          </button>
        </div>
      )}
      {asked && (
        <div className="confirm" role="group" aria-label="Go back to the proposal" onKeyDown={cancelOnEscape(cancel)}>
          <p className="confirm-text">
            Forget your recipe? {recipe.project} then has the proposed one, which follows the repository again.
            {recipe.confirmedAt !== null && " Your confirmation goes with it."}
            {recipe.check !== null && " So does the last check."}
          </p>
          <div className="edit-actions">
            <button
              type="button"
              className="button button-danger-strong"
              aria-busy={writing.busy ? true : undefined}
              onClick={() => {
                writing.run(() => core.resetRecipe(recipe.project));
              }}
            >
              {writing.busy ? "Going back…" : "Go back to the proposal"}
            </button>
            <button type="button" className="button" onClick={cancel}>
              Keep mine
            </button>
          </div>
          {writing.failure !== null && (
            <p className="form-failure" role="alert">
              {writing.failure}
            </p>
          )}
        </div>
      )}
      {shown && <ProposedRecipe project={recipe.project} />}
    </RecipeSection>
  );
}

function ProposedRecipe({ project }: { project: string }) {
  const read = useCallback((core: Core) => core.proposedRecipe(project), [project]);
  const { value: proposed, error, again } = useRead(read);

  if (proposed === null) {
    return error === null ? (
      <p className="list-loading" aria-busy="true">
        Reading the proposal…
      </p>
    ) : (
      <div className="notice notice-error" role="alert">
        <p>The proposal could not be read: {error}</p>
        <button type="button" className="button" onClick={again}>
          Try again
        </button>
      </div>
    );
  }
  return (
    <div className="recipe-proposed" aria-label="The proposal">
      <p className="form-text">
        What alamino proposes now, read from commit <code className="recipe-commit">{short(proposed.commit)}</code>.
      </p>
      <RecipeContents recipe={proposed.recipe} />
    </div>
  );
}

/** A recipe as it is, with nothing to change in it. */
function RecipeContents({ recipe }: { recipe: Recipe }) {
  return (
    <>
      {recipe.folders.length === 0 ? (
        <p className="recipe-empty">No folder has a command.</p>
      ) : (
        <ul className="recipe-folders">
          {recipe.folders.map((folder) => (
            <li key={folder.path} className="recipe-folder">
              <h5 className="recipe-folder-name">
                <FolderName path={folder.path} />
              </h5>
              <FolderSteps folder={folder} />
            </li>
          ))}
        </ul>
      )}
      {recipe.copy.length === 0 ? (
        <p className="recipe-empty">No file is copied from your checkout.</p>
      ) : (
        <ul className="recipe-files">
          {recipe.copy.map((file) => (
            <li key={file} className="recipe-file">
              <code className="recipe-path">{file}</code>
            </li>
          ))}
        </ul>
      )}
    </>
  );
}
