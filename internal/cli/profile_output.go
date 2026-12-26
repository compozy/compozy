package cli

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

type profileListRecord struct {
	Name                   string                                  `json:"name"`
	Color                  string                                  `json:"color"`
	Icon                   *string                                 `json:"icon"`
	Emoji                  *string                                 `json:"emoji"`
	State                  string                                  `json:"state"`
	Current                bool                                    `json:"current"`
	WorkItems              int                                     `json:"work_items"`
	NeedsSetup             bool                                    `json:"needs_setup,omitzero"`
	CredentialRequirements []contract.ProfileCredentialRequirement `json:"credential_requirements,omitempty"`
}

type profileCurrentRecord struct {
	Profile   string `json:"profile"`
	Source    string `json:"source"`
	Note      string `json:"note,omitempty"`
	Workspace string `json:"workspace,omitempty"`
}

func profileListBundle(items []contract.Profile, current string) outputBundle {
	rows := make([]profileListRecord, 0, len(items))
	for _, item := range items {
		rows = append(rows, profileListRecord{
			Name:       item.Name,
			Color:      item.Color,
			Icon:       item.Icon,
			Emoji:      item.Emoji,
			State:      item.State,
			Current:    item.Name == current,
			WorkItems:  item.WorkItems,
			NeedsSetup: item.NeedsSetup,
			CredentialRequirements: append(
				[]contract.ProfileCredentialRequirement(nil),
				item.CredentialRequirements...),
		})
	}
	return outputBundle{
		jsonValue: rows,
		json:      func(cmd *cobra.Command) error { return writeJSONWithoutWorkspaceResolution(cmd, rows) },
		jsonl:     func(cmd *cobra.Command) error { return writeProfileJSONLines(cmd, rows) },
		human: func() (string, error) {
			tableRows := make([][]string, 0, len(rows))
			for _, row := range rows {
				marker := " "
				if row.Current {
					marker = "*"
				}
				symbol := "●"
				if row.Emoji != nil {
					symbol = *row.Emoji
				}
				tableRows = append(tableRows, []string{
					marker,
					row.Name,
					symbol,
					profileStateLabel(row.State),
					profileCountLabel(OutputHuman, row.WorkItems, "item", cliItemsKey),
				})
			}
			return renderHumanTable("", []string{"", cliNameHeader, "SYMBOL", cliStateHeader, "WORK"}, tableRows), nil
		},
		toon: func() (string, error) {
			toonRows := make([][]string, 0, len(rows))
			for _, row := range rows {
				toonRows = append(toonRows, []string{
					row.Name, row.Color, row.State, strconv.FormatBool(row.Current), strconv.Itoa(row.WorkItems),
				})
			}
			return renderToonArray(
				"profiles",
				[]string{automationNameKey, cliColorKey, stateKey, profileCurrentKey, "work_items"},
				toonRows,
			), nil
		},
	}
}

func profileStateLabel(state string) string {
	if usePortuguese() && state == authoredContextActiveKey {
		return strings.ToLower(humanLabel(authoredContextActiveValue))
	}
	return humanLabel(state)
}

func profileCountLabel(format OutputFormat, count int, singular, plural string) string {
	if count == 1 {
		return format.count(count) + " " + format.label(singular)
	}
	return format.count(count) + " " + format.label(plural)
}

func profileCurrentBundle(resolution profileResolution) outputBundle {
	workspace := cmp.Or(resolution.WorkspaceName, resolution.WorkspaceID)
	record := profileCurrentRecord{
		Profile: resolution.Profile.Name, Source: resolution.Source, Note: resolution.Note, Workspace: workspace,
	}
	return outputBundle{
		jsonValue: record,
		json:      func(cmd *cobra.Command) error { return writeJSONWithoutWorkspaceResolution(cmd, record) },
		jsonl:     writeProfileResolutionFrame,
		human: func() (string, error) {
			source := resolution.Source
			if source == profileResolutionRemembered {
				source = "remembered choice"
			}
			source = humanLabel(source)
			if resolution.Note != "" {
				source += "; " + humanLabel(resolution.Note)
			}
			return fmt.Sprintf("%s (%s)", resolution.Profile.Name, source), nil
		},
		toon: func() (string, error) {
			return renderToonObject(
				profileFlagName,
				[]string{profileFlagName, cliSourceKey, "note", workspaceSkillSource},
				[]string{
					record.Profile, record.Source, record.Note, record.Workspace,
				},
			), nil
		},
	}
}

func profileUseBundle(selection contract.ProfileSelection) outputBundle {
	return profileMessageBundle(selection, "Active profile for every workspace: %s.", selection.Profile)
}

func profileMessageBundle(value any, pattern, name string) outputBundle {
	return simpleProfileBundle(value, func(format OutputFormat) string {
		return fmt.Sprintf(format.label(pattern), name)
	})
}

func simpleProfileBundle(value any, message func(OutputFormat) string) outputBundle {
	return outputBundle{
		jsonValue: value,
		jsonl:     func(cmd *cobra.Command) error { return writeJSONLineWithoutWorkspaceResolution(cmd, value) },
		human:     func() (string, error) { return message(OutputHuman), nil },
		toon: func() (string, error) {
			return renderToonObject("result", []string{cliOutputMessageKey}, []string{message(OutputToon)}), nil
		},
	}
}

func profileRenameBundle(
	oldName, newName string,
	plan contract.RenameProfilePlan,
	result contract.RenameProfileResponse,
) outputBundle {
	return outputBundle{
		jsonValue: result,
		jsonl:     func(cmd *cobra.Command) error { return writeJSONLineWithoutWorkspaceResolution(cmd, result) },
		human: func() (string, error) {
			lines := []string{
				fmt.Sprintf(
					humanLabel("Renamed %s → %s. Work, config, and credentials follow the profile."),
					oldName,
					newName,
				),
			}
			renamed := make([]string, 0)
			for _, item := range result.RepoResults {
				if item.Renamed {
					renamed = append(renamed, item.WorkspaceID)
				}
			}
			if len(renamed) > 0 {
				lines = append(
					lines,
					fmt.Sprintf(
						humanLabel("Repo folders renamed in %s — commit those changes when ready."),
						strings.Join(renamed, ", "),
					),
				)
			} else if len(plan.RepoCandidates) > 0 {
				label := "Repo folders matching %q found in %s workspaces; left dormant."
				if usePortuguese() && len(plan.RepoCandidates) == 1 {
					label = "Repo folders matching %q found in %s workspace; left dormant."
				}
				lines = append(
					lines,
					fmt.Sprintf(humanLabel(label), oldName, humanNumber(int64(len(plan.RepoCandidates)))),
				)
			}
			return strings.Join(lines, "\n"), nil
		},
		toon: func() (string, error) {
			return renderToonObject("profile_rename", []string{"old_name", "new_name", "renamed"}, []string{
				oldName, newName, strconv.FormatBool(result.Renamed),
			}), nil
		},
	}
}

func profileArchiveBundle(name string, result contract.ArchiveProfileResponse) outputBundle {
	return simpleProfileBundle(result, func(format OutputFormat) string {
		message := fmt.Sprintf(format.label("Archived %s. Its work stays visible under All profiles."), name)
		if paused := len(result.PausedAutomations); paused > 0 {
			message += fmt.Sprintf(format.label("\nPaused automations (%s): %s."),
				format.count(paused), strings.Join(result.PausedAutomations, ", "))
		}
		if result.FrozenQueuedRuns > 0 {
			message += fmt.Sprintf(format.label("\nQueued work frozen with the profile: %s."),
				profileCountLabel(format, result.FrozenQueuedRuns, "run", cliRunsKey))
		}
		return message
	})
}

func profileUnarchiveBundle(name string, result contract.UnarchiveProfileResponse) outputBundle {
	return simpleProfileBundle(result, func(format OutputFormat) string {
		message := fmt.Sprintf(format.label("Unarchived %s."), name)
		if paused := len(result.PausedAutomations); paused > 0 {
			message += fmt.Sprintf(format.label(" Paused automations (%s) stay paused: %s."),
				format.count(paused), strings.Join(result.PausedAutomations, ", "))
		}
		return message
	})
}

func profileDeleteBundle(name string, result contract.DeleteProfileResponse) outputBundle {
	return profileMessageBundle(result, "Deleted %s. The name is free.", name)
}

func profileOperationsBundle(items []contract.ProfileOperation) outputBundle {
	return listBundle(
		items,
		items,
		"",
		[]string{"ID", cliKindHeader, cliProfileHeader, cliStatusHeader, cliStepHeader, cliErrorHeader},
		"profile_operations",
		[]string{"id", cliKindKey, profileFlagName, automationStatusKey, "step", automationErrorKey},
		func(item contract.ProfileOperation) []string {
			return []string{
				item.ID,
				humanLabel(item.Kind),
				item.Profile,
				humanLabel(item.Status),
				humanLabel(item.Step),
				item.Error,
			}
		},
		func(item contract.ProfileOperation) []string {
			return []string{item.ID, item.Kind, item.Profile, item.Status, item.Step, item.Error}
		},
	)
}

func profileOperationBundle(item contract.ProfileOperation) outputBundle {
	return simpleProfileBundle(item, func(format OutputFormat) string {
		return fmt.Sprintf(format.label("Profile operation %s: %s."), item.ID, format.label(item.Status))
	})
}

func renderProfileDeletePreview(name string, removed contract.ProfileRemovalSummary) string {
	preview := fmt.Sprintf(
		humanLabel("%s owns no work. This removes permanently:\n"+
			"  agents: %s   skills: %s   loops: %s   mcp servers: %s\n"+
			"  config overrides: %s keys   credential overrides: %s"+
			"   desktops: %s saved arrangements\n"+
			"  archived agent instances: %s   agent memory files: %s"),
		name,
		humanNumber(int64(removed.Agents)),
		humanNumber(int64(removed.Skills)),
		humanNumber(int64(removed.Loops)),
		humanNumber(int64(removed.MCPServers)),
		humanNumber(int64(removed.ConfigKeys)),
		humanNumber(int64(removed.CredentialOverrides)),
		humanNumber(int64(removed.DesktopPartitions)),
		humanNumber(int64(removed.AgentInstances)),
		humanNumber(int64(removed.AgentMemoryFiles)),
	)
	if removed.ArchivedTaskRecords > 0 {
		preview += fmt.Sprintf(
			humanLabel("   archived task records: %s"),
			humanNumber(int64(removed.ArchivedTaskRecords)),
		)
	}
	return preview
}
