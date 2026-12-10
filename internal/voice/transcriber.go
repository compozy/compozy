// Package voice forwards composer recordings to an operator-run speech-to-text endpoint.
//
// The daemon does not transcribe audio itself and does not keep the recording: it streams
// one request to an OpenAI-compatible `/v1/audio/transcriptions` endpoint (whisper.cpp
// server, faster-whisper servers, or a hosted API the operator chose) and returns the text.
package voice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
	"time"
)

// DefaultMaxResponseBytes bounds the endpoint reply; transcripts are text and far smaller.
const DefaultMaxResponseBytes int64 = 4 << 20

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

// Options configures a Transcriber.
type Options struct {
	Endpoint string
	Model    string
	Language string
	Timeout  time.Duration
	// MaxResponseBytes bounds the endpoint reply; zero or less uses DefaultMaxResponseBytes.
	MaxResponseBytes int64
	Client           *http.Client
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
	timeout  time.Duration
	maxReply int64
	client   *http.Client
}

// NewTranscriber returns a Transcriber, or ErrNotConfigured when no endpoint is set.
func NewTranscriber(opts Options) (*Transcriber, error) {
	endpoint := strings.TrimSpace(opts.Endpoint)
	if endpoint == "" {
		return nil, ErrNotConfigured
	}
	client := opts.Client
	if client == nil {
		client = &http.Client{}
	}
	maxReply := opts.MaxResponseBytes
	if maxReply <= 0 {
		maxReply = DefaultMaxResponseBytes
	}
	return &Transcriber{
		endpoint: endpoint,
		model:    strings.TrimSpace(opts.Model),
		language: strings.TrimSpace(opts.Language),
		timeout:  opts.Timeout,
		maxReply: maxReply,
		client:   client,
	}, nil
}

// Transcribe returns the text the endpoint recognized in audio.
func (t *Transcriber) Transcribe(ctx context.Context, audio Audio) (string, error) {
	if len(audio.Data) == 0 {
		return "", ErrEmptyAudio
	}
	body, contentType, err := t.requestBody(audio)
	if err != nil {
		return "", err
	}
	if t.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, t.timeout)
		defer cancel()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.endpoint, body)
	if err != nil {
		return "", fmt.Errorf("%w: build request: %w", ErrEndpointFailed, err)
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Accept", "application/json")
	resp, err := t.client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return "", fmt.Errorf("%w after %s", ErrEndpointTimeout, t.timeout)
		}
		return "", fmt.Errorf("%w: %w", ErrEndpointFailed, err)
	}
	defer func() {
		// The reply is already read or abandoned; a close error changes nothing for the caller.
		_ = resp.Body.Close()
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
	fields := [][2]string{{"model", t.model}, {"language", t.language}, {"response_format", "json"}}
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
	raw, err := io.ReadAll(io.LimitReader(resp.Body, t.maxReply))
	if err != nil {
		// The deadline also covers the body: an endpoint that sends headers and then stalls is a
		// timeout, not a malformed reply.
		if errors.Is(err, context.DeadlineExceeded) {
			return "", fmt.Errorf("%w after %s", ErrEndpointTimeout, t.timeout)
		}
		return "", fmt.Errorf("%w: read response: %w", ErrEndpointFailed, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return "", fmt.Errorf("%w: status %d: %s", ErrEndpointFailed, resp.StatusCode, endpointMessage(raw))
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
	// Whisper servers put each recognized segment on its own line; dictation is one paragraph of
	// prose, so line breaks and repeated spaces become single spaces.
	return strings.Join(strings.Fields(*payload.Text), " "), nil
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
