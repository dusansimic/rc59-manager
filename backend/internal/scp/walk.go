package scp

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// visitor receives the entries of a local tree in protocol order.
type visitor interface {
	dir(path, name string, info fs.FileInfo) error
	endDir() error
	file(path, name string, info fs.FileInfo) error
	skip(path, reason string)
}

// walkTop walks one top-level path chosen by the user. A top-level symlink
// is followed. Symlinks deeper in the tree are followed only when the target
// is inside the real path of the top-level folder; others are skipped.
func walkTop(top string, v visitor) error {
	real, err := filepath.EvalSymlinks(top)
	if err != nil {
		return fmt.Errorf("resolve %s: %w", top, err)
	}
	info, err := os.Stat(real)
	if err != nil {
		return fmt.Errorf("stat %s: %w", top, err)
	}
	w := &walker{v: v, root: real, onStack: map[string]bool{}}
	return w.visit(real, filepath.Base(top), info, true)
}

type walker struct {
	v       visitor
	root    string
	onStack map[string]bool
}

func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (w *walker) visit(path, name string, info fs.FileInfo, top bool) error {
	switch {
	case info.IsDir():
		if w.onStack[path] {
			w.v.skip(path, "symlink loop")
			return nil
		}
		w.onStack[path] = true
		defer delete(w.onStack, path)
		if err := w.v.dir(path, name, info); err != nil {
			return err
		}
		entries, err := os.ReadDir(path)
		if err != nil {
			return fmt.Errorf("read folder %s: %w", path, err)
		}
		slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
		for _, e := range entries {
			if err := w.child(filepath.Join(path, e.Name()), e.Name()); err != nil {
				return err
			}
		}
		return w.v.endDir()
	case info.Mode().IsRegular():
		return w.v.file(path, name, info)
	default:
		return w.skipped(path, "not a regular file or folder")
	}
}

// skipped reports a skipped entry. It returns nil: a skip is not an error.
func (w *walker) skipped(path, why string) error {
	w.v.skip(path, why)
	return nil
}

func (w *walker) child(path, name string) error {
	if strings.ContainsRune(name, '\n') {
		return w.skipped(path, "name has a newline")
	}
	lst, err := os.Lstat(path)
	if err != nil {
		return w.skipped(path, "cannot stat: "+err.Error())
	}
	if lst.Mode()&fs.ModeSymlink == 0 {
		return w.visit(path, name, lst, false)
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return w.skipped(path, "broken symlink")
	}
	if !within(w.root, real) {
		return w.skipped(path, "symlink points outside the source folder")
	}
	info, err := os.Stat(real)
	if err != nil {
		return w.skipped(path, "broken symlink")
	}
	return w.visit(real, name, info, false)
}

type sizeVisitor struct{ total int64 }

func (s *sizeVisitor) dir(string, string, fs.FileInfo) error { return nil }
func (s *sizeVisitor) endDir() error                         { return nil }
func (s *sizeVisitor) file(_, _ string, i fs.FileInfo) error { s.total += i.Size(); return nil }
func (s *sizeVisitor) skip(string, string)                   {}

// TotalSize returns the number of data bytes Send would upload.
func TotalSize(localPaths []string) (int64, error) {
	var s sizeVisitor
	for _, p := range localPaths {
		if err := walkTop(p, &s); err != nil {
			return 0, err
		}
	}
	return s.total, nil
}
