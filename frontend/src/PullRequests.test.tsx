// The pull requests screen: the cards, the pull request of one as the Go
// side gives it, and Open, Send back, Update from base, Stop and Approve.
// What GitHub says is text from outside, and so is the comment of a send
// back, so the title, the description, the files, the checks and the comment
// are shown as text, and an address opens only through the Go side.
import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { useState } from "react";
import { describe, expect, it, vi } from "vitest";

import type { Board, Control, Core, OpenStep, PullRequest, Sample, SentBack, Task, Update } from "./core";
import { CoreProvider } from "./CoreContext";
import { useOpenings } from "./opens";
import { PullRequests } from "./PullRequests";
import { aProject, never, standIn, type StandIn } from "./test/core";

/** A description as an agent could write it: markup, a script and a command, in Markdown. */
const hostileBody =
  '# What it does\n\n<img src=x onerror="alert(1)"> Adds the **total**.\n\n<script>alert(2)</script>\n\n$(touch /tmp/owned)';

/** A title as an agent could write it. */
const hostileTitle = 'Show the <b>total</b> <img src=x onerror="alert(3)">';

const sample: Sample = {
  id: 9,
  commit: "c0ffee0123456789abcd",
  measuredAt: "2026-12-16T10:00:00Z",
  tools: "tools-1",
  scores: {
    functions: null,
    crapWorst: null,
    crapAbove: null,
    duplicates: null,
    mutation: null,
    coverage: null,
    covered: { covered: 0, total: 0 },
  },
  testsPassed: 1,
  testsFailed: 0,
  detail: {
    files: 0,
    mutated: [],
    uncovered: 0,
    covered: { covered: 0, total: 0 },
    worst: [],
    duplicates: [],
    survivors: [],
    commands: [
      { folder: ".", step: "test", command: "go test ./...", outcome: "passed", exitCode: 0, millis: 1200, note: "" },
    ],
    tools: [],
  },
};

const openControl = (enabled: boolean, reason = ""): Control => ({
  action: "open-pr",
  label: "Open the pull request",
  enabled,
  reason,
});
const approveControl = (enabled: boolean, reason = ""): Control => ({
  action: "approve",
  label: "Approve",
  enabled,
  reason,
});
const stopControl = (enabled: boolean): Control => ({
  action: "stop-open",
  label: "Stop opening",
  enabled,
  reason: enabled ? "" : "This program is not opening the pull request of this card.",
});

/** The pull request of task 5, open on GitHub and waiting for the person's approval. */
function anOpenPullRequest(parts: Partial<PullRequest> = {}): PullRequest {
  return {
    task: 5,
    project: "shop",
    repo: "acme/shop",
    branch: "alamino/5-show-the-total",
    number: 12,
    url: "https://github.com/acme/shop/pull/12",
    base: "main",
    openedAt: "2026-12-16T10:00:00Z",
    shown: "c0ffee0123456789abcd",
    testRun: sample,
    subject: "Show the total (#12)",
    mergedAt: null,
    mergeCommit: "",
    closedAt: null,
    github: {
      state: "OPEN",
      title: hostileTitle,
      body: hostileBody,
      head: "c0ffee0123456789abcd",
      mergeable: "MERGEABLE",
      files: ["cart/total.go", "cart/<b>total</b>_test.go"],
      changedFiles: 3,
      checks: [
        {
          name: "test <i>all</i>",
          bucket: "pass",
          state: "SUCCESS",
          link: "https://github.com/acme/shop/actions/runs/1",
          startedAt: null,
          completedAt: null,
        },
      ],
      runs: [],
    },
    status: {
      state: "open",
      label: "In review",
      awaitsApproval: true,
      opening: false,
      fromBase: false,
      controls: [
        openControl(false, "This card has its pull request already: #12."),
        approveControl(true),
        stopControl(false),
      ],
    },
    unfinished: "",
    waits: "",
    ...parts,
  };
}

/** The pull request of task 4, whose card went down its whole pack and which is not opened. */
function anUnopenedPullRequest(parts: Partial<PullRequest["status"]> = {}): PullRequest {
  return {
    ...anOpenPullRequest(),
    task: 4,
    branch: "alamino/4-fix-the-login",
    number: 0,
    url: "",
    openedAt: null,
    shown: "",
    testRun: null,
    subject: "",
    github: null,
    status: {
      state: "",
      label: "No pull request",
      awaitsApproval: false,
      opening: false,
      fromBase: false,
      controls: [openControl(true), approveControl(false, "This card has no pull request."), stopControl(false)],
      ...parts,
    },
  };
}

function aCard(id: number, title: string, label: string): Task {
  return {
    id,
    project: "shop",
    title,
    body: "",
    createdAt: "2026-12-16T09:00:00Z",
    closedAt: null,
    from: null,
    card: null,
    status: { state: "fully-run", label, lane: "done", controls: [], steps: [], waits: [] },
  };
}

function boardWith(cards: Task[]): Board {
  return {
    attention: [],
    projects: [{ name: "shop", repo: "acme/shop", cards, lanes: [], captured: [], capturedMore: 0 }],
  };
}

const board = boardWith([aCard(4, "Fix the login redirect", "Fully run"), aCard(5, "Show the total", "In review")]);

function Screen({ task }: { task: number | null }) {
  const openings = useOpenings();
  const [shown, setShown] = useState(task);
  return (
    <>
      <PullRequests
        project=""
        onProject={() => undefined}
        onAddProject={() => undefined}
        task={shown}
        onTask={setShown}
        openings={openings}
      />
      {/* The tasks the app keeps the last opening of. */}
      <output data-testid="runs">{Object.keys(openings.runs).join(" ")}</output>
    </>
  );
}

function show(parts: Partial<Core>, task: number | null = 5): StandIn {
  const stand = standIn({
    projects: () => Promise.resolve([aProject("shop")]),
    board: () => Promise.resolve(board),
    ...parts,
  });
  render(
    <CoreProvider core={stand.core}>
      <Screen task={task} />
    </CoreProvider>,
  );
  return stand;
}

const sendBackControl = (enabled: boolean, reason = ""): Control => ({
  action: "send-back",
  label: "Send back",
  enabled,
  reason,
});
const updateControl = (enabled: boolean, reason = ""): Control => ({
  action: "update-from-base",
  label: "Update from base",
  enabled,
  reason,
});

/** The pull request of task 5, open and waiting, with every control the status gives it. */
function aReturnablePullRequest(parts: Partial<PullRequest["status"]> = {}): PullRequest {
  const pr = anOpenPullRequest();
  return {
    ...pr,
    status: {
      ...pr.status,
      controls: [
        openControl(false, "This card has its pull request already: #12, and it shows the head of the card's branch."),
        approveControl(true),
        sendBackControl(true),
        updateControl(true),
        stopControl(false),
      ],
      ...parts,
    },
  };
}

const hasIt = "A role of this card has it now: it goes back to its pack only once that role is through.";

/** The pull request of task 5 once its card was sent back, as the Go side records it, with GitHub not asked. */
function sentBackPullRequest(): PullRequest {
  return {
    ...aReturnablePullRequest({
      controls: [
        openControl(false, "The card has not gone down its whole pack: its last role has not handed off yet."),
        approveControl(false, "A role of this card has it again, so what the pull request holds is not settled."),
        sendBackControl(false, hasIt),
        updateControl(false, hasIt),
        stopControl(false),
      ],
    }),
    github: null,
  };
}

/** A comment as a person could write it: markup, a script and a command, on lines. */
const hostileComment = "<b>Keep</b> the old endpoint for a release.\n\n<script>alert(1)</script> $(touch /tmp/owned)";

function aSentBack(parts: Partial<SentBack> = {}): SentBack {
  return { pullRequest: sentBackPullRequest(), undid: "", foundPosted: false, ...parts };
}

describe("Send back", () => {
  it("opens the form of the comment, sends the comment as typed, and says what was done with the comment shown as text", async () => {
    let pr = aReturnablePullRequest();
    const showPullRequest = vi.fn(() => Promise.resolve(pr));
    const sendBack = vi.fn(() => Promise.resolve(aSentBack()));
    show({ showPullRequest, sendBack });

    const controls = await screen.findByRole("group", { name: "What can be done with the pull request of task 5" });
    expect(
      within(controls)
        .getAllByRole("button")
        .map((button) => button.textContent),
    ).toEqual(["Open the pull request", "Approve", "Send back", "Update from base", "Stop opening"]);
    fireEvent.click(within(controls).getByRole("button", { name: "Send back" }));

    const form = await screen.findByRole("form", { name: "Send task 5 back to its pack" });
    expect(form.textContent).toContain("Your comment is posted on pull request #12 of acme/shop");
    const box = within(form).getByRole("textbox", { name: "Your comment" });
    expect(document.activeElement).toBe(box);
    fireEvent.change(box, { target: { value: hostileComment } });
    pr = sentBackPullRequest();
    await act(async () => {
      fireEvent.click(within(form).getByRole("button", { name: "Post the comment and send back" }));
      await Promise.resolve();
    });

    expect(sendBack).toHaveBeenCalledWith(5, hostileComment);
    expect(screen.queryByRole("form", { name: "Send task 5 back to its pack" })).toBeNull();
    const notice = await screen.findByRole("status", { name: "What the send back did" });
    expect(notice.textContent).toContain("Commented on pull request #12 and sent task 5 back to its pack.");
    expect(notice.textContent).toContain(hostileComment);
    expect(notice.querySelector("b, script")).toBeNull();
    // The comment is on GitHub now, which the screen reads again, and the controls follow the status.
    await vi.waitFor(() => {
      expect(showPullRequest).toHaveBeenCalledTimes(2);
    });
    const send = within(controls).getByRole("button", { name: "Send back" });
    expect(send.getAttribute("aria-disabled")).toBe("true");
    expect(screen.getAllByText(hasIt)[0]?.className).toBe("controls-reason");

    fireEvent.click(within(notice).getByRole("button", { name: "Dismiss" }));
    expect(screen.queryByRole("status", { name: "What the send back did" })).toBeNull();
  });

  it("says the comment was found posted by an earlier try, and what was undone first", async () => {
    const undid =
      "An update that stopped had left its merge of abc123 in progress in the worktree of task 5, which nothing recorded, and it was undone.";
    const sendBack = vi.fn(() => Promise.resolve(aSentBack({ foundPosted: true, undid })));
    show({ showPullRequest: () => Promise.resolve(aReturnablePullRequest()), sendBack });

    fireEvent.click(await screen.findByRole("button", { name: "Send back" }));
    const form = await screen.findByRole("form", { name: "Send task 5 back to its pack" });
    fireEvent.change(within(form).getByRole("textbox", { name: "Your comment" }), {
      target: { value: "Keep the old endpoint." },
    });
    await act(async () => {
      fireEvent.click(within(form).getByRole("button", { name: "Post the comment and send back" }));
      await Promise.resolve();
    });

    const notice = await screen.findByRole("status", { name: "What the send back did" });
    expect(notice.textContent).toContain(undid);
    expect(notice.textContent).toContain(
      "Found your comment on pull request #12 already, from an earlier try that gh did not confirm, so it was not posted again, and sent task 5 back to its pack.",
    );
  });

  it("is refused for an empty comment as the Go side refuses it, and keeps the form", async () => {
    const refusal = "the comment is empty: say what the roles are to change";
    const sendBack = vi.fn(() => Promise.reject(new Error(refusal)));
    show({ showPullRequest: () => Promise.resolve(aReturnablePullRequest()), sendBack });

    fireEvent.click(await screen.findByRole("button", { name: "Send back" }));
    const form = await screen.findByRole("form", { name: "Send task 5 back to its pack" });
    fireEvent.change(within(form).getByRole("textbox", { name: "Your comment" }), { target: { value: "  \n\t" } });
    await act(async () => {
      fireEvent.click(within(form).getByRole("button", { name: "Post the comment and send back" }));
      await Promise.resolve();
    });

    expect(sendBack).toHaveBeenCalledWith(5, "  \n\t");
    expect((await within(form).findByRole("alert")).textContent).toBe(refusal);
    expect(screen.queryByRole("status", { name: "What the send back did" })).toBeNull();
  });

  it("sends nothing from the form once Send back is disabled, and says why", async () => {
    let pr = aReturnablePullRequest();
    const sendBack = vi.fn(() => never<SentBack>());
    show({ showPullRequest: () => Promise.resolve(pr), sendBack });

    fireEvent.click(await screen.findByRole("button", { name: "Send back" }));
    const form = await screen.findByRole("form", { name: "Send task 5 back to its pack" });
    const held =
      "The pull request of this card is being opened, brought up to date or approved, or its card sent back or updated from its base, by an alamino program: show it again once that ends.";
    pr = aReturnablePullRequest({
      controls: [
        openControl(false, held),
        approveControl(false, held),
        sendBackControl(false, held),
        updateControl(false, held),
        stopControl(false),
      ],
    });
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Read GitHub again" }));
      await Promise.resolve();
    });

    const post = within(form).getByRole("button", { name: "Post the comment and send back" });
    await vi.waitFor(() => {
      expect(post.getAttribute("aria-disabled")).toBe("true");
    });
    fireEvent.change(within(form).getByRole("textbox", { name: "Your comment" }), { target: { value: "Keep it." } });
    fireEvent.click(post);
    expect(within(form).getByText(held).className).toBe("controls-reason");
    expect(sendBack).not.toHaveBeenCalled();

    fireEvent.click(within(form).getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("form", { name: "Send task 5 back to its pack" })).toBeNull();
  });
});

/** An update as the Go side answers it. */
function anUpdate(parts: Partial<Update> = {}): Update {
  return {
    pullRequest: { ...aReturnablePullRequest(), github: null },
    merged: "beef0123456789abcdef",
    upToDate: false,
    broughtUpToDate: false,
    made: "",
    conflicts: [],
    role: "",
    undid: "",
    ...parts,
  };
}

/** A step of an update of the card of task 5 from its base. */
const updateStep = (told: Partial<OpenStep>): OpenStep => ({
  task: 5,
  fromBase: true,
  kind: "begun",
  commit: "",
  log: "",
  index: 0,
  command: null,
  tool: null,
  branch: "",
  error: "",
  ...told,
});

/** The pull request of task 5 while this window updates its card. */
function updatingPullRequest(): PullRequest {
  const why = "The default branch is being merged into this card, and then its pull request brought up to date.";
  return aReturnablePullRequest({
    opening: true,
    fromBase: true,
    controls: [
      openControl(false, why),
      approveControl(false, why),
      sendBackControl(false, why),
      updateControl(false, why),
      { action: "stop-open", label: "Stop the update", enabled: true, reason: "" },
    ],
  });
}

/** Presses Update from base on the pull request of task 5, and has the update begin. */
async function startTheUpdate(stand: StandIn, now: (pr: PullRequest) => void) {
  const controls = await screen.findByRole("group", { name: "What can be done with the pull request of task 5" });
  fireEvent.click(within(controls).getByRole("button", { name: "Update from base" }));
  now(updatingPullRequest());
  await act(async () => {
    stand.openStep(updateStep({ kind: "begun" }));
    await Promise.resolve();
  });
  return controls;
}

describe("Update from base", () => {
  it("runs the update, says what it does as it goes, and what it merged", async () => {
    let pr = aReturnablePullRequest();
    const showPullRequest = vi.fn(() => Promise.resolve(pr));
    let answer: (done: Update) => void = () => undefined;
    const updateFromBase = vi.fn(
      () =>
        new Promise<Update>((resolve) => {
          answer = resolve;
        }),
    );
    const stand = show({ showPullRequest, updateFromBase });

    const controls = await startTheUpdate(stand, (now) => {
      pr = now;
    });
    expect(updateFromBase).toHaveBeenCalledWith(5);
    // The update began, so the screen reads the status that says so.
    await vi.waitFor(() => {
      expect(showPullRequest).toHaveBeenCalledTimes(2);
    });
    expect(await screen.findByText("Updating from base now")).toBeTruthy();
    const running = await screen.findByRole("group", { name: "The update that runs now" });
    expect(running.textContent).toContain("Fetching main and merging it into the branch of the card…");
    expect(within(controls).getByRole("button", { name: "Stop the update" }).getAttribute("aria-disabled")).toBeNull();

    await act(async () => {
      stand.openStep(
        updateStep({ kind: "started", commit: "facade0123456789", log: "/home/me/.alamino/logs/final.log" }),
      );
      await Promise.resolve();
    });
    expect(running.textContent).toContain("Measuring a fresh working tree of commit facade012345…");
    await act(async () => {
      stand.openStep(updateStep({ kind: "pushing", branch: "alamino/5-show-the-total" }));
      await Promise.resolve();
    });
    expect(running.textContent).toContain(
      "Pushing the branch alamino/5-show-the-total and writing pull request #12 on GitHub again…",
    );

    pr = aReturnablePullRequest();
    await act(async () => {
      stand.openStep(updateStep({ kind: "ended" }));
      answer(anUpdate({ made: "facade0123456789" }));
      await Promise.resolve();
    });
    const said = await screen.findByRole("status", { name: "What the update did" });
    expect(said.textContent).toBe(
      "Merged commit beef01234567 of main into the branch of task 5 as facade012345, and pull request #12 shows it now.Dismiss",
    );
    expect(screen.queryByRole("group", { name: "The update that runs now" })).toBeNull();
    // GitHub shows what was pushed, which the screen reads again.
    await vi.waitFor(() => {
      expect(showPullRequest).toHaveBeenCalledTimes(3);
    });
    expect(screen.getByTestId("runs").textContent).toBe("5");

    fireEvent.click(within(said).getByRole("button", { name: "Dismiss" }));
    expect(screen.queryByRole("status", { name: "What the update did" })).toBeNull();
    expect(screen.getByTestId("runs").textContent).toBe("");
  });

  it.each([
    {
      what: "a conflict given to a role",
      done: anUpdate({ conflicts: ["cart/<b>total</b>.go"], role: "coder" }),
      says: [
        "Merging commit beef01234567 of main into the branch of task 5 conflicts in 1 file:",
        "cart/<b>total</b>.go",
        "The merge is left in the card's worktree for coder, and the card goes down its pack again from there, where the cards run: in this app while it is open, or with alamino card run.",
      ],
    },
    {
      what: "nothing to merge",
      done: anUpdate({ upToDate: true }),
      says: ["The branch of task 5 has commit beef01234567 of main already: nothing was merged."],
    },
    {
      what: "a pull request brought up to date after an earlier update",
      done: anUpdate({ upToDate: true, broughtUpToDate: true }),
      says: [
        "The branch of task 5 had commit beef01234567 of main already, from an earlier update whose pull request was not brought up to date, so nothing was merged, and pull request #12 shows the branch now.",
      ],
    },
  ])("says what it did for $what", async ({ done, says }) => {
    let pr = aReturnablePullRequest();
    const stand = show({ showPullRequest: () => Promise.resolve(pr), updateFromBase: () => Promise.resolve(done) });

    await startTheUpdate(stand, (now) => {
      pr = now;
    });
    pr = aReturnablePullRequest();
    await act(async () => {
      stand.openStep(updateStep({ kind: "ended" }));
      await Promise.resolve();
    });

    const said = await screen.findByRole("status", { name: "What the update did" });
    for (const words of says) {
      expect(said.textContent).toContain(words);
    }
    expect(said.querySelector("b")).toBeNull();
  });

  it("says why an update did not end well, as text, until it is dismissed", async () => {
    let pr = aReturnablePullRequest();
    const stand = show({ showPullRequest: () => Promise.resolve(pr), updateFromBase: () => never<Update>() });

    await startTheUpdate(stand, (now) => {
      pr = now;
    });
    pr = aReturnablePullRequest();
    await act(async () => {
      stand.openStep(
        updateStep({ kind: "started", commit: "facade0123456789", log: "/home/me/.alamino/logs/final.log" }),
      );
      stand.openStep(
        updateStep({
          kind: "ended",
          error:
            "updating task 5 from its base was stopped once the default branch was merged as facade012345, and the pull request was not brought up to date",
        }),
      );
      await Promise.resolve();
    });

    const failed = await screen.findByRole("group", { name: "The update that did not end well" });
    expect(within(failed).getByRole("status").textContent).toBe(
      "Updating task 5 from its base was stopped once the default branch was merged as facade012345, and the pull request was not brought up to date.",
    );
    expect(failed.textContent).toContain("/home/me/.alamino/logs/final.log");
    // The pull request is opened all along, and reading it again keeps what the update said.
    fireEvent.click(screen.getByRole("button", { name: "Read GitHub again" }));
    await act(async () => {
      await Promise.resolve();
    });
    expect(screen.getByRole("group", { name: "The update that did not end well" })).toBe(failed);

    fireEvent.click(within(failed).getByRole("button", { name: "Dismiss" }));
    expect(screen.queryByRole("group", { name: "The update that did not end well" })).toBeNull();
  });

  it("stops the update this window started, with Stop the update", async () => {
    let pr = aReturnablePullRequest();
    const stopOpening = vi.fn(() => Promise.resolve({ ...aReturnablePullRequest(), github: null }));
    const stand = show({
      showPullRequest: () => Promise.resolve(pr),
      updateFromBase: () => never<Update>(),
      stopOpening,
    });

    const controls = await startTheUpdate(stand, (now) => {
      pr = now;
    });
    const stop = await within(controls).findByRole("button", { name: "Stop the update" });
    pr = aReturnablePullRequest();
    await act(async () => {
      fireEvent.click(stop);
      await Promise.resolve();
    });

    expect(stopOpening).toHaveBeenCalledWith(5);
    expect(await within(controls).findByRole("button", { name: "Stop opening" })).toBeTruthy();
  });

  it("says why the Go side refused it", async () => {
    const refusal = "task 5: The worktree of the card holds a change to cart/total.go that no role committed.";
    const updateFromBase = vi.fn(() => Promise.reject(new Error(refusal)));
    show({ showPullRequest: () => Promise.resolve(aReturnablePullRequest()), updateFromBase });

    const controls = await screen.findByRole("group", { name: "What can be done with the pull request of task 5" });
    await act(async () => {
      fireEvent.click(within(controls).getByRole("button", { name: "Update from base" }));
      await Promise.resolve();
    });

    expect((await screen.findByRole("alert")).textContent).toBe(refusal);
    expect(screen.queryByRole("group", { name: "The update that runs now" })).toBeNull();
  });

  it("says what an update did when its answer comes before its first step, after an earlier update ended", async () => {
    let pr = aReturnablePullRequest();
    const answers = [anUpdate({ made: "facade0123456789" }), anUpdate({ upToDate: true })];
    const updateFromBase = vi.fn(() => Promise.resolve(answers[updateFromBase.mock.calls.length - 1] ?? anUpdate()));
    const stand = show({ showPullRequest: () => Promise.resolve(pr), updateFromBase });

    // The first update ends, and what it did stays.
    const controls = await startTheUpdate(stand, (now) => {
      pr = now;
    });
    pr = aReturnablePullRequest();
    await act(async () => {
      stand.openStep(updateStep({ kind: "ended" }));
      await Promise.resolve();
    });
    expect((await screen.findByRole("status", { name: "What the update did" })).textContent).toContain(
      "as facade012345",
    );

    // The second has nothing to merge, and its answer comes before its steps.
    await act(async () => {
      fireEvent.click(within(controls).getByRole("button", { name: "Update from base" }));
      await Promise.resolve();
      await Promise.resolve();
    });
    expect(updateFromBase).toHaveBeenCalledTimes(2);
    await act(async () => {
      stand.openStep(updateStep({ kind: "begun" }));
      stand.openStep(updateStep({ kind: "ended" }));
      await Promise.resolve();
    });

    const said = await screen.findByRole("status", { name: "What the update did" });
    expect(said.textContent).toBe(
      "The branch of task 5 has commit beef01234567 of main already: nothing was merged.Dismiss",
    );
  });
});

describe("Send back and Update from base disabled", () => {
  it("send nothing when pressed, and say why each is disabled", async () => {
    const merging =
      "A merge is in progress in the worktree of the card: it goes back to its pack to be resolved and committed first.";
    const sendBack = vi.fn(() => never<SentBack>());
    const updateFromBase = vi.fn(() => never<Update>());
    show({
      showPullRequest: () =>
        Promise.resolve(
          aReturnablePullRequest({
            controls: [
              openControl(false, "x"),
              approveControl(true),
              sendBackControl(false, hasIt),
              updateControl(false, merging),
              stopControl(false),
            ],
          }),
        ),
      sendBack,
      updateFromBase,
    });

    const controls = await screen.findByRole("group", { name: "What can be done with the pull request of task 5" });
    for (const name of ["Send back", "Update from base"]) {
      const button = within(controls).getByRole("button", { name });
      expect(button.getAttribute("aria-disabled")).toBe("true");
      fireEvent.click(button);
    }
    await act(async () => {
      await Promise.resolve();
    });

    expect(screen.getByText(hasIt).className).toBe("controls-reason");
    expect(screen.getByText(merging).className).toBe("controls-reason");
    expect(sendBack).not.toHaveBeenCalled();
    expect(updateFromBase).not.toHaveBeenCalled();
    expect(screen.queryByRole("form", { name: "Send task 5 back to its pack" })).toBeNull();
  });
});

describe("The list of the cards", () => {
  it("lists the started cards, each opening its pull request", async () => {
    const showPullRequest = vi.fn((task: number) =>
      Promise.resolve(task === 5 ? anOpenPullRequest() : anUnopenedPullRequest()),
    );
    show({ showPullRequest }, null);

    const table = await screen.findByRole("table");
    expect(
      within(table)
        .getAllByRole("row")
        .map((row) => row.textContent),
    ).toEqual(["CardProjectStatus", "#4 Fix the login redirectshopFully run", "#5 Show the totalshopIn review"]);
    expect(showPullRequest).not.toHaveBeenCalled();

    fireEvent.click(within(table).getByRole("button", { name: "Show the total" }));

    expect(await screen.findByRole("article")).toBeTruthy();
    expect(showPullRequest).toHaveBeenCalledWith(5);
    fireEvent.click(screen.getByRole("button", { name: "All the cards" }));
    expect(await screen.findByRole("table")).toBeTruthy();
  });

  it("says when no card is started", async () => {
    show({ board: () => Promise.resolve(boardWith([])) }, null);

    expect(await screen.findByText(/^No card is started\./)).toBeTruthy();
    expect(screen.queryByRole("table")).toBeNull();
  });
});

describe("The pull request of a card", () => {
  it("says it is reading, then why it could not be read, as text, and reads it again", async () => {
    let reads = 0;
    const showPullRequest = vi.fn(() =>
      ++reads === 1
        ? Promise.reject(new Error('gh: <img src=x onerror="alert(1)">'))
        : Promise.resolve(anOpenPullRequest()),
    );
    const { core } = standIn({
      projects: () => Promise.resolve([aProject("shop")]),
      board: () => Promise.resolve(board),
      showPullRequest,
    });
    const { container } = render(
      <CoreProvider core={core}>
        <Screen task={5} />
      </CoreProvider>,
    );

    expect((await screen.findByText("Reading the pull request of task 5…")).getAttribute("aria-busy")).toBe("true");
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain(
      'The pull request of task 5 could not be read: gh: <img src=x onerror="alert(1)">',
    );
    expect(container.querySelector("img")).toBeNull();

    fireEvent.click(within(alert).getByRole("button", { name: "Try again" }));

    expect(await screen.findByRole("article")).toBeTruthy();
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("shows what GitHub said as text: the title, the description, the files and the checks", async () => {
    show({ showPullRequest: () => Promise.resolve(anOpenPullRequest()) });

    const article = await screen.findByRole("article");
    expect(within(article).getByRole("heading", { level: 3 }).textContent).toBe(hostileTitle);
    expect(within(article).getByText("In review")).toBeTruthy();
    expect(within(article).getByText(/the commit alamino showed and tested/)).toBeTruthy();
    expect(within(article).getByText("Yes")).toBeTruthy();

    const description = within(article).getByRole("region", { name: "Description" });
    expect(within(description).getByRole("heading", { name: "What it does" })).toBeTruthy();
    expect(description.textContent).toContain('<img src=x onerror="alert(1)">');
    expect(description.textContent).toContain("<script>alert(2)</script>");
    expect(description.textContent).toContain("$(touch /tmp/owned)");
    expect(article.querySelector("img, script, b, i")).toBeNull();

    const files = within(article).getByRole("region", { name: "Files changed: 3" });
    expect(
      within(files)
        .getAllByRole("listitem")
        .map((item) => item.textContent),
    ).toEqual(["cart/total.go", "cart/<b>total</b>_test.go"]);
    expect(within(files).getByText("1 more file not listed by GitHub.")).toBeTruthy();

    const checks = within(article).getByRole("region", { name: "Checks on the head" });
    expect(within(checks).getAllByRole("row")[1]?.textContent).toBe("Passedtest <i>all</i>");

    const testRun = within(article).getByRole("region", { name: "alamino's test run" });
    expect(testRun.textContent).toContain("Every command of the recipe passed on c0ffee012345");
    expect(within(testRun).getByText("go test ./...")).toBeTruthy();
  });

  it("opens the pull request and a check on GitHub through the Go side, which checks the address", async () => {
    const openExternal = vi.fn(() => Promise.resolve());
    show({ showPullRequest: () => Promise.resolve(anOpenPullRequest()), openExternal });

    const article = await screen.findByRole("article");
    const link = within(article).getByRole("button", { name: "#12 of acme/shop" });
    expect(link.getAttribute("href")).toBeNull();
    fireEvent.click(link);
    fireEvent.click(within(article).getByRole("button", { name: "test <i>all</i>" }));

    expect(openExternal.mock.calls).toEqual([
      ["https://github.com/acme/shop/pull/12"],
      ["https://github.com/acme/shop/actions/runs/1"],
    ]);
  });

  it("offers no address that is not https, and shows it as text", async () => {
    const openExternal = vi.fn(() => Promise.resolve());
    const pr = anOpenPullRequest({ url: "javascript:alert(1)" });
    show({ showPullRequest: () => Promise.resolve(pr), openExternal });

    const article = await screen.findByRole("article");
    expect(within(article).queryByRole("button", { name: "#12 of acme/shop" })).toBeNull();
    expect(within(article).getByText("#12 of acme/shop")).toBeTruthy();
    expect(openExternal).not.toHaveBeenCalled();
  });

  it("asks GitHub when it opens and when asked, and not on a change once the pull request is opened", async () => {
    const showPullRequest = vi.fn(() => Promise.resolve(anOpenPullRequest()));
    const stand = show({ showPullRequest });

    const article = await screen.findByRole("article");
    expect(within(article).getByText(/^As GitHub had it/)).toBeTruthy();
    expect(showPullRequest).toHaveBeenCalledTimes(1);

    act(() => {
      stand.change();
    });
    await act(async () => {
      await Promise.resolve();
    });
    expect(showPullRequest).toHaveBeenCalledTimes(1);

    fireEvent.click(within(article).getByRole("button", { name: "Read GitHub again" }));
    await act(async () => {
      await Promise.resolve();
    });
    expect(showPullRequest).toHaveBeenCalledTimes(2);
  });

  it("reads again on a change while the pull request is not opened, when GitHub is not asked", async () => {
    const showPullRequest = vi.fn(() => Promise.resolve(anUnopenedPullRequest()));
    const stand = show({ showPullRequest }, 4);

    await screen.findByRole("article");
    expect(screen.queryByText(/GitHub/, { selector: ".pull-request-read *" })).toBeNull();
    act(() => {
      stand.change();
    });

    await vi.waitFor(() => {
      expect(showPullRequest).toHaveBeenCalledTimes(2);
    });
  });

  it("says what was left after a merge that worked, as the core says it", async () => {
    const unfinished =
      "Pull request #7 was merged as abc1234, but what follows the merge was not finished: the worktree is busy. Showing the pull request again finishes it.";
    const pr = anOpenPullRequest({ unfinished });
    show({ showPullRequest: () => Promise.resolve(pr) });

    const notice = await screen.findByText(unfinished);
    expect(notice.textContent).toBe(unfinished);
    expect(screen.getByRole("button", { name: "Read it again" })).toBeTruthy();
  });

  it("says why the end of its card waits, with nothing to read again", async () => {
    const waits =
      "Pull request #7 was closed on GitHub, and task 4 stays open while a turn of its card runs in the program that runs the cards: the card ends at the next look at the pull request once the turn ended.";
    const pr = anOpenPullRequest({ waits });
    show({ showPullRequest: () => Promise.resolve(pr) });

    const notice = await screen.findByText(waits);
    expect(notice.closest(".notice-error")).toBeNull();
    expect(screen.queryByRole("button", { name: "Read it again" })).toBeNull();
  });
});

describe("Open", () => {
  it("opens the pull request, shows each step as it is told, and says how it ended", async () => {
    let pr = anUnopenedPullRequest();
    const openPullRequest = vi.fn(() => never<PullRequest>());
    const stand = show({ showPullRequest: () => Promise.resolve(pr), openPullRequest }, 4);

    const controls = await screen.findByRole("group", { name: "What can be done with the pull request of task 4" });
    fireEvent.click(within(controls).getByRole("button", { name: "Open the pull request" }));
    expect(openPullRequest).toHaveBeenCalledWith(4);

    const step = (told: Partial<OpenStep>): OpenStep => ({
      task: 4,
      fromBase: false,
      kind: "started",
      commit: "",
      log: "",
      index: 0,
      command: null,
      tool: null,
      branch: "",
      error: "",
      ...told,
    });
    pr = anUnopenedPullRequest({
      opening: true,
      fromBase: false,
      controls: [
        openControl(false, "The pull request of this card is being opened."),
        approveControl(false, "This card has no pull request."),
        stopControl(true),
      ],
    });
    await act(async () => {
      stand.openStep(step({ kind: "started", commit: "feed0123456789", log: "/home/me/.alamino/logs/open.log" }));
      await Promise.resolve();
    });
    const running = await screen.findByRole("group", { name: "The opening that runs now" });
    expect(running.textContent).toContain("Measuring a fresh working tree of commit feed01234567…");
    expect(running.textContent).toContain("/home/me/.alamino/logs/open.log");
    expect(screen.getByText("Opening now")).toBeTruthy();

    await act(async () => {
      stand.openStep(
        step({
          kind: "ran",
          command: {
            folder: ".",
            step: "test",
            command: "go test ./...",
            outcome: "passed",
            exitCode: 0,
            millis: 900,
            note: "",
          },
        }),
      );
      stand.openStep(step({ kind: "pushing", branch: "alamino/4-fix-the-login" }));
      await Promise.resolve();
    });
    expect(running.textContent).toContain(
      "Pushing the branch alamino/4-fix-the-login and opening the pull request on GitHub…",
    );
    expect(within(running).getByText("go test ./...")).toBeTruthy();

    pr = anUnopenedPullRequest();
    await act(async () => {
      stand.openStep(step({ kind: "ended", error: "gh: <b>refused</b> the pull request" }));
      await Promise.resolve();
    });
    const stopped = await screen.findByRole("group", { name: "The opening that did not open the pull request" });
    expect(within(stopped).getByRole("status").textContent).toBe("Gh: <b>refused</b> the pull request.");
    expect(stopped.querySelector("b")).toBeNull();
  });

  it("follows a retry that measures nothing from its beginning to its end, apart from the try before", async () => {
    let pr = anUnopenedPullRequest();
    const openPullRequest = vi.fn(() => never<PullRequest>());
    const stand = show({ showPullRequest: () => Promise.resolve(pr), openPullRequest }, 4);
    const step = (told: Partial<OpenStep>): OpenStep => ({
      task: 4,
      fromBase: false,
      kind: "begun",
      commit: "",
      log: "",
      index: 0,
      command: null,
      tool: null,
      branch: "",
      error: "",
      ...told,
    });
    const opening = anUnopenedPullRequest({
      opening: true,
      fromBase: false,
      controls: [
        openControl(false, "The pull request of this card is being opened."),
        approveControl(false, "This card has no pull request."),
        stopControl(true),
      ],
    });
    const controls = await screen.findByRole("group", { name: "What can be done with the pull request of task 4" });

    // The first try measures, then gh refuses the pull request.
    fireEvent.click(within(controls).getByRole("button", { name: "Open the pull request" }));
    pr = opening;
    await act(async () => {
      stand.openStep(step({ kind: "begun" }));
      stand.openStep(step({ kind: "started", commit: "feed0123456789", log: "/home/me/.alamino/logs/open.log" }));
      stand.openStep(
        step({
          kind: "ran",
          command: {
            folder: ".",
            step: "test",
            command: "go test ./...",
            outcome: "passed",
            exitCode: 0,
            millis: 9,
            note: "",
          },
        }),
      );
      stand.openStep(step({ kind: "pushing", branch: "alamino/4-fix-the-login" }));
      await Promise.resolve();
    });
    pr = anUnopenedPullRequest();
    await act(async () => {
      stand.openStep(step({ kind: "ended", error: "gh: the first try failed" }));
      await Promise.resolve();
    });
    expect(await screen.findByText("Gh: the first try failed.")).toBeTruthy();

    // The retry takes the run of the first try, so it is told no measurement.
    fireEvent.click(within(controls).getByRole("button", { name: "Open the pull request" }));
    expect(openPullRequest).toHaveBeenCalledTimes(2);
    pr = opening;
    await act(async () => {
      stand.openStep(step({ kind: "begun" }));
      await Promise.resolve();
    });
    const running = await screen.findByRole("group", { name: "The opening that runs now" });
    expect(running.textContent).toContain("Getting the opening ready…");
    expect(within(running).queryByText("go test ./...")).toBeNull();
    expect(await within(controls).findByRole("button", { name: "Stop opening" })).toBeTruthy();
    expect(screen.queryByText("Gh: the first try failed.")).toBeNull();

    await act(async () => {
      stand.openStep(step({ kind: "pushing", branch: "alamino/4-fix-the-login" }));
      await Promise.resolve();
    });
    expect(running.textContent).toContain("Pushing the branch alamino/4-fix-the-login");

    pr = anUnopenedPullRequest();
    await act(async () => {
      stand.openStep(step({ kind: "ended", error: "gh: the retry failed" }));
      await Promise.resolve();
    });
    const stopped = await screen.findByRole("group", { name: "The opening that did not open the pull request" });
    expect(within(stopped).getByRole("status").textContent).toBe("Gh: the retry failed.");
    expect(within(stopped).queryByText("go test ./...")).toBeNull();
  });

  it("says an opening failed only while the pull request is not opened, and forgets it once it is", async () => {
    let pr = anUnopenedPullRequest();
    const stand = show({ showPullRequest: () => Promise.resolve(pr), openPullRequest: () => never<PullRequest>() }, 4);
    const step = (told: Partial<OpenStep>): OpenStep => ({
      task: 4,
      fromBase: false,
      kind: "begun",
      commit: "",
      log: "",
      index: 0,
      command: null,
      tool: null,
      branch: "",
      error: "",
      ...told,
    });
    const controls = await screen.findByRole("group", { name: "What can be done with the pull request of task 4" });
    fireEvent.click(within(controls).getByRole("button", { name: "Open the pull request" }));
    await act(async () => {
      stand.openStep(step({ kind: "begun" }));
      stand.openStep(step({ kind: "ended", error: "opening the pull request of task 4 was stopped" }));
      await Promise.resolve();
    });
    expect(await screen.findByRole("group", { name: "The opening that did not open the pull request" })).toBeTruthy();
    expect(screen.getByTestId("runs").textContent).toBe("4");

    // The command opens it, and a change reads it again.
    pr = { ...anOpenPullRequest(), task: 4, branch: "alamino/4-fix-the-login" };
    await act(async () => {
      stand.change();
      await Promise.resolve();
    });
    expect(await screen.findByText("In review", { selector: ".recipe-state" })).toBeTruthy();
    expect(screen.queryByRole("group", { name: "The opening that did not open the pull request" })).toBeNull();
    expect(screen.getByTestId("runs").textContent).toBe("");
  });

  it("brings an opened pull request up to date, reading it as the opening begins and ends, and keeps why it failed", async () => {
    const outdated = aReturnablePullRequest({
      controls: [
        { action: "open-pr", label: "Update the pull request", enabled: true, reason: "" },
        approveControl(false, "The card's branch is at feed01234567, which the pull request does not show yet."),
        sendBackControl(true),
        updateControl(true),
        stopControl(false),
      ],
    });
    let pr = outdated;
    const showPullRequest = vi.fn(() => Promise.resolve(pr));
    const openPullRequest = vi.fn(() => never<PullRequest>());
    const stand = show({ showPullRequest, openPullRequest });
    const step = (told: Partial<OpenStep>): OpenStep => ({
      task: 5,
      fromBase: false,
      kind: "begun",
      commit: "",
      log: "",
      index: 0,
      command: null,
      tool: null,
      branch: "",
      error: "",
      ...told,
    });

    const controls = await screen.findByRole("group", { name: "What can be done with the pull request of task 5" });
    fireEvent.click(within(controls).getByRole("button", { name: "Update the pull request" }));
    expect(openPullRequest).toHaveBeenCalledWith(5);
    pr = aReturnablePullRequest({
      opening: true,
      controls: [
        openControl(false, "The pull request of this card is being brought up to date."),
        approveControl(false, "The pull request of this card is being brought up to date."),
        sendBackControl(false, "The pull request of this card is being brought up to date."),
        updateControl(false, "The pull request of this card is being brought up to date."),
        stopControl(true),
      ],
    });
    await act(async () => {
      stand.openStep(step({ kind: "begun" }));
      await Promise.resolve();
    });
    expect(await screen.findByText("Bringing up to date now")).toBeTruthy();
    expect(showPullRequest).toHaveBeenCalledTimes(2);
    const running = screen.getByRole("group", { name: "The opening that runs now" });
    expect(running.textContent).toContain("Getting ready to bring the pull request up to date…");
    await act(async () => {
      stand.openStep(step({ kind: "pushing", branch: "alamino/5-show-the-total" }));
      await Promise.resolve();
    });
    expect(running.textContent).toContain(
      "Pushing the branch alamino/5-show-the-total and writing pull request #12 on GitHub again…",
    );

    pr = outdated;
    await act(async () => {
      stand.openStep(step({ kind: "ended", error: "pull request #12 was pushed, and writing its title failed" }));
      await Promise.resolve();
    });
    await vi.waitFor(() => {
      expect(showPullRequest).toHaveBeenCalledTimes(3);
    });
    const failed = await screen.findByRole("group", {
      name: "The bringing of the pull request up to date that did not end well",
    });
    expect(within(failed).getByRole("status").textContent).toBe(
      "Pull request #12 was pushed, and writing its title failed.",
    );
    fireEvent.click(within(failed).getByRole("button", { name: "Dismiss" }));
    expect(screen.getByTestId("runs").textContent).toBe("");
  });

  it("stops the opening this window started, with Stop opening", async () => {
    const opening = anUnopenedPullRequest({
      opening: true,
      fromBase: false,
      controls: [
        openControl(false, "The pull request of this card is being opened."),
        approveControl(false, "x"),
        stopControl(true),
      ],
    });
    const stopOpening = vi.fn(() => Promise.resolve(anUnopenedPullRequest()));
    show({ showPullRequest: () => Promise.resolve(opening), stopOpening }, 4);

    const controls = await screen.findByRole("group", { name: "What can be done with the pull request of task 4" });
    await act(async () => {
      fireEvent.click(within(controls).getByRole("button", { name: "Stop opening" }));
      await Promise.resolve();
    });

    expect(stopOpening).toHaveBeenCalledWith(4);
    expect(await screen.findByText("This program is not opening the pull request of this card.")).toBeTruthy();
  });

  it("sends nothing when a disabled control is pressed, and says why it is disabled", async () => {
    const reason = "The recipe of this project is not confirmed.";
    const openPullRequest = vi.fn(() => never<PullRequest>());
    const stopOpening = vi.fn(() => never<PullRequest>());
    const approvePullRequest = vi.fn(() => never<PullRequest>());
    show(
      {
        showPullRequest: () =>
          Promise.resolve(
            anUnopenedPullRequest({
              controls: [
                openControl(false, reason),
                approveControl(false, "This card has no pull request."),
                stopControl(false),
              ],
            }),
          ),
        openPullRequest,
        stopOpening,
        approvePullRequest,
      },
      4,
    );

    const controls = await screen.findByRole("group", { name: "What can be done with the pull request of task 4" });
    for (const button of within(controls).getAllByRole("button")) {
      expect(button.getAttribute("aria-disabled")).toBe("true");
      fireEvent.click(button);
    }
    await act(async () => {
      await Promise.resolve();
    });

    expect(screen.getByText(reason).className).toBe("controls-reason");
    expect(openPullRequest).not.toHaveBeenCalled();
    expect(stopOpening).not.toHaveBeenCalled();
    expect(approvePullRequest).not.toHaveBeenCalled();
    expect(screen.queryByRole("group", { name: "Before you approve" })).toBeNull();
  });
});

describe("Approve", () => {
  it("names the branch it merges into and the subject as they were shown, and merges that head under that subject", async () => {
    const merged = anOpenPullRequest({
      mergedAt: "2026-12-16T11:00:00Z",
      mergeCommit: "abcdef0123456789",
      status: {
        state: "merged",
        label: "Merged",
        awaitsApproval: false,
        opening: false,
        fromBase: false,
        controls: [openControl(false, "x"), approveControl(false, "This pull request is merged."), stopControl(false)],
      },
    });
    const approvePullRequest = vi.fn(() => Promise.resolve(merged));
    show({ showPullRequest: () => Promise.resolve(anOpenPullRequest()), approvePullRequest });

    const controls = await screen.findByRole("group", { name: "What can be done with the pull request of task 5" });
    fireEvent.click(within(controls).getByRole("button", { name: "Approve" }));

    const confirm = await screen.findByRole("group", { name: "Before you approve" });
    expect(confirm.textContent).toContain("Approve merges pull request #12 of acme/shop into main as one commit");
    expect(within(confirm).getByText("Show the total (#12)")).toBeTruthy();
    expect(confirm.textContent).toContain("c0ffee012345, the commit alamino showed and tested");
    expect(confirm.textContent).toContain("A merge can start a deploy.");

    await act(async () => {
      fireEvent.click(within(confirm).getByRole("button", { name: "Merge into main" }));
      await Promise.resolve();
    });

    expect(approvePullRequest).toHaveBeenCalledWith(5, "c0ffee0123456789abcd", "Show the total (#12)");
    expect(screen.queryByRole("group", { name: "Before you approve" })).toBeNull();
    expect(await screen.findByText("Merged", { selector: ".recipe-state" })).toBeTruthy();
    expect(screen.getByRole("region", { name: "Workflow runs of the merge commit" })).toBeTruthy();
  });

  it("says the pull request changed when GitHub, read again, has another subject, and merges what was read again only once asked", async () => {
    let pr = anOpenPullRequest();
    const approvePullRequest = vi.fn(() => never<PullRequest>());
    show({ showPullRequest: () => Promise.resolve(pr), approvePullRequest });

    const controls = await screen.findByRole("group", { name: "What can be done with the pull request of task 5" });
    fireEvent.click(within(controls).getByRole("button", { name: "Approve" }));
    const confirm = await screen.findByRole("group", { name: "Before you approve" });

    pr = anOpenPullRequest({ subject: "Show the total, renamed (#12)" });
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Read GitHub again" }));
      await Promise.resolve();
    });

    const changed = await within(confirm).findByRole("alert");
    expect(changed.textContent).toContain("The pull request changed while this was open.");
    expect(within(confirm).queryByRole("button", { name: "Merge into main" })).toBeNull();
    expect(within(confirm).getByText("Show the total (#12)")).toBeTruthy();

    fireEvent.click(within(changed).getByRole("button", { name: "I read it again" }));
    expect(within(confirm).getByText("Show the total, renamed (#12)")).toBeTruthy();
    fireEvent.click(within(confirm).getByRole("button", { name: "Merge into main" }));

    expect(approvePullRequest).toHaveBeenCalledWith(5, "c0ffee0123456789abcd", "Show the total, renamed (#12)");
  });

  it("says why the Go side refused a pull request that changed behind the confirmation", async () => {
    const refusal = "the pull request changed since it was shown: its subject is now “Other (#12)”; show it again";
    const approvePullRequest = vi.fn(() => Promise.reject(new Error(refusal)));
    show({ showPullRequest: () => Promise.resolve(anOpenPullRequest()), approvePullRequest });

    const controls = await screen.findByRole("group", { name: "What can be done with the pull request of task 5" });
    fireEvent.click(within(controls).getByRole("button", { name: "Approve" }));
    const confirm = await screen.findByRole("group", { name: "Before you approve" });
    await act(async () => {
      fireEvent.click(within(confirm).getByRole("button", { name: "Merge into main" }));
      await Promise.resolve();
    });

    expect((await within(confirm).findByRole("alert")).textContent).toBe(refusal);
  });

  it("sends nothing from the confirmation once Approve is disabled, and says why", async () => {
    let pr = anOpenPullRequest();
    const approvePullRequest = vi.fn(() => never<PullRequest>());
    show({ showPullRequest: () => Promise.resolve(pr), approvePullRequest });

    const controls = await screen.findByRole("group", { name: "What can be done with the pull request of task 5" });
    fireEvent.click(within(controls).getByRole("button", { name: "Approve" }));
    const confirm = await screen.findByRole("group", { name: "Before you approve" });

    const reason = "On GitHub 1 check has not finished yet.";
    pr = anOpenPullRequest({
      status: {
        ...anOpenPullRequest().status,
        controls: [openControl(false, "x"), approveControl(false, reason), stopControl(false)],
      },
    });
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Read GitHub again" }));
      await Promise.resolve();
    });

    const merge = await within(confirm).findByRole("button", { name: "Merge into main" });
    await vi.waitFor(() => {
      expect(merge.getAttribute("aria-disabled")).toBe("true");
    });
    fireEvent.click(merge);
    expect(within(confirm).getByText(reason)).toBeTruthy();
    expect(approvePullRequest).not.toHaveBeenCalled();
  });
});
