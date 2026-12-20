// The controls that act on a task and its card, in the window: Start, behind
// the notice alamino task start prints and with its pack; Answer, in a box
// under the question; Retry at the failed step; and the way to the pull
// request from its steps, from what waits and from the panel, where Send
// back and Update from base pressed at a step are done. Each is drawn
// from the answer of the Go side, and a disabled one sends nothing.
import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { App } from "./App";
import type { Board, Control, Core, ProjectBoard, PullRequest, SentBack, Starting, Step, Task, Update } from "./core";
import { CoreProvider } from "./CoreContext";
import { TaskPanel } from "./TaskPanel";
import { aProject, never, standIn } from "./test/core";

/** The notice of alamino task start, as the Go side gives it. */
const starting: Starting = {
  packs: ["four-pack", "six-pack", "two-pack"],
  defaultPack: "two-pack",
  notice: [
    "The agents of the roles of this card run as you, with their permission checks bypassed, in a worktree alamino makes under its own folder.",
    "They can read the files the recipe copies there from your checkout, which can hold secrets: the same exposure as an agent working in your own checkout.",
    "alamino pushes the card's branch and opens its pull request only when you ask it to, and merges it only when you approve it.",
  ],
};

/** A question as a role could write it: markup, commands, and lines. */
const question = '<img src=x onerror="alert(1)"> Which <b>total</b>?\n\t$(touch /tmp/owned)';

const enabled = (action: string, label: string): Control => ({
  action: action as Control["action"],
  label,
  enabled: true,
  reason: "",
});
const disabled = (action: string, label: string, reason: string): Control => ({
  action: action as Control["action"],
  label,
  enabled: false,
  reason,
});

/** The controls of a task, in the order the Go side gives every task. */
function controls(start: Control, answer: Control, retry: Control): Control[] {
  return [
    start,
    answer,
    retry,
    disabled("done", "Done", "A started task cannot be closed yet."),
    disabled("drop", "Drop", "A started task cannot be closed yet."),
  ];
}

const notStarted = "This task was not started, so no role asked anything.";
const startedAlready = "This task was started already.";

/** A task of the backlog, which can be started. */
const backlog: Task = {
  id: 2,
  project: "shop",
  title: "Fix the login redirect",
  body: "",
  createdAt: "2026-12-16T09:00:00Z",
  closedAt: null,
  from: null,
  card: null,
  status: {
    state: "backlog",
    label: "Backlog",
    lane: "backlog",
    controls: [
      enabled("start", "Start"),
      disabled("answer", "Answer", notStarted),
      disabled("retry", "Retry", "This task was not started, so nothing of it failed."),
      enabled("done", "Done"),
      enabled("drop", "Drop"),
    ],
    steps: [],
    waits: [],
  },
};

/** The line of a card of a pack of two roles whose names no program knows. */
function line(at: number, state: Step["state"], held: Control[], approve: Control): Step[] {
  return [
    { id: "role/first", kind: "role" as const, label: "first" },
    { id: "role/second", kind: "role" as const, label: "second" },
    { id: "pull-request", kind: "pull-request" as const, label: "Pull request" },
    { id: "approve", kind: "approve" as const, label: "Approve" },
  ].map((step, i): Step => ({
    ...step,
    state: i < at ? "done" : i === at ? state : "not-reached",
    stateLabel: i < at ? "Done" : i === at ? state : "Not reached",
    note: "",
    controls: step.kind === "approve" ? [approve] : i === at ? held : [],
  }));
}

const noApproval = disabled("approve", "Approve", "This card has no pull request.");

function asking(answer: Control): Task {
  const own = controls(
    disabled("start", "Start", startedAlready),
    answer,
    disabled("retry", "Retry", "Nothing failed."),
  );
  return {
    ...backlog,
    id: 3,
    title: "Show the total",
    status: {
      state: "waiting",
      label: "Waiting on you",
      lane: "pack/first",
      controls: own,
      steps: line(0, "waiting", own.slice(0, 3), noApproval),
      waits: [{ kind: "question", label: "Question", what: "first asks a question.", text: question, question: 7 }],
    },
  };
}

function failing(retry: Control): Task {
  const own = controls(
    disabled("start", "Start", startedAlready),
    disabled("answer", "Answer", "No question waits."),
    retry,
  );
  return {
    ...backlog,
    id: 4,
    title: "Count to three",
    status: {
      state: "failed",
      label: "Failed",
      lane: "pack/second",
      controls: own,
      steps: line(1, "failed", own.slice(0, 3), noApproval),
      waits: [
        { kind: "failed", label: "Failed", what: "The last turn of second failed.", text: "exit 2", question: 0 },
      ],
    },
  };
}

const inReview: Task = {
  ...backlog,
  id: 5,
  title: "Add the cart",
  status: {
    state: "in-review",
    label: "In review",
    lane: "done",
    controls: controls(
      disabled("start", "Start", startedAlready),
      disabled("answer", "Answer", "No question waits."),
      disabled("retry", "Retry", "Nothing failed."),
    ),
    steps: line(3, "waiting", [], enabled("approve", "Approve")),
    waits: [
      { kind: "approval", label: "Approval", what: "Pull request #12 waits for your approval.", text: "", question: 0 },
    ],
  },
};

function boardOf(tasks: Task[]): Board {
  const shop: ProjectBoard = {
    name: "shop",
    repo: "acme/shop",
    cards: tasks.filter((task) => task.status.steps.length > 0),
    lanes: [
      {
        id: "backlog",
        label: "Backlog",
        pack: "",
        tasks: tasks.filter((task) => task.status.lane === "backlog"),
        more: 0,
      },
      { id: "done", label: "Done", pack: "", tasks: [], more: 0 },
    ],
    captured: [],
    capturedMore: 0,
  };
  return {
    attention: shop.cards.flatMap((task) =>
      task.status.waits.map((wait) => ({ project: "shop", task: task.id, title: task.title, wait })),
    ),
    projects: [shop],
  };
}

const thePullRequest: PullRequest = {
  task: 5,
  project: "shop",
  repo: "acme/shop",
  branch: "alamino/5-add-the-cart",
  number: 12,
  url: "https://github.com/acme/shop/pull/12",
  base: "main",
  openedAt: "2026-12-16T10:00:00Z",
  shown: "c0ffee0123456789",
  testRun: null,
  subject: "Add the cart (#12)",
  mergedAt: null,
  mergeCommit: "",
  closedAt: null,
  github: null,
  status: { state: "open", label: "In review", awaitsApproval: true, opening: false, fromBase: false, controls: [] },
  unfinished: "",
  waits: "",
};

function renderPanel(core: Core, task: Task) {
  return render(
    <CoreProvider core={core}>
      <TaskPanel id={task.id} onClose={() => undefined} onOpenItem={() => undefined} />
    </CoreProvider>,
  );
}

function renderApp(parts: Partial<Core>, tasks: Task[]) {
  const byId = new Map(tasks.map((task) => [task.id, task]));
  const stand = standIn({
    projects: () => Promise.resolve([aProject("shop")]),
    board: () => Promise.resolve(boardOf(tasks)),
    task: (id) => {
      const task = byId.get(id);
      return task === undefined ? Promise.reject(new Error("no such task")) : Promise.resolve(task);
    },
    starting: () => Promise.resolve(starting),
    ...parts,
  });
  return {
    stand,
    ...render(
      <CoreProvider core={stand.core}>
        <App />
      </CoreProvider>,
    ),
  };
}

describe("Start", () => {
  it("shows the notice of alamino task start and the packs, the default chosen, and starts the task with the pack chosen", async () => {
    const startTask = vi.fn(() => Promise.resolve(backlog));
    renderApp({ startTask }, [backlog]);

    // A card of the backlog leads to the panel of its task, where it is started.
    const card = (await screen.findByRole("button", { name: "Fix the login redirect" })).closest("li");
    if (card === null) {
      throw new Error("the task has no card");
    }
    fireEvent.click(within(card).getByRole("button", { name: "Start" }));

    const form = await screen.findByRole("form", { name: "Before you start task 2" });
    const panel = screen.getByRole("complementary");
    expect(panel.contains(form)).toBe(true);
    const notice = await within(form).findAllByText(/./, { selector: "p.confirm-text" });
    expect(notice.map((p) => p.textContent)).toEqual(starting.notice);
    const pack = within(form).getByRole<HTMLSelectElement>("combobox", { name: "Pack" });
    expect(pack.value).toBe("two-pack");
    expect(startTask).not.toHaveBeenCalled();

    fireEvent.change(pack, { target: { value: "four-pack" } });
    await act(async () => {
      fireEvent.click(within(form).getByRole("button", { name: "Start task 2" }));
      await Promise.resolve();
    });

    expect(startTask).toHaveBeenCalledWith(2, "four-pack");
    expect(screen.queryByRole("form", { name: "Before you start task 2" })).toBeNull();
  });

  it("is asked for in the panel of the task too, and closes on Cancel without sending", async () => {
    const startTask = vi.fn(() => never<Task>());
    renderApp({ startTask }, [backlog]);

    fireEvent.click(await screen.findByRole("button", { name: "Fix the login redirect" }));
    const panel = await screen.findByRole("complementary", { name: "Fix the login redirect" });
    fireEvent.click(within(panel).getByRole("button", { name: "Start" }));
    const form = await within(panel).findByRole("form", { name: "Before you start task 2" });
    expect(document.activeElement).toBe(form);

    fireEvent.click(within(form).getByRole("button", { name: "Cancel" }));

    expect(within(panel).queryByRole("form")).toBeNull();
    expect(startTask).not.toHaveBeenCalled();
  });

  it("opens nothing and sends nothing when Start is disabled, and says why", async () => {
    const startTask = vi.fn(() => never<Task>());
    const starting = vi.fn(() => never<Starting>());
    const reason = "This task is closed.";
    const closed: Task = {
      ...backlog,
      status: {
        ...backlog.status,
        controls: [disabled("start", "Start", reason), ...backlog.status.controls.slice(1)],
      },
    };
    renderPanel(standIn({ task: () => Promise.resolve(closed), startTask, starting }).core, closed);

    const group = await screen.findByRole("group", { name: "What can be done with task 2" });
    const start = within(group).getByRole("button", { name: "Start" });
    expect(start.getAttribute("aria-disabled")).toBe("true");
    fireEvent.click(start);

    expect(screen.getByText(reason).className).toBe("controls-reason");
    expect(screen.queryByRole("form")).toBeNull();
    expect(starting).not.toHaveBeenCalled();
    expect(startTask).not.toHaveBeenCalled();
  });

  it("sends nothing from the form once Start became disabled, and says why", async () => {
    let task = backlog;
    const startTask = vi.fn(() => never<Task>());
    const { stand } = renderApp({ startTask, task: () => Promise.resolve(task) }, [backlog]);

    fireEvent.click(await screen.findByRole("button", { name: "Fix the login redirect" }));
    const panel = await screen.findByRole("complementary", { name: "Fix the login redirect" });
    fireEvent.click(within(panel).getByRole("button", { name: "Start" }));
    const form = await within(panel).findByRole("form", { name: "Before you start task 2" });

    task = {
      ...backlog,
      status: {
        ...backlog.status,
        controls: [disabled("start", "Start", startedAlready), ...backlog.status.controls.slice(1)],
      },
    };
    act(() => {
      stand.change();
    });
    const button = await within(form).findByRole("button", { name: "Start task 2" });
    await vi.waitFor(() => {
      expect(button.getAttribute("aria-disabled")).toBe("true");
    });
    fireEvent.click(button);

    expect(within(form).getByText(startedAlready)).toBeTruthy();
    expect(startTask).not.toHaveBeenCalled();
  });
});

describe("Answer", () => {
  it("answers the question in a box under it, the question shown as typed", async () => {
    const answerTask = vi.fn(() => Promise.resolve(asking(enabled("answer", "Answer"))));
    const task = asking(enabled("answer", "Answer"));
    const { container } = renderPanel(standIn({ task: () => Promise.resolve(task), answerTask }).core, task);

    const waiting = await screen.findByRole("region", { name: "Waiting on you" });
    const typed = within(waiting).getByText((_, element) => element?.className === "wait-text");
    expect(typed.textContent).toBe(question);
    expect(container.querySelector("img, b")).toBeNull();

    const box = within(waiting).getByRole("textbox", { name: "Your answer to the first question" });
    fireEvent.change(box, { target: { value: "The total <b>with</b> tax.\n$(no)" } });
    await act(async () => {
      fireEvent.click(within(waiting).getByRole("button", { name: "Send the answer" }));
      await Promise.resolve();
    });

    expect(answerTask).toHaveBeenCalledWith(3, "The total <b>with</b> tax.\n$(no)");
    expect((box as HTMLTextAreaElement).value).toBe("");
  });

  it("sends nothing while Answer is disabled, and says why", async () => {
    const reason = "A turn of first is running in another alamino program.";
    const answerTask = vi.fn(() => never<Task>());
    const task = asking(disabled("answer", "Answer", reason));
    renderPanel(standIn({ task: () => Promise.resolve(task), answerTask }).core, task);

    const waiting = await screen.findByRole("region", { name: "Waiting on you" });
    fireEvent.change(within(waiting).getByRole("textbox"), { target: { value: "yes" } });
    const send = within(waiting).getByRole("button", { name: "Send the answer" });
    expect(send.getAttribute("aria-disabled")).toBe("true");
    fireEvent.click(send);

    expect(within(waiting).getByText(reason)).toBeTruthy();
    expect(answerTask).not.toHaveBeenCalled();
  });

  it("is reached from what waits on the board, which opens the panel at the box", async () => {
    renderApp({}, [asking(enabled("answer", "Answer"))]);

    const waiting = await screen.findByRole("region", { name: /^Waiting on you/ });
    fireEvent.click(within(waiting).getByRole("button", { name: /^Answer it/ }));

    const panel = await screen.findByRole("complementary", { name: "Show the total" });
    const box = await within(panel).findByRole("textbox", { name: "Your answer to the first question" });
    await vi.waitFor(() => {
      expect(document.activeElement).toBe(box);
    });
  });

  it("is reached from the step the card is at too", async () => {
    renderApp({}, [asking(enabled("answer", "Answer"))]);

    const step = await screen.findByRole("group", { name: "What can be done at the step first" });
    fireEvent.click(within(step).getByRole("button", { name: "Answer" }));

    const panel = await screen.findByRole("complementary", { name: "Show the total" });
    const box = await within(panel).findByRole("textbox", { name: "Your answer to the first question" });
    await vi.waitFor(() => {
      expect(document.activeElement).toBe(box);
    });
  });
});

describe("Retry", () => {
  it("runs the failed step again from the step on the board", async () => {
    const retryTask = vi.fn(() => Promise.resolve(failing(enabled("retry", "Retry"))));
    renderApp({ retryTask }, [failing(enabled("retry", "Retry"))]);

    const step = await screen.findByRole("group", { name: "What can be done at the step second" });
    await act(async () => {
      fireEvent.click(within(step).getByRole("button", { name: "Retry" }));
      await Promise.resolve();
    });

    expect(retryTask).toHaveBeenCalledWith(4);
  });

  it("runs it again from the panel, and says why the Go side refused it", async () => {
    const retryTask = vi.fn(() => Promise.reject(new Error("task 4: a turn of second is running")));
    const task = failing(enabled("retry", "Retry"));
    renderPanel(standIn({ task: () => Promise.resolve(task), retryTask }).core, task);

    const step = await screen.findByRole("group", { name: "What can be done at the step second" });
    await act(async () => {
      fireEvent.click(within(step).getByRole("button", { name: "Retry" }));
      await Promise.resolve();
    });

    expect(retryTask).toHaveBeenCalledWith(4);
    expect((await screen.findByRole("alert")).textContent).toBe("task 4: a turn of second is running");
  });
});

describe("The way to the pull request", () => {
  it("goes from Approve at its step to the pull request, where it is confirmed", async () => {
    const showPullRequest = vi.fn(() => Promise.resolve(thePullRequest));
    const approvePullRequest = vi.fn(() => never<PullRequest>());
    renderApp({ showPullRequest, approvePullRequest }, [inReview]);

    const step = await screen.findByRole("group", { name: "What can be done at the step Approve" });
    fireEvent.click(within(step).getByRole("button", { name: "Approve" }));

    expect(await screen.findByRole("heading", { name: "Pull requests", level: 2 })).toBeTruthy();
    expect(await screen.findByRole("article")).toBeTruthy();
    expect(showPullRequest).toHaveBeenCalledWith(5);
    expect(approvePullRequest).not.toHaveBeenCalled();
  });

  it("goes there from the line of steps once the card reached it, and from what waits", async () => {
    const showPullRequest = vi.fn(() => Promise.resolve(thePullRequest));
    renderApp({ showPullRequest }, [inReview, asking(enabled("answer", "Answer"))]);

    const cards = await screen.findByRole("region", { name: "Cards" });
    // Only the card that reached its pull request leads there.
    expect(
      within(cards)
        .getAllByRole("button", { name: /^See the pull request/ })
        .map((b) => b.textContent),
    ).toEqual(["See the pull request (task 5)"]);
    const waiting = screen.getByRole("region", { name: /^Waiting on you/ });
    const toIt = within(waiting).getByRole("button", { name: /^See the pull request/ });
    expect(toIt.textContent).toBe("See the pull request (task 5)");
    fireEvent.click(toIt);

    expect(await screen.findByRole("article")).toBeTruthy();
    expect(showPullRequest).toHaveBeenCalledWith(5);
  });

  it("goes there from a pull request that waits to be updated, with the words of the status", async () => {
    const showPullRequest = vi.fn(() => Promise.resolve(thePullRequest));
    const what = "Pull request #12 waits to be updated with the card's new commits.";
    const outdated: Task = {
      ...inReview,
      status: {
        ...inReview.status,
        steps: line(2, "waiting", [], noApproval).map((step) =>
          step.kind === "pull-request" ? { ...step, note: what } : step,
        ),
        waits: [{ kind: "update", label: "Update", what, text: "", question: 0 }],
      },
    };
    renderApp({ showPullRequest }, [outdated]);

    const waiting = await screen.findByRole("region", { name: /^Waiting on you/ });
    expect(waiting.textContent).toContain(what);
    fireEvent.click(within(waiting).getByRole("button", { name: /^See the pull request/ }));

    expect(await screen.findByRole("article")).toBeTruthy();
    expect(showPullRequest).toHaveBeenCalledWith(5);
  });

  it("goes there from the steps in the panel of the task", async () => {
    const showPullRequest = vi.fn(() => Promise.resolve(thePullRequest));
    renderApp({ showPullRequest }, [inReview]);

    const cards = await screen.findByRole("region", { name: "Cards" });
    fireEvent.click(within(cards).getByRole("button", { name: "Add the cart" }));
    const panel = await screen.findByRole("complementary", { name: "Add the cart" });
    fireEvent.click(await within(panel).findByRole("button", { name: /^See the pull request/ }));

    expect(await screen.findByRole("article")).toBeTruthy();
    expect(screen.queryByRole("complementary")).toBeNull();
  });

  it("goes from Send back at its step to the pull request, with the form of the comment open", async () => {
    const sendBack = vi.fn(() => never<SentBack>());
    renderApp({ showPullRequest: () => Promise.resolve(returnablePullRequest), sendBack }, [
      inReviewReturnable(enabled("send-back", "Send back"), enabled("update-from-base", "Update from base")),
    ]);

    const step = await screen.findByRole("group", { name: "What can be done at the step Approve" });
    fireEvent.click(within(step).getByRole("button", { name: "Send back" }));

    expect(await screen.findByRole("heading", { name: "Pull requests", level: 2 })).toBeTruthy();
    const form = await screen.findByRole("form", { name: "Send task 5 back to its pack" });
    expect(document.activeElement).toBe(within(form).getByRole("textbox", { name: "Your comment" }));
    expect(sendBack).not.toHaveBeenCalled();
  });

  it("goes from Update from base at its step to the pull request, where the update runs once", async () => {
    const updateFromBase = vi.fn(() => never<Update>());
    renderApp({ showPullRequest: () => Promise.resolve(returnablePullRequest), updateFromBase }, [
      inReviewReturnable(enabled("send-back", "Send back"), enabled("update-from-base", "Update from base")),
    ]);

    const step = await screen.findByRole("group", { name: "What can be done at the step Approve" });
    fireEvent.click(within(step).getByRole("button", { name: "Update from base" }));

    expect(await screen.findByRole("article")).toBeTruthy();
    await vi.waitFor(() => {
      expect(updateFromBase).toHaveBeenCalledWith(5);
    });
    // Showing the pull request again does not start the update again.
    fireEvent.click(screen.getByRole("button", { name: "All the cards" }));
    fireEvent.click(await screen.findByRole("button", { name: "Add the cart" }));
    expect(await screen.findByRole("article")).toBeTruthy();
    await act(async () => {
      await Promise.resolve();
    });
    expect(updateFromBase).toHaveBeenCalledTimes(1);
  });

  it("says on the pull request why Update from base pressed at its step was refused", async () => {
    const reason =
      "task 5: The worktree of the card holds a change to cart.go that no role committed: send the card back, and a role commits or undoes it.";
    const updateFromBase = vi.fn(() => Promise.reject(new Error(reason)));
    renderApp({ showPullRequest: () => Promise.resolve(returnablePullRequest), updateFromBase }, [
      inReviewReturnable(enabled("send-back", "Send back"), enabled("update-from-base", "Update from base")),
    ]);

    const step = await screen.findByRole("group", { name: "What can be done at the step Approve" });
    fireEvent.click(within(step).getByRole("button", { name: "Update from base" }));

    expect(await screen.findByRole("article")).toBeTruthy();
    expect((await screen.findByRole("alert")).textContent).toBe(reason + "Dismiss");
  });

  it("forgets that refusal once something else is done on the pull request, or when it is dismissed", async () => {
    const reason = "task 5: The worktree of the card holds a change to cart.go that no role committed.";
    let refuse = true;
    const updateFromBase = vi.fn(() => (refuse ? Promise.reject(new Error(reason)) : never<Update>()));
    renderApp({ showPullRequest: () => Promise.resolve(returnablePullRequest), updateFromBase }, [
      inReviewReturnable(enabled("send-back", "Send back"), enabled("update-from-base", "Update from base")),
    ]);
    const refusedAtTheStep = async () => {
      fireEvent.click(screen.getByRole("button", { name: "Board" }));
      const step = await screen.findByRole("group", { name: "What can be done at the step Approve" });
      fireEvent.click(within(step).getByRole("button", { name: "Update from base" }));
      return within(await screen.findByRole("alert")).findByText(reason);
    };

    // Dismissed.
    await refusedAtTheStep();
    fireEvent.click(within(screen.getByRole("alert")).getByRole("button", { name: "Dismiss" }));
    expect(screen.queryByRole("alert")).toBeNull();

    // An update started on the pull request.
    await refusedAtTheStep();
    refuse = false;
    const controls = screen.getByRole("group", { name: "What can be done with the pull request of task 5" });
    await act(async () => {
      fireEvent.click(within(controls).getByRole("button", { name: "Update from base" }));
      await Promise.resolve();
    });
    expect(screen.queryByText(reason)).toBeNull();

    // A send back started on the pull request.
    refuse = true;
    await refusedAtTheStep();
    fireEvent.click(
      within(screen.getByRole("group", { name: "What can be done with the pull request of task 5" })).getByRole(
        "button",
        { name: "Send back" },
      ),
    );
    expect(screen.queryByText(reason)).toBeNull();
  });

  it("leaves the form of Send back asked at the step behind once the person leaves the pull request", async () => {
    renderApp({ showPullRequest: () => Promise.resolve(returnablePullRequest), sendBack: () => never<SentBack>() }, [
      inReviewReturnable(enabled("send-back", "Send back"), enabled("update-from-base", "Update from base")),
    ]);
    const step = await screen.findByRole("group", { name: "What can be done at the step Approve" });
    fireEvent.click(within(step).getByRole("button", { name: "Send back" }));
    expect(await screen.findByRole("form", { name: "Send task 5 back to its pack" })).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "All the cards" }));
    fireEvent.click(await screen.findByRole("button", { name: "Add the cart" }));
    expect(await screen.findByRole("article")).toBeTruthy();
    await act(async () => {
      await Promise.resolve();
    });
    expect(screen.queryByRole("form", { name: "Send task 5 back to its pack" })).toBeNull();
  });

  it("draws Send back and Update from base disabled at the step with their reasons, which send nothing and lead nowhere", async () => {
    const held = "A role of this card has it now: it goes back to its pack only once that role is through.";
    const showPullRequest = vi.fn(() => never<PullRequest>());
    renderApp({ showPullRequest }, [
      inReviewReturnable(
        disabled("send-back", "Send back", held),
        disabled("update-from-base", "Update from base", held),
      ),
    ]);

    const step = await screen.findByRole("group", { name: "What can be done at the step Approve" });
    for (const name of ["Send back", "Update from base"]) {
      const button = within(step).getByRole("button", { name });
      expect(button.getAttribute("aria-disabled")).toBe("true");
      expect(button.getAttribute("title")).toBe(held);
      fireEvent.click(button);
    }

    expect(screen.getByText(held).className).toBe("controls-reason");
    expect(screen.queryByRole("heading", { name: "Pull requests", level: 2 })).toBeNull();
    expect(showPullRequest).not.toHaveBeenCalled();
  });
});

/** The card of task 5 in review, whose step of approval holds Send back and Update from base too, as the status gives them. */
function inReviewReturnable(sendBack: Control, update: Control): Task {
  return {
    ...inReview,
    status: {
      ...inReview.status,
      steps: inReview.status.steps.map((step) =>
        step.kind === "approve" ? { ...step, controls: [enabled("approve", "Approve"), sendBack, update] } : step,
      ),
    },
  };
}

/** The pull request of task 5, whose card can be sent back and updated from its base. */
const returnablePullRequest: PullRequest = {
  ...thePullRequest,
  status: {
    ...thePullRequest.status,
    controls: [
      enabled("approve", "Approve"),
      enabled("send-back", "Send back"),
      enabled("update-from-base", "Update from base"),
      disabled("stop-open", "Stop opening", "This program is not opening the pull request of this card."),
    ],
  },
};
