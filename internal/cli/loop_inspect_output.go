package cli

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
)

func loopInspectOutputBundle(response *contract.LoopResponse) outputBundle {
	summary := fmt.Sprintf("Loop %s v%d", response.Loop.Name, response.Loop.Version)
	bundle := loopOutputBundle(*response, summary)
	if response.Loop.EffectiveConfig == nil && response.Loop.EffectiveLifecycle == nil {
		return bundle
	}
	bundle.human = func() (string, error) {
		definition := renderHumanSection("Loop", []keyValue{
			{Label: automationNameValue, Value: response.Loop.Name},
			{Label: versionValue, Value: strconv.Itoa(response.Loop.Version)},
			{Label: authoredContextSourceValue, Value: humanLoopValue(string(response.Loop.Source))},
		})
		blocks := []string{definition}
		if effective := response.Loop.EffectiveConfig; effective != nil {
			blocks = append(blocks, renderHumanSection("Effective config", []keyValue{
				{
					Label: "Definition iteration cap",
					Value: OutputHuman.count(response.Loop.Definition.Contract.IterationCap),
				},
				{Label: "Iteration cap", Value: OutputHuman.count(effective.IterationCap)},
				{Label: "Reattempt strategy", Value: humanLoopValue(string(effective.ReattemptStrategy))},
				{Label: cliSourcesValue, Value: formatLoopConfigSources(effective.Sources)},
			}))
		}
		if lifecycle := response.Loop.EffectiveLifecycle; lifecycle != nil {
			blocks = append(blocks, renderHumanSection("Effective lifecycle defaults", []keyValue{
				{Label: "Retry attempts", Value: OutputHuman.count(lifecycle.RetryMaxAttempts)},
				{
					Label: "Retry backoff",
					Value: humanDuration(
						lifecycle.RetryBackoffBase,
					) + " .. " + humanDuration(
						lifecycle.RetryBackoffMax,
					),
				},
				{Label: "Silence window", Value: humanDuration(lifecycle.LivenessSilenceWindow)},
				{Label: "Resume death streak", Value: OutputHuman.count(lifecycle.ResumeDeathStreakLimit)},
				{
					Label: "Predicate cost",
					Value: humanLoopDecimal(strconv.FormatUint(lifecycle.PredicateCostLimit, 10)),
				},
				{Label: "Wait admissions", Value: OutputHuman.count(lifecycle.WaitAdmissionAttempts)},
				{Label: "Wait retry interval", Value: humanDuration(lifecycle.WaitAdmissionInterval)},
				{Label: "Admission horizon", Value: humanDuration(lifecycle.AdmissionHorizon)},
				{Label: cliSourcesValue, Value: formatLoopLifecycleSources(lifecycle.Sources)},
			}))
		}
		return renderHumanBlocks(blocks...), nil
	}
	return bundle
}

func formatLoopLifecycleSources(sources map[string]string) string {
	return formatLoopConfigSources(sources)
}

func formatLoopConfigSources(sources map[string]string) string {
	keys := slices.Sorted(maps.Keys(sources))
	items := make([]string, 0, len(keys))
	for _, key := range keys {
		items = append(items, key+"="+OutputHuman.domainLabel("loop_source.", sources[key]))
	}
	return strings.Join(items, ", ")
}

func humanLoopValue(value string) string {
	return OutputHuman.domainLabel("loop.", value)
}

func humanLoopDecimal(value string) string {
	if usePortuguese() {
		return portugueseAmount(value)
	}
	return value
}

func humanLoopGeneration(value *int64) string {
	if value == nil {
		return formatOptionalInt64(value)
	}
	return humanNumber(*value)
}
