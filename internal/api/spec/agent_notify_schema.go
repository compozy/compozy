package spec

import (
	"github.com/compozy/compozy/internal/session"
	"github.com/getkin/kin-openapi/openapi3"
)

func customizeAgentNotifyRequestSchema(schema *openapi3.Schema) {
	customizeClosedObjectSchema(schema)
	setNotificationTextCap(schema, "title", session.NotificationTitleMaxChars, true)
	setNotificationTextCap(schema, "body", session.NotificationBodyMaxChars, false)
	if property, exists := schema.Properties["target_session_id"]; exists && property != nil && property.Value != nil {
		property.Value.MinLength = 1
	}
}

func setNotificationTextCap(schema *openapi3.Schema, field string, limit uint64, required bool) {
	if schema == nil {
		return
	}
	property, exists := schema.Properties[field]
	if !exists || property == nil || property.Value == nil {
		return
	}
	maxLength := limit
	property.Value.MaxLength = &maxLength
	if required {
		property.Value.MinLength = 1
	}
}
