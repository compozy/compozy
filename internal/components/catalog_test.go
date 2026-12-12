package components

import (
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	extensionpkg "github.com/compozy/compozy/internal/extension"
)

func TestOpenUIComponentName(t *testing.T) {
	t.Parallel()
	pattern := regexp.MustCompile(`^Ext_[A-Z][A-Za-z0-9]*_[A-Z][A-Za-z0-9]*$`)
	for _, tc := range []struct {
		extension, component, segment string
	}{
		{"linear", "IssueCard", "Linear"},
		{"my-ext", "Run", "MyExt"},
		{"spec_cycle", "Run", "SpecCycle"},
		{"k8s", "Pod", "K8s"},
	} {
		t.Run("Should derive the OpenUI name for "+tc.extension, func(t *testing.T) {
			t.Parallel()
			got, err := extensionpkg.OpenUIComponentName(tc.extension, tc.component)
			want := []string{"Ext", tc.segment, tc.component}
			if err != nil || !pattern.MatchString(got) || !slices.Equal(strings.Split(got, "_"), want) {
				t.Fatalf("OpenUIComponentName = %q, %v, want %q", got, err, strings.Join(want, "_"))
			}
		})
	}
	t.Run("Should reserve the extension prefix outside the built-in vocabulary", func(t *testing.T) {
		t.Parallel()
		for name := range strings.FieldsSeq("Card Stack Text Markdown Badge Metadata Table Stat Progress Image " +
			"Actions Chart Breakdown List Timeline Gallery Draft Sources Choice Link Copy") {
			if pattern.MatchString(name) {
				t.Errorf("built-in %q matches the extension naming pattern", name)
			}
		}
	})
}

func TestComponentCatalog(t *testing.T) {
	t.Parallel()
	t.Run("Should report both collision forms and exclude them from agent components", func(t *testing.T) {
		t.Parallel()
		catalog, err := BuildCatalog([]*extensionpkg.Extension{
			catalogExtension("k8s-1x", true, "Status"),
			catalogExtension("k8s1x", true, "Status", "Pod"),
			catalogExtension("foo-bar", true, "Run"),
			catalogExtension("foo_bar", true, "Run"),
			catalogExtension("linear", true, "Card"),
			catalogExtension("linear-dev", false, "Card"),
		}, "default")
		if err != nil {
			t.Fatal(err)
		}
		got := make(map[string]contract.ExtensionComponentStatus)
		for _, entry := range catalog {
			got[entry.ID] = entry.Status
		}
		want := map[string]contract.ExtensionComponentStatus{
			"ext.k8s-1x.status":   contract.ExtensionComponentConflict,
			"ext.k8s1x.status":    contract.ExtensionComponentConflict,
			"ext.foo-bar.run":     contract.ExtensionComponentConflict,
			"ext.foo_bar.run":     contract.ExtensionComponentConflict,
			"ext.k8s1x.pod":       contract.ExtensionComponentOK,
			"ext.linear.card":     contract.ExtensionComponentOK,
			"ext.linear-dev.card": contract.ExtensionComponentInactive,
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("catalog statuses = %v, want %v", got, want)
		}
		var agentNames []string
		for _, entry := range catalog.AgentComponents() {
			agentNames = append(agentNames, entry.OpenUIName)
		}
		if !slices.Equal(agentNames, []string{"Ext_K8s1x_Pod", "Ext_Linear_Card"}) {
			t.Fatalf("agent components = %v", agentNames)
		}
	})

	t.Run(
		"Should ignore disabled collisions and keep tool-only declarations out of agent components",
		func(t *testing.T) {
			t.Parallel()
			enabled := catalogExtension("k8s1x", true, "Status", "ToolOnly")
			enabled.Manifest.Resources.Transcript.Components[1].Args = nil
			catalog, err := BuildCatalog([]*extensionpkg.Extension{
				enabled, catalogExtension("k8s-1x", false, "Status"),
			}, "default")
			if err != nil {
				t.Fatal(err)
			}
			agent := catalog.AgentComponents()
			if len(catalog) != 3 || len(agent) != 1 || agent[0].ID != "ext.k8s1x.status" {
				t.Fatalf("catalog = %+v, agent components = %+v", catalog, agent)
			}
		},
	)
}

func catalogExtension(name string, enabled bool, names ...string) *extensionpkg.Extension {
	components := make([]extensionpkg.TranscriptComponent, 0, len(names))
	for _, component := range names {
		components = append(components, extensionpkg.TranscriptComponent{
			ID: strings.ToLower(component), Name: component, Args: []string{"title"},
		})
	}
	return &extensionpkg.Extension{
		Info: extensionpkg.ExtensionInfo{Name: name, Enabled: enabled},
		Manifest: &extensionpkg.Manifest{
			Name: name,
			Resources: extensionpkg.ResourcesConfig{
				Transcript: &extensionpkg.TranscriptConfig{Components: components},
			},
		},
	}
}

func TestOpenUICatalog(t *testing.T) {
	t.Parallel()

	t.Run("Should serialize only positional properties in argument order [UT-050]", func(t *testing.T) {
		t.Parallel()
		source := catalogTestDeclaration("IssueCard")
		extension := catalogExtension("linear", true, "IssueCard", "ToolOnly")
		definitions := extension.Manifest.Resources.Transcript.Components
		definitions[0] = source
		definitions[1].Args = nil
		c, err := buildSessionCatalog([]*extensionpkg.Extension{extension})
		if err != nil {
			t.Fatal(err)
		}
		library, err := c.library()
		if err != nil {
			t.Fatal(err)
		}
		if len(library.Components) != 1 || library.Root != openUIRoot {
			t.Fatalf("library descriptors = %+v", library.Components)
		}
		if descriptor := library.Components[0]; descriptor.Status != contract.ExtensionComponentOK ||
			descriptor.Title != source.Title {
			t.Fatalf("enabled component descriptor = %+v", descriptor)
		}

		var schema struct {
			Defs map[string]struct {
				Properties jsontext.Value `json:"properties"`
			} `json:"$defs"`
		}
		// Marshal the envelope using the same serialization as the HTTP response.
		wire, err := json.Marshal(map[string]json.RawMessage{"library_schema": library.LibrarySchema})
		if err != nil {
			t.Fatal(err)
		}
		var envelope map[string]json.RawMessage
		if err := jsonv2.Unmarshal(wire, &envelope); err != nil {
			t.Fatal(err)
		}
		if err := jsonv2.Unmarshal(envelope["library_schema"], &schema); err != nil {
			t.Fatal(err)
		}
		const expected = `{"id":{"type":"string"},"title":{"type":"string"},"status":{"type":"string"},"assignee":{"type":"string"}}`
		const name = "Ext_Linear_IssueCard"
		if got := string(schema.Defs[name].Properties); got != expected {
			t.Fatalf("properties = %s, want %s", got, expected)
		}
		if _, present := schema.Defs["Ext_Linear_ToolOnly"]; present {
			t.Fatal("tool-only component leaked into the parser schema")
		}
		// HTTP and UDS must return the same bytes, so built-in property keys need one order.
		const progress = `{"value":{"default":null,"type":["number","null"]},"label":{"type":"string"},`
		if got := string(schema.Defs[openUIProgress].Properties); !strings.HasPrefix(got, progress) {
			t.Fatalf("built-in Progress properties = %s, want prefix %s", got, progress)
		}
	})

	t.Run("Should preserve the built-in prompt and omit whole signatures at the budget [UT-020]", func(t *testing.T) {
		t.Parallel()
		sources := make([]extensionpkg.TranscriptComponent, 34)
		for i := range sources {
			sources[i] = catalogTestDeclaration(fmt.Sprintf("Issue%02d", i))
			sources[i].Description = strings.Repeat("x", 280)
		}
		slices.Reverse(sources)
		extension := catalogExtension("linear", true)
		extension.Manifest.Resources.Transcript.Components = sources
		c, err := buildSessionCatalog([]*extensionpkg.Extension{extension})
		if err != nil {
			t.Fatal(err)
		}
		prompt := c.prompt()
		if len(prompt) > catalogBudget || !strings.Contains(prompt, "- Card(title, children, subtitle, icon, badge)") {
			t.Fatalf("catalog of %d bytes lost the built-in block or exceeded the budget", len(prompt))
		}
		if !strings.Contains(prompt, "and rows [{cells: {columnKey: value}}]") {
			t.Fatal("catalog lost the keyed table row shape")
		}
		listed := strings.Count(prompt, "- Ext_Linear_Issue")
		if listed < 2 || listed >= len(sources) {
			t.Fatalf("listed %d of %d components", listed, len(sources))
		}
		last := -1
		for i := range listed {
			next := strings.Index(prompt, fmt.Sprintf("- Ext_Linear_Issue%02d(id, title, status, assignee)", i))
			if next <= last {
				t.Fatalf("catalog lost ascending signature order at index %d", i)
			}
			last = next
		}
		suffix := fmt.Sprintf("%d more components available via the library route\n</compozy-component-catalog>",
			len(sources)-listed)
		if !strings.HasSuffix(prompt, suffix) {
			t.Fatalf("catalog should end with %q", suffix)
		}
	})
}

func catalogTestDeclaration(name string) extensionpkg.TranscriptComponent {
	return extensionpkg.TranscriptComponent{
		ID: strings.ToLower(name), Name: name, Title: "Linear issue",
		Args: []string{"id", "title", "status", "assignee"},
		PropsSchema: json.RawMessage(`{"type":"object","required":["id"],"properties":{
			"assignee":{"type":"string"},"title":{"type":"string"},"id":{"type":"string"},
			"status":{"type":"string"},"team":{"type":"string"}}}`),
	}
}
