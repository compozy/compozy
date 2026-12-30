package cli

import (
	"fmt"
	"strconv"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/store"
	"github.com/spf13/cobra"
)

const sessionPromptInterruptedKey = "interrupted"

const (
	goalLiveKey         = "live"
	entryIDField        = "entry_id"
	idempotencyKeyField = "idempotency_key"
	idempotencyKeyLabel = "Idempotency Key"
)

func sessionPromptCommandBundle(record SessionPromptRecord, target func() (string, bool)) outputBundle {
	bundle := sessionPromptBundle(record)
	prompt := record.Prompt
	if target == nil || prompt.Status != store.SessionPromptResultStatusAccepted ||
		prompt.Replayed || prompt.TargetSessionID == "" {
		return bundle
	}
	computer, selected := target()
	if selected && computer != localComputer {
		bundle.human = func() (string, error) {
			summary := fmt.Sprintf("%s  %s  %s\n", prompt.TargetSessionID, computer, humanSessionState("active"))
			if record.TargetMessageID == "" {
				return summary, nil
			}
			details, err := renderHumanSectionResult("Prompt", record.promptRows())
			return summary + details, err
		}
	}
	return bundle
}

func sessionPromptBundle(record SessionPromptRecord) outputBundle {
	if record.Prompt.Side != nil {
		side := record.Prompt.Side
		return outputBundle{jsonValue: record, human: func() (string, error) {
			return sideOpenedText(
				side.SessionID,
				record.Prompt.TargetSessionID,
				side.Seed,
				side.SourceTurnInProgress,
			), nil
		}, toon: func() (string, error) {
			return renderToonObject(
				"side",
				[]string{automationSessionIDKey, "seed"},
				[]string{side.SessionID, side.Seed},
			), nil
		}}
	}
	if record.Goal != nil {
		return goalCommandBundle(record.Prompt, *record.Goal)
	}
	if record.Prompt.Status == "" && len(record.Events) > 0 {
		return agentEventsBundle(record.Events)
	}
	return outputBundle{
		jsonValue: record,
		human: func() (string, error) {
			return renderHumanSectionResult("Prompt", record.promptRows())
		},
		toon: func() (string, error) {
			fields, values := sessionPromptFields(), sessionPromptValues(record.Prompt)
			if record.Prompt.WaitingForOperator {
				fields = append(fields, "waiting_for_operator", "stop_reason")
				values = append(values, "true", record.Prompt.StopReason)
			}
			if record.TargetMessageID != "" {
				fields = append(fields, "target_message_id", "target_idempotency_key")
				values = append(values, record.TargetMessageID, record.TargetIdempotencyKey)
			}
			return renderToonObject("prompt", fields, values), nil
		},
	}
}

type goalCommandOutput struct {
	contract.GoalCommandResult
	MessageID      string `json:"message_id"`
	IdempotencyKey string `json:"idempotency_key"`
}

func goalCommandBundle(prompt SessionPromptResultRecord, result contract.GoalCommandResult) outputBundle {
	output := goalCommandOutput{
		GoalCommandResult: result,
		MessageID:         prompt.MessageID,
		IdempotencyKey:    prompt.IdempotencyKey,
	}
	return outputBundle{
		jsonValue: output,
		jsonl: func(cmd *cobra.Command) error {
			return writeJSONLine(cmd, output)
		},
		human: func() (string, error) {
			return renderHumanSectionResult("Goal", goalCommandRows(prompt, result))
		},
		toon: func() (string, error) {
			return renderToonObject(sessionGoalValue, goalCommandFields(), goalCommandValues(prompt, result)), nil
		},
	}
}

func goalCommandRows(prompt SessionPromptResultRecord, result contract.GoalCommandResult) []keyValue {
	rows := sessionGoalRows(result)
	rows = append(rows,
		keyValue{Label: cliMessageIDValue, Value: stringOrDash(prompt.MessageID)},
		keyValue{Label: idempotencyKeyLabel, Value: stringOrDash(prompt.IdempotencyKey)},
	)
	return rows
}

func goalCommandFields() []string {
	return []string{
		cliOutcomeKey, "reason_code", "replaced_run_id", agentKernelRunIDKey, sessionStatusKey,
		"objective", "turns_used", "turn_limit", goalLiveKey, cliOutputMessageIDKey, idempotencyKeyField,
	}
}

func goalCommandValues(prompt SessionPromptResultRecord, result contract.GoalCommandResult) []string {
	values := make([]string, len(goalCommandFields()))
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
		values[6] = strconv.Itoa(result.Snapshot.TurnsUsed)
		values[7] = strconv.Itoa(result.Snapshot.TurnLimit)
		values[8] = strconv.FormatBool(result.Snapshot.Live)
	}
	values[9] = prompt.MessageID
	values[10] = prompt.IdempotencyKey
	return values
}

func (record *SessionPromptRecord) promptRows() []keyValue {
	rows := sessionPromptRows(record.Prompt)
	if record.TargetMessageID != "" {
		rows = append(rows, keyValue{Label: "Target Message ID", Value: record.TargetMessageID},
			keyValue{Label: "Target Idempotency Key", Value: record.TargetIdempotencyKey})
	}
	return rows
}

func sessionPromptRows(result SessionPromptResultRecord) []keyValue {
	rows := []keyValue{
		{Label: sessionStatusValue, Value: stringOrDash(humanLabel(result.Status))},
	}
	if result.Disposition != "" {
		rows = append(rows, keyValue{Label: "Disposition", Value: humanLabel(string(result.Disposition))})
	}
	if result.WaitingForOperator {
		rows = append(rows,
			keyValue{Label: "Waiting for operator", Value: humanBool(result.WaitingForOperator)},
			keyValue{Label: sessionStopReason, Value: humanLabel(result.StopReason)},
		)
	}
	if result.SteerDelivery != "" {
		rows = append(rows, keyValue{Label: "Steer Delivery", Value: humanLabel(string(result.SteerDelivery))})
	}
	if result.MessageID != "" {
		rows = append(rows, keyValue{Label: cliMessageIDValue, Value: result.MessageID})
	}
	if result.IdempotencyKey != "" {
		rows = append(rows, keyValue{Label: idempotencyKeyLabel, Value: result.IdempotencyKey})
	}

	if result.Mode != "" {
		rows = append(rows, keyValue{Label: cliOutputModeValue, Value: humanLabel(string(result.Mode))})
	}
	if result.Delivery != "" {
		rows = append(rows, keyValue{Label: cliDeliveryValue, Value: humanLabel(string(result.Delivery))})
	}
	if result.QueueEntryID != "" {
		rows = append(rows, keyValue{Label: "Queue Entry", Value: result.QueueEntryID})
	}
	if result.QueuePosition > 0 {
		rows = append(rows, keyValue{Label: "Queue Position", Value: OutputHuman.count(result.QueuePosition)})
	}
	if result.QueueGeneration > 0 {
		rows = append(rows, keyValue{Label: "Queue Generation", Value: strconv.FormatInt(result.QueueGeneration, 10)})
	}
	if result.PreviousTurnID != "" {
		rows = append(rows, keyValue{Label: "Previous Turn", Value: result.PreviousTurnID})
	}
	if result.NewTurnID != "" {
		rows = append(rows, keyValue{Label: "New Turn", Value: result.NewTurnID})
	}
	if result.CanceledQueuedEntries > 0 {
		rows = append(rows, keyValue{Label: "Canceled Queued", Value: OutputHuman.count(result.CanceledQueuedEntries)})
	}
	return rows
}

func sessionPromptFields() []string {
	return []string{
		"disposition", "steer_delivery", sessionTurnIDKey, entryIDField,
		cliOutputMessageIDKey, "idempotency_key", cliReplayedKey,
		sessionStatusKey,
		cliOutputModeKey,
		cliDeliveryKey,
		"queue_entry_id",
		"queue_position",
		"queue_generation",
		"previous_turn_id",
		"new_turn_id",
		"canceled_queued_entries",
	}
}

func sessionPromptValues(result SessionPromptResultRecord) []string {
	return []string{
		string(result.Disposition), string(result.SteerDelivery), result.TurnID, result.EntryID,
		result.MessageID, result.IdempotencyKey, strconv.FormatBool(result.Replayed),
		result.Status,
		string(result.Mode),
		string(result.Delivery),
		result.QueueEntryID,
		strconv.Itoa(result.QueuePosition),
		strconv.FormatInt(result.QueueGeneration, 10),
		result.PreviousTurnID,
		result.NewTurnID,
		strconv.Itoa(result.CanceledQueuedEntries),
	}
}
