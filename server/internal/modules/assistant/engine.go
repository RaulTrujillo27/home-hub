package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Engine errors. None of them carries the text nor the model answer.
var (
	// ErrUnavailable: engine down, loading the model or answering an error.
	ErrUnavailable = errors.New("assistant: engine unavailable")
	// ErrTimeout: the total time ran out or the person left (CA-9).
	ErrTimeout = errors.New("assistant: engine timeout")
	// ErrBadAnswer: the engine answered something that is not a chat
	// completion (too large, not JSON, no choices).
	ErrBadAnswer = errors.New("assistant: bad engine answer")
)

// healthTimeout bounds the status check.
const healthTimeout = 2 * time.Second

// Engine is the HTTP client of the llama.cpp server (OpenAI-compatible
// /v1/chat/completions with a JSON schema). It uses net/http and not
// safehttp on purpose: the destination is fixed by the operator and lives on
// the internal Docker network, which safehttp would block. It never follows
// redirects nor uses proxies from the environment.
type Engine struct {
	base   string
	client *http.Client
}

// NewEngine returns a client of the engine at rawURL, validated like
// HUB_ASSISTANT_URL (http only, no credentials, no path).
func NewEngine(rawURL string) (*Engine, error) {
	base, err := checkURL(rawURL)
	if err != nil {
		return nil, err
	}
	if base == "" {
		return nil, errors.New(envURL + " está vacía")
	}
	return newEngine(base), nil
}

// newEngine returns a client of the engine at base (a checked URL).
func newEngine(base string) *Engine {
	return &Engine{base: base, client: &http.Client{
		Transport: &http.Transport{
			Proxy:                 nil,
			MaxIdleConns:          2,
			IdleConnTimeout:       90 * time.Second,
			ResponseHeaderTimeout: maxTimeout,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model          string          `json:"model"`
	Messages       []chatMessage   `json:"messages"`
	Temperature    float64         `json:"temperature"`
	MaxTokens      int             `json:"max_tokens"`
	NPredict       int             `json:"n_predict"`
	CachePrompt    bool            `json:"cache_prompt"`
	Stream         bool            `json:"stream"`
	ResponseFormat json.RawMessage `json:"response_format"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

// Complete sends the prompt and returns the model content (JSON of the
// schema, still unvalidated). ctx carries the total timeout and the
// cancellation of the person's request.
func (e *Engine) Complete(ctx context.Context, system, user string) (string, error) {
	body, err := json.Marshal(chatRequest{
		Model:          ID,
		Messages:       []chatMessage{{Role: "system", Content: system}, {Role: "user", Content: user}},
		MaxTokens:      MaxTokens,
		NPredict:       MaxTokens,
		CachePrompt:    true,
		ResponseFormat: responseFormat,
	})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.base+"/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := e.client.Do(req)
	if err != nil {
		return "", contextError(ctx, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%w: status %d", ErrUnavailable, resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, MaxResponseBytes+1))
	if err != nil {
		return "", contextError(ctx, err)
	}
	if len(raw) > MaxResponseBytes {
		return "", fmt.Errorf("%w: larger than %d bytes", ErrBadAnswer, MaxResponseBytes)
	}
	var out chatResponse
	if err := json.Unmarshal(raw, &out); err != nil || len(out.Choices) == 0 {
		return "", fmt.Errorf("%w: not a chat completion", ErrBadAnswer)
	}
	return out.Choices[0].Message.Content, nil
}

// Health reports whether the engine is up with the model loaded (llama.cpp
// /health answers 503 while loading).
func (e *Engine) Health(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, healthTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.base+"/health", nil)
	if err != nil {
		return err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrUnavailable, errorClass(err))
	}
	defer resp.Body.Close()
	if _, err := io.Copy(io.Discard, io.LimitReader(resp.Body, 4096)); err != nil {
		return fmt.Errorf("%w: %s", ErrUnavailable, errorClass(err))
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: status %d", ErrUnavailable, resp.StatusCode)
	}
	return nil
}

// contextError tells a timeout or a cancelled request from an engine down.
func contextError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ErrTimeout
	}
	return fmt.Errorf("%w: %s", ErrUnavailable, errorClass(err))
}

// errorClass is a short description of a transport error without the URL.
func errorClass(err error) string {
	var netErr interface{ Timeout() bool }
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "timeout"
	}
	return "connection error"
}
