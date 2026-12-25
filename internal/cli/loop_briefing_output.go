package cli

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/spf13/cobra"
)

func loopWhyOutputBundle(response contract.LoopBriefingResponse) outputBundle {
	return outputBundle{
		jsonValue: response,
		jsonl: func(cmd *cobra.Command) error {
			return writeJSONLine(cmd, response)
		},
		human: func() (string, error) {
			label := strings.ToUpper(strings.ReplaceAll(humanLoopValue(string(response.Status)), "-", " "))
			if response.Tone == looppkg.BriefingToneNeedsYou {
				label = humanLabel(loopNeedsYouLabel)
			}
			lines := loopWhyHeadline(response, label)
			if response.Detail != "" {
				lines = append(lines, humanLoopBriefingDetail(&response))
			}
			if len(response.Blockers) == 0 && !terminalLoopStatus(string(response.Status)) {
				lines = append(lines, fmt.Sprintf(
					humanLabel("Nothing needs you. %s of %s steps done."),
					OutputHuman.count(response.Progress.StepsDone),
					OutputHuman.count(response.Progress.StepsTotal),
				))
			}
			for _, blocker := range response.Blockers {
				if blocker.Unblocker != "" {
					lines = append(lines, humanLabel("Unblock: ")+blocker.Unblocker)
				}
			}
			if !terminalLoopStatus(string(response.Status)) {
				lines = append(lines, fmt.Sprintf(
					humanLabel("Watch: compozy loop events %s --follow"),
					response.RunID,
				))
			}
			return strings.Join(lines, "\n"), nil
		},
		toon: func() (string, error) {
			raw, err := json.Marshal(response)
			if err != nil {
				return "", fmt.Errorf("cli: encode briefing toon: %w", err)
			}
			return string(raw), nil
		},
	}
}

func loopWhyHeadline(response contract.LoopBriefingResponse, label string) []string {
	if response.Outcome == nil {
		return []string{
			fmt.Sprintf(
				humanLabel(
					"%s · round %s — %s",
				),
				label,
				OutputHuman.count(response.Progress.Round),
				humanLoopBriefingHeadline(&response),
			),
		}
	}
	rounds := "rounds"
	if response.Progress.Round == 1 {
		rounds = loopRoundLabel
	}
	layout := "2006-01-02 15:04"
	if usePortuguese() {
		layout = "02/01/2006 15:04"
	}
	lines := []string{fmt.Sprintf(
		humanLabel("%s · finished %s after %s %s (%s)"),
		label,
		response.Outcome.At.Local().Format(layout),
		OutputHuman.count(response.Progress.Round),
		humanLabel(rounds),
		stringOrDash(humanDuration(response.Usage.Duration)),
	)}
	lines = append(lines, humanLoopUsage(response.Usage))
	for _, artifact := range response.Artifacts {
		produced := artifact.Name
		if artifact.Output != "" {
			produced += fmt.Sprintf(humanLabel(" (output %q)"), artifact.Output)
		}
		lines = append(lines, humanLabel("Produced: ")+produced)
	}
	return lines
}

func formatLoopTokenCount(tokens int64) string {
	if tokens < 1000 {
		return strconv.FormatInt(tokens, 10)
	}
	return strconv.FormatInt(tokens/1000, 10) + "k"
}

func humanLoopUsage(usage looppkg.RunUsage) string {
	if !usePortuguese() {
		return fmt.Sprintf("Spent %s tokens · $%.2f · %.0f%% of budget",
			formatLoopTokenCount(usage.Tokens), usage.CostUSD, usage.BudgetUsedPct)
	}
	return fmt.Sprintf(humanLabel("Spent %s · $%s · %s%% of budget"),
		humanQuantity(usage.Tokens, "1 token", "%s tokens"),
		portugueseAmount(fmt.Sprintf("%.2f", usage.CostUSD)),
		portugueseAmount(fmt.Sprintf("%.0f", usage.BudgetUsedPct)),
	)
}

func humanLoopBriefingHeadline(response *contract.LoopBriefingResponse) string {
	headline := response.Headline
	if !usePortuguese() {
		return headline
	}
	if count := len(response.Blockers); count != 0 {
		kind := strings.ReplaceAll(response.Blockers[0].Kind, "_", " ")
		if count == 1 && headline == fmt.Sprintf("This run needs attention: %s.", kind) {
			return fmt.Sprintf(humanLabel("This run needs attention: %s."), humanLoopValue(kind))
		}
		if headline == fmt.Sprintf("This run has %d blockers; first: %s.", count, kind) {
			return fmt.Sprintf(
				humanLabel("This run has %s blockers; first: %s."),
				OutputHuman.count(count),
				humanLoopValue(kind),
			)
		}
	}
	round := response.Progress.Round
	if headline == fmt.Sprintf("Run is active in round %d.", round) {
		return fmt.Sprintf(humanLabel("Run is active in round %s."), OutputHuman.count(round))
	}
	if body, ok := strings.CutPrefix(headline, "Running step "); ok {
		if id, found := strings.CutSuffix(body, fmt.Sprintf(" in round %d.", round)); found {
			return fmt.Sprintf(humanLabel("Running step %s in round %s."), id, OutputHuman.count(round))
		}
	}
	return OutputHuman.domainLabel("loop_briefing.", headline)
}

func humanLoopBriefingDetail(response *contract.LoopBriefingResponse) string {
	if !usePortuguese() {
		return response.Detail
	}
	progress := response.Progress
	expected := fmt.Sprintf(
		"%d of %d steps are complete in round %d.", progress.StepsDone, progress.StepsTotal, progress.Round,
	)
	prefix := ""
	if response.Outcome != nil {
		if message := strings.TrimSpace(response.Outcome.Message); message != "" {
			prefix = message + ". "
		}
	}
	if response.Detail != prefix+expected {
		return OutputHuman.domainLabel("loop_briefing.", response.Detail)
	}
	return prefix + fmt.Sprintf(
		humanLabel("%s of %s steps are complete in round %s."),
		OutputHuman.count(
			progress.StepsDone,
		),
		OutputHuman.count(progress.StepsTotal),
		OutputHuman.count(progress.Round),
	)
}
