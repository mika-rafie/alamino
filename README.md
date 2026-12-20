# alamino

alamino is a desktop app with a command-line companion.
It has two jobs: tracking the tasks you are working on, and improving a tool you build by passing each change down a line of narrow roles while measuring its quality at every step.

The two programs are `alamino-app`, the window, and `alamino`, the command-line program.
They ship together, use the same code and read the same data.

## Status

alamino is being rebuilt in phases, and this page describes what is on `main` today.

| Phase | What it brings | State |
| --- | --- | --- |
| 0 | The app, its window, the command-line program, the build and the release | Done |
| 1 | Track: projects, the board, the backlog, plans, the work of your agents | In progress: projects and their setup recipe, the backlog, plans and the work of your agents from the command, and the board, the backlog, projects, plans, sessions and recipes in the app |
| 2 | Quality scores per commit: CRAP, duplication, mutation testing, coverage | Done: the tools are set up and a project is measured from the command and from the Quality screen of the app |
| 3 | The role pipeline with two roles, ending in a pull request you approve in the app | In progress: a task starts a card whose roles run down their pack, from the command and in the app while it is open, the pull request of a card is opened, shown, sent back, updated from its base and approved from the command, and opened, shown and approved from the Pull requests screen of the app, and a card ends by a merge, a drop or a pull request closed on GitHub |
| 4 | The four-role and six-role pipelines | Planned |

What works today:

- The app opens its window on the board: each project with its tasks, lane by lane, and the work of your agents in it, branch by branch.
  It shows what `alamino status` prints, and a change made with the command appears in the window without a restart.
- In the window you add a task in the Backlog, which lists the tasks as `alamino task list` does, and you open a task from its card or its row to read it and to close it as done or dropped.
  A control the status of the task disables says why, as `alamino task show` does.
- In Projects you register a project from a checkout you choose in the system's folder dialog, and you open a project to read the structure alamino read of it, to change its mission, its pull request title convention and its plan file names, to refresh it and to remove it.
  Each does what the matching `alamino project` command does.
- In Plans you read the plan files of your projects, as `alamino plan list` reads them, each cut into its items, and you open an item to read it and to add it to the backlog as a task.
- The app looks at the sessions of your agents when it opens and every five minutes, as `alamino session capture` does, and in Sessions you list them, as `alamino session list` does, and look again.
- In Recipes you read the setup recipe of a project, as `alamino recipe show` prints it, change the commands of its folders and the files it copies, compare it with the proposal and go back to it, and confirm it after reading what that allows.
  You check it there as `alamino recipe check` does, see each command as it runs, and stop the check.
  A check that `alamino recipe check` runs shows there too, and the window offers no second one until it ends.
- In Quality you set up the quality tools, after reading what the setup reaches, and you measure a project, as `alamino tools setup` and `alamino quality measure` do, see each step as it runs, and stop either.
  It shows the tools as `alamino tools status` does, and the scores of each project commit by commit as `alamino quality show` does, with a score that was not taken said as such.
  A setup or a measurement that the command runs shows there too, and the window starts none until it ends.
- In the window you start a task of the backlog, after reading what starting exposes, with the pack you choose, answer the question a role asked in a box under it, and run again a step that failed, as `alamino task start`, `alamino card answer` and `alamino card retry` do.
  What waits on you on the board leads to the box that answers a question, and to the pull request that waits for your approval.
- In Pull requests you read the pull request of a card as `alamino pr show` prints it: its title and description, its files, the checks on its head, alamino's own test run, and the workflow runs of its merge commit once it is merged.
  You open it there as `alamino pr open` does, see each step as it runs, and stop it, and you approve it after reading the branch it merges into and the subject of its commit.
  You send the card back there with your comment, and update it from its base, seeing each step and stopping it, as `alamino pr send-back` and `alamino pr update` do.
- The window's footer shows the version it was built from, and `alamino version` prints the same version.
- `alamino project add` registers a project and reads its structure, as described under [Use](#use).
- `alamino recipe show` proposes how a fresh copy of a project is installed, tested and linted, and `alamino recipe set` makes the recipe yours.
  `alamino recipe confirm` lets alamino run it as it is, and `alamino recipe check` tries it in a fresh working tree of the project.
- `alamino task` keeps a backlog of tasks for each project, and `alamino status` prints where every task stands.
- `alamino plan list` reads the plan files of a project, and an item of a plan becomes a task.
- `alamino session capture` finds the sessions you ran with Claude Code, Codex or Copilot in your projects, and `alamino status` shows them branch by branch.
- `alamino tools setup` sets up the three tools alamino measures quality with, and `alamino tools status` says what they still miss.
- `alamino quality measure` measures a project at the head of its default branch, and `alamino quality show` shows its scores commit by commit.
- `alamino task start` starts a card of a task, and its roles run down their pack, one turn after the other, while the app is open or while `alamino card run` runs.
  `alamino task show` says where the card stands, `alamino card turns` lists each turn of its roles, and `alamino card answer` and `alamino card retry` answer a role that asked a question and run again what failed.
- `alamino pr open` opens the pull request of a card that went down its whole pack, `alamino pr show` shows it as GitHub has it, and `alamino pr approve` merges it.
  `alamino pr send-back` sends the card back to its pack with your comment, `alamino pr update` brings the default branch into it, and `alamino pr open` then brings the pull request up to date.
- `alamino task drop` ends the card of a started task, a pull request closed on GitHub ends its card too, and `alamino card sweep` removes what an end that was cut short left.

alamino used to be a gate in front of `git push`.
That product has been removed from this repository.

## Install

macOS is the system the app is used on and checked by hand.
Windows and Linux are built, tested and run by CI on every change, and by nobody's hands so far.

Releases are published on the [Releases page](https://github.com/mika-rafie/alamino/releases).
Each release holds one archive per system and a `checksums.txt`.
If there is no release for your system yet, build from source: the steps are given for each system below.

| System | Archive |
| --- | --- |
| macOS 13 or later, Apple silicon and Intel | `alamino-<version>-macos-universal.zip` |
| Windows 10 and 11, x64 | `alamino-<version>-windows-amd64.zip` |
| Linux, x86-64 | `alamino-<version>-linux-amd64.tar.gz` |
| Linux, arm64 | `alamino-<version>-linux-arm64.tar.gz` |

### macOS

#### From a release

Download `alamino-<version>-macos-universal.zip` and `checksums.txt` into one folder, then run this in that folder:

```sh
shasum -a 256 --ignore-missing -c checksums.txt
unzip alamino-*-macos-universal.zip
mv alamino.app /Applications/
```

The first command must print `OK` next to the archive's name.

The app is signed ad hoc.
It is not signed with an Apple Developer ID and it is not notarized, so macOS refuses to open a copy that was downloaded with a browser.
Remove the mark the browser left on it, once:

```sh
xattr -dr com.apple.quarantine /Applications/alamino.app
```

Then open alamino from Launchpad, Spotlight or the Applications folder.

The command-line program is inside the app.
Link it into a folder that is on your `PATH`:

```sh
sudo mkdir -p /usr/local/bin
sudo ln -sf /Applications/alamino.app/Contents/MacOS/alamino /usr/local/bin/alamino
alamino version
```

#### From source

You need:

- the Xcode Command Line Tools, for the C compiler and `codesign`: `xcode-select --install`
- [Go](https://go.dev/dl/) 1.26 or later, which fetches the exact toolchain named in `go.mod` by itself
- [Node.js](https://nodejs.org/) 26 or later
- [pnpm](https://pnpm.io/installation) 11

```sh
git clone https://github.com/mika-rafie/alamino.git
cd alamino
make app
cp -R bin/alamino.app /Applications/
```

An app built on your own Mac carries no quarantine mark, so it opens without the `xattr` step.
It is built for your Mac's processor only, and the command-line program is linked the same way as above.

### Windows

The window is drawn by the WebView2 Runtime.
It is part of Windows 11, and most Windows 10 machines already have it.
If it is missing, install the Evergreen Runtime from [Microsoft](https://developer.microsoft.com/microsoft-edge/webview2/).

Running the roles of a card needs [Git for Windows](https://gitforwindows.org/).
The commands a role runs to take, finish and hand on its work are `#!/bin/sh` scripts, which run in its Git Bash.

#### From a release

Download `alamino-<version>-windows-amd64.zip` and `checksums.txt` into one folder, then run this in PowerShell in that folder:

```powershell
$archive = (Get-Item .\alamino-*-windows-amd64.zip).Name
(Get-FileHash $archive -Algorithm SHA256).Hash.ToLower()
Select-String -Path .\checksums.txt -Pattern $archive -SimpleMatch
```

The first line printed must be the same as the start of the second.
Then unpack the archive and start the app:

```powershell
Unblock-File $archive
Expand-Archive $archive -DestinationPath "$env:LOCALAPPDATA\Programs"
& "$env:LOCALAPPDATA\Programs\alamino\alamino-app.exe"
```

The programs are not code-signed.
`Unblock-File` removes the mark the browser left on the archive.
Without it, Windows shows "Windows protected your PC" on the first start: choose "More info", then "Run anyway".

The command-line program is `alamino.exe`, in the same folder.
Add that folder to your `PATH`, then open a new terminal:

```powershell
$folder = "$env:LOCALAPPDATA\Programs\alamino"
[Environment]::SetEnvironmentVariable("Path", [Environment]::GetEnvironmentVariable("Path", "User") + ";$folder", "User")
```

```powershell
alamino version
```

#### From source

You need [Git](https://git-scm.com/download/win), [Go](https://go.dev/dl/) 1.26 or later, [Node.js](https://nodejs.org/) 26 or later and [pnpm](https://pnpm.io/installation) 11.
The app needs no C compiler on Windows.

```powershell
git clone https://github.com/mika-rafie/alamino.git
cd alamino
go run ./build app
```

This writes `bin\alamino-app.exe` and `bin\alamino.exe`.
Keep the two files in one folder.

### Linux

The window is drawn by GTK 4 and WebKitGTK 6.0.
On Ubuntu 24.04 or later and Debian 13 or later:

```sh
sudo apt install libgtk-4-1 libwebkitgtk-6.0-4
```

Other distributions carry the same two libraries under their own names, for example `gtk4` and `webkitgtk6.0` on Fedora.
Only the Ubuntu names are checked by CI.

#### From a release

Download the archive for your processor and `checksums.txt` into one folder, then run this in that folder:

```sh
sha256sum --ignore-missing -c checksums.txt
sudo tar -xzf alamino-*-linux-*.tar.gz -C /opt --no-same-owner
sudo ln -sf /opt/alamino/alamino /usr/local/bin/alamino
sudo install -Dm644 /opt/alamino/alamino.desktop /usr/local/share/applications/alamino.desktop
```

The first command must print `OK` next to the archive's name.
The second puts the app in `/opt/alamino`, a folder only root can write to.
The last one adds alamino to your desktop's application menu.

On Ubuntu 23.10 or later, and on systems built on it, run these two commands as well:

```sh
sudo install -m 644 /opt/alamino/alamino.apparmor /etc/apparmor.d/alamino-app
sudo apparmor_parser -r /etc/apparmor.d/alamino-app
```

Those systems let a program set up a user namespace only when an AppArmor profile allows it, and the sandbox of the webview needs one.
The profile allows `/opt/alamino/alamino-app` that one thing and confines it in no other way.
Without it the app stops at start and says why in `~/.alamino/logs/app.log`.
A system without that rule needs no profile.

Start the app from the application menu, or directly:

```sh
/opt/alamino/alamino-app
```

The command-line program answers:

```sh
alamino version
```

To update, run the same commands on the new archive.
CI installs the archive with these same commands on Ubuntu 24.04 and opens the app's window there.

#### From source

You need [Go](https://go.dev/dl/) 1.26 or later, [Node.js](https://nodejs.org/) 26 or later, [pnpm](https://pnpm.io/installation) 11, and the C compiler and headers the window is built against:

```sh
sudo apt install build-essential pkg-config libgtk-4-dev libwebkitgtk-6.0-dev
git clone https://github.com/mika-rafie/alamino.git
cd alamino
go run ./build package
```

This writes the archive for your processor into `dist/`.
Install it with the commands of "From a release", from the `tar` line on, with `dist/alamino-*-linux-*.tar.gz` as the archive.

### Where alamino keeps its data

Everything alamino writes goes into one folder: `~/.alamino`, which is `%USERPROFILE%\.alamino` on Windows.
Set `ALAMINO_HOME` to use another folder.
It holds the database, `alamino.sqlite`, the clone of each project you register, under `clones/`, the working tree of a recipe check or a measurement while it runs, under `checks/` and `measures/`, the worktree of each started task, under `cards/`, the commands its roles run, under `helpers/`, what mutator keeps from one measurement to the next, under `quality/`, the quality tools with their Python environment and their grammars, under `tools/`, and the logs.
The database holds what you tell alamino, your projects, the setup recipes you changed or confirmed with what came of their last check, the scores of each measurement, and the tasks you type, the text of the plan files it read in your checkouts, and where and when your agents worked in your projects.
The folder, the database and the logs are readable by your user only.

### Uninstall

Remove the app (`/Applications/alamino.app`, `%LOCALAPPDATA%\Programs\alamino` or `/opt/alamino`), the link or `PATH` entry you added for the command-line program, and the data folder.
On Linux, also remove `/usr/local/share/applications/alamino.desktop`, and `/etc/apparmor.d/alamino-app` if you installed it.

## Use

### Register a project

A project is a repository on GitHub, registered from your own checkout of it.
Run this inside the checkout:

```sh
alamino project add
```

alamino reads the `origin` address of the checkout, makes its own clone under its data folder, and fetches the default branch with your git credentials.
From that branch it reads the structure of the project: its languages, its units (the folders with a manifest of their own, such as a `package.json` or a `pyproject.toml`), the frameworks each unit is built on, its tests and its CI workflows.
From the history it reads how the project writes its pull request titles: as conventional commits, or with a prefix of its own such as `backend:`.

Your checkout is only read.
Nothing is fetched into it and nothing is written to it.

| Command | What it does |
| --- | --- |
| `alamino project add [path]` | Registers the repository the checkout at `path`, or the current folder, was cloned from. `--name` gives it a short name other than the repository's, and `--mission` a short text on what it is for. |
| `alamino project list` | Lists the projects. |
| `alamino project show <project>` | Shows a project and the structure read from it. |
| `alamino project refresh <project>` | Fetches the default branch again and reads the structure it has now. |
| `alamino project set <project>` | Changes what you decide: `--mission "..."`, `--title conventional`, `--title prefix --prefix backend --prefix frontend`, or the names of your plan files with `--plans`, described under [Read your plans](#read-your-plans). |
| `alamino project remove <project>` | Forgets the project and deletes alamino's clone of it and its tasks. Your checkout and the repository on GitHub are not touched. A project that still has open tasks is removed only with `--with-tasks`. |

A project goes by its name or by the `owner/name` of its repository.
`list` and `show` print JSON with `--json`.

alamino reads Python, JavaScript, TypeScript and Go.
A language is one entry of one table, and [CONTRIBUTING.md](CONTRIBUTING.md#adding-a-language-or-a-framework) says how to add one.

### Look at the setup recipe

A setup recipe says how a fresh copy of a project is made ready for work: the commands that install, test and lint each of its folders, and the files git does not track that are copied in from your checkout, such as a settings file.
Every registered project has one.
alamino proposes it from what it read of the repository: a folder for each unit, with the commands of the tool whose lockfile is in that folder.
Where a CI workflow of the project runs a plain command of that tool in that folder, the command of the workflow is proposed, because it is what the project is known to pass.

```sh
alamino recipe show
```

```text
shop: the proposed recipe, read from commit 4f0c2d9a1b3e. You changed nothing, so it follows the repository.
Not confirmed: nothing of it runs until you confirm it.

api
  install  uv sync --locked
  test     uv run pytest
  lint     uv run ruff check .

web
  install  pnpm install --frozen-lockfile
  test     pnpm test
  lint     pnpm lint

No file is copied from your checkout.

You can
  Confirm  alamino recipe confirm --project shop

You cannot
  Check           This recipe is not confirmed. A shell runs its commands, so you read them and confirm them first.
  Stop the check  No check of this recipe is running.
```

While you change nothing, the proposal is made again from the repository as it was last read, so it follows the lockfiles and the workflows.
Once you change a part, the whole recipe is yours and stays as you left it, until `alamino recipe reset` takes the proposal again:

```sh
alamino recipe set --folder api --install "uv sync --locked --all-extras"
alamino recipe set --copy api/.env
```

alamino proposes no file to copy, because which of them the tests need is yours to say.
`alamino recipe files` lists the files git ignores in your checkout, which is where such a file is found.
A file is named by its exact path from the top of the repository, and a pattern is refused.

The recipe is kept in alamino's database and never in the repository.

### Confirm and check the recipe

Nothing of a recipe runs until you confirm it as it is.
`alamino recipe confirm` prints the recipe, what confirming it allows, and the command that confirms it:

```text
If this is the recipe you want run, confirm it as it is shown here:
  alamino recipe confirm --project shop 3e9b0c41d7a25f68
```

The last word is a fingerprint of the recipe you were shown.
A recipe that changed since has another one and is not confirmed, so what you confirm is what you read.
Any change to the recipe asks for the confirmation again.
A proposed recipe that you confirm becomes yours, and no longer follows the repository.

`alamino recipe check` then tries the confirmed recipe in a fresh working tree of the default branch, as alamino last fetched it.
It copies the files of the recipe in from your checkout, runs the installs of every folder, then the tests and the lints of each folder whose installs passed, and removes the tree:

```text
Checking the recipe of shop in a fresh working tree of commit 4f0c2d9a1b3e.
What the commands print goes to /Users/you/.alamino/logs/check-1.log.

  passed     api  install  uv sync --locked  4.2s
  passed     api  test     uv run pytest  11.8s
  failed     api  lint     uv run ruff check .  exit 1  0.3s
  passed     web  install  pnpm install --frozen-lockfile  9.6s
  passed     web  test     pnpm test  6.1s
  passed     web  lint     pnpm lint  3.4s
```

A command may run for 30 minutes, and Ctrl-C stops the check.
What each command came to is kept until the recipe changes, and `alamino recipe show` prints it.
What the commands print is only in the log, which the next check of the project writes anew.
`alamino recipe check` exits with 1 when a command did not pass.
One check of a project runs at a time, from the command or from the app, and each shows that the other is checking.
A check is stopped where it runs: Ctrl-C stops the command's, and the app's own stop control, or quitting the app, stops the app's.

| Command | What it does |
| --- | --- |
| `alamino recipe show` | Shows the recipe of the project whose checkout you are in, or of the one named with `--project`. `--proposed` shows what alamino proposes now, whatever you made of it since. |
| `alamino recipe set` | Changes a part and leaves the rest: `--folder <path>` with `--install`, `--test` or `--lint`, each given once per command, `--drop-folder <path>`, or `--copy <path>`, given once per file. `--from <file>` stores a whole recipe, written as `show --json` prints it, and `--from -` reads it from standard input. |
| `alamino recipe reset` | Forgets your changes, so that the project has the proposed recipe again. |
| `alamino recipe files` | Lists the files git ignores in your checkout. A folder git ignores as a whole, such as an installed `node_modules`, is not looked into. |
| `alamino recipe confirm` | Prints the recipe and the command that confirms it. With the fingerprint it prints, confirms it. |
| `alamino recipe check` | Tries the confirmed recipe in a fresh working tree and keeps what came of each command. |

A command of a recipe is one line for a shell, and `--lint ""` leaves a step with no command.
`--copy` names all the files at once, in place of the ones named before, and `--copy ""` names none.
Each of them prints JSON with `--json`, apart from `confirm` without a fingerprint.

Recipes in the app shows the same recipe and makes the same changes, one at a time: a folder's commands are edited one per line, and a file to copy is picked from those git ignores in your checkout or typed by its exact path.
It confirms a recipe after showing what confirming allows, by the fingerprint of the recipe it showed, so a recipe changed in the meantime by the command is not confirmed in its place.
It checks a confirmed recipe as `alamino recipe check` does, with one line per command as it starts and ends, and a stop that ends the check and removes its tree; what the commands print stays in the log and is not shown.
While a check runs, from the command or from the app, the other one shows it and its Check says why it is not offered.
A whole recipe from JSON, `--from`, stays with the command.

alamino knows the commands of pnpm, yarn, bun, npm, uv, Poetry and Go.
A tool is one entry of the same table as the languages, and [CONTRIBUTING.md](CONTRIBUTING.md#adding-a-tool) says how to add one.

### Keep a backlog

A task is something you mean to do in a project.
It has a title on one line and, when there is more to say, a body of any length.
Run this inside the checkout of a registered project:

```sh
alamino task add "Show the total in the cart"
```

The task goes to the backlog of that project and gets a number.
It stays there until you close it, as done or as dropped:

```sh
alamino task done 1
```

`alamino status` prints the board: each project with its tasks, and for each task its status and what you can do with it now.

```text
shop  acme/shop
  ID  LANE     STATUS   YOU CAN     TASK
  2   Backlog  Backlog  done, drop  Fix the login redirect
  1   Done     Done     -           Show the total in the cart
```

| Command | What it does |
| --- | --- |
| `alamino task add <title>` | Adds a task to the project whose checkout you are in, or to the one named with `--project`. `--body "..."` takes the rest of what there is to say, and `--body -` reads it from standard input. `--plan-item <number>` makes the task from an item of a plan instead. |
| `alamino task list` | Lists the open tasks of every project, the oldest first. `--project` keeps one project, and `--all` adds the tasks that are done or dropped. |
| `alamino task show <number>` | Shows a task: its text, its status, the item of a plan it was made from, and for each thing you could do with it either the command to type or the reason it is not possible. |
| `alamino task done <number>` | Closes a task as done. It moves to the Done lane of the board. A started task is done when its pull request is merged instead. |
| `alamino task drop <number>` | Closes a task that will not be done. It leaves the board, and `alamino task list --all` still lists it. The card of a started task ends with it. |
| `alamino status` | Prints the board. `--project` keeps one project. The Done lane lists the last twenty tasks and counts the older ones. |

A closed task stays closed.
A task whose pull request is open is not closed: approve the pull request, or close it on GitHub, which drops the task once alamino sees it closed.
`add`, `list`, `show` and `status` print JSON with `--json`, which is the form for a program or an agent to read.

The status of a task is never stored.
One function works it out from what is recorded, together with what can be done and the reason for what cannot, and the command and the app both show its answer.

A started task has a card, which goes down the roles of a pack.
A task that has a card is shown with its line of steps: one step per role of its pack, then the pull request, then the approval, each done, current, waiting on you, failed or not reached.
`alamino status` lists what waits on you across the projects first, such as a question a role asked, then the cards of each project with their steps, and the board has a lane for each role of the packs of its cards.
`alamino task show` and the task panel of the app show the steps of the task's card.
Once its pull request is open, the card is in review: it waits for your approval, and is listed with what waits on you, unless something alamino recorded holds Approve back, such as its own test run that did not pass, which the approval step then says.
What only GitHub knows, such as the checks, is read by `alamino pr show` and `alamino pr approve`, and not on every look at the board.
A card sent back from its pull request has every role step and the pull request step open again, and one whose update from base conflicts has them open from the role that writes the change.
Once it went down its pack again, the card is at the pull request step until the pull request shows its new head.
A task done by a merge says merged, and a task dropped because its pull request was closed on GitHub says so.

### Run a task down its roles

A task of a project whose recipe you confirmed can be started.
Starting it makes a card: a branch of alamino's clone with a worktree under `cards/`, which the roles of a pack work in one after the other.
The pack is `two-pack` unless you name another with `--pack`.

```sh
alamino task start 2
alamino card run
```

The worktree is first made ready with the recipe: the files it copies are copied, and its install commands run.
Then each role runs as a coding agent in the worktree, with the pack's own prompt, and hands its work on to the next role with the commands its role file names.
alamino reads what the role recorded after each turn: the next role runs, or the same role is resumed for its audit, or the card waits for you.
A card stops when it went down the whole pack, when a role asks you a question, or when a step failed.

The app runs the cards while it is open, and `alamino card run` runs them in a terminal until none has anything to run, or until Ctrl-C with `--watch`.
While they run, alamino asks GitHub every 5 minutes how the pull requests of the cards in review stand, in the app and with `--watch`, so a pull request merged or closed there ends its card.
One program runs them at a time: `alamino card run` is refused while the app is open, and the app takes up a card you started with the command.
A turn runs for an hour at most, and two run at one time across the cards; `--max-wall-time` and `--max-running` change that for `alamino card run`.
A turn that alamino stopped when it quit is resumed when the cards run again.
alamino stops every process still running in a card's worktree when a turn ends, when the cards start running after alamino stopped, and before a turn that follows one that did not end by itself, so two agents never work in one worktree.
That includes a shell or an editor of yours standing in that folder: open the worktree from somewhere else, or copy it.
When the processes cannot be looked at, the turn does not start and waits for Retry.
A role that ends its turns without handing its work on, finishing it or asking anything is resumed five times in a row at most, and then its step failed and waits for Retry.

| Command | What it does |
| --- | --- |
| `alamino task start <number>` | Starts a card of a task. `--pack` names the pack. |
| `alamino card run` | Runs the cards in the foreground until none has anything to run. `--watch` goes on until Ctrl-C. |
| `alamino card turns <number>` | Lists each turn of the roles of a started task: its role, why it ran, how it ended, how long it ran and the tokens its agent reported, then the sums of each role. |
| `alamino card answer <number> <answer>` | Answers the question a role asked. The role is resumed with it, or starts again with the question and the answer on an agent that cannot resume. |
| `alamino card retry <number>` | Runs again the preparation of the worktree or the turn that failed. |
| `alamino card sweep` | Removes what the cards that ended left, when their end was cut short, and lists what stands under `cards/` with no card recorded for it, which it leaves. `--json` prints it as JSON. |

`alamino task show` prints where the card stands: its worktree, what runs, the steps of its line with why a turn is queued or failed, and the question waited on.
The control that moves a card, Answer or Retry, is on the step it is at.
A card ends when its pull request is merged, when its task is dropped, or when its pull request is closed on GitHub without a merge, which drops its task.
Its worktree, with the files the recipe copied into it, and its branch in alamino's clone are removed then, the processes still running in the worktree are stopped, and its last commit is kept under the tag `archive/<branch>`.
A started task is done only by the merge of its pull request, and is not dropped while a turn of its roles runs or waits for a slot, or while its pull request is being opened or is open.
A turn that alamino left running when it was killed does not hold the drop back: the drop stops what is left of it.
The program that runs the cards removes what an end cut short left when it starts and every 10 minutes, and `alamino card sweep` does it at once.
It touches only the worktrees and branches alamino recorded for cards, and a folder under `cards/` that no card is recorded for is listed and left.
`task start`, `card turns`, `card answer` and `card retry` print JSON with `--json`.

In the window, Start on a task of the backlog opens a form in the panel of the task with the notice `alamino task start` prints and the packs, `two-pack` chosen.
A question waits under What waits on you, on the board and in the panel, with a box that answers it, and Retry is on the step that failed.

### Read your plans

A plan file is a Markdown file of your checkout in which you wrote what you mean to do.
alamino finds the files named `*_plan.md` or `*next_step*.md`, up to four folders deep, and cuts each into its sections.
A section is an item: a heading and the text under it.

```sh
alamino plan list
```

```text
shop
  shop_plan.md: Shop revamp
    ID  TASKS      MISSING PATHS  ITEM
    1   -          1              Context
    2   -          -              Delivery
    3   1 Backlog  -                Phase 1: the cart
    4   -          -                Phase 2: the checkout
```

An item becomes a task of the backlog, with the title of the item as its title and the text of the item as its body:

```sh
alamino task add --plan-item 4
```

The task remembers the item it came from, and the item lists its tasks.
An item makes one task at a time: it can become a task again once the first is closed.

The files stay yours and stay what counts.
alamino only reads them, and it reads them again each time you run `alamino plan list`, and each time you open Plans in the app or ask it to read them again, so the list is the files as they are now.
An item keeps its number as long as its file keeps its name, and its heading and the headings it sits under keep their words.
An item that left its file is forgotten, unless a task was made from it: then it stays listed, marked as no longer in the file.

MISSING PATHS counts the paths an item names between backticks that are not in the checkout, gone since the plan was written or not made yet.
`alamino plan show` lists them.

| Command | What it does |
| --- | --- |
| `alamino plan list` | Reads the plan files of every project again and lists their items with the tasks made from them. `--project` keeps one project. |
| `alamino plan show <number>` | Shows an item as it was last read: its text, its tasks, the paths it names that are not in the checkout, and whether it can become a task. |
| `alamino task add --plan-item <number>` | Makes a task from an item. |
| `alamino project set <project> --plans <pattern>` | Chooses the names a plan file goes by, given once per pattern. `--default-plans` goes back to the two names above. |

A pattern with no slash is matched against the name of a file wherever it is, such as `*_plan.md`, and one with a slash against its path from the top of the checkout, such as `docs/plans/*.md`.
Folders whose name starts with a dot, and folders of dependencies or of build output such as `node_modules`, are not searched.
A file larger than 1 MB is not read, and `alamino plan list` says so under "Left out".
`list` and `show` print JSON with `--json`.

### See what your agents did

Claude Code, Codex and Copilot each keep a file of every session you run with them.
alamino reads from those files where a session ran and when, and keeps the sessions that worked in a registered project:

```sh
alamino session capture
```

```text
Sessions the agents kept since 2026-05-01 09:00
  found                      6
  in a registered project    4
  stored for the first time  4
alamino session list shows them, and alamino status shows them branch by branch.
```

A session that is stored already is brought up to date and not stored again, so run the command as often as you like.
`alamino status` then shows, under the tasks of each project, the branches your agents worked on:

```text
shop  acme/shop
  ID  LANE     STATUS   YOU CAN     TASK
  2   Backlog  Backlog  done, drop  Fix the login redirect
  Captured agent work
    BRANCH  AGENTS           SESSIONS  LAST ACTIVE       LAST SESSION FILE
    cart    claude, copilot  3         2026-05-08 08:40  /home/you/.copilot/session-state/4e5f/events.jsonl
    main    claude           1         2026-05-06 17:12  /home/you/.claude/projects/-home-you-shop/0a1b.jsonl
```

A session belongs to a project when it worked in the checkout you registered, in another working tree of it, or in another clone of the same repository.
An agent records the branch of the folder a session was started in.
So a session started inside the project is counted under its branch, once for each branch it saw, and a session started in another place that only came to work in the project is counted under `-`, for no branch.

alamino keeps the folder, the branch, the moments and the path of the session file, so you can find the session again.
It keeps nothing of what was said in a session.

| Command | What it does |
| --- | --- |
| `alamino session capture` | Looks at the sessions of the last 7 days and stores the ones of your projects. `--days` looks further back, or less far. |
| `alamino session list` | Lists the stored sessions, the last active first, a line for each session on each branch. `--project` keeps one project, and `--all` lists more than the last 50. |
| `alamino status` | Prints the board, with the last ten branches your agents worked on under the tasks of each project. |

`capture` and `list` print JSON with `--json`.

The app looks at the sessions of the last 7 days when its window opens, and again five minutes after each look ends, so the board keeps up without the command.
Sessions in the app lists them as `alamino session list` does, says what the last look found and which agent could not be read, and looks again when you ask.

### Set up the quality tools

alamino measures the quality of a project with three tools it carries in its programs.
[crapper](https://github.com/unclebob/crapper) scores each function by its complexity and how much of it the tests cover, [dryer](https://github.com/unclebob/dryer) finds functions shaped like another, and [mutator](https://github.com/unclebob/mutator) changes the code one place at a time to find what the tests do not notice.
They read Python, JavaScript, TypeScript and Go.

They are Python programs, and they need Python 3.11 or later on your machine.
alamino looks for `python3.14` down to `python3.11`, then `python3` and `python`, on your `PATH`, or `py -3` on Windows.
Set `ALAMINO_PYTHON` to the path of an interpreter to use that one.

The tools parse code with tree-sitter, which comes as two packages from PyPI and a set of grammars.
Neither comes with alamino, so you set them up once:

```sh
alamino tools setup
```

```text
Before it runs
  Setting up the tools makes a Python environment under alamino's own folder, from the Python on this machine.
  It installs two packages into it from PyPI, tree-sitter 0.27.0 and tree-sitter-language-pack 1.29.0, each checked against the hashes alamino carries.
  It fetches the grammars the tools parse with from the releases of tree-sitter-language-pack on GitHub, and keeps them in alamino's folder.
  It is the only time alamino reaches PyPI or that host, and the tools fetch nothing when they measure.

  done     make the Python environment from /usr/local/bin/python3.12 (Python 3.12.8)  1.6s
  done     install the pinned packages  1.7s
  done     write out the tools  0.0s
  done     fetch the grammars of python, javascript, typescript, tsx, go  6.3s

The quality tools: set up.
  Python    3.12.8 (/usr/local/bin/python3.12)
  Grammars  go, javascript, python, tsx, typescript
  Set up    2026-05-08 09:12
  Folder    /Users/you/.alamino/tools

What the last setup printed is in /Users/you/.alamino/logs/tools.log.

You cannot
  Set up the tools  The tools are set up, and nothing is missing.
  Stop the setup    No setup of the tools is running.
```

Each step is done only when it is missing, so running the setup again after one that stopped picks up where it was.
The packages are installed from wheels only, each checked against its hash, and the grammars are kept under `tools/` in the data folder, never in your cache folder.
`alamino tools status` says whether the tools are set up and what they still miss, and changes nothing.
Both print JSON with `--json`.
Quality in the app shows the same and sets the tools up the same way, after showing the same notice, and stops a setup it started.

The language pack has wheels for macOS 15 or later, for Linux with glibc 2.34 or later, and for Windows, on x86-64 and arm64.
On an older system the setup stops at the install, says so, and the tools stay unset.

### Measure quality

A measurement scores a project at the commit alamino last fetched of its default branch.
It needs the tools set up, the structure of the project read, and its recipe confirmed, because it runs the recipe's commands first.

```sh
alamino quality measure
```

```text
Measuring shop at commit 4f0c2d9a1b3e in a fresh working tree.
What the commands and the tools print goes to /Users/you/.alamino/logs/measure-1.log.

  passed     api  install  uv sync --locked  2.1s
  passed     api  test     uv run pytest  4.0s
  passed     api  lint     uv run ruff check .  0.2s
  passed          tool     crapper  9.8s
  passed          tool     dryer  1.3s
  passed          tool     mutator  exit 3  41.7s

commit 4f0c2d9a1b3e, measured 2026-05-08 09:30.
  Files       38 measured
  CRAP        worst 42.0, 3 of 211 functions above 10
  Duplicates  2 pairs
  Mutation    57 killed, 4 lived, 6 places no test runs, in 2 files
  Coverage    81.4% (1907 of 2343 statements and lines)
  Tests       1 passed, 0 did not, of the test commands of the recipe
```

It makes a fresh working tree of that commit under the data folder, copies the files of the recipe into it, and runs the recipe's installs, tests and lints there.
Then it runs the three tools, one after the other, from the top of the tree:

- crapper runs the tests of each part with coverage, and scores each function.
- dryer compares the functions of each language.
- mutator changes the functions of the files the commit changed, one place at a time, and runs the tests against each change, at most four at once: for Go those of the file's package, and for the other languages the tests of its part, as `pytest` or `npm test` runs them.
  The next measurement tries again only what changed or lived, from the record mutator kept.

The tools are given the source files of the parts the survey found, and not the tests, the minified files, the files a program wrote (a first line such as `Code generated ... DO NOT EDIT`), or what is under `node_modules`, `vendor`, `docs` and the like.
They fetch nothing: the tests they run use what the recipe installed, and a coverage tool the project does not install is not fetched, so that language scores no coverage.
The tree is removed when the measurement ends, and a measurement that was stopped keeps nothing.

| Command | What it does |
| --- | --- |
| `alamino quality measure` | Measures the project. `--mutate` names the files for mutator to change in place of the ones the commit changed, and `--no-mutation` runs none. |
| `alamino quality show` | Shows the last measurement with the worst functions, the most alike and where a mutant lived, the scores of the ones before, and whether the project can be measured now. |

Both print JSON with `--json`.
Quality in the app shows the same scores, measures the same way with neither option, and stops a measurement it started; Ctrl-C stops one the command runs.
It compares a score with the measurement before only when both ran the same tools, and draws no score that was not taken.
One setup or measurement runs at a time, in either program.

### Open, update and approve the pull request of a card

A task started with a pack becomes a card: a branch of alamino's clone with a worktree under `cards/` in the data folder, where the roles of the pack take turns.
Once its last role handed off and no turn of it runs, the card's pull request can be opened.

```sh
alamino pr open 12
```

`alamino pr open` runs the recipe on the final commit of the card and measures it, as a measurement does, and measures the commit the card started from too when the tools are set up and it was not measured.
With the tools not set up, the recipe still runs and the scores are said to be not taken.
When the commit the card started from cannot be measured, an install broken there say, it is said to be not measured and the pull request still opens.
It writes the title in the project's convention and the text from what was recorded of the card: the task, what changed and who changed it, the risks, the testing, and what each role did, with the agent it ran on, the tokens it reported and how long it ran.
Then it pushes the card's branch from alamino's clone to GitHub and opens the pull request into the default branch.
When the push or the opening failed, running it again keeps the run of the final commit the first try took, as long as the recipe is the same and every command of it passed.
A branch with a commit that adds a file the recipe copies from your checkout is not pushed, and the command names the file.

`alamino pr show` asks GitHub how the pull request stands: its title, its head, whether it can be merged and the checks on its head, and once it is merged, the workflow runs of the merge commit.
`alamino pr approve` says what it would merge, the target branch and the subject of the commit, and merges only with `--yes`:

```text
Approve would merge pull request #3 of acme/shop into main, as one commit:

  subject  api: Keep the total of the cart (#3)
  head     5e3198e06eb0, the commit alamino showed and tested
  into     main, whose branch alamino/12-keep-the-total-of-the-cart is deleted on GitHub

A merge can start a deploy. To merge it, run:
  alamino pr approve 12 --yes
```

Approve merges the head commit alamino showed and tested, as one squashed commit, and nothing else: GitHub refuses the merge when the head moved.
It is disabled while a role of the card has it again, while the head is not that commit, while the pull request conflicts with its base, when alamino's own run of the recipe did not pass, and while a check on GitHub failed or has not finished.
A pull request with no check is not held back by checks.
Once it is merged, the card's worktree and its branch in alamino's clone are removed, its last commit is kept under the tag `archive/<branch>`, and its task is closed as done.
A merge made on GitHub is found the same way by the next `alamino pr show`, or by the program that runs the cards, which asks every 5 minutes.
A pull request closed on GitHub without a merge ends the card the same way and drops its task, and one reopened, or reopened and merged, after that is not taken up again.
`alamino pr send-back`, `alamino pr update` and `alamino pr open` ask GitHub first, so a pull request merged or closed there is not commented on, pushed to or written again: the command is refused, and the card ends as `alamino pr show` ends it.
Once the merge is done, `alamino pr approve` exits 0 even when what follows it failed: it says what was left, and the next `alamino pr show` finishes it.

While the pull request is open and no role has the card, two more things can be done with it.

```sh
alamino pr send-back 12 "Keep the old endpoint working for a release."
alamino pr update 12
```

`alamino pr send-back` posts your comment on the pull request, then gives the card back to the first role of its pack with the comment, and the card goes down the whole pack again on the same branch.
The comment can also come from a file with `--file`, or from standard input with `-`.
It reaches `gh` on its standard input and the role as data, and nothing in it is run.
When `gh` posted a comment and did not confirm it, the card is not sent back, and sending it back again with the same comment finds it and does not post it twice.

`alamino pr update` fetches the default branch into alamino's clone and merges it into the card's branch, unless the branch has it already.
A clean merge is made in alamino's clone, under the git identity you commit with, then tested and measured like the final commit, pushed, and the pull request shows it, with its title and text written again.
When the push or `gh` failed after such a merge, the next `alamino pr update` merges nothing, brings the pull request up to date with that merge, and says so.
A merge that conflicts is left in the card's worktree for the role that writes the change, and the card goes down the pack again from that role.
It waits while the card's worktree holds a change to a tracked file that no role committed: send the card back, and a role commits or undoes it.
A file git neither tracks nor ignores, such as a report a test run left, stays as it is, unless the default branch added, changed or removed a file at that path since the card parted from it.
An update that was stopped in the middle of a conflicting merge is undone by the next update or send back, which says so.

Once a card sent back or given a conflict went down its pack again, `alamino pr open` brings the pull request up to date: it runs the recipe on the new head and measures it, pushes it, writes the title and the text of the pull request again from what was recorded, and the pull request shows the new head.
So the tests, the scores and the risks in its text are of the commit Approve merges.
Approve waits until then.

| Command | What it does |
| --- | --- |
| `alamino pr open <task>` | Runs the recipe on the final commit, measures it, pushes the card's branch and opens its pull request, or brings an open one up to date. |
| `alamino pr show <task>` | Shows the pull request as GitHub has it now, and what you can do with it. |
| `alamino pr send-back <task> <comment>` | Comments on the pull request and sends the card back to its pack. |
| `alamino pr update <task>` | Merges the default branch into the card's branch, and pushes a clean merge to the pull request. |
| `alamino pr approve <task>` | Says what it would merge, and merges it with `--yes`. |

Each prints JSON with `--json`: `alamino pr approve` without `--yes` prints the pull request it would merge.

In the window, the Pull requests screen lists the started cards, and the steps of a card, what waits on you and the panel of a task lead to the pull request of one.
It shows what `alamino pr show` prints, asks GitHub when it opens and when you ask, and never in the background.
Open there shows each command and tool as it runs, then the push, and Stop opening stops it, as Ctrl-C stops `alamino pr open`.
Send back there asks for your comment, posts it as you typed it and sends the card back, as `alamino pr send-back` does, and says whether it posted the comment or found it posted by an earlier try.
Update from base there shows the merge, the commands and tools that test and measure a clean merge, and the push as they come, then what the update did: a clean merge and the pull request brought up to date, a conflict given to a role, nothing to merge, or a pull request brought up to date with a merge an earlier update made.
Stop the update stops it, as Ctrl-C stops `alamino pr update`, only where it leaves nothing half done: before anything is merged, or while the pull request is brought up to date with a merge already recorded, which the next update or Update the pull request finishes.
The steps of a card hold Send back and Update from base too, and lead to the Pull requests screen, where each is done and followed.
Approve shows the branch it merges into and the subject of its commit, as `alamino pr approve` says them, and merges that head under that subject only: a pull request that changed since it was shown is refused.

## Security notes

These are the risks that stay with you when you run alamino.
They are written down so they can be weighed.

What is true today:

- **The archives are not signed by a publisher.**
  The macOS app is signed ad hoc and not notarized, and the Windows programs are not code-signed.
  What ties a download to this repository is `checksums.txt` in the same release, so check it as shown above.
- **The window runs only the app's own script.**
  Its pages are files built into the program.
  Its content security policy allows no inline script, no inline style, no frame and no address outside the app.
  What the page can ask of the program is a fixed list, pinned by a test: the version, the board as `alamino status --json` prints it, the projects, the tasks, the plans, the sessions, the setup recipes, the quality tools and the scores as `alamino project list --json`, `alamino project show --json`, `alamino task list --json`, `alamino plan list --json`, `alamino plan show --json`, `alamino session list --json`, `alamino recipe show --json`, `alamino recipe files --json`, `alamino tools status --json` and `alamino quality show --json` print them, the pull request of a card as `alamino pr show --json` prints it, what confirming a recipe allows, what setting the tools up reaches, what starting a task exposes and the packs it can go down, opening an `https` address in your browser, and logging a policy violation.
  The page can change your data in the ways these commands offer: `alamino task add`, with `--plan-item` too, `alamino task done` and `alamino task drop`, `alamino project add`, `alamino project set`, `alamino project refresh` and `alamino project remove`, `alamino plan list`, which stores what it read, `alamino session capture`, which stores where and when your agents worked, `alamino recipe set`, `alamino recipe reset` and `alamino recipe confirm`, `alamino task start`, `alamino card answer` and `alamino card retry`, `alamino recipe check`, `alamino tools setup`, `alamino quality measure`, `alamino pr open` and `alamino pr update`, which it can also stop, `alamino pr send-back` and `alamino pr approve --yes`.
  Each goes through the same function as the command, which checks what it is given and refuses what the status of a task, of an item of a plan, of a recipe, of the tools or of a measurement disables.
  The page never sends the folder of a project: it asks the program to open the system's folder dialog, and only a folder you choose there is registered.
  Registering and refreshing a project read your checkout and run `git` to fetch from its origin, as the commands do.
  Reading the plans opens the plan files of your checkouts, as `alamino plan list` does, and runs no program.
  Looking at the sessions opens the files your agents keep and asks `git` which repository a folder belongs to, as `alamino session capture` does, and the page asks for it on its own when the window opens and every five minutes.
  Listing the files a recipe could copy asks `git` which files it ignores in your checkout, as `alamino recipe files` does, and reads only their names.
  The page confirms a recipe by the fingerprint of the one it drew, so a recipe changed behind it is refused.
  Checking a recipe runs its commands with a shell, as `alamino recipe check` does, only for a recipe you confirmed as it is, in a working tree under the data folder that is removed when the check ends, is stopped, or the app quits.
  The page is told each command as it starts and ends, and never what a command printed, which stays in the check's log, readable by your user only.
  Setting the tools up reaches PyPI and the releases of the language pack on GitHub, as `alamino tools setup` does, and the page starts it only after showing the same notice the command prints, and only when the status of the tools allows it.
  Measuring a project runs its confirmed recipe and its tests with the quality tools, as `alamino quality measure` does, in a working tree under the data folder that is removed when the measurement ends, is stopped, or the app quits.
  Quitting the app during a setup stops it, and the next setup does what it left; the page is told each step of either as it starts and ends, and never what it printed, which stays in its log.
  The page starts a task only after showing the notice `alamino task start` prints, and its roles then run as they do for the command.
  Showing a pull request runs `gh`, as `alamino pr show` does, when the screen opens and when you ask, and never in the background.
  Opening one runs the recipe and measures, pushes the card's branch and runs `gh`, as `alamino pr open` does, in a working tree under the data folder that is removed when the opening ends, is stopped, or the app quits; the page is told each step and never what a command printed.
  The page approves a pull request by the head commit and the subject it showed, and the program asks GitHub again first, so a pull request changed behind it is refused.
  Apart from those and from opening an address in your browser, nothing the page can ask runs a program, reads a file of your checkout or reaches the network.
  The program tells the page when its database changed, or when a check, a setup, a measurement or an opening started or ended, and the page then reads again what it shows; the message carries nothing else.
  `make windowcheck` opens the real window and checks each refusal, then opens it without the policy and checks that each of those checks fails there.
- **The window still carries the Wails runtime.**
  A script running in the page can reach what Wails itself offers a page, such as window control, the clipboard and dialogs, and alamino does not narrow that.
  The defence is the policy above: no script but the app's own ever runs in the page.
  Frames are forbidden outright because of advisory [GHSA-2p5f-2gx8-mh8m](https://github.com/advisories/GHSA-2p5f-2gx8-mh8m).
- **On Ubuntu, the app's AppArmor profile gives it back one thing Ubuntu holds back.**
  Ubuntu 23.10 and later let a program set up a user namespace only when a profile allows it, to shrink what a flaw in the kernel can be reached through.
  The profile in the archive allows it to `/opt/alamino/alamino-app`, because the sandbox of the webview is built on one, and confines the app in no other way.
  It names that one file, in a folder only root can write to, so no other program gains anything from it.
- **alamino keeps a copy of each project you register.**
  The clone under the data folder holds the default branch of the repository and its history, readable by your user only.
  `alamino project remove`, or removing the project in the window, deletes it.
  A password or a token written into an `origin` address is taken out before the address is stored, so the clone fetches with the credentials git finds itself, your SSH key or your credential helper.
- **alamino talks to the origin of a project you register, and to PyPI and GitHub only when you set up its quality tools.**
  `alamino project add` and `alamino project refresh`, and adding or refreshing a project in the window, run `git` to fetch the default branch from it, and so does `alamino pr update`.
  `alamino pr open` and `alamino pr update` push the branch of a card to it from alamino's clone, with the credentials git finds itself, only ever moving it forward, and nothing else is ever pushed.
  Your checkout is only read.
  `alamino tools setup`, and setting the tools up in the window, install `tree-sitter` and `tree-sitter-language-pack` from `pypi.org` with `pip`, and the language pack fetches its grammars from its releases on `github.com`.
  Nothing else reaches those places, and the setup runs only when you ask for it.
  When the tools measure, they are told to fetch nothing: the grammars are read from the data folder, and pip, uv, npm, yarn and Go are told to work offline.
  For Go that also covers the modules your `GOPRIVATE` or `GONOPROXY` names and the checksum database, which Go would otherwise reach past its proxy.
  There is no telemetry and no update check.
  The commands of a recipe you confirm are yours, and they reach what they reach, such as the registry a package manager installs from.
- **Text that comes from outside is printed as text.**
  A task, a plan, a file name or the name of a workflow can hold characters a terminal obeys, such as the ones that clear the screen.
  So can what GitHub says of a pull request, such as its title or the name of a check.
  The command prints those in their written form, such as `\x1b`, so what you see is what was typed and it does nothing.
  The window shows a task, the text of a plan, what a session file names, a question a role asked and what GitHub says of a pull request as plain text, and never as markup: a plan's Markdown is shown as it is written, not drawn.
  The description of a pull request is drawn from its Markdown by the window's own code, which builds no markup from it, loads no image and opens a link only in your browser.
  A task is kept exactly as it was typed, and nothing in it is ever run.
- **alamino reads the plan files of your checkouts and keeps their text.**
  `alamino plan list`, and Plans in the app, open the Markdown files of a registered checkout whose name matches a plan file name, committed or not, up to 1 MB each.
  Neither follows a link out of the checkout, writes anything there, or asks anything of git.
  The text of each file goes into the database, so that a task can point at the item it came from.
- **alamino reads where and when your agents worked, and nothing of what was said.**
  `alamino session capture`, and the app when its window opens and every five minutes while it is open, open the session files of Claude Code (`~/.claude/projects`, or `CLAUDE_CONFIG_DIR`), the index of Codex (`~/.codex/state_*.sqlite`, or `CODEX_HOME`) and the session files of Copilot (`~/.copilot/session-state`), and write to none of them.
  From each it takes the folder the agent was in, the branch it recorded and the time, and it takes nothing else: no prompt, no answer, no title and no command.
  To find those three it goes through a session file line by line, and what else a line holds is neither decoded nor kept.
  It stores those, the name the agent gives the session and the path of its file, for the sessions that worked in a registered project.
  For a folder outside your registered checkouts it asks git which repository the folder belongs to, which reads and writes nothing there.
  A session file is written by another program, so a name in it that holds a character a terminal obeys is not kept.
- **A setup recipe holds commands, and they run only once you confirm them.**
  The commands of a proposed recipe come from alamino's own table of tools and from the CI workflows of the repository.
  A line of a workflow is proposed only when it is plain words: one with a variable, a quote, a pipe or a redirection is left in the workflow.
  While you change nothing the recipe follows the repository, so a commit to the default branch can change what is proposed, and nothing proposed is run.
  Once you change it or confirm it, it is stored in the database, outside the repository, and no commit changes it.
  A command is printed in its written form like any other text from outside.
- **A confirmed recipe runs its commands with a shell, as you.**
  `alamino recipe check`, and Check in the app, run each one with `/bin/sh -c`, or `cmd.exe /d /s /c` on Windows, in a working tree under the data folder, with your environment and nothing to read on its input.
  The working tree is where a command starts, not a wall: a command can do whatever your user can.
  This is the one place alamino runs a line for a shell, and the reason you read a recipe and confirm it by its fingerprint.
  A change to the recipe takes the confirmation away.
- **A measurement runs your recipe and your tests, as you.**
  `alamino quality measure`, and Measure in the app, run the commands of the confirmed recipe as a check does, then the quality tools, which run the tests of the project again: with coverage, and once for each change mutator makes in a function.
  Like the recipe's commands, a test can do whatever your user can.
  What the commands and the tools print goes to `logs/measure-<project>.log`, readable by your user only; the database keeps the scores, the names of the worst functions and files, and what each command and tool came to.
- **A check copies the files you name into its working tree, and removes them with it.**
  Each file is copied by its exact path from your checkout, through a link to the file it points to, and written readable by your user only.
  The clone is told to ignore those paths, so nothing done in the tree takes them for new files.
  Their contents never enter the database.
  The tree, with the copies, is removed when the check ends, however it ends, and quitting the app during its check waits for the tree to go; if alamino itself is killed during a check, the tree stays under `checks/` until the next check of the project removes it.
  What the commands print goes to `logs/check-<project>.log`, readable by your user only, and it holds whatever a command prints, a copied file included; the database keeps only what each command came to, its exit code and how long it ran.
- **alamino asks git which files it ignores in your checkout, and reads none of them.**
  `alamino recipe files` runs `git ls-files` in the checkout of a project, which takes no lock and writes nothing there.
  A checkout can name a program that git starts when it looks at the files, its file system monitor, and alamino tells git not to start it.
  The names are printed and not stored.
  A file you name with `--copy` is stored by its path, and only a check of the recipe opens it, to copy it.
- **The quality tools run code that alamino did not write.**
  The three tools are copied into this repository at a pinned commit, with their licences, and run from the data folder with the Python you have.
  `pip` installs the two packages they need only when each file matches a hash alamino carries, and only from wheels, so no package builds anything on your machine.
  The grammars are libraries the language pack loads, and nothing checks them but the address they come from.
  The environment, the tools, the grammars and the log of the setup are under `tools/` and `logs/` in the data folder, readable by your user only.
- **alamino acts on GitHub with your login.**
  `alamino pr open`, `alamino pr show`, `alamino pr send-back`, `alamino pr update` and `alamino pr approve`, and Open, the Pull requests screen, Send back, Update from base and Approve in the app, run the `gh` command you are signed in with, from the data folder, on the project's own repository only, to open, read, comment on, bring up to date and merge the pull request of a card.
  A comment you send back is posted as you typed it, through `gh`'s standard input.
  While the cards run, in the app or with `alamino card run --watch`, alamino also reads the pull request of each card in review that way every 5 minutes, and changes nothing on GitHub.
  The text of a pull request is written from what alamino recorded of the card, and never holds a file the recipe copies: a branch with a commit that adds one is not pushed.
  A merge can start a deploy, so `alamino pr approve` merges only with `--yes`, and the app only after a confirmation that names the branch and the subject, only the head commit it showed and tested, and only while the status of the pull request allows it.
  An error from `gh` or `git` is shown with your home folder and any password in an address taken out.
- **Role agents run with their permission checks bypassed.**
  A role is a coding agent working alone in the worktree of a card, and it cannot stop to ask before each command.
  Whatever an agent can do with your user account, a role can do.
  Roles run only for a task you started, while the app is open or while `alamino card run` runs.
  `alamino task start`, and Start in the app, say so before the card starts.
- **Role agents can read the secrets you let the app copy.**
  When a card's worktree is made ready, the files the confirmed recipe names, such as an `.env`, are copied into it, readable by your user only, and its install commands run there with a shell, as a check runs them.
  The clone is told to ignore those paths, and their contents never enter the database or the window, but the agent working there can read them.
  What the install commands print goes to `logs/card-<number>-setup.log`, readable by your user only.
- **alamino stops what runs in the worktree of a card.**
  When a turn ends, when the cards start running after alamino stopped, before a turn that follows one that did not end by itself, and when a card ends, every process standing in the card's worktree under `cards/` is stopped, whoever started it, your own shell or editor in that folder included.
  A process standing anywhere else is never stopped, and neither is one that alamino itself runs at that moment.
- **The worktree of a card that ended and its copied files are removed with it.**
  A merge, a drop, or a pull request closed on GitHub ends a card, and its worktree under `cards/` goes then, with the files the recipe copied into it, and the processes still running in it are stopped.
  When that is cut short, the program that runs the cards finishes it when it starts and every 10 minutes, and `alamino card sweep` does it at once.
  Only the worktrees and branches alamino recorded for cards are removed, and only the processes running in those worktrees are stopped: a folder under `cards/` that no card is recorded for is listed and left.
- **A role hands its work on through alamino.**
  Each card is a branch of the app's clone with one working tree under `cards/` in the data folder, and its roles take turns there.
  The commands a role runs to take, finish and hand on work (`ready_for_next.sh` and the others) are scripts under `helpers/` in the data folder, readable by your user only, that run `alamino handoff`.
  They pass what a role writes to git as arguments, keep its handoffs and its questions in the database, and fetch nothing.
  A role pushes nothing: only `alamino pr open` and `alamino pr update` push the branch of a card.
- **alamino keeps how each turn of a role went, and nothing of what its agent said.**
  The database keeps the role, why it ran, the agent, its session, how it ended, how long it ran and the tokens it reported.
  What the agent printed goes to the live log of the turn under `logs/turns/`, readable by your user only.
  A question a role asks you and your answer are kept, since the role is given them.
- **Your tasks, your recipes, the text of your plan files and where your agents worked are in the database, as plain text.**
  Whoever can read your data folder can read them, and the folder and the database are readable by your user only.

What the role pipeline adds when the rest of it lands, in phase 3:

- **The app sends a card back and updates it from its base with your login.**
  Sending back and updating a pull request in the window will run `gh` and `git` as `alamino pr send-back` and `alamino pr update` do.

## Development

```sh
make app          # build the app and the command-line program into bin/
make run          # build, then open the app
make test         # every Go test under the race detector, and the interface's tests
make lint         # gofmt, go vet, the TypeScript compiler and ESLint
make windowcheck  # open the real window and check what it refuses
make package      # build, check and run this system's release archive
```

Each target is a short name for a step of the Go program in `build/`, which runs the same way on every system.
`go run ./build` lists the steps, and on Windows that is how you run them.

[CONTRIBUTING.md](CONTRIBUTING.md) covers the conventions and how a release is made.
[VISION.md](VISION.md) holds the principles a change is judged against.

## Attribution

alamino is a fork of [no-mistakes](https://github.com/kunchenguid/no-mistakes) by Kun Chen.
It is distributed under the MIT License in this repository.
See `LICENSE` for the original copyright notice.
