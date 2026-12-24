package sessionpanel

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/cmdpalette"
	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

const ProtocolVersion = 1

const (
	attentionBlockType = "attention"
	textFieldType      = "text"
	feedBlockType      = "feed"
	listBlockType      = "list"
)

var legacyBlockTypes = []string{
	"header", "tabs", "section", "banner", "split", "metric_grid", "progress", listBlockType,
	feedBlockType, "timeline", "graph", "media_strip", "compare", "text", "form", "action",
	"menu", "composer", attentionBlockType, "empty",
}

var blockTypes = slices.Concat(legacyBlockTypes, slices.Sorted(maps.Keys(panelVisualizations)))

func HostCapabilities(blocks, capabilities []string) extensionprotocol.PanelHostCapabilities {
	if blocks == nil {
		blocks = blockTypes
	}
	return extensionprotocol.PanelHostCapabilities{
		ProtocolVersion: ProtocolVersion,
		Blocks: slices.DeleteFunc(slices.Clone(blocks), func(block string) bool {
			return !slices.Contains(blockTypes, block)
		}),
		Capabilities: slices.DeleteFunc(slices.Clone(capabilities), func(capability string) bool {
			return capability != cmdpalette.ViewCapabilityResync && capability != cmdpalette.ViewCapabilityCollection &&
				capability != cmdpalette.ViewCapabilityPortuguese
		}),
	}
}

type binding struct {
	action extensionprotocol.PanelAction
	fields map[string]extensionprotocol.PanelField
}

type treeValidator struct {
	extension string
	bindings  map[string]binding
	blocks    int
	tabs      int
}

func validateTree(tree *extensionprotocol.Panel, extension string) (map[string]binding, error) {
	if tree == nil {
		return nil, fmt.Errorf("tree: required")
	}
	wire, err := json.Marshal(tree)
	if err != nil {
		return nil, fmt.Errorf("tree: %w", err)
	}
	if len(wire) > 256<<10 {
		return nil, fmt.Errorf("tree: panel exceeds 256 KiB")
	}
	if tree.ProtocolVersion != 0 && tree.ProtocolVersion != ProtocolVersion {
		return nil, protocolMismatch(tree.ProtocolVersion)
	}
	if err := validatePresentation(tree.Presentation); err != nil {
		return nil, err
	}
	validator := treeValidator{extension: extension, bindings: make(map[string]binding)}
	if tree.Header != nil {
		if err := validator.block(tree.Header, "tree.header"); err != nil {
			return nil, err
		}
	}
	if err := validator.visitTabs(tree.Tabs, "tree.tabs"); err != nil {
		return nil, err
	}
	if focus := tree.Focus; focus != nil && (focus.Ref <= 0 ||
		!slices.ContainsFunc(tree.Tabs, func(tab extensionprotocol.PanelTab) bool { return tab.ID == focus.Tab })) {
		return nil, fmt.Errorf("tree.focus: expected a root tab and a positive message number")
	}
	if err := validator.visitBlocks(tree.Blocks, "tree.blocks"); err != nil {
		return nil, err
	}
	return validator.bindings, validator.visitParts(tree)
}

func (v *treeValidator) visitTabs(tabs []extensionprotocol.PanelTab, path string) error {
	v.tabs += len(tabs)
	if v.tabs > 8 {
		return fmt.Errorf("%s: panel exceeds 8 tabs", path)
	}
	seen := make(map[string]struct{}, len(tabs))
	for i, tab := range tabs {
		if _, exists := seen[tab.ID]; exists || tab.ID == "" || tab.Title == "" {
			return fmt.Errorf("%s[%d]: requires a unique id and a title", path, i)
		}
		seen[tab.ID] = struct{}{}
		if tab.Deferred && len(tab.Blocks) != 0 {
			return fmt.Errorf("%s[%d].blocks: a deferred tab has no blocks", path, i)
		}
		if err := v.visitBlocks(tab.Blocks, fmt.Sprintf("%s[%d].blocks", path, i)); err != nil {
			return err
		}
	}
	return nil
}

func (v *treeValidator) visitBlocks(blocks []extensionprotocol.PanelBlock, path string) error {
	for i := range blocks {
		if err := v.block(&blocks[i], fmt.Sprintf("%s[%d]", path, i)); err != nil {
			return err
		}
	}
	return nil
}

func (v *treeValidator) block(block *extensionprotocol.PanelBlock, path string) error {
	v.blocks++
	if v.blocks > 1500 {
		return fmt.Errorf("%s: panel exceeds 1500 blocks", path)
	}
	if err := validateVisualizationBlock(block, path); err != nil {
		return err
	}
	if block.Fallback != nil {
		if err := v.block(block.Fallback, path+".fallback"); err != nil {
			return err
		}
	}
	if block.Type == "" && path != "tree.header" {
		return fmt.Errorf("%s.type: required", path)
	}
	if err := validateBlockContent(block, path); err != nil {
		return err
	}
	if err := validatePresentationHints(block, path); err != nil {
		return err
	}
	if err := v.blockActions(block, path); err != nil {
		return err
	}
	if err := v.visitTabs(block.Tabs, path+".tabs"); err != nil {
		return err
	}
	for _, entry := range []struct {
		blocks []extensionprotocol.PanelBlock
		field  string
	}{{block.Blocks, "blocks"}, {block.Primary, "primary"}, {block.Secondary, "secondary"}} {
		if err := v.visitBlocks(entry.blocks, path+"."+entry.field); err != nil {
			return err
		}
	}
	rows := 0
	for i, group := range block.Groups {
		if err := v.visitRows(group.Rows, fmt.Sprintf("%s.groups[%d].rows", path, i), &rows); err != nil {
			return err
		}
	}
	return nil
}

func validateNodeLinks(block *extensionprotocol.PanelBlock, path string) error {
	for _, group := range []struct {
		field string
		nodes []extensionprotocol.PanelNode
	}{{"nodes", block.Nodes}, {"lanes", block.Lanes}, {"columns", block.Columns}} {
		for i, node := range group.nodes {
			if !validPanelLink(node.Link) {
				return fmt.Errorf("%s.%s[%d].link: %s", path, group.field, i, panelLinkRequirement)
			}
		}
	}
	return nil
}

func validateBlockContent(block *extensionprotocol.PanelBlock, path string) error {
	if err := validateNodeLinks(block, path); err != nil {
		return err
	}
	if block.Attention != nil {
		return fmt.Errorf("%s.attention: supplied by the host", path)
	}
	if len(block.Items) > panelItemLimit || len(block.Sessions) > panelItemLimit {
		return fmt.Errorf("%s: window exceeds %d items or session bindings", path, panelItemLimit)
	}
	if block.Type == feedBlockType && (block.ID == "" || block.Window == nil) {
		return fmt.Errorf("%s: feed requires id and window", path)
	}
	if err := validateSpans(block.Spans, path+".spans"); err != nil {
		return err
	}
	for i, item := range block.Items {
		if err := validateSpans(item.Spans, fmt.Sprintf("%s.items[%d].spans", path, i)); err != nil {
			return err
		}
		for _, media := range item.Media {
			if err := validatePanelAsset(media.Asset, path+".items.media.asset"); err != nil {
				return err
			}
		}
	}
	for _, series := range block.Series {
		if err := validateMediaSeries(series, path); err != nil {
			return err
		}
	}
	for _, media := range []*extensionprotocol.PanelMedia{block.Before, block.After} {
		if media != nil {
			if err := validatePanelAsset(media.Asset, path+".asset"); err != nil {
				return err
			}
		}
	}
	return nil
}

// validatePresentationHints keeps each presentation hint on the block type that defines it.
func validatePresentationHints(block *extensionprotocol.PanelBlock, path string) error {
	if block.Roster && block.Type != listBlockType {
		return fmt.Errorf("%s.roster: only a list block accepts roster", path)
	}
	if block.Rail && block.Type != feedBlockType {
		return fmt.Errorf("%s.rail: only a feed block accepts rail", path)
	}
	return validateHeaderResult(block, path)
}

func validateMediaSeries(series extensionprotocol.PanelMediaSeries, path string) error {
	for _, media := range series.Items {
		if err := validatePanelAsset(media.Asset, path+".series.items.asset"); err != nil {
			return err
		}
	}
	if len(series.Originals) != 0 && len(series.Originals) != len(series.Items) {
		return fmt.Errorf("%s: originals must match the media items", path)
	}
	for _, asset := range series.Originals {
		if err := validatePanelAsset(asset, path+".series.originals"); err != nil {
			return err
		}
	}
	return nil
}

func validatePanelAsset(asset, path string) error {
	if asset == "" || asset == "." || asset == ".." || strings.ContainsAny(asset, "/\\:%?#") {
		return fmt.Errorf("%s: expected a local asset id", path)
	}
	return nil
}

func validateSpans(spans []extensionprotocol.PanelSpan, path string) error {
	for i, span := range spans {
		if span.Type != "link" {
			continue
		}
		u, err := url.Parse(span.URL)
		if err != nil || u == nil || u.Host != "" || u.IsAbs() ||
			!strings.HasPrefix(span.URL, "/") || strings.HasPrefix(span.URL, "//") || strings.Contains(span.URL, "\\") {
			return fmt.Errorf("%s[%d].url: expected a same-origin path", path, i)
		}
	}
	return nil
}

func (v *treeValidator) visitRows(rows []extensionprotocol.PanelRow, path string, count *int) error {
	*count += len(rows)
	if *count > 200 {
		return fmt.Errorf("%s: list window exceeds 200 rows", path)
	}
	for i, row := range rows {
		rowPath := fmt.Sprintf("%s[%d]", path, i)
		if row.Session != nil {
			return fmt.Errorf("%s.session: set by the host", rowPath)
		}
		if err := v.actions(row.Actions, rowPath+".actions"); err != nil {
			return err
		}
		if err := v.visitBlocks(row.Detail, rowPath+".detail"); err != nil {
			return err
		}
		if err := v.visitRows(row.Children, rowPath+".children", count); err != nil {
			return err
		}
	}
	return nil
}

func (v *treeValidator) blockActions(block *extensionprotocol.PanelBlock, path string) error {
	if err := v.actions(block.Actions, path+".actions"); err != nil {
		return err
	}
	if err := v.actions(block.Menu, path+".menu"); err != nil {
		return err
	}
	if block.Tool != "" {
		if block.Type != "action" && block.Type != "menu" {
			return fmt.Errorf("%s.tool: allowed only on an action or menu", path)
		}
		if err := v.bind(extensionprotocol.PanelAction{
			ID: block.ID, Label: block.Label, Tool: block.Tool,
			Input: block.Input, Confirm: block.Confirm, Tone: block.Tone,
		}, nil, path); err != nil {
			return err
		}
	}
	if block.Action != nil {
		if err := v.bind(*block.Action, nil, path+".action"); err != nil {
			return err
		}
	}
	for i, item := range block.Items {
		if err := v.actions(item.Actions, fmt.Sprintf("%s.items[%d].actions", path, i)); err != nil {
			return err
		}
	}
	fields, err := submitFields(block, path)
	if err != nil || block.Submit == nil {
		return err
	}
	return v.bind(block.Submit.Action, fields, path+".submit.action")
}

func submitFields(block *extensionprotocol.PanelBlock, path string) ([]extensionprotocol.PanelField, error) {
	switch block.Type {
	case "form":
		if block.Submit != nil {
			return block.Fields, nil
		}
	case "composer":
		if block.Submit != nil && block.Submit.Field != "" {
			return []extensionprotocol.PanelField{{ID: block.Submit.Field, Type: textFieldType, Required: true}}, nil
		}
	default:
		if block.Submit == nil {
			return nil, nil
		}
	}
	return nil, fmt.Errorf("%s.submit: requires a form action or a composer action and field", path)
}

func (v *treeValidator) actions(actions []extensionprotocol.PanelAction, path string) error {
	for i, action := range actions {
		if err := v.bind(action, nil, fmt.Sprintf("%s[%d]", path, i)); err != nil {
			return err
		}
	}
	return nil
}

func (v *treeValidator) bind(
	action extensionprotocol.PanelAction, fields []extensionprotocol.PanelField, path string,
) error {
	namespace, err := toolspkg.CanonicalToolID("ext", v.extension)
	if err != nil {
		return err
	}
	publisher := namespace.String() + "__"
	if local, ok := strings.CutPrefix(
		action.Tool,
		publisher,
	); !ok || local == "" ||
		toolspkg.ToolID(action.Tool).Validate() != nil {
		return fmt.Errorf("%s.tool: must be a tool of extension %q", path, v.extension)
	}
	if action.ID == "" || action.Label == "" {
		return fmt.Errorf("%s: action requires id and label", path)
	}
	if _, exists := v.bindings[action.ID]; exists {
		return fmt.Errorf("%s.id: duplicate action id %q", path, action.ID)
	}
	if action.Confirm != nil &&
		(action.Confirm.Title == "" || action.Confirm.Body == "" || action.Confirm.ActionLabel == "") {
		return fmt.Errorf("%s.confirm: requires title, body and action_label", path)
	}
	declared, err := bindFields(action, fields, path)
	if err != nil {
		return err
	}
	v.bindings[action.ID] = binding{action: action, fields: declared}
	return nil
}

func bindFields(
	action extensionprotocol.PanelAction, fields []extensionprotocol.PanelField, path string,
) (map[string]extensionprotocol.PanelField, error) {
	result := make(map[string]extensionprotocol.PanelField, len(fields))
	for _, field := range fields {
		if field.ID == "" || !slices.Contains(action.Fields, field.ID) {
			return nil, fmt.Errorf("%s.fields: field %q must be declared by the action", path, field.ID)
		}
		if _, exists := result[field.ID]; exists || action.Input[field.ID] != nil {
			return nil, fmt.Errorf("%s.fields: field %q overlaps another field or bound input", path, field.ID)
		}
		switch field.Type {
		case textFieldType, "number", "toggle", "select", "runtime":
		default:
			return nil, fmt.Errorf("%s.fields: unknown type %q", path, field.Type)
		}
		if len(field.Default) != 0 && !validField(field, field.Default) {
			return nil, fmt.Errorf("%s.fields: invalid default for %q", path, field.ID)
		}
		result[field.ID] = field
	}
	if len(result) != len(action.Fields) {
		return nil, fmt.Errorf("%s.fields: each field must belong to the form or composer", path)
	}
	return result, nil
}

func validField(field extensionprotocol.PanelField, raw json.RawMessage) bool {
	if string(raw) == "null" || len(raw) == 0 {
		return false
	}
	switch field.Type {
	case "toggle":
		var value bool
		return json.Unmarshal(raw, &value) == nil
	case "number":
		var value float64
		return json.Unmarshal(raw, &value) == nil
	case "runtime":
		var value map[string]json.RawMessage
		return json.Unmarshal(raw, &value) == nil && len(value) > 0
	default:
		var value string
		return json.Unmarshal(raw, &value) == nil && (!field.Required || strings.TrimSpace(value) != "") &&
			(field.Type != "select" || slices.Contains(field.Options, value))
	}
}

func (c Contribution) validateTree(tree *extensionprotocol.Panel) (map[string]binding, error) {
	bindings, err := validateTree(tree, c.Extension)
	if err != nil {
		return nil, err
	}
	for id, bound := range bindings {
		if err := c.validateBinding(bound); err != nil {
			return nil, fmt.Errorf("tree.actions[%q]: %w", id, err)
		}
	}
	return bindings, nil
}

func (c Contribution) validateBinding(bound binding) error {
	if c.Tools == nil {
		return nil
	}
	destructive, exists := c.Tools[bound.action.Tool]
	if !exists {
		return fmt.Errorf("tool %q is unavailable in the panel's extension and profile", bound.action.Tool)
	}
	if destructive && bound.action.Confirm == nil {
		return fmt.Errorf("tool %q requires a confirmation binding", bound.action.Tool)
	}
	return nil
}
