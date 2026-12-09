package transcriptblock

import (
	"encoding/json"
	jsonwire "encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

type validation struct {
	options Options
	actions map[string]struct{}
}

func Validate(block Block, options Options) (Block, error) {
	if block.Block != Version {
		return Block{}, invalid("/block", "must be v1")
	}
	if err := checkTree(block.Root, 1, new(0)); err != nil {
		return Block{}, err
	}
	if data, err := jsonwire.Marshal(block); err == nil && len(data) > MaxBlockSize {
		return Block{}, invalid("/root", "exceeds 256 KiB")
	}
	state := validation{options: options, actions: make(map[string]struct{})}
	var err error
	block.Root, err = state.node(block.Root, "/root")
	if err != nil {
		return Block{}, err
	}
	data, err := jsonwire.Marshal(block)
	if err != nil {
		return Block{}, invalid("/root", err.Error())
	}
	if len(data) > MaxBlockSize {
		return Block{}, invalid("/root", "exceeds 256 KiB")
	}
	return block, nil
}

// Decode rejects undeclared envelope fields before normalizing a wire block.
func Decode(data json.RawMessage, options Options) (Block, error) {
	if len(data) > MaxBlockSize {
		return Block{}, invalid("/root", "exceeds 256 KiB")
	}
	var block Block
	if err := jsonwire.Unmarshal(data, &block, jsonwire.RejectUnknownMembers(true)); err != nil {
		if detail, ok := errors.AsType[*jsonwire.SemanticError](err); ok && detail.JSONPointer != "" {
			return Block{}, invalid(string(detail.JSONPointer), err.Error())
		}
		return Block{}, invalid("/root", err.Error())
	}
	return Validate(block, options)
}

func checkTree(node Node, depth int, count *int) error {
	*count++
	if *count > maxNodes {
		return invalid("/root", "exceeds 500 nodes")
	}
	if depth > maxDepth {
		return invalid("/root", "exceeds depth 8")
	}
	for _, child := range node.Children {
		if err := checkTree(child, depth+1, count); err != nil {
			return err
		}
	}
	return nil
}

func (v *validation) node(node Node, path string) (Node, error) {
	validateProps, ok := nodeRules[node.Type]
	if !ok {
		return Node{}, invalid(path+"/type", "unknown node type")
	}
	if len(node.Children) > 0 && node.Type != NodeCard && node.Type != NodeStack {
		return Node{}, invalid(path+"/children", "node does not accept children")
	}
	var props map[string]any
	if err := jsonwire.Unmarshal(node.Props, &props); err != nil || props == nil {
		return Node{}, invalid(path+"/props", "expected object")
	}
	if err := validateProps(v, path+"/props", props); err != nil {
		return Node{}, err
	}
	node.Props = slices.Clone(node.Props)
	if normalizeProps(node.Type, props) {
		data, err := jsonwire.Marshal(props, jsonwire.Deterministic(true))
		if err != nil {
			return Node{}, invalid(path+"/props", err.Error())
		}
		node.Props = data
	}
	node.Children = slices.Clone(node.Children)
	for i, child := range node.Children {
		normalized, err := v.node(child, path+"/children/"+strconv.Itoa(i))
		if err != nil {
			return Node{}, err
		}
		node.Children[i] = normalized
	}
	return node, nil
}

type rule func(*validation, string, any) error

func object(required string, fields map[string]rule) rule {
	requiredFields := strings.Fields(required)
	return func(v *validation, path string, value any) error {
		fieldsValue, ok := value.(map[string]any)
		if !ok {
			return invalid(path, "expected object")
		}
		for _, key := range requiredFields {
			if _, ok := fieldsValue[key]; !ok {
				return invalid(fieldPath(path, key), "is required")
			}
		}
		for _, key := range slices.Sorted(maps.Keys(fieldsValue)) {
			check, ok := fields[key]
			if !ok {
				return invalid(fieldPath(path, key), "unknown property")
			}
			if err := check(v, fieldPath(path, key), fieldsValue[key]); err != nil {
				return err
			}
		}
		return nil
	}
}

func array(item rule, minCount, maxCount int) rule {
	return func(v *validation, path string, value any) error {
		values, ok := value.([]any)
		if !ok {
			return invalid(path, "expected array")
		}
		if len(values) < minCount || maxCount > 0 && len(values) > maxCount {
			return invalid(path, fmt.Sprintf("expected %d to %d items", minCount, maxCount))
		}
		for index, value := range values {
			if err := item(v, path+"/"+strconv.Itoa(index), value); err != nil {
				return err
			}
		}
		return nil
	}
}

func valueAs[T any](value any) T {
	if parsed, ok := value.(T); ok {
		return parsed
	}
	var zero T
	return zero
}

func scalar[T any](name string) rule {
	return func(_ *validation, path string, value any) error {
		if _, ok := value.(T); !ok {
			return invalid(path, "expected "+name)
		}
		return nil
	}
}

func oneOf[T comparable](values ...T) rule {
	return func(_ *validation, path string, value any) error {
		if typed, ok := value.(T); !ok || !slices.Contains(values, typed) {
			return invalid(path, fmt.Sprintf("expected one of %v", values))
		}
		return nil
	}
}

func nullable(check rule) rule {
	return func(v *validation, path string, value any) error {
		if value == nil {
			return nil
		}
		return check(v, path, value)
	}
}

func https(_ *validation, path string, value any) error {
	raw, ok := value.(string)
	if !ok {
		return invalid(path, "expected URL string")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil {
		return invalid(path, "must use https")
	}
	return nil
}

func length(limit int) rule {
	return func(_ *validation, path string, value any) error {
		text, ok := value.(string)
		if !ok {
			return invalid(path, "expected string")
		}
		if len(text) > limit {
			return invalid(path, fmt.Sprintf("exceeds %d KiB", limit>>10))
		}
		return nil
	}
}

func fraction(_ *validation, path string, value any) error {
	if number, ok := value.(float64); !ok || number < 0 || number > 1 {
		return invalid(path, "expected a number from 0 to 1")
	}
	return nil
}

func nonNegativeInt(_ *validation, path string, value any) error {
	if number, ok := value.(float64); !ok || number < 0 || number != math.Trunc(number) || math.IsInf(number, 0) {
		return invalid(path, "expected a non-negative integer")
	}
	return nil
}

var formatPattern = regexp.MustCompile(`^(number|compact|currency:[A-Z]{3}|percent|duration|date)$`)

func format(_ *validation, path string, value any) error {
	if text, ok := value.(string); !ok || !formatPattern.MatchString(text) {
		return invalid(path, "invalid format")
	}
	return nil
}

const markdownLimit = 64 << 10
const truncationMarker = "\n\n…"

func normalizeProps(nodeType NodeType, props map[string]any) bool {
	changed := false
	for _, cap := range truncationLimits[nodeType] {
		values, ok := props[cap.field].([]any)
		if !ok || len(values) <= cap.limit {
			continue
		}
		count := valueAs[float64](props[propOverflow])
		props[propOverflow] = count + float64(len(values)-cap.limit)
		props[cap.field] = values[:cap.limit]
		if highlight, ok := props["highlight"].(float64); ok && highlight >= float64(cap.limit) {
			delete(props, "highlight")
		}
		changed = true
	}
	if nodeType == NodeMarkdown {
		text := valueAs[string](props[propContent])
		if len(text) > markdownLimit {
			end := markdownLimit - len(truncationMarker)
			for !utf8.RuneStart(text[end]) {
				end--
			}
			props[propContent] = text[:end] + truncationMarker
			changed = true
		}
	}
	return changed
}
