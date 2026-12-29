package mcp

import (
	"encoding/json"
	"slices"

	"github.com/compozy/compozy/internal/tools"
)

type toolViewCloneSlabs struct {
	raw        []byte
	rawOff     int
	strs       []string
	strOff     int
	toolsets   []tools.ToolsetID
	toolsetOff int
	reasons    []tools.ReasonCode
	reasonOff  int
	pres       []tools.ToolPresentation
	presOff    int
	meta       []tools.ToolExecutionMetadata
	metaOff    int
}

func newToolViewCloneSlabs(src []tools.ToolView) toolViewCloneSlabs {
	var rawTotal, strTotal, toolsetTotal, reasonTotal, presTotal, metaTotal int
	for i := range src {
		d := &src[i].Descriptor
		rawTotal += len(d.InputSchema) + len(d.OutputSchema)
		strTotal += len(d.Backend.RequiresCapabilities) + len(d.Tags) + len(d.SearchHints)
		toolsetTotal += len(d.Toolsets)
		reasonTotal += len(src[i].Availability.ReasonCodes) + len(src[i].Decision.ReasonCodes)
		if d.ToolPresentation != nil {
			presTotal++
		}
		if d.ToolExecutionMetadata != nil {
			metaTotal++
		}
	}
	var slabs toolViewCloneSlabs
	if rawTotal > 0 {
		slabs.raw = make([]byte, rawTotal)
	}
	if strTotal > 0 {
		slabs.strs = make([]string, strTotal)
	}
	if toolsetTotal > 0 {
		slabs.toolsets = make([]tools.ToolsetID, toolsetTotal)
	}
	if reasonTotal > 0 {
		slabs.reasons = make([]tools.ReasonCode, reasonTotal)
	}
	if presTotal > 0 {
		slabs.pres = make([]tools.ToolPresentation, presTotal)
	}
	if metaTotal > 0 {
		slabs.meta = make([]tools.ToolExecutionMetadata, metaTotal)
	}
	return slabs
}

func (s *toolViewCloneSlabs) cloneRaw(src json.RawMessage) json.RawMessage {
	if len(src) == 0 {
		return nil
	}
	n := copy(s.raw[s.rawOff:], src)
	out := json.RawMessage(s.raw[s.rawOff : s.rawOff+n : s.rawOff+n])
	s.rawOff += n
	return out
}

func (s *toolViewCloneSlabs) cloneStringsDropEmpty(src []string) []string {
	if len(src) == 0 {
		return nil
	}
	n := copy(s.strs[s.strOff:], src)
	out := s.strs[s.strOff : s.strOff+n : s.strOff+n]
	s.strOff += n
	return out
}

func (s *toolViewCloneSlabs) cloneStringsPreserveEmpty(src []string) []string {
	if src == nil {
		return nil
	}
	if len(src) == 0 {
		return []string{}
	}
	return s.cloneStringsDropEmpty(src)
}

func (s *toolViewCloneSlabs) cloneToolsets(src []tools.ToolsetID) []tools.ToolsetID {
	if len(src) == 0 {
		return nil
	}
	n := copy(s.toolsets[s.toolsetOff:], src)
	out := s.toolsets[s.toolsetOff : s.toolsetOff+n : s.toolsetOff+n]
	s.toolsetOff += n
	return out
}

func (s *toolViewCloneSlabs) cloneReasons(src []tools.ReasonCode) []tools.ReasonCode {
	if len(src) == 0 {
		return nil
	}
	n := copy(s.reasons[s.reasonOff:], src)
	out := s.reasons[s.reasonOff : s.reasonOff+n : s.reasonOff+n]
	s.reasonOff += n
	return out
}

func (s *toolViewCloneSlabs) clonePresentation(src *tools.ToolPresentation) *tools.ToolPresentation {
	if src == nil {
		return nil
	}
	s.pres[s.presOff] = *src
	out := &s.pres[s.presOff]
	s.presOff++
	return out
}

func (s *toolViewCloneSlabs) cloneExecutionMetadata(src *tools.ToolExecutionMetadata) *tools.ToolExecutionMetadata {
	if src == nil {
		return nil
	}
	cloned := *src
	cloned.OutputViews = tools.CloneResultViews(src.OutputViews)
	s.meta[s.metaOff] = cloned
	out := &s.meta[s.metaOff]
	s.metaOff++
	return out
}

// cloneToolViews isolates every mutable descriptor, availability, and decision field while preserving nil input.
// Variable-sized slices and nested pointers are packed into contiguous slabs with capped capacities so callers
// receive fully independent storage with O(1) allocations instead of O(len(src)) heap objects.
func cloneToolViews(src []tools.ToolView) []tools.ToolView {
	if src == nil {
		return nil
	}
	if len(src) == 0 {
		return []tools.ToolView{}
	}
	slabs := newToolViewCloneSlabs(src)
	out := make([]tools.ToolView, len(src))
	copy(out, src)
	for i := range out {
		dst := &out[i]
		dst.Descriptor.Backend.RequiresCapabilities = slabs.cloneStringsPreserveEmpty(
			dst.Descriptor.Backend.RequiresCapabilities,
		)
		dst.Descriptor.ToolPresentation = slabs.clonePresentation(dst.Descriptor.ToolPresentation)
		dst.Descriptor.ToolExecutionMetadata = slabs.cloneExecutionMetadata(dst.Descriptor.ToolExecutionMetadata)
		dst.Descriptor.InputSchema = slabs.cloneRaw(dst.Descriptor.InputSchema)
		dst.Descriptor.OutputSchema = slabs.cloneRaw(dst.Descriptor.OutputSchema)
		dst.Descriptor.Editable = slices.Clone(dst.Descriptor.Editable)
		dst.Descriptor.Toolsets = slabs.cloneToolsets(dst.Descriptor.Toolsets)
		dst.Descriptor.Tags = slabs.cloneStringsDropEmpty(dst.Descriptor.Tags)
		dst.Descriptor.SearchHints = slabs.cloneStringsDropEmpty(dst.Descriptor.SearchHints)
		dst.Availability.ReasonCodes = slabs.cloneReasons(dst.Availability.ReasonCodes)
		dst.Decision.ReasonCodes = slabs.cloneReasons(dst.Decision.ReasonCodes)
	}
	return out
}
