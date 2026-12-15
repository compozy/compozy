package extensionpkg

import (
	"fmt"
	"slices"

	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func cloneSessionPanels(source []extensionprotocol.SessionPanelManifest) []extensionprotocol.SessionPanelManifest {
	result := slices.Clone(source)
	for i := range result {
		if match := result[i].Activation; match != nil {
			activation := *match
			activation.Annotation.Kinds = slices.Clone(match.Annotation.Kinds)
			result[i].Activation = &activation
		}
	}
	return result
}

func validateManifestSessionPanels(manifest *Manifest) error {
	if len(manifest.Resources.SessionPanels) == 0 {
		return nil
	}
	tools, err := ResolveManifestToolDescriptors(manifest)
	if err != nil {
		return err
	}
	byID := make(map[string]toolspkg.Tool, len(tools))
	for i := range tools {
		tool := &tools[i].Tool
		byID[tool.ID.String()] = *tool
	}
	seen := make(map[string]struct{})
	for i, panel := range manifest.Resources.SessionPanels {
		path := fmt.Sprintf("resources.session_panels[%d]", i)
		if err := validateSessionPanelDeclaration(path, panel, seen); err != nil {
			return err
		}
		tool, exists := byID[panel.Source.Tool]
		if !exists {
			return cmdPaletteUnknownRef(path+".source.tool", "tool", panel.Source.Tool)
		}
		if tool.OperatorOnly {
			return cmdPaletteManifestError(path+".source.tool", panel.Source.Tool, "requires a local operator")
		}
		if tool.Risk != toolspkg.RiskRead || !tool.ReadOnly || tool.Destructive ||
			tool.OpenWorld || tool.RequiresInteraction {
			return cmdPaletteManifestError(path+".source.tool", panel.Source.Tool, "is not read-only")
		}
		if panel.Program &&
			!slices.Contains(manifest.Capabilities.Provides, string(extensionprotocol.CapabilityProvideViewProvider)) {
			return cmdPaletteManifestError(path+".program", "", "requires the view.provider capability")
		}
	}
	return nil
}

func validateSessionPanelDeclaration(
	path string,
	panel extensionprotocol.SessionPanelManifest,
	seen map[string]struct{},
) error {
	if _, exists := seen[panel.ID]; exists {
		return cmdPaletteManifestError(path+".id", "", fmt.Sprintf("duplicate id %q", panel.ID))
	}
	if err := validateCmdPaletteLocalID(path+".id", panel.ID, seen); err != nil {
		return err
	}
	switch panel.Kind {
	case "app":
		return cmdPaletteManifestError(path+".kind", "", `"app" is reserved and not supported in this release`)
	case "", "blocks":
	default:
		return cmdPaletteManifestError(path+".kind", panel.Kind, "must be blocks")
	}
	if err := validateCmdPaletteText(path+".title", panel.Title, cmdPaletteTitleMaxRunes); err != nil {
		return err
	}
	if panel.Icon == "" {
		return cmdPaletteManifestError(path+".icon", "", "required")
	}
	if !cmdPaletteIconPattern.MatchString(panel.Icon) {
		return cmdPaletteManifestError(path+".icon", panel.Icon, "must be a lowercase icon token")
	}
	if panel.Activation == nil {
		return cmdPaletteManifestError(path+".activation", "", "required")
	}
	if panel.Activation.Annotation.Namespace == "" || len(panel.Activation.Annotation.Kinds) == 0 {
		return cmdPaletteManifestError(path+".activation.annotation", "", "namespace and kinds are required")
	}
	if panel.Source.Tool == "" {
		return cmdPaletteManifestError(path+".source.tool", "", "required")
	}
	return nil
}
