package sessioncheckpoint

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
)

// Keep paths in index order so Git can reuse directory rules. Request only defined attributes.
func (c checkout) verificationPaths(
	ctx context.Context,
	names []string,
	tracked map[string]treeEntry,
	trust bool,
) (map[string]bool, error) {
	verify := make(map[string]bool)
	var input strings.Builder
	for _, name := range names {
		entry := tracked[name]
		if entry.oid == "" || entry.mode == gitlink {
			continue
		}
		if !trust {
			verify[name] = true
			continue
		}
		input.WriteString(name)
		input.WriteByte(0)
	}
	if input.Len() == 0 {
		return verify, nil
	}
	out := attributeWriter{verify: verify}
	if err := c.source.stream(
		ctx,
		strings.NewReader(input.String()),
		&out,
		"check-attr",
		"-z",
		"--stdin",
		"--all",
	); err != nil {
		return nil, err
	}
	if out.field != 0 || len(out.partial) != 0 {
		return nil, errors.New("incomplete checkpoint attributes")
	}
	return verify, nil
}

// A repository can define many unrelated attributes. Retain only one partial field across writes.
type attributeWriter struct {
	verify    map[string]bool
	partial   []byte
	field     int
	name      string
	normalize bool
}

var _ io.Writer = (*attributeWriter)(nil)

func (w *attributeWriter) Write(data []byte) (int, error) {
	size := len(data)
	for len(data) > 0 {
		end := bytes.IndexByte(data, 0)
		if end < 0 {
			w.partial = append(w.partial, data...)
			break
		}
		value := data[:end]
		if len(w.partial) > 0 {
			value = append(w.partial, value...)
			w.partial = w.partial[:0]
		}
		switch w.field {
		case 0:
			w.name = string(value)
		case 1:
			switch string(value) {
			case "text", "eol", "crlf", "ident", "filter", "working-tree-encoding":
				w.normalize = true
			default:
				w.normalize = false
			}
		case 2:
			if w.normalize && string(value) != "unset" && string(value) != "unspecified" {
				w.verify[w.name] = true
			}
		}
		w.field = (w.field + 1) % 3
		data = data[end+1:]
	}
	return size, nil
}
