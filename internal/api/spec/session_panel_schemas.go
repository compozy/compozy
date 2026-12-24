package spec

import (
	"reflect"
	"slices"
	"strings"

	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
	"github.com/getkin/kin-openapi/openapi3"
)

var recursivePanelSchemaTypes = []reflect.Type{
	reflect.TypeFor[extensionprotocol.Panel](),
	reflect.TypeFor[extensionprotocol.PanelBlock](),
	reflect.TypeFor[extensionprotocol.PanelPart](),
	reflect.TypeFor[extensionprotocol.PanelTab](),
	reflect.TypeFor[extensionprotocol.PanelRow](),
	reflect.TypeFor[extensionprotocol.PanelRowGroup](),
}

func recursivePanelType(t reflect.Type) bool {
	return slices.Contains(recursivePanelSchemaTypes, t)
}

func registerSessionPanelSchemas(schemas openapi3.Schemas) error {
	names, err := operationComponentNames()
	if err != nil {
		return err
	}
	for _, t := range recursivePanelSchemaTypes {
		ref, sources, err := reflectSchemaValue(reflect.New(t).Interface(), schemas, names)
		if err != nil {
			return err
		}
		// The root is the dedicated definition. Its recursive fields already
		// point at the dedicated definitions of their target types.
		delete(sources, ref.Value)
		if err := componentizeSchema(ref, sources, names, schemas, make(map[*openapi3.Schema]struct{})); err != nil {
			return err
		}
		ref.Value.Nullable = false
		schemas[names[t]] = ref
	}
	return nil
}

// Give every recursive edge a fixed component name independent of the enclosing response.
func normalizePanelSchema(t reflect.Type, schema *openapi3.Schema) {
	switch t {
	case reflect.TypeFor[extensionprotocol.Panel]():
		schema.Properties["header"] = panelSchemaRef("PanelBlock")
		setPanelSchemaArray(schema, "blocks", "PanelBlock")
		setPanelSchemaArray(schema, "tabs", "PanelTab")
		schema.Properties["detail"] = panelSchemaRef("PanelPart")
		schema.Properties["part"] = panelSchemaRef("PanelPart")
	case reflect.TypeFor[extensionprotocol.PanelPart]():
		setPanelSchemaArray(schema, "blocks", "PanelBlock")
	case reflect.TypeFor[extensionprotocol.PanelBlock]():
		schema.Description = "Fields are selected by type. The stage_track, critical_path, budget_meter, dag, " +
			"activity_log, lanes, branch_graph, conflict_matrix, findings, checks and run_transit types " +
			"require a fallback to an existing v1 block. " +
			"Timing on lanes uses epoch milliseconds. A budget_meter total omitted on the wire is zero."
		schema.Properties["fallback"] = panelSchemaRef("PanelBlock")
		for _, field := range []string{"blocks", "primary", "secondary"} {
			setPanelSchemaArray(schema, field, "PanelBlock")
		}
		setPanelSchemaArray(schema, "tabs", "PanelTab")
		setPanelSchemaArray(schema, "groups", "PanelRowGroup")
	case reflect.TypeFor[extensionprotocol.PanelRow]():
		setPanelSchemaArray(schema, "children", "PanelRow")
		setPanelSchemaArray(schema, "detail", "PanelBlock")
	case reflect.TypeFor[extensionprotocol.PanelRowGroup]():
		setPanelSchemaArray(schema, "rows", "PanelRow")
	case reflect.TypeFor[extensionprotocol.PanelTab]():
		setPanelSchemaArray(schema, "blocks", "PanelBlock")
	}
}

func panelSchemaRef(name string) *openapi3.SchemaRef {
	return &openapi3.SchemaRef{Ref: "#/components/schemas/" + name}
}

func setPanelSchemaArray(schema *openapi3.Schema, field, component string) {
	schema.Properties[field] = &openapi3.SchemaRef{
		Value: openapi3.NewArraySchema(),
	}
	schema.Properties[field].Value.Items = panelSchemaRef(component)
}

// The recursive edges already name their component. Resolving them through
// their originating field can introduce contextual nullable definitions.
func bindPanelSchemaComponent(
	ref *openapi3.SchemaRef,
	sources map[*openapi3.Schema]reflect.Type,
	names map[reflect.Type]string,
	schemas openapi3.Schemas,
) bool {
	const prefix = "#/components/schemas/"
	if strings.HasPrefix(ref.Ref, prefix+"Panel") {
		return true
	}
	t := sources[ref.Value]
	if recursivePanelType(t) {
		if canonical := schemas[names[t]]; canonical != nil {
			ref.Ref = prefix + names[t]
			ref.Value = canonical.Value
			return true
		}
	}
	return false
}
