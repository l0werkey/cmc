package cmd

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/bmatcuk/doublestar/v4"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/lowerkey/cmc/internal/agent"
	"github.com/lowerkey/cmc/internal/checker"
	"github.com/lowerkey/cmc/internal/config"
	"github.com/lowerkey/cmc/internal/job"
	"github.com/lowerkey/cmc/internal/provider"
	anthropicprovider "github.com/lowerkey/cmc/internal/provider/anthropic"
	openaiprovider "github.com/lowerkey/cmc/internal/provider/openai"
	openrouterprovider "github.com/lowerkey/cmc/internal/provider/openrouter"
	"github.com/lowerkey/cmc/internal/stash"
	"github.com/lowerkey/cmc/internal/tui"
	"github.com/lowerkey/cmc/internal/vfs"
	"github.com/spf13/cobra"
)

var knownProviders = []struct {
	name   string
	envVar string
	build  func(key string) provider.Provider
}{
	{"anthropic", "ANTHROPIC_API_KEY", func(k string) provider.Provider { return anthropicprovider.New(k) }},
	{"openai", "OPENAI_API_KEY", func(k string) provider.Provider { return openaiprovider.New(k) }},
	{"openrouter", "OPENROUTER_API_KEY", func(k string) provider.Provider { return openrouterprovider.New(k) }},
}

type flags struct {
	apply        bool
	applyStash   string
	model        string
	apiKey       string
	bg           bool
	bgLog        string
	status       string
	maxFileLines int
	force        bool
}

func Execute() {
	if err := buildRoot().Execute(); err != nil {
		os.Exit(1)
	}
}

func buildRoot() *cobra.Command {
	f := &flags{}

	cmd := &cobra.Command{
		Use:   "cmc [files...] [flags]",
		Short: "Clean my code: AI-powered Clean Code refactoring",
		Long: `cmc applies Clean Code principles to source files using an AI agent.
Changes are verified by a separate LLM session before anything touches disk.

Computed diffs are stashed automatically so you can apply them later
without re-running the model.

Providers are auto-detected from environment variables:
  ANTHROPIC_API_KEY, OPENAI_API_KEY, OPENROUTER_API_KEY`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return run(cmd.Context(), cmd, f, args)
		},
	}

	cmd.Flags().BoolVar(&f.apply, "apply", false, "Apply changes immediately without prompting")
	cmd.Flags().StringVar(&f.applyStash, "apply-stash", "", "Apply previously computed changes (omit value for last run)")
	cmd.Flags().Lookup("apply-stash").NoOptDefVal = "last"
	cmd.Flags().StringVar(&f.model, "model", "", "Show model picker (--model) or use a specific ID (--model gpt-4o)")
	cmd.Flags().Lookup("model").NoOptDefVal = "pick"
	cmd.Flags().StringVar(&f.apiKey, "api-key", "", "Override API key")
	cmd.Flags().BoolVar(&f.bg, "bg", false, "Run in background, log to .cmc/<job-id>.log")
	cmd.Flags().StringVar(&f.bgLog, "bg-log", "", "Internal: child process log path")
	cmd.Flags().StringVar(&f.status, "status", "", "Tail progress of a background job")
	cmd.Flags().IntVar(&f.maxFileLines, "max-file-lines", 800, "Warn if file exceeds this line count")
	cmd.Flags().BoolVar(&f.force, "force", false, "Skip big-file warning")

	_ = cmd.Flags().MarkHidden("bg-log")

	return cmd
}

func run(ctx context.Context, cmd *cobra.Command, f *flags, files []string) error {
	log := tui.NewLogger()

	if f.status != "" {
		return job.Tail(job.LogPath(f.status), os.Stdout)
	}

	if f.applyStash != "" {
		return runApplyStash(f.applyStash, log)
	}

	projectCfg, err := config.LoadProjectConfig()
	if err != nil {
		log.Warn(fmt.Sprintf("config: %v", err))
	}
	if projectCfg != nil {
		applyProjectConfig(cmd, f, projectCfg)
	}

	if len(files) == 0 && projectCfg != nil && len(projectCfg.Files) > 0 {
		files = projectCfg.Files
	}
	if len(files) == 0 {
		hint := ""
		if projectCfg == nil {
			hint = "\n\nTip: create config.cmc.json with a \"files\" key to set defaults."
		}
		return fmt.Errorf("no files specified\n\nUsage: cmc <file|glob> [...]  [--apply]%s", hint)
	}

	var exclude []string
	if projectCfg != nil {
		exclude = projectCfg.Exclude
	}
	files, err = expandPaths(files, exclude)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf("no files matched")
	}

	if f.bg {
		childArgs := stripArg(os.Args[1:], "--bg")
		id, err := job.Detach(childArgs)
		if err != nil {
			return fmt.Errorf("detach: %w", err)
		}
		fmt.Printf("job %s started\nCheck progress: cmc --status %s\n", id, id)
		return nil
	}

	named := detectProviders(f.apiKey)
	if len(named) == 0 {
		return fmt.Errorf("no API key found\n\nSet one of: ANTHROPIC_API_KEY, OPENAI_API_KEY, OPENROUTER_API_KEY")
	}

	selectedProvider, modelID, err := resolveModel(ctx, f, named, log)
	if err != nil {
		return err
	}

	showStashHint(files, log)

	v := vfs.New()
	for _, path := range files {
		content, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		v.Add(path, string(content))
	}

	if !f.force {
		for _, path := range files {
			n := v.LineCount(path)
			if n > f.maxFileLines {
				log.Warn(fmt.Sprintf("%s is %d lines (limit %d), pass --force to proceed", path, n, f.maxFileLines))
				return fmt.Errorf("file too large")
			}
		}
	}

	isBG := f.bgLog != ""

	var (
		statusProg  *tea.Program
		sendStatus  func(tui.StatusEvent)
		stashFiles  []stash.File
		pipelineErr error
	)

	cfg := agent.RunConfig{
		WriterProvider:   selectedProvider,
		VerifierProvider: selectedProvider,
		WriterModel:      modelID,
		VerifierModel:    modelID,
	}

	start := time.Now()

	if isBG {
		cfg.OnProgress = func(p agent.Progress) {
			if p.Tool == "" {
				log.FilePhase(p.File, p.Phase)
			}
		}
		stashFiles, pipelineErr = runPipeline(ctx, cfg, v, files, log)
	} else {
		statusProg, sendStatus = tui.NewStatusProgram()
		cfg.OnProgress = func(p agent.Progress) {
			sendStatus(tui.StatusEvent{Progress: p})
		}
		go func() {
			stashFiles, pipelineErr = runPipeline(ctx, cfg, v, files, log)
			sendStatus(tui.StatusEvent{Done: true})
		}()
		if _, err := statusProg.Run(); err != nil {
			return fmt.Errorf("status program: %w", err)
		}
	}

	if pipelineErr != nil {
		return pipelineErr
	}

	if len(stashFiles) == 0 {
		if len(files) == 1 {
			log.OK(fmt.Sprintf("%s already looks great", files[0]))
		} else {
			log.OK("all files already look great")
		}
		return nil
	}

	stashID := job.ID()
	stash.Save(stashID, stashFiles) //nolint

	for _, sf := range stashFiles {
		tui.PrintDiff(sf.Path, sf.UnifiedDiff)
		printChangeSummary(sf.VerifyResult)
	}

	if isBG {
		job.WriteStatus(f.bgLog, fmt.Sprintf("DONE apply: cmc --apply-stash %s", stashID))
		return nil
	}

	if f.apply {
		return applyFiles(stashFiles, stashID, start, log)
	}

	if tui.Confirm(applyQuestion(stashFiles)) {
		return applyFiles(stashFiles, stashID, start, log)
	}

	log.Info("changes saved, apply later: cmc --apply-stash")
	return nil
}

func runPipeline(ctx context.Context, cfg agent.RunConfig, v *vfs.VFS, files []string, log *tui.Logger) ([]stash.File, error) {
	type fileOut struct {
		idx int
		sf  stash.File
		ok  bool
	}

	ch := make(chan fileOut, len(files))
	var wg sync.WaitGroup

	for i, path := range files {
		wg.Add(1)
		go func(i int, path string) {
			defer wg.Done()

			// Each file gets its own VFS scope so parallel runs don't share state.
			fv := vfs.New()
			content, err := os.ReadFile(path)
			if err != nil {
				log.Fail(fmt.Sprintf("%s: %v", path, err))
				ch <- fileOut{idx: i}
				return
			}
			fv.Add(path, string(content))

			if cfg.OnProgress != nil {
				cfg.OnProgress(agent.Progress{
					File:      path,
					FileN:     i + 1,
					FileTotal: len(files),
					Phase:     "planning",
				})
			}

			result := agent.ProcessFile(ctx, cfg, fv, path)
			if result.Err != nil {
				log.Fail(fmt.Sprintf("%s: %v", path, result.Err))
				ch <- fileOut{idx: i}
				return
			}
			if !result.Changed {
				ch <- fileOut{idx: i}
				return
			}
			if err := checker.CheckPublicIdentifiers(path, result.OriginalContent, result.ModifiedContent); err != nil {
				log.Fail(fmt.Sprintf("%s: public identifier violation: %v", path, err))
				ch <- fileOut{idx: i}
				return
			}
			ch <- fileOut{
				idx: i,
				ok:  true,
				sf: stash.File{
					Path:            result.Path,
					OriginalContent: result.OriginalContent,
					ModifiedContent: result.ModifiedContent,
					UnifiedDiff:     result.UnifiedDiff,
					VerifyResult:    result.VerifyResult,
				},
			}
		}(i, path)
	}

	wg.Wait()
	close(ch)

	// Collect in original order.
	ordered := make([]stash.File, len(files))
	var results []stash.File
	for out := range ch {
		if out.ok {
			ordered[out.idx] = out.sf
		}
	}
	for _, sf := range ordered {
		if sf.Path != "" {
			results = append(results, sf)
		}
	}
	return results, nil
}

func runApplyStash(id string, log *tui.Logger) error {
	if id == "last" {
		var err error
		id, err = stash.LastID()
		if err != nil {
			return fmt.Errorf("no previous run found, run cmc on your files first")
		}
	}

	s, err := stash.Load(id)
	if err != nil {
		return err
	}

	ago := humanAgo(time.Since(s.CreatedAt))
	log.Info(fmt.Sprintf("changes from %s:", ago))

	for _, sf := range s.Files {
		tui.PrintDiff(sf.Path, sf.UnifiedDiff)
		printChangeSummary(sf.VerifyResult)
	}

	if !tui.Confirm(applyQuestion(s.Files)) {
		log.Info("cancelled")
		return nil
	}

	return applyFiles(s.Files, s.ID, time.Now(), log)
}

func applyFiles(files []stash.File, stashID string, start time.Time, log *tui.Logger) error {
	var applied, failed int
	for _, sf := range files {
		if err := os.WriteFile(sf.Path, []byte(sf.ModifiedContent), 0644); err != nil {
			log.Fail(fmt.Sprintf("%s: %v", sf.Path, err))
			failed++
			continue
		}
		applied++
	}
	stash.Delete(stashID)

	elapsed := time.Since(start).Round(time.Second)
	if failed == 0 {
		noun := "file"
		if applied != 1 {
			noun = "files"
		}
		log.OK(fmt.Sprintf("%d %s updated  ·  %s", applied, noun, elapsed))
	} else {
		log.Warn(fmt.Sprintf("%d applied, %d failed  ·  %s", applied, failed, elapsed))
	}
	return nil
}

func printChangeSummary(r agent.VerifyResult) {
	var behavioral []agent.VerifyChange
	cosmetic := 0
	for _, c := range r.Changes {
		if c.Classification == "BEHAVIORAL" {
			behavioral = append(behavioral, c)
		} else {
			cosmetic++
		}
	}

	for _, c := range r.Changes {
		if c.Classification != "BEHAVIORAL" {
			fmt.Printf("  %s %s\n", tui.StyleDim.Render("·"), c.Description)
		}
	}

	fmt.Println()

	if len(behavioral) == 0 {
		noun := "change"
		if cosmetic != 1 {
			noun = "changes"
		}
		fmt.Printf("  %s\n", tui.StyleOK.Render(fmt.Sprintf("%d safe %s ✓", cosmetic, noun)))
		return
	}

	fmt.Printf("  %s\n", tui.StyleFail.Render(fmt.Sprintf("%d behavioral change(s) flagged:", len(behavioral))))
	for _, c := range behavioral {
		fmt.Printf("  %s %s: %s\n", tui.StyleFail.Render("✗"), c.Location, c.Description)
	}
}

func applyQuestion(files []stash.File) string {
	if len(files) == 1 {
		return fmt.Sprintf("Apply changes to %s?", files[0].Path)
	}
	names := make([]string, len(files))
	for i, f := range files {
		names[i] = f.Path
	}
	return fmt.Sprintf("Apply changes to %s?", strings.Join(names, ", "))
}

func showStashHint(files []string, log *tui.Logger) {
	id, err := stash.LastID()
	if err != nil {
		return
	}
	s, err := stash.Load(id)
	if err != nil {
		return
	}
	fileSet := make(map[string]bool, len(files))
	for _, f := range files {
		fileSet[f] = true
	}
	var overlap []string
	for _, sf := range s.Files {
		if fileSet[sf.Path] {
			overlap = append(overlap, sf.Path)
		}
	}
	if len(overlap) == 0 {
		return
	}
	log.Info(fmt.Sprintf(
		"previous run (%s) covers %s, apply without re-running: cmc --apply-stash",
		humanAgo(time.Since(s.CreatedAt)),
		strings.Join(overlap, ", "),
	))
}

func humanAgo(d time.Duration) string {
	d = d.Round(time.Second)
	switch {
	case d < 2*time.Minute:
		return fmt.Sprintf("%d seconds ago", int(d.Seconds()))
	case d < 2*time.Hour:
		return fmt.Sprintf("%d minutes ago", int(d.Minutes()))
	default:
		return fmt.Sprintf("%d hours ago", int(d.Hours()))
	}
}

func detectProviders(apiKeyOverride string) []provider.Named {
	var out []provider.Named
	for _, kp := range knownProviders {
		key := os.Getenv(kp.envVar)
		if apiKeyOverride != "" && len(out) == 0 {
			key = apiKeyOverride
		} else if apiKeyOverride != "" {
			continue
		}
		if key != "" {
			out = append(out, provider.Named{Name: kp.name, Instance: kp.build(key)})
		}
	}
	return out
}

func resolveModel(ctx context.Context, f *flags, named []provider.Named, log *tui.Logger) (provider.Provider, string, error) {
	if f.model == "" {
		if last, err := config.LoadLastModel(); err == nil {
			for _, n := range named {
				if n.Name == last.ProviderName {
					log.Info(fmt.Sprintf("[%s] %s", last.ProviderName, last.ModelID))
					return n.Instance, last.ModelID, nil
				}
			}
		}
	}

	log.Info(fmt.Sprintf("fetching models from %d provider(s)…", len(named)))
	allModels, byProviderName, byModelID := fetchAllModels(ctx, named)
	if len(allModels) == 0 {
		return nil, "", fmt.Errorf("no models returned from any provider")
	}

	if f.model == "" || f.model == "pick" {
		chosen, err := tui.PickModel(allModels)
		if err != nil {
			return nil, "", fmt.Errorf("model picker: %w", err)
		}
		p := byProviderName[chosen.ProviderName]
		log.Info(fmt.Sprintf("[%s] %s", chosen.ProviderName, chosen.ID))
		config.SaveLastModel(config.LastModel{ProviderName: chosen.ProviderName, ModelID: chosen.ID}) //nolint
		return p, chosen.ID, nil
	}

	info, ok := byModelID[f.model]
	if !ok {
		return nil, "", fmt.Errorf("model %q not found in any configured provider", f.model)
	}
	p := byProviderName[info.ProviderName]
	log.Info(fmt.Sprintf("[%s] %s", info.ProviderName, f.model))
	config.SaveLastModel(config.LastModel{ProviderName: info.ProviderName, ModelID: f.model}) //nolint
	return p, f.model, nil
}

func fetchAllModels(ctx context.Context, named []provider.Named) ([]provider.ModelInfo, map[string]provider.Provider, map[string]provider.ModelInfo) {
	type result struct {
		name   string
		p      provider.Provider
		models []provider.ModelInfo
		err    error
	}

	ch := make(chan result, len(named))
	var wg sync.WaitGroup
	for _, n := range named {
		wg.Add(1)
		go func(n provider.Named) {
			defer wg.Done()
			models, err := n.Instance.ListModels(ctx)
			ch <- result{name: n.Name, p: n.Instance, models: models, err: err}
		}(n)
	}
	wg.Wait()
	close(ch)

	var allModels []provider.ModelInfo
	byProviderName := make(map[string]provider.Provider)
	byModelID := make(map[string]provider.ModelInfo)

	for r := range ch {
		if r.err != nil {
			continue
		}
		byProviderName[r.name] = r.p
		for _, m := range r.models {
			m.ProviderName = r.name
			allModels = append(allModels, m)
			if _, exists := byModelID[m.ID]; !exists {
				byModelID[m.ID] = m
			}
		}
	}

	return allModels, byProviderName, byModelID
}

// applyProjectConfig copies config values into f for flags that were not
// explicitly set on the command line. CLI flags always take precedence.
func applyProjectConfig(cmd *cobra.Command, f *flags, cfg *config.ProjectConfig) {
	if cfg.MaxFileLines > 0 && !cmd.Flags().Changed("max-file-lines") {
		f.maxFileLines = cfg.MaxFileLines
	}
}

// expandPaths resolves globs, directories, and literal paths into a deduped
// list of files. Patterns matching anything in exclude are omitted.
func expandPaths(patterns []string, exclude []string) ([]string, error) {
	seen := map[string]bool{}
	var out []string

	add := func(path string) {
		path = filepath.Clean(path)
		if !seen[path] && !isExcluded(path, exclude) {
			seen[path] = true
			out = append(out, path)
		}
	}

	for _, pattern := range patterns {
		info, statErr := os.Stat(pattern)

		// Directory: walk all files inside.
		if statErr == nil && info.IsDir() {
			filepath.WalkDir(pattern, func(p string, d fs.DirEntry, err error) error { //nolint
				if err == nil && !d.IsDir() {
					add(p)
				}
				return nil
			})
			continue
		}

		// Glob pattern (contains *, ?, [, or {).
		if strings.ContainsAny(pattern, "*?[{") {
			matches, err := doublestar.FilepathGlob(pattern)
			if err != nil {
				return nil, fmt.Errorf("glob %q: %w", pattern, err)
			}
			if len(matches) == 0 {
				return nil, fmt.Errorf("no files matched: %s", pattern)
			}
			for _, m := range matches {
				if mi, err := os.Stat(m); err == nil && !mi.IsDir() {
					add(m)
				}
			}
			continue
		}

		// Literal path.
		add(pattern)
	}

	return out, nil
}

func isExcluded(path string, patterns []string) bool {
	for _, pattern := range patterns {
		if ok, _ := doublestar.Match(pattern, path); ok {
			return true
		}
	}
	return false
}

func stripArg(args []string, flag string) []string {
	out := make([]string, 0, len(args))
	for _, a := range args {
		if a != flag {
			out = append(out, a)
		}
	}
	return out
}
