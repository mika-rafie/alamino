package clone

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mika-rafie/alamino/internal/git"
)

// tree is the files of one commit as a file system. The names and sizes are
// read once, from one listing, and the content of a file is read from the
// repository when it is asked for.
type tree struct {
	ctx  context.Context
	dir  string
	root *node
}

// node is a file or a folder of the tree.
type node struct {
	name string
	// object is the id of a file's content. A folder has none.
	object  string
	size    int64
	folder  bool
	entries []*node // of a folder, by name
}

// symlinkMode is the mode git gives a symbolic link.
const symlinkMode = "120000"

// newTree reads the output of git ls-tree -r -l -z: one record per file,
// "<mode> <type> <object> <size>\t<path>", each ended by a zero byte.
func newTree(ctx context.Context, dir string, listing []byte) (*tree, error) {
	root := &node{name: ".", folder: true}
	for _, record := range bytes.Split(listing, []byte{0}) {
		if len(record) == 0 {
			continue
		}
		meta, file, found := strings.Cut(string(record), "\t")
		fields := strings.Fields(meta)
		if !found || len(fields) != 4 {
			return nil, fmt.Errorf("git listed a file in a form this program does not know: %q", record)
		}
		mode, kind, object := fields[0], fields[1], fields[2]
		// A submodule is a commit, not a file, and has no size.
		if kind != "blob" || mode == symlinkMode {
			continue
		}
		size, err := strconv.ParseInt(fields[3], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("git listed %q with the size %q", file, fields[3])
		}
		// A name io/fs cannot carry, such as one that is not UTF-8, is left
		// out: nothing read here depends on such a file.
		if !fs.ValidPath(file) {
			continue
		}
		root.add(strings.Split(file, "/"), object, size)
	}
	root.sort()
	return &tree{ctx: ctx, dir: dir, root: root}, nil
}

func (n *node) add(parts []string, object string, size int64) {
	if len(parts) == 1 {
		n.entries = append(n.entries, &node{name: parts[0], object: object, size: size})
		return
	}
	i := slices.IndexFunc(n.entries, func(e *node) bool { return e.folder && e.name == parts[0] })
	if i < 0 {
		n.entries = append(n.entries, &node{name: parts[0], folder: true})
		i = len(n.entries) - 1
	}
	n.entries[i].add(parts[1:], object, size)
}

func (n *node) sort() {
	slices.SortFunc(n.entries, func(a, b *node) int { return cmp.Compare(a.name, b.name) })
	for _, e := range n.entries {
		if e.folder {
			e.sort()
		}
	}
}

// find returns the node at a path that fs.ValidPath accepts.
func (t *tree) find(op, name string) (*node, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: op, Path: name, Err: fs.ErrInvalid}
	}
	at := t.root
	if name == "." {
		return at, nil
	}
	for _, part := range strings.Split(name, "/") {
		i, found := slices.BinarySearchFunc(at.entries, part, func(e *node, name string) int { return cmp.Compare(e.name, name) })
		if !at.folder || !found {
			return nil, &fs.PathError{Op: op, Path: name, Err: fs.ErrNotExist}
		}
		at = at.entries[i]
	}
	return at, nil
}

// Open implements fs.FS.
func (t *tree) Open(name string) (fs.File, error) {
	n, err := t.find("open", name)
	if err != nil {
		return nil, err
	}
	if n.folder {
		return &openFolder{node: n, path: name}, nil
	}
	return &openFile{tree: t, node: n, path: name}, nil
}

// ReadFile implements fs.ReadFileFS.
func (t *tree) ReadFile(name string) ([]byte, error) {
	n, err := t.find("read", name)
	if err != nil {
		return nil, err
	}
	if n.folder {
		return nil, &fs.PathError{Op: "read", Path: name, Err: errors.New("is a folder")}
	}
	content, err := t.content(n)
	if err != nil {
		return nil, &fs.PathError{Op: "read", Path: name, Err: err}
	}
	return content, nil
}

// ReadDir implements fs.ReadDirFS.
func (t *tree) ReadDir(name string) ([]fs.DirEntry, error) {
	n, err := t.find("readdir", name)
	if err != nil {
		return nil, err
	}
	if !n.folder {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: errors.New("not a folder")}
	}
	entries := make([]fs.DirEntry, len(n.entries))
	for i, e := range n.entries {
		entries[i] = info{e}
	}
	return entries, nil
}

// Stat implements fs.StatFS.
func (t *tree) Stat(name string) (fs.FileInfo, error) {
	n, err := t.find("stat", name)
	if err != nil {
		return nil, err
	}
	return info{n}, nil
}

// content reads a file's content from the repository, by the id of the
// content and not by its path, so no name from the project reaches git.
func (t *tree) content(n *node) ([]byte, error) {
	if !isObjectID(n.object) {
		return nil, fmt.Errorf("git gave the content the id %q", n.object)
	}
	return git.RunRaw(t.ctx, t.dir, "cat-file", "blob", n.object)
}

// info describes a node, as a file's description and as a folder's entry.
type info struct {
	node *node
}

func (i info) Name() string { return i.node.name }
func (i info) Size() int64  { return i.node.size }
func (i info) IsDir() bool  { return i.node.folder }
func (i info) Sys() any     { return nil }

// ModTime is the zero time: a commit records no time for a file.
func (i info) ModTime() time.Time { return time.Time{} }

func (i info) Mode() fs.FileMode {
	if i.node.folder {
		return fs.ModeDir | 0o555
	}
	return 0o444
}

func (i info) Type() fs.FileMode          { return i.Mode().Type() }
func (i info) Info() (fs.FileInfo, error) { return i, nil }

// openFile is a file that reads its content at the first Read.
type openFile struct {
	tree   *tree
	node   *node
	path   string
	reader *bytes.Reader
}

func (f *openFile) Stat() (fs.FileInfo, error) { return info{f.node}, nil }
func (f *openFile) Close() error               { return nil }

func (f *openFile) Read(p []byte) (int, error) {
	if f.reader == nil {
		content, err := f.tree.content(f.node)
		if err != nil {
			return 0, &fs.PathError{Op: "read", Path: f.path, Err: err}
		}
		f.reader = bytes.NewReader(content)
	}
	return f.reader.Read(p)
}

// openFolder is a folder being listed.
type openFolder struct {
	node *node
	path string
	next int
}

func (d *openFolder) Stat() (fs.FileInfo, error) { return info{d.node}, nil }
func (d *openFolder) Close() error               { return nil }

func (d *openFolder) Read([]byte) (int, error) {
	return 0, &fs.PathError{Op: "read", Path: d.path, Err: errors.New("is a folder")}
}

// ReadDir implements fs.ReadDirFile: all that is left when count is zero or
// less, and otherwise at most count entries, with io.EOF once none is left.
func (d *openFolder) ReadDir(count int) ([]fs.DirEntry, error) {
	left := d.node.entries[d.next:]
	if count > 0 {
		if len(left) == 0 {
			return nil, io.EOF
		}
		left = left[:min(count, len(left))]
	}
	entries := make([]fs.DirEntry, len(left))
	for i, e := range left {
		entries[i] = info{e}
	}
	d.next += len(left)
	return entries, nil
}
