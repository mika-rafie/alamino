// What the screens show about the registered projects.

/** What a screen shows in place of itself while no project is registered. */
export function NoProject() {
  return (
    <section className="empty-state" aria-labelledby="no-project-title">
      <h2 id="no-project-title" className="empty-state-title">
        No project yet
      </h2>
      <p className="empty-state-text">
        Register one by running <code className="command">alamino project add</code> inside its checkout. It appears
        here as soon as it is added.
      </p>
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
