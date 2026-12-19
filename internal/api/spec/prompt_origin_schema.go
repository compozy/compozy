package spec

import (
	"maps"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/api/contract"
)

func customizePromptOriginSchema(schema *openapi3.Schema) {
	const kind = specKindKey
	const provenance = "provenance"
	const title = "title_at_send"
	session := openapi3.NewObjectSchema().WithoutAdditionalProperties()
	session.Required = []string{"hop", kind, specSessionIDKey, specWorkspaceIDKey}
	session.Properties = maps.Clone(schema.Properties)
	delete(session.Properties, provenance)
	// Keep the session kind's SDK type as string while constraining the wire value.
	session.WithProperty(kind, openapi3.NewStringSchema().WithPattern("^"+acp.PromptOriginKindSession+"$"))
	session.WithProperty("hop", openapi3.NewIntegerSchema().WithMin(1).WithMax(acp.MaxSessionMessageHops))

	component := openapi3.NewObjectSchema().WithoutAdditionalProperties().
		WithProperty(kind, openapi3.NewStringSchema().WithEnum(acp.PromptOriginKindComponent)).
		WithProperty(provenance, openapi3.NewStringSchema().WithPattern(contract.ComponentPromptProvenancePattern)).
		WithProperty(title, openapi3.NewStringSchema())
	component.Required = []string{kind, provenance}

	extension := openapi3.NewObjectSchema().WithoutAdditionalProperties().
		WithProperty(kind, openapi3.NewStringSchema().WithEnum(acp.PromptOriginKindExtension)).
		WithProperty(provenance, openapi3.NewStringSchema().WithPattern(acp.ExtensionPromptProvenancePattern))
	extension.Required = []string{kind, provenance}
	operator := openapi3.NewObjectSchema().WithoutAdditionalProperties().
		WithProperty(kind, openapi3.NewStringSchema().WithEnum(acp.PromptOriginKindOperator)).
		WithProperty(specSessionIDKey, openapi3.NewStringSchema().WithEnum("")).
		WithProperty(specWorkspaceIDKey, openapi3.NewStringSchema().WithEnum("")).
		WithProperty("hop", openapi3.NewIntegerSchema().WithMin(0).WithMax(0))
	operator.Required = []string{"hop", kind, specSessionIDKey, specWorkspaceIDKey}

	*schema = openapi3.Schema{Nullable: schema.Nullable, OneOf: openapi3.SchemaRefs{
		{Value: session},
		{Value: component},
		{Value: extension},
		{Value: operator},
	}}
}
