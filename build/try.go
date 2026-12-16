package main

import (
	"bytes"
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

// appStartLimit is how long the packed app gets to open its window. A cold
// webview on a CI machine needs most of a minute; a healthy desktop needs a
// second or two.
const appStartLimit = 90 * time.Second

// try unpacks this system's archive from dist and runs what it holds. The
// command-line program must report the release's version, the macOS bundle
// must still carry a valid signature, and the app must open its window and
// load its interface.
//
// The other steps check an archive without running it. This is the one that
// runs the released files themselves, so it needs a display, and it ends at
// once when another alamino app is open: a second launch only brings the
// first one forward.
func (b *builder) try() error {
	t, err := hostTarget(b.goos, b.goarch)
	if err != nil {
		return err
	}
	archive := t.archiveName(b.stamp.Version)
	files, err := readArchive(filepath.Join(b.dist, archive), t.format)
	if err != nil {
		return err
	}

	work, err := os.MkdirTemp("", "alamino-try-")
	if err != nil {
		return err
	}
	// Best effort: on Windows the webview can hold a file for a moment after
	// the app is stopped, and a leftover scratch folder is not a failed check.
	defer os.RemoveAll(work)

	unpacked := filepath.Join(work, "unpacked")
	if err := unpack(files, unpacked); err != nil {
		return err
	}
	var cli, app string
	for _, e := range t.entries {
		file := filepath.Join(unpacked, t.folder, filepath.FromSlash(e.path))
		switch e.kind {
		case cliProgram:
			cli = file
		case appProgram:
			app = file
		}
	}

	// Nothing the packed programs write may land in the real alamino home.
	home := filepath.Join(work, "home")

	if err := b.tryCLI(cli, home); err != nil {
		return err
	}
	if b.goos == "darwin" {
		if err := b.run(command{name: "codesign", args: []string{"--verify", "--deep", "--strict", filepath.Join(unpacked, t.folder)}}); err != nil {
			return fmt.Errorf("the unpacked app is not signed as it was packed: %w", err)
		}
		fmt.Fprintln(b.stdout, "ok    the unpacked app carries a valid signature")
	}
	if err := tryApp(app, home, appStartLimit); err != nil {
		return err
	}
	fmt.Fprintln(b.stdout, "ok    the app opens its window and loads its interface")
	fmt.Fprintf(b.stdout, "ok    %s runs on this system\n", archive)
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

// tryCLI runs the packed command-line program, which must report the version
// of the release.
func (b *builder) tryCLI(cli, home string) error {
	cmd := exec.Command(cli, "version")
	cmd.Env = append(os.Environ(), "ALAMINO_HOME="+home)
	out, err := cmd.CombinedOutput()
	reported := strings.TrimSpace(string(out))
	if err != nil {
		return fmt.Errorf("the packed command-line program failed: %w\n%s", err, reported)
	}
	if !strings.Contains(reported, b.stamp.Version) {
		return fmt.Errorf("the packed command-line program reports %q, want the version %s", reported, b.stamp.Version)
	}
	fmt.Fprintf(b.stdout, "ok    the command-line program reports %q\n", reported)
	return nil
}

// tryApp starts the packed app with a scratch home, waits until its log says
// the window is ready, and stops it.
func tryApp(app, home string, limit time.Duration) error {
	var output bytes.Buffer
	cmd := exec.Command(app)
	cmd.Env = append(os.Environ(), "ALAMINO_HOME="+home)
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("the packed app did not start: %w", err)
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
			return fmt.Errorf("the packed app ended %s before its window was ready (it ends at once when another alamino app is open)\n%s", ending, seen())
		case <-deadline.C:
			_ = cmd.Process.Kill()
			<-exited
			return fmt.Errorf("the packed app did not open its window within %s\n%s", limit, seen())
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
