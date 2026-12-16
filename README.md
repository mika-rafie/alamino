# alamino

alamino is being rebuilt as a desktop app with a command-line companion.
It will have two jobs: tracking the tasks you are working on, and improving a tool you build by passing each change down a line of narrow roles while measuring its quality at every step.
[VISION.md](VISION.md) holds the principles the rebuild follows.

## Status

alamino used to be a gate in front of `git push`.
That product has been removed from this repository.

What is here today is the base the rebuild starts from:

- the command-line program, with one command: `alamino version`
- the packages kept from the gate for the phases to come: the adapters that run coding agents, the readers of agent session files, and the git and process helpers

The desktop app, its release archives and the install instructions for macOS, Windows and Linux arrive with the next change.

## Build

You need [Go](https://go.dev/dl/) 1.26 or later, which fetches the exact toolchain named in `go.mod` by itself.

```sh
git clone https://github.com/mika-rafie/alamino.git
cd alamino
make build
bin/alamino version
```

On Windows there is no `make`: run `go build -o bin\alamino.exe ./cmd/alamino`.

## Development

```sh
make test   # every Go test under the race detector
make lint   # gofmt and go vet
make fmt    # format the Go files
```

[CONTRIBUTING.md](CONTRIBUTING.md) covers the conventions.

## Attribution

alamino is a fork of [no-mistakes](https://github.com/kunchenguid/no-mistakes) by Kun Chen.
It is distributed under the MIT License in this repository.
See `LICENSE` for the original copyright notice.
