# Every step that builds, packages or checks lives in the Go program ./build,
# so a developer and CI run the same steps on macOS, Windows and Linux. These
# targets are short names for them.
#
#   go run ./build        lists the steps

.PHONY: build app run windowcheck package bindings frontend test lint fmt clean

# The command-line program, with no cgo: bin/alamino
build:
	go run ./build cli

# The desktop app and the command-line program: bin/alamino.app on macOS,
# bin/alamino-app elsewhere
app:
	go run ./build app

run: app
ifeq ($(shell uname -s),Darwin)
	open bin/alamino.app
else
	bin/alamino-app
endif

# Opens the real window on the real interface and checks what it refuses.
# Needs a display: on Linux without one, run it under xvfb-run.
windowcheck:
	go run ./build windowcheck

# This system's release archive, in dist/, checked and then run. The last step
# opens the packed app for a moment, so it needs a display too.
package:
	go run ./build package
	go run ./build check -target host
	go run ./build try

bindings:
	go run ./build bindings

frontend:
	go run ./build frontend

test:
	go run ./build test

lint:
	go run ./build lint

fmt:
	go run ./build fmt

clean:
	go run ./build clean
