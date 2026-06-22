package anthropic

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/lowerkey/cmc/internal/provider"
)

const (
	baseURL    = "https://api.anthropic.com/v1"
	apiVersion = "2023-06-01"
)

type Client struct {
	apiKey string
	http   *http.Client
}

func New(apiKey string) *Client {
	return &Client{apiKey: apiKey, http: &http.Client{}}
}

func (c *Client) ListModels(ctx context.Context) ([]provider.ModelInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/models", nil)
	if err != nil {
		return nil, err
	}
	c.setHeaders(req)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, c.apiError(resp)
	}

	var body struct {
		Data []struct {
			ID          string `json:"id"`
			DisplayName string `json:"display_name"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, err
	}

	models := make([]provider.ModelInfo, len(body.Data))
	for i, m := range body.Data {
		name := m.DisplayName
		if name == "" {
			name = m.ID
		}
		models[i] = provider.ModelInfo{ID: m.ID, DisplayName: name}
	}
	return models, nil
}

func (c *Client) Chat(ctx context.Context, req provider.ChatRequest) (provider.ChatResponse, error) {
	body := c.buildRequest(req)

	data, err := json.Marshal(body)
	if err != nil {
		return provider.ChatResponse{}, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/messages", bytes.NewReader(data))
	if err != nil {
		return provider.ChatResponse{}, err
	}
	c.setHeaders(httpReq)

	resp, err := c.http.Do(httpReq)
	if err != nil {
		return provider.ChatResponse{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return provider.ChatResponse{}, c.apiError(resp)
	}

	return c.parseResponse(resp.Body)
}

// --- wire types ---

type wireMessage struct {
	Role    string        `json:"role"`
	Content []interface{} `json:"content"`
}

type wireTextBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type wireToolUseBlock struct {
	Type  string          `json:"type"`
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

type wireToolResultBlock struct {
	Type      string `json:"type"`
	ToolUseID string `json:"tool_use_id"`
	Content   string `json:"content"`
}

type wireTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
}

func (c *Client) buildRequest(req provider.ChatRequest) map[string]interface{} {
	maxTokens := req.MaxTokens
	if maxTokens == 0 {
		maxTokens = 8192
	}

	var msgs []wireMessage
	for _, m := range req.Messages {
		msgs = append(msgs, c.convertMessage(m))
	}

	tools := make([]wireTool, len(req.Tools))
	for i, t := range req.Tools {
		tools[i] = wireTool{Name: t.Name, Description: t.Description, InputSchema: t.Parameters}
	}

	body := map[string]interface{}{
		"model":      req.Model,
		"max_tokens": maxTokens,
		"messages":   msgs,
	}
	if req.System != "" {
		body["system"] = req.System
	}
	if len(tools) > 0 {
		body["tools"] = tools
	}
	return body
}

func (c *Client) convertMessage(m provider.Message) wireMessage {
	if len(m.ToolResults) > 0 {
		var blocks []interface{}
		for _, tr := range m.ToolResults {
			blocks = append(blocks, wireToolResultBlock{
				Type:      "tool_result",
				ToolUseID: tr.ToolCallID,
				Content:   tr.Content,
			})
		}
		return wireMessage{Role: "user", Content: blocks}
	}

	if len(m.ToolCalls) > 0 {
		var blocks []interface{}
		if m.Content != "" {
			blocks = append(blocks, wireTextBlock{Type: "text", Text: m.Content})
		}
		for _, tc := range m.ToolCalls {
			blocks = append(blocks, wireToolUseBlock{
				Type:  "tool_use",
				ID:    tc.ID,
				Name:  tc.Name,
				Input: tc.Input,
			})
		}
		return wireMessage{Role: "assistant", Content: blocks}
	}

	return wireMessage{
		Role:    m.Role,
		Content: []interface{}{wireTextBlock{Type: "text", Text: m.Content}},
	}
}

type wireResponse struct {
	Content []json.RawMessage `json:"content"`
	StopReason string          `json:"stop_reason"`
}

func (c *Client) parseResponse(body io.Reader) (provider.ChatResponse, error) {
	var raw wireResponse
	if err := json.NewDecoder(body).Decode(&raw); err != nil {
		return provider.ChatResponse{}, err
	}

	var resp provider.ChatResponse
	resp.StopReason = raw.StopReason

	var block struct {
		Type  string          `json:"type"`
		Text  string          `json:"text"`
		ID    string          `json:"id"`
		Name  string          `json:"name"`
		Input json.RawMessage `json:"input"`
	}
	for _, raw := range raw.Content {
		if err := json.Unmarshal(raw, &block); err != nil {
			continue
		}
		switch block.Type {
		case "text":
			resp.Content += block.Text
		case "tool_use":
			resp.ToolCalls = append(resp.ToolCalls, provider.ToolCall{
				ID:    block.ID,
				Name:  block.Name,
				Input: block.Input,
			})
		}
	}

	return resp, nil
}

func (c *Client) setHeaders(req *http.Request) {
	req.Header.Set("x-api-key", c.apiKey)
	req.Header.Set("anthropic-version", apiVersion)
	req.Header.Set("content-type", "application/json")
}

func (c *Client) apiError(resp *http.Response) error {
	body, _ := io.ReadAll(resp.Body)
	return fmt.Errorf("anthropic API %d: %s", resp.StatusCode, string(body))
}
