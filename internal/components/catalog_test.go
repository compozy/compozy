package components

import (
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
		for _, name := range strings.Fields("Card Stack Text Markdown Badge Metadata Table Stat Progress Image " +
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
