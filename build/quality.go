package main

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

// goFolders are the folders that hold the repository's own Go files. The
// frontend folder is left out on purpose: node_modules lives there, and its
// own Go files are named one by one.
var goFolders = []string{"cmd", "internal", "build"}

// lint checks the code without running it: gofmt, go vet with and without the
// build tag the app ships with, the TypeScript compiler and ESLint.
func (b *builder) lint() error {
	if err := b.formatted(); err != nil {
		return err
	}
	// The typecheck needs the generated bindings, and vet under the production
	// tag needs the built interface: building the frontend gives both, and
	// its build is the typecheck.
	if err := b.frontend(); err != nil {
		return err
	}
	for _, args := range [][]string{
		{"vet", "./..."},
		{"vet", "-tags", "production", "./..."},
	} {
		if err := b.run(command{env: b.deploymentEnv(), name: "go", args: args}); err != nil {
			return err
		}
	}
	return b.run(command{dir: "frontend", name: "pnpm", args: []string{"lint"}})
}

// formatted fails when gofmt would change a Go file.
func (b *builder) formatted() error {
	files, err := b.goFiles()
	if err != nil {
		return err
	}
	fmt.Fprintln(b.stdout, "+ gofmt -l "+strings.Join(files, " "))
	cmd := exec.Command("gofmt", append([]string{"-l"}, files...)...)
	cmd.Dir = b.root
	var unformatted bytes.Buffer
	cmd.Stdout = &unformatted
	cmd.Stderr = b.stderr
	if err := cmd.Run(); err != nil {
		var missing *exec.Error
		if errors.As(err, &missing) {
			return fmt.Errorf("gofmt is needed and was not found: %w", err)
		}
		return fmt.Errorf("gofmt: %w", err)
	}
	if unformatted.Len() > 0 {
		return fmt.Errorf("not formatted with gofmt (make fmt formats them):\n%s", strings.TrimSpace(unformatted.String()))
	}
	return nil
}

// goFiles are what gofmt is given: the Go folders, and the Go files that sit
// at the top of the frontend folder.
func (b *builder) goFiles() ([]string, error) {
	files := append([]string(nil), goFolders...)
	frontend, err := filepath.Glob(b.path("frontend", "*.go"))
	if err != nil {
		return nil, err
	}
	for _, file := range frontend {
		files = append(files, filepath.Join("frontend", filepath.Base(file)))
	}
	return files, nil
}

// format rewrites the Go files the way gofmt wants them.
func (b *builder) format() error {
	files, err := b.goFiles()
	if err != nil {
		return err
	}
	return b.run(command{name: "gofmt", args: append([]string{"-w"}, files...)})
}

// testTimeout is how long the tests of one package may run.
const testTimeout = "25m"

// test runs every test: the Go tests under the race detector, once as a plain
// `go test ./...` and once for what only exists in the app as it ships, and
// the interface's own tests.
func (b *builder) test() error {
	// The production run reads the built interface.
	if err := b.frontend(); err != nil {
		return err
	}
	// Go stops a package's tests after ten minutes unless told otherwise.
	// On a Windows runner under the race detector, internal/core takes three
	// to six minutes and has taken more than ten on a slow runner, with no
	// test stuck, so the limit is raised here; the job's own timeout in the
	// CI workflow still ends a run that hangs.
	for _, args := range [][]string{
		{"test", "-race", "-timeout", testTimeout, "./..."},
		{"test", "-race", "-timeout", testTimeout, "-tags", "production", "./frontend"},
	} {
		if err := b.run(command{env: b.deploymentEnv(), name: "go", args: args}); err != nil {
			return err
		}
	}
	return b.run(command{dir: "frontend", name: "pnpm", args: []string{"test"}})
}
