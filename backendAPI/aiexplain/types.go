package aiexplain

// ExplainResponse is the body returned by POST /contract/explain/:address.
// Cached=true means the body came straight from MongoDB without re-calling
// the model provider; useful for the frontend to surface a "regenerate"
// affordance.
type ExplainResponse struct {
	Address     string `json:"address"`
	Explanation string `json:"explanation"`
	GeneratedAt string `json:"generatedAt"`
	Model       string `json:"model"`
	Cached      bool   `json:"cached"`
}

// OpenAI Chat Completions request shape. We only need a tiny slice of the
// surface: model, token cap, reasoning effort, a system and a user message.
type openAIRequest struct {
	Model               string          `json:"model"`
	MaxCompletionTokens int             `json:"max_completion_tokens"`
	ReasoningEffort     string          `json:"reasoning_effort,omitempty"`
	Messages            []openAIMessage `json:"messages"`
}

type openAIMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// OpenAI Chat Completions response, minimal projection. We only read the
// first choice's text; an unexpected shape produces empty content and the
// caller surfaces an error.
type openAIResponse struct {
	Choices []openAIChoice `json:"choices"`
	Model   string         `json:"model"`
	Error   *openAIError   `json:"error,omitempty"`
}

type openAIChoice struct {
	Message      openAIMessage `json:"message"`
	FinishReason string        `json:"finish_reason"`
}

type openAIError struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}
