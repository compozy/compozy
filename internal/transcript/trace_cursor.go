package transcript

import (
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
)

const traceCursorPrefix = "tr1."

var errTraceCursor = errors.New("transcript: invalid trace cursor")

// TraceBefore points before one unit of a transcript generation.
type TraceBefore struct {
	Epoch      int64
	Generation int64
	Position   int64
}

// TraceAfter points after one change of a transcript generation. Changes have the order
// (Changed, Position), because one event can change many units.
type TraceAfter struct {
	Epoch      int64
	Generation int64
	Changed    int64
	Position   int64
}

// String encodes the opaque cursor.
func (c TraceBefore) String() string {
	return encodeTraceCursor(c.Epoch, c.Generation, c.Position)
}

// String encodes the opaque cursor.
func (c TraceAfter) String() string {
	return encodeTraceCursor(c.Epoch, c.Generation, c.Changed, c.Position)
}

// Cursors decodes the cursors of a valid query. An absent cursor is nil.
func (q TraceQuery) Cursors() (*TraceBefore, *TraceAfter, error) {
	if err := q.Validate(); err != nil {
		return nil, nil, err
	}
	if q.Before != "" {
		before, err := parseTraceBefore(q.Before)
		return &before, nil, err
	}
	if q.After != "" {
		after, err := parseTraceAfter(q.After)
		return nil, &after, err
	}
	return nil, nil, nil
}

func parseTraceBefore(raw string) (TraceBefore, error) {
	parts, err := decodeTraceCursor(raw, 3)
	if err != nil {
		return TraceBefore{}, err
	}
	return TraceBefore{Epoch: parts[0], Generation: parts[1], Position: parts[2]}, nil
}

func parseTraceAfter(raw string) (TraceAfter, error) {
	parts, err := decodeTraceCursor(raw, 4)
	if err != nil {
		return TraceAfter{}, err
	}
	return TraceAfter{Epoch: parts[0], Generation: parts[1], Changed: parts[2], Position: parts[3]}, nil
}

func encodeTraceCursor(parts ...int64) string {
	text := make([]string, len(parts))
	for index, part := range parts {
		text[index] = strconv.FormatInt(part, 10)
	}
	return traceCursorPrefix + base64.RawURLEncoding.EncodeToString([]byte(strings.Join(text, ".")))
}

func decodeTraceCursor(raw string, count int) ([]int64, error) {
	encoded, ok := strings.CutPrefix(raw, traceCursorPrefix)
	if !ok {
		return nil, errTraceCursor
	}
	decoded, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return nil, errTraceCursor
	}
	text := strings.Split(string(decoded), ".")
	if len(text) != count {
		return nil, errTraceCursor
	}
	parts := make([]int64, count)
	for index, part := range text {
		value, err := strconv.ParseInt(part, 10, 64)
		if err != nil || value < 0 {
			return nil, errTraceCursor
		}
		parts[index] = value
	}
	return parts, nil
}
