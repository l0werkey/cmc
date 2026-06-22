package agent

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/lowerkey/cmc/internal/provider"
	"github.com/lowerkey/cmc/internal/vfs"
)

var ToolDefs = []provider.ToolDef{
	{
		Name:        "list_files",
		Description: "List all files in the project with their line counts.",
		Parameters:  json.RawMessage(`{"type":"object","properties":{},"required":[]}`),
	},
	{
		Name:        "read_file",
		Description: "Read the content of a file. Optionally specify a line range.",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"path":       {"type":"string","description":"File path"},
				"start_line": {"type":"integer","description":"1-indexed start line (inclusive)"},
				"end_line":   {"type":"integer","description":"1-indexed end line (inclusive)"}
			},
			"required": ["path"]
		}`),
	},
	{
		Name:        "edit_file",
		Description: "Replace a unique string in the target file. old_string must match exactly once or the call fails.",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"path":       {"type":"string","description":"Target file path (must be the file being cleaned)"},
				"old_string": {"type":"string","description":"Exact string to find (must be unique in the file)"},
				"new_string": {"type":"string","description":"Replacement string"}
			},
			"required": ["path","old_string","new_string"]
		}`),
	},
	{
		Name:        "write_file",
		Description: "Fully overwrite the target file. Use only when surgical edits are impractical.",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"path":    {"type":"string","description":"Target file path (must be the file being cleaned)"},
				"content": {"type":"string","description":"Complete new file content"}
			},
			"required": ["path","content"]
		}`),
	},
}

type Executor struct {
	vfs        *vfs.VFS
	targetPath string
	editCount  int
	OnTool     func(name, preview string, editCount int)
}

func NewExecutor(v *vfs.VFS, targetPath string) *Executor {
	return &Executor{vfs: v, targetPath: targetPath}
}

func (e *Executor) Execute(name string, input json.RawMessage) (string, error) {
	switch name {
	case "list_files":
		return e.listFiles()
	case "read_file":
		return e.readFile(input)
	case "edit_file":
		return e.editFile(input)
	case "write_file":
		return e.writeFile(input)
	default:
		return "", fmt.Errorf("unknown tool: %s", name)
	}
}

func (e *Executor) listFiles() (string, error) {
	paths := e.vfs.Paths()
	sort.Strings(paths)
	var sb strings.Builder
	for _, p := range paths {
		fmt.Fprintf(&sb, "%s (%d lines)\n", p, e.vfs.LineCount(p))
	}
	if e.OnTool != nil {
		e.OnTool("list_files", "", e.editCount)
	}
	return sb.String(), nil
}

func (e *Executor) readFile(input json.RawMessage) (string, error) {
	var args struct {
		Path      string `json:"path"`
		StartLine *int   `json:"start_line"`
		EndLine   *int   `json:"end_line"`
	}
	if err := json.Unmarshal(input, &args); err != nil {
		return "", err
	}
	out, err := e.vfs.ReadFile(args.Path, args.StartLine, args.EndLine)
	if err != nil {
		return "", err
	}
	if e.OnTool != nil {
		e.OnTool("read_file", args.Path, e.editCount)
	}
	return out, nil
}

func (e *Executor) editFile(input json.RawMessage) (string, error) {
	var args struct {
		Path      string `json:"path"`
		OldString string `json:"old_string"`
		NewString string `json:"new_string"`
	}
	if err := json.Unmarshal(input, &args); err != nil {
		return "", err
	}
	if args.Path != e.targetPath {
		return "", fmt.Errorf("edit_file: cannot edit %q, only %q is writable in this session", args.Path, e.targetPath)
	}
	if err := e.vfs.EditFile(args.Path, args.OldString, args.NewString); err != nil {
		return "", err
	}
	e.editCount++
	if e.OnTool != nil {
		preview := firstLine(args.OldString) + " → " + firstLine(args.NewString)
		e.OnTool("edit_file", preview, e.editCount)
	}
	return "OK", nil
}

func (e *Executor) writeFile(input json.RawMessage) (string, error) {
	var args struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal(input, &args); err != nil {
		return "", err
	}
	if args.Path != e.targetPath {
		return "", fmt.Errorf("write_file: cannot write %q, only %q is writable in this session", args.Path, e.targetPath)
	}
	if err := e.vfs.WriteFile(args.Path, args.Content); err != nil {
		return "", err
	}
	e.editCount++
	if e.OnTool != nil {
		e.OnTool("write_file", "full rewrite", e.editCount)
	}
	return "OK (full overwrite)", nil
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
