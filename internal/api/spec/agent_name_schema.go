package spec

import (
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/getkin/kin-openapi/openapi3"
)

func setAgentNameSchema(schema *openapi3.Schema, property string, pattern string) {
	if schema == nil || schema.Properties[property] == nil || schema.Properties[property].Value == nil {
		return
	}

	propertySchema := schema.Properties[property]
	propertySchema.Value.Pattern = pattern
	maxLength := uint64(compozyconfig.AgentNameMaxLength)
	propertySchema.Value.MaxLength = &maxLength
}

const agentKindRequestDescription = "Agent kind: on_demand (default) or always_on; fixed at creation."

func setAgentKindRequestSchema(schema *openapi3.Schema) {
	if kind := schema.Properties["kind"]; kind != nil && kind.Value != nil {
		kind.Value.Enum = []any{
			compozyconfig.AgentKindOnDemand,
			compozyconfig.AgentKindAlwaysOn,
		}
		kind.Value.Description = agentKindRequestDescription
	}
}

func customizeDuplicateAgentOverridesSchema(schema *openapi3.Schema) {
	customizeAgentAppearanceSchema(schema)
	setAgentKindRequestSchema(schema)
}

func customizeCreateAgentPayloadSchema(schema *openapi3.Schema) {
	customizeAgentAppearanceSchema(schema)
	setAgentNameSchema(schema, "name", compozyconfig.AgentNamePattern)
	setAgentKindRequestSchema(schema)
	for key, limit := range map[string]uint64{"display_name": 80, "description": 280} {
		if field := schema.Properties[key]; field != nil && field.Value != nil {
			field.Value.MaxLength = new(limit)
		}
	}
}

func customizeDuplicateAgentRequestSchema(schema *openapi3.Schema) {
	setAgentNameSchema(schema, "name", compozyconfig.AgentNamePattern)
	setAgentKindRequestSchema(schema)
	for key, limit := range map[string]uint64{"display_name": 80, "description": 280} {
		if field := schema.Properties[key]; field != nil && field.Value != nil {
			field.Value.MaxLength = new(limit)
		}
	}
}

func customizeAgentSpawnRequestSchema(schema *openapi3.Schema) {
	setAgentNameSchema(schema, "agent_name", compozyconfig.AgentNamePattern)
}

func customizeCreateSessionRequestSchema(schema *openapi3.Schema) {
	setAgentNameSchema(schema, "agent_name", compozyconfig.OptionalAgentNamePattern)
}

func customizeWorkspaceAgentNameSchema(schema *openapi3.Schema) {
	setAgentNameSchema(schema, "default_agent", compozyconfig.OptionalAgentNamePattern)
}

func customizeUserScopeInputSchema(schema *openapi3.Schema) {
	if schema == nil || schema.Properties["scope"] == nil || schema.Properties["scope"].Value == nil {
		return
	}
	scope := schema.Properties["scope"].Value
	scope.Enum = append(scope.Enum, "user", workspaceaccess.UserSelector)
}

func customizeJobAgentNameSchema(schema *openapi3.Schema) {
	customizeUserScopeInputSchema(schema)
	setAgentNameSchema(schema, "agent_name", compozyconfig.OptionalAgentNamePattern)
}

func customizeTriggerAgentNameSchema(schema *openapi3.Schema) {
	customizeUserScopeInputSchema(schema)
	setAgentNameSchema(schema, "agent_name", compozyconfig.OptionalAgentNamePattern)
}

func customizeSettingsDefaultsSchema(schema *openapi3.Schema) {
	setAgentNameSchema(schema, "agent", compozyconfig.OptionalAgentNamePattern)
}

func customizeSettingsRoleSchema(schema *openapi3.Schema) {
	setAgentNameSchema(schema, "agent", compozyconfig.OptionalAgentNamePattern)
}

// customizeAgentMCPServerInputSchema keeps typed credential values write-only in every agent request.
func customizeAgentMCPServerInputSchema(schema *openapi3.Schema) {
	for _, name := range []string{"secret_header_values", "secret_env_values"} {
		if field := schema.Properties[name]; field != nil && field.Value != nil {
			field.Value.WriteOnly = true
		}
	}
}

// Keep the versioned appearance map open to fields from other releases.
func customizeAgentAppearanceSchema(schema *openapi3.Schema) {
	for _, name := range []string{"appearance", "resolved_appearance"} {
		field := schema.Properties[name]
		if field == nil || field.Value == nil {
			continue
		}
		body := openapi3.NewObjectSchema().
			WithProperty("id", openapi3.NewStringSchema()).
			WithProperty("color", openapi3.NewStringSchema())
		body.Required = []string{"id"}
		appearance := *field.Value
		appearance.WithProperty("character", openapi3.NewStringSchema()).WithProperty("body", body)
		schema.Properties[name] = openapi3.NewSchemaRef("", &appearance)
	}
}
