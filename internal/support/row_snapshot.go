package support

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/redact"
)

const (
	rowSnapshotIndent    = "    "
	rowSnapshotSeparator = ",\n" + rowSnapshotIndent
)

// RowSnapshot is a list source. A byte cap keeps its first rows, and the artifact records how many it has.
type RowSnapshot struct {
	key   string
	total int
	rows  []any
}

// NewRowSnapshot stores the rows below key, most useful row first. The total also counts the rows that
// the source left out.
func NewRowSnapshot[T any](key string, total int, rows []T) RowSnapshot {
	snapshot := RowSnapshot{key: key, total: total, rows: make([]any, len(rows))}
	for i := range rows {
		snapshot.rows[i] = rows[i]
	}
	return snapshot
}

func (w *bundleArchiveWriter) addRows(
	ctx context.Context,
	path string,
	snapshot RowSnapshot,
	maxBytes int64,
	manifest *Manifest,
) error {
	budget := maxBytes - int64(len(snapshot.document(snapshot.total, nil)))
	remaining := budget
	included := 0
	var body []byte
	for _, row := range snapshot.rows {
		if err := buildContextError(ctx); err != nil {
			return err
		}
		encoded, err := encodeRedactedRow(row)
		if err != nil {
			return fmt.Errorf("support: marshal %s: %w", path, err)
		}
		size := int64(len(rowSnapshotSeparator) + len(encoded))
		if size > budget {
			// No budget fits this row, and it must not hide the rows after it.
			continue
		}
		if size > remaining {
			break
		}
		remaining -= size
		if included > 0 {
			body = append(body, rowSnapshotSeparator...)
		}
		body = append(body, encoded...)
		included++
	}
	return w.addBytes(
		path, snapshot.document(included, body), included < snapshot.total, redactionVersion, manifest,
	)
}

func (s RowSnapshot) document(included int, body []byte) []byte {
	return fmt.Appendf(nil, "{\n  \"total\": %d,\n  \"included\": %d,\n  %q: [\n%s%s\n  ]\n}\n",
		s.total, included, s.key, rowSnapshotIndent, body)
}

// encodeRedactedRow redacts a row by field first, so the text pass finds no secret that ends at a JSON quote.
// The text pass covers the fields that the first pass keeps as identifiers.
func encodeRedactedRow(row any) ([]byte, error) {
	raw, err := json.Marshal(row)
	if err != nil {
		return nil, err
	}
	encoded, err := json.MarshalIndent(redact.ProcessEngine().RedactJSONEverywhere(raw), rowSnapshotIndent, "  ")
	if err != nil {
		return nil, err
	}
	text := diagnostics.Redact(string(encoded))
	if json.Valid([]byte(text)) {
		return []byte(text), nil
	}
	return json.Marshal(text)
}
