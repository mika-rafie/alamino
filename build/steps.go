package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"text/template"
)

// wailsToolModule is a module of its own that holds the Wails command-line
// tool and nothing else. Its go.sum pins every module the tool is built from,
// so a build fetches exactly those and asks no checksum server about them, and
// the tool's dependencies never decide a version the two programs are built
// with. A test keeps it at the Wails release go.mod requires.
const wailsToolModule = "build/wails3/go.mod"

// wailsTool runs the Wails command-line tool from the repository root.
func (b *builder) wailsTool(args ...string) error {
	tool := []string{"tool", "-modfile=" + filepath.FromSlash(wailsToolModule), "wails3"}
	return b.run(command{name: "go", args: append(tool, args...)})
}

// moduleVersion reads the version a go.mod file requires of a module. It is
// empty when the file does not require it.
func moduleVersion(goMod, module string) string {
	data, err := os.ReadFile(goMod)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == module {
			return fields[1]
		}
		if len(fields) >= 3 && fields[0] == "require" && fields[1] == module {
			return fields[2]
		}
	}
	return ""
}

// bindings writes the typed calls the interface makes to the Go side.
func (b *builder) bindings() error {
	return b.wailsTool("generate", "bindings", "-clean=true", "-ts", "-i", "-d", "frontend/bindings", "./cmd/alamino-app")
}

// frontend builds the interface into frontend/dist, which the app embeds.
func (b *builder) frontend() error {
	if err := b.bindings(); err != nil {
		return err
	}
	if err := b.run(command{dir: "frontend", name: "pnpm", args: []string{"install", "--frozen-lockfile"}}); err != nil {
		return err
	}
	return b.run(command{dir: "frontend", name: "pnpm", args: []string{"build"}})
}

// cli builds the command-line program. It has no cgo, so it runs where there
// is no display and cross-compiles from any system.
func (b *builder) cli() error {
	return b.buildCLI(b.goarch, b.path("bin", b.exe("alamino")))
}

func (b *builder) buildCLI(goarch, out string) error {
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	return b.run(command{
		env:  []string{"CGO_ENABLED=0", "GOOS=" + b.goos, "GOARCH=" + goarch},
		name: "go",
		args: []string{"build", "-trimpath", "-ldflags", b.ldflags(), "-o", out, "./cmd/alamino"},
	})
}

// app builds the desktop app for this machine. On macOS the result is the
// bundle bin/alamino.app, which holds the command-line program too.
func (b *builder) app() error {
	if err := b.frontend(); err != nil {
		return err
	}
	if err := b.cli(); err != nil {
		return err
	}
	if err := b.buildApp(b.goarch, b.path("bin", b.exe("alamino-app"))); err != nil {
		return err
	}
	if b.goos != "darwin" {
		return nil
	}
	return b.macBundle(b.path("bin", "alamino.app"), b.path("bin", "alamino-app"), b.path("bin", "alamino"))
}

// buildApp builds the desktop app. The production tag embeds the interface and
// turns off the webview's developer tools.
func (b *builder) buildApp(goarch, out string) error {
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	extra := []string{}
	if b.goos == "windows" {
		// A program built for a window gets no console.
		extra = append(extra, "-H windowsgui")
		if err := b.windowsResources(goarch); err != nil {
			return err
		}
	}
	return b.run(command{
		env:  append([]string{"GOOS=" + b.goos, "GOARCH=" + goarch}, b.windowEnv()...),
		name: "go",
		args: []string{"build", "-tags", "production", "-trimpath", "-ldflags", b.ldflags(extra...), "-o", out, "./cmd/alamino-app"},
	})
}

// windowEnv is the environment a program with the window is built in. macOS
// and Linux reach their webview through C, so the build needs cgo and a C
// compiler. Windows reaches WebView2 from Go, so the Windows app builds
// without either.
func (b *builder) windowEnv() []string {
	if b.goos == "windows" {
		return []string{"CGO_ENABLED=0"}
	}
	return append([]string{"CGO_ENABLED=1"}, b.deploymentEnv()...)
}

// deploymentEnv is added to every Go command that compiles the window,
// builds and tests alike.
func (b *builder) deploymentEnv() []string {
	if b.goos == "darwin" {
		return macDeploymentEnv()
	}
	return nil
}

// macDeploymentEnv makes the C parts of the app target the same macOS as the
// Go parts. Without it the linker warns that the two differ.
func macDeploymentEnv() []string {
	flag := "-mmacosx-version-min=" + minimumMacOS
	return []string{
		"MACOSX_DEPLOYMENT_TARGET=" + minimumMacOS,
		"CGO_CFLAGS=" + withFlag(os.Getenv("CGO_CFLAGS"), flag),
		"CGO_LDFLAGS=" + withFlag(os.Getenv("CGO_LDFLAGS"), flag),
	}
}

// withFlag adds a flag to the flags already set, once.
func withFlag(flags, flag string) string {
	fields := strings.Fields(flags)
	if !slices.Contains(fields, flag) {
		fields = append(fields, flag)
	}
	return strings.Join(fields, " ")
}

// windowsResources writes the icon, the manifest and the version of the
// Windows app into an object the Go linker picks up by its name.
func (b *builder) windowsResources(goarch string) error {
	work, err := os.MkdirTemp("", "alamino-windows-resources-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)

	manifest := filepath.Join(work, "app.manifest")
	info := filepath.Join(work, "info.json")
	if err := b.renderTemplate(b.path("build", "windows", "app.manifest.tmpl"), manifest); err != nil {
		return err
	}
	if err := b.renderTemplate(b.path("build", "windows", "info.json.tmpl"), info); err != nil {
		return err
	}
	return b.wailsTool("generate", "syso",
		"-arch", goarch,
		"-icon", b.path("build", "windows", "icon.ico"),
		"-manifest", manifest,
		"-info", info,
		"-out", b.path("cmd", "alamino-app", "resources_windows_"+goarch+".syso"),
	)
}

// renderTemplate fills a packaging template with the build's version.
func (b *builder) renderTemplate(source, destination string) error {
	parsed, err := template.ParseFiles(source)
	if err != nil {
		return err
	}
	out, err := os.Create(destination)
	if err != nil {
		return err
	}
	defer out.Close()
	data := struct {
		Version      string
		Numeric      string
		MinimumMacOS string
	}{b.stamp.Version, b.stamp.Numeric(), minimumMacOS}
	if err := parsed.Execute(out, data); err != nil {
		return err
	}
	return out.Close()
}

// macBundle lays out alamino.app and signs it for this machine. The signature
// is ad hoc: it lets the app run where it was built, and a downloaded copy
// still has to be allowed by its user, as the README explains.
func (b *builder) macBundle(bundle, appBinary, cliBinary string) error {
	if err := os.RemoveAll(bundle); err != nil {
		return err
	}
	programs := filepath.Join(bundle, "Contents", "MacOS")
	resources := filepath.Join(bundle, "Contents", "Resources")
	for _, dir := range []string{programs, resources} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	if err := b.renderTemplate(b.path("build", "darwin", "Info.plist.tmpl"), filepath.Join(bundle, "Contents", "Info.plist")); err != nil {
		return err
	}
	for source, destination := range map[string]string{
		b.path("build", "darwin", "icons.icns"): filepath.Join(resources, "icons.icns"),
		appBinary:                               filepath.Join(programs, "alamino-app"),
		cliBinary:                               filepath.Join(programs, "alamino"),
	} {
		if err := copyFile(source, destination); err != nil {
			return err
		}
	}
	if err := b.run(command{name: "codesign", args: []string{"--force", "--deep", "--sign", "-", bundle}}); err != nil {
		return err
	}
	return b.run(command{name: "codesign", args: []string{"--verify", "--deep", "--strict", bundle}})
}

// copyFile copies a file with its permissions.
func copyFile(source, destination string) error {
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return err
	}
	return os.WriteFile(destination, data, info.Mode().Perm())
}

// The two builds of the window check, as they are named in bin/.
const (
	windowCheckName     = "windowcheck"
	openWindowCheckName = "windowcheck-open"
)

// windowCheckPage is the folder of bin/ that holds what the window check adds
// to the real page: the Markdown it draws there (frontend/src/test/windowcheck.tsx).
// It is built here and nowhere else, so it never ships.
const windowCheckPage = "windowcheck-page"

// openPolicyTag builds a program that serves the interface without its
// policy. The second build of the window check carries it, and nothing else.
const openPolicyTag = "windowcheck_open"

// openPolicyGuard is what stops the compiler when the app is built with that
// tag. It is declared nowhere, on purpose (cmd/alamino-app/policy_open.go).
const openPolicyGuard = "theAppIsNeverBuiltWithoutItsPolicy"

// windowCheck opens the real window on the real interface, twice.
//
// The first build serves the interface with the app's policy, and every check
// must pass. The second serves it without the policy, and every check that
// rests on the policy must fail: only then does a pass in the first build say
// something about the window, on this system's webview, and not about the
// check. Last, the app itself must refuse to be built without its policy.
func (b *builder) windowCheck() error {
	if err := b.frontend(); err != nil {
		return err
	}
	page := b.path("bin", windowCheckPage)
	if err := b.run(command{dir: "frontend", name: "pnpm", args: []string{"exec", "vite", "build", "--mode", "windowcheck", "--outDir", page}}); err != nil {
		return err
	}
	if err := b.runWindowCheck(windowCheckName, "production", page); err != nil {
		return err
	}
	if err := b.runWindowCheck(openWindowCheckName, "production,"+openPolicyTag, page); err != nil {
		return err
	}
	return b.appRefusesTheOpenPolicy()
}

func (b *builder) runWindowCheck(name, tags, page string) error {
	out := b.path("bin", b.exe(name))
	build := command{
		env:  b.windowEnv(),
		name: "go",
		args: []string{"build", "-tags", tags, "-trimpath", "-o", out, "./cmd/windowcheck"},
	}
	if err := b.run(build); err != nil {
		return err
	}
	return b.run(command{name: out, args: []string{"-page", page}})
}

func (b *builder) appRefusesTheOpenPolicy() error {
	args := []string{"build", "-tags", "production," + openPolicyTag, "-o", os.DevNull, "./cmd/alamino-app"}
	fmt.Fprintln(b.stdout, "+ go "+strings.Join(args, " ")+" (this must fail)")
	cmd := exec.Command("go", args...)
	cmd.Dir = b.root
	cmd.Env = append(os.Environ(), b.windowEnv()...)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return fmt.Errorf("the app was built without its policy: cmd/alamino-app must refuse the %s tag", openPolicyTag)
	}
	if !bytes.Contains(out, []byte(openPolicyGuard)) {
		return fmt.Errorf("the app did not build without its policy, but not because of its guard:\n%s", out)
	}
	fmt.Fprintln(b.stdout, "ok    the app refuses to be built without its policy")
	return nil
}

// clean removes what the other steps wrote, and nothing else: the folders are
// named here, inside the repository, and never taken from a flag.
func (b *builder) clean() error {
	written := []string{
		b.path("bin"),
		b.path("dist"),
		b.path("frontend", "dist"),
		b.path("frontend", "bindings"),
	}
	resources, err := filepath.Glob(b.path("cmd", "alamino-app", "resources_windows_*.syso"))
	if err != nil {
		return err
	}
	for _, target := range append(written, resources...) {
		fmt.Fprintln(b.stdout, "removing "+target)
		if err := os.RemoveAll(target); err != nil {
			return err
		}
	}
	return nil
}
