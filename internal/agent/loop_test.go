package agent

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/lowerkey/cmc/internal/provider"
	"github.com/lowerkey/cmc/internal/vfs"
)

// fakeProvider replays a scripted sequence of ChatResponses.
type fakeProvider struct {
	turns []provider.ChatResponse
	idx   int
}

func (f *fakeProvider) ListModels(_ context.Context) ([]provider.ModelInfo, error) {
	return []provider.ModelInfo{{ID: "fake", DisplayName: "Fake"}}, nil
}

func (f *fakeProvider) Chat(_ context.Context, _ provider.ChatRequest) (provider.ChatResponse, error) {
	if f.idx >= len(f.turns) {
		return provider.ChatResponse{Content: "done", StopReason: "end_turn"}, nil
	}
	r := f.turns[f.idx]
	f.idx++
	return r, nil
}

// planCall returns a planner response with a single task.
func planCall(focus, issue, suggestion string) provider.ChatResponse {
	input, _ := json.Marshal(PlanResult{Tasks: []Task{
		{Focus: focus, Issue: issue, Suggestion: suggestion},
	}})
	return provider.ChatResponse{
		StopReason: "tool_use",
		ToolCalls:  []provider.ToolCall{{ID: "p1", Name: "submit_plan", Input: input}},
	}
}

// emptyPlanCall returns a planner response with no tasks (file already clean).
func emptyPlanCall() provider.ChatResponse {
	input, _ := json.Marshal(PlanResult{Tasks: []Task{}})
	return provider.ChatResponse{
		StopReason: "tool_use",
		ToolCalls:  []provider.ToolCall{{ID: "p1", Name: "submit_plan", Input: input}},
	}
}

func editCall(path, old, new_ string) provider.ChatResponse {
	input, _ := json.Marshal(map[string]string{"path": path, "old_string": old, "new_string": new_})
	return provider.ChatResponse{
		StopReason: "tool_use",
		ToolCalls:  []provider.ToolCall{{ID: "t1", Name: "edit_file", Input: input}},
	}
}

func approveCall() provider.ChatResponse {
	input, _ := json.Marshal(map[string]interface{}{
		"decision": "APPROVED",
		"changes": []map[string]string{
			{"location": "line 1", "description": "renamed private var", "classification": "COSMETIC"},
		},
	})
	return provider.ChatResponse{
		StopReason: "tool_use",
		ToolCalls:  []provider.ToolCall{{ID: "v1", Name: "submit_review", Input: input}},
	}
}

func rejectCall(reason string) provider.ChatResponse {
	input, _ := json.Marshal(map[string]interface{}{
		"decision":         "REJECTED",
		"changes":          []map[string]string{},
		"rejection_reason": reason,
	})
	return provider.ChatResponse{
		StopReason: "tool_use",
		ToolCalls:  []provider.ToolCall{{ID: "v2", Name: "submit_review", Input: input}},
	}
}

func TestProcessFileApproved(t *testing.T) {
	v := vfs.New()
	v.Add("main.go", "var x = 1\n")

	// Turn order: planner → writer edit → writer done → verifier approves.
	writerP := &fakeProvider{turns: []provider.ChatResponse{
		planCall("main.go", "cryptic name", "rename x to counter"),
		editCall("main.go", "var x = 1", "var counter = 1"),
		{Content: "done", StopReason: "end_turn"},
	}}
	verifierP := &fakeProvider{turns: []provider.ChatResponse{
		approveCall(),
	}}

	cfg := RunConfig{
		WriterProvider:   writerP,
		VerifierProvider: verifierP,
		WriterModel:      "fake",
		VerifierModel:    "fake",
	}

	result := ProcessFile(context.Background(), cfg, v, "main.go")

	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	if !result.Changed {
		t.Fatal("expected changed=true")
	}
	if result.ModifiedContent != "var counter = 1\n" {
		t.Fatalf("unexpected content: %q", result.ModifiedContent)
	}
}

func TestProcessFileVerifierRejectsAndRetries(t *testing.T) {
	v := vfs.New()
	v.Add("f.go", "var n = 1\n")

	writerP := &fakeProvider{turns: []provider.ChatResponse{
		// Planner finds one task.
		planCall("f.go", "cryptic name", "rename n"),
		editCall("f.go", "var n = 1", "var count = 1"),
		{Content: "done", StopReason: "end_turn"},
		editCall("f.go", "var count = 1", "var itemCount = 1"),
		{Content: "done", StopReason: "end_turn"},
	}}
	verifierP := &fakeProvider{turns: []provider.ChatResponse{
		rejectCall("line 1: rename is ambiguous, use itemCount instead"),
		approveCall(),
	}}

	cfg := RunConfig{
		WriterProvider:   writerP,
		VerifierProvider: verifierP,
		WriterModel:      "fake",
		VerifierModel:    "fake",
	}

	result := ProcessFile(context.Background(), cfg, v, "f.go")

	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	if !result.Changed {
		t.Fatal("expected changed")
	}
}

func TestProcessFileNoChanges(t *testing.T) {
	v := vfs.New()
	v.Add("clean.go", "var itemCount = 1\n")

	// Planner returns empty task list: file already clean.
	writerP := &fakeProvider{turns: []provider.ChatResponse{
		emptyPlanCall(),
	}}
	verifierP := &fakeProvider{}

	cfg := RunConfig{
		WriterProvider:   writerP,
		VerifierProvider: verifierP,
		WriterModel:      "fake",
		VerifierModel:    "fake",
	}

	result := ProcessFile(context.Background(), cfg, v, "clean.go")

	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	if result.Changed {
		t.Fatal("expected changed=false for already-clean file")
	}
}
