package modelcatalog

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/providerexec"
)

const providerDefaultOption = "default"

// ACPModelProbe reads model options advertised by a short-lived ACP session.
type ACPModelProbe interface {
	InspectModels(context.Context, ACPModelProbeRequest) (acp.SessionModelInspection, error)
}

// ACPModelProbeRequest captures one provider ACP discovery invocation.
type ACPModelProbeRequest struct {
	ProviderID    string
	Command       string
	Cwd           string
	Env           []string
	Timeout       time.Duration
	ProviderRoute acp.ProviderRoute
	ModelOwners   map[string]string
}

// SessionACPModelProbe reads advertised model options through ACP.
type SessionACPModelProbe struct{}

var _ ACPModelProbe = SessionACPModelProbe{}

// InspectModels selects each model in a disposable ACP session to read its options.
func (SessionACPModelProbe) InspectModels(
	ctx context.Context,
	req ACPModelProbeRequest,
) (acp.SessionModelInspection, error) {
	providerID := strings.TrimSpace(req.ProviderID)
	inspection, err := acp.InspectSessionModels(ctx, acp.SessionInspectionRequest{
		AgentName:         providerID,
		ProviderName:      providerID,
		Command:           strings.TrimSpace(req.Command),
		Cwd:               strings.TrimSpace(req.Cwd),
		Env:               slices.Clone(req.Env),
		ProviderRoute:     req.ProviderRoute,
		ModelOwners:       maps.Clone(req.ModelOwners),
		TelemetryProvider: providerID,
		// OpenCode announces builtin models first and its full catalog later;
		// other ACP providers keep the immediate snapshot instead of awaiting a
		// catalog budget on every refresh.
		WaitForModelCatalog: compozyconfig.CanonicalProviderName(providerID) == liveSourcesOpencodeKey,
	})
	if err != nil {
		return acp.SessionModelInspection{}, fmt.Errorf(
			"model catalog: inspect %s ACP model options: %w",
			providerID,
			err,
		)
	}
	return inspection, nil
}

// listACP discovers each model independently before publishing an atomic source snapshot.
func (s *LiveProviderSource) listACP(
	ctx context.Context,
	provider compozyconfig.ProviderConfig,
	targetCommand string,
	env []string,
	expectedFingerprint string,
	timeout time.Duration,
	now time.Time,
) ([]ModelRow, error) {
	if s.acpProbe == nil {
		return nil, errors.New("model catalog: ACP model probe is required")
	}
	probeProvider := provider
	if strings.TrimSpace(targetCommand) != "" {
		probeProvider.Command = targetCommand
	}
	cwd := strings.TrimSpace(s.workingDir)
	env, err := nativeCLIACPEnv(probeProvider, env, cwd)
	if err != nil {
		return nil, err
	}
	route, owners, err := s.resolveACPProviderRoute(ctx, provider, expectedFingerprint)
	if err != nil {
		return nil, err
	}
	if route == nil && s.usesNativeCodexDiscovery(probeProvider) {
		return s.listCodex(ctx, env, timeout, now)
	}
	inspection, err := s.acpProbe.InspectModels(ctx, ACPModelProbeRequest{
		ProviderID:    s.providerID,
		Command:       strings.TrimSpace(probeProvider.Command),
		Cwd:           cwd,
		Env:           slices.Clone(env),
		Timeout:       timeout,
		ProviderRoute: route,
		ModelOwners:   owners,
	})
	if err != nil {
		return nil, err
	}
	modelOption, ok := acp.ModelConfigOption(inspection.Options)
	if !ok {
		return nil, fmt.Errorf(
			"model catalog: %s ACP session did not advertise a model select option",
			s.providerID,
		)
	}
	if route != nil && strings.EqualFold(s.providerID, liveSourcesCodexKey) && len(owners) > 0 {
		modelOption = filterRoutedCodexCatalogOption(modelOption, owners)
	}
	rows := acpModelRows(
		s.providerID,
		liveModelMappings(s.providerID, provider),
		s.adapter.parseACPModelRows,
		modelOption,
		now,
	)
	if len(rows) == 0 {
		return nil, fmt.Errorf(
			"model catalog: %s ACP model option did not advertise model values",
			s.providerID,
		)
	}
	for index := range rows {
		applyACPModelReasoning(&rows[index], inspection.Models)
		markUnobservedACPModel(&rows[index], inspection.ModelErrors)
	}
	return rows, nil
}

type durableProviderRoute interface {
	DurableIdentity() string
}

func routeDurableIdentity(route acp.ProviderRoute) string {
	if route == nil {
		return ""
	}
	if durable, ok := route.(durableProviderRoute); ok {
		return strings.TrimSpace(durable.DurableIdentity())
	}
	return strings.TrimSpace(route.Identity())
}

func (s *LiveProviderSource) resolveACPProviderRoute(
	ctx context.Context,
	provider compozyconfig.ProviderConfig,
	expectedFingerprint string,
) (acp.ProviderRoute, map[string]string, error) {
	var route acp.ProviderRoute
	var owners map[string]string
	var resolvedRouteID string
	if s.providerRouteSource != nil && providerAllowsProxy(provider) {
		resolved, err := s.providerRouteSource.Route(ctx, s.providerID)
		if err != nil {
			return nil, nil, fmt.Errorf("model catalog: resolve provider proxy route for %s: %w", s.providerID, err)
		}
		route = resolved
		if route != nil {
			resolvedRouteID = routeDurableIdentity(route)
			owners = maps.Clone(s.providerRouteSource.ModelOwners())
		}
	}
	if wantFP := strings.TrimSpace(expectedFingerprint); wantFP != "" {
		if actualFP := s.executionFingerprintForProvider(provider, resolvedRouteID); actualFP != wantFP {
			return nil, nil, fmt.Errorf("model catalog: %s provider route changed during refresh", s.providerID)
		}
	}
	return route, owners, nil
}

func nativeCLIACPEnv(
	provider compozyconfig.ProviderConfig,
	env []string,
	cwd string,
) ([]string, error) {
	strategy := providerexec.StrategyFor(provider)
	if strategy.Kind != providerexec.StrategyNativeCLIBridge {
		return slices.Clone(env), nil
	}
	executable, err := providerexec.ResolveNativeCLI(strategy, env, cwd)
	if err != nil {
		return nil, fmt.Errorf("model catalog: %w", err)
	}
	if strategy.NativeCLI.BridgeEnvKey == "" {
		return slices.Clone(env), nil
	}
	return setDiscoveryEnvValue(env, strategy.NativeCLI.BridgeEnvKey, executable), nil
}

func setDiscoveryEnvValue(env []string, key string, value string) []string {
	prefix := strings.TrimSpace(key) + "="
	result := make([]string, 0, len(env)+1)
	for _, entry := range env {
		if !strings.HasPrefix(entry, prefix) {
			result = append(result, entry)
		}
	}
	return append(result, prefix+strings.TrimSpace(value))
}

func acpModelRows(
	providerID string,
	models compozyconfig.ProviderModelsConfig,
	parse func(string, compozyconfig.ProviderModelsConfig, acp.SessionConfigOption, time.Time) []ModelRow,
	modelOption acp.SessionConfigOption,
	now time.Time,
) []ModelRow {
	if parse != nil {
		return parse(providerID, models, modelOption, now)
	}
	rows := make([]ModelRow, 0, len(modelOption.Values))
	seen := make(map[string]struct{}, len(modelOption.Values))
	for _, value := range modelOption.Values {
		modelID := strings.TrimSpace(value.Value)
		if modelID == "" {
			continue
		}
		if _, exists := seen[modelID]; exists {
			continue
		}
		seen[modelID] = struct{}{}
		displayName := strings.TrimSpace(value.Label)
		if displayName == "" {
			displayName = modelID
		}
		available := true
		rows = append(rows, ModelRow{
			ProviderID: providerID, ModelID: modelID, DisplayName: displayName,
			SourceID: SourceKindProviderLiveID(providerID), SourceKind: SourceKindProviderLive,
			Priority: PriorityProviderLive, Available: &available, RefreshedAt: now,
		})
	}
	sortModelRowsByID(rows)
	return rows
}

func (s *LiveProviderSource) usesNativeCodexDiscovery(provider compozyconfig.ProviderConfig) bool {
	return s.providerID == liveSourcesCodexKey && strings.TrimSpace(provider.Models.Discovery.Command) == "" &&
		providerexec.StrategyFor(provider).NativeCLI.Command == "codex"
}

func filterRoutedCodexCatalogOption(
	option acp.SessionConfigOption,
	owners map[string]string,
) acp.SessionConfigOption {
	filtered := option
	kept := make([]acp.SessionConfigOptionValue, 0, len(option.Values))
	current := strings.TrimSpace(option.CurrentValueID)
	for _, value := range option.Values {
		id := strings.TrimSpace(value.Value)
		if id == "" {
			continue
		}
		if id == current {
			kept = append(kept, value)
			continue
		}
		owner := strings.TrimSpace(owners[id])
		if owner == "" || strings.EqualFold(owner, "openai") {
			kept = append(kept, value)
		}
	}
	filtered.Values = kept
	return filtered
}

// liveModelMappings preserves configured identities and adds provider-owned defaults for discovery.
func liveModelMappings(providerID string, provider compozyconfig.ProviderConfig) compozyconfig.ProviderModelsConfig {
	models := provider.Models
	builtins := compozyconfig.BuiltinProviders()
	if _, builtin := builtins[providerID]; builtin {
		return models
	}
	runtimeProvider := compozyconfig.CanonicalProviderName(provider.RuntimeProvider)
	builtin, ok := builtins[runtimeProvider]
	if !ok {
		return models
	}
	// Seed identities only; the live response remains the sole source of advertised rows.
	seen := make(map[string]bool, len(models.Curated))
	for _, model := range models.Curated {
		seen[model.ID] = true
	}
	models.Curated = append([]compozyconfig.ProviderModelConfig(nil), models.Curated...)
	for _, model := range builtin.Models.Curated {
		if !seen[model.ID] {
			models.Curated = append(models.Curated, model)
		}
	}
	return models
}

// applyACPModelReasoning retains each binding snapshot and projects only the route used for session launch.
func applyACPModelReasoning(row *ModelRow, models map[string][]acp.SessionConfigOption) {
	transportID := row.ModelID
	for index := range row.TransportBindings {
		binding := &row.TransportBindings[index]
		if options, inspected := models[binding.TransportModelID]; inspected {
			binding.ConfigOptions = acpModelOptionDescriptors(options)
		}
	}
	if binding, ok := PreferredTransportBinding(row.TransportBindings); ok {
		transportID = binding.TransportModelID
	}
	options, inspected := models[transportID]
	if !inspected {
		return
	}
	row.ConfigOptions = acpModelOptionDescriptors(options)
	option, ok := acp.ReasoningConfigOption(options)
	if !ok || option.ReadOnly {
		return
	}
	efforts := make([]string, 0, len(option.Values))
	for _, value := range option.Values {
		if value.Value != providerDefaultOption {
			efforts = append(efforts, value.Value)
		}
	}
	row.ReasoningEfforts = normalizedReasoningEfforts(efforts)
	row.SupportsReasoning = new(true)
	if option.CurrentValueID != providerDefaultOption {
		row.DefaultReasoningEffort = normalizedDefaultReasoningEffort(option.CurrentValueID)
	}
}

// markUnobservedACPModel records why an advertised model has no option snapshot, so
// the merge reports its reasoning as unknown instead of borrowing static seed levels.
func markUnobservedACPModel(row *ModelRow, modelErrors map[string]error) {
	if hasACPModelOptions(*row) {
		return
	}
	transportID := row.ModelID
	if binding, ok := PreferredTransportBinding(row.TransportBindings); ok {
		transportID = binding.TransportModelID
	}
	if err := modelErrors[transportID]; err != nil {
		row.LastError = RedactString("model catalog: model options unavailable: " + err.Error())
	}
}

// acpModelOptionDescriptors keeps the selected model marker even when effort is provider-managed.
func acpModelOptionDescriptors(options []acp.SessionConfigOption) []ModelOptionDescriptor {
	descriptors := make([]ModelOptionDescriptor, 0, len(options))
	for _, option := range options {
		if option.ReadOnly || option.Category == "mode" || option.ID == "mode" {
			continue
		}
		descriptor := ModelOptionDescriptor{ID: option.ID, Label: option.Label, Description: option.Description,
			Category: option.Category, Kind: ModelOptionKind(option.Kind), CurrentValueID: option.CurrentValueID,
			CurrentBool: cloneBoolPtr(option.CurrentBool)}
		for index, value := range option.Values {
			descriptor.Values = append(descriptor.Values, ModelOptionValue{ValueID: value.Value, Label: value.Label,
				Description: value.Description, GroupID: value.GroupID, GroupLabel: value.GroupLabel, Order: index})
		}
		descriptors = append(descriptors, descriptor)
	}
	return descriptors
}
