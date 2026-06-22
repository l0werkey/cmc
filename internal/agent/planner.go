package agent

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/lowerkey/cmc/internal/provider"
)

// Task is one independent improvement identified by the planner.
type Task struct {
	Focus      string `json:"focus"`      // e.g. "function validate_user"
	Issue      string `json:"issue"`      // e.g. "12 levels of nesting"
	Suggestion string `json:"suggestion"` // e.g. "use early returns / guard clauses"
}

const plannerSystemPrompt = `You are a code quality analyst. Review the file and identify improvements worth making.

WHAT TO LOOK FOR (these are real problems, not style):
- Names that are single letters, two letters, or opaque abbreviations — lc, vu, hp, d, r, t, ul, cfg — any name where the reader has to guess what it means
- Nesting deeper than 2 levels where early returns would flatten it
- The same logic written twice in the same file
- Comments that restate exactly what the code does, line by line
- Manual reimplementation of language builtins (hand-rolled sort, manual min/max/sum loops)
- Unclosed resources (files opened without context managers)

WHAT NOT TO FLAG:
- Names that are already descriptive
- Code that is clear even if slightly verbose
- Changes that would require renaming public/exported identifiers

For each problem, produce one task:
  focus:      the specific function or section (e.g. "function vu", "functions hp and cp")
  issue:      what is wrong, in one sentence
  suggestion: how to fix it, in one sentence

Each task must be independent — fixing one must not block or invalidate fixing another.
If the file genuinely has none of the above problems, return an empty task list.
Cap at 8 tasks.

Call submit_plan with your findings.`

var planTool = provider.ToolDef{
	Name:        "submit_plan",
	Description: "Submit the list of independent improvements to make. Call with an empty tasks array if the file needs no changes.",
	Parameters: json.RawMessage(`{
		"type": "object",
		"properties": {
			"tasks": {
				"type": "array",
				"items": {
					"type": "object",
					"properties": {
						"focus":      {"type": "string"},
						"issue":      {"type": "string"},
						"suggestion": {"type": "string"}
					},
					"required": ["focus","issue","suggestion"]
				}
			}
		},
		"required": ["tasks"]
	}`),
}

type PlanResult struct {
	Tasks []Task `json:"tasks"`
}

type Planner struct {
	p provider.Provider
}

func NewPlanner(p provider.Provider) *Planner {
	return &Planner{p: p}
}

func (pl *Planner) Plan(ctx context.Context, model, path, content string) ([]Task, error) {
	userMsg := fmt.Sprintf("File: %s\n\n```\n%s\n```", path, content)

	resp, err := pl.p.Chat(ctx, provider.ChatRequest{
		Model:    model,
		System:   plannerSystemPrompt,
		Messages: []provider.Message{{Role: "user", Content: userMsg}},
		Tools:    []provider.ToolDef{planTool},
	})
	if err != nil {
		return nil, fmt.Errorf("planner: %w", err)
	}

	for _, tc := range resp.ToolCalls {
		if tc.Name == "submit_plan" {
			var result PlanResult
			if err := json.Unmarshal(tc.Input, &result); err != nil {
				return nil, fmt.Errorf("parse plan: %w", err)
			}
			return result.Tasks, nil
		}
	}

	return nil, nil
}
