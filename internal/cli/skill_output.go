package cli

import (
	"cmp"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
)

const (
	skillOutputActionValue      = "Action"
	skillOutputDescriptionValue = "Description"
	skillOutputEnabledValue     = authoredContextEnabledValue
	skillOutputActiveValue      = "Active"
	skillOutputInactiveValue    = "Inactive reason"
	skillOutputPathValue        = "Path"
	skillOutputStatusValue      = "Status"
	skillOutputValueValue       = "Value"
	skillOutputActionKey        = authoredContextActionKey
	skillOutputDescriptionKey   = "description"
	skillOutputEnabledKey       = automationEnabledKey
	skillOutputActiveKey        = authoredContextActiveKey
	skillOutputInactiveKey      = "inactive_reason"
	skillOutputPathKey          = cliPathKey
	skillOutputStatusKey        = automationStatusKey
	skillOutputValueKey         = "value"
)

func renderSkillInfoTranscript(item skillInfoItem) string {
	rows := []struct {
		label string
		value string
	}{
		{label: cliNameHeader, value: stringOrDash(item.Name)},
		{label: cliSourceHeader, value: stringOrDash(OutputHuman.skillSource(item.Source))},
		{label: "PATH", value: stringOrDash(item.Path)},
	}
	if len(item.Exposures) == 0 {
		rows = append(rows, struct {
			label string
			value string
		}{label: "EXPOSED TO", value: humanLabel("— none —")})
	} else {
		for index, exposure := range item.Exposures {
			label := ""
			if index == 0 {
				label = "EXPOSED TO"
			}
			rows = append(rows, struct {
				label string
				value string
			}{label: label, value: fmt.Sprintf(
				"%s → %s (%s)", exposure.Target, exposure.Path, OutputHuman.skillExposureStatusLabel(exposure.Status),
			)})
		}
	}
	lines := make([]string, 0, len(rows))
	for _, row := range rows {
		lines = append(lines, fmt.Sprintf("%-10s   %s", humanLabel(row.label), row.value))
	}
	return strings.Join(lines, "\n")
}

func (format OutputFormat) skillSource(source string) string {
	if format == OutputHuman && usePortuguese() {
		if label, ok := portugueseOutput()["skill_source."+source]; ok {
			return label
		}
	}
	return source
}

func (format OutputFormat) skillExposureStatusLabel(status contract.SkillExposureStatus) string {
	trimmed := strings.TrimSpace(string(status))
	switch trimmed {
	case string(contract.SkillExposureStatusMissing):
		return format.label("missing — re-expose repairs")
	case string(contract.SkillExposureStatusBroken):
		return format.label("broken — unexpose or re-expose repairs")
	case string(contract.SkillExposureStatusForeignConflict):
		return format.label("foreign conflict — not our link; no action")
	case string(contract.SkillExposureStatusHealthy):
		return format.label(skillExposureHealthyStatus)
	default:
		return strings.ReplaceAll(trimmed, "_", " ")
	}
}

func skillListBundle(items []skillListItem) outputBundle {
	bundle := listBundle(
		items,
		items,
		"",
		[]string{
			automationNameValue,
			authoredContextSourceValue,
			cliOriginValue,
			skillOutputDescriptionValue,
		},
		"skills",
		[]string{
			automationNameKey,
			skillOutputDescriptionKey,
			automationSourceKey,
			cliOriginKey,
			skillOutputEnabledKey,
			skillOutputActiveKey,
			skillOutputInactiveKey,
		},
		func(item skillListItem) []string {
			return []string{
				stringOrDash(item.Name),
				stringOrDash(item.Source),
				stringOrDash(item.Origin),
				stringOrDash(item.Description),
			}
		},
		func(item skillListItem) []string {
			return []string{
				item.Name,
				item.Description,
				item.Source,
				item.Origin,
				strconv.FormatBool(item.Enabled),
				strconv.FormatBool(item.Activation.Active),
				skillInactiveReason(item.Activation),
			}
		},
	)
	bundle.human = func() (string, error) {
		return renderSkillListTranscript(items), nil
	}
	return bundle
}

func renderSkillListTranscript(items []skillListItem) string {
	rows := make([][]string, 0, len(items)+1)
	rows = append(rows, []string{
		humanLabel(
			cliNameHeader,
		),
		humanState("skill_list.", cliSourceHeader),
		humanLabel(cliOriginHeader),
		humanLabel("DESCRIPTION"),
	})
	for _, item := range items {
		origin := cmp.Or(strings.TrimSpace(item.Origin), "—")
		rows = append(rows, []string{
			stringOrDash(item.Name),
			stringOrDash(OutputHuman.skillSource(item.Source)),
			origin,
			stringOrDash(item.Description),
		})
	}
	widths := humanTableColumnWidths(rows)
	var builder strings.Builder
	for _, row := range rows {
		writeHumanTableRow(&builder, row, widths)
	}
	return strings.TrimRight(builder.String(), "\n")
}

func skillViewBundle(item skillViewItem, rendered string) outputBundle {
	return outputBundle{
		jsonValue: item,
		human: func() (string, error) {
			return rendered, nil
		},
		toon: func() (string, error) {
			return rendered, nil
		},
	}
}

func skillInfoBundle(item skillInfoItem) outputBundle {
	return outputBundle{
		jsonValue: item,
		human: func() (string, error) {
			return renderSkillInfoTranscript(item), nil
		},
		toon: func() (string, error) {
			metadataRows := make([][]string, 0, len(item.Metadata))
			for _, entry := range sortedSkillMetadataEntries(item.Metadata) {
				metadataRows = append(metadataRows, []string{entry.Label, entry.Value})
			}

			resourceRows := make([][]string, 0, len(item.Resources))
			for _, resource := range item.Resources {
				resourceRows = append(resourceRows, []string{resource})
			}
			exposureRows := make([][]string, 0, len(item.Exposures))
			for _, exposure := range item.Exposures {
				exposureRows = append(exposureRows, []string{
					exposure.Target, exposure.Path, string(exposure.Status),
				})
			}

			return renderHumanBlocks(
				renderToonObject(
					"skill",
					[]string{
						automationNameKey,
						skillOutputDescriptionKey,
						versionKey,
						automationSourceKey,
						skillOutputPathKey,
						skillOutputEnabledKey,
						skillOutputActiveKey,
						skillOutputInactiveKey,
					},
					[]string{
						item.Name,
						item.Description,
						item.Version,
						item.Source,
						item.Path,
						strconv.FormatBool(item.Enabled),
						strconv.FormatBool(item.Activation.Active),
						skillInactiveReason(item.Activation),
					},
				),
				renderToonArray(
					"provenance",
					[]string{cliFieldKey, skillOutputValueKey},
					skillProvenanceRows(item.Provenance),
				),
				renderToonArray("metadata", []string{cliKeyKey, skillOutputValueKey}, metadataRows),
				renderToonArray("resources", []string{skillOutputPathKey}, resourceRows),
				renderToonArray(
					"exposures",
					[]string{automationTargetKey, cliPathKey, automationStatusKey},
					exposureRows,
				),
			), nil
		},
	}
}

func skillInactiveReason(activation contract.SkillActivationPayload) string {
	if activation.Active || len(activation.Reasons) == 0 {
		return ""
	}
	messages := make([]string, 0, len(activation.Reasons))
	for _, reason := range activation.Reasons {
		if message := strings.TrimSpace(reason.Message); message != "" {
			messages = append(messages, message)
		}
	}
	return strings.Join(messages, "; ")
}

func skillProvenanceRows(provenance *SkillProvenanceRecord) [][]string {
	if provenance == nil {
		return nil
	}
	rows := [][]string{
		{"precedence_tier", stringOrDash(provenance.PrecedenceTier)},
	}
	if provenance.Slug != "" {
		rows = append(rows, []string{"slug", provenance.Slug})
	}
	if provenance.Registry != "" {
		rows = append(rows, []string{skillOutputRegistryKey, provenance.Registry})
	}
	if provenance.Version != "" {
		rows = append(rows, []string{versionKey, provenance.Version})
	}
	if provenance.InstalledFromExtension != "" {
		rows = append(rows, []string{"installed_from_extension", provenance.InstalledFromExtension})
	}
	if count := len(provenance.ShadowedBy); count > 0 {
		rows = append(rows, []string{"shadowed_definitions", strconv.Itoa(count)})
	}
	return rows
}

func skillWhereBundle(record skillWhereItem) outputBundle {
	return outputBundle{
		jsonValue: record,
		human: func() (string, error) {
			return renderSkillWhereTranscript(record), nil
		},
		toon: func() (string, error) {
			return OutputToon.skillWhereTranscript(record), nil
		},
	}
}

func renderSkillWhereTranscript(record skillWhereItem) string {
	return OutputHuman.skillWhereTranscript(record)
}

func (format OutputFormat) skillWhereTranscript(record skillWhereItem) string {
	winnerOrigin := cmp.Or(strings.TrimSpace(record.Origin), compozySkillSource)
	winnerPath := strings.TrimSpace(record.Dir)
	if winnerPath == "" {
		winnerPath = skillDefinitionDirectory(record.Winner.Path)
	}
	lines := []string{fmt.Sprintf(
		format.label("WINNER   %s (%s · %s)"), winnerPath, format.skillSource(record.Source), winnerOrigin,
	)}
	alternatives := make([]contract.SkillShadowEntryPayload, 0, len(record.Shadows))
	for _, entry := range record.Shadows {
		if !entry.ResolvedToWinner {
			alternatives = append(alternatives, entry)
		}
	}
	if len(alternatives) == 0 {
		lines = append(lines, format.label("ALSO     — none —"))
	} else {
		qualifiedOrigins := make(map[string]struct{})
		for index, entry := range alternatives {
			label := "         "
			if index == 0 {
				label = format.label("ALSO     ")
			}
			origin := strings.TrimSpace(entry.Origin)
			if origin == "" {
				if entry.Tier == bundledSkillSource || entry.Tier == marketplaceSkillSource {
					origin = compozySkillSource
				} else {
					origin = skillOriginFromPath(entry.Path)
				}
			}
			hint := ""
			if origin != compozySkillSource && origin != customSkillSource {
				_, alreadyHinted := qualifiedOrigins[origin]
				if !alreadyHinted {
					qualifiedOrigins[origin] = struct{}{}
					hint = format.label(" — invoke as ") + origin + ":" + record.Name
				}
			}
			lines = append(lines, fmt.Sprintf(
				format.label("%s%s (%s · %s · shadowed%s)"),
				label, skillDefinitionDirectory(entry.Path), format.skillSource(entry.Tier), origin, hint,
			))
		}
	}
	for index, exposure := range record.Exposures {
		label := "         "
		if index == 0 {
			label = "LINKS    "
		}
		lines = append(lines, fmt.Sprintf(
			format.label("%s%s → %s (exposure · %s)"),
			label, exposure.Path, record.Dir, format.skillExposureStatusLabel(exposure.Status),
		))
	}
	return strings.Join(lines, "\n")
}

func skillDefinitionDirectory(path string) string {
	trimmed := strings.TrimSpace(path)
	if strings.EqualFold(filepath.Base(trimmed), skillMarkdownFileName) {
		return filepath.Dir(trimmed)
	}
	return trimmed
}

func skillOriginFromPath(path string) string {
	normalized := strings.ReplaceAll(strings.TrimSpace(path), "\\", "/")
	switch {
	case strings.Contains(normalized, "/.agents/skills/"):
		return agentsSkillSource
	case strings.Contains(normalized, "/.claude/skills/"):
		return claudeSkillSource
	case strings.Contains(normalized, "/.compozy/skills/"):
		return compozySkillSource
	default:
		return customSkillSource
	}
}

func skillCreateBundle(item skillCreateItem) outputBundle {
	return outputBundle{
		jsonValue: item,
		human: func() (string, error) {
			entries := []keyValue{
				{Label: automationNameValue, Value: stringOrDash(item.Name)},
			}
			if item.Group != "" {
				entries = append(entries, keyValue{Label: "Group", Value: item.Group})
			}
			entries = append(entries,
				keyValue{Label: authoredContextSourceValue, Value: stringOrDash(OutputHuman.skillSource(item.Source))},
				keyValue{Label: skillOutputPathValue, Value: stringOrDash(item.Path)},
				keyValue{Label: "File", Value: stringOrDash(item.File)},
				keyValue{Label: skillOutputStatusValue, Value: stringOrDash(humanState("skill_status.", item.Status))},
			)
			return renderHumanSection("Skill", entries), nil
		},
		toon: func() (string, error) {
			keys := []string{automationNameKey}
			values := []string{item.Name}
			if item.Group != "" {
				keys = append(keys, "group")
				values = append(values, item.Group)
			}
			keys = append(keys, automationSourceKey, skillOutputPathKey, "file", skillOutputStatusKey)
			values = append(values, item.Source, item.Path, item.File, item.Status)
			return renderToonObject(
				"skill",
				keys,
				values,
			), nil
		},
	}
}

func skillActionBundle(name string, action string, record SkillActionRecord) outputBundle {
	item := struct {
		Name   string `json:"name"`
		Action string `json:"action"`
		OK     bool   `json:"ok"`
	}{
		Name:   name,
		Action: action,
		OK:     record.OK,
	}
	return outputBundle{
		jsonValue: item,
		human: func() (string, error) {
			return renderHumanSection("Skill Action", []keyValue{
				{Label: automationNameValue, Value: stringOrDash(item.Name)},
				{Label: skillOutputActionValue, Value: stringOrDash(humanState("skill_action.", item.Action))},
				{Label: "OK", Value: humanBool(item.OK)},
			}), nil
		},
		toon: func() (string, error) {
			return renderToonObject("skill_action", []string{automationNameKey, skillOutputActionKey, "ok"}, []string{
				item.Name,
				item.Action,
				strconv.FormatBool(item.OK),
			}), nil
		},
	}
}
