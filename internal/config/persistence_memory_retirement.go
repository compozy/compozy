package config

import (
	"bytes"
	"fmt"
	"slices"
	"strings"

	burnttoml "github.com/BurntSushi/toml"
	tomlast "github.com/pelletier/go-toml/v2/unstable"
)

const (
	retiredMemoryArchiveHeader     = "\n# Archived retired memory and compaction settings; these values are inactive.\n"
	retiredMemoryAutomationKey     = "automation"
	retiredMemoryTriggersKey       = "triggers"
	retiredMemoryConsolidatedEvent = "memory.consolidated"
)

// Restored by #1618: v0.6.1 removed this shim while v0.6.0 homes still carried the values it
// handles, which stopped the daemon from starting. One shim generation; remove it, its call
// sites and their tests in v0.7.0.
//
// archiveRetiredMemorySettings moves retired memory and compaction settings into an inactive
// comment archive at the end of the same document. A document that does not parse is returned
// unchanged, so the config decoder reports the syntax error with its position.
var retiredMemoryNeedles = [][]byte{
	[]byte("memory"),
	[]byte("dream"),
	[]byte("checkpoint_summary"),
	[]byte("compaction"),
}

func archiveRetiredMemorySettings(contents []byte, source string) ([]byte, []string, error) {
	if !bytesContainsAny(contents, retiredMemoryNeedles...) {
		return contents, nil, nil
	}
	var values map[string]any
	if _, err := burnttoml.Decode(string(contents), &values); err != nil {
		return contents, nil, nil
	}
	_, retired, names := splitRetiredMemoryValues(values, nil)
	if len(names) == 0 {
		return contents, nil, nil
	}
	var archive bytes.Buffer
	if err := burnttoml.NewEncoder(&archive).Encode(retired); err != nil {
		return nil, nil, fmt.Errorf("archive retired memory settings: %w", err)
	}
	editor, err := newOverlayEditor(source, contents)
	if err != nil {
		return nil, nil, err
	}
	if err := removeRetiredMemorySettings(editor); err != nil {
		return nil, nil, err
	}
	rendered, err := editor.Bytes()
	if err != nil {
		return nil, nil, err
	}
	result := bytes.NewBuffer(rendered)
	result.WriteString(retiredMemoryArchiveHeader)
	for line := range strings.SplitSeq(strings.TrimRight(archive.String(), "\n"), "\n") {
		result.WriteString("# " + line + "\n")
	}
	// A layout the removal cannot rewrite cleanly must never be published: the file stays as it is
	// and the load reports the failure instead of leaving a document that no longer parses.
	var rewritten map[string]any
	if _, err := burnttoml.Decode(result.String(), &rewritten); err != nil {
		return nil, nil, fmt.Errorf("archive retired memory settings: rewritten %s does not parse: %w", source, err)
	}
	slices.Sort(names)
	names = slices.Compact(names)
	return result.Bytes(), names, nil
}

func isRetiredMemoryPath(path []string) bool {
	if len(path) == 0 {
		return false
	}
	if path[0] == "memory" {
		return true
	}
	if len(path) >= 2 {
		retiredRoles := []string{"dream", "checkpoint_summary", "memory_extractor", "memory_controller"}
		if path[0] == "roles" && slices.Contains(retiredRoles, path[1]) {
			return true
		}
		if path[0] == sessionConfigKey && path[1] == "compaction" {
			return true
		}
	}
	if path[0] != "hooks" || len(path) < 3 {
		return false
	}
	key := path[len(path)-1]
	return path[len(path)-2] == "matcher" && (key == "compaction_reason" || key == "compaction_strategy")
}

func splitRetiredMemoryValues(value any, path []string) (any, any, []string) {
	if isRetiredMemoryPath(path) {
		return nil, value, retiredMemoryTableNames(value, path)
	}
	switch item := value.(type) {
	case map[string]any:
		kept, removed := make(map[string]any), make(map[string]any)
		var names []string
		for key, child := range item {
			childPath := append(clonePath(path), key)
			remaining, retired, childNames := splitRetiredMemoryValues(child, childPath)
			if len(childNames) == 0 {
				kept[key] = child
				continue
			}
			names = append(names, childNames...)
			if remaining != nil {
				kept[key] = remaining
			}
			removed[key] = retired
		}
		return kept, removed, names
	case []map[string]any:
		elements := make([]any, len(item))
		for i := range item {
			elements[i] = item[i]
		}
		return splitRetiredMemoryValues(elements, path)
	case []any:
		var kept, removed []any
		var names []string
		for _, child := range item {
			if pathsEqual(path, []string{retiredMemoryAutomationKey, retiredMemoryTriggersKey}) {
				if entry, ok := child.(map[string]any); ok && entry["event"] == retiredMemoryConsolidatedEvent {
					removed = append(removed, child)
					names = append(names, "automation.triggers")
					continue
				}
			}
			remaining, retired, childNames := splitRetiredMemoryValues(child, path)
			if len(childNames) == 0 {
				kept = append(kept, child)
				continue
			}
			names = append(names, childNames...)
			if remaining != nil {
				kept = append(kept, remaining)
			}
			if original, ok := child.(map[string]any); ok {
				if fragment, ok := retired.(map[string]any); ok {
					if name, exists := original["name"]; exists {
						fragment["name"] = name
					}
				}
			}
			removed = append(removed, retired)
		}
		return kept, removed, names
	default:
		return value, nil, nil
	}
}

func retiredMemoryTableNames(value any, path []string) []string {
	names := []string{strings.Join(path, ".")}
	if table, ok := value.(map[string]any); ok {
		for key, child := range table {
			childPath := append(clonePath(path), key)
			switch nested := child.(type) {
			case map[string]any:
				names = append(names, retiredMemoryTableNames(nested, childPath)...)
			case []map[string]any:
				for _, entry := range nested {
					names = append(names, retiredMemoryTableNames(entry, childPath)...)
				}
			}
		}
	}
	return names
}

type retiredMemoryEdit struct {
	start, end  int
	replacement []byte
}

func removeRetiredMemorySettings(editor *OverlayEditor) error {
	document, err := parseOverlayDocument(editor.content)
	if err != nil {
		return err
	}
	triggerPath := []string{retiredMemoryAutomationKey, retiredMemoryTriggersKey}
	retiredTriggerHeaders := make(map[int]bool)
	for _, block := range document.arrayTableBlocks(triggerPath) {
		if event, ok := document.blockStringField(block, "event"); ok && event == retiredMemoryConsolidatedEvent {
			retiredTriggerHeaders[block.startIdx] = true
		}
	}
	var edits []retiredMemoryEdit
	parser := tomlast.Parser{KeepComments: true}
	parser.Reset(editor.content)
	currentTable := []string{}
	retiredTrigger := false
	index := 0
	for parser.NextExpression() {
		node := parser.Expression()
		switch node.Kind {
		case tomlast.Table, tomlast.ArrayTable, tomlast.KeyValue, tomlast.Comment:
		default:
			continue
		}
		expr := document.expressions[index]
		if node.Kind == tomlast.ArrayTable && pathsEqual(expr.path, triggerPath) {
			retiredTrigger = retiredTriggerHeaders[index]
		}
		// Unrelated tables do not change which array element owns later descendants.
		retired := retiredTrigger && pathHasPrefix(expr.path, triggerPath)
		index++
		if node.Kind == tomlast.Table || node.Kind == tomlast.ArrayTable {
			currentTable = expr.path
		}
		if node.Kind == tomlast.Comment {
			continue
		}
		if retired || isRetiredMemoryPath(expr.path) {
			edits = append(edits, retiredMemoryEdit{start: rangeStart(expr.raw), end: rangeEnd(expr.raw)})
			continue
		}
		if node.Kind != tomlast.KeyValue {
			continue
		}
		path, err := nodePath(node)
		if err != nil {
			return err
		}
		path = append(clonePath(currentTable), path...)
		nested, err := retiredMemoryInlineEdits(editor.content, node.Value(), path)
		if err != nil {
			return err
		}
		edits = append(edits, nested...)
	}
	if err := parser.Error(); err != nil {
		return err
	}
	for _, edit := range slices.Backward(mergeRetiredMemoryEdits(edits)) {
		editor.content = replaceOffsets(editor.content, edit.start, edit.end, edit.replacement)
	}
	return nil
}

// mergeRetiredMemoryEdits orders the removals and joins the ones that overlap, so a separator
// claimed by two neighboring removals is deleted once.
func mergeRetiredMemoryEdits(edits []retiredMemoryEdit) []retiredMemoryEdit {
	slices.SortFunc(edits, func(a, b retiredMemoryEdit) int { return a.start - b.start })
	merged := make([]retiredMemoryEdit, 0, len(edits))
	for _, edit := range edits {
		if last := len(merged) - 1; last >= 0 && edit.start < merged[last].end {
			merged[last].end = max(merged[last].end, edit.end)
			continue
		}
		merged = append(merged, edit)
	}
	return merged
}

func retiredMemoryInlineEdits(source []byte, node *tomlast.Node, path []string) ([]retiredMemoryEdit, error) {
	if node.Kind != tomlast.InlineTable && node.Kind != tomlast.Array {
		return nil, nil
	}
	var children []*tomlast.Node
	iterator := node.Children()
	for iterator.Next() {
		children = append(children, iterator.Node())
	}
	var edits []retiredMemoryEdit
	var removed []bool
	for _, child := range children {
		childPath := path
		value := child
		if child.Kind == tomlast.KeyValue {
			key, err := nodePath(child)
			if err != nil {
				return nil, err
			}
			childPath = append(clonePath(path), key...)
			value = child.Value()
		}
		retired := isRetiredMemoryPath(childPath)
		retiredTrigger, err := isRetiredMemoryInlineTrigger(child, path)
		if err != nil {
			return nil, err
		}
		retired = retired || retiredTrigger
		removed = append(removed, retired)
		if retired {
			continue
		}
		nested, err := retiredMemoryInlineEdits(source, value, childPath)
		if err != nil {
			return nil, err
		}
		edits = append(edits, nested...)
	}
	for i := 0; i < len(children); i++ {
		if !removed[i] {
			continue
		}
		first := i
		for i+1 < len(children) && removed[i+1] {
			i++
		}
		start, end, separator := retiredMemoryRemovalRange(source, children, first, i)
		edits = append(edits, retiredMemoryEdit{start: start, end: end})
		if separator >= 0 {
			edits = append(edits, retiredMemoryEdit{start: separator, end: separator + 1})
		}
	}
	return edits, nil
}

// retiredMemoryRemovalRange returns the byte range that removes children[first..last] together with
// the one separator that belongs to them, so the surrounding array or inline table stays valid.
// When a comment sits between the removed elements and their separator, the comment is kept and
// the separator is reported as its own offset; it is -1 otherwise.
func retiredMemoryRemovalRange(source []byte, children []*tomlast.Node, first, last int) (int, int, int) {
	start := rangeStart(expressionRange(children[first]))
	end := retiredMemoryNodeEnd(source, children[last])
	if first > 0 && last+1 == len(children) {
		previousEnd := retiredMemoryNodeEnd(source, children[first-1])
		if comma := retiredMemorySeparator(source[previousEnd:start]); comma >= 0 {
			return previousEnd + comma, end, -1
		}
	}
	trailing := retiredMemorySeparator(source[end:])
	if trailing < 0 {
		return start, end, -1
	}
	if bytes.IndexByte(source[end:end+trailing], '#') >= 0 {
		return start, end, end + trailing
	}
	return start, end + trailing + 1, -1
}

func retiredMemoryNodeEnd(source []byte, node *tomlast.Node) int {
	end := rangeEnd(expressionRange(node))
	if node.Kind == tomlast.InlineTable {
		for end < len(source) && (source[end] == ' ' || source[end] == '\t' || source[end] == '\r' || source[end] == '\n') {
			end++
		}
		if end < len(source) && source[end] == '}' {
			end++
		}
	}
	return end
}

func retiredMemorySeparator(source []byte) int {
	for i := 0; i < len(source); i++ {
		switch source[i] {
		case ' ', '\t', '\r', '\n':
			continue
		case '#':
			for i < len(source) && source[i] != '\n' {
				i++
			}
		case ',':
			return i
		default:
			return -1
		}
	}
	return -1
}

func isRetiredMemoryInlineTrigger(child *tomlast.Node, path []string) (bool, error) {
	if !pathsEqual(path, []string{retiredMemoryAutomationKey, retiredMemoryTriggersKey}) ||
		child.Kind != tomlast.InlineTable {
		return false, nil
	}
	fields := child.Children()
	for fields.Next() {
		field := fields.Node()
		key, err := nodePath(field)
		if err != nil {
			return false, err
		}
		if pathsEqual(key, []string{"event"}) && string(field.Value().Data) == retiredMemoryConsolidatedEvent {
			return true, nil
		}
	}
	return false, nil
}
