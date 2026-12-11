package voice

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type capturedRequest struct {
	method      string
	fields      map[string]string
	filename    string
	fileType    string
	fileContent string
}

func captureTranscriptionRequest(t *testing.T, r *http.Request) capturedRequest {
	t.Helper()
	mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/form-data" {
		t.Errorf("content type = %q (%v), want multipart/form-data", r.Header.Get("Content-Type"), err)
		return capturedRequest{}
	}
	got := capturedRequest{method: r.Method, fields: map[string]string{}}
	reader := multipart.NewReader(r.Body, params["boundary"])
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Errorf("read multipart part: %v", err)
			return got
		}
		data, err := io.ReadAll(part)
		if err != nil {
			t.Errorf("read multipart data: %v", err)
			return got
		}
		if part.FormName() == "file" {
			got.filename = part.FileName()
			got.fileType = part.Header.Get("Content-Type")
			got.fileContent = string(data)
			continue
		}
		got.fields[part.FormName()] = string(data)
	}
	return got
}

func TestTranscriberTranscribe(t *testing.T) {
	t.Parallel()

	t.Run("Should send the recording as an OpenAI-compatible multipart request and trim the text", func(t *testing.T) {
		t.Parallel()
		captured := make(chan capturedRequest, 1)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			captured <- captureTranscriptionRequest(t, r)
			w.Header().Set("Content-Type", "application/json")
			writeReply(t, w, `{"text":"  olá, mundo \n"}`)
		}))
		t.Cleanup(server.Close)

		transcriber, err := NewTranscriber(
			server.URL+"/v1/audio/transcriptions",
			WithModel("large-v3-turbo"),
			WithLanguage("pt"),
			WithPrompt(" Compozy, Claude "),
			WithTimeout(time.Second),
		)
		if err != nil {
			t.Fatalf("NewTranscriber() error = %v", err)
		}
		text, err := transcriber.Transcribe(t.Context(), Audio{
			Filename:    "recording.webm",
			ContentType: "audio/webm;codecs=opus",
			Data:        []byte("opus-bytes"),
		})
		if err != nil {
			t.Fatalf("Transcribe() error = %v", err)
		}
		if text != "olá, mundo" {
			t.Fatalf("Transcribe() = %q, want %q", text, "olá, mundo")
		}
		got := <-captured
		if got.method != http.MethodPost {
			t.Fatalf("method = %q, want POST", got.method)
		}
		if got.filename != "recording.webm" || got.fileType != "audio/webm;codecs=opus" ||
			got.fileContent != "opus-bytes" {
			t.Fatalf("file part = %q %q %q", got.filename, got.fileType, got.fileContent)
		}
		want := map[string]string{"model": "large-v3-turbo", "language": "pt", "prompt": "Compozy, Claude",
			"response_format": "json",
		}
		for key, value := range want {
			if got.fields[key] != value {
				t.Fatalf("field %s = %q, want %q (fields %v)", key, got.fields[key], value, got.fields)
			}
		}
	})

	t.Run("Should omit an empty language and prompt and name an unnamed recording after its type", func(t *testing.T) {
		t.Parallel()
		captured := make(chan capturedRequest, 1)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			captured <- captureTranscriptionRequest(t, r)
			writeReply(t, w, `{"text":"hello"}`)
		}))
		t.Cleanup(server.Close)

		transcriber, err := NewTranscriber(server.URL, WithModel("whisper-1"))
		if err != nil {
			t.Fatalf("NewTranscriber() error = %v", err)
		}
		if _, err := transcriber.Transcribe(
			t.Context(),
			Audio{ContentType: "audio/mp4", Data: []byte("aac")},
		); err != nil {
			t.Fatalf("Transcribe() error = %v", err)
		}
		got := <-captured
		for _, key := range []string{"language", "prompt"} {
			if _, ok := got.fields[key]; ok {
				t.Fatalf("fields = %v, want no %s field", got.fields, key)
			}
		}
		if got.filename != "recording.m4a" {
			t.Fatalf("filename = %q, want recording.m4a", got.filename)
		}
	})

	t.Run("Should surface the endpoint error message on a non-success status", func(t *testing.T) {
		t.Parallel()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			writeReply(t, w, `{"error":{"message":"unsupported audio format"}}`)
		}))
		t.Cleanup(server.Close)

		transcriber, err := NewTranscriber(server.URL, WithModel("whisper-1"))
		if err != nil {
			t.Fatalf("NewTranscriber() error = %v", err)
		}
		_, err = transcriber.Transcribe(t.Context(), Audio{Data: []byte("x")})
		if !errors.Is(err, ErrEndpointFailed) || !strings.Contains(err.Error(), "unsupported audio format") {
			t.Fatalf("Transcribe() error = %v, want ErrEndpointFailed with the endpoint message", err)
		}
	})

	t.Run("Should join the segment lines Whisper returns into one paragraph", func(t *testing.T) {
		t.Parallel()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			writeReply(t, w, `{"text":" Não sei por que está quebrando linha.\n Eu não pedi\n\n  para quebrar. "}`)
		}))
		t.Cleanup(server.Close)

		transcriber, err := NewTranscriber(server.URL, WithModel("whisper-1"))
		if err != nil {
			t.Fatalf("NewTranscriber() error = %v", err)
		}
		text, err := transcriber.Transcribe(t.Context(), Audio{Data: []byte("x")})
		if err != nil {
			t.Fatalf("Transcribe() error = %v", err)
		}
		want := "Não sei por que está quebrando linha. Eu não pedi para quebrar."
		if text != want {
			t.Fatalf("Transcribe() = %q, want %q", text, want)
		}
	})

	t.Run("Should keep the decoding error when the reply is not JSON", func(t *testing.T) {
		t.Parallel()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			writeReply(t, w, `<html>bad gateway</html>`)
		}))
		t.Cleanup(server.Close)

		transcriber, err := NewTranscriber(server.URL, WithModel("whisper-1"))
		if err != nil {
			t.Fatalf("NewTranscriber() error = %v", err)
		}
		_, err = transcriber.Transcribe(t.Context(), Audio{Data: []byte("x")})
		if !errors.Is(err, ErrEndpointFailed) || !strings.Contains(err.Error(), "decode response") {
			t.Fatalf("Transcribe() error = %v, want ErrEndpointFailed wrapping the decode error", err)
		}
		if _, ok := errors.AsType[*json.SyntaxError](err); !ok {
			t.Fatalf("Transcribe() error = %v, want the json.SyntaxError kept", err)
		}
	})

	t.Run("Should bound the reply by MaxResponseBytes", func(t *testing.T) {
		t.Parallel()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			writeReply(t, w, `{"text":"`+strings.Repeat("a", 64)+`"}`)
		}))
		t.Cleanup(server.Close)

		transcriber, err := NewTranscriber(server.URL, WithModel("whisper-1"), WithMaxResponseBytes(16))
		if err != nil {
			t.Fatalf("NewTranscriber() error = %v", err)
		}
		if _, err := transcriber.Transcribe(t.Context(), Audio{Data: []byte("x")}); !errors.Is(err, ErrEndpointFailed) {
			t.Fatalf("Transcribe() error = %v, want ErrEndpointFailed for a reply past the bound", err)
		}
	})

	t.Run(
		"Should reject a valid reply followed by bytes past MaxResponseBytes and keep one that fits",
		func(t *testing.T) {
			t.Parallel()
			for _, tc := range []struct {
				reply   string
				want    string
				wantErr bool
			}{
				{reply: `{"text":"ok"}X`, wantErr: true},
				{reply: `{"text":"ok"}`, want: "ok"},
			} {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					writeReply(t, w, tc.reply)
				}))
				t.Cleanup(server.Close)
				transcriber, err := NewTranscriber(server.URL, WithModel("whisper-1"), WithMaxResponseBytes(13))
				if err != nil {
					t.Fatalf("NewTranscriber() error = %v", err)
				}
				got, err := transcriber.Transcribe(t.Context(), Audio{Data: []byte("x")})
				if tc.wantErr {
					if !errors.Is(err, ErrEndpointFailed) {
						t.Fatalf("Transcribe(%q) = %q, %v; want ErrEndpointFailed", tc.reply, got, err)
					}
					continue
				}
				if err != nil || got != tc.want {
					t.Fatalf("Transcribe(%q) = %q, %v; want %q", tc.reply, got, err, tc.want)
				}
			}
		},
	)

	t.Run("Should reject a success reply without a text field", func(t *testing.T) {
		t.Parallel()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			writeReply(t, w, `{"segments":[]}`)
		}))
		t.Cleanup(server.Close)

		transcriber, err := NewTranscriber(server.URL, WithModel("whisper-1"))
		if err != nil {
			t.Fatalf("NewTranscriber() error = %v", err)
		}
		if _, err := transcriber.Transcribe(t.Context(), Audio{Data: []byte("x")}); !errors.Is(err, ErrEndpointFailed) {
			t.Fatalf("Transcribe() error = %v, want ErrEndpointFailed", err)
		}
	})

	t.Run("Should report a timeout when the endpoint does not answer in time", func(t *testing.T) {
		t.Parallel()
		release := make(chan struct{})
		server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			select {
			case <-release:
			case <-r.Context().Done():
			}
		}))
		t.Cleanup(func() {
			close(release)
			server.Close()
		})

		transcriber, err := NewTranscriber(server.URL, WithModel("whisper-1"), WithTimeout(50*time.Millisecond))
		if err != nil {
			t.Fatalf("NewTranscriber() error = %v", err)
		}
		if _, err := transcriber.Transcribe(
			t.Context(),
			Audio{Data: []byte("x")},
		); !errors.Is(
			err,
			ErrEndpointTimeout,
		) {
			t.Fatalf("Transcribe() error = %v, want ErrEndpointTimeout", err)
		}
	})

	t.Run("Should report a timeout when the endpoint stalls after sending headers", func(t *testing.T) {
		t.Parallel()
		release := make(chan struct{})
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			writeReply(t, w, `{"text":`)
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
			select {
			case <-release:
			case <-r.Context().Done():
			}
		}))
		t.Cleanup(func() {
			close(release)
			server.Close()
		})

		transcriber, err := NewTranscriber(server.URL, WithModel("whisper-1"), WithTimeout(50*time.Millisecond))
		if err != nil {
			t.Fatalf("NewTranscriber() error = %v", err)
		}
		_, err = transcriber.Transcribe(t.Context(), Audio{Data: []byte("x")})
		if !errors.Is(err, ErrEndpointTimeout) {
			t.Fatalf("Transcribe() error = %v, want ErrEndpointTimeout", err)
		}
	})

	t.Run("Should not follow a redirect away from the configured endpoint", func(t *testing.T) {
		t.Parallel()
		elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			writeReply(t, w, `{"text":"leaked"}`)
		}))
		t.Cleanup(elsewhere.Close)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, elsewhere.URL, http.StatusTemporaryRedirect)
		}))
		t.Cleanup(server.Close)

		transcriber, err := NewTranscriber(server.URL, WithModel("whisper-1"))
		if err != nil {
			t.Fatalf("NewTranscriber() error = %v", err)
		}
		_, err = transcriber.Transcribe(t.Context(), Audio{Data: []byte("x")})
		if !errors.Is(err, ErrEndpointFailed) || !strings.Contains(err.Error(), "status 307") {
			t.Fatalf("Transcribe() error = %v, want the redirect refused as a failure", err)
		}
	})

	t.Run("Should reject an empty recording without calling the endpoint", func(t *testing.T) {
		t.Parallel()
		transcriber, err := NewTranscriber("http://127.0.0.1:1/never", WithModel("whisper-1"))
		if err != nil {
			t.Fatalf("NewTranscriber() error = %v", err)
		}
		if _, err := transcriber.Transcribe(context.Background(), Audio{}); !errors.Is(err, ErrEmptyAudio) {
			t.Fatalf("Transcribe() error = %v, want ErrEmptyAudio", err)
		}
	})

	t.Run("Should refuse to build without an endpoint", func(t *testing.T) {
		t.Parallel()
		if _, err := NewTranscriber("  "); !errors.Is(err, ErrNotConfigured) {
			t.Fatalf("NewTranscriber() error = %v, want ErrNotConfigured", err)
		}
	})
}

// writeReply answers a fixture request; a failed write is reported, since every case reads it.
func writeReply(t *testing.T, w io.Writer, body string) {
	t.Helper()
	if _, err := io.WriteString(w, body); err != nil {
		t.Errorf("write fixture reply: %v", err)
	}
}
