package extensionpkg

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/store"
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

// TranscriptComponentExtensions projects visible component manifests without starting extensions.
func (m *Manager) TranscriptComponentExtensions(ctx context.Context, workspaceID, profileID string) (
	[]*Extension, error,
) {
	var extensions []*Extension
	for _, info := range m.ListForWorkspace(workspaceID) {
		key := ProfileInstanceKey(info.Name, profileID, workspaceID)
		source, development, err := m.readInstanceSource(ctx, key)
		if err != nil {
			if errors.Is(err, ErrExtensionNotFound) {
				continue
			}
			return nil, err
		}
		config, version, loaded := m.transcriptDeclarations(key, source)
		if !loaded && !development {
			// Disabled installations can have no in-memory manifest. Keep their identity
			// available for inactive library descriptors and resolve errors.
			if manifest, manifestErr := LoadInstalledManifest(&info); manifestErr == nil {
				config, version = manifest.Resources.Transcript, manifest.Version
			}
		}
		if config == nil {
			continue
		}
		enabled := info.Enabled || development
		if m.registry != nil {
			enabled, err = m.registry.IsEnabledForProfileContext(
				ctx,
				key.Name,
				cmp.Or(profileID, store.DefaultProfileID),
			)
			if err != nil {
				return nil, err
			}
		}
		info.Enabled = enabled
		// Session consumers only need component declarations. The management
		// surface builds the same catalog from full manifests to include tools.
		extensions = append(extensions, &Extension{
			Info: info,
			Manifest: &Manifest{
				Name: info.Name, Version: version, Resources: ResourcesConfig{Transcript: config},
			},
		})
	}
	return extensions, nil
}

func (m *Manager) transcriptDeclarations(key, source InstanceKey) (*TranscriptConfig, string, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	ext := m.readInstanceLocked(key, source)
	if ext == nil || ext.manifest == nil {
		return nil, "", false
	}
	return cloneTranscriptConfig(ext.manifest.Resources.Transcript), ext.manifest.Version, true
}

// ValidateAgentComponentProps restricts authored values to the component's positional arguments.
func ValidateAgentComponentProps(component TranscriptComponent, raw json.RawMessage) error {
	props, err := decodeComponentProps(raw)
	if err != nil {
		return err
	}
	if err := validateAgentComponentArgs(component, props); err != nil {
		return err
	}
	return validateComponentPropsSchema(component.PropsSchema, props)
}

func validateAgentComponentArgs(component TranscriptComponent, props map[string]any) error {
	if len(component.Args) == 0 {
		return ErrComponentUnknown
	}
	for key := range props {
		if !slices.Contains(component.Args, key) {
			return fmt.Errorf("%w: property is outside the component's positional arguments", ErrComponentPropsInvalid)
		}
	}
	return nil
}
