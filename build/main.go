// Command build builds, packages and checks alamino. It does the same thing on
// macOS, Windows and Linux, so a developer and CI run one set of steps and
// none of them depends on a shell.
//
// Run it from the repository root:
//
//	go run ./build <step>
//
// The Makefile gives each step a short name on macOS and Linux.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

type step struct {
	name    string
	summary string
	run     func(b *builder, args []string) error
}

var steps = []step{
	{"bindings", "generate frontend/bindings from the Go side", func(b *builder, _ []string) error { return b.bindings() }},
	{"frontend", "bindings, then install and build the interface", func(b *builder, _ []string) error { return b.frontend() }},
	{"cli", "build the command-line program into bin/", func(b *builder, _ []string) error { return b.cli() }},
	{"app", "frontend and cli, then build the desktop app into bin/", func(b *builder, _ []string) error { return b.app() }},
	{"windowcheck", "frontend, then open the real window and check what it refuses", func(b *builder, _ []string) error { return b.windowCheck() }},
	{"package", "build this system's release archive into dist/", func(b *builder, _ []string) error { return b.pack() }},
	{"checksums", "write dist/checksums.txt for the archives in dist/", func(b *builder, _ []string) error { return b.checksums() }},
	{"check", "verify the archives in dist/ (all of them, or -target names)", (*builder).check},
	{"try", "unpack this system's archive from dist/ and run what it holds (or -installed <folder>)", (*builder).try},
	{"apparmor", "print the AppArmor profile that lets programs built here open a window on Ubuntu", func(b *builder, _ []string) error { return b.printDevProfile() }},
	{"lint", "gofmt, go vet, the TypeScript compiler and ESLint", func(b *builder, _ []string) error { return b.lint() }},
	{"test", "every Go test under the race detector, and the interface's tests", func(b *builder, _ []string) error { return b.test() }},
	{"vendortools", "fetch the quality tools at their pinned commits into internal/qualitytools/vendored", func(b *builder, _ []string) error { return b.vendorTools() }},
	{"vendorpacks", "copy swarm-forge's packs at their pinned commits into internal/pack/builtin, from the repository given or a clone of the fork", (*builder).vendorPacks},
	{"fmt", "format the Go files with gofmt", func(b *builder, _ []string) error { return b.format() }},
	{"clean", "remove what the other steps wrote", func(b *builder, _ []string) error { return b.clean() }},
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("build", flag.ContinueOnError)
	flags.SetOutput(stderr)
	version := flags.String("version", "", "the version to stamp, such as v2.0.0 (default: read from git)")
	dist := flags.String("dist", "dist", "the folder release archives are written to and checked in")
	flags.Usage = func() { usage(stderr, flags) }
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() == 0 {
		usage(stderr, flags)
		return 2
	}

	root, err := repositoryRoot()
	if err != nil {
		fmt.Fprintln(stderr, "build:", err)
		return 1
	}
	b := &builder{
		root:   root,
		dist:   absolute(root, *dist),
		goos:   runtime.GOOS,
		goarch: runtime.GOARCH,
		stdout: stdout,
		stderr: stderr,
	}
	b.stamp = b.readStamp(*version)

	name := flags.Arg(0)
	for _, candidate := range steps {
		if candidate.name != name {
			continue
		}
		if err := candidate.run(b, flags.Args()[1:]); err != nil {
			fmt.Fprintf(stderr, "build %s: %v\n", name, err)
			return 1
		}
		return 0
	}
	fmt.Fprintf(stderr, "build: unknown step %q\n\n", name)
	usage(stderr, flags)
	return 2
}

func usage(out io.Writer, flags *flag.FlagSet) {
	fmt.Fprintln(out, "usage: go run ./build [flags] <step>")
	fmt.Fprintln(out, "\nsteps:")
	for _, s := range steps {
		fmt.Fprintf(out, "  %-12s %s\n", s.name, s.summary)
	}
	fmt.Fprintln(out, "\nflags:")
	flags.PrintDefaults()
}

// repositoryRoot finds the folder that holds go.mod, starting from the working
// directory, so the tool works from any folder of the repository.
func repositoryRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
		if err == nil && strings.Contains(string(data), "module "+modulePath+"\n") {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("run this from inside the %s repository", modulePath)
		}
		dir = parent
	}
}

func absolute(root, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(root, path)
}
