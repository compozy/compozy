package builtin

import (
	"encoding/json"
	"strings"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

const subagentFailureDescription = "For a remote failure, read error for the message. " +
	"Use computer.failure.code to identify the cause. " +
	"computer.failure.name can identify a missing skill, agent, model or MCP server."

const subagentDelegateDescription = "Delegate a self-contained task to a new agent session. " +
	"Choose any available provider/model. The child receives the task and optional handoff. " +
	"Prefer mode=\"async\" for long work. When the subagent finishes, " +
	"CompozyOS wakes this session with a message (steered into a running turn when supported, otherwise queued). " +
	"Keep working until every remaining step waits on a registered subagent or monitor, then end the turn. " +
	"Call compozy__subagent_status only if you need the result mid-turn. For a corrective round, include " +
	"prior_subagent_id from the same parent session and workspace and handoff with objections, findings, and files. " +
	"Use isolation=\"worktree\" for independent work that can run elsewhere. Set computer=\"local\" to keep it here. " +
	"Use a computer name or ID for a remote worktree. Use computer.session_id for remote requests. " +
	"Without base_ref, a new worktree uses the local prior branch or the remote prior's returned commit. " +
	"Check code_return.ref for returned commits. The checkout does not change. " +
	"The worktree remains after the child finishes. " +
	"Use files to send ignored paths and return_files to collect reports in a worktree. " +
	"Changed inputs return automatically. " +
	"handoff.files sends names only. Check file_return for the folder and skipped paths. " +
	"Commit any changes the new worktree should include. A subagent waiting for approval does not wake you. " +
	"The operator approves it, or you call compozy__session_approve on child_session_id after " +
	"compozy__subagent_status reports status \"waiting\". " + subagentFailureDescription

func subagentDescriptors() []toolspkg.Descriptor {
	base := []toolspkg.Descriptor{
		withResultViews(subagentDescriptor(
			toolspkg.ToolIDSubagentCapabilities,
			"subagent_capabilities",
			"Subagent Capabilities",
			"Discover inherited runtime settings and available agents, providers, models and "+
				"constraints before delegating. Model lists include only delegable providers, with at most 40 models each "+
				"(current/default first). Any model id advertised by the provider is accepted even if not listed here; "+
				"delegation validates the full catalog. Read-only and idempotent; requires an active caller turn.",
			emptyInputSchema,
			subagentCapabilitiesOutputSchema,
			toolspkg.RiskRead,
			true,
			false,
			false,
		), subagentCapabilitiesCompactOutputSchema, subagentCapabilitiesOutputSchema),
		subagentDescriptor(
			toolspkg.ToolIDSubagentDelegate,
			"subagent_delegate",
			"Delegate Subagent",
			subagentDelegateDescription,
			subagentDelegateInputSchema,
			subagentOutputSchema,
			toolspkg.RiskDestructive,
			false,
			true,
			true,
		),
		subagentDescriptor(
			toolspkg.ToolIDSubagentStatus,
			"subagent_status",
			"Subagent Status",
			"Read one subagent owned by this session. Reading a terminal result acknowledges its "+
				"delivery (idempotent, not read-only). End your turn instead of polling: completion wakes "+
				"this session. Use session_history on child_session_id with type=agent_message and limit=1 for the full answer. "+
				subagentFailureDescription,
			subagentStatusInputSchema,
			subagentOutputSchema,
			toolspkg.RiskMutating,
			false,
			false,
			false,
		),
		subagentDescriptor(
			toolspkg.ToolIDSubagentCancel,
			"subagent_cancel",
			"Cancel Subagent",
			"Cancel a delegated subagent and its descendants when the task is no longer needed. "+
				"Provider-native subagents cannot be canceled individually; stop the parent turn instead.",
			subagentCancelInputSchema,
			subagentCancelOutputSchema,
			toolspkg.RiskDestructive,
			false,
			true,
			false,
		),
	}
	return append(base, subagentMutationDescriptors()...)
}

func subagentMutationDescriptors() []toolspkg.Descriptor {
	return []toolspkg.Descriptor{
		subagentMutationDescriptor(
			toolspkg.ToolIDSubagentDelete,
			"Delete Subagent",
			"Permanently delete a delegated subagent and its child session.",
			subagentDeleteInputSchema,
			toolspkg.RiskDestructive,
		),
		subagentMutationDescriptor(
			toolspkg.ToolIDSubagentArchive,
			"Archive Subagent",
			"Archive a settled subagent. Stop its idle child session if necessary.",
			subagentMutationInputSchema,
			toolspkg.RiskMutating,
		),
		subagentMutationDescriptor(
			toolspkg.ToolIDSubagentUnarchive,
			"Unarchive Subagent",
			"Restore a delegated subagent while its parent is unarchived.",
			subagentMutationInputSchema,
			toolspkg.RiskMutating,
		),
		subagentMutationDescriptor(toolspkg.ToolIDSubagentRename, "Rename Subagent",
			"Rename a delegated subagent and its child session.", subagentRenameInputSchema, toolspkg.RiskMutating),
	}
}

func subagentDescriptor(
	id toolspkg.ToolID,
	name, title, description, input, output string,
	risk toolspkg.RiskClass,
	readOnly, destructive, openWorld bool,
) toolspkg.Descriptor {
	descriptor := nativeDescriptor(
		id,
		name,
		title,
		description,
		input,
		risk,
		readOnly,
		destructive,
		openWorld,
		[]toolspkg.ToolsetID{
			toolspkg.ToolsetIDSessions,
		},
		[]string{sessionsSessionsKey, "subagent"},
		[]string{"delegate", "subagent"},
	)
	metadata := descriptor.ExecutionMetadata()
	metadata.Idempotent = id == toolspkg.ToolIDSubagentCapabilities || id == toolspkg.ToolIDSubagentStatus
	metadata.InputErrorCode = toolspkg.ErrorCodeInvalidRequest
	descriptor.ToolExecutionMetadata = &metadata
	descriptor.OutputSchema = json.RawMessage(output)
	return descriptor
}

func subagentMutationDescriptor(
	id toolspkg.ToolID,
	title, description, input string,
	risk toolspkg.RiskClass,
) toolspkg.Descriptor {
	return subagentDescriptor(id, strings.TrimPrefix(id.String(), "compozy__"), title,
		description+" Agents can only act on their own subagents.",
		input, subagentMutationOutputSchema, risk, false, risk == toolspkg.RiskDestructive, false)
}
