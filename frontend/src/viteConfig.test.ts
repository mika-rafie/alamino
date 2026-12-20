import { describe, expect, it } from "vitest";
import config from "../vite.config";

function outDir(mode: string): string | undefined {
  if (typeof config !== "function") throw new Error("vite.config.ts no longer gives its settings by mode");
  const settings = config({ mode, command: "build" });
  if (settings instanceof Promise) throw new Error("vite.config.ts gives its settings later");
  return settings.build?.outDir;
}

describe("vite.config", () => {
  it("builds the page into dist", () => {
    expect(outDir("production")).toBe("dist");
  });

  // The window check's mode empties the folder it builds into, so built by
  // hand with no --outDir it must not land on the page the app embeds.
  it("builds what the window check adds to the page outside dist", () => {
    const folder = outDir("windowcheck");
    expect(folder).toBe("../bin/windowcheck-page");
  });
});
