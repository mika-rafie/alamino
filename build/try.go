package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/mika-rafie/alamino/internal/paths"
)

// windowReadyLine is what the app writes to its log once its window has
// loaded the interface. It is written by internal/desktop, which this program
// cannot import: that package needs cgo. A test keeps the two equal.
const windowReadyLine = "the window is ready"

// appStartLimit is how long the packed app gets to open its window. A healthy
// desktop needs a second or two and a CI machine a few more. On Linux a start
// without a session bus was measured at 75 seconds, three waits of 25 seconds
// for a bus that never answers, which is why CI gives the window one.
const appStartLimit = 90 * time.Second

// tryFolder is where try keeps its scratch files, under the repository root.
// It is a folder git ignores. It is not under the system's temp folder,
// because on Ubuntu the development profile (the apparmor step) names the app
// unpacked here, and a profile must not name a folder anyone can write to.
const (
	tryFolder       = "tmp"
	tryFolderPrefix = "try-"
	tryUnpacked     = "unpacked"
)

// try runs the released files themselves. The command-line program must
// report the release's version, the macOS bundle must still carry a valid
// signature, and the app must open its window and load its interface.
//
// With no flag it unpacks this system's archive from dist and runs what it
// holds. With -installed it unpacks nothing and runs the programs in the
// folder the archive was installed to, which is how CI runs the Linux app from
// where the README puts it.
//
// The other steps check an archive without running it. This one needs a
// display, and it ends at once when another alamino app is open: a second
// launch only brings the first one forward.
func (b *builder) try(args []string) error {
	flags := flag.NewFlagSet("try", flag.ContinueOnError)
	flags.SetOutput(b.stderr)
	installed := flags.String("installed", "", "run the programs in this folder, where the archive was installed, and unpack nothing")
	if err := flags.Parse(args); err != nil {
		return err
	}

	t, err := hostTarget(b.goos, b.goarch)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(b.path(tryFolder), 0o755); err != nil {
		return err
	}
	work, err := os.MkdirTemp(b.path(tryFolder), tryFolderPrefix)
	if err != nil {
		return err
	}
	// Best effort: on Windows the webview can hold a file for a moment after
	// the app is stopped, and a leftover scratch folder is not a failed check.
	defer os.RemoveAll(work)

	folder, tried := *installed, "what is installed in "+*installed
	if folder == "" {
		archive := t.archiveName(b.stamp.Version)
		files, err := readArchive(filepath.Join(b.dist, archive), t.format)
		if err != nil {
			return err
		}
		unpacked := filepath.Join(work, tryUnpacked)
		if err := unpack(files, unpacked); err != nil {
			return err
		}
		folder, tried = filepath.Join(unpacked, t.folder), archive
	}
	var cli, app string
	for _, e := range t.entries {
		file := filepath.Join(folder, filepath.FromSlash(e.path))
		switch e.kind {
		case cliProgram:
			cli = file
		case appProgram:
			app = file
		}
	}

	// Nothing the programs write may land in the real alamino home.
	home := filepath.Join(work, "home")

	if err := b.tryCLI(cli, home); err != nil {
		return err
	}
	if b.goos == "darwin" {
		if err := b.run(command{name: "codesign", args: []string{"--verify", "--deep", "--strict", folder}}); err != nil {
			return fmt.Errorf("the app is not signed as it was packed: %w", err)
		}
		fmt.Fprintln(b.stdout, "ok    the app carries a valid signature")
	}
	started := time.Now()
	if err := tryApp(app, home, appStartLimit); err != nil {
		return err
	}
	// The time is printed because a slow start is a finding of its own: a
	// window that needs a minute passes this step and is still broken.
	fmt.Fprintf(b.stdout, "ok    the app opens its window and loads its interface (in %s)\n", time.Since(started).Round(100*time.Millisecond))
	fmt.Fprintf(b.stdout, "ok    %s runs on this system\n", tried)
	return nil
}

// unpack writes the files of an archive under a folder, with the permissions
// the archive gives them.
func unpack(files map[string]archived, folder string) error {
	for name, file := range files {
		local := filepath.FromSlash(name)
		if !filepath.IsLocal(local) {
			return fmt.Errorf("the archive holds the unsafe path %q", name)
		}
		target := filepath.Join(folder, local)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(target, file.data, file.mode.Perm()); err != nil {
			return err
		}
	}
	return nil
}

// tryCLI runs the command-line program, which must report the version of the
// release.
func (b *builder) tryCLI(cli, home string) error {
	cmd := exec.Command(cli, "version")
	cmd.Env = append(os.Environ(), "ALAMINO_HOME="+home)
	out, err := cmd.CombinedOutput()
	reported := strings.TrimSpace(string(out))
	if err != nil {
		return fmt.Errorf("the command-line program failed: %w\n%s", err, reported)
	}
	if !strings.Contains(reported, b.stamp.Version) {
		return fmt.Errorf("the command-line program reports %q, want the version %s", reported, b.stamp.Version)
	}
	fmt.Fprintf(b.stdout, "ok    the command-line program reports %q\n", reported)
	return nil
}

// tryApp starts the app with a scratch home, waits until its log says
// the window is ready, and stops it.
func tryApp(app, home string, limit time.Duration) error {
	var output bytes.Buffer
	cmd := exec.Command(app)
	cmd.Env = append(os.Environ(), "ALAMINO_HOME="+home)
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("the app did not start: %w", err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()

	logFile := paths.WithRoot(home).AppLog()
	seen := func() string {
		log, _ := os.ReadFile(logFile)
		return fmt.Sprintf("its output:\n%s\nits log:\n%s", strings.TrimSpace(output.String()), strings.TrimSpace(string(log)))
	}

	deadline := time.NewTimer(limit)
	defer deadline.Stop()
	poll := time.NewTicker(100 * time.Millisecond)
	defer poll.Stop()
	for {
		select {
		case err := <-exited:
			// output is safe to read: Wait has returned, so nothing writes to it.
			ending := "with no error"
			if err != nil {
				ending = "with " + err.Error()
			}
			return fmt.Errorf("the app ended %s before its window was ready (it ends at once when another alamino app is open)\n%s", ending, seen())
		case <-deadline.C:
			_ = cmd.Process.Kill()
			<-exited
			return fmt.Errorf("the app did not open its window within %s\n%s", limit, seen())
		case <-poll.C:
			log, err := os.ReadFile(logFile)
			if err != nil || !bytes.Contains(log, []byte(windowReadyLine)) {
				continue
			}
			// Stopping a program this step started itself.
			_ = cmd.Process.Kill()
			<-exited
			return nil
		}
	}
}
