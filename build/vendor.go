package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/mika-rafie/alamino/internal/qualitytools"
)

// toolsFolder is the package that carries the quality tools, relative to the
// repository root.
const toolsFolder = "internal/qualitytools"

// vendorTools writes internal/qualitytools/vendored/ from qualitytools.Tools:
// for each tool, the files of VendoredFiles at its pinned commit, then its
// patches. It is the one step that fetches a tool, and a developer runs it
// when a pin or a patch changes.
func (b *builder) vendorTools() error {
	scratch, err := os.MkdirTemp("", "alamino-vendor-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch)

	for _, tool := range qualitytools.Tools {
		clone := filepath.Join(scratch, tool.Name)
		if err := b.run(command{name: "git", args: []string{"clone", "--quiet", "--no-checkout", tool.Repository, clone}}); err != nil {
			return err
		}
		if err := b.run(command{name: "git", args: []string{"-C", clone, "checkout", "--quiet", "--detach", tool.Commit}}); err != nil {
			return err
		}

		dest := b.path(toolsFolder, "vendored", tool.Name)
		if err := os.RemoveAll(dest); err != nil {
			return err
		}
		for _, name := range qualitytools.VendoredFiles {
			if err := copyTree(filepath.Join(clone, name), filepath.Join(dest, name)); err != nil {
				return fmt.Errorf("%s: %w", tool.Name, err)
			}
		}
		for _, patch := range tool.Patches {
			// The paths of a patch are from the top of the tool's
			// repository, which is dest here.
			err := b.run(command{name: "git", args: []string{
				"apply", "--directory", filepath.ToSlash(filepath.Join(toolsFolder, "vendored", tool.Name)),
				filepath.ToSlash(filepath.Join(toolsFolder, "patches", patch)),
			}})
			if err != nil {
				return err
			}
		}
	}
	fmt.Fprintln(b.stdout, "Vendored the quality tools into", filepath.Join(toolsFolder, "vendored"))
	return nil
}

// copyTree copies a file, or a folder with everything in it but the caches
// Python leaves.
func copyTree(source, dest string) error {
	return filepath.WalkDir(source, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && entry.Name() == "__pycache__" {
			return fs.SkipDir
		}
		rel, err := filepath.Rel(source, name)
		if err != nil {
			return err
		}
		target := filepath.Join(dest, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("%s is not a file", name)
		}
		content, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, content, 0o644)
	})
}
