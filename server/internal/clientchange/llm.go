package clientchange

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	xaiChatCompletionsURL = "https://api.x.ai/v1/chat/completions"
	defaultGrokModel      = "grok-4.7"
	llmTimeout            = 15 * time.Second
)

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model          string        `json:"model"`
	Messages       []chatMessage `json:"messages"`
	Temperature    float64       `json:"temperature"`
	ResponseFormat *struct {
		Type string `json:"type"`
	} `json:"response_format,omitempty"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

// APIKey returns the xAI key from the environment. An empty value means the
// caller must skip the network and use the deterministic fallback.
func APIKey() string {
	return strings.TrimSpace(os.Getenv("XAI_API_KEY"))
}

// Propose asks Grok for a Proposal. Callers must fall back on any error.
func Propose(ctx context.Context, clientRequest, changeText string, issues []OpenIssue) (Proposal, error) {
	key := APIKey()
	if key == "" {
		return Proposal{}, fmt.Errorf("XAI_API_KEY is not set")
	}
	issueJSON, err := json.Marshal(issues)
	if err != nil {
		return Proposal{}, err
	}
	userPrompt := fmt.Sprintf(
		"Original client request:\n%s\n\nClient change:\n%s\n\nOpen issues (JSON):\n%s\n\nReturn only Proposal JSON with keys summary, affected, new_tasks. summary max 15 words. each affected.reason max 12 words. affected.issue_id must be an open issue id.",
		strings.TrimSpace(clientRequest),
		strings.TrimSpace(changeText),
		string(issueJSON),
	)
	body, err := json.Marshal(chatRequest{
		Model: defaultGrokModel,
		Messages: []chatMessage{
			{Role: "system", Content: "You map a client requirement change onto open project tasks. Reply with Proposal JSON only."},
			{Role: "user", Content: userPrompt},
		},
		Temperature: 0,
		ResponseFormat: &struct {
			Type string `json:"type"`
		}{Type: "json_object"},
	})
	if err != nil {
		return Proposal{}, err
	}

	reqCtx, cancel := context.WithTimeout(ctx, llmTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, xaiChatCompletionsURL, bytes.NewReader(body))
	if err != nil {
		return Proposal{}, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return Proposal{}, err
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return Proposal{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Proposal{}, fmt.Errorf("xAI chat completions status %d", resp.StatusCode)
	}
	var parsed chatResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return Proposal{}, err
	}
	if len(parsed.Choices) == 0 || strings.TrimSpace(parsed.Choices[0].Message.Content) == "" {
		return Proposal{}, fmt.Errorf("xAI chat completions returned no content")
	}
	return ParseProposal([]byte(parsed.Choices[0].Message.Content), issues)
}
