package extensionpkg

import (
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/tools"
)

func OpenUIComponentName(extension, name string) (string, error) {
	segment, err := tools.CanonicalIDSegment(extension)
	if err != nil {
		return "", err
	}
	var result strings.Builder
	result.WriteString("Ext_")
	for part := range strings.SplitSeq(segment, "_") {
		result.WriteString(strings.ToUpper(part[:1]))
		result.WriteString(part[1:])
	}
	result.WriteByte('_')
	result.WriteString(name)
	return result.String(), nil
}

func QualifiedComponentID(extension, component string) string {
	return "ext." + extension + "." + component
}

// DescribeTranscriptComponents returns declarations in manifest order; an empty profile includes all bindings.
func DescribeTranscriptComponents(manifest *Manifest, profile string) ([]contract.ExtensionComponentListItem, error) {
	if manifest == nil || manifest.Resources.Transcript == nil {
		return nil, nil
	}
	bindings, err := transcriptBoundTools(manifest, profile)
	if err != nil {
		return nil, err
	}
	items := make([]contract.ExtensionComponentListItem, 0, len(manifest.Resources.Transcript.Components))
	for _, component := range manifest.Resources.Transcript.Components {
		name, err := OpenUIComponentName(manifest.Name, component.Name)
		if err != nil {
			return nil, err
		}
		items = append(items, contract.ExtensionComponentListItem{
			Extension: manifest.Name,
			ExtensionComponent: contract.ExtensionComponent{
				CompactExtensionComponent: contract.CompactExtensionComponent{
					ID: QualifiedComponentID(manifest.Name, component.ID), OpenUIName: name,
					Live: component.Live, Status: contract.ExtensionComponentOK,
				},
				Title: component.Title, Description: component.Description,
				Tools: append([]string{}, bindings[component.ID]...), Args: append([]string{}, component.Args...),
			},
		})
	}
	return items, nil
}

func transcriptBoundTools(manifest *Manifest, profile string) (map[string][]string, error) {
	descriptors, err := ResolveManifestToolDescriptors(manifest)
	if err != nil {
		return nil, err
	}
	bindings := make(map[string][]string)
	for i := range descriptors {
		tool := &descriptors[i]
		if tool.resultComponent != nil && (profile == "" || manifestPlacementVisible(tool.Profile, profile)) {
			id := tool.resultComponent.Component
			bindings[id] = append(bindings[id], tool.Tool.ID.String())
		}
	}
	for _, ids := range bindings {
		slices.Sort(ids)
	}
	return bindings, nil
}
