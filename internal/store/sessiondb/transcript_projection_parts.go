package sessiondb

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/store/sessiondb/sqlcgen"
	"github.com/compozy/compozy/internal/transcript"
)

// Field numbers are persisted, and the header must sort before its fields.
const (
	partHeaderField = iota
	partInputField
	partRawInputField
	partOutputField
	partDataField
	partTitleField
	partErrorField
	partTextField
)

func prepareProjectionParts(
	key string, sequence int64, changes []transcript.ProjectedPartChange,
) ([]sqlcgen.UpsertTranscriptEntryPartParams, error) {
	rows := make([]sqlcgen.UpsertTranscriptEntryPartParams, 0, len(changes))
	for index := range changes {
		change := &changes[index]
		var err error
		rows, err = appendProjectionPartRows(rows, key, sequence, change)
		if err != nil {
			return nil, fmt.Errorf("store: encode transcript entry %q part %d: %w", key, change.Index, err)
		}
	}
	return rows, nil
}

func appendProjectionPartRows(
	rows []sqlcgen.UpsertTranscriptEntryPartParams, key string, sequence int64, change *transcript.ProjectedPartChange,
) ([]sqlcgen.UpsertTranscriptEntryPartParams, error) {
	add := func(field, seq int64, content string) {
		rows = append(rows, sqlcgen.UpsertTranscriptEntryPartParams{
			EntryKey: key, PartIndex: int64(change.Index), Field: field, Sequence: seq, Content: content,
			UpdatedSequence: sequence,
		})
	}
	before, part := change.Before, change.Part
	firstRow := len(rows)
	for _, value := range []struct {
		field  int64
		before json.RawMessage
		part   json.RawMessage
	}{
		{partInputField, before.Input, part.Input},
		{partRawInputField, before.RawInput, part.RawInput},
		{partOutputField, before.Output, part.Output},
		{partDataField, before.Data, part.Data},
	} {
		if bytes.Equal(value.before, value.part) {
			continue
		}
		var encoded []byte
		if len(value.part) > 0 {
			var err error
			encoded, err = jsonv2.Marshal(value.part, json.DefaultOptionsV1())
			if err != nil {
				return nil, err
			}
		}
		add(value.field, 0, string(encoded))
	}
	if before.Title != part.Title {
		add(partTitleField, 0, part.Title)
	}
	if before.ErrorText != part.ErrorText {
		add(partErrorField, 0, part.ErrorText)
	}
	full := part
	part.Input, part.RawInput, part.Output, part.Data = nil, nil, nil, nil
	part.Title, part.ErrorText = "", ""
	before.Input, before.RawInput, before.Output, before.Data = nil, nil, nil, nil
	before.Title, before.ErrorText = "", ""
	if !transcriptPartHeaderEqual(before, part) || (part.ToolCallID != "" && len(rows) > firstRow) {
		stored := projectionPartHeader{UIMessagePart: part, Card: storedToolCard(full)}
		header, err := jsonv2.Marshal(stored, json.DefaultOptionsV1())
		if err != nil {
			return nil, err
		}
		add(partHeaderField, 0, string(header))
	}
	if change.Text != "" {
		add(partTextField, sequence, change.Text)
	}
	return rows, nil
}

// transcriptPartHeaderEqual compares all fields of UIMessagePart serialized in the part header
// after Input, RawInput, Output, Data, Title, and ErrorText have been cleared.
func transcriptPartHeaderEqual(a, b transcript.UIMessagePart) bool {
	return a.ParentToolCallID == b.ParentToolCallID &&
		a.Type == b.Type &&
		a.ID == b.ID &&
		a.Text == b.Text &&
		a.MediaType == b.MediaType &&
		a.URL == b.URL &&
		a.Filename == b.Filename &&
		a.State == b.State &&
		a.ToolName == b.ToolName &&
		a.ToolCallID == b.ToolCallID &&
		a.ToolIdentity() == b.ToolIdentity() &&
		toolPresentationEqual(a.ToolPresentation, b.ToolPresentation) &&
		a.Preliminary == b.Preliminary
}

func toolPresentationEqual(a, b *transcript.ToolPresentationPart) bool {
	return a == b || a != nil && b != nil && *a == *b
}

type projectedMessage struct {
	key      string
	raw      sql.NullString
	parts    int64
	complete bool
}

func (m projectedMessage) decode(ctx context.Context, queries *sqlcgen.Queries) (transcript.UIMessage, error) {
	return m.decodeWithDetails(ctx, queries, transcript.DetailInline, 0)
}

func (m projectedMessage) decodeWithDetails(
	ctx context.Context,
	queries *sqlcgen.Queries,
	details transcript.DetailMode,
	startSequence int64,
) (transcript.UIMessage, error) {
	var message transcript.UIMessage
	if !m.raw.Valid {
		return message, fmt.Errorf("%w: missing transcript message %q", transcript.ErrProjectionCorrupt, m.key)
	}
	raw, err := hydrateMessage(ctx, queries, m.key, m.raw.String)
	if err != nil {
		return message, fmt.Errorf("store: restore transcript entry %q: %w", m.key, err)
	}
	if err := jsonv2.Unmarshal([]byte(raw), &message, json.DefaultOptionsV1()); err != nil {
		return message, fmt.Errorf("%w: decode message %q: %v", transcript.ErrProjectionCorrupt, m.key, err)
	}
	if m.parts == 0 {
		if details == transcript.DetailReference {
			projectedCards{}.apply(message.Parts, nil, startSequence)
		}
		return message, nil
	}
	rows, err := queries.ListTranscriptEntryParts(ctx, m.key)
	if err != nil {
		return message, fmt.Errorf("store: read transcript entry %q parts: %w", m.key, err)
	}
	cards, err := prepareToolReferences(rows, details)
	if err != nil {
		return message, err
	}
	if err := hydrateEntryParts(ctx, queries, rows); err != nil {
		return message, fmt.Errorf("store: restore transcript entry %q parts: %w", m.key, err)
	}
	message.Parts, err = assembleProjectionParts(rows, m.parts, m.complete)
	if err != nil {
		return message, fmt.Errorf("%w: decode message %q parts: %v", transcript.ErrProjectionCorrupt, m.key, err)
	}
	cards.apply(message.Parts, rows, startSequence)
	return message, nil
}

func assembleProjectionParts(
	rows []sqlcgen.ListTranscriptEntryPartsRow, count int64, complete bool,
) ([]transcript.UIMessagePart, error) {
	parts := make([]transcript.UIMessagePart, 0, min(int64(len(rows)), max(0, count)))
	var textStart, textBytes int
	finishPart := func(end int) {
		if len(parts) > 0 {
			part := &parts[len(parts)-1]
			part.Text = projectionText(rows[textStart:end], textBytes)
			transcript.SetProjectedStreamState(part, complete)
		}
	}
	for index, row := range rows {
		if row.Field == partHeaderField && row.PartIndex == int64(len(parts)) {
			finishPart(index)
			textStart, textBytes = index+1, 0
			var part transcript.UIMessagePart
			if err := jsonv2.Unmarshal([]byte(row.Content), &part, json.DefaultOptionsV1()); err != nil {
				return nil, err
			}
			parts = append(parts, part)
			continue
		}
		if len(parts) == 0 || row.PartIndex != int64(len(parts)-1) {
			return nil, fmt.Errorf("missing part header at index %d", row.PartIndex)
		}
		if row.Field == partTextField {
			textBytes += len(row.Content)
			continue
		}
		if err := applyProjectionPartField(&parts[len(parts)-1], row); err != nil {
			return nil, err
		}
	}
	finishPart(len(rows))
	if int64(len(parts)) != count {
		return nil, fmt.Errorf("found %d parts, expected %d", len(parts), count)
	}
	return parts, nil
}

// Size the joined text once per part. A single chunk already owns its
// string. Validate UTF-8 only after joining, since a rune may span rows.
func projectionText(fields []sqlcgen.ListTranscriptEntryPartsRow, size int) string {
	if size == 0 {
		return ""
	}
	last := fields[len(fields)-1]
	if last.Field == partTextField && len(last.Content) == size {
		return projectionString(last.Content)
	}
	var text strings.Builder
	text.Grow(size)
	for _, field := range fields {
		if field.Field == partTextField {
			text.WriteString(field.Content)
		}
	}
	return projectionString(text.String())
}

func applyProjectionPartField(
	part *transcript.UIMessagePart, row sqlcgen.ListTranscriptEntryPartsRow,
) error {
	var raw json.RawMessage
	if row.Content != "" && row.Field >= partInputField && row.Field <= partDataField {
		raw = json.RawMessage(row.Content)
		if !json.Valid(raw) {
			return fmt.Errorf("invalid JSON at part %d field %d", row.PartIndex, row.Field)
		}
	}
	switch row.Field {
	case partInputField:
		part.Input = raw
	case partRawInputField:
		part.RawInput = raw
	case partOutputField:
		part.Output = raw
	case partDataField:
		part.Data = raw
	case partTitleField:
		part.Title = projectionString(row.Content)
	case partErrorField:
		part.ErrorText = projectionString(row.Content)
	default:
		return fmt.Errorf("unexpected field %d at part %d", row.Field, row.PartIndex)
	}
	return nil
}

// The previous JSON snapshot replaced invalid UTF-8 after joining the text chunks.
func projectionString(value string) string {
	if utf8.ValidString(value) {
		return value
	}
	return string([]rune(value))
}
