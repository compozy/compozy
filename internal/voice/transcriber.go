// Package voice forwards a composer recording to an operator-run OpenAI-compatible speech-to-text endpoint.
package voice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/textproto"
	"strings"
	"time"
)

const (
	// DefaultMaxResponseBytes bounds the endpoint reply; transcripts are text and far smaller.
	DefaultMaxResponseBytes int64 = 4 << 20
	// DefaultTimeout bounds one request when no timeout option is given.
	DefaultTimeout = 2 * time.Minute
	// DefaultPrompt lists terms Whisper mishears when spoken among other languages; it guides spelling only.
	DefaultPrompt = "Compozy, Claude, Claude Code, Anthropic, Opus, Sonnet, Haiku, OpenAI, ChatGPT, GPT, Codex, " +
		"Gemini, Antigravity, Cursor, Copilot, GitHub, Whisper, LLM, MCP, API, prompt, harness, agent, subagent, " +
		"skill, hook, workflow, worktree, commit, push, merge, pull request, deploy, frontend, backend, endpoint, " +
		"token, React, TypeScript, Go, Docker."
)

var (
	// ErrNotConfigured reports that no transcription endpoint is configured.
	ErrNotConfigured = errors.New("voice transcription endpoint is not configured")
	// ErrEmptyAudio reports a recording without bytes.
	ErrEmptyAudio = errors.New("voice recording is empty")
	// ErrEndpointTimeout reports that the endpoint did not answer within the configured timeout.
	ErrEndpointTimeout = errors.New("voice transcription endpoint timed out")
	// ErrEndpointFailed reports an unreachable endpoint or a non-success reply.
	ErrEndpointFailed = errors.New("voice transcription endpoint failed")
)

// Option configures a Transcriber.
type Option func(*Transcriber)

// WithModel sets the model field sent to the endpoint.
func WithModel(model string) Option {
	return func(t *Transcriber) { t.model = strings.TrimSpace(model) }
}

// WithLanguage sets the language hint sent to the endpoint.
func WithLanguage(language string) Option {
	return func(t *Transcriber) { t.language = strings.TrimSpace(language) }
}

// WithPrompt sets the vocabulary hint sent to the endpoint; empty sends none.
func WithPrompt(prompt string) Option {
	return func(t *Transcriber) { t.prompt = strings.TrimSpace(prompt) }
}

// WithTimeout bounds one request, body included; zero or less keeps DefaultTimeout.
func WithTimeout(timeout time.Duration) Option {
	return func(t *Transcriber) {
		if timeout > 0 {
			t.timeout = timeout
		}
	}
}

// WithMaxResponseBytes bounds the endpoint reply; zero or less keeps DefaultMaxResponseBytes.
func WithMaxResponseBytes(limit int64) Option {
	return func(t *Transcriber) {
		if limit > 0 {
			t.maxReply = limit
		}
	}
}

// WithHTTPClient replaces the default client, which refuses redirects and carries the timeout.
func WithHTTPClient(client *http.Client) Option {
	return func(t *Transcriber) {
		if client != nil {
			t.client = client
		}
	}
}

// Audio is one recording to transcribe.
type Audio struct {
	Filename    string
	ContentType string
	Data        []byte
}

// Transcriber sends recordings to one OpenAI-compatible transcription endpoint.
type Transcriber struct {
	endpoint string
	model    string
	language string
	prompt   string
	timeout  time.Duration
	maxReply int64
	client   *http.Client
}

// NewTranscriber returns a Transcriber, or ErrNotConfigured when no endpoint is set.
func NewTranscriber(endpoint string, opts ...Option) (*Transcriber, error) {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		return nil, ErrNotConfigured
	}
	t := &Transcriber{endpoint: endpoint, timeout: DefaultTimeout, maxReply: DefaultMaxResponseBytes}
	for _, opt := range opts {
		opt(t)
	}
	if t.client == nil {
		t.client = &http.Client{
			Timeout: t.timeout,
			// A redirect would resend the recording to a host the operator never configured.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
	}
	return t, nil
}

// Transcribe returns the text the endpoint recognized in audio.
func (t *Transcriber) Transcribe(ctx context.Context, audio Audio) (text string, err error) {
	if len(audio.Data) == 0 {
		return "", ErrEmptyAudio
	}
	body, contentType, err := t.requestBody(audio)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, t.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.endpoint, body)
	if err != nil {
		return "", fmt.Errorf("%w: build request: %w", ErrEndpointFailed, err)
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Accept", "application/json")
	resp, err := t.client.Do(req)
	if err != nil {
		if isTimeout(err) {
			return "", fmt.Errorf("%w after %s", ErrEndpointTimeout, t.timeout)
		}
		return "", fmt.Errorf("%w: %w", ErrEndpointFailed, err)
	}
	defer func() {
		_, drainErr := io.Copy(io.Discard, io.LimitReader(resp.Body, t.maxReply))
		// A transcript already read is kept: losing dictated text to a close error helps nobody.
		if closeErr := errors.Join(drainErr, resp.Body.Close()); closeErr != nil && err != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	return t.decodeResponse(resp)
}

func (t *Transcriber) requestBody(audio Audio) (io.Reader, string, error) {
	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename=%q`, audioFilename(audio)))
	header.Set("Content-Type", audioContentType(audio))
	part, err := form.CreatePart(header)
	if err != nil {
		return nil, "", fmt.Errorf("%w: build multipart file: %w", ErrEndpointFailed, err)
	}
	if _, err := part.Write(audio.Data); err != nil {
		return nil, "", fmt.Errorf("%w: write multipart file: %w", ErrEndpointFailed, err)
	}
	fields := [][2]string{{"model", t.model}, {"language", t.language}, {"prompt", t.prompt},
		{"response_format", "json"},
	}
	for _, field := range fields {
		if field[1] == "" {
			continue
		}
		if err := form.WriteField(field[0], field[1]); err != nil {
			return nil, "", fmt.Errorf("%w: write %s field: %w", ErrEndpointFailed, field[0], err)
		}
	}
	if err := form.Close(); err != nil {
		return nil, "", fmt.Errorf("%w: close multipart body: %w", ErrEndpointFailed, err)
	}
	return &buf, form.FormDataContentType(), nil
}

func (t *Transcriber) decodeResponse(resp *http.Response) (string, error) {
	// One byte past the bound tells a reply that fits exactly from one that was cut short.
	raw, err := io.ReadAll(io.LimitReader(resp.Body, t.maxReply+1))
	if err != nil {
		// Headers followed by a stalled body is a timeout, not a malformed reply.
		if isTimeout(err) {
			return "", fmt.Errorf("%w after %s", ErrEndpointTimeout, t.timeout)
		}
		return "", fmt.Errorf("%w: read response: %w", ErrEndpointFailed, err)
	}
	oversized := int64(len(raw)) > t.maxReply
	if oversized {
		raw = raw[:t.maxReply]
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return "", fmt.Errorf("%w: status %d: %s", ErrEndpointFailed, resp.StatusCode, endpointMessage(raw))
	}
	if oversized {
		return "", fmt.Errorf("%w: response exceeds %d bytes", ErrEndpointFailed, t.maxReply)
	}
	var payload struct {
		Text *string `json:"text"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return "", fmt.Errorf("%w: decode response: %w", ErrEndpointFailed, err)
	}
	if payload.Text == nil {
		return "", fmt.Errorf("%w: response has no text field", ErrEndpointFailed)
	}
	// Whisper puts each segment on its own line; dictation is one paragraph, so whitespace collapses.
	return strings.Join(strings.Fields(*payload.Text), " "), nil
}

func isTimeout(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	netErr, ok := errors.AsType[net.Error](err)
	return ok && netErr.Timeout()
}

// endpointMessage keeps a short, single-line excerpt of an error reply for diagnostics.
func endpointMessage(raw []byte) string {
	var payload struct {
		Error any `json:"error"`
	}
	if err := json.Unmarshal(raw, &payload); err == nil && payload.Error != nil {
		if object, ok := payload.Error.(map[string]any); ok {
			if message, ok := object["message"].(string); ok {
				return truncate(message)
			}
		}
		if message, ok := payload.Error.(string); ok {
			return truncate(message)
		}
	}
	return truncate(string(raw))
}

func truncate(message string) string {
	message = strings.Join(strings.Fields(message), " ")
	const limit = 200
	if len(message) > limit {
		return message[:limit] + "…"
	}
	return message
}

func audioFilename(audio Audio) string {
	name := strings.TrimSpace(audio.Filename)
	if name == "" || strings.ContainsAny(name, "/\\\"\r\n") {
		return "recording" + extensionFor(audioContentType(audio))
	}
	return name
}

func audioContentType(audio Audio) string {
	contentType := strings.TrimSpace(audio.ContentType)
	if contentType == "" {
		return "application/octet-stream"
	}
	return contentType
}

func extensionFor(contentType string) string {
	base, _, _ := strings.Cut(strings.ToLower(contentType), ";")
	switch strings.TrimSpace(base) {
	case "audio/webm":
		return ".webm"
	case "audio/ogg":
		return ".ogg"
	case "audio/mp4", "audio/m4a", "audio/x-m4a", "audio/aac":
		return ".m4a"
	case "audio/mpeg":
		return ".mp3"
	case "audio/wav", "audio/x-wav", "audio/wave":
		return ".wav"
	default:
		return ".webm"
	}
}
