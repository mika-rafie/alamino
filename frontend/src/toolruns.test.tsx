import { act, renderHook } from "@testing-library/react";
import type { ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";

import type { Core, MeasureStep, Sample, SetupStep, Tools } from "./core";
import { CoreProvider } from "./CoreContext";
import { never, standIn } from "./test/core";
import { useToolRuns } from "./toolruns";

function aSetupStep(kind: SetupStep["kind"], parts: Partial<SetupStep> = {}): SetupStep {
  return { kind, log: "", index: 0, step: null, error: "", ...parts };
}

function aMeasureStep(kind: MeasureStep["kind"], parts: Partial<MeasureStep> = {}): MeasureStep {
  return { project: "shop", kind, commit: "", log: "", index: 0, command: null, tool: null, error: "", ...parts };
}

function follow(parts: Partial<Core> = {}) {
  const stand = standIn(parts);
  const wrapper = ({ children }: { children: ReactNode }) => <CoreProvider core={stand.core}>{children}</CoreProvider>;
  return { stand, hook: renderHook(() => useToolRuns(), { wrapper }) };
}

describe("useToolRuns", () => {
  it("follows a setup, a step at its place, until it ends", () => {
    const { stand, hook } = follow();

    act(() => {
      stand.setupStep(aSetupStep("started", { log: "/logs/tools.log" }));
      stand.setupStep(aSetupStep("running", { step: { name: "install the pinned packages", done: false, millis: 0 } }));
    });
    expect(hook.result.current.setup).toEqual({
      log: "/logs/tools.log",
      steps: [{ step: { name: "install the pinned packages", done: false, millis: 0 }, running: true }],
      ended: false,
      error: "",
    });

    act(() => {
      stand.setupStep(aSetupStep("ran", { step: { name: "install the pinned packages", done: true, millis: 900 } }));
      stand.setupStep(aSetupStep("ended", { error: "stopped" }));
    });
    expect(hook.result.current.setup?.steps).toEqual([
      { step: { name: "install the pinned packages", done: true, millis: 900 }, running: false },
    ]);
    expect(hook.result.current.setup?.ended).toBe(true);
    expect(hook.result.current.setup?.error).toBe("stopped");
  });

  it("follows each measurement by its project, the commands then the runs of the tools", () => {
    const { stand, hook } = follow();
    const test = { folder: ".", step: "test" as const, command: "go test ./...", outcome: "passed" as const, exitCode: 0, millis: 5, note: "" };
    const crapper = { tool: "crapper", outcome: "running" as const, exitCode: 0, millis: 0, note: "" };

    act(() => {
      stand.measureStep(aMeasureStep("started", { commit: "c0ffee", log: "/logs/measure-1.log" }));
      stand.measureStep(aMeasureStep("ran", { command: test }));
      stand.measureStep(aMeasureStep("running", { index: 1, tool: crapper }));
      stand.measureStep(aMeasureStep("started", { project: "blog", commit: "beef" }));
    });
    expect(hook.result.current.measures["shop"]).toEqual({
      commit: "c0ffee",
      log: "/logs/measure-1.log",
      ran: [
        { command: test, tool: null },
        { command: null, tool: crapper },
      ],
      ended: false,
      error: "",
    });
    expect(hook.result.current.measures["blog"]?.commit).toBe("beef");

    act(() => {
      stand.measureStep(aMeasureStep("ended", { error: "stopped" }));
    });
    expect(hook.result.current.measures["shop"]?.ended).toBe(true);
    expect(hook.result.current.measures["shop"]?.error).toBe("stopped");
  });

  it("answers a start once the setup or the measurement started, before it ends", async () => {
    const setUpTools = vi.fn<Core["setUpTools"]>(() => never<Tools>());
    const measureQuality = vi.fn<Core["measureQuality"]>(() => never<Sample>());
    const { stand, hook } = follow({ setUpTools, measureQuality });

    const answered: string[] = [];
    const settingUp = hook.result.current.setUp().then(() => {
      answered.push("setup");
    });
    const measuring = hook.result.current.measure("shop").then(() => {
      answered.push("measure");
    });
    expect(setUpTools).toHaveBeenCalledTimes(1);
    expect(measureQuality).toHaveBeenCalledWith("shop");
    await Promise.resolve();
    expect(answered).toEqual([]);

    act(() => {
      stand.setupStep(aSetupStep("started"));
      stand.measureStep(aMeasureStep("started", { commit: "c0ffee" }));
    });
    await settingUp;
    await measuring;
    expect(answered.sort()).toEqual(["measure", "setup"]);
  });

  it("fails a start with why it was refused", async () => {
    const { hook } = follow({
      setUpTools: () => Promise.reject(new Error("The tools are set up, and nothing is missing.")),
      measureQuality: () => Promise.reject(new Error("No part of this project is written in a language the quality tools read.")),
    });

    await expect(hook.result.current.setUp()).rejects.toThrow("The tools are set up, and nothing is missing.");
    await expect(hook.result.current.measure("shop")).rejects.toThrow("No part of this project");
    expect(hook.result.current.setup).toBeUndefined();
    expect(hook.result.current.measures["shop"]).toBeUndefined();
  });
});
