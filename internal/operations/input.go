package operations

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/redact"
)

var ErrKey = errors.New("invalid idempotency key field")

// BindKey only adds a missing value. Preserve an explicit user key and JSON number precision.
func BindKey(input json.RawMessage, path, key string) (json.RawMessage, string, error) {
	if path == "" {
		return input, "", nil
	}
	pointer := jsontext.Pointer(path)
	if !pointer.IsValid() || key == "" {
		return nil, "", ErrKey
	}
	dec := json.NewDecoder(bytes.NewReader(input))
	dec.UseNumber()
	var root any
	if !input.IsValid() || dec.Decode(&root) != nil {
		return nil, "", ErrKey
	}
	parent := root
	for token := range pointer.Parent().Tokens() {
		switch v := parent.(type) {
		case map[string]any:
			child, present := v[token]
			if !present {
				child = map[string]any{}
				v[token] = child
			}
			parent = child
		case []any:
			idx, ok := arrayIndex(token, len(v))
			if !ok {
				return nil, "", ErrKey
			}
			parent = v[idx]
		default:
			return nil, "", ErrKey
		}
	}
	token := pointer.LastToken()
	var existing any
	var present bool
	switch v := parent.(type) {
	case map[string]any:
		existing, present = v[token]
		if !present {
			v[token] = key
		}
	case []any:
		idx, ok := arrayIndex(token, len(v))
		if !ok {
			return nil, "", ErrKey
		}
		existing, present = v[idx], true
	default:
		return nil, "", ErrKey
	}
	if present {
		value, ok := existing.(string)
		if !ok || strings.TrimSpace(value) == "" || redact.String(value) != value {
			return nil, "", ErrKey
		}
		return input, value, nil
	}
	encoded, err := json.Marshal(root)
	return encoded, key, err
}

func arrayIndex(s string, length int) (int, bool) {
	index, err := strconv.Atoi(s)
	return index, err == nil && index >= 0 && index < length && strconv.Itoa(index) == s
}

// Facts retains only the comparison fields that a later read must match.
func Facts(input json.RawMessage) (account, target, content string) {
	var obj map[string]json.RawMessage
	if json.Unmarshal(input, &obj) != nil {
		return "", "", ""
	}
	first := func(names ...string) string {
		for _, name := range names {
			var text string
			if json.Unmarshal(obj[name], &text) != nil {
				var items []string
				if json.Unmarshal(obj[name], &items) == nil && len(items) > 0 {
					text = items[0]
				}
			}
			if text = strings.TrimSpace(text); text != "" {
				return redact.String(text)
			}
		}
		return ""
	}
	account = first("account", "account_id", "mailbox", "from", "sender")
	target = first(
		"to",
		"recipient",
		"email",
		"recipients",
		"channel",
		"channel_id",
		"url",
		"address",
		"destination",
		"target",
		"repo",
		"repository",
		"id",
	)
	content = first("subject", "title", "body", "text", "message", "content", "description", "name")
	return account, target, distinguishingContent(content)
}

func distinguishingContent(content string) string {
	words := strings.Fields(content)
	if len(words) > 8 {
		content = strings.Join(words[:8], " ")
	}
	if chars := []rune(content); len(chars) > 160 {
		content = string(chars[:160])
	}
	return content
}

const evidenceTextKey = "text"

// operationEvidence decodes only top-level MCP text blocks when the tool omitted
// structured data. Decode each block once. Never parse text inside a returned record.
func operationEvidence(raw json.RawMessage) any {
	var result any
	if json.Unmarshal(raw, &result) != nil {
		return nil
	}
	envelope, ok := result.(map[string]any)
	if !ok || envelope["structured"] != nil {
		return result
	}
	blocks, ok := envelope["content"].([]any)
	if !ok {
		return result
	}
	for _, block := range blocks {
		fields, ok := block.(map[string]any)
		if !ok || fields["type"] != evidenceTextKey {
			continue
		}
		text, ok := fields[evidenceTextKey].(string)
		if !ok {
			continue
		}
		data := json.RawMessage(text)
		var value any
		if !data.IsValid() || json.Unmarshal(data, &value) != nil {
			continue
		}
		switch value.(type) {
		case map[string]any, []any:
			fields[evidenceTextKey] = value
		}
	}
	return result
}

// PartialEffect recognizes a completed step in a tool error answer.
func PartialEffect(result json.RawMessage) bool {
	return PartialEffectFor(result, nil)
}

// PartialEffectFor excludes generic IDs that identify the requested resource.
func PartialEffectFor(result, input json.RawMessage) bool {
	var args any
	if len(input) > 0 && json.Unmarshal(input, &args) != nil {
		return false
	}
	return partialValue(operationEvidence(result), args)
}

func repeatsArgument(args, id any) bool {
	switch v := args.(type) {
	case []any:
		return slices.ContainsFunc(v, func(value any) bool { return repeatsArgument(value, id) })
	case map[string]any:
		for _, value := range v {
			if repeatsArgument(value, id) {
				return true
			}
		}
	case string:
		return strings.TrimSpace(v) == id
	case float64:
		return v == id
	}
	return false
}

func partialValue(value, args any) bool {
	switch obj := value.(type) {
	case []any:
		return slices.ContainsFunc(obj, func(v any) bool { return partialValue(v, args) })
	case map[string]any:
		for field, item := range obj {
			if strings.EqualFold(field, "id") && repeatsArgument(args, item) {
				continue
			}
			switch strings.ToLower(field) {
			case "id",
				"message_id",
				"messageid",
				"sent_id",
				"created_id",
				"item_id",
				"receipt",
				"receipt_id",
				"transaction_id":
				switch v := item.(type) {
				case string:
					if strings.TrimSpace(v) != "" {
						return true
					}
				case float64:
					return true
				}
			case "sent", "published", "created", "completed", "delivered", "paid", "posted":
				if item == true {
					return true
				}
			case "status", "state":
				if state, ok := item.(string); ok {
					switch strings.ToLower(state) {
					case "sent", "created", "published", "completed", "delivered", "paid", "posted":
						return true
					}
				}
			}
			if partialValue(item, args) {
				return true
			}
		}
	}
	return false
}
