package session

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/attachments"
	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

const movedTranscriptFile = "moved_transcript.json"

type movedAttachment struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Copied bool   `json:"copied"`
}

type movedTranscript struct {
	Items        []transcript.Entry `json:"items"`
	OmittedCount int                `json:"omitted_count"`
	Attachments  []movedAttachment  `json:"attachments,omitempty"`
	Generation   int64              `json:"generation"`
	ChainRoot    MoveIdentity       `json:"chain_root"`

	// Attachment ownership is needed only while exporting from this computer.
	attachmentSources map[string]string
}

func (m *Manager) readMovedTranscript(id string) (movedTranscript, error) {
	var copied movedTranscript
	id, err := normalizeStoredSessionID(id)
	if err != nil {
		return copied, err
	}
	data, err := os.ReadFile(filepath.Join(m.homePaths.SessionsDir, id, movedTranscriptFile))
	if err != nil {
		return copied, err
	}
	err = json.Unmarshal(data, &copied)
	return copied, err
}

func (copied movedTranscript) page(query transcript.PageQuery) (transcript.Page, error) {
	query, err := query.Normalize()
	if err != nil {
		return transcript.Page{}, err
	}
	end := len(copied.Items)
	if query.ThroughSequence != nil {
		end = min(end, int(min(*query.ThroughSequence, int64(end))))
	}
	maxSequence := int64(end)
	if query.BeforeSequence > 0 {
		end = min(end, int(min(query.BeforeSequence-1, int64(end))))
	}
	start := max(0, end-query.Limit)
	result := transcript.Page{
		Entries: transcript.CloneEntries(copied.Items[start:end]), MaxSequence: maxSequence,
		Generation: copied.Generation, HasOlder: start > 0,
	}
	if result.HasOlder {
		result.NextBeforeSequence = int64(start + 1)
	}
	if query.MetadataOnly {
		for i := range result.Entries {
			result.Entries[i].Message.Parts = nil
		}
	}
	return result, nil
}

func (s *MoveService) exportMoveTranscript(ctx context.Context, row *store.SessionMove) ([]MovePart, error) {
	copied, err := s.collectMoveTranscript(ctx, row)
	if err != nil {
		return nil, err
	}
	path := s.moveDirectory(row)
	data, err := fitMovedTranscript(&copied, s.options.MaxTranscriptBytes)
	if err != nil {
		return nil, err
	}
	parts, err := s.copyMoveAttachments(ctx, row, &copied, s.options.MaxTranscriptBytes-int64(len(data)))
	if err != nil {
		return nil, err
	}
	data, err = json.Marshal(copied)
	if err != nil {
		return nil, err
	}
	if err := fileutil.AtomicWriteFile(filepath.Join(path, "transcript"), data, 0o600); err != nil {
		return nil, err
	}
	part := describeMovePart("transcript", data)
	part.Items, part.OmittedCount = len(copied.Items), copied.OmittedCount
	return append([]MovePart{part}, parts...), nil
}

func (s *MoveService) collectMoveTranscript(ctx context.Context, row *store.SessionMove) (movedTranscript, error) {
	result := movedTranscript{Generation: row.Generation, ChainRoot: MoveIdentity{
		MoveComputer: MoveComputer{ComputerID: row.ChainRootComputerID}, SessionID: row.ChainRootSessionID,
	}}
	meta, err := s.manager.readMetaWithContext(ctx, row.SessionID)
	if err != nil {
		return result, err
	}
	_, err = s.prependMoveTranscriptPages(
		&result,
		row.SessionID,
		func(query transcript.PageQuery) (transcript.Page, error) {
			return s.manager.TranscriptPage(ctx, row.SessionID, query)
		},
	)
	if err != nil {
		return result, err
	}
	if meta.Lineage != nil && meta.Lineage.Kind == store.LineageKindMove {
		previous, err := s.manager.readMovedTranscript(row.SessionID)
		if err != nil {
			return result, err
		}
		result.Items = append(previous.Items, result.Items...)
		result.OmittedCount += previous.OmittedCount
		return result, nil
	}
	err = s.prependInheritedMoveTranscript(ctx, &result, &meta)
	return result, err
}

// Read each range newest-first while retaining only entries that fit the copy budget.
func (s *MoveService) prependMoveTranscriptPages(
	copied *movedTranscript, ownerID string, readPage func(transcript.PageQuery) (transcript.Page, error),
) (bool, error) {
	for before := int64(0); ; {
		page, err := readPage(transcript.PageQuery{BeforeSequence: before})
		if err != nil {
			return before != 0, err
		}
		pageAttachments := listMovedAttachments(page.Entries)
		copied.Items = append(page.Entries, copied.Items...)
		if _, err := fitMovedTranscript(copied, s.options.MaxTranscriptBytes); err != nil {
			return true, err
		}
		copied.rememberMoveAttachmentSources(pageAttachments, ownerID)
		if !page.HasOlder {
			return true, nil
		}
		before = page.NextBeforeSequence
	}
}

func (copied *movedTranscript) rememberMoveAttachmentSources(page []movedAttachment, ownerID string) {
	if len(page) == 0 && len(copied.attachmentSources) == 0 {
		return
	}
	if copied.attachmentSources == nil {
		copied.attachmentSources = make(map[string]string)
	}
	for _, attachment := range page {
		if copied.attachmentSources[attachment.ID] == "" {
			copied.attachmentSources[attachment.ID] = ownerID
		}
	}
	retained := make(map[string]string, len(copied.Attachments))
	for _, attachment := range copied.Attachments {
		retained[attachment.ID] = copied.attachmentSources[attachment.ID]
	}
	copied.attachmentSources = retained
}

func fitMovedTranscript(copied *movedTranscript, capBytes int64) ([]byte, error) {
	data, err := copied.encode()
	if err != nil || int64(len(data)) <= capBytes {
		return data, err
	}
	items := copied.Items
	first := slices.IndexFunc(
		items,
		func(e transcript.Entry) bool { return e.Message.Role == string(transcript.RoleUser) },
	)
	if first >= 0 {
		_, pinned, err := copied.encodeSuffix(len(items), first)
		if err != nil {
			return nil, err
		}
		if int64(len(pinned)) > capBytes {
			first = -1
		}
	}
	start := len(items)
	for available := capBytes; start > 0 && available > 0; {
		entry := items[start-1]
		// Use the shortest possible sequence numbers for a lower bound on encoded size.
		entry.Sequence, entry.StartSequence = 1, 1
		item, err := json.Marshal(entry)
		if err != nil {
			return nil, err
		}
		available -= int64(len(item) + 1)
		if available >= 0 {
			start--
		}
	}
	for ; start <= len(items); start++ {
		candidate, data, err := copied.encodeSuffix(start, first)
		if err != nil {
			return nil, err
		}
		if int64(len(data)) <= capBytes {
			*copied = candidate
			return data, nil
		}
	}
	return nil, moveError("move_bundle_too_large")
}

func (copied movedTranscript) encodeSuffix(start, first int) (movedTranscript, []byte, error) {
	count := len(copied.Items)
	if first >= 0 && first < start {
		copied.Items = append([]transcript.Entry{copied.Items[first]}, copied.Items[start:]...)
	} else {
		copied.Items = slices.Clone(copied.Items[start:])
	}
	copied.OmittedCount += count - len(copied.Items)
	data, err := copied.encode()
	return copied, data, err
}

func (copied *movedTranscript) encode() ([]byte, error) {
	for i := range copied.Items {
		copied.Items[i].Sequence, copied.Items[i].StartSequence = int64(i+1), int64(i+1)
	}
	copied.Attachments = listMovedAttachments(copied.Items)
	return json.Marshal(copied)
}

func listMovedAttachments(items []transcript.Entry) []movedAttachment {
	seen := make(map[string]bool)
	var found []movedAttachment
	for _, item := range items {
		for _, part := range item.Message.Parts {
			id, err := attachments.ParseAttachmentURI(part.URL)
			if err == nil && !seen[id] {
				found = append(found, movedAttachment{ID: id, Name: part.Filename})
				seen[id] = true
			}
		}
	}
	return found
}

func (s *MoveService) copyMoveAttachments(
	ctx context.Context,
	row *store.SessionMove,
	copied *movedTranscript,
	remaining int64,
) ([]MovePart, error) {
	var parts []MovePart
	if s.env.Attachments == nil || len(copied.Attachments) == 0 {
		return parts, nil
	}
	dir := filepath.Join(s.moveDirectory(row), "attachment")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	for i := range copied.Attachments {
		item := &copied.Attachments[i]
		ownerID := copied.attachmentSources[item.ID]
		if ownerID == "" {
			ownerID = row.SessionID
		}
		ref, err := s.env.Attachments.Stat(ctx, row.WorkspaceID, ownerID, item.ID)
		if errors.Is(err, attachments.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if ref.Bytes > remaining {
			continue
		}
		file, _, err := s.env.Attachments.Open(ctx, row.WorkspaceID, ownerID, item.ID)
		if errors.Is(err, attachments.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		data, readErr := io.ReadAll(io.LimitReader(file, ref.Bytes+1))
		if err := errors.Join(readErr, file.Close()); err != nil {
			return nil, err
		}
		part := describeMovePart("attachment/"+item.ID, data)
		if part.Bytes != ref.Bytes || part.SHA256 != ref.SHA256 {
			return nil, ErrMoveConflict
		}
		if err := fileutil.AtomicWriteFile(filepath.Join(dir, item.ID), data, 0o600); err != nil {
			return nil, err
		}
		item.Copied = true
		part.FileName = item.Name
		remaining -= part.Bytes
		parts = append(parts, part)
	}
	return parts, nil
}

func describeMovePart(name string, data []byte) MovePart {
	sum := sha256.Sum256(data)
	return MovePart{Name: name, Bytes: int64(len(data)), SHA256: hex.EncodeToString(sum[:])}
}

func (m *Manager) importMoveReplay(
	copied movedTranscript,
	manifest *MoveManifest,
	budget replayBudget,
) (*store.SessionImportedContext, error) {
	messages := make([]transcript.Message, 0, len(copied.Items))
	for _, entry := range copied.Items {
		var content strings.Builder
		for _, part := range entry.Message.Parts {
			switch {
			case part.Type == "text":
				content.WriteString(part.Text)
			case part.ToolName != "":
				content.WriteString("\nTool: " + part.ToolName + "\n" + string(part.Output))
			}
		}
		if content.Len() != 0 {
			messages = append(messages, transcript.Message{
				ID: entry.Message.ID, Role: transcript.Role(entry.Message.Role), Content: content.String(),
			})
		}
	}
	bounded, stats := boundReplay(messages, budget)
	data, err := json.Marshal(bounded)
	if err != nil {
		return nil, err
	}
	return &store.SessionImportedContext{
		Kind: store.LineageKindMove, SourceSessionID: manifest.Source.SessionID,
		SourceComputerName: manifest.Source.Name, OriginAgentName: manifest.Session.AgentName,
		MessagesJSON: string(data), Bytes: len(data), MessageCount: stats.MessageCount,
		Truncated: stats.Truncated, OmittedCount: stats.OmittedCount,
		SourceGeneration: manifest.Generation, SourceEpoch: 1, CreatedAt: m.now().UTC().Truncate(time.Nanosecond),
	}, nil
}
