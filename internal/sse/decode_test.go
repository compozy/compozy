package sse

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestDecodeRejectsNilArguments(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name    string
		ctx     context.Context
		body    io.ReadCloser
		handler Handler
		wantErr string
	}{
		{
			name:    "Should reject nil context",
			ctx:     nil,
			body:    io.NopCloser(strings.NewReader("event: ping\n\n")),
			handler: func(Event) error { return nil },
			wantErr: "sse: context is required",
		},
		{
			name:    "Should reject nil body",
			ctx:     t.Context(),
			body:    nil,
			handler: func(Event) error { return nil },
			wantErr: "sse: body is required",
		},
		{
			name:    "Should reject nil handler",
			ctx:     t.Context(),
			body:    io.NopCloser(strings.NewReader("event: ping\n\n")),
			handler: nil,
			wantErr: "sse: handler is required",
		},
	}

	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := Decode(tt.ctx, tt.body, tt.handler)
			if err == nil || err.Error() != tt.wantErr {
				t.Fatalf("Decode() error = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestDecodeStopsOnErrStop(t *testing.T) {
	t.Parallel()

	body := strings.Join([]string{
		"id: 1",
		"event: done",
		`data: {"ok":true}`,
		"",
		"id: 2",
		"event: later",
		`data: {"ok":false}`,
		"",
	}, "\n")

	count := 0
	err := Decode(t.Context(), io.NopCloser(strings.NewReader(body)), func(event Event) error {
		count++
		if event.Event == "done" {
			return ErrStop
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Decode() error = %v", err)
	}
	if count != 1 {
		t.Fatalf("Decode() count = %d, want 1", count)
	}
}

func TestDecodePropagatesHandlerError(t *testing.T) {
	t.Parallel()

	wantErr := errors.New("boom")
	body := strings.Join([]string{
		"id: 1",
		"event: done",
		`data: {"ok":true}`,
		"",
	}, "\n")

	err := Decode(t.Context(), io.NopCloser(strings.NewReader(body)), func(Event) error {
		return wantErr
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("Decode() error = %v, want %v", err, wantErr)
	}
}

func TestDecodePreservesMultiLineData(t *testing.T) {
	t.Parallel()

	body := strings.Join([]string{
		"id: 1",
		"event: message",
		`data: {"first":true}`,
		`data: {"second":true}`,
		"",
	}, "\n")

	var seen Event
	err := Decode(t.Context(), io.NopCloser(strings.NewReader(body)), func(event Event) error {
		seen = event
		return nil
	})
	if err != nil {
		t.Fatalf("Decode() error = %v", err)
	}
	if got, want := string(seen.Data), "{\"first\":true}\n{\"second\":true}"; got != want {
		t.Fatalf("Decode() data = %q, want %q", got, want)
	}

	t.Run("Should preserve empty data lines without emitting comment-only frames", func(t *testing.T) {
		t.Parallel()
		body := "data:\ndata: value\ndata:\n\n: ping\n\ndata:\n\ndata:\ndata:"
		var frames []Event
		err := Decode(t.Context(), strings.NewReader(body), func(event Event) error {
			frames = append(frames, event)
			return nil
		})
		if err != nil || len(frames) != 3 || string(frames[0].Data) != "\nvalue\n" ||
			frames[1].Data == nil || len(frames[1].Data) != 0 || string(frames[2].Data) != "\n" {
			t.Fatalf("Decode() = %#v, %v", frames, err)
		}
	})

	t.Run("Should keep earlier events intact across scanner refills and final EOF", func(t *testing.T) {
		t.Parallel()
		const prefix = "id: 1\r\nevent: item\r\ndata: first\r\ndata: second\r\n\r\n"
		large := strings.Repeat("z", maxLineBytes/2)
		body := prefix + "id: 2\nevent: update\ndata: " + large + "\n\n: ping\nid: 3"
		var seen []Event
		err := Decode(t.Context(), strings.NewReader(body), func(event Event) error {
			seen = append(seen, event)
			return nil
		})
		if err != nil || len(seen) != 3 {
			t.Fatalf("Decode() returned %d events and %v, want 3 and nil", len(seen), err)
		}
		if seen[0].ID != "1" || seen[0].Event != "item" || string(seen[0].Data) != "first\nsecond" {
			t.Fatalf("first frame changed after delivery: %#v", seen[0])
		}
		if seen[1].ID != "2" || seen[1].Event != "update" || string(seen[1].Data) != large {
			t.Fatalf("invalid update frame: id=%q event=%q bytes=%d", seen[1].ID, seen[1].Event, len(seen[1].Data))
		}
		if seen[2].ID != "3" || seen[2].Event != "" || seen[2].Data != nil {
			t.Fatalf("final frame inherited fields: %#v", seen[2])
		}
	})
}

func TestDecodeWithLimitAppliesTheLimitOfTheCaller(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		dataSize int
		maxBytes int
		wantErr  string
	}{
		{name: "Should deliver a line above the default limit", dataSize: maxLineBytes + 1, maxBytes: 2 * maxLineBytes},
		{name: "Should name the limit that a line exceeds", dataSize: 256, maxBytes: 128, wantErr: "exceeds 128 bytes"},
	}
	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			delivered := 0
			body := strings.NewReader("data: " + strings.Repeat("a", tt.dataSize) + "\n\n")
			err := DecodeWithLimit(t.Context(), body, tt.maxBytes, func(event Event) error {
				delivered = len(event.Data)
				return nil
			})
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) || delivered != 0 {
					t.Fatalf("DecodeWithLimit() = %d bytes, %v, want %q", delivered, err, tt.wantErr)
				}
				return
			}
			if err != nil || delivered != tt.dataSize {
				t.Fatalf("DecodeWithLimit() = %d bytes, %v, want %d bytes", delivered, err, tt.dataSize)
			}
		})
	}
}

func TestDecodeRejectsOversizedPendingEvent(t *testing.T) {
	t.Parallel()

	line := "data: " + strings.Repeat("a", maxLineBytes/2)
	body := strings.Join([]string{
		line,
		line,
		"",
	}, "\n")

	err := Decode(t.Context(), io.NopCloser(strings.NewReader(body)), func(Event) error {
		t.Fatal("Decode() handler called, want error")
		return nil
	})
	if err == nil {
		t.Fatal("Decode() error = nil, want non-nil")
	}
	if got, want := err.Error(), "sse: event exceeds "; !strings.Contains(got, want) {
		t.Fatalf("Decode() error = %q, want substring %q", got, want)
	}
}
