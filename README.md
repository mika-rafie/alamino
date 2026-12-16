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
| 1 | Track: projects, the board, the backlog, plans | In progress: projects, the backlog |
| 2 | Quality scores per commit: CRAP, duplication, mutation testing, coverage | Planned |
| 3 | The role pipeline with two roles, ending in a pull request you approve in the app | Planned |
| 4 | The four-role and six-role pipelines | Planned |

What works today:

- The app opens its window, shows the version it was built from and links to this repository.
- `alamino version` prints the same version.
- `alamino project add` registers a project and reads its structure, as described under [Use](#use).
- `alamino task` keeps a backlog of tasks for each project, and `alamino status` prints where every task stands.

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
It holds the database, `alamino.sqlite`, the clone of each project you register, under `clones/`, and the logs.
The database holds what you tell alamino: your projects and the tasks you type.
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
| `alamino project set <project>` | Changes what you decide: `--mission "..."`, `--title conventional`, or `--title prefix --prefix backend --prefix frontend`. |
| `alamino project remove <project>` | Forgets the project and deletes alamino's clone of it and its tasks. Your checkout and the repository on GitHub are not touched. A project that still has open tasks is removed only with `--with-tasks`. |

A project goes by its name or by the `owner/name` of its repository.
`list` and `show` print JSON with `--json`.

alamino reads Python, JavaScript, TypeScript and Go.
A language is one entry of one table, and [CONTRIBUTING.md](CONTRIBUTING.md#adding-a-language-or-a-framework) says how to add one.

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
| `alamino task add <title>` | Adds a task to the project whose checkout you are in, or to the one named with `--project`. `--body "..."` takes the rest of what there is to say, and `--body -` reads it from standard input. |
| `alamino task list` | Lists the open tasks of every project, the oldest first. `--project` keeps one project, and `--all` adds the tasks that are done or dropped. |
| `alamino task show <number>` | Shows a task: its text, its status, and for each thing you could do with it either the command to type or the reason it is not possible. |
| `alamino task done <number>` | Closes a task as done. It moves to the Done lane of the board. |
| `alamino task drop <number>` | Closes a task that will not be done. It leaves the board, and `alamino task list --all` still lists it. |
| `alamino status` | Prints the board. `--project` keeps one project. The Done lane lists the last twenty tasks and counts the older ones. |

A closed task stays closed.
`add`, `list`, `show` and `status` print JSON with `--json`, which is the form for a program or an agent to read.

The status of a task is never stored.
One function works it out from what is recorded, together with what can be done and the reason for what cannot, and the command and the app both show its answer.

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
  The page can ask three things of the program: the version, opening an `https` address in your browser, and logging a policy violation.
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
  `alamino project remove` deletes it.
  A password or a token written into an `origin` address is taken out before the address is stored, so the clone fetches with the credentials git finds itself, your SSH key or your credential helper.
- **alamino talks to one place: the origin of a project you register.**
  `alamino project add` and `alamino project refresh` run `git` to fetch the default branch from it.
  Nothing is pushed, and your checkout is only read.
  There is no telemetry and no update check.
- **Text that comes from outside is printed as text.**
  A task, a file name or the name of a workflow can hold characters a terminal obeys, such as the ones that clear the screen.
  The command prints those in their written form, such as `\x1b`, so what you see is what was typed and it does nothing.
  A task is kept exactly as it was typed, and nothing in it is ever run.
- **Your tasks are in the database, as plain text.**
  Whoever can read your data folder can read them, and the folder and the database are readable by your user only.

What the role pipeline adds when it lands, in phase 3:

- **Role agents run with their permission checks bypassed.**
  A role is a coding agent working alone in a worktree, and it cannot stop to ask before each command.
  Whatever an agent can do with your user account, a role can do.
- **Role agents can read the secrets you let the app copy.**
  A project's setup recipe names exact files, such as an `.env`, that are copied into the worktree so its tests can run.
  The contents never enter the database, the pull request or the window, and the copies are removed with the worktree, but the agent working there can read them.
- **The app acts on GitHub with your login.**
  It uses the `gh` command you are signed in with to open, read and merge pull requests, on the project's own repository only.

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
