package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// pack builds this system's release archive into dist. Each system builds its
// own archive, because the app needs cgo and the system's own webview.
func (b *builder) pack() error {
	t, err := hostTarget(b.goos, b.goarch)
	if err != nil {
		return err
	}
	if err := b.frontend(); err != nil {
		return err
	}

	stage, err := os.MkdirTemp("", "alamino-package-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	folder := filepath.Join(stage, t.folder)

	switch t.goos {
	case "darwin":
		err = b.stageMac(t, stage, folder)
	case "linux":
		err = b.stageLinux(folder)
	case "windows":
		err = b.stagePrograms(folder)
	}
	if err != nil {
		return err
	}

	out := filepath.Join(b.dist, t.archiveName(b.stamp.Version))
	if err := writeArchive(folder, t.format, out, time.Now()); err != nil {
		return err
	}
	fmt.Fprintln(b.stdout, "wrote "+out)
	return nil
}

// stagePrograms builds the two programs for this machine into a folder.
func (b *builder) stagePrograms(folder string) error {
	if err := b.buildCLI(b.goarch, filepath.Join(folder, b.exe("alamino"))); err != nil {
		return err
	}
	return b.buildApp(b.goarch, filepath.Join(folder, b.exe("alamino-app")))
}

func (b *builder) stageLinux(folder string) error {
	if err := b.stagePrograms(folder); err != nil {
		return err
	}
	for _, name := range []string{"alamino.desktop", "alamino.apparmor"} {
		if err := copyFile(b.path("build", "linux", name), filepath.Join(folder, name)); err != nil {
			return err
		}
	}
	return copyFile(b.path("build", "appicon.png"), filepath.Join(folder, "alamino.png"))
}

// stageMac builds both programs for every processor of the target, joins each
// into one universal program, and lays out the signed bundle.
func (b *builder) stageMac(t target, stage, bundle string) error {
	universal := map[string]string{}
	for _, name := range []string{"alamino", "alamino-app"} {
		var thin []string
		for _, arch := range t.arches {
			out := filepath.Join(stage, name+"-"+arch)
			var err error
			if name == "alamino" {
				err = b.buildCLI(arch, out)
			} else {
				err = b.buildApp(arch, out)
			}
			if err != nil {
				return err
			}
			thin = append(thin, out)
		}
		joined := filepath.Join(stage, name)
		if err := b.run(command{name: "lipo", args: append([]string{"-create", "-output", joined}, thin...)}); err != nil {
			return err
		}
		universal[name] = joined
	}
	return b.macBundle(bundle, universal["alamino-app"], universal["alamino"])
}
