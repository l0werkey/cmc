package agent

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/lowerkey/cmc/internal/provider"
	"github.com/lowerkey/cmc/internal/vfs"
)

const writerSystemPrompt = `You are a code quality agent. Apply Clean Code improvements to the target file.

HARD CONSTRAINTS — never violate:
- Never rename public/exported identifiers:
    Go (.go):                  any capitalized identifier
    Python (.py):              any name without a leading underscore
    TypeScript/JS (.ts/.tsx/.js/.jsx): any name preceded by "export"
    Java (.java):              any name with "public" modifier
    Other languages:           when in doubt, leave it alone
- Never change program behavior — preserve all logic, control flow, return values, side effects.
- Dead code: only remove if provably unused within the files provided. Uncertain → leave it.
- Prefer surgical edit_file calls. write_file is a last resort.

WHAT TO FIX:
- Private names that are single letters, abbreviations, or require guessing (lc, vu, d, r, t) — rename to descriptive names
- Nesting more than 2 levels deep — use early returns / guard clauses
- The same logic duplicated in the same file — extract a shared helper
- Comments that only describe what the code does — remove them; the code should speak for itself
- Keep comments that explain WHY, a non-obvious constraint, or a workaround
- Manual reimplementation of builtins — use the language's built-in min/max/sum/sorted/etc.
- Files opened without context managers

WHAT NOT TO TOUCH:
- Code that is already clear and readable
- Changes where you are genuinely unsure whether the result is better
- Anything that could alter runtime behavior

If after review no improvements are needed, stop without calling any tools.
You can read other files with read_file for context, but only edit the target file.`

type Writer struct {
	p    provider.Provider
	exec *Executor
}

func (w *Writer) Run(ctx context.Context, model, targetPath string, v *vfs.VFS, extraContext string) error {
	content, err := v.ReadFile(targetPath, nil, nil)
	if err != nil {
		return fmt.Errorf("read target: %w", err)
	}
	userMsg := fmt.Sprintf("TARGET FILE: %s\n\n```\n%s\n```\n\n%s", targetPath, content, extraContext)
	_, err = w.runLoop(ctx, model, []provider.Message{{Role: "user", Content: userMsg}}, writerSystemPrompt)
	if err != nil {
		return fmt.Errorf("writer: %w", err)
	}
	return nil
}

// FixRejection runs a targeted single writer to address a specific verifier rejection.
// It operates on the current VFS content (whatever was already applied) rather than
// restoring to original, so the writer sees exactly what was attempted and fixes
// only the flagged issue.
func (w *Writer) FixRejection(ctx context.Context, model, targetPath, rejectionReason string, v *vfs.VFS) error {
	content, err := v.ReadFile(targetPath, nil, nil)
	if err != nil {
		return fmt.Errorf("read target: %w", err)
	}

	system := `You are a code quality agent fixing a specific verifier rejection.
Read the file as it currently stands. Make only the change needed to address the rejection below.
Do not add, remove, or alter anything else.

Constraints (never violate):
- Never rename public/exported identifiers
- Never change program behavior, control flow, return values, or side effects`

	userMsg := fmt.Sprintf("File: %s\n\nRejection reason:\n%s\n\nCurrent content:\n```\n%s\n```",
		targetPath, rejectionReason, content)

	_, err = w.runLoop(ctx, model, []provider.Message{{Role: "user", Content: userMsg}}, system)
	if err != nil {
		return fmt.Errorf("fix rejection: %w", err)
	}
	return nil
}

func (w *Writer) runLoop(ctx context.Context, model string, messages []provider.Message, system string) ([]provider.Message, error) {
	for {
		resp, err := w.p.Chat(ctx, provider.ChatRequest{
			Model:    model,
			System:   system,
			Messages: messages,
			Tools:    ToolDefs,
		})
		if err != nil {
			return messages, err
		}
		messages = append(messages, provider.Message{
			Role:      "assistant",
			Content:   resp.Content,
			ToolCalls: resp.ToolCalls,
		})
		if len(resp.ToolCalls) == 0 {
			return messages, nil
		}
		var results []provider.ToolResult
		for _, tc := range resp.ToolCalls {
			out, toolErr := w.exec.Execute(tc.Name, tc.Input)
			if toolErr != nil {
				out = "ERROR: " + toolErr.Error()
			}
			results = append(results, provider.ToolResult{ToolCallID: tc.ID, Content: out})
		}
		messages = append(messages, provider.Message{Role: "user", ToolResults: results})
	}
}

// RunFocused runs a writer scoped to a single planner task.
func (w *Writer) RunFocused(ctx context.Context, model, targetPath string, v *vfs.VFS, task Task) error {
	content, err := v.ReadFile(targetPath, nil, nil)
	if err != nil {
		return fmt.Errorf("read target: %w", err)
	}

	system := fmt.Sprintf(`You are a code quality agent with one specific task.

TASK
  Focus:      %s
  Issue:      %s
  Fix:        %s

Make ONLY the changes needed for this task. Do not touch anything outside of "%s".
If you cannot make the change safely without affecting behavior, call no tools.

Constraints (never violate):
- Never rename public/exported identifiers
- Never change behavior, control flow, return values, or side effects
- Prefer edit_file for surgical changes; write_file only as a last resort`, task.Focus, task.Issue, task.Suggestion, task.Focus)

	userMsg := fmt.Sprintf("File: %s\n\n```\n%s\n```", targetPath, content)

	_, err = w.runLoop(ctx, model, []provider.Message{{Role: "user", Content: userMsg}}, system)
	if err != nil {
		return fmt.Errorf("focused writer (%s): %w", task.Focus, err)
	}
	return nil
}

func BuildExtraContext(v *vfs.VFS, targetPath string) string {
	paths := v.Paths()
	if len(paths) <= 1 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("OTHER FILES IN PROJECT (read-only, use read_file to inspect):\n")
	for _, p := range paths {
		if p == targetPath {
			continue
		}
		sb.WriteString(fmt.Sprintf("  %s (%d lines)\n", filepath.Base(p), v.LineCount(p)))
	}
	return sb.String()
}
