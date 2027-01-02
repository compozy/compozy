package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

type sessionGoalMutationFlags struct {
	requestID     string
	expectedRunID string
	runtime       sessionPromptRuntimeFlags
}

const sessionGoalValue = "goal"
const goalRequestIDFlag = "request-id"

func (flags *sessionGoalMutationFlags) bind(cmd *cobra.Command) {
	cmd.Flags().StringVar(&flags.requestID, goalRequestIDFlag, "", "Reuse this ID to retry a Goal from the main chat")
	bindSessionPromptRuntimeFlags(cmd, &flags.runtime)
}

func newSessionGoalCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{Use: sessionGoalValue, Short: "Manage a session-origin Goal", Args: cobra.NoArgs}
	cmd.AddCommand(
		newSessionGoalSetCommand(deps),
		newSessionGoalReplaceCommand(deps),
		newSessionGoalStatusCommand(deps),
		newSessionGoalPauseCommand(deps),
		newSessionGoalSimpleCommand(
			deps,
			"stop",
			"Stop the current Goal and its in-flight work",
			contract.SessionGoalOperationStop,
		),
		newSessionGoalResumeCommand(deps),
		newSessionGoalClearCommand(deps),
	)
	return cmd
}

func newSessionGoalSetCommand(deps commandDeps) *cobra.Command {
	flags := sessionGoalMutationFlags{}
	cmd := &cobra.Command{
		Use:   "set <id> <objective>",
		Short: "Start a Goal for a session",
		Args:  exactTwoNonBlankArgs(),
		RunE: func(cmd *cobra.Command, args []string) error {
			runtime, err := flags.runtime.selection(cmd)
			if err != nil {
				return err
			}
			return runSessionGoalMutation(cmd, deps, args[0], contract.SessionGoalCommandRequest{
				Operation: contract.SessionGoalOperationSet, Objective: args[1], Runtime: runtime,
				RequestID: flags.requestID,
			})
		},
	}
	flags.bind(cmd)
	return cmd
}

func newSessionGoalReplaceCommand(deps commandDeps) *cobra.Command {
	flags := sessionGoalMutationFlags{}
	cmd := &cobra.Command{
		Use:   "replace <id> <objective>",
		Short: "Replace the expected active Goal",
		Args:  exactTwoNonBlankArgs(),
		RunE: func(cmd *cobra.Command, args []string) error {
			expectedRunID, err := changedNonEmptyStringFlag(cmd, "expected-run-id", flags.expectedRunID)
			if err != nil {
				return err
			}
			runtime, err := flags.runtime.selection(cmd)
			if err != nil {
				return err
			}
			return runSessionGoalMutation(cmd, deps, args[0], contract.SessionGoalCommandRequest{
				Operation: contract.SessionGoalOperationReplace, Objective: args[1],
				ExpectedRunID: expectedRunID, Runtime: runtime, RequestID: flags.requestID,
			})
		},
	}
	cmd.Flags().StringVar(&flags.expectedRunID, "expected-run-id", "", "Run id currently owned by the Goal")
	flags.bind(cmd)
	return cmd
}

func newSessionGoalStatusCommand(deps commandDeps) *cobra.Command {
	return newSessionGoalSimpleCommand(deps, "status", "Read the current Goal", contract.SessionGoalOperationStatus)
}

func newSessionGoalPauseCommand(deps commandDeps) *cobra.Command {
	return newSessionGoalSimpleCommand(deps, "pause", "Pause the current Goal", contract.SessionGoalOperationPause)
}

func newSessionGoalResumeCommand(deps commandDeps) *cobra.Command {
	return newSessionGoalSimpleCommand(deps, "resume", "Resume the current Goal", contract.SessionGoalOperationResume)
}

func newSessionGoalClearCommand(deps commandDeps) *cobra.Command {
	return newSessionGoalSimpleCommand(deps, "clear", "Clear the current Goal", contract.SessionGoalOperationClear)
}

func newSessionGoalSimpleCommand(
	deps commandDeps,
	name string,
	short string,
	operation contract.SessionGoalOperation,
) *cobra.Command {
	var expected string
	cmd := &cobra.Command{
		Use: name + " <id>", Args: exactOneNonBlankArg(), Short: short,
		RunE: func(cmd *cobra.Command, args []string) error {
			request := contract.SessionGoalCommandRequest{Operation: operation}
			if cmd.Flags().Changed("expected-run-id") {
				id, err := changedNonEmptyStringFlag(cmd, "expected-run-id", expected)
				if err != nil {
					return err
				}
				request.ExpectedRunID = id
			}
			return runSessionGoalMutation(cmd, deps, args[0], request)
		},
	}
	switch operation {
	case contract.SessionGoalOperationPause, contract.SessionGoalOperationResume, contract.SessionGoalOperationStop:
		cmd.Flags().StringVar(&expected, "expected-run-id", "", "Run id currently owned by the Goal")
	}
	return cmd
}

func runSessionGoalMutation(
	cmd *cobra.Command,
	deps commandDeps,
	sessionID string,
	request contract.SessionGoalCommandRequest,
) error {
	if cmd == nil {
		return cliErrorf("cli: Goal command is required")
	}
	if cmd.Flags().Changed(goalRequestIDFlag) {
		id, err := changedNonEmptyStringFlag(cmd, goalRequestIDFlag, request.RequestID)
		if err != nil {
			return err
		}
		request.RequestID = id
	}
	if err := request.Validate(); err != nil {
		return sessionGoalValidationError(request.Operation, err)
	}
	client, err := clientFromDeps(deps)
	if err != nil {
		return err
	}
	result, err := client.MutateSessionGoal(cmd.Context(), strings.TrimSpace(sessionID), request)
	if err != nil {
		return err
	}
	return writeCommandOutput(cmd, sessionGoalBundle(result))
}

func sessionGoalValidationError(operation contract.SessionGoalOperation, cause error) error {
	return &cliContextError{cause: cause, render: func(format OutputFormat) string {
		detail := cause.Error()
		if format == OutputHuman && usePortuguese() {
			op := strings.TrimSpace(string(operation))
			detail = format.label(detail)
			for _, pattern := range []string{
				"goal objective is required for %q",
				"objective and expected_run_id are required for %q",
				"operation %q does not accept objective, expected_run_id, or runtime",
				"operation %q does not accept expected_run_id",
				"operation %q does not accept objective or runtime",
				"unsupported Goal operation %q",
			} {
				if detail == fmt.Sprintf(pattern, op) {
					detail = fmt.Sprintf(format.label(pattern), op)
					break
				}
			}
		}
		return format.label("cli: validate Goal command") + ": " + detail
	}}
}

func renderSessionGoalExecutionError(err error) (string, bool) {
	if !usePortuguese() {
		return "", false
	}
	goal, ok := errors.AsType[*goalCommandAPIError](err)
	if !ok || goal.result.ReasonCode == nil || goal.Error() != err.Error() {
		return "", false
	}
	code := string(*goal.result.ReasonCode)
	label, found := portugueseOutput()[code]
	if !found || (!strings.HasPrefix(code, "goal_") && *goal.result.ReasonCode != contract.GoalReasonInstancePaused &&
		*goal.result.ReasonCode != contract.GoalReasonInstanceBudgetExhausted) {
		return "", false
	}
	return humanLabel(humanErrorPrefix) + code + ": " + label + goal.currentRunDetail(), true
}

func sessionGoalBundle(result contract.GoalCommandResult) outputBundle {
	return outputBundle{
		jsonValue: result,
		jsonl:     func(cmd *cobra.Command) error { return writeJSONLine(cmd, result) },
		human: func() (string, error) {
			return renderHumanSectionResult("Goal", sessionGoalRows(result))
		},
		toon: func() (string, error) {
			return renderToonObject(sessionGoalValue, sessionGoalFields(), sessionGoalValues(result)), nil
		},
	}
}

func sessionGoalRows(result contract.GoalCommandResult) []keyValue {
	rows := []keyValue{{Label: cliOutcomeValue, Value: stringOrDash(humanLabel(string(result.Outcome)))}}
	if result.ReasonCode != nil {
		rows = append(rows, keyValue{Label: cliReasonValue, Value: humanLabel(string(*result.ReasonCode))})
	}
	if result.ReplacedRunID != nil {
		rows = append(rows, keyValue{Label: "Replaced Run", Value: *result.ReplacedRunID})
	}
	if result.Snapshot != nil {
		rows = append(rows, goalSnapshotRows(result.Snapshot)...)
	}
	return rows
}

func goalSnapshotRows(snapshot *contract.GoalSnapshot) []keyValue {
	rows := []keyValue{
		{Label: cliRunValue, Value: snapshot.RunID},
		{Label: sessionStatusValue, Value: humanLabel(string(snapshot.Status))},
		{Label: "Objective", Value: snapshot.Objective},
		{
			Label: cliTurnsValue,
			Value: OutputHuman.count(snapshot.TurnsUsed) + "/" + OutputHuman.count(snapshot.TurnLimit),
		},
	}
	if snapshot.GoalSessionID != "" {
		rows = append(rows, keyValue{Label: sessionSessionValue, Value: snapshot.GoalSessionID})
	}
	if snapshot.InstanceID != "" {
		rows = append(rows, keyValue{Label: "Main chat of instance", Value: snapshot.InstanceID})
	}
	if snapshot.LinkState != "" {
		rows = append(rows, keyValue{Label: "Link state", Value: humanLabel(snapshot.LinkState)})
	}
	if snapshot.Branch != "" {
		rows = append(rows, keyValue{Label: worktreeBranchLabel, Value: snapshot.Branch})
	}
	if snapshot.WorktreeID != "" {
		rows = append(rows, keyValue{Label: worktreeLabel, Value: snapshot.WorktreeID})
	}
	if snapshot.SharedFolder {
		rows = append(rows, keyValue{Label: "Location", Value: humanLabel("Shared folder")})
	}
	return rows
}

func sessionGoalFields() []string {
	return []string{
		cliOutcomeKey, "reason_code", "replaced_run_id", agentKernelRunIDKey,
		sessionStatusKey, "objective", "turns_used", "turn_limit", goalLiveKey,
		"goal_session_id", "instance_id", "worktree_id", worktreeBranchKey, "link_state", "shared_folder",
	}
}

func sessionGoalValues(result contract.GoalCommandResult) []string {
	values := make([]string, len(sessionGoalFields()))
	values[0] = string(result.Outcome)
	if result.ReasonCode != nil {
		values[1] = string(*result.ReasonCode)
	}
	if result.ReplacedRunID != nil {
		values[2] = *result.ReplacedRunID
	}
	if result.Snapshot != nil {
		values[3] = result.Snapshot.RunID
		values[4] = string(result.Snapshot.Status)
		values[5] = result.Snapshot.Objective
		values[6] = fmt.Sprintf("%d", result.Snapshot.TurnsUsed)
		values[7] = fmt.Sprintf("%d", result.Snapshot.TurnLimit)
		values[8] = fmt.Sprintf("%t", result.Snapshot.Live)
		values[9] = result.Snapshot.GoalSessionID
		values[10] = result.Snapshot.InstanceID
		values[11] = result.Snapshot.WorktreeID
		values[12] = result.Snapshot.Branch
		values[13] = result.Snapshot.LinkState
		values[14] = fmt.Sprintf("%t", result.Snapshot.SharedFolder)
	}
	return values
}
