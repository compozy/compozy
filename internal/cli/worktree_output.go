package cli

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
)

// worktreeFillSubmodulesCommand fills the submodule folders that Git leaves empty in a new worktree.
const worktreeFillSubmodulesCommand = "git submodule update --init --recursive"

func worktreeRecordBundle(item WorktreeRecord) outputBundle {
	return outputBundle{
		jsonValue: item,
		human: func() (string, error) {
			return renderHumanSection("Worktree", []keyValue{
				{Label: "ID", Value: stringOrDash(item.ID)},
				{Label: sessionProfileValue, Value: stringOrDash(item.ProfileName)},
				{Label: automationNameValue, Value: stringOrDash(item.Name)},
				{Label: worktreeBranchLabel, Value: stringOrDash(item.Branch)},
				{Label: "Path", Value: stringOrDash(item.Path)},
				{Label: authoredContextStateValue, Value: stringOrDash(humanWorktreeState(item.State))},
				{Label: cliOriginValue, Value: stringOrDash(humanState("worktree_origin.", item.Origin))},
				{Label: "Agent Activity", Value: stringOrDash(humanLabel(item.AgentActivity))},
			}), nil
		},
		toon: func() (string, error) {
			return renderToonObject(
				"worktree",
				[]string{"id", profileNameOutputKey, automationNameKey, worktreeBranchKey, automationPathKey, stateKey,
					cliOriginKey, "agent_activity"},
				[]string{
					item.ID,
					item.ProfileName,
					item.Name,
					item.Branch,
					item.Path,
					item.State,
					item.Origin,
					item.AgentActivity,
				},
			), nil
		},
	}
}

func humanWorktreeState(state string) string {
	return humanState("worktree_state.", state)
}

func worktreeListBundle(items []WorktreeRecord) outputBundle {
	if items == nil {
		items = []WorktreeRecord{}
	}
	return listBundle(
		items,
		items,
		"Worktrees",
		[]string{"ID", sessionProfileValue, automationNameValue, worktreeBranchLabel, authoredContextStateValue,
			"Dirty", "Ahead", "Behind", authoredContextAgentValue},
		"worktrees",
		[]string{"id", profileNameOutputKey, automationNameKey, worktreeBranchKey, automationPathKey, stateKey,
			cliOriginKey, "dirty", "ahead", "behind", "agent_activity"},
		func(item WorktreeRecord) []string {
			return []string{
				item.ID,
				item.ProfileName,
				item.Name,
				item.Branch,
				humanWorktreeState(item.State),
				humanLabel(formatOptionalBool(item.Dirty)),
				OutputHuman.optionalCount(item.Ahead),
				OutputHuman.optionalCount(item.Behind),
				humanLabel(item.AgentActivity),
			}
		},
		func(item WorktreeRecord) []string {
			return []string{
				item.ID, item.ProfileName, item.Name, item.Branch, item.Path, item.State, item.Origin,
				formatOptionalBool(item.Dirty), OutputToon.optionalCount(item.Ahead),
				OutputToon.optionalCount(item.Behind), item.AgentActivity,
			}
		},
	)
}

func worktreeInspectBundle(item WorktreeInspectRecord) outputBundle {
	return outputBundle{
		jsonValue: item,
		human: func() (string, error) {
			table, err := worktreeRecordBundle(item.Worktree).human()
			title, rows := worktreeNotice(item.Worktree)
			if err != nil || title == "" {
				return table, err
			}
			notice, err := renderHumanSectionResult(title, rows)
			return table + "\n" + notice, err
		},
		toon: func() (string, error) {
			return worktreeRecordBundle(item.Worktree).toon()
		},
	}
}

// worktreeNotice returns the section that tells the reader what the worktree needs. The title is empty when it needs
// nothing. Only a ready worktree has empty submodules, and a ready worktree has no creation failure.
func worktreeNotice(item WorktreeRecord) (title string, rows []keyValue) {
	switch {
	case item.CreateError != "":
		return "Creation Failure", []keyValue{
			{Label: "Phase", Value: stringOrDash(humanState("worktree_phase.", item.PendingPhase))},
			{Label: "Cause", Value: item.CreateError},
		}
	case len(item.EmptySubmodules) > 0:
		return "Empty Submodules", []keyValue{
			{Label: "Folders", Value: strings.Join(item.EmptySubmodules, ", ")},
			{Label: "Run in the worktree", Value: worktreeFillSubmodulesCommand},
		}
	default:
		return "", nil
	}
}

func worktreeStatusBundle(item WorktreeStatusRecord) outputBundle {
	return outputBundle{
		jsonValue: item,
		human: func() (string, error) {
			return renderHumanSection("Worktree Status", []keyValue{
				{Label: worktreeLabel, Value: stringOrDash(item.WorktreeID)},
				{Label: "Branch", Value: stringOrDash(pointerStringValue(item.Status.Branch))},
				{Label: "Dirty Files", Value: OutputHuman.optionalCount(item.Status.DirtyFiles)},
				{Label: "Ahead", Value: OutputHuman.optionalCount(item.Status.Ahead)},
				{Label: "Behind", Value: OutputHuman.optionalCount(item.Status.Behind)},
				{Label: "Read Error", Value: stringOrDash(item.Status.ReadError)},
			}), nil
		},
		toon: func() (string, error) {
			return renderToonObject("worktree_status",
				[]string{worktreeIDKey, worktreeBranchKey, "dirty_files", "ahead", "behind", "read_error"},
				[]string{item.WorktreeID, pointerStringValue(item.Status.Branch),
					OutputToon.optionalCount(item.Status.DirtyFiles), OutputToon.optionalCount(item.Status.Ahead),
					OutputToon.optionalCount(item.Status.Behind), item.Status.ReadError},
			), nil
		},
	}
}

// worktreeMutationBundle reports a lifecycle mutation; branch is present only
// when the caller opted into local branch deletion.
func worktreeMutationBundle(
	action string,
	item WorktreeRecord,
	branch *contract.WorktreeBranchOutcomePayload,
) outputBundle {
	type result struct {
		Action   string                                 `json:"action"`
		Worktree WorktreeRecord                         `json:"worktree"`
		Branch   *contract.WorktreeBranchOutcomePayload `json:"branch,omitempty"`
	}
	value := result{Action: action, Worktree: item, Branch: branch}
	rows := []keyValue{
		{Label: "Action", Value: humanWorktreeState(action)},
		{Label: "ID", Value: stringOrDash(item.ID)},
		{Label: automationNameValue, Value: stringOrDash(item.Name)},
		{Label: authoredContextStateValue, Value: stringOrDash(humanWorktreeState(item.State))},
	}
	keys := []string{authoredContextActionKey, "id", automationNameKey, stateKey}
	values := []string{action, item.ID, item.Name, item.State}
	if branch != nil {
		summary := OutputHuman.worktreeBranchOutcomeSummary(*branch)
		rows = append(rows, keyValue{Label: "Branch", Value: summary})
		keys = append(keys, "branch")
		values = append(values, OutputToon.worktreeBranchOutcomeSummary(*branch))
	}
	return outputBundle{
		jsonValue: value,
		human: func() (string, error) {
			return renderHumanSection("Worktree", rows), nil
		},
		toon: func() (string, error) {
			return renderToonObject("worktree", keys, values), nil
		},
	}
}

func renderWorktreeRemovalExecutionError(err error) (string, bool) {
	if !usePortuguese() {
		return "", false
	}
	refusal, ok := errors.AsType[*worktreeRemovalAPIError](err)
	if !ok || refusal == nil || refusal.Error() != err.Error() {
		return "", false
	}
	message := strings.TrimSpace(refusal.payload.Error)
	translated := OutputHuman.domainLabel("worktree_refusal.", message)
	if translated == message {
		return "", false
	}
	return humanLabel(humanErrorPrefix) + refusal.payload.Code + ": " + translated, true
}

func (format OutputFormat) worktreeBranchOutcomeSummary(branch contract.WorktreeBranchOutcomePayload) string {
	name := stringOrDash(branch.Name)
	if branch.Deleted {
		return name + format.label(" deleted")
	}
	reason := format.domainLabel("worktree_branch.", branch.Reason)
	summary := fmt.Sprintf(format.label("%s kept (%s)"), name, reason)
	if branch.Detail != "" {
		summary += ": " + format.domainLabel("worktree_detail.", branch.Detail)
	}
	return summary
}

func (format OutputFormat) optionalCount(value *int) string {
	if value == nil {
		return "-"
	}
	return format.count(*value)
}

func formatOptionalBool(value *bool) string {
	if value == nil {
		return "-"
	}
	return strconv.FormatBool(*value)
}

func pointerStringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func (format OutputFormat) worktreeRemovalRow(item contract.WorktreeRemovalResult) []string {
	target := item.Target.Ref
	if target == "" {
		target = item.Target.Path
	}
	changed, unpushed, leftover := "-", "-", "-"
	if item.Risk != nil {
		changed = format.count(item.Risk.ChangedFiles)
		unpushed = format.count(item.Risk.UnpushedCommits)
		leftover = format.count(item.Risk.LeftoverFiles)
	}
	branch := "-"
	if item.Branch != nil {
		branch = format.worktreeBranchOutcomeSummary(*item.Branch)
	}
	state := format.domainLabel("worktree_state.", item.State)
	message := format.domainLabel("worktree_refusal.", item.Error)
	return []string{target, state, changed, unpushed, leftover, item.Code, message, branch}
}

func worktreeRemovalBatchBundle(response contract.RemoveWorktreesResponse) outputBundle {
	return listBundle(
		response,
		response.Results,
		"Worktree removal",
		[]string{"Target", "State", "Changed Files", "Unpushed", "Leftover", "Code", "Error", worktreeBranchLabel},
		"results",
		[]string{
			"target",
			stateKey,
			"changed_files",
			"unpushed_commits",
			"leftover_files",
			"code",
			automationErrorKey,
			worktreeBranchKey,
		},
		OutputHuman.worktreeRemovalRow,
		OutputToon.worktreeRemovalRow,
	)
}
