# The desktop app and its build tool arrive with the next change. Until then
# these are plain Go commands.

.PHONY: build test lint fmt

# The command-line program, with no cgo: bin/alamino
build:
	CGO_ENABLED=0 go build -o bin/alamino ./cmd/alamino

test:
	go test -race ./...

lint:
	@unformatted="$$(gofmt -l cmd internal)"; \
	if [ -n "$$unformatted" ]; then echo "not formatted with gofmt:"; echo "$$unformatted"; exit 1; fi
	go vet ./...

fmt:
	gofmt -w cmd internal
