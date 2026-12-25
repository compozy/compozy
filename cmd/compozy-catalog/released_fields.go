package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
)

// releasedFields lists the names that one released object accepts. A nil value ends the check at that name.
type releasedFields map[string]releasedFields

const releasedNameField = "name"

// releasedV3Documents freezes the v3 family. CompozyOS v0.5.5 to v0.8.17 read the live feed and refuse a
// document with a field that is not in this list. Do not add a field here: a merge of the catalog reaches
// those versions without a release. Put new data in a separate document or in a v4 family.
var releasedV3Documents = map[string]releasedFields{
	"extensions.json": {
		"manifest_version": nil,
		"generated_at":     nil,
		"entries": {
			"x-compozy":        {"category": nil, "featured": nil, "supersedes": nil},
			"compozy_category": nil,
			"featured":         nil,
			"supersedes":       nil,
			"category":         nil,
			"entry_id":         nil,
			releasedNameField:  nil,
			"description":      nil,
			"version":          nil,
			"published_at":     nil,
			"updated_at":       nil,
			"icon":             nil,
			"inputs": {
				"id":       nil,
				"prompt":   nil,
				"type":     nil,
				"required": nil,
				"default":  nil,
				"binding":  {"type": nil, releasedNameField: nil},
			},
			"install_slug":  nil,
			"artifact_url":  nil,
			"digest_sha256": nil,
			"tier":          nil,
			"author":        nil,
			"repository":    nil,
			"format":        nil,
		},
	},
	"marketplaces.json": {
		"manifest_version": nil,
		"generated_at":     nil,
		"entries":          {releasedNameField: nil, "source": nil, "description": nil, "default": nil},
	},
	"compatibility.json": {
		"feed_digest_sha256": nil,
		"minimum_versions":   nil,
	},
}

// validateReleasedV3Fields rejects a publication that a released strict reader cannot decode.
func validateReleasedV3Fields(directory string) error {
	for _, name := range slices.Sorted(maps.Keys(releasedV3Documents)) {
		path := "v3/" + name
		// #nosec G703 -- directory is the explicit catalog root selected by the publishing operator.
		raw, err := os.ReadFile(filepath.Join(directory, "v3", name))
		if err != nil {
			return fmt.Errorf("compozy-catalog: read %s: %w", path, err)
		}
		var document any
		if err := json.Unmarshal(raw, &document); err != nil {
			return fmt.Errorf("compozy-catalog: decode %s: %w", path, err)
		}
		if err := checkReleasedFields(path, document, releasedV3Documents[name]); err != nil {
			return err
		}
	}
	return nil
}

func checkReleasedFields(path string, value any, allowed releasedFields) error {
	switch typed := value.(type) {
	case []any:
		for index, item := range typed {
			if err := checkReleasedFields(fmt.Sprintf("%s[%d]", path, index), item, allowed); err != nil {
				return err
			}
		}
	case map[string]any:
		for _, name := range slices.Sorted(maps.Keys(typed)) {
			nested, released := allowed[name]
			if !released {
				return fmt.Errorf(
					"compozy-catalog: %s has the field %q, which released CompozyOS versions refuse; "+
						"put it in a separate document or in a v4 feed",
					path,
					name,
				)
			}
			if nested == nil {
				continue
			}
			if err := checkReleasedFields(path+"."+name, typed[name], nested); err != nil {
				return err
			}
		}
	}
	return nil
}
