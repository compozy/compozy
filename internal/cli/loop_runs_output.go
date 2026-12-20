package cli

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

func loopStatusOutputBundle(response *contract.LoopRunResponse) outputBundle {
	bundle := loopOutputBundle(response, fmt.Sprintf("Loop run %s is %s", response.Run.ID, response.Run.Status))
	bundle.jsonl = func(cmd *cobra.Command) error {
		return writeJSONLine(cmd, response)
	}
	bundle.human = func() (string, error) {
		fields := []keyValue{
			{Label: "ID", Value: stringOrDash(response.Run.ID)},
			{Label: "Loop", Value: stringOrDash(response.Run.LoopName)},
			{Label: automationStatusValue, Value: stringOrDash(humanLoopValue(string(response.Run.Status)))},
		}
		if reason := strings.TrimSpace(response.Run.PauseReason); reason != "" {
			fields = append(fields, keyValue{Label: "Pause reason", Value: reason})
		}
		if terminal := response.Run.Terminal; terminal != nil {
			fields = append(fields,
				keyValue{Label: "Terminal cause", Value: stringOrDash(terminal.Cause)},
				keyValue{Label: "Terminal reason", Value: stringOrDash(terminal.ReasonCode)},
				keyValue{Label: "Deciding node", Value: stringOrDash(terminal.NodeID)},
			)
		}
		fields = append(fields,
			keyValue{Label: "Completion", Value: stringOrDash(humanLoopValue(string(response.Run.CompletionState)))},
			keyValue{Label: cliGenerationValue, Value: humanNumber(response.Run.Generation)},
			keyValue{Label: "Best Generation", Value: humanLoopGeneration(response.Run.BestGeneration)},
			keyValue{Label: "Best Score", Value: humanLoopDecimal(formatOptionalFloat64(response.Run.BestScore))},
			keyValue{Label: cliCompletedValue, Value: stringOrDash(humanTimePtr(response.Run.CompletedAt))},
		)
		run := renderHumanSection("Loop run", fields)
		rows := make([][]string, 0, len(response.Generations))
		for _, generation := range response.Generations {
			rows = append(rows, []string{
				humanNumber(generation.Generation),
				humanNumber(generation.ParentGeneration),
				humanLoopValue(string(generation.Origin)),
				formatLoopVerdicts(generation.Verdicts),
				OutputHuman.count(len(generation.Outputs)),
			})
		}
		generations := renderHumanTable(
			"Generations",
			[]string{"GENERATION", "PARENT", cliOriginHeader, "VERDICTS", "OUTPUTS"},
			rows,
		)
		effective := renderHumanSection("Effective config", []keyValue{
			{Label: "Iteration cap", Value: OutputHuman.count(response.EffectiveConfig.IterationCap)},
			{Label: "Reattempt strategy", Value: humanLoopValue(string(response.EffectiveConfig.ReattemptStrategy))},
			{Label: cliSourcesValue, Value: formatLoopConfigSources(response.EffectiveConfig.Sources)},
		})
		return renderHumanBlocks(run, effective, generations), nil
	}
	return bundle
}

func loopRunsOutputBundle(
	response contract.LoopRunsResponse,
	now func() time.Time,
	projectNames ...map[string]string,
) outputBundle {
	items := loopRunCLIJSONItems(response.Runs)
	jsonResponse := struct {
		Items      []loopRunCLIJSONItem `json:"items"`
		NextCursor string               `json:"next_cursor"`
	}{Items: items, NextCursor: response.NextCursor}
	bundle := listBundle(
		response,
		response.Runs,
		"Loop runs",
		[]string{cliStatusHeader, cliProfileHeader, cliLoopHeader, "PROGRESS", cliStartedHeader, loopDurationHeader},
		"loop_runs",
		[]string{
			"id",
			profileNameOutputKey,
			"loop_name",
			automationStatusKey,
			configAttentionKey,
			"progress",
			"completion_state",
			loopGenerationKey,
			"best_generation",
			"best_score",
		},
		func(run contract.LoopRunPayload) []string { return loopRunSummaryRow(&run, now) },
		func(run contract.LoopRunPayload) []string { return loopRunSummaryTOONRow(&run) },
	)
	bundle.jsonValue = jsonResponse
	bundle.jsonl = func(cmd *cobra.Command) error {
		return writeJSONLines(cmd, items)
	}
	bundle.human = func() (string, error) {
		rows := make([][]string, 0, len(response.Runs))
		for index := range response.Runs {
			row := loopRunSummaryRow(&response.Runs[index], now)
			if len(projectNames) > 0 {
				row = append([]string{projectNames[0][response.Runs[index].WorkspaceID]}, row...)
			}
			rows = append(rows, row)
		}
		headers := []string{
			cliStatusHeader,
			cliProfileHeader,
			cliLoopHeader,
			"PROGRESS",
			cliStartedHeader,
			loopDurationHeader,
		}
		if len(projectNames) > 0 {
			headers = append([]string{cliProjectHeader}, headers...)
		}
		return renderLoopReadTable(headers, rows), nil
	}
	return bundle
}

type loopRunCLIJSONItem struct {
	payload *contract.LoopRunPayload
}

func loopRunCLIJSONItems(runs []contract.LoopRunPayload) []loopRunCLIJSONItem {
	items := make([]loopRunCLIJSONItem, 0, len(runs))
	for index := range runs {
		items = append(items, loopRunCLIJSONItem{payload: &runs[index]})
	}
	return items
}

func (item loopRunCLIJSONItem) MarshalJSON() ([]byte, error) {
	raw, err := json.Marshal(item.payload)
	if err != nil {
		return nil, fmt.Errorf("encode Loop run payload: %w", err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, fmt.Errorf("decode Loop run payload: %w", err)
	}
	delete(fields, "id")
	fields["run_id"] = item.payload.ID
	encoded, err := json.Marshal(fields)
	if err != nil {
		return nil, fmt.Errorf("encode Loop runs CLI item: %w", err)
	}
	return encoded, nil
}

func loopRunSummaryRow(run *contract.LoopRunPayload, now func() time.Time) []string {
	status := loopRunStatusLabel(run)
	progress := "—"
	if run.Progress.StepsTotal > 0 && !terminalLoopStatus(string(run.Status)) {
		progress = fmt.Sprintf(
			humanLabel("step %s/%s · r%s"),
			OutputHuman.count(run.Progress.StepsDone),
			OutputHuman.count(run.Progress.StepsTotal),
			OutputHuman.count(run.Progress.Round),
		)
	}
	duration := "—"
	if !run.StartedAt.IsZero() && !run.LastProgressAt.Before(run.StartedAt) {
		duration = formatLoopReadDuration(run.LastProgressAt.Sub(run.StartedAt))
	}
	if attention := loopRunAttentionText(run.Attention, now); attention != "—" {
		duration += "   " + attention
	}
	started := "—"
	if !run.StartedAt.IsZero() {
		started = run.StartedAt.Local().Format("15:04")
	}
	return []string{
		status,
		stringOrDash(run.ProfileName),
		stringOrDash(run.LoopName),
		progress,
		started,
		duration,
	}
}

func formatLoopReadDuration(duration time.Duration) string {
	duration = duration.Round(time.Second)
	if duration%time.Minute == 0 {
		return fmt.Sprintf("%dm", int64(duration/time.Minute))
	}
	return duration.String()
}

func loopRunStatusLabel(run *contract.LoopRunPayload) string {
	if run.Attention != nil {
		return humanLabel(loopNeedsYouLabel)
	}
	status := humanLoopValue(string(run.Status))
	if run.Terminal != nil && strings.TrimSpace(run.Terminal.ReasonCode) != "" &&
		run.Terminal.Status == run.Status {
		status += " (" + strings.TrimSpace(run.Terminal.ReasonCode) + ")"
	}
	return status
}

func loopRunSummaryTOONRow(run *contract.LoopRunPayload) []string {
	return []string{
		stringOrDash(run.ID),
		stringOrDash(run.ProfileName),
		stringOrDash(run.LoopName),
		stringOrDash(string(run.Status)),
		loopRunAttentionLabel(run.Attention),
		fmt.Sprintf("%d/%d", run.Progress.StepsDone, run.Progress.StepsTotal),
		stringOrDash(string(run.CompletionState)),
		strconv.FormatInt(run.Generation, 10),
		formatOptionalInt64(run.BestGeneration),
		formatOptionalFloat64(run.BestScore),
	}
}

func loopRunAttentionText(attention *contract.LoopRunAttention, now func() time.Time) string {
	if attention == nil {
		return "—"
	}
	value := fmt.Sprintf("%s (%s)", humanLoopValue(attention.Kind), OutputHuman.count(attention.Count))
	if age := formatAge(now, attention.Since); age != "" {
		value += " · " + age
	}
	return value
}

func loopRunAttentionLabel(attention *contract.LoopRunAttention) string {
	if attention == nil {
		return "—"
	}
	return fmt.Sprintf("%s (%d)", attention.Kind, attention.Count)
}

func formatLoopVerdicts(verdicts []contract.LoopGateVerdictPayload) string {
	if len(verdicts) == 0 {
		return "--"
	}
	items := make([]string, 0, len(verdicts))
	for _, verdict := range verdicts {
		value := fmt.Sprintf("%s=%s", verdict.GateID, OutputHuman.domainLabel("loop_verdict.", string(verdict.Outcome)))
		if verdict.Score != nil {
			value += "@" + humanLoopDecimal(strconv.FormatFloat(*verdict.Score, 'f', -1, 64))
		}
		items = append(items, value)
	}
	return strings.Join(items, ", ")
}

func formatOptionalInt64(value *int64) string {
	if value == nil {
		return "--"
	}
	return strconv.FormatInt(*value, 10)
}

func formatOptionalFloat64(value *float64) string {
	if value == nil {
		return "--"
	}
	return strconv.FormatFloat(*value, 'f', -1, 64)
}
