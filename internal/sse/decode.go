// Package sse provides shared server-sent event decoding and frame pacing.
package sse

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
)

// maxLineBytes limits one line and one event of a stream that Decode reads.
const maxLineBytes = 1024 * 1024

// Event is one parsed server-sent event frame.
type Event struct {
	ID    string
	Event string
	Data  json.RawMessage
}

// Handler consumes parsed SSE frames.
type Handler func(Event) error

// ErrStop stops SSE decoding without surfacing an error.
var ErrStop = errors.New("sse: stop stream")

// Decode reads one SSE stream from reader until EOF, context cancellation, or a
// handler error.
//
// Decode never closes reader; the caller owns its lifecycle. Context
// cancellation interrupts a blocked Read only when the underlying reader is
// context-aware, such as an HTTP response body whose request carries ctx. The
// handler runs synchronously and must return before Decode can continue or stop.
func Decode(ctx context.Context, reader io.Reader, handler Handler) error {
	return DecodeWithLimit(ctx, reader, maxLineBytes, handler)
}

// DecodeWithLimit is Decode for a caller that owns the limit of one line and one event. A daemon
// writes a complete tool result as one line, so its own client needs more than the default.
func DecodeWithLimit(ctx context.Context, reader io.Reader, maxBytes int, handler Handler) error {
	if ctx == nil {
		return fmt.Errorf("sse: context is required")
	}
	if readerIsNil(reader) {
		return fmt.Errorf("sse: body is required")
	}
	if handler == nil {
		return fmt.Errorf("sse: handler is required")
	}

	scanner := bufio.NewScanner(reader)
	scanner.Buffer(nil, maxBytes)

	event := Event{}
	emit := func() (bool, error) {
		if event.ID == "" && event.Event == "" && event.Data == nil {
			return false, nil
		}
		err := handler(event)
		event = Event{}
		if errors.Is(err, ErrStop) {
			return true, nil
		}
		return false, err
	}

	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}

		shouldEmit, err := decodeLine(scanner.Bytes(), &event, maxBytes)
		if err != nil {
			return err
		}
		if shouldEmit {
			stop, err := emit()
			if err != nil {
				return err
			}
			if stop {
				return nil
			}
		}
	}

	if err := scanner.Err(); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if errors.Is(err, bufio.ErrTooLong) {
			return fmt.Errorf("sse: event exceeds %d bytes: %w", maxBytes, err)
		}
		return fmt.Errorf("sse: read stream: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	stop, err := emit()
	if err != nil {
		return err
	}
	if stop {
		return nil
	}
	return nil
}

// The scanner reuses line. Each emitted Event owns its fields, including Data,
// so a handler can keep it while the decoder reads subsequent frames.
func decodeLine(line []byte, event *Event, maxBytes int) (bool, error) {
	if len(line) == 0 {
		return true, nil
	}
	if line[0] == ':' {
		return false, nil
	}

	field, value, found := bytes.Cut(line, []byte(":"))
	if !found {
		return false, nil
	}

	value = bytes.TrimPrefix(value, []byte(" "))
	switch string(field) {
	case "id":
		event.ID = string(value)
	case "event":
		event.Event = string(value)
	case "data":
		if err := event.appendDataLine(value, maxBytes); err != nil {
			return false, err
		}
	}

	return false, nil
}

func (e *Event) appendDataLine(line []byte, maxBytes int) error {
	// A present but empty data field still contributes a line to the frame.
	if e.Data == nil && len(line) == 0 {
		e.Data = json.RawMessage{}
		return nil
	}
	extraBytes := len(line)
	if e.Data != nil {
		extraBytes++
	}
	if len(e.Data)+extraBytes > maxBytes {
		return fmt.Errorf("sse: event exceeds %d bytes", maxBytes)
	}
	if e.Data != nil {
		e.Data = append(e.Data, '\n')
	}
	e.Data = append(e.Data, line...)
	return nil
}

func readerIsNil(reader io.Reader) bool {
	if reader == nil {
		return true
	}

	value := reflect.ValueOf(reader)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}
