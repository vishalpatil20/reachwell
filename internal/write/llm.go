package write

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

	"github.com/vishalpatil20/reachwell/internal/config"
)

// LLMClient calls an OpenAI-compatible /chat/completions endpoint with net/http.
type LLMClient struct {
	BaseURL string
	Model   string
	APIKey  string
	Timeout time.Duration
	HTTP    *http.Client
}

// NewLLMClient creates an LLMClient from config settings.
func NewLLMClient(baseURL, model, apiKey string, timeoutSeconds int) *LLMClient {
	if timeoutSeconds < 10 {
		timeoutSeconds = 120
	}
	timeout := time.Duration(timeoutSeconds) * time.Second
	return &LLMClient{
		BaseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		Model:   strings.TrimSpace(model),
		APIKey:  strings.TrimSpace(apiKey),
		Timeout: timeout,
		HTTP:    &http.Client{Timeout: timeout},
	}
}

type modelsResponse struct {
	Data []struct {
		ID string `json:"id"`
	} `json:"data"`
}

// CheckModel calls GET <BaseURL>/models and verifies Model is listed.
// A 404 on /models is treated as unsupported and skipped without error.
func (c *LLMClient) CheckModel(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/models", nil)
	if err != nil {
		return err
	}
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return &config.RefusedError{Reason: fmt.Sprintf("could not reach model endpoint %s: %v", c.BaseURL, err)}
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode != http.StatusOK {
		return &config.RefusedError{Reason: fmt.Sprintf("the model endpoint returned %d", resp.StatusCode)}
	}

	var mr modelsResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2*1024*1024)).Decode(&mr); err != nil {
		return &config.RefusedError{Reason: fmt.Sprintf("invalid /models response: %v", err)}
	}
	for _, m := range mr.Data {
		if m.ID == c.Model {
			return nil
		}
	}
	return &config.RefusedError{
		Reason: fmt.Sprintf("model %s is not loaded on this endpoint; run ollama pull %s", c.Model, c.Model),
	}
}

type chatRequest struct {
	Model       string        `json:"model"`
	Messages    []chatMessage `json:"messages"`
	Temperature float64       `json:"temperature"`
	MaxTokens   int           `json:"max_tokens"`
	Stream      bool          `json:"stream"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

// Complete posts the system prompt and userJSON to <BaseURL>/chat/completions
// and returns choices[0].message.content.
func (c *LLMClient) Complete(ctx context.Context, userJSON string) (string, error) {
	payload := chatRequest{
		Model: c.Model,
		Messages: []chatMessage{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: userJSON},
		},
		Temperature: 0.2,
		MaxTokens:   400,
		Stream:      false,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || osIsTimeout(err) {
			return "", &config.RefusedError{
				Reason: fmt.Sprintf("the model did not answer within %ds", int(c.Timeout.Seconds())),
			}
		}
		return "", &config.RefusedError{Reason: fmt.Sprintf("model request failed: %v", err)}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", &config.RefusedError{Reason: fmt.Sprintf("the model endpoint returned %d", resp.StatusCode)}
	}

	var cr chatResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2*1024*1024)).Decode(&cr); err != nil {
		return "", &config.RefusedError{Reason: fmt.Sprintf("invalid model response: %v", err)}
	}
	if len(cr.Choices) == 0 || strings.TrimSpace(cr.Choices[0].Message.Content) == "" {
		return "", &config.RefusedError{Reason: "the model returned nothing"}
	}
	return strings.TrimSpace(cr.Choices[0].Message.Content), nil
}

func osIsTimeout(err error) bool {
	type timeouter interface{ Timeout() bool }
	var te timeouter
	return errors.As(err, &te) && te.Timeout()
}
