package aiexplain

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// openAIEndpoint is the Chat Completions endpoint. It is a stable,
// versionless API surface; the request below uses only long-standing fields.
const openAIEndpoint = "https://api.openai.com/v1/chat/completions"

// defaultModel is a small, fast model: contract explanation reads
// well-structured source code, so reasoning depth is rarely the bottleneck.
const defaultModel = "gpt-5.4-mini"

// defaultReasoningEffort keeps the hidden reasoning short. max_completion_tokens
// counts reasoning tokens too, so a low effort leaves the budget for the answer.
const defaultReasoningEffort = "low"

// Client wraps the OpenAI Chat Completions API for the contract-explanation
// flow. The fields are immutable after construction so this type is safe for
// concurrent use.
type Client struct {
	apiKey     string
	model      string
	maxTokens  int
	endpoint   string
	httpClient *http.Client
}

// NewClient builds a Client. apiKey is required; pass empty model to use
// the default. The HTTP client uses a tight per-call timeout: a small model
// usually answers within seconds, and a slow run shouldn't tie up the gin
// goroutine for minutes.
func NewClient(apiKey, model string, maxTokens int) *Client {
	if model == "" {
		model = defaultModel
	}
	if maxTokens <= 0 {
		maxTokens = 1500
	}
	return &Client{
		apiKey:     apiKey,
		model:      model,
		maxTokens:  maxTokens,
		endpoint:   openAIEndpoint,
		httpClient: &http.Client{Timeout: 30 * time.Second},
	}
}

// Generate issues a single chat completion and returns the text of the first
// choice and the model that produced it. ctx governs the full lifecycle:
// cancel it from the caller side to abort.
//
// We don't stream: the response is short enough that buffering is fine.
func (c *Client) Generate(ctx context.Context, system, user string) (string, string, error) {
	body, err := json.Marshal(openAIRequest{
		Model:               c.model,
		MaxCompletionTokens: c.maxTokens,
		ReasoningEffort:     defaultReasoningEffort,
		Messages: []openAIMessage{
			{Role: "system", Content: system},
			{Role: "user", Content: user},
		},
	})
	if err != nil {
		return "", "", fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("openai HTTP: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", "", fmt.Errorf("openai body: %w", err)
	}

	var parsed openAIResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", "", fmt.Errorf("openai decode: %w (status %d, body %q)", err, resp.StatusCode, truncate(string(raw), 200))
	}
	if parsed.Error != nil {
		return "", "", fmt.Errorf("openai %s: %s", parsed.Error.Type, parsed.Error.Message)
	}
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("openai HTTP %d: %s", resp.StatusCode, truncate(string(raw), 200))
	}

	for _, choice := range parsed.Choices {
		if choice.Message.Content != "" {
			return choice.Message.Content, parsed.Model, nil
		}
		if choice.FinishReason == "length" {
			return "", parsed.Model, fmt.Errorf("openai ran out of tokens before answering")
		}
	}
	return "", parsed.Model, fmt.Errorf("openai returned no text content")
}

// truncate caps the displayed length of a log message safely against
// multi-byte UTF-8 input, slicing a string by byte index could split a
// codepoint and produce invalid UTF-8 in logs.
func truncate(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n]) + "…"
}
