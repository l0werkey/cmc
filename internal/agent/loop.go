package agent

import (
	"context"
	"fmt"

	"github.com/lowerkey/cmc/internal/diff"
	"github.com/lowerkey/cmc/internal/provider"
	"github.com/lowerkey/cmc/internal/vfs"
)

const MaxRetries = 5

type FileResult struct {
	Path            string
	OriginalContent string
	ModifiedContent string
	UnifiedDiff     string
	VerifyResult    VerifyResult
	Changed         bool
	Err             error
}

type Progress struct {
	File      string
	FileN     int
	FileTotal int
	Phase     string
	Tool      string
	Preview   string
	Edits     int
}

type RunConfig struct {
	WriterProvider   provider.Provider
	VerifierProvider provider.Provider
	WriterModel      string
	VerifierModel    string
	OnProgress       func(Progress)
}

func ProcessFile(ctx context.Context, cfg RunConfig, v *vfs.VFS, path string) FileResult {
	original, err := v.ReadFile(path, nil, nil)
	if err != nil {
		return FileResult{Path: path, Err: err}
	}

	notify := func(phase, tool, preview string, edits int) {
		if cfg.OnProgress != nil {
			cfg.OnProgress(Progress{
				File:    path,
				Phase:   phase,
				Tool:    tool,
				Preview: preview,
				Edits:   edits,
			})
		}
	}

	notify("planning", "", "", 0)
	tasks, err := NewPlanner(cfg.WriterProvider).Plan(ctx, cfg.WriterModel, path, original)
	if err != nil {
		return processSingleWriter(ctx, cfg, v, path, original, notify)
	}
	if len(tasks) == 0 {
		return FileResult{Path: path, OriginalContent: original, ModifiedContent: original}
	}

	notify(fmt.Sprintf("cleaning (%d tasks)", len(tasks)), "", "", 0)
	modified, err := RunParallel(ctx, cfg, original, path, tasks)
	if err != nil {
		return FileResult{Path: path, Err: fmt.Errorf("parallel writers: %w", err)}
	}

	if err := v.WriteFile(path, modified); err != nil {
		return FileResult{Path: path, Err: err}
	}

	return verifyLoop(ctx, cfg, v, path, original, modified, notify)
}

func processSingleWriter(ctx context.Context, cfg RunConfig, v *vfs.VFS, path, original string, notify func(string, string, string, int)) FileResult {
	notify("cleaning", "", "", 0)

	exec := NewExecutor(v, path)
	exec.OnTool = func(name, preview string, edits int) {
		notify("cleaning", name, preview, edits)
	}

	writer := &Writer{p: cfg.WriterProvider, exec: exec}
	if err := writer.Run(ctx, cfg.WriterModel, path, v, BuildExtraContext(v, path)); err != nil {
		return FileResult{Path: path, Err: err}
	}

	modified, _ := v.ReadFile(path, nil, nil)
	return verifyLoop(ctx, cfg, v, path, original, modified, notify)
}

func verifyLoop(ctx context.Context, cfg RunConfig, v *vfs.VFS, path, original, modified string, notify func(string, string, string, int)) FileResult {
	verifier := NewVerifier(cfg.VerifierProvider)

	for attempt := 0; attempt < MaxRetries; attempt++ {
		if modified == original {
			return FileResult{Path: path, OriginalContent: original, ModifiedContent: modified}
		}

		udiff := diff.Unified(path, original, modified)

		notify("verifying", "", "", 0)
		result, err := verifier.Check(ctx, cfg.VerifierModel, path, original, modified, udiff)
		if err != nil {
			return FileResult{Path: path, Err: fmt.Errorf("verifier: %w", err)}
		}

		if result.Decision == "APPROVED" {
			return FileResult{
				Path:            path,
				OriginalContent: original,
				ModifiedContent: modified,
				UnifiedDiff:     udiff,
				VerifyResult:    result,
				Changed:         true,
			}
		}

		if attempt+1 == MaxRetries {
			return FileResult{
				Path: path,
				Err:  fmt.Errorf("verifier rejected after %d attempts:\n%s", MaxRetries, result.RejectionReason),
			}
		}

		notify(fmt.Sprintf("refining (%d/%d)", attempt+2, MaxRetries), "", "", 0)

		exec := NewExecutor(v, path)
		writer := &Writer{p: cfg.WriterProvider, exec: exec}

		if err := writer.FixRejection(ctx, cfg.WriterModel, path, result.RejectionReason, v); err != nil {
			return FileResult{Path: path, Err: err}
		}

		modified, _ = v.ReadFile(path, nil, nil)
	}

	return FileResult{Path: path, Err: fmt.Errorf("exceeded max retries")}
}
