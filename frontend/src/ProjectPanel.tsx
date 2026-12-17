import { useCallback, useId, useState, type KeyboardEvent, type ReactNode } from "react";

import type { Core, Project, Removed, Survey, TitleConvention, Unit } from "./core";
import { useCore } from "./CoreContext";
import { counted, Moment } from "./Moment";
import { Panel } from "./Panel";
import { useRead } from "./read";
import { useWrite } from "./write";

interface ProjectPanelProps {
  name: string;
  onClose: () => void;
}

/**
 * One project, beside the projects screen: where it comes from, what was read
 * of its repository, and what a person decides about it. It is what alamino
 * project show prints, every change is one alamino project set makes, and it
 * is read again whenever the data changes.
 */
export function ProjectPanel({ name, onClose }: ProjectPanelProps) {
  const [removed, setRemoved] = useState<Removed | null>(null);
  const titleId = useId();

  return (
    <Panel kicker="Project" closeLabel="Close the project" labelledBy={titleId} onClose={onClose}>
      {removed === null ? (
        <ReadProject name={name} titleId={titleId} onRemoved={setRemoved} />
      ) : (
        <RemovedProject removed={removed} titleId={titleId} onClose={onClose} />
      )}
    </Panel>
  );
}

interface ReadProjectProps {
  name: string;
  titleId: string;
  onRemoved: (removed: Removed) => void;
}

/**
 * The project as it is read now. It is not read while it is being removed,
 * because the data changes before the answer comes, and once it is removed
 * this goes.
 */
function ReadProject({ name, titleId, onRemoved }: ReadProjectProps) {
  const read = useCallback((core: Core) => core.project(name), [name]);
  const [removing, setRemoving] = useState(false);
  const { value: project, error, again } = useRead(read, removing);

  if (project !== null) {
    return (
      <ProjectDetails
        project={project}
        titleId={titleId}
        error={error}
        again={again}
        onRemoving={setRemoving}
        onRemoved={onRemoved}
      />
    );
  }
  if (error !== null) {
    return (
      <div className="panel-failed" role="alert">
        <h2 id={titleId} className="panel-title">
          The project could not be read
        </h2>
        <p className="panel-text">{error}</p>
        <button type="button" className="button" onClick={again}>
          Try again
        </button>
      </div>
    );
  }
  return (
    <p id={titleId} className="panel-loading" aria-busy="true">
      Reading the project…
    </p>
  );
}

interface ProjectDetailsProps {
  project: Project;
  titleId: string;
  error: string | null;
  again: () => void;
  /** Says when a removal is sent, and when it was refused. */
  onRemoving: (removing: boolean) => void;
  onRemoved: (removed: Removed) => void;
}

function ProjectDetails({ project, titleId, error, again, onRemoving, onRemoved }: ProjectDetailsProps) {
  return (
    <div className="panel-content">
      {error !== null && (
        <div className="notice notice-error" role="alert">
          <p>The project could not be read again, so it may be out of date: {error}</p>
          <button type="button" className="button" onClick={again}>
            Try again
          </button>
        </div>
      )}
      <h2 id={titleId} className="panel-title">
        {project.name}
      </h2>
      <dl className="facts">
        <div className="fact">
          <dt>Repository</dt>
          <dd>
            {project.repo} on {project.host}
          </dd>
        </div>
        <div className="fact">
          <dt>Origin</dt>
          <dd className="fact-path">{project.origin}</dd>
        </div>
        <div className="fact">
          <dt>Checkout</dt>
          <dd className="fact-path">{project.checkout}</dd>
        </div>
        <div className="fact">
          <dt>Default branch</dt>
          <dd>{project.defaultBranch === "" ? "Not read yet" : project.defaultBranch}</dd>
        </div>
        <div className="fact">
          <dt>Structure</dt>
          <dd>
            {project.survey === null ? (
              "Not read yet"
            ) : (
              <>
                Read <Moment moment={project.surveyedAt} />, at commit{" "}
                <span className="fact-path">{short(project.survey.commit)}</span>
              </>
            )}
          </dd>
        </div>
      </dl>
      <Refresh project={project} />
      <Mission project={project} />
      <Titles project={project} />
      <PlanNames project={project} />
      <Structure survey={project.survey} />
      <Remove project={project} onRemoving={onRemoving} onRemoved={onRemoved} />
    </div>
  );
}

/** The first twelve characters of a commit id, enough to find it, as the command prints it. */
function short(commit: string): string {
  return commit.slice(0, 12);
}

/** Fetches the default branch again and reads its structure, as alamino project refresh does. */
function Refresh({ project }: { project: Project }) {
  const core = useCore();
  const writing = useWrite();

  return (
    <div className="controls">
      <div className="controls-buttons">
        <button
          type="button"
          className="button"
          aria-busy={writing.busy ? true : undefined}
          onClick={() => {
            writing.run(() => core.refreshProject(project.name));
          }}
        >
          {writing.busy ? "Fetching…" : "Refresh"}
        </button>
      </div>
      <p className="controls-reason">
        {writing.busy
          ? `Fetching ${project.defaultBranch === "" ? "the default branch" : project.defaultBranch} from the origin. This lasts as long as the fetch.`
          : "Fetches the default branch from the origin into alamino's clone and reads its structure again."}
      </p>
      {writing.failure !== null && (
        <p className="controls-failure" role="alert">
          {writing.failure}
        </p>
      )}
    </div>
  );
}

interface SectionProps {
  title: string;
  /** Opens the editing of the section, or undefined when it is being edited or cannot be. */
  onEdit?: (() => void) | undefined;
  /** What the edit button says to a screen reader. */
  editLabel?: string;
  children: ReactNode;
}

/** A part of the panel with its title, and the control that edits it. */
function Section({ title, onEdit, editLabel, children }: SectionProps) {
  const titleId = useId();
  return (
    <section className="panel-section" aria-labelledby={titleId}>
      <div className="panel-section-header">
        <h3 id={titleId} className="panel-section-title">
          {title}
        </h3>
        {onEdit !== undefined && (
          <button type="button" className="link-button" aria-label={editLabel} onClick={onEdit}>
            Edit
          </button>
        )}
      </div>
      {children}
    </section>
  );
}

/** Ends an edit on Escape, before the panel hears it and closes. */
function cancelOnEscape(cancel: () => void) {
  return (event: KeyboardEvent) => {
    if (event.key === "Escape") {
      event.preventDefault();
      cancel();
    }
  };
}

interface EditActionsProps {
  busy: boolean;
  onCancel: () => void;
  /** Controls beside Save and Cancel. */
  children?: ReactNode;
}

function EditActions({ busy, onCancel, children }: EditActionsProps) {
  return (
    <div className="edit-actions">
      <button type="submit" className="button button-primary" aria-busy={busy ? true : undefined}>
        {busy ? "Saving…" : "Save"}
      </button>
      {children}
      <button type="button" className="button" onClick={onCancel}>
        Cancel
      </button>
    </div>
  );
}

/** The mission of the project, edited in place, as alamino project set --mission does. */
function Mission({ project }: { project: Project }) {
  const core = useCore();
  const [draft, setDraft] = useState<string | null>(null);
  const writing = useWrite();
  const fieldId = useId();

  const cancel = () => {
    setDraft(null);
    writing.clear();
  };
  const save = (event?: { preventDefault: () => void }) => {
    event?.preventDefault();
    if (draft === null) {
      return;
    }
    writing.run(
      () => core.setProjectMission(project.name, draft),
      () => {
        setDraft(null);
      },
    );
  };

  return (
    <Section
      title="Mission"
      editLabel="Edit the mission"
      onEdit={
        draft === null
          ? () => {
              setDraft(project.mission);
            }
          : undefined
      }
    >
      {draft === null ? (
        project.mission === "" ? (
          <p className="panel-body panel-body-empty">No mission is written for this project.</p>
        ) : (
          <p className="panel-body">{project.mission}</p>
        )
      ) : (
        <form className="edit" noValidate onSubmit={save} onKeyDown={cancelOnEscape(cancel)}>
          <label className="visually-hidden" htmlFor={fieldId}>
            Mission
          </label>
          <textarea
            id={fieldId}
            className="input"
            rows={3}
            placeholder="What the project is for"
            spellCheck
            // The field appears because Edit was pressed, so it takes the focus.
            autoFocus
            value={draft}
            onChange={(event) => {
              setDraft(event.target.value);
            }}
            onKeyDown={(event) => {
              if (event.key === "Enter" && (event.metaKey || event.ctrlKey)) {
                save(event);
              }
            }}
          />
          <EditActions busy={writing.busy} onCancel={cancel} />
          {writing.failure !== null && (
            <p className="form-failure" role="alert">
              {writing.failure}
            </p>
          )}
        </form>
      )}
    </Section>
  );
}

/** The title convention of the project, as alamino project set --title does with its --prefix. */
function Titles({ project }: { project: Project }) {
  const core = useCore();
  const [draft, setDraft] = useState<TitleConvention | null>(null);
  const [typed, setTyped] = useState("");
  const writing = useWrite();
  const choiceName = useId();

  const cancel = () => {
    setDraft(null);
    setTyped("");
    writing.clear();
  };
  const save = (event: { preventDefault: () => void }) => {
    event.preventDefault();
    if (draft === null) {
      return;
    }
    // An area typed and not yet added is meant to be in the list.
    const prefixes = draft.kind === "prefix" ? withTyped(draft.prefixes, typed) : [];
    writing.run(
      () => core.setProjectTitle(project.name, { kind: draft.kind, prefixes }),
      () => {
        setDraft(null);
        setTyped("");
      },
    );
  };

  const prefix = project.title.kind === "prefix";
  return (
    <Section
      title="Pull request titles"
      editLabel="Edit the title convention"
      onEdit={
        draft === null
          ? () => {
              setDraft({ kind: prefix ? "prefix" : "conventional", prefixes: project.title.prefixes });
            }
          : undefined
      }
    >
      {draft === null ? (
        prefix ? (
          <>
            <p>
              An area of the project, then the summary: <code className="command">area: summary</code>
            </p>
            <Chips items={project.title.prefixes} label="Areas" />
          </>
        ) : (
          <p>
            Conventional commits: <code className="command">type(scope): summary</code>
          </p>
        )
      ) : (
        <form className="edit" noValidate onSubmit={save} onKeyDown={cancelOnEscape(cancel)}>
          <fieldset className="choices">
            <legend className="visually-hidden">How a title is written</legend>
            <label className="check">
              <input
                type="radio"
                name={choiceName}
                checked={draft.kind !== "prefix"}
                onChange={() => {
                  setDraft({ ...draft, kind: "conventional" });
                }}
              />
              Conventional commits: <code className="command">type(scope): summary</code>
            </label>
            <label className="check">
              <input
                type="radio"
                name={choiceName}
                checked={draft.kind === "prefix"}
                onChange={() => {
                  setDraft({ ...draft, kind: "prefix" });
                }}
              />
              An area, then the summary: <code className="command">area: summary</code>
            </label>
          </fieldset>
          {draft.kind === "prefix" && (
            <ListEditor
              items={draft.prefixes}
              onItems={(prefixes) => {
                setDraft({ ...draft, prefixes });
              }}
              typed={typed}
              onTyped={setTyped}
              label="Areas"
              itemLabel="area"
              addLabel="Add an area"
              placeholder="An area, such as web"
            />
          )}
          <EditActions busy={writing.busy} onCancel={cancel} />
          {writing.failure !== null && (
            <p className="form-failure" role="alert">
              {writing.failure}
            </p>
          )}
        </form>
      )}
    </Section>
  );
}

/** The names a plan file goes by in the project, as alamino project set --plans and --default-plans do. */
function PlanNames({ project }: { project: Project }) {
  const core = useCore();
  const [draft, setDraft] = useState<string[] | null>(null);
  const [typed, setTyped] = useState("");
  const writing = useWrite();

  const cancel = () => {
    setDraft(null);
    setTyped("");
    writing.clear();
  };
  const store = (patterns: string[]) => {
    writing.run(
      () => core.setProjectPlanPatterns(project.name, patterns),
      () => {
        setDraft(null);
        setTyped("");
      },
    );
  };

  return (
    <Section
      title="Plan files"
      editLabel="Edit the plan file names"
      onEdit={
        draft === null
          ? () => {
              setDraft(project.planPatterns);
            }
          : undefined
      }
    >
      {draft === null ? (
        <>
          <p className="panel-text">A file of the checkout whose name matches one of these is read as a plan.</p>
          <Chips items={project.planPatterns} label="Plan file names" code />
        </>
      ) : (
        <form
          className="edit"
          noValidate
          onSubmit={(event) => {
            event.preventDefault();
            store(withTyped(draft, typed));
          }}
          onKeyDown={cancelOnEscape(cancel)}
        >
          <p className="panel-text">
            A pattern with no slash is matched against the name of a file wherever it is, and one with a slash against
            its path from the top of the checkout. With no pattern, the default names are looked for.
          </p>
          <ListEditor
            items={draft}
            onItems={setDraft}
            typed={typed}
            onTyped={setTyped}
            label="Plan file names"
            itemLabel="pattern"
            addLabel="Add a pattern"
            placeholder="A pattern, such as docs/plans/*.md"
            code
          />
          <EditActions busy={writing.busy} onCancel={cancel}>
            <button
              type="button"
              className="button"
              onClick={() => {
                store([]);
              }}
            >
              Use the default names
            </button>
          </EditActions>
          {writing.failure !== null && (
            <p className="form-failure" role="alert">
              {writing.failure}
            </p>
          )}
        </form>
      )}
    </Section>
  );
}

/** A list with what was typed and not yet added at its end, once. */
function withTyped(items: string[], typed: string): string[] {
  const item = typed.trim();
  return item === "" || items.includes(item) ? items : [...items, item];
}

interface ChipsProps {
  items: string[];
  label: string;
  /** Draws each item as code, such as a pattern. */
  code?: boolean;
}

function Chips({ items, label, code = false }: ChipsProps) {
  return (
    <ul className="chips" aria-label={label}>
      {items.map((item) => (
        <li key={item} className={code ? "chip chip-code" : "chip"}>
          {item}
        </li>
      ))}
    </ul>
  );
}

interface ListEditorProps {
  items: string[];
  onItems: (items: string[]) => void;
  /** What is typed in the field and not yet added. */
  typed: string;
  onTyped: (typed: string) => void;
  label: string;
  /** What one item is called, for the buttons that remove one. */
  itemLabel: string;
  /** What the field that adds one says to a screen reader, such as "Add an area". */
  addLabel: string;
  placeholder: string;
  code?: boolean;
}

/** A list of short texts: each can be removed, and one typed is added with Enter or Add. */
function ListEditor({
  items,
  onItems,
  typed,
  onTyped,
  label,
  itemLabel,
  addLabel,
  placeholder,
  code = false,
}: ListEditorProps) {
  const fieldId = useId();
  const add = () => {
    onItems(withTyped(items, typed));
    onTyped("");
  };

  return (
    <div className="list-editor">
      {items.length > 0 && (
        <ul className="chips" aria-label={label}>
          {items.map((item) => (
            <li key={item} className={code ? "chip chip-code chip-removable" : "chip chip-removable"}>
              <span>{item}</span>
              <button
                type="button"
                className="chip-remove"
                aria-label={`Remove the ${itemLabel} ${item}`}
                onClick={() => {
                  onItems(items.filter((other) => other !== item));
                }}
              >
                <svg viewBox="0 0 16 16" aria-hidden="true" focusable="false">
                  <path d="M5 5l6 6M11 5l-6 6" />
                </svg>
              </button>
            </li>
          ))}
        </ul>
      )}
      <div className="list-editor-add">
        <label className="visually-hidden" htmlFor={fieldId}>
          {addLabel}
        </label>
        <input
          id={fieldId}
          className={code ? "input input-code" : "input"}
          type="text"
          placeholder={placeholder}
          autoComplete="off"
          spellCheck={false}
          value={typed}
          onChange={(event) => {
            onTyped(event.target.value);
          }}
          onKeyDown={(event) => {
            // Enter adds the item here; the form is saved with its button.
            if (event.key === "Enter") {
              event.preventDefault();
              add();
            }
          }}
        />
        <button type="button" className="button" onClick={add}>
          Add
        </button>
      </div>
    </div>
  );
}

/** What was read from the repository, as alamino project show prints it. */
function Structure({ survey }: { survey: Survey | null }) {
  if (survey === null) {
    return (
      <Section title="Structure">
        <p className="panel-body panel-body-empty">
          The repository has not been read yet, or was read by an older alamino. Refresh reads it.
        </p>
      </Section>
    );
  }

  const total = survey.languages.reduce((sum, language) => sum + language.bytes, 0);
  const names = new Map(survey.languages.map((language) => [language.id, language.name]));
  const empty =
    survey.languages.length +
      survey.units.length +
      survey.folders.length +
      survey.workflows.length +
      survey.notes.length ===
    0;

  return (
    <Section title="Structure">
      <p className="panel-text">{counted(survey.files, "file")} read.</p>
      {empty && <p className="panel-body panel-body-empty">Nothing in the repository was found to describe.</p>}
      {survey.languages.length > 0 && (
        <table className="survey-table">
          <caption className="survey-caption">Languages</caption>
          <thead>
            <tr>
              <th scope="col">Language</th>
              <th scope="col" className="survey-number">
                Share
              </th>
              <th scope="col" className="survey-number">
                Files
              </th>
              <th scope="col" className="survey-number">
                Tests
              </th>
            </tr>
          </thead>
          <tbody>
            {survey.languages.map((language) => (
              <tr key={language.id}>
                <th scope="row">{language.name}</th>
                <td className="survey-number number">{share(language.bytes, total)}</td>
                <td className="survey-number number">{language.files}</td>
                <td className="survey-number number">{language.tests}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {survey.units.length > 0 && (
        <div className="survey-group">
          <h4 className="survey-caption">Units</h4>
          <ul className="survey-list">
            {survey.units.map((unit) => (
              <li key={`${unit.path} ${unit.language}`} className="survey-item">
                <span className="fact-path">{unit.path}</span>
                <span className="survey-detail">{unitLine(unit, names.get(unit.language) ?? unit.language)}</span>
                {frameworkLines(unit).map((line) => (
                  <span key={line} className="survey-detail">
                    {line}
                  </span>
                ))}
              </li>
            ))}
          </ul>
        </div>
      )}
      {survey.folders.length > 0 && (
        <div className="survey-group">
          <h4 className="survey-caption">Folders</h4>
          <ul className="survey-list">
            {survey.folders.map((folder) => (
              <li key={folder.name} className="survey-item survey-item-row">
                <span className="fact-path">{folder.name}</span>
                <span className="survey-detail">{counted(folder.files, "file")}</span>
              </li>
            ))}
          </ul>
        </div>
      )}
      {survey.workflows.length > 0 && (
        <div className="survey-group">
          <h4 className="survey-caption">CI workflows</h4>
          <ul className="survey-list">
            {survey.workflows.map((workflow) => (
              <li key={workflow.path} className="survey-item">
                <span className="fact-path">{workflow.path}</span>
                {workflow.name !== "" && <span className="survey-detail">{workflow.name}</span>}
              </li>
            ))}
          </ul>
        </div>
      )}
      {survey.notes.length > 0 && (
        <div className="survey-group">
          <h4 className="survey-caption">Could not be read</h4>
          <ul className="survey-list">
            {survey.notes.map((note) => (
              <li key={note.path} className="survey-item">
                <span className="fact-path">{note.path}</span>
                <span className="survey-detail">{note.problem}</span>
              </li>
            ))}
          </ul>
        </div>
      )}
    </Section>
  );
}

/**
 * A part of a total as a percentage, as the command prints it. A part too
 * small to round to one percent is "<1%", so that it is not read as nothing.
 */
export function share(part: number, total: number): string {
  if (total <= 0 || part <= 0) {
    return "0%";
  }
  const percent = Math.round((part * 100) / total);
  return percent === 0 ? "<1%" : `${String(percent)}%`;
}

/** A unit's language and its counts, such as "Go, 12 source files (3 of the interface), 4 test files". */
function unitLine(unit: Unit, language: string): string {
  let sources = counted(unit.sources, "source file");
  if (unit.interface > 0) {
    sources += ` (${String(unit.interface)} of the interface)`;
  }
  return `${language}, ${sources}, ${counted(unit.tests, "test file")}`;
}

/** One line per kind of framework, in the order the survey gives them: "service: FastAPI, Starlette". */
function frameworkLines(unit: Unit): string[] {
  const byKind = new Map<string, string[]>();
  for (const framework of unit.frameworks) {
    byKind.set(framework.kind, [...(byKind.get(framework.kind) ?? []), framework.name]);
  }
  return [...byKind].map(([kind, frameworks]) => `${kind}: ${frameworks.join(", ")}`);
}

interface RemoveProps {
  project: Project;
  onRemoving: (removing: boolean) => void;
  onRemoved: (removed: Removed) => void;
}

/**
 * Removes the project, as alamino project remove does, behind a confirmation.
 * The confirmation counts the open tasks, which go with the project, and the
 * Go side refuses the removal when a task was opened since it was drawn.
 */
function Remove({ project, onRemoving, onRemoved }: RemoveProps) {
  const [asked, setAsked] = useState(false);

  return (
    <Section title="Remove">
      {asked ? (
        <ConfirmRemoval
          project={project}
          onRemoving={onRemoving}
          onRemoved={onRemoved}
          onCancel={() => {
            setAsked(false);
          }}
        />
      ) : (
        <>
          <p className="panel-text">
            alamino forgets the project and deletes its own clone of it and the tasks of it. Your checkout and the
            repository on GitHub are not touched.
          </p>
          <div className="edit-actions">
            <button
              type="button"
              className="button button-danger"
              onClick={() => {
                setAsked(true);
              }}
            >
              Remove the project…
            </button>
          </div>
        </>
      )}
    </Section>
  );
}

interface ConfirmRemovalProps {
  project: Project;
  onRemoving: (removing: boolean) => void;
  onRemoved: (removed: Removed) => void;
  onCancel: () => void;
}

function ConfirmRemoval({ project, onRemoving, onRemoved, onCancel }: ConfirmRemovalProps) {
  const core = useCore();
  const read = useCallback((core: Core) => core.tasks({ project: project.name, closed: false }), [project.name]);
  const writing = useWrite();
  // The count is not read again while the removal is on its way, for the same reason as the project.
  const { value: open, error, again } = useRead(read, writing.busy);

  if (open === null) {
    return error === null ? (
      <p className="list-loading" aria-busy="true">
        Counting its open tasks…
      </p>
    ) : (
      <div className="notice notice-error" role="alert">
        <p>The open tasks of {project.name} could not be counted: {error}</p>
        <button type="button" className="button" onClick={again}>
          Try again
        </button>
      </div>
    );
  }

  const withTasks = open.length > 0;
  return (
    <div className="confirm" role="group" aria-label={`Remove ${project.name}`} onKeyDown={cancelOnEscape(onCancel)}>
      <p className="confirm-text">
        Remove {project.name}? alamino deletes its clone of {project.repo} and every task of {project.name}.
        {withTasks && (
          <strong>
            {" "}
            {open.length === 1 ? "1 task is" : `${String(open.length)} tasks are`} still open, and{" "}
            {open.length === 1 ? "it goes" : "they go"} too.
          </strong>
        )}
      </p>
      <p className="panel-text">Your checkout at {project.checkout} is left as it is.</p>
      <div className="edit-actions">
        <button
          type="button"
          className="button button-danger-strong"
          aria-busy={writing.busy ? true : undefined}
          onClick={() => {
            onRemoving(true);
            writing.run(
              () =>
                core.removeProject(project.name, withTasks).catch((error: unknown) => {
                  onRemoving(false);
                  throw error;
                }),
              onRemoved,
            );
          }}
        >
          {writing.busy ? "Removing…" : withTasks ? `Remove it and its ${counted(open.length, "open task")}` : "Remove it"}
        </button>
        <button type="button" className="button" onClick={onCancel}>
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

interface RemovedProjectProps {
  removed: Removed;
  titleId: string;
  onClose: () => void;
}

/** What the panel shows once its project was removed, as the command prints it. */
function RemovedProject({ removed, titleId, onClose }: RemovedProjectProps) {
  return (
    <div className="panel-failed" role="status">
      <h2 id={titleId} className="panel-title">
        {removed.project.name} was removed
      </h2>
      <p className="panel-text">
        {removed.tasks > 0 ? `Its ${counted(removed.tasks, "task")} went with it. ` : ""}Your checkout at{" "}
        {removed.project.checkout} is as it was.
      </p>
      <button type="button" className="button" onClick={onClose}>
        Close
      </button>
    </div>
  );
}
