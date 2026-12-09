package transcriptblock

import (
	"maps"
	"slices"
	"strconv"
)

const columnKindText = "text"

var tableProps = object("columns rows", map[string]rule{
	propColumns: array(object("key label", map[string]rule{
		"key": textValue, propLabel: textValue, "align": oneOf("left", "right", "center"),
		propKind:   oneOf(columnKindText, "number", "delta", "badge", "bar", "sparkline", "person", "link", "date"),
		propFormat: format,
	}), 0, 0),
	"rows": array(scalar[map[string]any]("object"), 0, 0), "totals": scalar[map[string]any]("object"),
	"highlight": nonNegativeInt, propOverflow: nonNegativeInt,
})

var (
	tableRow        = object("cells", map[string]rule{"cells": scalar[map[string]any]("object")})
	tableStatusCell = object("text tone", map[string]rule{propText: textValue, "tone": badgeTone})
	tablePersonCell = object(propText, map[string]rule{propText: textValue, propImage: https})
	tableLinkCell   = object("text url", map[string]rule{propText: textValue, propURL: https})
	tableSparkline  = array(numberValue, 0, 60)
)

func validateTable(v *validation, path string, value any) error {
	if err := tableProps(v, path, value); err != nil {
		return err
	}
	props := valueAs[map[string]any](value)
	columns := make(map[string]string)
	for _, item := range valueAs[[]any](props[propColumns]) {
		column := valueAs[map[string]any](item)
		key := valueAs[string](column["key"])
		kind := valueAs[string](column[propKind])
		columns[key] = kind
	}
	rows := valueAs[[]any](props["rows"])
	for index, row := range rows {
		if err := v.tableRow(path+"/rows/"+strconv.Itoa(index), row, columns); err != nil {
			return err
		}
	}
	if totals, ok := props["totals"]; ok {
		if err := v.tableRow(path+"/totals", totals, columns); err != nil {
			return err
		}
	}
	if highlight, ok := props["highlight"].(float64); ok && highlight >= float64(len(rows)) {
		return invalid(path+"/highlight", "must identify a row")
	}
	return nil
}

func (v *validation) tableRow(path string, value any, columns map[string]string) error {
	if err := tableRow(v, path, value); err != nil {
		return err
	}
	row := valueAs[map[string]any](value)
	cells := valueAs[map[string]any](row["cells"])
	for _, key := range slices.Sorted(maps.Keys(cells)) {
		cell := cells[key]
		cellPath := fieldPath(path+"/cells", key)
		var check rule
		switch columns[key] {
		case "sparkline":
			check = tableSparkline
		case "person":
			check = tablePersonCell
		case "link":
			check = tableLinkCell
		default:
			if _, ok := cell.(map[string]any); ok {
				check = tableStatusCell
			} else {
				check = textOrNumber
			}
		}
		if err := check(v, cellPath, cell); err != nil {
			return err
		}
	}
	return nil
}

var actionFields = map[ActionKind]map[string]rule{
	ActionTool:          {"tool": textValue, "input": scalar[map[string]any]("object")},
	ActionURL:           {propURL: https},
	ActionCopy:          {propContent: textValue},
	ActionNavigate:      {"app": textValue},
	ActionPromptSession: {propContent: textValue},
	ActionHandler:       {"handler": textValue},
}

func validateAction(v *validation, path string, value any) error {
	item, ok := value.(map[string]any)
	if !ok {
		return invalid(path, "expected object")
	}
	kind := valueAs[string](item[propKind])
	specific, ok := actionFields[ActionKind(kind)]
	if !ok {
		return invalid(fieldPath(path, propKind), "unknown action kind")
	}
	if !v.options.AllowHandlers && ActionKind(kind) == ActionHandler {
		return invalid(fieldPath(path, propKind), "handler actions require a live frame")
	}
	fields := map[string]rule{
		"id": textValue, "title": textValue, propKind: stringValue, propIcon: textValue,
		"primary": boolValue, "destructive": boolValue,
	}
	maps.Copy(fields, specific)
	for _, key := range slices.Sorted(maps.Keys(specific)) {
		if _, exists := item[key]; !exists {
			return invalid(fieldPath(path, key), "is required")
		}
	}
	if err := object("id title", fields)(v, path, value); err != nil {
		return err
	}
	id := valueAs[string](item["id"])
	if id == "" {
		return invalid(path+"/id", "is required")
	}
	if _, exists := v.actions[id]; exists {
		return invalid(path+"/id", "duplicate action id")
	}
	v.actions[id] = struct{}{}
	return nil
}
