package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	modulePath  = "github.com/mika-rafie/alamino"
	wailsModule = "github.com/wailsapp/wails/v3"

	// minimumMacOS is the oldest macOS the app runs on. It is the oldest one
	// the Go toolchain named in go.mod supports.
	minimumMacOS = "13.0"
)

// builder runs the steps for one system.
type builder struct {
	root   string // the repository root
	dist   string // where release archives go
	goos   string
	goarch string
	stamp  stamp
	stdout io.Writer
	stderr io.Writer
}

// stamp is what a build is told about itself.
type stamp struct {
	Version string // as shown to people, such as v2.0.0 or a git description
	Commit  string
	Date    string
}

// Numeric is the version as three numbers, for the places that accept nothing
// else (a macOS bundle, a Windows resource). A build that is not a release has
// no such version and gets 0.0.0.
func (s stamp) Numeric() string {
	if match := regexp.MustCompile(`^v?(\d+\.\d+\.\d+)$`).FindStringSubmatch(s.Version); match != nil {
		return match[1]
	}
	return "0.0.0"
}

func (b *builder) readStamp(version string) stamp {
	if version == "" {
		version = b.gitOutput("describe", "--tags", "--always", "--dirty")
	}
	if version == "" {
		version = "dev"
	}
	commit := b.gitOutput("rev-parse", "--short=7", "HEAD")
	if commit == "" {
		commit = "unknown"
	}
	return stamp{Version: version, Commit: commit, Date: time.Now().UTC().Format(time.RFC3339)}
}

func (b *builder) gitOutput(args ...string) string {
	cmd := exec.Command("git", args...)
	cmd.Dir = b.root
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// ldflags stamps the version into a program.
func (b *builder) ldflags(extra ...string) string {
	flags := []string{"-s", "-w"}
	for _, value := range [][2]string{{"Version", b.stamp.Version}, {"Commit", b.stamp.Commit}, {"Date", b.stamp.Date}} {
		flags = append(flags, fmt.Sprintf("-X %s/internal/buildinfo.%s=%s", modulePath, value[0], value[1]))
	}
	return strings.Join(append(flags, extra...), " ")
}

// command is one program to run, shown before it runs.
type command struct {
	dir  string   // relative to the repository root
	env  []string // added to the environment
	name string
	args []string
}

func (b *builder) run(c command) error {
	shown := c.name + " " + strings.Join(c.args, " ")
	if len(c.env) > 0 {
		shown = strings.Join(c.env, " ") + " " + shown
	}
	if c.dir != "" {
		shown = "(in " + c.dir + ") " + shown
	}
	fmt.Fprintln(b.stdout, "+ "+shown)

	cmd := exec.Command(c.name, c.args...)
	cmd.Dir = filepath.Join(b.root, c.dir)
	cmd.Env = append(os.Environ(), c.env...)
	cmd.Stdout = b.stdout
	cmd.Stderr = b.stderr
	if err := cmd.Run(); err != nil {
		var missing *exec.Error
		if errors.As(err, &missing) {
			return fmt.Errorf("%s is needed and was not found: %w", c.name, err)
		}
		return fmt.Errorf("%s: %w", c.name, err)
	}
	return nil
}

func (b *builder) path(parts ...string) string {
	return filepath.Join(append([]string{b.root}, parts...)...)
}

func (b *builder) exe(name string) string {
	return exeName(b.goos, name)
}

func exeName(goos, name string) string {
	if goos == "windows" {
		return name + ".exe"
	}
	return name
}
