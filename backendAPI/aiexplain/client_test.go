package aiexplain

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	c := NewClient("test-key", "", 0)
	c.endpoint = srv.URL
	return c
}

func TestGenerateSendsChatCompletionAndReturnsText(t *testing.T) {
	var got openAIRequest
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		if auth := r.Header.Get("Authorization"); auth != "Bearer test-key" {
			t.Errorf("Authorization = %q", auth)
		}
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatalf("request body: %v", err)
		}
		_, _ = io.WriteString(w, `{"model":"gpt-5.4-mini-2026-03-17","choices":[{"message":{"role":"assistant","content":"It stores deposits."},"finish_reason":"stop"}]}`)
	})

	text, model, err := c.Generate(context.Background(), "sys", "src")
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if text != "It stores deposits." || model != "gpt-5.4-mini-2026-03-17" {
		t.Fatalf("got text=%q model=%q", text, model)
	}
	if got.Model != defaultModel || got.MaxCompletionTokens != 1500 || got.ReasoningEffort != defaultReasoningEffort {
		t.Fatalf("request = %+v", got)
	}
	if len(got.Messages) != 2 || got.Messages[0].Role != "system" || got.Messages[0].Content != "sys" ||
		got.Messages[1].Role != "user" || got.Messages[1].Content != "src" {
		t.Fatalf("messages = %+v", got.Messages)
	}
}

func TestGenerateErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"provider error", http.StatusUnauthorized, `{"error":{"type":"invalid_request_error","message":"Incorrect API key"}}`, "Incorrect API key"},
		{"non-200 without error body", http.StatusBadGateway, `{}`, "HTTP 502"},
		{"not JSON", http.StatusOK, `<html>`, "decode"},
		{"out of tokens", http.StatusOK, `{"model":"m","choices":[{"message":{"content":""},"finish_reason":"length"}]}`, "ran out of tokens"},
		{"cut off with partial text", http.StatusOK, `{"model":"m","choices":[{"message":{"content":"**Purpose** A half"},"finish_reason":"length"}]}`, "ran out of tokens"},
		{"no choices", http.StatusOK, `{"model":"m","choices":[]}`, "no text content"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			_, _, err := c.Generate(context.Background(), "s", "u")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestSupportsReasoningEffort(t *testing.T) {
	for model, want := range map[string]bool{
		"gpt-5.4-mini": true, "gpt-5-nano": true, "gpt-6.1-sol": true, "o3-mini": true, "o4-mini": true,
		"gpt-4.1-mini": false, "gpt-4o-mini": false, "claude-haiku-4-5": false, "": false,
	} {
		if got := supportsReasoningEffort(model); got != want {
			t.Errorf("supportsReasoningEffort(%q) = %v, want %v", model, got, want)
		}
	}
}

func TestGenerateOmitsReasoningEffortForOlderModels(t *testing.T) {
	var raw []byte
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ = io.ReadAll(r.Body)
		_, _ = io.WriteString(w, `{"model":"gpt-4.1-mini","choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`)
	})
	c.model = "gpt-4.1-mini"
	if _, _, err := c.Generate(context.Background(), "s", "u"); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if strings.Contains(string(raw), "reasoning_effort") {
		t.Fatalf("request for gpt-4.1-mini carried reasoning_effort: %s", raw)
	}
}
