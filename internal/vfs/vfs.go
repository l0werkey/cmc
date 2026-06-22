package vfs

import (
	"fmt"
	"strings"
)

type File struct {
	Path    string
	Content string
	dirty   bool
}

type VFS struct {
	files map[string]*File
}

func New() *VFS {
	return &VFS{files: make(map[string]*File)}
}

func (v *VFS) Add(path, content string) {
	v.files[path] = &File{Path: path, Content: content}
}

func (v *VFS) Get(path string) (*File, bool) {
	f, ok := v.files[path]
	return f, ok
}

func (v *VFS) Paths() []string {
	paths := make([]string, 0, len(v.files))
	for p := range v.files {
		paths = append(paths, p)
	}
	return paths
}

func (v *VFS) LineCount(path string) int {
	f, ok := v.files[path]
	if !ok || f.Content == "" {
		return 0
	}
	return strings.Count(f.Content, "\n") + 1
}

func (v *VFS) ReadFile(path string, startLine, endLine *int) (string, error) {
	f, ok := v.files[path]
	if !ok {
		return "", fmt.Errorf("file not found: %s", path)
	}
	if startLine == nil && endLine == nil {
		return f.Content, nil
	}
	lines := strings.Split(f.Content, "\n")
	start := 1
	end := len(lines)
	if startLine != nil {
		start = *startLine
	}
	if endLine != nil {
		end = *endLine
	}
	if start < 1 {
		start = 1
	}
	if end > len(lines) {
		end = len(lines)
	}
	if start > end {
		return "", fmt.Errorf("start_line %d > end_line %d", start, end)
	}
	return strings.Join(lines[start-1:end], "\n"), nil
}

func (v *VFS) EditFile(path, oldStr, newStr string) error {
	f, ok := v.files[path]
	if !ok {
		return fmt.Errorf("file not found: %s", path)
	}
	count := strings.Count(f.Content, oldStr)
	switch count {
	case 0:
		return fmt.Errorf("no match found for old_string; expand the context window to include more surrounding lines to make the match unique")
	case 1:
		f.Content = strings.Replace(f.Content, oldStr, newStr, 1)
		f.dirty = true
		return nil
	default:
		return fmt.Errorf("found %d matches for old_string; add more surrounding context lines to make it unique", count)
	}
}

func (v *VFS) WriteFile(path, content string) error {
	f, ok := v.files[path]
	if !ok {
		return fmt.Errorf("file not found: %s", path)
	}
	f.Content = content
	f.dirty = true
	return nil
}

func (v *VFS) Snapshot() map[string]string {
	snap := make(map[string]string, len(v.files))
	for p, f := range v.files {
		snap[p] = f.Content
	}
	return snap
}

func (v *VFS) Restore(snap map[string]string) {
	for p, content := range snap {
		if f, ok := v.files[p]; ok {
			f.Content = content
			f.dirty = false
		}
	}
}

func (v *VFS) Dirty() []string {
	var out []string
	for p, f := range v.files {
		if f.dirty {
			out = append(out, p)
		}
	}
	return out
}

func (v *VFS) ResetDirty(path string) {
	if f, ok := v.files[path]; ok {
		f.dirty = false
	}
}
