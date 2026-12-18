import { act, renderHook } from "@testing-library/react";
import type { ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";

import { useChecks } from "./check";
import type { CheckedCommand, CheckStep, Core, ProjectRecipe } from "./core";
import { CoreProvider } from "./CoreContext";
import { never, standIn } from "./test/core";

function aStep(kind: CheckStep["kind"], parts: Partial<CheckStep> = {}): CheckStep {
  return { project: "shop", kind, commit: "", log: "", index: 0, command: null, error: "", ...parts };
}

const install: CheckedCommand = {
  folder: "web",
  step: "install",
  command: "pnpm install",
  outcome: "running",
  exitCode: 0,
  millis: 0,
  note: "",
};

function follow(parts: Partial<Core> = {}) {
  const stand = standIn(parts);
  const wrapper = ({ children }: { children: ReactNode }) => <CoreProvider core={stand.core}>{children}</CoreProvider>;
  return { stand, hook: renderHook(() => useChecks(), { wrapper }) };
}

describe("useChecks", () => {
  it("follows each check by its project, a command at its place, until it ends", () => {
    const { stand, hook } = follow();

    act(() => {
      stand.step(aStep("started", { commit: "c0ffee", log: "/logs/check-1.log" }));
      stand.step(aStep("running", { command: install }));
      stand.step(aStep("started", { project: "blog", commit: "beef" }));
    });
    expect(hook.result.current.runs["shop"]).toEqual({
      commit: "c0ffee",
      log: "/logs/check-1.log",
      commands: [install],
      ended: false,
      error: "",
    });
    expect(hook.result.current.runs["blog"]?.commit).toBe("beef");

    act(() => {
      stand.step(aStep("ran", { command: { ...install, outcome: "passed", millis: 900 } }));
      stand.step(aStep("ran", { index: 1, command: { ...install, step: "test", outcome: "skipped" } }));
      stand.step(aStep("ended", { error: "stopped" }));
    });
    expect(hook.result.current.runs["shop"]?.commands.map((c) => `${c.step} ${c.outcome}`)).toEqual([
      "install passed",
      "test skipped",
    ]);
    expect(hook.result.current.runs["shop"]?.ended).toBe(true);
    expect(hook.result.current.runs["shop"]?.error).toBe("stopped");

    // A new check of the project starts from nothing.
    act(() => {
      stand.step(aStep("started", { commit: "d00d" }));
    });
    expect(hook.result.current.runs["shop"]).toEqual({ commit: "d00d", log: "", commands: [], ended: false, error: "" });
  });

  it("answers a start once the check started, before the check ends", async () => {
    const checkRecipe = vi.fn<Core["checkRecipe"]>(() => never<ProjectRecipe>());
    const { stand, hook } = follow({ checkRecipe });

    let answered = false;
    const started = hook.result.current.start("shop").then(() => {
      answered = true;
    });
    expect(checkRecipe).toHaveBeenCalledWith("shop");
    await Promise.resolve();
    expect(answered).toBe(false);

    act(() => {
      stand.step(aStep("started", { commit: "c0ffee" }));
    });
    await started;
    expect(answered).toBe(true);
  });

  it("fails a start with why the check was refused", async () => {
    const { hook } = follow({ checkRecipe: () => Promise.reject(new Error("Check is not possible")) });

    await expect(hook.result.current.start("shop")).rejects.toThrow("Check is not possible");
    expect(hook.result.current.runs["shop"]).toBeUndefined();
  });

  it("stops following when it is gone", () => {
    const { stand, hook } = follow();
    hook.unmount();

    stand.step(aStep("started"));
    expect(hook.result.current.runs["shop"]).toBeUndefined();
  });
});
