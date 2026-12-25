package components

import (
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	extensionpkg "github.com/compozy/compozy/internal/extension"
)

const (
	openUIRoot          = "Card"
	schemaPropertiesKey = "properties"
	catalogBudget       = 8 << 10
)

type Library struct {
	Root          string
	LibrarySchema json.RawMessage
	Components    []LibraryComponent
}

type LibraryComponent struct {
	OpenUIName string
	ID         string
	Title      string
	Args       []string
	Live       bool
	Status     contract.ExtensionComponentStatus
}

type CatalogEntry struct {
	contract.ExtensionComponentListItem
	Definition       extensionpkg.TranscriptComponent
	ExtensionVersion string
}

type Catalog []CatalogEntry

func BuildCatalog(extensions []*extensionpkg.Extension, profileName string) (Catalog, error) {
	catalog := make(Catalog, 0)
	names := make(map[string]int)
	for _, ext := range extensions {
		if ext.Manifest == nil || ext.Manifest.Resources.Transcript == nil {
			continue
		}
		items, err := extensionpkg.DescribeTranscriptComponents(ext.Manifest, profileName)
		if err != nil {
			return nil, err
		}
		for i, item := range items {
			if ext.Info.Enabled {
				names[item.OpenUIName]++
			} else {
				item.Status = contract.ExtensionComponentInactive
			}
			catalog = append(catalog, CatalogEntry{
				ExtensionComponentListItem: item, Definition: ext.Manifest.Resources.Transcript.Components[i],
				ExtensionVersion: ext.Manifest.Version,
			})
		}
	}
	for i := range catalog {
		entry := &catalog[i]
		if entry.Status == contract.ExtensionComponentOK && names[entry.OpenUIName] > 1 {
			entry.Status = contract.ExtensionComponentConflict
		}
	}
	slices.SortFunc(catalog, func(a, b CatalogEntry) int { return strings.Compare(a.ID, b.ID) })
	return catalog, nil
}

func (c Catalog) AgentComponents() Catalog {
	entries := make(Catalog, 0, len(c))
	for _, entry := range c {
		if entry.agentCallable() {
			entries = append(entries, entry)
		}
	}
	return entries
}

func (entry CatalogEntry) agentCallable() bool {
	return entry.Status == contract.ExtensionComponentOK && len(entry.Args) != 0
}

type catalogSource interface {
	TranscriptComponentExtensions(context.Context, string, string) ([]*extensionpkg.Extension, error)
}

func (s *Service) catalog(ctx context.Context, workspaceID, profileID string) (Catalog, error) {
	source, ok := s.renderer().(catalogSource)
	if !ok {
		return nil, nil
	}
	extensions, err := source.TranscriptComponentExtensions(ctx, workspaceID, profileID)
	if err != nil {
		return nil, err
	}
	return buildSessionCatalog(extensions)
}

func buildSessionCatalog(extensions []*extensionpkg.Extension) (Catalog, error) {
	catalog, err := BuildCatalog(extensions, "")
	if err != nil {
		return nil, err
	}
	// Session-facing signatures are alphabetical by OpenUI name. Preserve the
	// management catalog's ID order for descriptors with the same name.
	slices.SortStableFunc(catalog, func(a, b CatalogEntry) int {
		return strings.Compare(a.OpenUIName, b.OpenUIName)
	})
	return catalog, nil
}

func (s *Service) Library(ctx context.Context, workspaceID, profileID string) (Library, error) {
	catalog, err := s.catalog(ctx, workspaceID, profileID)
	if err != nil {
		return Library{}, err
	}
	return catalog.library()
}

func (c Catalog) library() (Library, error) {
	defs := make(map[string]jsontext.Value, len(openUIBuiltins)+len(c))
	response := Library{
		Root: openUIRoot, Components: make([]LibraryComponent, 0),
	}
	for _, builtin := range openUIBuiltins {
		schema, err := builtin.schema()
		if err != nil {
			return response, err
		}
		defs[builtin.name] = schema
	}
	for _, component := range c {
		if len(component.Args) == 0 || component.Status == contract.ExtensionComponentConflict {
			continue
		}
		if component.agentCallable() {
			schema, err := orderedComponentSchema(component.Definition.PropsSchema, component.Args)
			if err != nil {
				return response, fmt.Errorf("components: library schema for %s: %w", component.ID, err)
			}
			defs[component.OpenUIName] = schema
		}
		response.Components = append(response.Components, LibraryComponent{
			ID:         component.ID,
			OpenUIName: component.OpenUIName,
			Title:      component.Title,
			Args:       component.Args,
			Live:       component.Live,
			Status:     component.Status,
		})
	}
	raw, err := jsonv2.Marshal(map[string]any{"$defs": defs}, jsonv2.Deterministic(true))
	response.LibrarySchema = raw
	return response, err
}

func orderedComponentSchema(raw []byte, args []string) (jsontext.Value, error) {
	var schema map[string]jsontext.Value
	if err := jsonv2.Unmarshal(raw, &schema); err != nil {
		return nil, err
	}
	var properties map[string]jsontext.Value
	if err := jsonv2.Unmarshal(schema[schemaPropertiesKey], &properties); err != nil {
		return nil, err
	}
	ordered := []byte{'{'}
	for i, arg := range args {
		if i > 0 {
			ordered = append(ordered, ',')
		}
		// Manifest validation limits argument names to ASCII identifiers.
		ordered = append(ordered, '"')
		ordered = append(ordered, arg...)
		ordered = append(ordered, '"', ':')
		ordered = append(ordered, properties[arg]...)
	}
	schema[schemaPropertiesKey] = append(ordered, '}')
	return jsonv2.Marshal(schema, jsonv2.Deterministic(true))
}

func (s *Service) CatalogPrompt(ctx context.Context, workspaceID, profileID string) (string, error) {
	catalog, err := s.catalog(ctx, workspaceID, profileID)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", ctxErr
		}
		s.logger.WarnContext(ctx, "extension components unavailable in startup catalog",
			"workspace_id", workspaceID, "profile_id", profileID, "error", err)
	}
	return catalog.prompt(), nil
}

func (c Catalog) prompt() string {
	const closing = "</compozy-component-catalog>"
	var text strings.Builder
	text.WriteString("<compozy-component-catalog>\n")
	text.WriteString(
		"Use an openui fenced block for a structured summary. Write name = Component(args…) on each line. ",
	)
	text.WriteString(
		"Start with root, the entry point. Arguments are positional. Use null to skip an optional position.\n",
	)
	text.WriteString("```openui\nroot = Card(\"Release\", [Stat(\"Merged PRs\", \"12\")])\n```\n")
	text.WriteString("Use Link and Copy for actions and HTTPS URLs for images. ")
	text.WriteString("Query, Mutation, @ actions and $ state are unavailable.\n\n")
	// The limits belong to the renderer in packages/ui/src/lib/mermaid-renderer.ts.
	text.WriteString("Use a mermaid fenced block for a diagram of up to 50,000 characters and 500 edges. ")
	text.WriteString("A diagram cannot load an image or another address. If it tries, the chat shows its source.\n\n")
	text.WriteString("Built-in components\n")
	for _, builtin := range openUIBuiltins {
		fmt.Fprintf(&text, "- %s(%s)\n", builtin.name, strings.Join(builtin.args(), ", "))
	}
	text.WriteString(openUIStructuredArgs)

	lines := make([]string, 0, len(c))
	escapeMarkup := strings.NewReplacer("<", "\\u003c", ">", "\\u003e")
	for _, component := range c {
		if component.agentCallable() {
			line := fmt.Sprintf("- %s(%s)", component.OpenUIName, strings.Join(component.Args, ", "))
			if description := component.Description; description != "" {
				// Keep extension text within its own quoted description.
				line += " " + escapeMarkup.Replace(fmt.Sprintf("%q", description))
			}
			lines = append(lines, line+"\n")
		}
	}
	if len(lines) > 0 {
		text.WriteString("\nExtension components\n")
	}
	for i, line := range lines {
		remaining := fmt.Sprintf("%d more components available via the library route\n", len(lines)-i)
		reserved := len(closing)
		if i+1 < len(lines) {
			reserved += len(remaining)
		}
		if text.Len()+len(line)+reserved > catalogBudget {
			text.WriteString(remaining)
			break
		}
		text.WriteString(line)
	}
	text.WriteString(closing)
	return text.String()
}
