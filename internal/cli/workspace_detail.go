package cli

import (
	"fmt"

	"github.com/compozy/compozy/internal/api/contract"
)

func renderWorkspaceDetailHuman(detail WorkspaceDetailRecord) (string, error) {
	workspaceBlock, err := workspaceRecordBundle(detail.Workspace).human()
	if err != nil {
		return "", err
	}

	return renderHumanBlocks(
		workspaceBlock,
		renderHumanTable(
			"Sessions",
			[]string{
				"ID",
				workspaceNameValue,
				workspaceAgentValue,
				authoredContextStateValue,
				authoredContextWorkspaceValue,
				workspaceUpdatedValue,
			},
			workspaceSessionRows(detail.Sessions, true),
		),
		renderHumanTable(
			"Agents",
			[]string{
				workspaceNameValue,
				agentKernelProviderValue,
				agentKernelModelValue,
				workspaceCategoryValue,
				installPermissionsValue,
			},
			workspaceAgentRows(detail.Agents, true),
		),
		renderHumanTable(
			"Skills",
			[]string{workspaceNameValue, workspaceSourceValue, cliDirectoryValue},
			workspaceSkillRows(detail.Skills, true),
		),
		renderHumanTable(
			"Profile hints",
			[]string{cliProfileHeader, cliMessageHeader, "ACTION"},
			workspaceProfileHintRows(detail.ProfileHints, true),
		),
	), nil
}

func renderWorkspaceDetailToon(detail WorkspaceDetailRecord) (string, error) {
	workspaceBlock, err := workspaceRecordBundle(detail.Workspace).toon()
	if err != nil {
		return "", err
	}

	return renderHumanBlocks(
		workspaceBlock,
		renderToonArray(
			"sessions",
			[]string{
				"id",
				automationNameKey,
				workspaceAgentNameKey,
				stateKey,
				workspaceSkillSource,
				automationUpdatedAtKey,
			},
			workspaceSessionRows(detail.Sessions, false),
		),
		renderToonArray(
			"agents",
			[]string{
				automationNameKey,
				cliProviderKey,
				workspaceModelKey,
				workspaceCategoryKey,
				configPermissionsKey,
			},
			workspaceAgentRows(detail.Agents, false),
		),
		renderToonArray(
			"skills",
			[]string{automationNameKey, workspaceSourceKey, "dir"},
			workspaceSkillRows(detail.Skills, false),
		),
		renderToonArray(
			"profile_hints",
			[]string{profileFlagName, cliOutputMessageKey, authoredContextActionKey},
			workspaceProfileHintRows(detail.ProfileHints, false),
		),
	), nil
}

func workspaceProfileHintRows(items []contract.WorkspaceProfileHintPayload, human bool) [][]string {
	rows := make([][]string, 0, len(items))
	for index := range items {
		item := &items[index]
		row := []string{item.Name, item.Message, item.Action}
		if human {
			message := item.Message
			const declared = "This workspace declares content for profile %q."
			if usePortuguese() && message == fmt.Sprintf(declared, item.Name) {
				message = fmt.Sprintf(humanLabel(declared), item.Name)
			}
			row = []string{stringOrDash(item.Name), stringOrDash(message), stringOrDash(item.Action)}
		}
		rows = append(rows, row)
	}
	return rows
}

func workspaceSessionRows(items []SessionRecord, human bool) [][]string {
	rows := make([][]string, 0, len(items))
	for index := range items {
		item := &items[index]
		row := []string{
			item.ID,
			item.Name,
			item.AgentName,
			string(item.State),
			displaySessionWorkspace(item),
			formatTime(item.UpdatedAt),
		}
		if human {
			row = []string{
				stringOrDash(item.ID),
				stringOrDash(item.Name),
				stringOrDash(item.AgentName),
				stringOrDash(humanSessionState(string(item.State))),
				stringOrDash(displaySessionWorkspace(item)),
				stringOrDash(humanTime(item.UpdatedAt)),
			}
		}
		rows = append(rows, row)
	}
	return rows
}

func workspaceAgentRows(items []AgentRecord, human bool) [][]string {
	rows := make([][]string, 0, len(items))
	for index := range items {
		item := &items[index]
		row := []string{
			item.Name,
			item.Provider,
			item.Model,
			agentCategoryLabel(item.CategoryPath),
			item.Permissions,
		}
		if human {
			row = []string{
				stringOrDash(item.Name),
				stringOrDash(item.Provider),
				stringOrDash(item.Model),
				stringOrDash(agentCategoryLabel(item.CategoryPath)),
				stringOrDash(humanLabel(item.Permissions)),
			}
		}
		rows = append(rows, row)
	}
	return rows
}

func workspaceSkillRows(items []WorkspaceSkillRecord, human bool) [][]string {
	rows := make([][]string, 0, len(items))
	for _, item := range items {
		row := []string{item.Name, item.Source, item.Dir}
		if human {
			row = []string{
				stringOrDash(item.Name),
				stringOrDash(OutputHuman.skillSource(item.Source)),
				stringOrDash(item.Dir),
			}
		}
		rows = append(rows, row)
	}
	return rows
}
