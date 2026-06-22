package provider

import (
	"context"
	"encoding/json"
)

type ModelInfo struct {
	ID           string
	DisplayName  string
	ProviderName string
}

type Named struct {
	Name     string
	Instance Provider
}

type ToolDef struct {
	Name        string
	Description string
	Parameters  json.RawMessage
}

type ToolCall struct {
	ID    string
	Name  string
	Input json.RawMessage
}

type ToolResult struct {
	ToolCallID string
	Content    string
}

type Message struct {
	Role        string
	Content     string
	ToolCalls   []ToolCall
	ToolResults []ToolResult
}

type ChatRequest struct {
	Model     string
	System    string
	Messages  []Message
	Tools     []ToolDef
	MaxTokens int
}

type ChatResponse struct {
	Content    string
	ToolCalls  []ToolCall
	StopReason string
}

type Provider interface {
	ListModels(ctx context.Context) ([]ModelInfo, error)
	Chat(ctx context.Context, req ChatRequest) (ChatResponse, error)
}
