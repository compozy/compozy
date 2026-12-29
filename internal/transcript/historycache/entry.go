package historycache

import (
	"container/list"
	"slices"
	"unsafe"

	"github.com/compozy/compozy/internal/transcript"
)

// Copy mutable fields without normalizing markers or redacting stored content again.
func cloneEntry(entry transcript.Entry) transcript.Entry {
	msg := &entry.Message
	msg.Metadata = slices.Clone(msg.Metadata)
	msg.SentReplies = slices.Clone(msg.SentReplies)
	msg.Parts = slices.Clone(msg.Parts)
	for i := range msg.Parts {
		p := &msg.Parts[i]
		p.Input = slices.Clone(p.Input)
		p.RawInput = slices.Clone(p.RawInput)
		p.Output = slices.Clone(p.Output)
		p.Data = slices.Clone(p.Data)
		p.ToolPresentation = cloneValue(p.ToolPresentation)
		p.Details = p.Details.Clone()
	}
	if m := cloneValue(entry.Marker); m != nil {
		m.Diagnostic = slices.Clone(m.Diagnostic)
		if m.Evidence != nil {
			m.Evidence = cloneEvidenceMap(m.Evidence)
		}
		entry.Marker = m
	}
	if patch := cloneValue(entry.PartsPatch); patch != nil {
		patch.Indexes = slices.Clone(patch.Indexes)
		entry.PartsPatch = patch
	}
	return entry
}

func cloneValue[T any](value *T) *T {
	if value == nil {
		return nil
	}
	return new(*value)
}

func cloneEvidenceMap(fields map[string]any) map[string]any {
	next := make(map[string]any, len(fields))
	for key, value := range fields {
		next[key] = cloneEvidence(value)
	}
	return next
}

func cloneEvidence(value any) any {
	switch v := value.(type) {
	case map[string]any:
		return cloneEvidenceMap(v)
	case []any:
		next := make([]any, len(v))
		for i, item := range v {
			next[i] = cloneEvidence(item)
		}
		return next
	default:
		return value
	}
}

// Charge backing arrays by capacity and include the map key, list node and completion channel.
func entryBytes(key Key, entry transcript.Entry) int64 {
	n := int(unsafe.Sizeof(item{})+unsafe.Sizeof(list.Element{})+unsafe.Sizeof(key)) + 192
	msg := entry.Message
	n += len(key.SessionID) + len(key.EntryID) + len(entry.EventType) + len(msg.ID) + len(msg.Role) + cap(msg.Metadata)
	n += sliceBytes(msg.SentReplies) + sliceBytes(msg.Parts)
	for _, r := range msg.SentReplies {
		n += len(r.WatchID) + len(r.MessageID) + len(r.SenderSessionID) + len(r.SenderWorkspaceID)
		n += len(r.SenderTitle) + len(r.TurnID) + len(r.AnswerID) + len(r.Outcome)
	}
	for i := range msg.Parts {
		p := &msg.Parts[i]
		n += len(p.CanonicalToolID) + len(p.ToolCategory) + len(p.ToolKind) + len(p.MCPServer) + len(p.MCPTool)
		n += len(p.ToolTarget) + len(p.ToolVisibility) + len(p.ToolOutcome) + len(p.ParentToolCallID)
		n += len(p.Type) + len(p.ID) + len(p.Text) + len(p.MediaType) + len(p.URL) + len(p.Filename)
		n += len(p.State) + len(p.ToolName) + len(p.ToolCallID) + len(p.Title) + len(p.ErrorText)
		n += cap(p.Input) + cap(p.RawInput) + cap(p.Output) + cap(p.Data)
		if t := p.ToolPresentation; t != nil {
			n += int(unsafe.Sizeof(*t)) + len(t.Source) + len(t.Label) + len(t.Preview)
		}
		if d := p.Details; d != nil {
			n += detailBytes(d)
		}
	}
	if m := entry.Marker; m != nil {
		n += int(unsafe.Sizeof(*m)) + len(m.Kind) + len(m.Summary) + cap(m.Diagnostic) + evidenceBytes(m.Evidence)
	}
	return int64(n)
}

func sliceBytes[T any](values []T) int {
	var element T
	return cap(values) * int(unsafe.Sizeof(element))
}

func detailBytes(d *transcript.ToolCardDetails) int {
	n := int(unsafe.Sizeof(*d)) + 5*8 + len(d.Outcome) + len(d.TerminalID) + len(d.Signal) + len(d.Error)
	n += sliceBytes(d.InputShortened) + sliceBytes(d.Files) + sliceBytes(d.Images)
	for _, s := range d.InputShortened {
		n += len(s)
	}
	for _, f := range d.Files {
		n += len(f.Path)
	}
	for _, img := range d.Images {
		n += len(img.MIME) + len(img.Digest)
	}
	if p := d.Page; p != nil {
		n += int(unsafe.Sizeof(*p)) + len(p.TabID) + len(p.Title) + len(p.URL)
		n += len(p.ArtifactID) + len(p.BrowserProfile)
	}
	return n
}

func evidenceBytes(value any) int {
	switch v := value.(type) {
	case map[string]any:
		n := 256
		for k, item := range v {
			n += 64 + len(k) + evidenceBytes(item)
		}
		return n
	case []any:
		n := sliceBytes(v)
		for _, item := range v {
			n += evidenceBytes(item)
		}
		return n
	case string:
		return 16 + len(v)
	default:
		return 16
	}
}
