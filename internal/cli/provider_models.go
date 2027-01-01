package cli

import (
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/modelcatalog"
	"github.com/spf13/cobra"
)

const (
	providerModelHiddenKey      = "hidden"
	providerModelLabelPrefix    = "provider_model."
	providerModelsErrorValue    = "Error"
	providerModelsModelValue    = "Model"
	providerModelsAvailableKey  = "available"
	providerModelsProviderIDKey = "provider_id"
)

const providerModelAvailabilityUnknown = "unknown"

const (
	providerModelViewAll     = "all"
	providerModelViewCurated = "curated"
)

func newProviderModelsCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "models",
		Short: "Inspect and refresh the provider model catalog",
	}
	cmd.AddCommand(newProviderModelsListCommand(deps))
	cmd.AddCommand(newProviderModelsSetCommand(deps))
	cmd.AddCommand(newProviderModelsRefreshCommand(deps))
	cmd.AddCommand(newProviderModelsStatusCommand(deps))
	return cmd
}

func newProviderModelsListCommand(deps commandDeps) *cobra.Command {
	var sourceID string
	var refresh bool
	var includeStale bool
	var all bool
	cmd := &cobra.Command{
		Use:   "list [provider]",
		Short: "List provider model catalog entries",
		Args:  optionalProviderArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			providerID := providerArgValue(args)
			view := providerModelViewCurated
			if all {
				view = providerModelViewAll
			}
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			record, err := client.ListProviderModels(cmd.Context(), ProviderModelListQuery{
				ProviderID:   providerID,
				SourceID:     sourceID,
				View:         view,
				Refresh:      refresh,
				IncludeStale: includeStale,
			})
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, providerModelListBundle(record))
		},
	}
	cmd.Flags().StringVar(&sourceID, "source", "", "Filter by catalog source id")
	cmd.Flags().BoolVar(&all, "all", false, "Include hidden and deprecated catalog models")
	cmd.Flags().BoolVar(&refresh, "refresh", false, "Refresh sources before listing models")
	cmd.Flags().BoolVar(&includeStale, "include-stale", false, "Include stale source rows")
	addWideTableFlag(cmd)
	return cmd
}

func newProviderModelsSetCommand(deps commandDeps) *cobra.Command {
	var hidden bool
	var featured bool
	var deprecated bool
	var defaultEffort string
	var defaultSpeed string
	cmd := &cobra.Command{
		Use:   "set <provider> <model>",
		Short: "Curate one provider model",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			providerID := strings.TrimSpace(args[0])
			modelID := strings.TrimSpace(args[1])
			if providerID == "" || modelID == "" {
				return cliErrorf("provider and model ids cannot be blank")
			}
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			request := ProviderModelCurationRequest{ModelID: modelID}
			if cmd.Flags().Changed(providerModelHiddenKey) {
				request.Hidden = &hidden
			}
			if cmd.Flags().Changed("featured") {
				request.Featured = &featured
			}
			if cmd.Flags().Changed("deprecated") {
				request.Deprecated = &deprecated
			}
			if cmd.Flags().Changed("default-effort") {
				request.DefaultReasoningEffort = new(contract.ReasoningEffort(strings.TrimSpace(defaultEffort)))
			}
			if cmd.Flags().Changed("default-speed") {
				request.DefaultSpeed = new(contract.Speed(strings.TrimSpace(defaultSpeed)))
			}
			record, err := client.CurateProviderModel(cmd.Context(), providerID, request)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, providerModelCurationBundle(&record))
		},
	}
	cmd.Flags().BoolVar(&hidden, providerModelHiddenKey, false, "Set whether the model is hidden")
	cmd.Flags().BoolVar(&featured, "featured", false, "Set whether the model is featured")
	cmd.Flags().BoolVar(&deprecated, "deprecated", false, "Set whether the model is deprecated")
	cmd.Flags().StringVar(&defaultEffort, "default-effort", "", "Set the model's default reasoning effort")
	cmd.Flags().StringVar(&defaultSpeed, "default-speed", "", "Set the model's default speed")
	return cmd
}

func newProviderModelsRefreshCommand(deps commandDeps) *cobra.Command {
	var sourceID string
	var force bool
	var requestID string
	cmd := &cobra.Command{
		Use:   "refresh [provider]",
		Short: "Refresh provider model catalog sources",
		Args:  optionalProviderArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			record, err := client.RefreshProviderModels(
				cmd.Context(),
				providerArgValue(args),
				ProviderModelRefreshRequest{
					SourceID:  sourceID,
					Force:     force,
					RequestID: requestID,
				},
			)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, providerModelRefreshBundle(record))
		},
	}
	cmd.Flags().StringVar(&sourceID, "source", "", "Refresh only one catalog source id")
	cmd.Flags().BoolVar(&force, "force", false, "Force refresh even when cached status is fresh")
	cmd.Flags().StringVar(&requestID, "request-id", "", "Refresh request id for daemon logs")
	return cmd
}

func newProviderModelsStatusCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "status [provider]",
		Short: "Show provider model catalog source status",
		Args:  optionalProviderArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			record, err := client.ProviderModelStatus(cmd.Context(), providerArgValue(args))
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, providerModelStatusBundle(record))
		},
	}
	addWideTableFlag(cmd)
	return cmd
}

func providerModelListBundle(record ProviderModelListRecord) outputBundle {
	return listBundle(
		record,
		record.Models,
		"Provider Models",
		[]string{
			agentKernelProviderValue,
			providerModelsModelValue,
			"Curated",
			"Hidden",
			"Deprecated",
			"Featured",
			"Default Effort",
			cliAvailableValue,
			authoredContextStateValue,
			outputStaleValue,
			cliSourcesValue,
			"Refreshed",
		},
		"provider_models",
		[]string{
			providerModelsProviderIDKey,
			"model_id",
			providerModelViewCurated,
			providerModelHiddenKey,
			"deprecated",
			"featured",
			"default_reasoning_effort",
			providerModelsAvailableKey,
			"availability_state",
			outputStaleKey,
			cliSourcesKey,
			"refreshed_at",
		},
		OutputHuman.providerModelRow,
		OutputToon.providerModelRow,
	)
}

func (format OutputFormat) providerModelRow(model ProviderModelRecord) []string {
	refreshed := model.RefreshedAt
	state := model.AvailabilityState
	if format == OutputHuman {
		refreshed = humanRFC3339(refreshed)
		state = humanState(providerModelLabelPrefix, state)
	}
	return []string{
		model.ProviderID,
		model.ModelID,
		format.label(providerModelBoolString(model.Curated)),
		format.label(providerModelBoolString(model.Hidden)),
		format.label(providerModelBoolString(model.Deprecated)),
		format.label(providerModelBoolString(model.Featured)),
		format.label(providerModelEffortString(model.DefaultReasoningEffort)),
		format.label(providerModelNullableBoolString(model.Available)),
		state,
		format.label(providerModelBoolString(model.Stale)),
		providerModelSourceSummary(model.Sources),
		refreshed,
	}
}

func providerModelCurationBundle(record *ProviderModelCurationRecord) outputBundle {
	model := record.Model
	return outputBundle{
		jsonValue: record,
		human: func() (string, error) {
			rows := []keyValue{
				{Label: agentKernelProviderValue, Value: model.ProviderID},
				{Label: providerModelsModelValue, Value: model.ModelID},
				{Label: "Curated", Value: humanBool(model.Curated)},
				{Label: "Hidden", Value: humanBool(model.Hidden)},
				{Label: "Deprecated", Value: humanBool(model.Deprecated)},
				{Label: "Featured", Value: humanBool(model.Featured)},
				{Label: "Default Effort", Value: humanLabel(providerModelEffortString(model.DefaultReasoningEffort))},
				{Label: cliAppliedValue, Value: humanBool(record.Apply.Applied)},
				{Label: cliLifecycleValue, Value: humanState("settings_apply.", string(record.Apply.Lifecycle))},
				{Label: cliActiveGenerationValue, Value: fmt.Sprintf("%d", record.Apply.ActiveGeneration)},
			}
			return renderHumanSection("Provider Model Curation", rows), nil
		},
		toon: func() (string, error) {
			return renderToonObject(
				"provider_model_curation",
				[]string{
					providerModelsProviderIDKey,
					"model_id",
					providerModelViewCurated,
					providerModelHiddenKey,
					"deprecated",
					"featured",
					"default_reasoning_effort",
					cliAppliedKey,
					cliLifecycleKey,
					cliActiveGenerationKey,
				},
				[]string{
					model.ProviderID,
					model.ModelID,
					providerModelBoolString(model.Curated),
					providerModelBoolString(model.Hidden),
					providerModelBoolString(model.Deprecated),
					providerModelBoolString(model.Featured),
					providerModelEffortString(model.DefaultReasoningEffort),
					providerModelBoolString(record.Apply.Applied),
					string(record.Apply.Lifecycle),
					fmt.Sprintf("%d", record.Apply.ActiveGeneration),
				},
			), nil
		},
	}
}

func providerModelRefreshBundle(record ProviderModelRefreshRecord) outputBundle {
	return providerModelSourceStatusBundle("Provider Model Refresh", "provider_model_refresh", record, record.Sources)
}

func providerModelStatusBundle(record ProviderModelStatusRecord) outputBundle {
	return providerModelSourceStatusBundle("Provider Model Status", "provider_model_status", record, record.Sources)
}

func providerModelSourceStatusBundle(
	humanTitle string,
	toonName string,
	jsonValue any,
	sources []ProviderModelSourceStatusRecord,
) outputBundle {
	return listBundle(
		jsonValue,
		sources,
		humanTitle,
		[]string{
			agentKernelProviderValue,
			authoredContextSourceValue,
			cliOutputKindValue,
			authoredContextStateValue,
			"Rows",
			"Stale",
			providerModelsErrorValue,
			"Reason",
		},
		toonName,
		[]string{
			providerModelsProviderIDKey,
			"source_id",
			"source_kind",
			"refresh_state",
			"row_count",
			"stale",
			"last_error",
			"failure_reason",
		},
		OutputHuman.providerModelSourceRow,
		OutputToon.providerModelSourceRow,
	)
}

func (format OutputFormat) providerModelSourceRow(source ProviderModelSourceStatusRecord) []string {
	if format == OutputHuman {
		source.LastError = format.providerModelRefreshMessage(source)
		source.SourceKind = humanState(providerModelLabelPrefix, source.SourceKind)
		source.RefreshState = humanState(providerModelLabelPrefix, source.RefreshState)
		source.FailureReason = humanState(providerModelLabelPrefix, source.FailureReason)
	}
	return []string{
		source.ProviderID,
		source.SourceID,
		source.SourceKind,
		source.RefreshState,
		format.count(source.RowCount),
		format.label(providerModelBoolString(source.Stale)),
		source.LastError,
		source.FailureReason,
	}
}

func (format OutputFormat) providerModelRefreshMessage(source ProviderModelSourceStatusRecord) string {
	message, guidance := providerModelRefreshGuidance(source)
	if guidance {
		return format.label(message)
	}
	return message
}

// providerModelRefreshGuidance returns the English refresh guidance for a source.
// It reports false when it keeps the raw daemon error.
func providerModelRefreshGuidance(source ProviderModelSourceStatusRecord) (string, bool) {
	switch source.FailureReason {
	case "auth_required":
		return "Sign in to update the model list.", true
	case "timeout":
		return "The model list took too long to update. Try refreshing again.", true
	}
	if source.RefreshState == string(modelcatalog.RefreshStateFailed) {
		return "Could not update the model list. Try refreshing again.", true
	}
	return source.LastError, false
}

func optionalProviderArg() cobra.PositionalArgs {
	return func(_ *cobra.Command, args []string) error {
		if len(args) > 1 {
			count := len(args)
			return &cliContextError{render: func(format OutputFormat) string {
				return fmt.Sprintf(format.label("accepts at most 1 arg(s), received %s"), format.count(count))
			}}
		}
		if len(args) == 1 && strings.TrimSpace(args[0]) == "" {
			return cliErrorf("provider id cannot be blank")
		}
		return nil
	}
}

func providerArgValue(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return strings.TrimSpace(args[0])
}

func providerModelSourceSummary(sources []contract.ModelCatalogSourceRefPayload) string {
	if len(sources) == 0 {
		return ""
	}
	values := make([]string, 0, len(sources))
	for _, source := range sources {
		values = append(values, source.SourceID)
	}
	return strings.Join(values, ",")
}

func providerModelNullableBoolString(value *bool) string {
	if value == nil {
		return providerModelAvailabilityUnknown
	}
	return providerModelBoolString(*value)
}

func providerModelEffortString(value *contract.ReasoningEffort) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(string(*value))
}

func providerModelBoolString(value bool) string {
	if value {
		return toolBoolTrue
	}
	return toolBoolFalse
}
