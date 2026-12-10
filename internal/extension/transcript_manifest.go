package extensionpkg

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

const (
	transcriptComponentsFloor = extensionprotocol.TranscriptComponentsFloor
	transcriptComponentsPath  = "resources.transcript.components"
)

var (
	transcriptIDPattern   = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	transcriptNamePattern = regexp.MustCompile(`^[A-Z][A-Za-z0-9]{0,47}$`)
	transcriptArgPattern  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
)

func validateManifestTranscript(manifest *Manifest) error {
	components := make(map[string]bool)
	if config := manifest.Resources.Transcript; config != nil {
		if err := validateFeatureFloor(
			manifest.MinCompozyVersion,
			"transcript components",
			transcriptComponentsFloor,
		); err != nil {
			return err
		}
		if len(config.Components) > 64 {
			return transcriptManifestError(transcriptComponentsPath, "at most 64 components")
		}
		if len(config.Components) > 0 {
			if !providesCapability(
				manifest.Capabilities.Provides,
				extensionprotocol.CapabilityProvideTranscriptComponentProvider,
			) {
				return transcriptManifestError(transcriptComponentsPath, "requires capabilities.provides %q",
					extensionprotocol.CapabilityProvideTranscriptComponentProvider)
			}
			if _, err := toolspkg.CanonicalIDSegment(manifest.Name); err != nil {
				return transcriptManifestError("name", "cannot form an OpenUI name for transcript components")
			}
		}
		names := make(map[string]bool)
		for i, component := range config.Components {
			path := fmt.Sprintf("%s[%d]", transcriptComponentsPath, i)
			if err := validateTranscriptComponent(path, component, manifest.Capabilities.Provides); err != nil {
				return err
			}
			if names[component.Name] {
				return transcriptManifestError(path+".name", "duplicate name %q", component.Name)
			}
			if components[component.ID] {
				return transcriptManifestError(path+".id", "duplicate id %q", component.ID)
			}
			names[component.Name] = true
			components[component.ID] = true
		}
	}
	for _, name := range sortedKeys(manifest.Resources.Tools) {
		tool := manifest.Resources.Tools[name]
		if tool.ResultComponent == "" {
			continue
		}
		field := "tools." + name + ".result_component"
		if !components[tool.ResultComponent] {
			return transcriptManifestError(field, "unknown component %q", tool.ResultComponent)
		}
		if tool.Backend.Kind == string(toolspkg.BackendMCP) {
			return transcriptManifestError(field, "requires an extension-host tool")
		}
	}
	return nil
}

func validateTranscriptComponent(path string, component TranscriptComponent, provides []string) error {
	if !transcriptIDPattern.MatchString(component.ID) {
		return transcriptManifestError(path+".id", "must be a lowercase identifier, ≤ 64 chars")
	}
	if !transcriptNamePattern.MatchString(component.Name) {
		return transcriptManifestError(path+".name", "must be PascalCase, ≤ 48 chars")
	}
	if strings.TrimSpace(component.Title) == "" || utf8.RuneCountInString(component.Title) > 80 {
		return transcriptManifestError(path+".title", "must be 1–80 chars")
	}
	if utf8.RuneCountInString(component.Description) > 280 {
		return transcriptManifestError(path+".description", "must be ≤ 280 chars")
	}
	if component.Live && !providesCapability(provides, extensionprotocol.CapabilityProvideViewProvider) {
		return transcriptManifestError(
			path+".live",
			"requires capabilities.provides %q",
			extensionprotocol.CapabilityProvideViewProvider,
		)
	}
	if len(component.PropsSchema) > 16<<10 {
		return transcriptManifestError(path+".props_schema", "exceeds 16 KiB")
	}
	var schema struct {
		Type       string                     `json:"type"`
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required"`
	}
	if err := json.Unmarshal(component.PropsSchema, &schema); err != nil || schema.Type != "object" {
		return transcriptManifestError(path+".props_schema", "must be a JSON Schema object")
	}
	if _, err := compileTranscriptPropsSchema(component.PropsSchema); err != nil {
		return transcriptManifestError(path+".props_schema", "%s", err)
	}
	if len(component.Args) > 12 {
		return transcriptManifestError(path+".args", "at most 12 arguments")
	}
	if len(component.Args) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(component.Args))
	for _, arg := range component.Args {
		if !transcriptArgPattern.MatchString(arg) {
			return transcriptManifestError(
				path+".args",
				"%q is not a valid argument name (expected %s)",
				arg,
				transcriptArgPattern,
			)
		}
		if _, ok := schema.Properties[arg]; !ok {
			return transcriptManifestError(path+".args", "%q is not a props_schema property", arg)
		}
		if seen[arg] {
			return transcriptManifestError(path+".args", "duplicate argument %q", arg)
		}
		seen[arg] = true
	}
	for _, arg := range schema.Required {
		if !seen[arg] {
			return transcriptManifestError(path+".args", "required property %q missing", arg)
		}
	}
	return nil
}

func transcriptManifestError(field, format string, args ...any) error {
	return &ManifestValidationError{Field: field, Message: fmt.Sprintf(format, args...)}
}

func cloneTranscriptConfig(src *TranscriptConfig) *TranscriptConfig {
	if src == nil {
		return nil
	}
	config := &TranscriptConfig{Components: slices.Clone(src.Components)}
	for i := range config.Components {
		component := &config.Components[i]
		component.Args = slices.Clone(component.Args)
		component.PropsSchema = slices.Clone(component.PropsSchema)
	}
	return config
}

func transcriptTOMLTable(config *TranscriptConfig) (map[string]any, error) {
	components := make([]map[string]any, 0, len(config.Components))
	for _, component := range config.Components {
		schema, err := canonicalSchemaString(component.PropsSchema)
		if err != nil {
			return nil, fmt.Errorf("extension: encode transcript component %q props_schema: %w", component.ID, err)
		}
		item := map[string]any{
			"id": component.ID, "name": component.Name, "title": component.Title,
			"props_schema": schema, "live": component.Live,
		}
		putNonEmpty(item, "description", component.Description)
		putNonEmptyStrings(item, "args", component.Args)
		components = append(components, item)
	}
	return map[string]any{"components": components}, nil
}
