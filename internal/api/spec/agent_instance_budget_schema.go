package spec

import "github.com/getkin/kin-openapi/openapi3"

func finalizeAgentInstanceBudgetUpdateSchema(schemas openapi3.Schemas) {
	update := schemas["AgentInstanceUpdateRequest"].Value
	caps := openapi3.NewSchemaRef("#/components/schemas/AgentInstanceDailyBudgetInput",
		schemas["AgentInstanceDailyBudgetInput"].Value)
	const budgetField = "daily_budget"
	fields := []string{
		"checks_enabled",
		budgetField,
		"monthly_budget",
		"skill_auto_approve",
		"follow_ups_enabled",
		"auto_memory_enabled",
	}
	absent := &openapi3.Schema{Nullable: true, Enum: []any{nil}}
	update.Description = "Set exactly one instance setting. An empty budget removes both limits. " +
		"A monthly limit of zero disables that limit. " +
		"Only the operator can enable skill auto-approval or change follow-ups or automatic memory."
	update.OneOf = nil
	for _, field := range fields {
		branch := openapi3.NewObjectSchema().WithRequired([]string{field})
		for _, other := range fields {
			if field != other {
				branch.WithProperty(other, absent)
			}
		}
		switch field {
		case budgetField:
			branch.WithoutAdditionalProperties()
			branch.Properties[field] = caps
		case "monthly_budget":
			branch.WithoutAdditionalProperties()
			branch.Properties[field] = openapi3.NewSchemaRef(
				"#/components/schemas/AgentInstanceMonthlyBudgetInput",
				schemas["AgentInstanceMonthlyBudgetInput"].Value,
			)
		default:
			branch.WithProperty(field, openapi3.NewBoolSchema())
		}
		update.OneOf = append(update.OneOf, &openapi3.SchemaRef{Value: branch})
	}
}

func customizeAgentInstanceDailyBudgetInputSchema(schema *openapi3.Schema) {
	schema.WithoutAdditionalProperties()
	schema.Properties["tokens"].Value.WithMin(0)
	schema.Properties["usd"].Value.WithMin(0)
}
