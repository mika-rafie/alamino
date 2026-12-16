package main

import (
	"fmt"
	"strings"
)

// A target is one release archive: the system it is for and what it holds.
//
// This list is the one definition of a release. The package step builds an
// archive from it and the check step verifies an archive against it, so what
// is shipped and what is checked cannot drift apart.
type target struct {
	name    string   // as it appears in the archive's name
	goos    string   //
	arches  []string // more than one means a universal binary
	format  string   // "zip" or "tar.gz"
	folder  string   // the one folder at the top of the archive
	entries []entry  // the files in that folder, and nothing else
}

type entry struct {
	path string // inside the folder, with forward slashes
	kind entryKind
}

type entryKind int

const (
	plainFile  entryKind = iota // must exist and not be empty
	cliProgram                  // the command-line program: opens a console on Windows
	appProgram                  // the desktop app: opens no console on Windows
	bundleInfo                  // the macOS Info.plist, which must carry the version
)

var targets = []target{
	{
		name: "macos-universal", goos: "darwin", arches: []string{"arm64", "amd64"},
		format: "zip", folder: "alamino.app",
		entries: []entry{
			{"Contents/Info.plist", bundleInfo},
			{"Contents/MacOS/alamino-app", appProgram},
			{"Contents/MacOS/alamino", cliProgram},
			{"Contents/Resources/icons.icns", plainFile},
			{"Contents/_CodeSignature/CodeResources", plainFile},
		},
	},
	{
		name: "linux-amd64", goos: "linux", arches: []string{"amd64"},
		format: "tar.gz", folder: "alamino", entries: linuxEntries,
	},
	{
		name: "linux-arm64", goos: "linux", arches: []string{"arm64"},
		format: "tar.gz", folder: "alamino", entries: linuxEntries,
	},
	{
		name: "windows-amd64", goos: "windows", arches: []string{"amd64"},
		format: "zip", folder: "alamino",
		entries: []entry{
			{"alamino-app.exe", appProgram},
			{"alamino.exe", cliProgram},
		},
	},
}

var linuxEntries = []entry{
	{"alamino-app", appProgram},
	{"alamino", cliProgram},
	{"alamino.desktop", plainFile},
	{"alamino.png", plainFile},
	{"alamino.apparmor", plainFile},
}

// linuxInstallFolder is where the README installs the Linux archive. The
// desktop entry and the AppArmor profile in the archive both name it, so it
// is decided once, here. It is a folder only root can write to, because the
// profile lets whatever program sits there set up a user namespace.
const linuxInstallFolder = "/opt/alamino"

// archiveName is the file name of a target's archive for a version.
func (t target) archiveName(version string) string {
	return fmt.Sprintf("alamino-%s-%s.%s", version, t.name, t.format)
}

// hostTarget is the archive this machine can build: the app needs cgo and the
// system's own webview, so it is built on the system it is for.
func hostTarget(goos, goarch string) (target, error) {
	for _, t := range targets {
		if t.goos != goos {
			continue
		}
		for _, arch := range t.arches {
			if arch == goarch {
				return t, nil
			}
		}
	}
	return target{}, fmt.Errorf("no release archive is built for %s/%s", goos, goarch)
}

func targetNamed(name string) (target, error) {
	var names []string
	for _, t := range targets {
		if t.name == name {
			return t, nil
		}
		names = append(names, t.name)
	}
	return target{}, fmt.Errorf("unknown target %q (the targets are %s)", name, strings.Join(names, ", "))
}
