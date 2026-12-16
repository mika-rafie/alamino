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
  Add a method only for a screen that needs it.
- `OpenExternal` opens `https` addresses only, with a host, without userinfo or control characters, and within a length limit.
  Every refusal is logged.
- The page can also reach the calls Wails itself offers a page, and alamino does not narrow those.
  The defence is the policy: only the app's own script runs.
- Only `frontend/src/core.ts` imports the generated bindings or `@wailsio/runtime` (ESLint `no-restricted-imports`), and screens use it through `useCore`.
  Tests give a screen a stand-in `Core` through `CoreProvider`.
- `@wailsio/runtime` must be the same release as the Wails Go module, because the two talk a private protocol (`TestTheRuntimeIsTheReleaseOfTheWailsModule`).
- `frontend/src/security.ts` keeps the window on the app: a click on an `https` link goes to `core.openExternal`, any other navigation is prevented, and dropped files are refused.
  ESLint forbids `dangerouslySetInnerHTML`, `innerHTML`, `outerHTML` and `insertAdjacentHTML`, because text from outside is shown as text.

## The window check

- `go run ./build windowcheck` builds the real interface, plants one inline script in its `index.html`, opens the real window and runs `cmd/windowcheck/probe.js` in the page.
  The probe tries each thing the policy forbids and reports what happened, and the program prints one line per check.
- Run the same build with the policy header removed and most checks fail.
  That is the proof that the check reads the window and not its own expectations, so repeat it when you change the probe.
- `window.ExecJS` is dropped when it is called before `Run`, so the probe is started from the `WindowRuntimeReady` event (`App.RunInPage`).
- WebKit reports the planted inline script as a violation of the page itself, so `ownViolations` leaves that one report out, once.
- A new kind of content in the window, such as rendered Markdown or an image from a pull request, gets a new check in the probe in the same change.

## Colours

- The window is filled with the page's background colour before the stylesheet loads (`lightBackground`, `darkBackground`), and `TestTheWindowOpensInTheColourOfThePage` keeps them equal to `--color-background` in `frontend/src/styles/tokens.css`.
