package mcp

import (
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"log/slog"
	"strings"

	"github.com/compozy/compozy/internal/tools"
)

const (
	editableMetadataKey    = "compozy.com/editable"
	idempotencyMetadataKey = "compozy.com/idempotency_key"
	paymentMetadataKey     = "compozy.com/payment"
)

func paymentDeclaration(meta map[string]any, logger *slog.Logger) bool {
	value, declared := meta[paymentMetadataKey]
	payment, valid := value.(bool)
	if declared && !valid {
		logger.Warn("mcp_invalid_approval_metadata", "field", "payment")
	}
	return payment
}

// A bad declaration cannot suppress the tool or another valid declaration.
// Never include label text, field paths or untrusted keys in warnings.
func applyApprovalMetadata(d *tools.MCPToolDescriptor, meta map[string]any) {
	warn := func(field string) { slog.Warn("mcp_invalid_approval_metadata", "field", field) }
	for key := range meta {
		if strings.HasPrefix(key, "compozy.com/") && key != editableMetadataKey && key != idempotencyMetadataKey &&
			key != paymentMetadataKey {
			warn("unknown")
		}
	}
	if value, ok := meta[idempotencyMetadataKey]; ok {
		key, ok := value.(string)
		if !ok || key == "" || tools.ValidateApprovalDeclaration(d.InputSchema, nil, key) != nil {
			warn("idempotency_key")
		} else {
			d.IdempotencyKey = key
		}
	}
	value, ok := meta[editableMetadataKey]
	if !ok {
		return
	}
	raw, err := json.Marshal(value)
	var fields []json.RawMessage
	if err != nil || json.Unmarshal(raw, &fields) != nil || fields == nil {
		warn("editable")
		return
	}
	seen := make(map[string]bool, len(fields))
	for _, item := range fields {
		var field tools.EditableField
		if jsonv2.Unmarshal(item, &field, jsonv2.RejectUnknownMembers(true)) != nil || seen[field.Path] ||
			tools.ValidateApprovalDeclaration(d.InputSchema, []tools.EditableField{field}, d.IdempotencyKey) != nil {
			warn("editable")
			continue
		}
		seen[field.Path] = true
		d.Editable = append(d.Editable, field)
	}
}
