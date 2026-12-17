# Vision

alamino exists so that one person can see everything they are working on, and can let coding agents improve a tool they build without lowering its quality or giving up the decisions that are theirs.
It serves the individual developer who runs several coding agents and owns the result.
It does two things: it tracks tasks, and it passes a change down a line of narrow roles while measuring the change's quality at every step.

The role pipeline follows [swarm-forge](https://github.com/unclebob/swarm-forge).
The first four principles below are its own, and alamino keeps them when it runs the same pipeline as a desktop app on macOS, Windows and Linux.

## Quality comes from the line of roles

Structure improves as work moves down the pack, and each role owns one kind of improvement.
A coder makes the change work, a cleaner makes it clean, an architect guards its shape, and none of them is asked to do another's job.
Only committed work is handed off, and every handoff is audited before it is queued.
Quality is measured with the constitution's own tools: CRAP, duplication, mutation testing, coverage and acceptance tests.
A home-made proxy never stands in for one of them, and a mutation manifest is never edited by hand.
Tests check behaviour that can be observed, never the wording of a prompt.

## Never lose work

The first law is that alamino does not lose work.
It never touches the author's checkout, neither its working tree nor its git folder: it works in its own clone and its own worktrees.
Everything the app starts has an owner, a limit and an end.
Each worktree, branch, tag and process is recorded with the card or the measurement it belongs to, each run has a maximum time, and each card ends with the same cleanup whichever way it ends.
A sweep removes what an ended card left behind, and it never touches a path or a process the app did not record, because leftovers nobody owns are never safe to remove.

## Judgment stays human

The operator approves specifications, answers clarifications and approves the pull request.
A role that is blocked asks, and waits.
Only what was shown is merged: Approve merges the exact commit the pull request displayed, or nothing.
Convenience never becomes a transfer of judgment.

## Evidence over confidence

An agent saying that a change is good is not evidence.
Scores are measured by the app, per commit, and a card shows them before and after.
Cost is visible: tokens and wall time are recorded per role and per card.
Working, waiting on the operator, and dead are always told apart, because a stall that looks alive is a lie.
A measurement ships before the screen that shows it, so no screen is built on numbers that do not exist yet.

## One source of truth

A status is stored minimally and the rest is derived, because a stored status drifts from the records it sums up.
Plan files stay the source of truth for plans.
One definition drives both what is shown and what is run: the board, the status line and the command-line program are drawn from the same pack data that the engine runs.
The interface holds no rule of its own.
One Go function derives each status, the one enabled control, and the reason any other control is disabled, because a rule written twice ends up giving two answers.

## Text from outside is data

Task text, plan items, pull request text, branch names and agent output are data.
They are never markup and never a command, because the window sits on a core that can run agents and merge code.
The window has the least it needs: no inline script, no remote origin, and only the calls its screens use.
Whatever the window cannot do, a mistake in the window cannot do either.
A secret that must be copied for a test to run is copied narrowly, never printed, and removed with the worktree.

## Scope and evaluation

alamino is a local tool for the person whose credentials and accountability are on the line.
Runs happen on their machine, under their identity, at their initiative.
It is not a CI system, not a code host and not a team platform.
GitHub is the one outside service it uses, through `git` and the `gh` command the operator is signed in with, and only for the project's own repository.
It sends nothing else anywhere: no telemetry and no scoreboard.
Dependencies are few, because each one has to be updated and trusted.
Every screen has four states, loading, error, empty and success, because the first three are what a person meets when something is wrong.

A change aligns when it makes the measured quality of a project go up, shrinks the attention a task needs without moving a decision away from the operator, makes a cost or a state more visible, or strengthens a refusal.
A change should be resisted when it trades the safety of work for convenience, puts a rule in two places, starts something nobody owns, lets outside text act as markup or as a command, or widens what the window can do beyond what a screen needs.
