package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mika-rafie/alamino/internal/gittest"
	"github.com/mika-rafie/alamino/internal/paths"
)

var release = stamp{Version: "v2.0.0", Commit: "abc1234", Date: "2026-12-16T00:00:00Z"}

// complete returns the files a correct archive of the target holds. A program
// is stood in for by its own description, which fakeInspect reads back.
func complete(t target) map[string]archived {
	files := map[string]archived{}
	for _, e := range t.entries {
		file := archived{mode: 0o644, data: []byte("content")}
		switch e.kind {
		case bundleInfo:
			file.data = []byte("<key>CFBundleShortVersionString</key><string>2.0.0</string>")
		case cliProgram:
			file = archived{mode: 0o755, data: []byte(t.goos + " " + strings.Join(t.arches, "+") + " console")}
		case appProgram:
			file = archived{mode: 0o755, data: []byte(t.goos + " " + strings.Join(t.arches, "+") + " window")}
		}
		files[t.folder+"/"+e.path] = file
	}
	return files
}

func fakeInspect(data []byte) (program, error) {
	fields := strings.Fields(string(data))
	arches := strings.Split(fields[1], "+")
	slices.Sort(arches)
	return program{goos: fields[0], arches: arches, console: fields[2] == "console"}, nil
}

func TestACompleteArchiveOfEveryTargetPasses(t *testing.T) {
	for _, target := range targets {
		t.Run(target.name, func(t *testing.T) {
			if problems := checkArchive(target, complete(target), release, fakeInspect); len(problems) != 0 {
				t.Fatalf("a complete archive has problems: %v", problems)
			}
		})
	}
}

func TestCheckArchiveFindsWhatIsWrong(t *testing.T) {
	mac, linux, windows := mustTarget(t, "macos-universal"), mustTarget(t, "linux-amd64"), mustTarget(t, "windows-amd64")

	tests := []struct {
		name   string
		target target
		change func(files map[string]archived)
		want   string
	}{
		{"a missing program", windows, func(f map[string]archived) { delete(f, "alamino/alamino.exe") }, "lacks alamino/alamino.exe"},
		{"a missing app", linux, func(f map[string]archived) { delete(f, "alamino/alamino-app") }, "lacks alamino/alamino-app"},
		{"an unsigned bundle", mac, func(f map[string]archived) { delete(f, "alamino.app/Contents/_CodeSignature/CodeResources") }, "lacks alamino.app/Contents/_CodeSignature/CodeResources"},
		{"a file that does not belong", linux, func(f map[string]archived) { f["alamino/notes.txt"] = archived{data: []byte("x")} }, "holds alamino/notes.txt, which is not part of the release"},
		{"an empty file", linux, func(f map[string]archived) { f["alamino/alamino.png"] = archived{} }, "alamino/alamino.png is empty"},
		{"a bundle of another version", mac, func(f map[string]archived) {
			f["alamino.app/Contents/Info.plist"] = archived{data: []byte("<string>1.0.0</string>")}
		}, "alamino.app/Contents/Info.plist does not carry the version 2.0.0"},
		{"a program for another system", linux, func(f map[string]archived) {
			f["alamino/alamino"] = archived{mode: 0o755, data: []byte("darwin amd64 console")}
		}, "alamino/alamino is a darwin program, want linux"},
		{"a program for another processor", linux, func(f map[string]archived) {
			f["alamino/alamino"] = archived{mode: 0o755, data: []byte("linux arm64 console")}
		}, "alamino/alamino is built for arm64, want amd64"},
		{"a bundle that is not universal", mac, func(f map[string]archived) {
			f["alamino.app/Contents/MacOS/alamino-app"] = archived{mode: 0o755, data: []byte("darwin arm64 window")}
		}, "alamino.app/Contents/MacOS/alamino-app is built for arm64, want amd64+arm64"},
		{"a program that cannot be run", linux, func(f map[string]archived) {
			f["alamino/alamino-app"] = archived{mode: 0o644, data: []byte("linux amd64 window")}
		}, "alamino/alamino-app is not marked as a program that can be run"},
		{"a Windows app that opens a console", windows, func(f map[string]archived) {
			f["alamino/alamino-app.exe"] = archived{data: []byte("windows amd64 console")}
		}, "alamino/alamino-app.exe opens a console: true, want false"},
		{"a Windows command-line program with no console", windows, func(f map[string]archived) {
			f["alamino/alamino.exe"] = archived{data: []byte("windows amd64 window")}
		}, "alamino/alamino.exe opens a console: false, want true"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := complete(tt.target)
			tt.change(files)

			problems := checkArchive(tt.target, files, release, fakeInspect)

			if !slices.Equal(problems, []string{tt.want}) {
				t.Fatalf("checkArchive found %q, want only %q", problems, tt.want)
			}
		})
	}
}

func TestAPackedFolderReadsBackAsItWas(t *testing.T) {
	for _, format := range []string{"zip", "tar.gz"} {
		t.Run(format, func(t *testing.T) {
			folder := filepath.Join(t.TempDir(), "alamino")
			write(t, filepath.Join(folder, "alamino"), "program", 0o755)
			write(t, filepath.Join(folder, "share", "alamino.desktop"), "entry", 0o644)
			out := filepath.Join(t.TempDir(), "dist", "packed."+format)

			if err := writeArchive(folder, format, out, time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)); err != nil {
				t.Fatal(err)
			}
			files, err := readArchive(out, format)
			if err != nil {
				t.Fatal(err)
			}

			want := map[string]archived{
				"alamino/alamino":               {mode: 0o755, data: []byte("program")},
				"alamino/share/alamino.desktop": {mode: 0o644, data: []byte("entry")},
			}
			if len(files) != len(want) {
				t.Fatalf("the archive holds %d files, want %d", len(files), len(want))
			}
			for name, file := range want {
				got, present := files[name]
				if !present {
					t.Fatalf("the archive lacks %s", name)
				}
				if !bytes.Equal(got.data, file.data) {
					t.Errorf("%s holds %q, want %q", name, got.data, file.data)
				}
				// Windows has no mark for "can be run", so there is none to keep.
				if runtime.GOOS != "windows" && got.mode != file.mode {
					t.Errorf("%s has mode %o, want %o", name, got.mode, file.mode)
				}
			}
		})
	}
}

func TestWriteArchiveRefusesAnEmptyFolder(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "alamino")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := writeArchive(folder, "zip", filepath.Join(t.TempDir(), "x.zip"), time.Now()); err == nil {
		t.Fatal("an archive of nothing was written")
	}
}

func TestReadArchiveRefusesAPathThatLeavesTheArchive(t *testing.T) {
	for _, name := range []string{"../outside", "/absolute", "alamino/../../outside", `alamino\windows`} {
		t.Run(name, func(t *testing.T) {
			var packed bytes.Buffer
			writer := zip.NewWriter(&packed)
			member, err := writer.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(member, "x"); err != nil {
				t.Fatal(err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(t.TempDir(), "unsafe.zip")
			if err := os.WriteFile(file, packed.Bytes(), 0o644); err != nil {
				t.Fatal(err)
			}

			if _, err := readArchive(file, "zip"); err == nil {
				t.Fatalf("an archive holding %q was read", name)
			}
		})
	}
}

func TestInspectProgramReadsARealProgram(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}

	found, err := inspectProgram(data)
	if err != nil {
		t.Fatal(err)
	}

	if found.goos != runtime.GOOS || !slices.Equal(found.arches, []string{runtime.GOARCH}) {
		t.Fatalf("this test program was read as %s %v, want %s %s", found.goos, found.arches, runtime.GOOS, runtime.GOARCH)
	}
	if runtime.GOOS == "windows" && !found.console {
		t.Fatal("a test program on Windows opens a console, and was read as one that does not")
	}
}

func TestInspectProgramRefusesWhatIsNotAProgram(t *testing.T) {
	for _, data := range [][]byte{nil, []byte("#!/bin/sh\necho hello\n"), bytes.Repeat([]byte{0}, 4096)} {
		if _, err := inspectProgram(data); err == nil {
			t.Fatalf("%d bytes that are not a program were read as one", len(data))
		}
	}
}

func TestChecksumsListTheWholeRelease(t *testing.T) {
	dist := t.TempDir()
	for _, target := range targets {
		write(t, filepath.Join(dist, target.archiveName(release.Version)), "archive for "+target.name, 0o644)
	}
	var out bytes.Buffer
	b := &builder{dist: dist, stamp: release, stdout: &out, stderr: &out}

	if err := b.checksums(); err != nil {
		t.Fatal(err)
	}
	if problems := checkChecksums(dist, release.Version); len(problems) != 0 {
		t.Fatalf("fresh checksums have problems: %v", problems)
	}

	changed := filepath.Join(dist, mustTarget(t, "linux-amd64").archiveName(release.Version))
	write(t, changed, "another archive", 0o644)
	if problems := checkChecksums(dist, release.Version); !slices.Equal(problems, []string{"checksums.txt: the sum of alamino-v2.0.0-linux-amd64.tar.gz does not match the file"}) {
		t.Fatalf("a changed archive gave %q", problems)
	}
}

func TestChecksumsMustListExactlyTheRelease(t *testing.T) {
	dist := t.TempDir()
	var lines strings.Builder
	for _, target := range targets {
		name := target.archiveName(release.Version)
		write(t, filepath.Join(dist, name), "archive", 0o644)
		if target.name == "windows-amd64" {
			continue
		}
		sum, err := sha256File(filepath.Join(dist, name))
		if err != nil {
			t.Fatal(err)
		}
		lines.WriteString(sum + "  " + name + "\n")
	}
	lines.WriteString("00  alamino-v2.0.0-plan9-amd64.zip\n")
	write(t, filepath.Join(dist, checksumsName), lines.String(), 0o644)

	problems := checkChecksums(dist, release.Version)

	want := []string{
		"checksums.txt: does not list alamino-v2.0.0-windows-amd64.zip",
		"checksums.txt: lists alamino-v2.0.0-plan9-amd64.zip, which is not part of the release",
	}
	if !slices.Equal(problems, want) {
		t.Fatalf("checkChecksums found %q, want %q", problems, want)
	}
}

func TestCheckWithNoTargetNeedsEveryArchiveAndTheChecksums(t *testing.T) {
	var out bytes.Buffer
	b := &builder{dist: t.TempDir(), stamp: release, stdout: &out, stderr: &out}

	if err := b.check(nil); err == nil {
		t.Fatal("an empty folder passed as a complete release")
	}
	for _, target := range targets {
		if !strings.Contains(out.String(), "FAIL  "+target.archiveName(release.Version)) {
			t.Errorf("the report does not name the missing %s:\n%s", target.archiveName(release.Version), out.String())
		}
	}
	if !strings.Contains(out.String(), "FAIL  checksums.txt") {
		t.Errorf("the report does not name the missing checksums:\n%s", out.String())
	}
}

func TestTheNumericVersion(t *testing.T) {
	for version, want := range map[string]string{
		"v2.0.0":          "2.0.0",
		"1.111.0":         "1.111.0",
		"v2.0.0-rc1":      "0.0.0",
		"ba57989-dirty":   "0.0.0",
		"v2.0.0-3-gabc12": "0.0.0",
		"dev":             "0.0.0",
		"":                "0.0.0",
	} {
		if got := (stamp{Version: version}).Numeric(); got != want {
			t.Errorf("the numeric version of %q is %q, want %q", version, got, want)
		}
	}
}

func TestEachSystemBuildsItsOwnArchive(t *testing.T) {
	for system, want := range map[[2]string]string{
		{"darwin", "arm64"}:  "alamino-v2.0.0-macos-universal.zip",
		{"darwin", "amd64"}:  "alamino-v2.0.0-macos-universal.zip",
		{"linux", "amd64"}:   "alamino-v2.0.0-linux-amd64.tar.gz",
		{"linux", "arm64"}:   "alamino-v2.0.0-linux-arm64.tar.gz",
		{"windows", "amd64"}: "alamino-v2.0.0-windows-amd64.zip",
	} {
		target, err := hostTarget(system[0], system[1])
		if err != nil {
			t.Errorf("%v: %v", system, err)
			continue
		}
		if got := target.archiveName("v2.0.0"); got != want {
			t.Errorf("%v builds %s, want %s", system, got, want)
		}
	}
	for _, system := range [][2]string{{"windows", "arm64"}, {"freebsd", "amd64"}} {
		if _, err := hostTarget(system[0], system[1]); err == nil {
			t.Errorf("%v has an archive, and no release builds one", system)
		}
	}
}

func TestTheWailsToolIsTheReleaseGoModRequires(t *testing.T) {
	library := moduleVersion(filepath.Join("..", "go.mod"), wailsModule)
	tool := moduleVersion(filepath.Join("..", filepath.FromSlash(wailsToolModule)), wailsModule)

	if !strings.HasPrefix(library, "v3.") {
		t.Fatalf("go.mod gives the Wails version %q, want a v3 release", library)
	}
	if tool != library {
		t.Fatalf("%s holds the Wails tool %q and go.mod requires the library %q: the two sides talk a private protocol and must be one release", wailsToolModule, tool, library)
	}
}

func TestRunNeedsAKnownStep(t *testing.T) {
	for _, args := range [][]string{nil, {"no-such-step"}} {
		var stdout, stderr bytes.Buffer

		if code := run(args, &stdout, &stderr); code != 2 {
			t.Errorf("run(%v) = %d, want 2", args, code)
		}
		for _, s := range steps {
			if !strings.Contains(stderr.String(), s.name) {
				t.Errorf("run(%v) does not list the step %s", args, s.name)
			}
		}
	}
}

func mustTarget(t *testing.T, name string) target {
	t.Helper()
	found, err := targetNamed(name)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func write(t *testing.T, file, content string, mode fs.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func TestCleanRemovesWhatTheStepsWriteAndNothingElse(t *testing.T) {
	root := t.TempDir()
	written := []string{
		"bin/alamino",
		"dist/alamino-v2.0.0-linux-amd64.tar.gz",
		"frontend/dist/index.html",
		"frontend/bindings/index.ts",
		"cmd/alamino-app/resources_windows_amd64.syso",
	}
	kept := []string{
		"frontend/src/main.tsx",
		"frontend/package.json",
		"cmd/alamino-app/main.go",
		"build/main.go",
		"README.md",
	}
	for _, file := range append(append([]string{}, written...), kept...) {
		write(t, filepath.Join(root, filepath.FromSlash(file)), "x", 0o644)
	}

	var out bytes.Buffer
	b := &builder{root: root, stdout: &out, stderr: &out}
	if err := b.clean(); err != nil {
		t.Fatalf("clean: %v", err)
	}

	for _, file := range written {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(file))); !os.IsNotExist(err) {
			t.Errorf("%s is still there (err: %v)", file, err)
		}
	}
	for _, file := range kept {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(file))); err != nil {
			t.Errorf("%s was removed: %v", file, err)
		}
	}

	if err := b.clean(); err != nil {
		t.Fatalf("clean of a clean tree: %v", err)
	}
}

func TestWithFlagAddsAFlagOnce(t *testing.T) {
	const flag = "-mmacosx-version-min=13.0"
	for flags, want := range map[string]string{
		"":             flag,
		"-O2":          "-O2 " + flag,
		flag:           flag,
		"-O2 " + flag:  "-O2 " + flag,
		"  -O2   -g  ": "-O2 -g " + flag,
		flag + "0 -O2": flag + "0 -O2 " + flag,
	} {
		if got := withFlag(flags, flag); got != want {
			t.Errorf("withFlag(%q) = %q, want %q", flags, got, want)
		}
	}
}

// The test program stands in for the packed app: started with this variable
// set, it does what an app of that kind does and never runs a test.
const fakeAppVariable = "ALAMINO_BUILD_TEST_FAKE_APP"

func TestMain(m *testing.M) {
	switch os.Getenv(fakeAppVariable) {
	case "":
		gittest.Main(m)
	case "opens its window":
		log := paths.WithRoot(os.Getenv("ALAMINO_HOME")).AppLog()
		if err := os.MkdirAll(filepath.Dir(log), 0o700); err != nil {
			panic(err)
		}
		if err := os.WriteFile(log, []byte("level=INFO msg=\""+windowReadyLine+"\"\n"), 0o600); err != nil {
			panic(err)
		}
		time.Sleep(time.Minute)
	case "never opens its window":
		time.Sleep(time.Minute)
	case "ends at once":
		fmt.Fprintln(os.Stderr, "no display")
		os.Exit(3)
	}
}

func TestTryAppWaitsForTheWindow(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	t.Run("an app that opens its window passes and is stopped", func(t *testing.T) {
		t.Setenv(fakeAppVariable, "opens its window")
		started := time.Now()
		if err := tryApp(self, t.TempDir(), 30*time.Second); err != nil {
			t.Fatalf("tryApp: %v", err)
		}
		if took := time.Since(started); took > 20*time.Second {
			t.Errorf("tryApp returned after %s: the app was waited for, not stopped", took)
		}
	})

	t.Run("an app that ends first fails with what it printed", func(t *testing.T) {
		t.Setenv(fakeAppVariable, "ends at once")
		err := tryApp(self, t.TempDir(), 30*time.Second)
		if err == nil {
			t.Fatal("tryApp passed an app that ended before its window was ready")
		}
		for _, want := range []string{"ended with exit status 3", "no display"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("the error does not say %q:\n%v", want, err)
			}
		}
	})

	t.Run("an app that never opens its window fails at the limit and is stopped", func(t *testing.T) {
		t.Setenv(fakeAppVariable, "never opens its window")
		started := time.Now()
		err := tryApp(self, t.TempDir(), time.Second)
		if err == nil {
			t.Fatal("tryApp passed an app that never opened its window")
		}
		if !strings.Contains(err.Error(), "did not open its window within 1s") {
			t.Errorf("the error does not name the limit:\n%v", err)
		}
		if took := time.Since(started); took > 20*time.Second {
			t.Errorf("tryApp returned after %s: the app was waited for, not stopped", took)
		}
	})

	t.Run("a program that is not there fails", func(t *testing.T) {
		if err := tryApp(filepath.Join(t.TempDir(), "missing"), t.TempDir(), time.Second); err == nil {
			t.Fatal("tryApp passed a program that does not exist")
		}
	})
}

func TestUnpackWritesAnArchiveAsItWasPacked(t *testing.T) {
	folder := t.TempDir()
	files := map[string]archived{
		"alamino/alamino":         {mode: 0o755, data: []byte("program")},
		"alamino/alamino.desktop": {mode: 0o644, data: []byte("entry")},
	}
	if err := unpack(files, folder); err != nil {
		t.Fatalf("unpack: %v", err)
	}
	for name, file := range files {
		written := filepath.Join(folder, filepath.FromSlash(name))
		data, err := os.ReadFile(written)
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != string(file.data) {
			t.Errorf("%s holds %q, want %q", name, data, file.data)
		}
		if runtime.GOOS == "windows" {
			continue // Windows keeps no executable bit
		}
		info, err := os.Stat(written)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != file.mode {
			t.Errorf("%s has the permissions %v, want %v", name, info.Mode().Perm(), file.mode)
		}
	}
}

func TestUnpackRefusesAPathThatLeavesTheFolder(t *testing.T) {
	for _, name := range []string{"../escaped", "alamino/../../escaped", "/tmp/escaped", ""} {
		parent := t.TempDir()
		folder := filepath.Join(parent, "unpacked")
		if err := unpack(map[string]archived{name: {mode: 0o644, data: []byte("x")}}, folder); err == nil {
			t.Errorf("unpack wrote %q", name)
		}
		if _, err := os.Stat(filepath.Join(parent, "escaped")); err == nil {
			t.Errorf("unpack of %q wrote outside the folder", name)
		}
	}
}

// The try step waits for a line the app writes. The app's side of it lives in
// a package this program cannot import, so the source is read instead.
func TestTheAppLogsTheLineTheTryStepWaitsFor(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "internal", "desktop", "desktop.go"))
	if err != nil {
		t.Fatal(err)
	}
	if want := `log.Info("` + windowReadyLine + `")`; !strings.Contains(string(source), want) {
		t.Errorf("internal/desktop does not write %s", want)
	}
}

func TestTheWindowsAppNeedsNoCCompiler(t *testing.T) {
	for goos, want := range map[string]string{"windows": "CGO_ENABLED=0", "darwin": "CGO_ENABLED=1", "linux": "CGO_ENABLED=1"} {
		b := &builder{goos: goos}
		if env := b.windowEnv(); !slices.Contains(env, want) {
			t.Errorf("the window is built on %s with %v, want %s", goos, env, want)
		}
	}
}
