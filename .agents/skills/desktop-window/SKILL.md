---
name: desktop-window
description: Use when changing the app's window, its content security policy, the calls the page can make to Go, the frontend's access to the core, or the window check.
user-invocable: false
metadata:
  internal: true
---

# The window

Owners: `internal/desktop` (the Wails application and the policy), `internal/bridge` (what the page can ask), `frontend/src/core.ts` and `frontend/src/security.ts` (the page's side), `cmd/windowcheck` (the proof).

## Two programs

- `cmd/alamino-app` is the window and `cmd/alamino` is the command-line program.
  `internal/desktop` is the only package that imports Wails, and nothing the command-line program imports may reach it, `internal/bridge` or `frontend` (`TestTheCLIDoesNotDependOnTheWindow`).
- The app is single instance (`instanceID` in `internal/desktop/desktop.go`), because its engine must run once.
  A second launch brings the first window forward and exits with status 0, which looks like success to a caller.
  A program that must run beside an open app sets `Options.ManyAtOnce`, as the window check does.
- The interface is embedded only under the `production` build tag (`frontend/assets_production.go`).
  A build without it has no interface and says so on start, and there is no dev-server mode: the window always runs what ships, under the one policy.

## The core in the window

- `cmd/alamino-app` gives `desktop.New` the function that opens the core (`Options.OpenCore`), and `desktop.New` calls it after `application.New`, where a second launch of the app ends, so a second launch never opens or migrates the database.
  The bridge is registered after that, with `RegisterService`.
- The app owns the core from there: it starts the watch of the database in `Run` and closes the core in Wails' `OnShutdown` hook (`App.shutDown`), because `Run` never returns on macOS.
- A core that cannot be opened, such as a database a newer alamino wrote, does not stop the app.
  Every bridge call that needs the core returns that error, and each screen shows it in its error state.
- `core.WatchChanges` looks at SQLite's `data_version` on a connection of its own every half second, which sees the commits of the app's own connection and of the command alike.
  Each change is sent to the page as the event `desktop.ChangedEvent`, which carries nothing, and a screen reads again what it shows (`core.onChange` in `frontend/src/core.ts`).
  `TestThePageListensForTheEventTheAppSends` keeps the two names equal.
- A write the page makes through `core.ts` (`written`) also tells the page's own listeners as soon as it succeeds, so a screen does not show the old answer until the next look at the database.
  The stand-in of the tests does the same.
- A screen reads through `useRead` in `frontend/src/read.ts`, which reads again on every change, keeps only the answer to the last read, and starts with nothing read when the question changes.
  Paused, it reads nothing and keeps its last answer: the project panel pauses while a removal is on its way, because the watch of the database can tell of the removal before its answer comes, and a read then would ask for a project that is gone.
- Every screen and panel draws what it waits for or could not read with `frontend/src/States.tsx`: a whole screen in its middle (`ScreenLoading`, `ScreenFailed`), a part of one on a line with Try again (`ListLoading`, `ReadFailed`), and a panel (`PanelLoading`, `PanelFailed`).
  With no project registered, a screen shows `NoProject` in `frontend/src/Projects.tsx`.
  `frontend/src/Screens.test.tsx` holds each screen of the app to its four states, the core failing to start included.
- A bridge method passes on what a function of `internal/core` returns, and decides nothing.
  The bindings type a Go slice as "or null" and a Go string constant as an enum; `Listed` in `core.ts` types them as what arrives, which `TestTheBoardIsWrittenAsJSONTheWindowCanLoopOver` pins on the Go side.
  A lane is the one exception: besides its constants it is a role of a pack (`status.RoleLane`), so `Listed` types it as any text.
- `TestTheWindowGetsTheBoardTheCommandPrints` compares `Board` with `alamino status --json` on one database, `TestTheWindowGetsTheCardsTheCommandPrints` does the same for a board and a task holding a card driven through the handoff engine, `TestTheWindowGetsTheTasksTheCommandPrints` does the same for `Tasks`, `Task` and `Projects`, `TestTheWindowGetsAndChangesTheProjectTheCommandShows` for `Project` and each change to one, `TestTheWindowGetsThePlansTheCommandPrints` for `RefreshPlans`, `Plans` and `PlanItem`, `TestTheWindowCapturesAndListsTheSessionsTheCommandDoes` for `CaptureSessions` and `Sessions`, and `TestTheWindowGetsAndChangesTheRecipeTheCommandShows` for `Recipe`, `ProposedRecipe`, `CopyCandidates` and each change to a recipe.
- A call that writes each time it is made must not be what a screen reads on a change, or the change it causes wakes it again every half second.
  Reading the plan files is one: `RefreshPlans` stores what it read, so the plans screen calls it when it opens and when asked, and on a change asks `Plans`, which reads only what was stored (`usePlanFiles` in `frontend/src/Plans.tsx`).
  A look at the sessions is another: `CaptureSessions` stores what it found each time.
  `useCapture` in `frontend/src/capture.ts` calls it when the window opens, `captureEvery` after each look ends, and when asked, one look at a time, from `App` whichever screen is shown, and never on a change; the screens read `Board` and `Sessions` again when a look has stored.
- A project's lists are never null, those of its survey included, even a survey stored with null in their place (`TestAProjectIsWrittenAsJSONTheWindowCanLoopOver`, `survey.Stored`), so `core.ts` types the whole project.
- The bindings type a Go string constant that the page sends, such as a title kind, as an enum of the bindings.
  `core.ts` maps each text to its enum value (`titleKinds`) instead of casting, which the lint refuses.
- The window check opens a core in a home of its own under the system's temporary folder, so its page draws the real, empty board and never reads a person's data.

## The policy

- `ContentSecurityPolicy` in `internal/desktop/policy.go` is sent as a header on every asset by `withSecurityHeaders`.
  It starts from `default-src 'none'` and allows the app's own origin for script, style, image, font and `connect-src`, and nothing else: no inline script or style, no `eval`, no remote origin, no frame, no object, no form target.
- Do not loosen a directive to make something work.
  A library that needs inline style or `eval` is the wrong library, and `vite.config.ts` sets `assetsInlineLimit: 0` so the build never emits a `data:` address.
- `frame-src 'none'` does not stop a `srcdoc` frame from being drawn, but the frame inherits the policy, so its script does not run.
  Frames are forbidden outright because of advisory GHSA-2p5f-2gx8-mh8m, where a frame could reach the Wails bridge.
- Bound calls travel by `fetch` to the app's own origin, which is why `connect-src 'self'` is enough.
- `TestTheBuiltPageNeedsNothingThePolicyRefuses` (under the `production` tag) reads the built page and fails on an inline script, style or handler, a frame, or a path the app does not serve.

## What the page can ask

- The methods of `bridge.Service` are everything the page can ask of the Go side, and `TestTheWindowCanCallOnlyTheListedMethods` pins the list.
  Add a method only for a screen that needs it, and update the README's "Security notes" in the same change.
- The page can change data only through `AddTask`, `MarkTaskDone`, `DropTask`, `AddProject`, `SetProjectMission`, `SetProjectTitle`, `SetProjectPlanPatterns`, `RefreshProject`, `RemoveProject`, `RefreshPlans`, `AddTaskFromPlanItem`, `CaptureSessions`, `SetRecipeFolder`, `DropRecipeFolder`, `SetRecipeCopy`, `ResetRecipe`, `ConfirmRecipe`, `CheckRecipe`, `StopCheck`, `SetUpTools`, `StopSetup`, `MeasureQuality`, `StopMeasurement`, `StartTask`, `AnswerTask`, `RetryTask`, `OpenPullRequest`, `UpdateFromBase`, `StopOpening`, `SendBack` and `ApprovePullRequest`, which call the functions the command calls, so the core checks what it is given and refuses what the status disables (`TestTheWindowIsRefusedWhatTheStatusDisables`, `TestTheWindowIsRefusedWhatTheCoreDoesNotTake`, `TestATaskIsMadeInTheWindowFromAnItemOfAPlan`, `TestTheWindowIsRefusedWhatCannotBeARecipe`).
- `ConfirmRecipe` takes the fingerprint of the recipe the page drew when its confirmation opened, after the page showed `RecipeNotice`, the words the command prints, so a recipe changed behind the page is refused by the core (`TestTheWindowConfirmsTheRecipeItDrew`).
  The page says so when the recipe it draws no longer has the fingerprint it read, and offers no confirmation until the person takes the new one (`ConfirmRecipe` in `frontend/src/Recipes.tsx`).
- `CheckRecipe` runs a check of a confirmed recipe and answers when it ends, and each step is sent to the page as `desktop.CheckEvent`, carrying a `bridge.CheckStep`: started, a command running, a command ran, ended with why nothing was kept.
  A step holds no output of a command, which stays in the log of the check.
  The bindings do not see an event, so `CheckStep` is typed by hand in `core.ts`, and `TestACheckStepIsWrittenAsThePageReadsIt` pins its JSON.
  `TestThePageListensForTheEventTheAppSends` keeps both event names equal on the two sides.
- The check runs with a context cut from the call's, so it ends only by `StopCheck`, which the status enables only in the program that runs the check, or by the app quitting: `App.shutDown` closes the core, and `core.Close` stops every check and waits until its working tree is gone (`TestQuittingDuringACheckLeavesNoWorkingTree`).
- `SetUpTools` and `MeasureQuality` work the same way, with `desktop.SetupEvent` carrying a `bridge.SetupStep` and `desktop.MeasureEvent` carrying a `bridge.MeasureStep` (`TestASetupStepAndAMeasureStepAreWrittenAsThePageReadsIt`).
  The page shows `ToolsNotice`, the words `alamino tools setup` prints, before it sets the tools up, since the setup reaches PyPI and the grammar host.
  `MeasureQuality` measures with the default options of the command.
  `StopSetup` and `StopMeasurement` are enabled only in the program that runs them, and quitting stops either and waits for it (`TestQuittingDuringASetupEndsIt`, `TestQuittingDuringAMeasurementLeavesNoWorkingTree`).
- `OpenPullRequest` works the same way, with `desktop.OpenEvent` carrying a `bridge.OpenStep`: `begun` once the core noted the opening, then each measurement as it starts (the commit the card started from when it is measured, then the final commit), its commands and tool runs, `pushing` with the branch, then ended, which every opening that began is told (`TestAnOpenStepIsWrittenAsThePageReadsIt`).
  A retry after a failed push or `gh pr create` takes the run of its first try and is told no measurement, so the page starts a fresh run, reads the status again and resolves the start on `begun`, never on the first measurement (`TestARetryOfAnOpeningThatMeasuresNothingIsToldFromItsBeginningToItsEnd`).
  `StopOpening` is a control of the pull request status enabled only in the program that opens, and quitting stops the opening and waits until its working tree is gone (`TestTheWindowStopsTheOpeningItStartedAndQuittingEndsOne`); the command maps it to Ctrl-C.
  `useOpenings` in `frontend/src/opens.ts` follows the steps from `App`, and the Pull requests screen says how the last opening failed only while the pull request has no number, and forgets that run once it is read opened; a failed bringing up to date of an opened pull request is kept until the person dismisses it.
- `UpdateFromBase` is told on the same `desktop.OpenEvent`, with `OpenStep.fromBase` set, since the core notes an update as this program's opening of the card: the page says it merges the default branch, not that it opens the pull request, and `StopOpening` stops it under the label the status gives (Stop the update) (`TestTheWindowStopsTheUpdateItStarted`).
  `useOpenings.update` keeps what the update answered apart, with how many runs of the task had begun when it was asked, and joins it to the first run of an update that began after, so the answer and the first step can come in either order; the screen says it as `alamino pr update` prints it until the person dismisses it.
  The opened pull request is read again from GitHub each time a run of it begins or ends (`useReadAsRunsGo`), so its badge and its Stop follow the run.
- `SendBack` takes the person's comment, which the core refuses when it is empty and passes to `gh` on its standard input, and answers `SentBack`; like an opening and an update it runs in a context the page going away does not cut (`TestASendBackIsNotCutByThePageGoingAway`); the screen says whether the comment was posted or found posted by an earlier try, and shows the comment as text (`TestTheWindowSendsBackAndUpdatesTheCardAsTheCommandDoes`).
- `ShowPullRequest` asks GitHub once the pull request is opened, so the Pull requests screen (`frontend/src/PullRequests.tsx`) reads it when it opens, on "Read GitHub again" and after its own actions, and again on a change only while the pull request has no number, when nothing asks GitHub.
  It is not wrapped in `written`, so it tells no change of its own.
- `ApprovePullRequest` takes the head and the subject the page showed in its confirmation (`ApproveConfirm`), which keeps them from when it opened and says so when a pull request read again has others, and the core asks GitHub again and refuses a pull request that changed behind it (`TestTheWindowOpensShowsAndApprovesThePullRequestAsTheCommandDoes`).
- `StartTask` takes a pack, "" for the default; the page shows `Starting`, the packs and the notice `alamino task start` prints (`core.StartNotice`), in a form in the panel of the task before it sends it (`StartForm` in `frontend/src/TaskForms.tsx`).
  `AnswerTask` answers the first question, from the box `AnswerForm` draws under it in the panel.
- Start and Answer need words first, so their control opens their form in the panel of the task, wherever it was pressed; Approve on a step leads to the pull request, where it is confirmed.
  Send back on a step leads to the pull request with its form open, and Update from base on a step starts the update from `App` and leads to the pull request, where it is followed and where a refusal is said until it is dismissed or another action starts there; leaving the pull request forgets both.
  `useTaskCalls` in `frontend/src/TaskControls.tsx` gives those calls, and `ActsProvider` in `frontend/src/acts.tsx` carries the ways `App` gives to the panel and to the pull request.
  No screen draws Open on the pull request step: the line of steps comes from the board, which asks GitHub nothing and knows nothing of the recipe or the tools, so the step leads to the screen of the pull request, whose status holds Open.
- `useChecks` in `frontend/src/check.ts` follows the steps from `App`, whichever screen is shown, and its `start` answers once the check started, so the stop can be pressed while it runs.
  `useToolRuns` in `frontend/src/toolruns.ts` does the same for a setup and the measurements.
  `core.onChange` also fires on a step that starts or ends a check, a setup, a measurement or an opening, so the status is read again at once; one the command runs is seen by the watch of the database, which also looks at the locks a running check, setup or measurement holds.
- `AddProject` takes no path.
  `internal/desktop` gives the bridge `Options.ChooseFolder`, the system's folder dialog over the window, and only a folder chosen there is registered.
  A dialog closed without a choice answers null, and one dialog is open at a time (`TestOneFolderDialogIsOpenAtATime`).
  The page's own access to Wails' dialogs is not used: only `internal/desktop` opens one.
- A screen sends a change through `useWrite` in `frontend/src/write.ts`, which sends one at a time and keeps the reason the Go side refused it, shown as text.
- A control of an answer of the Go side, of a task or of an item of a plan, is drawn by `Controls` in `frontend/src/Controls.tsx`, enabled or disabled with its reason, and a disabled one sends nothing when it is pressed.
  It draws every control the status gives, and the status is never changed to fit the window.
  A form a control opens checks the control again when it is sent, and says its reason instead of sending while it is disabled.
- The task panel, the project panel and the panel of a plan item share `Panel`: it takes the focus when it opens, and Escape closes it unless an edit inside it took the key first, which ends the edit instead.
- `OpenExternal` opens `https` addresses only, with a host, without userinfo or control characters, and within a length limit.
  Every refusal is logged.
- The page can also reach the calls Wails itself offers a page, and alamino does not narrow those.
  The defence is the policy: only the app's own script runs.
- Only `frontend/src/core.ts` imports the generated bindings or `@wailsio/runtime` (ESLint `no-restricted-imports`), and screens use it through `useCore`.
  Tests give a screen a stand-in `Core` through `CoreProvider`, made by `standIn` in `frontend/src/test/core.ts`, which can also send a change.
- `@wailsio/runtime` must be the same release as the Wails Go module, because the two talk a private protocol (`TestTheRuntimeIsTheReleaseOfTheWailsModule`).
- `frontend/src/security.ts` keeps the window on the app: a click on an `https` link goes to `core.openExternal`, any other navigation is prevented, and dropped files are refused.
  ESLint forbids `dangerouslySetInnerHTML`, `innerHTML`, `outerHTML` and `insertAdjacentHTML`, because text from outside is shown as text.

## Markdown from outside

- `Markdown` in `frontend/src/Markdown.tsx` draws a Markdown text from outside, such as the text of a pull request, as React elements: `<Markdown text={body} headingLevel={3} />`, where `headingLevel` is the element a heading of the first level becomes.
  The Pull requests screen draws the description of a pull request with it, at `headingLevel={5}`.
- The text is read by a parser of the app's own, `frontend/src/markdownTree.ts` (blocks) and `frontend/src/markdownInline.ts` (marks in a line), as CommonMark 0.31.2 and GitHub's tables, task lists, struck text and bare `https` addresses.
  It has no runtime dependency, its tree has no node that holds markup, and every step is bounded: quotes, lists and inline marks nest at most 16 deep, a table has at most 64 columns, a short row is not filled cell by cell, and a run of openers with no end is read once.
- `frontend/src/markdownTree.test.ts` holds the reading to every example of the specification, through the dev-only package `commonmark-spec` and the HTML writer of `frontend/src/test/markdownHtml.ts`, which only the tests use.
  The examples it does not draw as the specification does are listed there with their reason (reference links, named references other than those of XML and `&nbsp;`, e-mail autolinks, bare addresses), and the list must stay exact.
  The same file reads a megabyte of each hostile shape within a bound.
- Raw HTML is found where the specification finds it and drawn as the text it is, muted in a dashed frame, never dropped: a comment can hide words from a reader on GitHub, and here nothing is hidden.
  An image is never loaded: its description is drawn, and opens the image in the system browser when its address may be opened.
- A link opens only an address `openable` accepts, which is what `OpenExternal` opens: `https://` written in full, with a host written in it, without a login, a control character or a `%` that starts no escape, within 2048 characters.
  `internal/bridge/testdata/addresses.json` says, for each address, whether `OpenExternal` takes it and what the window sends for it; `TestTheWindowOpensOnlyWhatOpenExternalTakes` and `frontend/src/Markdown.test.tsx` both run it, and a new kind of address goes in that table.
  It is drawn with no `href`, with the host the browser would go to beside its text (the punycode one for a name in another script) and its whole address as its title, and a click or Enter calls `core.openExternal` from `useCore`.
  The host is left out only when the text is the address itself with that host as the browser reads it (`showsHost`), and never for a host in punycode, so a look-alike name always shows what it is.
  A link inside a link is drawn as its text, and the reading makes none.
  Any other address is drawn as the link's text followed by the address as text.
- Every text goes through `written` in `frontend/src/written.ts`, which writes a control character or a direction override out as the command does (`\x1b`, `\u202e`).
- `frontend/src/Markdown.test.tsx` draws each construct, the golden bodies of `internal/result/testdata`, and hostile texts (`frontend/src/test/hostileMarkdown.ts`), whose elements and attributes it holds to the allow list of `frontend/src/test/markdownAllowed.ts`.
  A change that draws a new element or attribute changes that list on purpose.

## The window check

- `go run ./build windowcheck` builds the real interface, plants one inline script in its `index.html`, opens the real window and runs `cmd/windowcheck/probe.js` in the page.
  The probe tries each thing the policy forbids and reports what happened, and the program prints one line per check.
- The step then builds the check a second time with the `windowcheck_open` tag, which serves the same interface without the policy (`PolicyEnforced` in `internal/desktop/policy_open.go`).
  There every check marked `needsPolicy` must fail, and the others must still pass.
  That is the proof, on each system's own webview, that a check reads the window and not its own expectations.
  `TestTheChecksThatRestOnThePolicy` pins which checks are marked, so a new check is a decision about both builds.
- The app refuses to compile with that tag (`cmd/alamino-app/policy_open.go`), and the step ends by confirming it.
  Nothing but the second build of the check may ever carry the tag.
- Judge what happened, not what the webview reports about it, wherever the page can see it.
  The three webviews word their violation reports differently: Chromium reports a refused `data:` frame with an empty address, where WebKit gives the address.
  A cross-origin frame cannot be read, but `contentWindow.length` can, which is how the `data:` frame is judged.
- Without the policy a form aimed at the window would take the window away and the probe's answer with it, so the first form is aimed at a frame and the second one is sent only with the policy.
- On macOS quitting ends the process inside Wails with status 0, and `Run` never returns.
  A program that must leave with a status of its own does it in `Options.Ended`, as the window check does (`ending`), and never after `Run`.
- `window.ExecJS` is dropped when it is called before `Run`, so the probe is started from the `WindowRuntimeReady` event (`App.RunInPage`).
- WebKit reports the planted inline script as a violation of the page itself, so `ownViolations` leaves that one report out, once.
- When a check fails, the program prints every violation the page reported.
  Windows and Linux are only ever seen through CI, so that print is all there is to read a failure from.
- macOS does not run the page of a window while the screen is locked, so the check times out there.
  It is not a failure of the window.
- A new kind of content in the window, such as an image from a pull request, gets a new check in the probe in the same change.
- Markdown has its checks there, and the description of a pull request on the Pull requests screen is the one screen that draws it.
  The step builds `frontend/src/test/windowcheck.tsx` with `vite build --mode windowcheck` into `bin/windowcheck-page`, which never ships, and runs both builds with `-page` naming it.
  The program serves that folder beside the real page at `/windowcheck/`, and the probe imports it and draws `hostileMarkdown` with the real component under the real policy, before anything else it tries, so every violation until it ends is one the text caused.
  The text must draw only the allowed elements, run and load nothing, raise no violation, show its markup as text, and ask to open exactly `openableAddresses` when every link is pressed.
  Those checks rest on the component and not on the policy, so they must pass in both builds.
  The probe then puts the lines of that text that run or style (`hostileMarkup`) in the page as markup, which only the policy stops: that check is marked `needsPolicy`, and its failure without the policy shows the readings can see what they look for on that webview.
  Those lines load no page of their own: the whole text as markup, with its frames of the app, stopped the page answering without the policy on WebView2 and WebKitGTK.
  What the text would load goes to `http://localhost:9`, never to `refusedOrigin`, where the probe's own refused request, image and form go: a violation of the text's there would pass those checks in their place (`TestTheMarkdownOfTheCheckReachesNoOriginTheProbeWaitsOn`).
- The probe posts the part of its work it begins (`stage`), and a window that does not answer in time says which part it was in.

## The sandbox on Linux

- WebKitGTK starts its helper processes in a sandbox made by `bwrap`, which needs a user namespace.
  Ubuntu 23.10 and later allow one only to a program with an AppArmor profile, and without it WebKit ends the whole program with a trap.
- Never turn the sandbox off to make a window open.
  The archive ships a profile for the app at `/opt/alamino/alamino-app` (`build/linux/alamino.apparmor`), and `go run ./build apparmor` prints one for the programs built in a checkout.
  A profile names a program by its full path and never by a pattern that a stranger's file could match.
- `checkSandbox` in `internal/desktop` tries `bwrap` before the window is made, only where the system says it restricts user namespaces, and returns an error that names the fix.
  It never refuses a system on a guess: a system that restricts nothing is not tried.

## Colours

- The window is filled with the page's background colour before the stylesheet loads (`lightBackground`, `darkBackground`), and `TestTheWindowOpensInTheColourOfThePage` keeps them equal to `--color-background` in `frontend/src/styles/tokens.css`.
