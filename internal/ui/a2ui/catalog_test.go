package a2ui

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

func TestEmbeddedCatalogConformsToA2UICatalogDefinition(t *testing.T) {
	t.Parallel()
	catalog, err := DefaultCatalog()
	if err != nil {
		t.Fatalf("DefaultCatalog() error = %v", err)
	}
	if got, want := len(catalog.Components), 15; got != want {
		t.Fatalf("catalog components = %d, want %d", got, want)
	}
	for _, required := range []string{
		"Text", "Row", "Column", "List", "Card", "Divider", "Pill", "Button",
		"TextField", "CheckBox", "ChoicePicker", "Slider", "Table", "Chart", "ProgressBar",
	} {
		if !catalog.HasComponent(required) {
			t.Fatalf("catalog is missing component %q", required)
		}
	}
	for _, banned := range []string{"Image", "Video", "AudioPlayer", "Tabs", "Modal"} {
		if catalog.HasComponent(banned) {
			t.Fatalf("catalog must not expose %q", banned)
		}
	}

	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	common, err := loadSchemaDocument("schemas/common_types.json")
	if err != nil {
		t.Fatalf("loadSchemaDocument(common) error = %v", err)
	}
	if err := compiler.AddResource(schemaCommonURL, common); err != nil {
		t.Fatalf("AddResource(common) error = %v", err)
	}
	definition, err := loadSchemaDocument("schemas/catalog_definition.json")
	if err != nil {
		t.Fatalf("loadSchemaDocument(catalog_definition) error = %v", err)
	}
	if err := compiler.AddResource(
		"https://a2ui.org/specification/v1_0/catalog_definition.json",
		definition,
	); err != nil {
		t.Fatalf("AddResource(catalog_definition) error = %v", err)
	}
	schema, err := compiler.Compile("https://a2ui.org/specification/v1_0/catalog_definition.json")
	if err != nil {
		t.Fatalf("Compile(catalog_definition) error = %v", err)
	}
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(catalogJSON))
	if err != nil {
		t.Fatalf("decode catalog error = %v", err)
	}
	if err := schema.Validate(instance); err != nil {
		t.Fatalf("catalog does not conform to the A2UI 1.0 catalog definition: %v", err)
	}
}

func TestCompactCatalogFitsPromptBudget(t *testing.T) {
	t.Parallel()
	catalog, err := DefaultCatalog()
	if err != nil {
		t.Fatalf("DefaultCatalog() error = %v", err)
	}
	compact, err := catalog.Compact()
	if err != nil {
		t.Fatalf("Compact() error = %v", err)
	}
	if len(compact) > 8*1024 {
		t.Fatalf("compact catalog is %d bytes, budget is %d", len(compact), 8*1024)
	}
	var decoded map[string]any
	if err := json.Unmarshal(compact, &decoded); err != nil {
		t.Fatalf("compact catalog is not valid JSON: %v", err)
	}
	components, ok := decoded["components"].(map[string]any)
	if !ok {
		t.Fatalf("compact catalog has no components object")
	}
	if len(components) != 15 {
		t.Fatalf("compact catalog components = %d, want 15", len(components))
	}
}

func TestWireMessagePropsLiveAtTopLevel(t *testing.T) {
	t.Parallel()
	message := wireCreateSurface(t)
	if !bytes.Contains(message, []byte(`"component":"Button"`)) {
		t.Fatalf("wire example lost its top-level component property")
	}
	if bytes.Contains(message, []byte(`"props"`)) {
		t.Fatalf("wire example must not nest component props")
	}
}

func TestCatalogInstructionsAvoidReservedComponent(t *testing.T) {
	t.Parallel()
	catalog, err := DefaultCatalog()
	if err != nil {
		t.Fatalf("DefaultCatalog() error = %v", err)
	}
	if strings.Contains(catalog.Instructions, "Surface component") {
		t.Fatalf("instructions must not reference the reserved Surface component")
	}
}
