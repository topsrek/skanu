// Package llm is the single connection to a language model: one
// OpenAI-compatible endpoint, POST {base}/chat/completions, plain net/http.
// Swapping base address, key and model name is all it takes to move from
// OpenRouter to Ollama, llama.cpp or vLLM.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client makes one model call, not streamed.
type Client interface {
	Chat(ctx context.Context, req Request) (Response, error)
}

type Request struct {
	Model    string
	Messages []Message // role: system|user|assistant|tool
	Tools    []ToolDef
}

type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

type ToolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"` // "function"
	Function FunctionCall `json:"function"`
}

type FunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// ToolDef is one tool as the model sees it. Parameters is a JSON schema of
// type "object".
type ToolDef struct {
	Name        string
	Description string
	Parameters  json.RawMessage
}

func (t ToolDef) MarshalJSON() ([]byte, error) {
	params := t.Parameters
	if len(params) == 0 {
		params = json.RawMessage(`{"type":"object","properties":{}}`)
	}
	return json.Marshal(map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        t.Name,
			"description": t.Description,
			"parameters":  params,
		},
	})
}

type Response struct {
	Message   Message
	TokensIn  int
	TokensOut int
}

// Error is a failed model call. Retryable says whether a later attempt can
// succeed (network, 429, 5xx) or not (wrong key, unknown model).
type Error struct {
	Status    int
	Message   string
	Retryable bool
}

func (e *Error) Error() string {
	if e.Status == 0 {
		return "Modell nicht erreichbar: " + e.Message
	}
	return fmt.Sprintf("Modell antwortet mit %d: %s", e.Status, e.Message)
}

// IsRetryable reports whether err is worth another attempt later.
func IsRetryable(err error) bool {
	var e *Error
	if errors.As(err, &e) {
		return e.Retryable
	}
	return false
}

// HTTPClient talks to an OpenAI-compatible endpoint.
type HTTPClient struct {
	BaseURL string
	APIKey  string
	HTTP    *http.Client
	// RetryWait is the pause before the one retry. Zero means 800 ms.
	RetryWait time.Duration
}

// New returns a client for the given base address (for example
// https://openrouter.ai/api/v1) and key.
func New(baseURL, apiKey string) *HTTPClient {
	// Das Zeitlimit des Laufs (Kontext) begrenzt jeden Aufruf; dieses ist nur
	// die Obergrenze. Denkmodelle brauchen für große Runden über 90 Sekunden.
	return &HTTPClient{BaseURL: baseURL, APIKey: apiKey, HTTP: &http.Client{Timeout: 300 * time.Second}}
}

type wireRequest struct {
	Model    string    `json:"model"`
	Messages []Message `json:"messages"`
	Tools    []ToolDef `json:"tools,omitempty"`
}

type wireResponse struct {
	Choices []struct {
		Message struct {
			Role      string          `json:"role"`
			Content   json.RawMessage `json:"content"`
			ToolCalls []ToolCall      `json:"tool_calls"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Chat sends one request. A failed attempt that looks temporary is repeated
// exactly once.
func (c *HTTPClient) Chat(ctx context.Context, req Request) (Response, error) {
	body, err := json.Marshal(wireRequest{Model: req.Model, Messages: req.Messages, Tools: req.Tools})
	if err != nil {
		return Response{}, err
	}
	resp, err := c.once(ctx, body)
	if err != nil && IsRetryable(err) && ctx.Err() == nil {
		wait := c.RetryWait
		if wait == 0 {
			wait = 800 * time.Millisecond
		}
		select {
		case <-ctx.Done():
			return Response{}, err
		case <-time.After(wait):
		}
		resp, err = c.once(ctx, body)
	}
	return resp, err
}

func (c *HTTPClient) once(ctx context.Context, body []byte) (Response, error) {
	url := strings.TrimRight(c.BaseURL, "/") + "/chat/completions"
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return Response{}, &Error{Message: err.Error()}
	}
	hr.Header.Set("Content-Type", "application/json")
	if c.APIKey != "" {
		hr.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	hr.Header.Set("X-Title", "skanu")
	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	res, err := client.Do(hr)
	if err != nil {
		return Response{}, &Error{Message: err.Error(), Retryable: true}
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return Response{}, &Error{Message: err.Error(), Retryable: true}
	}
	var wr wireResponse
	jsonErr := json.Unmarshal(raw, &wr)
	if res.StatusCode < 200 || res.StatusCode > 299 {
		msg := strings.TrimSpace(string(raw))
		if jsonErr == nil && wr.Error != nil && wr.Error.Message != "" {
			msg = wr.Error.Message
		}
		if len(msg) > 400 {
			msg = msg[:400]
		}
		retry := res.StatusCode == 408 || res.StatusCode == 429 || res.StatusCode >= 500
		return Response{}, &Error{Status: res.StatusCode, Message: msg, Retryable: retry}
	}
	if jsonErr != nil {
		return Response{}, &Error{Status: res.StatusCode, Message: "Antwort ist kein JSON", Retryable: true}
	}
	if wr.Error != nil && len(wr.Choices) == 0 {
		return Response{}, &Error{Status: res.StatusCode, Message: wr.Error.Message, Retryable: true}
	}
	if len(wr.Choices) == 0 {
		return Response{}, &Error{Status: res.StatusCode, Message: "Antwort ohne Inhalt", Retryable: true}
	}
	m := wr.Choices[0].Message
	out := Message{Role: "assistant", Content: contentText(m.Content), ToolCalls: m.ToolCalls}
	for i := range out.ToolCalls {
		if out.ToolCalls[i].Type == "" {
			out.ToolCalls[i].Type = "function"
		}
	}
	return Response{Message: out, TokensIn: wr.Usage.PromptTokens, TokensOut: wr.Usage.CompletionTokens}, nil
}

// contentText accepts content as a string, as null or as a list of parts.
func contentText(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) == nil {
		var b strings.Builder
		for _, p := range parts {
			b.WriteString(p.Text)
		}
		return b.String()
	}
	return ""
}
