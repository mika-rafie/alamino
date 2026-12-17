import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { App } from "./App";
import type { About, Core } from "./core";
import { CoreProvider } from "./CoreContext";
import { never, standIn } from "./test/core";

function coreThatAnswers(about: Promise<About>): Core {
  return standIn({ about: () => about }).core;
}

function renderApp(core: Core) {
  return render(
    <CoreProvider core={core}>
      <App />
    </CoreProvider>,
  );
}

describe("App", () => {
  it("shows the build the Go side reports", async () => {
    renderApp(coreThatAnswers(Promise.resolve({ version: "v2.0.0", commit: "abc1234", date: "2026-12-16" })));

    expect(await screen.findByText("Version v2.0.0")).toBeTruthy();
    expect(screen.getByText("commit abc1234")).toBeTruthy();
    expect(screen.getByText("built 2026-12-16")).toBeTruthy();
  });

  it("leaves out what the build does not know", async () => {
    renderApp(coreThatAnswers(Promise.resolve({ version: "dev", commit: "", date: "" })));

    expect(await screen.findByText("Version dev")).toBeTruthy();
    expect(screen.queryByText(/^commit /)).toBeNull();
    expect(screen.queryByText(/^built /)).toBeNull();
  });

  it("says so when the version cannot be read", async () => {
    renderApp(coreThatAnswers(Promise.reject(new Error("the Go side is gone"))));

    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toBe("The version could not be read: the Go side is gone");
  });

  it("shows a version text that holds markup as text", async () => {
    const version = '<img src=x onerror="alert(1)">';
    const { container } = renderApp(coreThatAnswers(Promise.resolve({ version, commit: "", date: "" })));

    expect(await screen.findByText(`Version ${version}`)).toBeTruthy();
    expect(container.querySelector("img")).toBeNull();
  });

  it("links to the source", () => {
    renderApp(coreThatAnswers(never<About>()));

    const link = screen.getByRole("link", { name: "Source" });
    expect(link.getAttribute("href")).toBe("https://github.com/mika-rafie/alamino");
  });

  it("shows the board", async () => {
    renderApp(standIn({ board: () => Promise.resolve({ projects: [] }) }).core);

    expect(await screen.findByRole("heading", { name: "No project yet" })).toBeTruthy();
  });

  it("refuses to work without a core", () => {
    expect(() => render(<App />)).toThrow("useCore is used outside a CoreProvider");
  });
});
