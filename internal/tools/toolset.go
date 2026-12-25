package tools

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Toolset groups exact tools, patterns, and nested toolsets.
type Toolset struct {
	ID       ToolsetID   `json:"id"`
	Tools    []string    `json:"tools,omitempty"`
	Toolsets []ToolsetID `json:"toolsets,omitempty"`
}

// ToolsetView is a named toolset plus its current expansion diagnostics.
type ToolsetView struct {
	Toolset       Toolset      `json:"toolset"`
	ExpandedTools []ToolID     `json:"expanded_tools,omitempty"`
	ReasonCodes   []ReasonCode `json:"reason_codes,omitempty"`
}

type compiledToolset struct {
	patterns []ToolPattern
	nested   []ToolsetID
}

// ToolsetCatalog expands named toolsets into concrete ToolID atoms.
type ToolsetCatalog struct {
	sets     map[ToolsetID]Toolset
	compiled map[ToolsetID]compiledToolset
	ids      []ToolsetID
}

// NewToolsetCatalog validates and indexes toolsets by ID.
func NewToolsetCatalog(toolsets ...Toolset) (ToolsetCatalog, error) {
	sets := make(map[ToolsetID]Toolset, len(toolsets))
	compiled := make(map[ToolsetID]compiledToolset, len(toolsets))
	ids := make([]ToolsetID, 0, len(toolsets))
	for i, toolset := range toolsets {
		if err := toolset.Validate(); err != nil {
			return ToolsetCatalog{}, wrapField(err, fmt.Sprintf("toolsets[%d]", i))
		}
		if _, ok := sets[toolset.ID]; ok {
			return ToolsetCatalog{}, NewValidationError(
				"toolsets",
				ReasonToolsetUnknown,
				fmt.Sprintf("duplicate toolset %q", toolset.ID),
			)
		}
		cloned := cloneToolset(toolset)
		sets[toolset.ID] = cloned
		patterns := make([]ToolPattern, len(cloned.Tools))
		for j, raw := range cloned.Tools {
			pattern, err := ParseToolPattern(raw)
			if err != nil {
				return ToolsetCatalog{}, wrapField(err, fmt.Sprintf("toolsets[%d].tools[%d]", i, j))
			}
			patterns[j] = pattern
		}
		nested := append([]ToolsetID(nil), cloned.Toolsets...)
		slices.Sort(nested)
		compiled[toolset.ID] = compiledToolset{patterns: patterns, nested: nested}
		ids = append(ids, toolset.ID)
	}
	slices.Sort(ids)
	return ToolsetCatalog{sets: sets, compiled: compiled, ids: ids}, nil
}

// Validate ensures the toolset is syntactically expandable.
func (t Toolset) Validate() error {
	if err := t.ID.Validate(); err != nil {
		return err
	}
	for i, raw := range t.Tools {
		if _, err := ParseToolPattern(raw); err != nil {
			return wrapField(err, fmt.Sprintf("tools[%d]", i))
		}
	}
	for i, id := range t.Toolsets {
		if err := id.Validate(); err != nil {
			return wrapField(err, fmt.Sprintf("toolsets[%d]", i))
		}
	}
	return nil
}

// IDs returns the known toolset IDs in deterministic order.
func (c ToolsetCatalog) IDs() []ToolsetID {
	return append([]ToolsetID(nil), c.ids...)
}

// List returns all known toolsets in deterministic order.
func (c ToolsetCatalog) List() []Toolset {
	toolsets := make([]Toolset, 0, len(c.ids))
	for _, id := range c.ids {
		toolsets = append(toolsets, cloneToolset(c.sets[id]))
	}
	return toolsets
}

// Get returns one known toolset definition.
func (c ToolsetCatalog) Get(id ToolsetID) (Toolset, bool) {
	toolset, ok := c.sets[id]
	if !ok {
		return Toolset{}, false
	}
	return cloneToolset(toolset), true
}

// Contains reports whether any selected toolset grants the concrete tool ID.
func (c ToolsetCatalog) Contains(id ToolID, toolsetIDs []ToolsetID) (bool, error) {
	if err := id.Validate(); err != nil {
		return false, err
	}
	selected := append([]ToolsetID(nil), toolsetIDs...)
	slices.Sort(selected)
	for _, toolsetID := range selected {
		contains, err := c.contains(toolsetID, id, nil, make(map[ToolsetID]struct{}))
		if err != nil {
			return false, err
		}
		if contains {
			return true, nil
		}
	}
	return false, nil
}

// Expand resolves one toolset into concrete ToolID atoms.
func (c ToolsetCatalog) Expand(id ToolsetID, universe []ToolID) ([]ToolID, error) {
	if err := id.Validate(); err != nil {
		return nil, err
	}
	return c.expandNormalized(id, normalizeToolUniverse(universe))
}

func (c ToolsetCatalog) expandNormalized(id ToolsetID, known []ToolID) ([]ToolID, error) {
	if precompiled, ok := c.compiled[id]; ok && len(precompiled.nested) == 0 && len(precompiled.patterns) == 1 {
		return matchSinglePatternSlice(precompiled.patterns[0], known)
	}
	collector := make(map[ToolID]struct{})
	if err := c.expand(id, known, collector, nil, make(map[ToolsetID]struct{})); err != nil {
		return nil, err
	}
	return sortedToolIDsFromSet(collector), nil
}

func matchSinglePatternSlice(pattern ToolPattern, universe []ToolID) ([]ToolID, error) {
	if id, exact := pattern.exactID(); exact {
		if _, found := slices.BinarySearch(universe, id); found {
			return []ToolID{id}, nil
		}
		if isRetiredPolicyTool(id) {
			return []ToolID{}, nil
		}
		return nil, NewValidationError("tool", ReasonToolUnknown, fmt.Sprintf("unknown tool %q", id))
	}
	start, _ := slices.BinarySearch(universe, ToolID(pattern.prefix))
	end := start
	for end < len(universe) && strings.HasPrefix(string(universe[end]), pattern.prefix) {
		end++
	}
	out := make([]ToolID, 0, end-start)
	for _, id := range universe[start:end] {
		if pattern.matchValidated(id) {
			out = append(out, id)
		}
	}
	if len(out) == 0 {
		return nil, NewValidationError(
			"tool_pattern",
			ReasonToolUnknown,
			fmt.Sprintf("pattern %q matched no tools", pattern),
		)
	}
	return out, nil
}

// ExpandPatterns resolves patterns and toolsets into concrete ToolID atoms.
func (c ToolsetCatalog) ExpandPatterns(
	patterns []ToolPattern,
	toolsetIDs []ToolsetID,
	universe []ToolID,
) ([]ToolID, error) {
	return c.expandPatternsNormalized(patterns, toolsetIDs, normalizeToolUniverse(universe))
}

func (c ToolsetCatalog) expandPatternsNormalized(
	patterns []ToolPattern,
	toolsetIDs []ToolsetID,
	known []ToolID,
) ([]ToolID, error) {
	collector := make(map[ToolID]struct{})
	for _, pattern := range patterns {
		if err := collectPatternMatches(pattern, known, collector); err != nil {
			return nil, err
		}
	}
	for _, id := range toolsetIDs {
		if err := c.expand(id, known, collector, nil, make(map[ToolsetID]struct{})); err != nil {
			return nil, err
		}
	}
	return sortedToolIDsFromSet(collector), nil
}

func (c ToolsetCatalog) expand(
	id ToolsetID,
	universe []ToolID,
	collector map[ToolID]struct{},
	path []ToolsetID,
	visiting map[ToolsetID]struct{},
) error {
	toolset, ok := c.sets[id]
	if !ok {
		if isRetiredPolicyToolset(id) {
			return nil
		}
		return NewValidationError("toolset", ReasonToolsetUnknown, fmt.Sprintf("unknown toolset %q", id))
	}
	if _, ok := visiting[id]; ok {
		cycle := append(append([]ToolsetID(nil), path...), id)
		return NewValidationError("toolset", ReasonToolsetCycle, "toolset cycle: "+formatToolsetPath(cycle))
	}

	visiting[id] = struct{}{}
	defer delete(visiting, id)

	if precompiled, ok := c.compiled[id]; ok {
		for _, pattern := range precompiled.patterns {
			if err := collectPatternMatches(pattern, universe, collector); err != nil {
				return err
			}
		}
		if len(precompiled.nested) > 0 {
			nextPath := append(append([]ToolsetID(nil), path...), id)
			for _, nestedID := range precompiled.nested {
				if err := c.expand(nestedID, universe, collector, nextPath, visiting); err != nil {
					return err
				}
			}
		}
		return nil
	}

	for _, raw := range toolset.Tools {
		pattern, err := ParseToolPattern(raw)
		if err != nil {
			return err
		}
		if err := collectPatternMatches(pattern, universe, collector); err != nil {
			return err
		}
	}
	nextPath := append(append([]ToolsetID(nil), path...), id)
	nested := append([]ToolsetID(nil), toolset.Toolsets...)
	slices.Sort(nested)
	for _, nestedID := range nested {
		if err := c.expand(nestedID, universe, collector, nextPath, visiting); err != nil {
			return err
		}
	}
	return nil
}

func (c ToolsetCatalog) contains(
	toolsetID ToolsetID,
	toolID ToolID,
	path []ToolsetID,
	visiting map[ToolsetID]struct{},
) (bool, error) {
	toolset, ok := c.sets[toolsetID]
	if !ok {
		if isRetiredPolicyToolset(toolsetID) {
			return false, nil
		}
		return false, NewValidationError(
			"toolset",
			ReasonToolsetUnknown,
			fmt.Sprintf("unknown toolset %q", toolsetID),
		)
	}
	if _, ok := visiting[toolsetID]; ok {
		cycle := append(append([]ToolsetID(nil), path...), toolsetID)
		return false, NewValidationError(
			"toolset",
			ReasonToolsetCycle,
			"toolset cycle: "+formatToolsetPath(cycle),
		)
	}

	visiting[toolsetID] = struct{}{}
	defer delete(visiting, toolsetID)

	matched := false
	for _, raw := range toolset.Tools {
		pattern, err := ParseToolPattern(raw)
		if err != nil {
			return false, err
		}
		matched = matched || pattern.Match(toolID)
	}
	nextPath := append(append([]ToolsetID(nil), path...), toolsetID)
	nested := append([]ToolsetID(nil), toolset.Toolsets...)
	slices.Sort(nested)
	for _, nestedID := range nested {
		contains, err := c.contains(nestedID, toolID, nextPath, visiting)
		if err != nil {
			return false, err
		}
		matched = matched || contains
	}
	return matched, nil
}

func collectOptionalWildcardMatches(pattern ToolPattern, universe []ToolID, collector map[ToolID]struct{}) {
	start, _ := slices.BinarySearch(universe, ToolID(pattern.prefix))
	for i := start; i < len(universe); i++ {
		id := universe[i]
		if !strings.HasPrefix(string(id), pattern.prefix) {
			break
		}
		if pattern.matchValidated(id) {
			collector[id] = struct{}{}
		}
	}
}

func collectPatternMatches(pattern ToolPattern, universe []ToolID, collector map[ToolID]struct{}) error {
	if id, exact := pattern.exactID(); exact {
		if _, found := slices.BinarySearch(universe, id); found {
			collector[id] = struct{}{}
			return nil
		}
		if isRetiredPolicyTool(id) {
			return nil
		}
		return NewValidationError("tool", ReasonToolUnknown, fmt.Sprintf("unknown tool %q", id))
	}
	matched := false
	start, _ := slices.BinarySearch(universe, ToolID(pattern.prefix))
	for i := start; i < len(universe); i++ {
		id := universe[i]
		if !strings.HasPrefix(string(id), pattern.prefix) {
			break
		}
		if pattern.matchValidated(id) {
			collector[id] = struct{}{}
			matched = true
		}
	}
	if matched {
		return nil
	}
	return NewValidationError("tool_pattern", ReasonToolUnknown, fmt.Sprintf("pattern %q matched no tools", pattern))
}

func normalizeToolUniverse(ids []ToolID) []ToolID {
	normalized := make([]ToolID, 0, len(ids))
	seen := make(map[ToolID]struct{}, len(ids))
	for _, id := range ids {
		if err := id.Validate(); err != nil {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		normalized = append(normalized, id)
	}
	slices.Sort(normalized)
	return normalized
}

func sortedToolIDsFromSet(set map[ToolID]struct{}) []ToolID {
	ids := slices.AppendSeq(make([]ToolID, 0, len(set)), maps.Keys(set))
	slices.Sort(ids)
	return ids
}

func cloneToolset(src Toolset) Toolset {
	return Toolset{
		ID:       src.ID,
		Tools:    append([]string(nil), src.Tools...),
		Toolsets: append([]ToolsetID(nil), src.Toolsets...),
	}
}

func formatToolsetPath(path []ToolsetID) string {
	parts := make([]string, 0, len(path))
	for _, id := range path {
		parts = append(parts, id.String())
	}
	return strings.Join(parts, " -> ")
}
