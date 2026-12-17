package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// archived is one file of an archive, read into memory. The archives hold two
// programs and a few small files, so memory is not a concern.
type archived struct {
	mode fs.FileMode
	data []byte
}

// writeArchive packs the files of a staged folder into an archive, under the
// folder's own name, in a fixed order, each dated packedAt.
func writeArchive(stagedFolder, format, out string, packedAt time.Time) error {
	files, err := readFolder(stagedFolder)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)

	var packed bytes.Buffer
	switch format {
	case "zip":
		writer := zip.NewWriter(&packed)
		for _, name := range names {
			header := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: packedAt}
			header.SetMode(files[name].mode)
			file, err := writer.CreateHeader(header)
			if err != nil {
				return err
			}
			if _, err := file.Write(files[name].data); err != nil {
				return err
			}
		}
		if err := writer.Close(); err != nil {
			return err
		}
	case "tar.gz":
		compressor := gzip.NewWriter(&packed)
		writer := tar.NewWriter(compressor)
		for _, name := range names {
			header := &tar.Header{
				Name:     name,
				Mode:     int64(files[name].mode.Perm()),
				Size:     int64(len(files[name].data)),
				ModTime:  packedAt,
				Typeflag: tar.TypeReg,
				Format:   tar.FormatPAX,
			}
			if err := writer.WriteHeader(header); err != nil {
				return err
			}
			if _, err := writer.Write(files[name].data); err != nil {
				return err
			}
		}
		if err := writer.Close(); err != nil {
			return err
		}
		if err := compressor.Close(); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unknown archive format %q", format)
	}

	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	return os.WriteFile(out, packed.Bytes(), 0o644)
}

// readFolder reads every file under a folder, named from the folder itself
// with forward slashes: alamino.app/Contents/Info.plist.
func readFolder(folder string) (map[string]archived, error) {
	files := map[string]archived{}
	top := filepath.Base(folder)
	err := filepath.WalkDir(folder, func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file, and an archive holds only regular files", file)
		}
		relative, err := filepath.Rel(folder, file)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		files[path.Join(top, filepath.ToSlash(relative))] = archived{mode: info.Mode().Perm(), data: data}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("%s holds no file", folder)
	}
	return files, nil
}

// readArchive reads every regular file of an archive.
func readArchive(file, format string) (map[string]archived, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	files := map[string]archived{}
	add := func(name string, mode fs.FileMode, content io.Reader) error {
		if name != path.Clean(name) || path.IsAbs(name) || strings.HasPrefix(name, "../") || strings.Contains(name, `\`) {
			return fmt.Errorf("the archive holds the unsafe path %q", name)
		}
		if _, twice := files[name]; twice {
			return fmt.Errorf("the archive holds %q twice", name)
		}
		data, err := io.ReadAll(content)
		if err != nil {
			return err
		}
		files[name] = archived{mode: mode.Perm(), data: data}
		return nil
	}

	switch format {
	case "zip":
		reader, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
		if err != nil {
			return nil, err
		}
		for _, member := range reader.File {
			if member.FileInfo().IsDir() {
				continue
			}
			if !member.Mode().IsRegular() {
				return nil, fmt.Errorf("the archive holds %q, which is not a regular file", member.Name)
			}
			content, err := member.Open()
			if err != nil {
				return nil, err
			}
			err = add(member.Name, member.Mode(), content)
			content.Close()
			if err != nil {
				return nil, err
			}
		}
	case "tar.gz":
		decompressor, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, err
		}
		reader := tar.NewReader(decompressor)
		for {
			header, err := reader.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return nil, err
			}
			if header.Typeflag == tar.TypeDir {
				continue
			}
			if header.Typeflag != tar.TypeReg {
				return nil, fmt.Errorf("the archive holds %q, which is not a regular file", header.Name)
			}
			if err := add(header.Name, fs.FileMode(header.Mode), reader); err != nil {
				return nil, err
			}
		}
	default:
		return nil, fmt.Errorf("unknown archive format %q", format)
	}
	return files, nil
}
