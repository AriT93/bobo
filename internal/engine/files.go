package engine

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

var (
	ErrUnreadable = errors.New("cannot read file")
	ErrTooLarge   = errors.New("bobo engine upload limit is 15 MiB per document")
	ErrDirectory  = errors.New("directory uploads are unsupported")
)

// Files receives open files borrowed for the duration of the call. An empty
// selection clears the input.
type Files interface {
	SetFiles(context.Context, string, Field, []*Upload) error
}

type Upload struct {
	handle   *os.File
	path     string
	size     int64
	modified int64
}

func (u *Upload) Name() string      { return filepath.Base(u.path) }
func (u *Upload) Size() int64       { return u.size }
func (u *Upload) Modified() int64   { return u.modified }
func (u *Upload) Close()            { u.handle.Close() }
func (u *Upload) Reader() io.Reader { return io.NewSectionReader(u.handle, 0, u.size) }

func OpenUpload(path string) (*Upload, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, ErrUnreadable
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, ErrUnreadable
	}
	if info.IsDir() {
		return nil, ErrDirectory
	}
	if !info.Mode().IsRegular() {
		return nil, ErrUnreadable
	}
	h, err := openUpload(path)
	if err != nil {
		return nil, ErrUnreadable
	}
	info, err = h.Stat()
	if err != nil || !info.Mode().IsRegular() || !validName(filepath.Base(path)) {
		h.Close()
		return nil, ErrUnreadable
	}
	return &Upload{h, path, info.Size(), info.ModTime().UnixMilli()}, nil
}

func validName(name string) bool {
	return !strings.ContainsAny(name, "/\\") && strings.IndexFunc(name, func(r rune) bool { return !unicode.IsPrint(r) || r == unicode.ReplacementChar }) < 0
}

func CheckFiles(origin string, f Field, files []*Upload) error {
	if origin == "" || origin == "null" || origin != f.Origin || f.Doc == "" || f.Type != "file" || f.Disabled || !f.Visible || len(files) > 1 && !f.Multiple {
		return ErrFillAborted
	}
	if f.WebkitDirectory {
		return ErrDirectory
	}

	for _, u := range files {
		if u == nil || u.handle == nil {
			return ErrUnreadable
		}
	}
	return nil
}

// Paths is for browsers that open files themselves. Check that the path
// still names the regular file that the user confirmed.
func Paths(files []*Upload) ([]string, error) {
	paths := make([]string, len(files))
	for i, u := range files {
		info, err := os.Stat(u.path)
		if err != nil || !info.Mode().IsRegular() || info.Size() != u.size || info.ModTime().UnixMilli() != u.modified {
			return nil, ErrUnreadable
		}
		opened, err := u.handle.Stat()
		if err != nil || !os.SameFile(info, opened) {
			return nil, ErrUnreadable
		}
		paths[i] = u.path
	}
	return paths, nil
}
