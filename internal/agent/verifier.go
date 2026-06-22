package agent

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/lowerkey/cmc/internal/provider"
)

const verifierSystemPrompt = `You are a code review safety verifier. You receive the original and modified versions of a file.

Your job:
1. List EVERY change between original and modified.
2. Classify each change as:
   - COSMETIC: safe — rename of private identifier, comment removal, formatting, logic simplification with identical semantics
   - BEHAVIORAL: unsafe — any change to control flow, return values, error handling, side effects, or public/exported identifier names

Call the submit_review tool with your findings. You must call it — do not respond with plain text.

Be precise about locations. For rejections, state exactly what line/construct was changed and why it is behavioral.`

// VerifyTool is the single tool the Verifier must call.
var verifyTool = provider.ToolDef{
	Name:        "submit_review",
	Description: "Submit the review result. Must be called exactly once.",
	Parameters: json.RawMessage(`{
		"type": "object",
		"properties": {
			"decision": {
				"type": "string",
				"enum": ["APPROVED", "REJECTED"],
				"description": "APPROVED if all changes are cosmetic. REJECTED if any change is behavioral."
			},
			"changes": {
				"type": "array",
				"description": "List of every change found",
				"items": {
					"type": "object",
					"properties": {
						"location":       {"type":"string","description":"File + line range or function name"},
						"description":    {"type":"string","description":"What changed"},
						"classification": {"type":"string","enum":["COSMETIC","BEHAVIORAL"]}
					},
					"required": ["location","description","classification"]
				}
			},
			"rejection_reason": {
				"type": "string",
				"description": "Required when decision is REJECTED. Exact location, what changed, and what the Writer must do to fix it."
			}
		},
		"required": ["decision","changes"]
	}`),
}

type VerifyChange struct {
	Location       string `json:"location"`
	Description    string `json:"description"`
	Classification string `json:"classification"`
}

type VerifyResult struct {
	Decision        string         `json:"decision"`
	Changes         []VerifyChange `json:"changes"`
	RejectionReason string         `json:"rejection_reason"`
}

type Verifier struct {
	p provider.Provider
}

func NewVerifier(p provider.Provider) *Verifier {
	return &Verifier{p: p}
}

func (v *Verifier) Check(ctx context.Context, model, path, original, modified, unifiedDiff string) (VerifyResult, error) {
	userMsg := fmt.Sprintf(`File: %s

=== ORIGINAL ===
%s

=== MODIFIED ===
%s

=== DIFF ===
%s`, path, original, modified, unifiedDiff)

	resp, err := v.p.Chat(ctx, provider.ChatRequest{
		Model:   model,
		System:  verifierSystemPrompt,
		Messages: []provider.Message{
			{Role: "user", Content: userMsg},
		},
		Tools:     []provider.ToolDef{verifyTool},
		MaxTokens: 4096,
	})
	if err != nil {
		return VerifyResult{}, fmt.Errorf("verifier chat: %w", err)
	}

	for _, tc := range resp.ToolCalls {
		if tc.Name == "submit_review" {
			var result VerifyResult
			if err := json.Unmarshal(tc.Input, &result); err != nil {
				return VerifyResult{}, fmt.Errorf("parse verifier result: %w", err)
			}
			return result, nil
		}
	}

	// Model responded with text instead of calling the tool.
	return VerifyResult{
		Decision:        "REJECTED",
		RejectionReason: fmt.Sprintf("Verifier did not call submit_review. Raw response: %s", resp.Content),
	}, nil
}
