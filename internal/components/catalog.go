package components

import (
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	extensionpkg "github.com/compozy/compozy/internal/extension"
)

type CatalogEntry struct {
	contract.ExtensionComponentListItem
	Definition extensionpkg.TranscriptComponent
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
		if entry.Status == contract.ExtensionComponentOK && len(entry.Args) != 0 {
			entries = append(entries, entry)
		}
	}
	return entries
}
