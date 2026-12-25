package mobilebridge

import (
	"bufio"
	"bytes"
	"errors"
	"io"
)

const (
	maxEventSize   = maxResponseBody
	readBufferSize = 64 << 10
	defaultEvent   = "message"
)

var errEventTooLarge = errors.New("server-sent event is too large")

type sseEvent struct {
	id   string
	name string
	data []byte
}

// eventParser reads server-sent events (WHATWG HTML § 9.2) from a response body.
type eventParser struct {
	reader *bufio.Reader
}

func newEventParser(body io.Reader) *eventParser {
	return &eventParser{reader: bufio.NewReaderSize(body, readBufferSize)}
}

// next returns the next event that carries data. A block without data dispatches nothing.
func (p *eventParser) next() (sseEvent, error) {
	var event sseEvent
	var data bytes.Buffer
	hasData := false
	size := 0
	for {
		line, err := p.line()
		if err != nil {
			return sseEvent{}, err
		}
		if len(line) == 0 {
			if hasData {
				event.data = bytes.Clone(data.Bytes())
				if event.name == "" {
					event.name = defaultEvent
				}
				return event, nil
			}
			event, hasData, size = sseEvent{}, false, 0
			data.Reset()
			continue
		}
		size += len(line)
		if size > maxEventSize {
			return sseEvent{}, errEventTooLarge
		}
		field, value := splitField(line)
		switch field {
		case "data":
			if hasData {
				data.WriteByte('\n')
			}
			data.Write(value)
			hasData = true
		case "event":
			event.name = string(value)
		case "id":
			if bytes.IndexByte(value, 0) < 0 {
				event.id = string(value)
			}
		}
	}
}

// line returns one line without its terminator. It accepts LF and CRLF endings.
func (p *eventParser) line() ([]byte, error) {
	var line []byte
	for {
		chunk, err := p.reader.ReadSlice('\n')
		line = append(line, chunk...)
		if len(line) > maxEventSize {
			return nil, errEventTooLarge
		}
		switch {
		case err == nil:
			line = bytes.TrimSuffix(line[:len(line)-1], []byte{'\r'})
			return line, nil
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		default:
			return nil, err
		}
	}
}

// splitField splits "field: value". A line that starts with a colon is a comment.
func splitField(line []byte) (string, []byte) {
	if line[0] == ':' {
		return "", nil
	}
	field, value, found := bytes.Cut(line, []byte{':'})
	if !found {
		return string(line), nil
	}
	value = bytes.TrimPrefix(value, []byte{' '})
	return string(field), value
}
