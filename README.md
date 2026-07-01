# Clean My Code

An AI agent that applies Clean Code principles to source files. Two LLM sessions must agree before anything touches disk. Default mode is dry-run.

---

## How it works

```
File(s)
  └─ Planner        one LLM call, identifies independent tasks
       └─ Workers   one focused agent per task, all parallel
            └─ Merge        diffmatchpatch, non-overlapping patches compose cleanly
                 └─ Verifier     separate session, no context from writers
                      └─ Approved  diff + confirm prompt
                      └─ Rejected  FixRejection agent, retry up to 5x
```

The **Planner** reads the file and breaks it into atomic tasks: `"function vu: 12-level nesting, flatten with guard clauses"`. Each **Worker** gets one task and its own isolated in-memory filesystem. The **Verifier** sees only the original and the merged diff — it classifies every change as `COSMETIC` or `BEHAVIORAL` and rejects anything behavioral with an exact location and fix instruction.

Multiple files run in parallel, each through the full pipeline.

---

## Install

```bash
git clone https://github.com/l0werkey/cmc
cd cmc
go build -o cmc .
```

Requires Go 1.21+.

---

## Quick start

```bash
export OPENROUTER_API_KEY=sk-ant-...   # or OPENAI_API_KEY / ANTHROPIC_API_KEY

cmc auth.go                           # dry-run: shows diff, asks to apply
cmc auth.go --apply                   # apply immediately
cmc "src/**/*.py" --apply             # glob expansion
cmc src/                              # entire directory
cmc --apply-stash                     # re-apply last run without calling the model
cmc auth.go --bg                      # background mode
cmc --status a3f9b2                   # tail background job
```

On first run an interactive model picker appears. The selection is saved to `.cmc/last-model.json`. Pass `--model` with no value to pick again.

---

## Safety

Five independent layers, each capable of catching what the others miss.

| Layer | What it catches |
|---|---|
| Writer system prompt | Instructs the model not to touch public identifiers or change behavior |
| VFS isolation | Agent tools cannot write outside the target file |
| Verifier (separate session) | Classifies every change; rejects behavioral changes with exact location |
| Public identifier check | Deterministic regex scan, independent of model output |
| Dry-run default | Nothing reaches disk without `--apply` or confirming the prompt |

The Verifier receives no context from the Writers. It cannot be anchored to their reasoning when deciding if a change is safe.

---

## Config

`config.cmc.json` in the project root (or `.cmc/config.json`):

```json
{
  "max_file_lines": 1200,
  "exclude": ["**/*_test.go", "vendor/**", "**/*.pb.go"],
  "files": ["src/**/*.py", "lib/**/*.py"]
}
```

`files` is used when `cmc` is run with no arguments. CLI flags override all config values.

---

## Providers

All configured providers are detected automatically. Set any combination:

```
ANTHROPIC_API_KEY
OPENAI_API_KEY
OPENROUTER_API_KEY
```

Models from all providers appear in the picker together. OpenRouter gives access to every major model through one key.

---

## Flags

```
--apply              Write changes to disk without the confirm prompt
--apply-stash        Apply a previously computed diff without re-running the model
--model              Open the model picker (or --model gpt-4o to use a specific ID)
--bg                 Detach and run in background
--status <id>        Tail a background job
--force              Skip the large-file warning
--max-file-lines N   Warn above this line count (default 800)
--api-key            Override the API key for this run
```

---

## Language support

Public identifier protection is language-aware. Other transformations (nesting, naming, comments, builtins) apply to any language.

| Language | Public identifier |
|---|---|
| Go | Capitalized (`MyFunc`) |
| Python | No leading underscore |
| TypeScript / JavaScript | `export`-prefixed |
| Java | `public` modifier |
| Rust | `pub` visibility |

---

## Architecture

```
cmd/
  root.go          CLI wiring, glob expansion, config loading
internal/
  agent/
    planner.go     Identifies independent tasks via LLM
    parallel.go    Runs one Worker per task concurrently, merges outputs
    writer.go      General writer + focused single-task writer
    verifier.go    Safety verifier (separate LLM session)
    loop.go        Orchestrates planner -> parallel -> verify -> retry
    tools.go       Four VFS-bound tools: list_files, read_file, edit_file, write_file
  vfs/             In-memory filesystem; nothing touches disk until --apply
  provider/        Provider interface + Anthropic, OpenAI, OpenRouter implementations
  checker/         Post-hoc public identifier scan
  diff/            Unified diff generation
  stash/           Saves computed diffs to .cmc/<id>.stash.json
  config/          last-model.json + config.cmc.json loading
  tui/             Charmbracelet status box, model picker, logger
  job/             Background detach + log polling
```
