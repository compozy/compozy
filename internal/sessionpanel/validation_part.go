package sessionpanel

import (
	"fmt"
	"net/url"
	"slices"
	"strings"

	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
)

var headerOutcomes = []string{"delivered", "partly", "cancelled"} //nolint:misspell // Wire value of the panel contract.

func validatePresentation(presentation extensionprotocol.PanelPresentation) error {
	allowed := extensionprotocol.PanelPresentationValues()
	if presentation == "" || slices.Contains(allowed, string(presentation)) {
		return nil
	}
	return fmt.Errorf("tree.presentation: unknown value %q, use %s", presentation, strings.Join(allowed, ", "))
}

// visitParts applies the tree limits and the action bindings to the open parts.
func (v *treeValidator) visitParts(tree *extensionprotocol.Panel) error {
	for _, entry := range []struct {
		part *extensionprotocol.PanelPart
		path string
	}{{tree.Detail, "tree.detail"}, {tree.Part, "tree.part"}} {
		if entry.part == nil {
			continue
		}
		if entry.part.Ref == "" {
			return fmt.Errorf("%s.ref: required", entry.path)
		}
		for i, media := range entry.part.Media {
			if err := validatePanelAsset(media.Asset, fmt.Sprintf("%s.media[%d].asset", entry.path, i)); err != nil {
				return err
			}
		}
		if err := v.visitBlocks(entry.part.Blocks, entry.path+".blocks"); err != nil {
			return err
		}
	}
	return nil
}

// validateHeaderResult keeps the result of a run on the header block that defines it.
func validateHeaderResult(block *extensionprotocol.PanelBlock, path string) error {
	// A root header can omit its type. Other blocks without a type are already refused.
	if block.Type != "" && block.Type != "header" {
		if block.Outcome != "" || block.Proof != "" || len(block.Links) != 0 ||
			block.StartedAt != "" || block.EndedAt != "" {
			return fmt.Errorf(
				"%s: only a header block accepts outcome, proof, links, started_at and ended_at", path,
			)
		}
		return nil
	}
	if block.Outcome != "" && !slices.Contains(headerOutcomes, block.Outcome) {
		return fmt.Errorf(
			"%s.outcome: unknown value %q, use %s", path, block.Outcome, strings.Join(headerOutcomes, ", "),
		)
	}
	for i, link := range block.Links {
		if link.Label == "" || !validResultURL(link.URL) {
			return fmt.Errorf("%s.links[%d]: expected a label and an http or https URL", path, i)
		}
	}
	return nil
}

// validResultURL accepts an external web address. The host opens it outside the app.
func validResultURL(raw string) bool {
	// Browser URL parsing normalizes backslashes and control characters, so refuse them here.
	if strings.TrimSpace(raw) != raw || strings.ContainsAny(raw, "\\\t\r\n") {
		return false
	}
	target, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return (target.Scheme == "http" || target.Scheme == "https") && target.Hostname() != "" && target.User == nil
}
