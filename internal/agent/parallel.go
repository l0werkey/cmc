package agent

import (
	"context"
	"sync"

	"github.com/sergi/go-diff/diffmatchpatch"

	"github.com/lowerkey/cmc/internal/vfs"
)

func RunParallel(
	ctx context.Context,
	cfg RunConfig,
	originalContent, path string,
	tasks []Task,
) (string, error) {
	outputs := make([]string, len(tasks))
	var wg sync.WaitGroup

	for i, task := range tasks {
		wg.Add(1)
		go func(i int, task Task) {
			defer wg.Done()

			isolated := vfs.New()
			isolated.Add(path, originalContent)

			exec := NewExecutor(isolated, path)
			if cfg.OnProgress != nil {
				exec.OnTool = func(name, preview string, edits int) {
					cfg.OnProgress(Progress{
						File:    path,
						Phase:   task.Focus,
						Tool:    name,
						Preview: preview,
						Edits:   edits,
					})
				}
			}

			w := &Writer{p: cfg.WriterProvider, exec: exec}
			w.RunFocused(ctx, cfg.WriterModel, path, isolated, task) //nolint

			final, _ := isolated.ReadFile(path, nil, nil)
			outputs[i] = final
		}(i, task)
	}

	wg.Wait()

	return mergeOutputs(originalContent, outputs), nil
}

// mergeOutputs computes a patch from (original -> each worker output) and applies
// them in sequence. diffmatchpatch fuzzy-matches context so non-overlapping patches
// from different workers compose correctly even after earlier patches shift line numbers.
func mergeOutputs(original string, outputs []string) string {
	dmp := diffmatchpatch.New()
	result := original

	for _, output := range outputs {
		if output == "" || output == original {
			continue
		}
		diffs := dmp.DiffMain(original, output, false)
		patches := dmp.PatchMake(original, diffs)
		applied, _ := dmp.PatchApply(patches, result)
		result = applied
	}

	return result
}
