import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import type { Control, Core, Quality as ProjectQuality, Sample, Tools } from "./core";
import { CoreProvider } from "./CoreContext";
import { Quality } from "./Quality";
import { aProject, standIn, type StandIn } from "./test/core";
import { useToolRuns } from "./toolruns";

/** Text from outside, holding markup and what a shell obeys, which the screen shows as typed. */
const marked = '<img src=x onerror="alert(1)"> $(touch /tmp/owned)';

const setUpDone: Control = {
  action: "setup",
  label: "Set up the tools",
  enabled: false,
  reason: "The tools are set up, and nothing is missing.",
};
const noSetup: Control = {
  action: "stop-setup",
  label: "Stop the setup",
  enabled: false,
  reason: "No setup of the tools is running.",
};

function someTools(parts: Partial<Tools> = {}, status: Partial<Tools["status"]> = {}): Tools {
  return {
    python: { path: "/usr/bin/python3", version: "3.12.4" },
    setUpAt: "2026-12-16T09:00:00Z",
    grammars: ["go", "python"],
    folder: "/home/me/.alamino/tools",
    log: "/home/me/.alamino/logs/tools.log",
    status: { state: "ready", label: "Set up", missing: [], use: "", controls: [setUpDone, noSetup], ...status },
    ...parts,
  };
}

/** Tools never set up, on a machine with a Python. */
const notSetUp = someTools(
  { setUpAt: null, grammars: [], log: "" },
  {
    state: "incomplete",
    label: "Not set up",
    missing: ["The Python environment of the tools is not made with the packages they need."],
    controls: [{ action: "setup", label: "Set up the tools", enabled: true, reason: "" }, noSetup],
  },
);

/** Tools this window sets up now. */
const settingUp = someTools(
  { setUpAt: null, grammars: [] },
  {
    state: "incomplete",
    label: "Not set up",
    use: "setting-up",
    missing: ["The grammars of go are not fetched."],
    controls: [
      { action: "setup", label: "Set up the tools", enabled: false, reason: "A setup of the tools is running. One runs at a time." },
      { action: "stop-setup", label: "Stop the setup", enabled: true, reason: "" },
    ],
  },
);

const measure: Control = { action: "measure", label: "Measure", enabled: true, reason: "" };
const noMeasurement: Control = {
  action: "stop-measurement",
  label: "Stop the measurement",
  enabled: false,
  reason: "No measurement of this project is running.",
};

function aQuality(project: string, samples: Sample[] = [], status: Partial<ProjectQuality["status"]> = {}): ProjectQuality {
  return {
    project,
    status: { use: "", measured: "", controls: [measure, noMeasurement], ...status },
    samples,
    log: samples.length > 0 ? "/home/me/.alamino/logs/measure-1.log" : "",
  };
}

/** The quality of the shop while this window measures it. */
function measuring(samples: Sample[] = []): ProjectQuality {
  return aQuality("shop", samples, {
    use: "measuring",
    measured: "shop",
    controls: [
      { ...measure, enabled: false, reason: "A measurement of this project is running. One setup or measurement runs at a time." },
      { ...noMeasurement, enabled: true, reason: "" },
    ],
  });
}

/** A sample where every tool passed, with what is behind each score. */
function aSample(id: number, commit: string, parts: Partial<Sample["scores"]> = {}, tools = "tools-1"): Sample {
  return {
    id,
    commit,
    measuredAt: "2026-12-16T10:00:00Z",
    tools,
    scores: {
      functions: 40,
      crapWorst: 30,
      crapAbove: 3,
      duplicates: 2,
      mutation: { killed: 8, survived: 2, uncovered: 1 },
      coverage: 0.625,
      covered: { covered: 50, total: 80 },
      ...parts,
    },
    testsPassed: 2,
    testsFailed: 0,
    detail: {
      files: 12,
      mutated: ["internal/core/measure.go"],
      uncovered: 1,
      covered: { covered: 50, total: 80 },
      worst: [{ namespace: "internal/core/measure.go", name: marked, complexity: 12, coverage: 50, crap: 30 }],
      duplicates: [
        {
          score: 0.91,
          language: "go",
          left: { file: "internal/core/check.go", start: 10, end: 30 },
          right: { file: `${marked}.go`, start: 4, end: 22 },
        },
      ],
      survivors: [
        { source: "internal/core/measure.go", namespace: "core", id: "defn/MeasureQuality", line: 42, killed: 8, survived: 2, uncovered: 1 },
      ],
      commands: [
        { folder: ".", step: "test", command: "go test ./...", outcome: "passed", exitCode: 0, millis: 12000, note: "" },
      ],
      tools: [
        { tool: "crapper", outcome: "passed", exitCode: 0, millis: 4000, note: "" },
        { tool: "dryer", outcome: "passed", exitCode: 0, millis: 2000, note: "" },
        { tool: "mutator", outcome: "passed", exitCode: 3, millis: 9000, note: "" },
      ],
    },
  };
}

function Screen({ project, onRecipe }: { project: string; onRecipe: (project: string) => void }) {
  const runs = useToolRuns();
  return (
    <Quality project={project} onProject={vi.fn()} onAddProject={vi.fn()} onRecipe={onRecipe} runs={runs} />
  );
}

function show(parts: Partial<Core>, project = "shop", onRecipe = vi.fn()): StandIn {
  const stand = standIn({
    projects: () => Promise.resolve([aProject("shop")]),
    tools: () => Promise.resolve(someTools()),
    quality: (name) => Promise.resolve(aQuality(name)),
    ...parts,
  });
  render(
    <CoreProvider core={stand.core}>
      <Screen project={project} onRecipe={onRecipe} />
    </CoreProvider>,
  );
  return stand;
}

describe("The tools", () => {
  it("say where they stand: the Python, the grammars, when they were set up and where they are", async () => {
    show({});

    const tools = await screen.findByRole("region", { name: "The quality tools" });
    expect(within(tools).getByText("Set up")).toBeTruthy();
    expect(within(tools).getByText("/usr/bin/python3")).toBeTruthy();
    expect(within(tools).getByText("go, python")).toBeTruthy();
    expect(within(tools).getByText("/home/me/.alamino/tools")).toBeTruthy();
    expect(within(tools).getByText("The tools are set up, and nothing is missing.")).toBeTruthy();
    expect(within(tools).getByText("/home/me/.alamino/logs/tools.log")).toBeTruthy();
  });

  it("say what is missing, and set up only once the person read what a setup does", async () => {
    let tools = notSetUp;
    const setUpTools = vi.fn(() => Promise.resolve(someTools()));
    const stand = show({
      tools: () => Promise.resolve(tools),
      toolsNotice: () => Promise.resolve(["It installs two packages from PyPI.", "It fetches the grammars."]),
      setUpTools,
    });

    const region = await screen.findByRole("region", { name: "The quality tools" });
    expect(within(region).getByText("The Python environment of the tools is not made with the packages they need.")).toBeTruthy();
    fireEvent.click(within(region).getByRole("button", { name: "Set up the tools" }));
    const confirm = await screen.findByRole("group", { name: "Before the setup runs" });
    expect(within(confirm).getByText("It installs two packages from PyPI.")).toBeTruthy();
    expect(setUpTools).not.toHaveBeenCalled();

    fireEvent.click(within(confirm).getByRole("button", { name: "Set up now" }));
    expect(setUpTools).toHaveBeenCalledTimes(1);
    tools = settingUp;
    act(() => {
      stand.setupStep({ kind: "started", log: "/home/me/.alamino/logs/tools.log", index: 0, step: null, error: "" });
      stand.setupStep({ kind: "ran", log: "", index: 0, step: { name: "make the Python environment", done: false, millis: 0 }, error: "" });
      stand.setupStep({ kind: "running", log: "", index: 1, step: { name: "install the pinned packages", done: false, millis: 0 }, error: "" });
    });

    const progress = await screen.findByRole("group", { name: "The setup that runs now" });
    expect(within(progress).getByText("make the Python environment")).toBeTruthy();
    expect(within(progress).getByText("there")).toBeTruthy();
    expect(within(progress).getByText("install the pinned packages")).toBeTruthy();
    expect(within(progress).getByText("running")).toBeTruthy();
    expect(within(progress).getByText("/home/me/.alamino/logs/tools.log")).toBeTruthy();
    expect(screen.queryByRole("group", { name: "Before the setup runs" })).toBeNull();
  });

  it("stop the setup this window runs, and say why it did not end", async () => {
    let tools = settingUp;
    const stopSetup = vi.fn(() => {
      tools = notSetUp;
      return Promise.resolve(notSetUp);
    });
    const stand = show({ tools: () => Promise.resolve(tools), stopSetup });
    act(() => {
      stand.setupStep({ kind: "started", log: "/logs/tools.log", index: 0, step: null, error: "" });
    });

    fireEvent.click(await screen.findByRole("button", { name: "Stop the setup" }));
    expect(stopSetup).toHaveBeenCalledTimes(1);
    act(() => {
      stand.setupStep({
        kind: "ended",
        log: "",
        index: 0,
        step: null,
        error: "the setup of the tools was stopped: what it finished is kept, and the next setup does the rest",
      });
    });
    const ended = await screen.findByRole("group", { name: "The setup that did not end" });
    expect(
      within(ended).getByText("The setup of the tools was stopped: what it finished is kept, and the next setup does the rest."),
    ).toBeTruthy();
  });

  it("say no Python was found, and offer no setup", async () => {
    show({
      tools: () =>
        Promise.resolve(
          someTools(
            { python: null, setUpAt: null, grammars: [], log: "" },
            {
              state: "no-python",
              label: "No Python",
              missing: ["Python 3.11 or later was not found: install it, then set up the tools."],
              controls: [
                { action: "setup", label: "Set up the tools", enabled: false, reason: "Python 3.11 or later was not found: install it first." },
                noSetup,
              ],
            },
          ),
        ),
    });

    const region = await screen.findByRole("region", { name: "The quality tools" });
    expect(within(region).getByText("None that the tools run on")).toBeTruthy();
    expect(within(region).getByText("Python 3.11 or later was not found: install it first.")).toBeTruthy();
    fireEvent.click(within(region).getByRole("button", { name: "Set up the tools" }));
    expect(screen.queryByRole("group", { name: "Before the setup runs" })).toBeNull();
  });
});

describe("The quality of a project", () => {
  it("measures, with each command and run of a tool as it starts and ends", async () => {
    let quality = aQuality("shop");
    const measureQuality = vi.fn(() => new Promise<Sample>(() => undefined));
    const stand = show({ quality: () => Promise.resolve(quality), measureQuality });

    fireEvent.click(await screen.findByRole("button", { name: "Measure" }));
    expect(measureQuality).toHaveBeenCalledWith("shop");
    quality = measuring();
    act(() => {
      stand.measureStep({ project: "shop", kind: "started", commit: "c0ffee0123456789", log: "/logs/measure-1.log", index: 0, command: null, tool: null, error: "" });
      stand.measureStep({
        project: "shop",
        kind: "ran",
        commit: "",
        log: "",
        index: 0,
        command: { folder: ".", step: "test", command: marked, outcome: "passed", exitCode: 0, millis: 1500, note: "" },
        tool: null,
        error: "",
      });
      stand.measureStep({
        project: "shop",
        kind: "running",
        commit: "",
        log: "",
        index: 1,
        command: null,
        tool: { tool: "crapper", outcome: "running", exitCode: 0, millis: 0, note: "" },
        error: "",
      });
    });

    const progress = await screen.findByRole("group", { name: "The measurement that runs now" });
    expect(within(progress).getByText("c0ffee012345")).toBeTruthy();
    expect(within(progress).getByText(marked)).toBeTruthy();
    expect(within(progress).getByText("crapper")).toBeTruthy();
    expect(within(progress).getByText("running")).toBeTruthy();
    expect(within(progress).getByText("/logs/measure-1.log")).toBeTruthy();
    expect(progress.querySelector("img")).toBeNull();
    expect(screen.getByText("Measuring now")).toBeTruthy();
  });

  it("stops the measurement this window runs, and says it kept nothing", async () => {
    let quality = measuring();
    const stopMeasurement = vi.fn(() => {
      quality = aQuality("shop");
      return Promise.resolve(quality);
    });
    const stand = show({ quality: () => Promise.resolve(quality), stopMeasurement });
    act(() => {
      stand.measureStep({ project: "shop", kind: "started", commit: "c0ffee", log: "/logs/measure-1.log", index: 0, command: null, tool: null, error: "" });
    });

    fireEvent.click(await screen.findByRole("button", { name: "Stop the measurement" }));
    expect(stopMeasurement).toHaveBeenCalledWith("shop");
    act(() => {
      stand.measureStep({
        project: "shop",
        kind: "ended",
        commit: "",
        log: "",
        index: 0,
        command: null,
        tool: null,
        error: "the measurement of shop was stopped, and nothing of it is kept",
      });
    });
    const ended = await screen.findByRole("group", { name: "The measurement that kept nothing" });
    expect(within(ended).getByText("The measurement of shop was stopped, and nothing of it is kept.")).toBeTruthy();
  });

  it("says why it cannot be measured, and sends nothing", async () => {
    const measureQuality = vi.fn(() => Promise.resolve(aSample(1, "c0ffee")));
    show({
      quality: () =>
        Promise.resolve(
          aQuality("shop", [], {
            controls: [
              {
                ...measure,
                enabled: false,
                reason: "The recipe of this project is not confirmed. A measurement runs its commands first, so you read them and confirm them.",
              },
              noMeasurement,
            ],
          }),
        ),
      measureQuality,
    });

    fireEvent.click(await screen.findByRole("button", { name: "Measure" }));
    expect(
      screen.getByText(
        "The recipe of this project is not confirmed. A measurement runs its commands first, so you read them and confirm them.",
      ),
    ).toBeTruthy();
    expect(measureQuality).not.toHaveBeenCalled();
  });

  it("goes to the recipe a measurement runs", async () => {
    const onRecipe = vi.fn();
    show({}, "shop", onRecipe);

    fireEvent.click(await screen.findByRole("button", { name: "recipe of shop" }));
    expect(onRecipe).toHaveBeenCalledWith("shop");
  });

  it("shows the scores of the last measurement and what is behind them, as text", async () => {
    show({ quality: () => Promise.resolve(aQuality("shop", [aSample(1, "c0ffee0123456789")])) });

    const last = await screen.findByRole("region", { name: "Last measurement" });
    const scores = within(last).getByRole("list", { name: "The scores" });
    expect(within(scores).getByText("30.0")).toBeTruthy();
    expect(within(scores).getByText("3 of 40 functions above 10.")).toBeTruthy();
    expect(within(scores).getByText("2 of 10")).toBeTruthy();
    expect(within(scores).getByText("8 killed, 1 place no test runs, in 1 file.")).toBeTruthy();
    expect(within(scores).getByText("62.5%")).toBeTruthy();
    expect(within(scores).getByText("2 of 2")).toBeTruthy();
    // Text from outside is shown as typed, and none of it becomes markup.
    expect(within(last).getByText(marked)).toBeTruthy();
    expect(within(last).getByText(`${marked}.go:4-22`)).toBeTruthy();
    expect(within(last).getByText("internal/core/measure.go:42")).toBeTruthy();
    expect(within(last).getByText("go test ./...")).toBeTruthy();
    expect(within(last).getByText("mutator")).toBeTruthy();
    expect(within(last).getByText("/home/me/.alamino/logs/measure-1.log")).toBeTruthy();
    expect(last.querySelector("img")).toBeNull();
  });

  it("says a score was not taken, and why, and never shows it as a zero", async () => {
    const sample = aSample(1, "c0ffee", { functions: null, crapWorst: null, crapAbove: null, mutation: null, coverage: null });
    sample.detail.tools = [
      { tool: "crapper", outcome: "failed", exitCode: 1, millis: 400, note: "" },
      { tool: "dryer", outcome: "passed", exitCode: 0, millis: 300, note: "" },
      { tool: "mutator", outcome: "failed", exitCode: 1, millis: 200, note: "" },
    ];
    show({ quality: () => Promise.resolve(aQuality("shop", [sample])) });

    const scores = await screen.findByRole("list", { name: "The scores" });
    expect(within(scores).getAllByText("not taken")).toHaveLength(2);
    expect(within(scores).getByText("crapper did not pass, and what it printed is in the log.")).toBeTruthy();
    expect(within(scores).getByText("mutator did not pass on 1 file, and what it printed is in the log.")).toBeTruthy();
    expect(within(scores).getByText("no report")).toBeTruthy();
    expect(within(scores).queryByText("0")).toBeNull();
  });

  it("shows each commit across time, and a change only against the same tools", async () => {
    const samples = [
      aSample(3, "cccccccccccc0000", { crapWorst: 25, coverage: 0.65 }),
      aSample(2, "bbbbbbbbbbbb0000", { crapWorst: 30, coverage: 0.6, duplicates: null }),
      aSample(1, "aaaaaaaaaaaa0000", { crapWorst: 40 }, "tools-0"),
    ];
    show({ quality: () => Promise.resolve(aQuality("shop", samples)) });

    const trend = await screen.findByRole("region", { name: "Across commits" });
    const rows = within(trend).getAllByRole("row").slice(1);
    expect(rows).toHaveLength(3);
    const [last, middle, first] = rows as [HTMLElement, HTMLElement, HTMLElement];
    // Lower CRAP is better, more coverage is better.
    expect(within(last).getByText("−5.0").title).toBe("Better than at the commit below");
    expect(within(last).getByText("+5.0 pts").className).toContain("quality-change-better");
    // A score that was not taken is said so, and nothing is compared with it.
    expect(within(middle).getByText("not taken")).toBeTruthy();
    expect(within(last).queryByText("+2")).toBeNull();
    // Samples of other tools are not compared.
    expect(within(middle).getByText("Other tools than below, so not compared")).toBeTruthy();
    expect(within(middle).queryByTitle("Better than at the commit below")).toBeNull();
    expect(within(middle).queryByTitle("Worse than at the commit below")).toBeNull();
    expect(within(first).queryByTitle(/than at the commit below/)).toBeNull();
  });
});

describe("Every project", () => {
  it("lists the last scores of each, and what was not measured", async () => {
    const onProject = vi.fn();
    const stand = standIn({
      projects: () => Promise.resolve([aProject("shop"), aProject("web", { id: 2 })]),
      tools: () => Promise.resolve(someTools()),
      quality: (name) =>
        Promise.resolve(name === "shop" ? aQuality("shop", [aSample(1, "c0ffee", { duplicates: null })]) : aQuality(name)),
    });
    function Listed() {
      const runs = useToolRuns();
      return <Quality project="" onProject={onProject} onAddProject={vi.fn()} onRecipe={vi.fn()} runs={runs} />;
    }
    render(
      <CoreProvider core={stand.core}>
        <Listed />
      </CoreProvider>,
    );

    const list = await screen.findByRole("region", { name: "The last scores of each project" });
    expect(await within(list).findByRole("cell", { name: "Not measured" })).toBeTruthy();
    expect(await within(list).findByRole("cell", { name: "30.0" })).toBeTruthy();
    expect(within(list).getByRole("cell", { name: "not taken" })).toBeTruthy();
    fireEvent.click(within(list).getByRole("button", { name: "web" }));
    expect(onProject).toHaveBeenCalledWith("web");
  });
});
