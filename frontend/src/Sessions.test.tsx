import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { useState } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { captureEvery, useCapture } from "./capture";
import type { Capture, Core, Session, SessionList } from "./core";
import { CoreProvider } from "./CoreContext";
import { Sessions } from "./Sessions";
import { aProject, never, standIn } from "./test/core";
import { at } from "./time";

/** A session as the Go side sends it, of shop on cart, an hour before the tests' moment. */
function aSession(id: number, parts: Partial<Session> = {}): Session {
  return {
    id,
    project: "shop",
    agent: "claude",
    sessionId: `s${String(id)}`,
    branch: "cart",
    folder: "/work/shop",
    file: `/home/me/.claude/projects/-work-shop/s${String(id)}.jsonl`,
    startedAt: "2026-12-16T10:00:00Z",
    lastActivity: "2026-12-16T11:00:00Z",
    ...parts,
  };
}

function aCapture(parts: Partial<Capture> = {}): Capture {
  return { since: "2026-12-09T12:00:00Z", found: 27, kept: 14, new: 2, problems: [], ...parts };
}

/** The sessions screen as the app holds it, with the looks of the app. */
function Holder() {
  const [project, setProject] = useState("");
  const capturing = useCapture();
  return <Sessions project={project} onProject={setProject} capturing={capturing} onAddProject={() => undefined} />;
}

function renderSessions(core: Core) {
  return render(
    <CoreProvider core={core}>
      <Holder />
    </CoreProvider>,
  );
}

function listing(sessions: Session[], more = 0): SessionList {
  return { sessions, more };
}

/** The cells of each row of the table of sessions. */
function rows(): string[][] {
  const table = screen.getByRole("table");
  return within(table)
    .getAllByRole("row")
    .slice(1)
    .map((row) => within(row).getAllByRole("cell").map((cell) => cell.textContent));
}

describe("Sessions", () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  it("lists the sessions the Go side stored, the last active first", async () => {
    const sessions = vi.fn(() => Promise.resolve(listing([aSession(2), aSession(1, { branch: "", startedAt: null, file: "" })])));
    renderSessions(
      standIn({
        projects: () => Promise.resolve([aProject("shop")]),
        sessions,
        captureSessions: () => Promise.resolve(aCapture()),
      }).core,
    );

    await screen.findByRole("table");
    expect(rows()).toEqual([
      ["claude", "cart", "2 hours ago", "1 hour ago", "s2.jsonl"],
      ["claude", "No branch", "Not recorded", "1 hour ago", "Not recorded"],
    ]);
    // One project needs no column of its own.
    expect(screen.queryByRole("columnheader", { name: "Project" })).toBeNull();
    expect(screen.getByText("s2.jsonl").getAttribute("title")).toBe("/home/me/.claude/projects/-work-shop/s2.jsonl");
    expect(sessions).toHaveBeenCalledWith("", false);
  });

  it("names the file of a session kept on Windows", async () => {
    renderSessions(
      standIn({
        projects: () => Promise.resolve([aProject("shop")]),
        sessions: () => Promise.resolve(listing([aSession(1, { file: "C:\\Users\\me\\.codex\\sessions\\rollout-1.jsonl" })])),
      }).core,
    );

    expect((await screen.findByText("rollout-1.jsonl")).getAttribute("title")).toBe(
      "C:\\Users\\me\\.codex\\sessions\\rollout-1.jsonl",
    );
  });

  it("names the project of each session when it lists more than one", async () => {
    renderSessions(
      standIn({
        projects: () => Promise.resolve([aProject("shop"), aProject("blog")]),
        sessions: () => Promise.resolve(listing([aSession(1), aSession(2, { project: "blog" })])),
      }).core,
    );

    await screen.findByRole("table");
    expect(screen.getByRole("columnheader", { name: "Project" })).toBeTruthy();
    expect(rows().map((row) => row[0])).toEqual(["shop", "blog"]);
  });

  it("lists the sessions of the project chosen", async () => {
    const sessions = vi.fn((project: string) =>
      Promise.resolve(listing(project === "" ? [aSession(1), aSession(2, { project: "blog" })] : [aSession(2, { project })])),
    );
    renderSessions(standIn({ projects: () => Promise.resolve([aProject("shop"), aProject("blog")]), sessions }).core);
    await screen.findByRole("table");

    fireEvent.change(screen.getByRole("combobox", { name: "Project" }), { target: { value: "blog" } });

    expect(await screen.findByRole("columnheader", { name: "Agent" })).toBeTruthy();
    expect(sessions).toHaveBeenLastCalledWith("blog", false);
    expect(screen.queryByRole("columnheader", { name: "Project" })).toBeNull();
  });

  it("lists the older sessions when asked", async () => {
    const sessions = vi.fn((_project: string, all: boolean) =>
      Promise.resolve(all ? listing([aSession(3), aSession(2), aSession(1)]) : listing([aSession(3)], 2)),
    );
    renderSessions(standIn({ projects: () => Promise.resolve([aProject("shop")]), sessions }).core);

    expect(await screen.findByText(/^2 older sessions not listed\./)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "List every session" }));

    expect(await screen.findByText("s1.jsonl")).toBeTruthy();
    expect(sessions).toHaveBeenLastCalledWith("", true);
    expect(screen.getByRole<HTMLInputElement>("checkbox", { name: "Show older sessions" }).checked).toBe(true);
    expect(screen.queryByText(/older sessions? not listed/)).toBeNull();
  });

  it("says what the last look at the agents found", async () => {
    renderSessions(
      standIn({
        projects: () => Promise.resolve([aProject("shop")]),
        sessions: () => Promise.resolve(listing([aSession(1)])),
        captureSessions: () => Promise.resolve(aCapture()),
      }).core,
    );

    const facts = (await screen.findByText(/^Looked/)).parentElement;
    expect(Array.from(facts?.children ?? [], (fact) => fact.textContent)).toEqual([
      "Looked just now",
      `27 sessions since ${at("2026-12-09T12:00:00Z")}`,
      "14 in a registered project",
      "2 new",
    ]);
    expect(facts?.querySelector("time:not([title])")?.getAttribute("datetime")).toBe("2026-12-09T12:00:00Z");
  });

  it("tells of an agent whose sessions could not be read", async () => {
    renderSessions(
      standIn({
        projects: () => Promise.resolve([aProject("shop")]),
        sessions: () => Promise.resolve(listing([aSession(1)])),
        captureSessions: () =>
          Promise.resolve(aCapture({ problems: [{ agent: "codex", problem: "state_5.sqlite is not a database" }] })),
      }).core,
    );

    expect((await screen.findByRole("alert")).textContent).toBe(
      "The sessions of codex were not read: state_5.sqlite is not a database",
    );
    // The sessions of the others are still listed.
    expect(await screen.findByRole("table")).toBeTruthy();
  });

  it("says why the agents could not be looked at, and looks again when asked", async () => {
    const captureSessions = vi
      .fn<() => Promise<Capture>>()
      .mockRejectedValueOnce(new Error("the database was written by a newer alamino"))
      .mockResolvedValue(aCapture());
    renderSessions(
      standIn({
        projects: () => Promise.resolve([aProject("shop")]),
        sessions: () => Promise.resolve(listing([])),
        captureSessions,
      }).core,
    );

    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toBe(
      "The sessions the agents kept could not be looked at: the database was written by a newer alaminoTry again",
    );
    fireEvent.click(within(alert).getByRole("button", { name: "Try again" }));

    expect(await screen.findByText(/^Looked/)).toBeTruthy();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(captureSessions).toHaveBeenCalledTimes(2);
  });

  it("looks again when asked, and not while a look is under way", async () => {
    let answer: (capture: Capture) => void = () => undefined;
    const captureSessions = vi.fn(
      () =>
        new Promise<Capture>((resolve) => {
          answer = resolve;
        }),
    );
    renderSessions(
      standIn({
        projects: () => Promise.resolve([aProject("shop")]),
        sessions: () => Promise.resolve(listing([])),
        captureSessions,
      }).core,
    );

    const looking = await screen.findByRole("button", { name: "Looking…" });
    expect(looking.getAttribute("aria-disabled")).toBe("true");
    fireEvent.click(looking);
    expect(captureSessions).toHaveBeenCalledTimes(1);

    await act(async () => {
      answer(aCapture());
      await Promise.resolve();
    });
    fireEvent.click(await screen.findByRole("button", { name: "Look again" }));

    expect(captureSessions).toHaveBeenCalledTimes(2);
    expect(screen.getByRole("button", { name: "Looking…" })).toBeTruthy();
  });

  it("looks at the agents again some minutes after the last look ended", async () => {
    vi.useFakeTimers({ toFake: ["Date", "setTimeout", "clearTimeout"], now: new Date("2026-12-16T12:00:00Z") });
    const captureSessions = vi.fn(() => Promise.resolve(aCapture()));
    renderSessions(
      standIn({
        projects: () => Promise.resolve([aProject("shop")]),
        sessions: () => Promise.resolve(listing([])),
        captureSessions,
      }).core,
    );
    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });
    expect(captureSessions).toHaveBeenCalledTimes(1);

    await act(async () => {
      await vi.advanceTimersByTimeAsync(captureEvery - 1000);
    });
    expect(captureSessions).toHaveBeenCalledTimes(1);

    await act(async () => {
      await vi.advanceTimersByTimeAsync(1000);
    });
    expect(captureSessions).toHaveBeenCalledTimes(2);
  });

  it("reads the sessions again when a look stored new ones", async () => {
    let stored = listing([]);
    renderSessions(
      standIn({
        projects: () => Promise.resolve([aProject("shop")]),
        sessions: () => Promise.resolve(stored),
        captureSessions: () => {
          stored = listing([aSession(1)]);
          return Promise.resolve(aCapture({ new: 1 }));
        },
      }).core,
    );

    expect(await screen.findByRole("table")).toBeTruthy();
  });

  it("reads the sessions again when the data changes", async () => {
    let stored = listing([]);
    const side = standIn({
      projects: () => Promise.resolve([aProject("shop")]),
      sessions: () => Promise.resolve(stored),
    });
    renderSessions(side.core);
    expect(await screen.findByText(/^No session is stored yet\./)).toBeTruthy();

    stored = listing([aSession(1)]);
    await act(async () => {
      side.change();
      await Promise.resolve();
    });

    expect(await screen.findByRole("table")).toBeTruthy();
  });

  it("says no agent was seen once a look found nothing", async () => {
    renderSessions(
      standIn({
        projects: () => Promise.resolve([aProject("shop")]),
        sessions: () => Promise.resolve(listing([])),
        captureSessions: () => Promise.resolve(aCapture({ kept: 0, new: 0 })),
      }).core,
    );

    expect(await screen.findByText(/^No agent was seen working in a registered project yet\./)).toBeTruthy();
    expect(screen.getByText(/never what was said\.$/)).toBeTruthy();
  });

  it("shows text from outside as it was typed", async () => {
    const markup = `<img src=x onerror="alert(1)"> $(rm -rf ~) \`id\``;
    const { container } = renderSessions(
      standIn({
        projects: () => Promise.resolve([aProject("shop"), aProject(markup)]),
        sessions: () => Promise.resolve(listing([aSession(1, { project: markup, agent: markup, branch: markup, file: markup })])),
        captureSessions: () => Promise.resolve(aCapture({ problems: [{ agent: markup, problem: markup }] })),
      }).core,
    );

    await screen.findByRole("table");
    expect(rows()[0]?.filter((cell) => cell === markup)).toHaveLength(4);
    expect(await screen.findByText(`The sessions of ${markup} were not read: ${markup}`)).toBeTruthy();
    expect(container.querySelector("img")).toBeNull();
  });

  it("says why the sessions could not be read", async () => {
    renderSessions(
      standIn({
        projects: () => Promise.resolve([aProject("shop")]),
        sessions: () => Promise.reject(new Error("no such project: shop")),
        captureSessions: () => never<Capture>(),
      }).core,
    );

    expect((await screen.findByRole("alert")).textContent).toBe("The sessions could not be read: no such project: shopTry again");
  });
});
