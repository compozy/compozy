package mcp

import (
	"encoding/json"

	"github.com/compozy/compozy/internal/tools"
)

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
	var (
		rawTotal     int
		strTotal     int
		toolsetTotal int
		reasonTotal  int
		presTotal    int
		metaTotal    int
	)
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

	out := make([]tools.ToolView, len(src))
	copy(out, src)

	var rawSlab []byte
	if rawTotal > 0 {
		rawSlab = make([]byte, rawTotal)
	}
	var strSlab []string
	if strTotal > 0 {
		strSlab = make([]string, strTotal)
	}
	var toolsetSlab []tools.ToolsetID
	if toolsetTotal > 0 {
		toolsetSlab = make([]tools.ToolsetID, toolsetTotal)
	}
	var reasonSlab []tools.ReasonCode
	if reasonTotal > 0 {
		reasonSlab = make([]tools.ReasonCode, reasonTotal)
	}
	var presSlab []tools.ToolPresentation
	if presTotal > 0 {
		presSlab = make([]tools.ToolPresentation, presTotal)
	}
	var metaSlab []tools.ToolExecutionMetadata
	if metaTotal > 0 {
		metaSlab = make([]tools.ToolExecutionMetadata, metaTotal)
	}

	rawOff, strOff, toolsetOff, reasonOff, presOff, metaOff := 0, 0, 0, 0, 0, 0
	for i := range out {
		s := &src[i]
		dst := &out[i]

		if caps := s.Descriptor.Backend.RequiresCapabilities; caps == nil {
			dst.Descriptor.Backend.RequiresCapabilities = nil
		} else if len(caps) == 0 {
			dst.Descriptor.Backend.RequiresCapabilities = []string{}
		} else {
			n := copy(strSlab[strOff:], caps)
			dst.Descriptor.Backend.RequiresCapabilities = strSlab[strOff : strOff+n : strOff+n]
			strOff += n
		}

		if p := s.Descriptor.ToolPresentation; p != nil {
			presSlab[presOff] = *p
			dst.Descriptor.ToolPresentation = &presSlab[presOff]
			presOff++
		}

		if m := s.Descriptor.ToolExecutionMetadata; m != nil {
			clonedMeta := *m
			clonedMeta.OutputViews = tools.CloneResultViews(m.OutputViews)
			metaSlab[metaOff] = clonedMeta
			dst.Descriptor.ToolExecutionMetadata = &metaSlab[metaOff]
			metaOff++
		}

		if len(s.Descriptor.InputSchema) == 0 {
			dst.Descriptor.InputSchema = nil
		} else {
			n := copy(rawSlab[rawOff:], s.Descriptor.InputSchema)
			dst.Descriptor.InputSchema = json.RawMessage(rawSlab[rawOff : rawOff+n : rawOff+n])
			rawOff += n
		}

		if len(s.Descriptor.OutputSchema) == 0 {
			dst.Descriptor.OutputSchema = nil
		} else {
			n := copy(rawSlab[rawOff:], s.Descriptor.OutputSchema)
			dst.Descriptor.OutputSchema = json.RawMessage(rawSlab[rawOff : rawOff+n : rawOff+n])
			rawOff += n
		}

		if len(s.Descriptor.Toolsets) == 0 {
			dst.Descriptor.Toolsets = nil
		} else {
			n := copy(toolsetSlab[toolsetOff:], s.Descriptor.Toolsets)
			dst.Descriptor.Toolsets = toolsetSlab[toolsetOff : toolsetOff+n : toolsetOff+n]
			toolsetOff += n
		}

		if len(s.Descriptor.Tags) == 0 {
			dst.Descriptor.Tags = nil
		} else {
			n := copy(strSlab[strOff:], s.Descriptor.Tags)
			dst.Descriptor.Tags = strSlab[strOff : strOff+n : strOff+n]
			strOff += n
		}

		if len(s.Descriptor.SearchHints) == 0 {
			dst.Descriptor.SearchHints = nil
		} else {
			n := copy(strSlab[strOff:], s.Descriptor.SearchHints)
			dst.Descriptor.SearchHints = strSlab[strOff : strOff+n : strOff+n]
			strOff += n
		}

		if len(s.Availability.ReasonCodes) == 0 {
			dst.Availability.ReasonCodes = nil
		} else {
			n := copy(reasonSlab[reasonOff:], s.Availability.ReasonCodes)
			dst.Availability.ReasonCodes = reasonSlab[reasonOff : reasonOff+n : reasonOff+n]
			reasonOff += n
		}

		if len(s.Decision.ReasonCodes) == 0 {
			dst.Decision.ReasonCodes = nil
		} else {
			n := copy(reasonSlab[reasonOff:], s.Decision.ReasonCodes)
			dst.Decision.ReasonCodes = reasonSlab[reasonOff : reasonOff+n : reasonOff+n]
			reasonOff += n
		}
	}
	return out
}
