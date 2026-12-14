// Package roworkspace exposes a bounded, read-only view of one trusted local
// project. It is not a sandbox for untrusted mounts or concurrent local writers.
package roworkspace

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxFile    = 256 << 10
	maxEntries = 4096
	maxScan    = 16 << 20
	maxResults = 100
	maxDepth   = 32
	timeout    = 5 * time.Second
)

var (
	errDenied = errors.New("workspace path unavailable or not permitted")
	errLimit  = errors.New("workspace limit exceeded; select a smaller workspace or a narrower query")
	errText   = errors.New("file is not readable UTF-8 text or contains sensitive content")
)

type Workspace struct{ root *os.Root }
type Entry struct {
	Name  string `json:"name"`
	IsDir bool   `json:"isDir"`
}
type Match struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

// Open requires an explicit project directory. Only trusted, preselected
// paths should be supplied by the operator, never a request parameter.
func Open(root string) (*Workspace, error) {
	if !filepath.IsAbs(root) {
		return nil, errDenied
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, errDenied
	}
	info, err := os.Lstat(abs)
	if err != nil || !info.IsDir() || !listable(info) {
		return nil, errDenied
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil || filepath.Dir(real) == real {
		return nil, errDenied
	}
	if home, err := os.UserHomeDir(); err == nil {
		for _, p := range []string{home, filepath.Join(home, "Desktop")} {
			if st, e := os.Stat(p); e == nil && os.SameFile(info, st) {
				return nil, errDenied
			}
		}
	}
	r, err := os.OpenRoot(real)
	if err != nil {
		return nil, errDenied
	}
	st, err := r.Stat(".")
	if err != nil || !os.SameFile(info, st) {
		r.Close()
		return nil, errDenied
	}
	marker, err := r.Lstat(".git")
	if err != nil || (!marker.IsDir() && !marker.Mode().IsRegular()) {
		r.Close()
		return nil, errors.New("workspace requires a .git directory or worktree marker")
	}
	return &Workspace{root: r}, nil
}

func (w *Workspace) Close() error { return w.root.Close() }

// descend opens one component at a time. Compare the opened directory to
// the directory inspected before opening, not just its name.
func descend(root *os.Root, name string) (*os.Root, error) {
	info, err := root.Lstat(name)
	if err != nil || !info.IsDir() || !listable(info) {
		return nil, errDenied
	}
	child, err := root.OpenRoot(name)
	if err != nil {
		return nil, errDenied
	}
	after, err := child.Stat(".")
	if err != nil || !os.SameFile(info, after) {
		child.Close()
		return nil, errDenied
	}
	return child, nil
}

// directory always returns an independently owned handle.
func (w *Workspace) directory(ctx context.Context, dir string) (*os.Root, error) {
	if dir == "" {
		dir = "."
	}
	if !validPath(dir) {
		return nil, errDenied
	}
	current, err := descend(w.root, ".")
	if err != nil {
		return nil, err
	}
	if dir != "." {
		for name := range strings.SplitSeq(dir, "/") {
			if err := ctx.Err(); err != nil {
				current.Close()
				return nil, err
			}
			next, err := descend(current, name)
			current.Close()
			if err != nil {
				return nil, err
			}
			current = next
		}
	}
	return current, nil
}

func entries(ctx context.Context, root *os.Root, budget *int) ([]Entry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f, err := root.Open(".")
	if err != nil {
		return nil, errDenied
	}
	defer f.Close()
	items, err := f.ReadDir(*budget + 1)
	if err != nil && err != io.EOF {
		return nil, errDenied
	}
	*budget -= len(items)
	if *budget < 0 {
		return nil, errLimit
	}
	out := make([]Entry, 0, len(items))
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		name := item.Name()
		if !allowedName(name) {
			continue
		}
		st, err := root.Lstat(name)
		if err != nil || (!st.IsDir() && !st.Mode().IsRegular()) {
			continue
		}
		if !listable(st) {
			continue
		}
		out = append(out, Entry{Name: name, IsDir: st.IsDir()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (w *Workspace) List(ctx context.Context, dir string) ([]Entry, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	root, err := w.directory(ctx, dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	budget := maxEntries
	return entries(ctx, root, &budget)
}

func read(ctx context.Context, root *os.Root, name string, remaining *int) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() {
		return "", errDenied
	}
	if info.Size() > maxFile {
		return "", errText
	}
	f, err := root.OpenFile(name, os.O_RDONLY|readFlags, 0)
	if err != nil {
		return "", errDenied
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || !os.SameFile(info, st) || !singleLink(f, st) {
		return "", errDenied
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(min(*remaining, maxFile))+1))
	*remaining -= len(data)
	if *remaining < 0 {
		return "", errLimit
	}
	if err != nil {
		return "", errDenied
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if len(data) > maxFile || bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) || sensitive.Match(data) {
		return "", errText
	}
	return string(data), nil
}

func (w *Workspace) Read(ctx context.Context, name string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if name == "." || !validPath(name) {
		return "", errDenied
	}
	root, err := w.directory(ctx, path.Dir(name))
	if err != nil {
		return "", err
	}
	defer root.Close()
	budget := maxFile
	return read(ctx, root, path.Base(name), &budget)
}

type search struct {
	entries, bytes int
	query          string
	matches        []Match
}

func (w *Workspace) Search(ctx context.Context, query string) ([]Match, error) {
	if strings.TrimSpace(query) == "" || len(query) > 256 || !utf8.ValidString(query) || strings.ContainsAny(query, "\r\n\x00") {
		return nil, errors.New("expected a single-line query of 1-256 bytes")
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	s := search{entries: maxEntries, bytes: maxScan, query: query, matches: []Match{}}
	if err := s.walk(ctx, w.root, "", 0); err != nil {
		return nil, err
	}
	return s.matches, ctx.Err()
}

func (s *search) walk(ctx context.Context, root *os.Root, prefix string, depth int) error {
	if depth > maxDepth {
		return errLimit
	}
	list, err := entries(ctx, root, &s.entries)
	if err != nil {
		return err
	}
	for _, entry := range list {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := path.Join(prefix, entry.Name)
		if !validPath(name) {
			continue
		}
		if entry.IsDir {
			child, err := descend(root, entry.Name)
			if err != nil {
				continue
			}
			err = s.walk(ctx, child, name, depth+1)
			child.Close()
			if err != nil {
				return err
			}
			continue
		}
		content, err := read(ctx, root, entry.Name, &s.bytes)
		if errors.Is(err, errText) || errors.Is(err, errDenied) {
			continue
		}
		if err != nil {
			return err
		}
		n := 0
		for line := range strings.SplitSeq(content, "\n") {
			if err := ctx.Err(); err != nil {
				return err
			}
			n++
			if strings.Contains(line, s.query) {
				if len(s.matches) >= maxResults || len(line) > 2048 {
					return errLimit
				}
				s.matches = append(s.matches, Match{Path: name, Line: n, Text: strings.TrimSuffix(line, "\r")})
			}
		}
	}
	return nil
}
