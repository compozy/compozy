package sessioncheckpoint

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"
)

// Keep paths in index order so Git can reuse directory rules. Request only defined attributes.
func (c checkout) verificationPaths(ctx context.Context, tracked []byte) (*attributeWriter, error) {
	out := &attributeWriter{verify: make(map[string]bool), lfs: make(map[string]bool)}
	var input strings.Builder
	for record := range bytes.SplitSeq(tracked, []byte{0}) {
		meta, name, ok := bytes.Cut(record, []byte{'\t'})
		if !ok || !bytes.HasPrefix(meta, []byte("H ")) || bytes.HasPrefix(meta, []byte("H 160000 ")) {
			continue
		}
		input.Write(name)
		input.WriteByte(0)
	}
	if input.Len() == 0 {
		return out, nil
	}
	if err := c.source.stream(
		ctx,
		strings.NewReader(input.String()),
		out,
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
	return out, nil
}

// A repository can define many unrelated attributes. Retain only one partial field across writes.
type attributeWriter struct {
	verify, lfs       map[string]bool
	partial           []byte
	field             int
	name              string
	normalize, filter bool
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
			w.filter = string(value) == "filter"
			switch string(value) {
			case "text", "eol", "crlf", "ident", "filter", "working-tree-encoding":
				w.normalize = true
			default:
				w.normalize = false
			}
		case 2:
			if w.filter && string(value) == "lfs" {
				w.lfs[w.name] = true
			}
			if w.normalize && string(value) != "unset" && string(value) != "unspecified" {
				w.verify[w.name] = true
			}
		}
		w.field = (w.field + 1) % 3
		data = data[end+1:]
	}
	return size, nil
}

// Bound the raw bytes that verification must read before it can reuse a clean index entry.
const cleanLFSBudget = 256 << 20

func (files inventory) exceedsLFSBudget(
	ctx context.Context, root *os.Root, names []string, lfs map[string]bool, remaining int64,
) (bool, error) {
	if len(lfs) == 0 {
		return false, nil
	}
	if remaining <= 0 {
		remaining = cleanLFSBudget
	}
	for _, name := range names {
		if !lfs[name] || files.entries[name].oid == "" {
			continue
		}
		if err := ctx.Err(); err != nil {
			return false, err
		}
		local, err := localPath(name)
		if err != nil {
			return false, err
		}
		info, err := root.Lstat(local)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return false, err
		}
		if info.Size() > remaining {
			return true, nil
		}
		remaining -= info.Size()
	}
	return false, nil
}
