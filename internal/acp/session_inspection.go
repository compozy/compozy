package acp

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
)

// SessionInspectionRequest describes a short-lived ACP session used only to read advertised options.
type SessionInspectionRequest struct {
	AgentName string
	Command   string
	Cwd       string
	Env       []string
	// TelemetryProvider labels the inspection's acp.process.spawn span without setting a provider name, which would
	// also run the provider pre-start.
	TelemetryProvider string
	// ProviderName optionally identifies the provider for proxy route resolution and model filtering
	// without running the provider pre-start probe during inspection.
	ProviderName        string
	ProviderRoute       ProviderRoute
	ModelOwners         map[string]string
	ProviderRouteSource ProviderRouteSource
	// WaitForModelCatalog waits for a config_option_update that changes the model
	// option before snapshotting models. Providers that announce builtins first and
	// the full catalog later need it; others keep the immediate snapshot.
	WaitForModelCatalog bool
	// ModelCatalogBudget bounds WaitForModelCatalog; zero uses the driver default.
	ModelCatalogBudget time.Duration
}

// SessionModelInspection retains options for each independently selected transport model.
type SessionModelInspection struct {
	Options []SessionConfigOption
	// Models holds options only for models whose selection the agent acknowledged.
	Models map[string][]SessionConfigOption
	// ModelErrors records each model whose options could not be observed, whether the
	// selection failed or the budget ran out first; Options stays authoritative.
	ModelErrors map[string]error
}

// InspectSessionModels reads model-specific options without submitting a prompt.
// The advertised model list is the discovery result; per-model option probes only
// enrich it, so a rejected model or an exhausted budget never discards the list.
func InspectSessionModels(ctx context.Context, req SessionInspectionRequest) (SessionModelInspection, error) {
	var result SessionModelInspection
	inspectErr, cleanupErr := inspectSession(ctx, req, func(driver *Driver, proc *AgentProcess) error {
		options := proc.CapsSnapshot().ConfigOptions
		model, ok := ModelConfigOption(options)
		if !ok {
			return errors.New("acp: inspected session has no model option")
		}
		if req.WaitForModelCatalog {
			budget := defaultModelCatalogBudget
			if driver.modelCatalogBudget > 0 {
				budget = driver.modelCatalogBudget
			}
			waited, err := awaitModelCatalogUpdate(ctx, proc, model, budget)
			if err != nil {
				return err
			}
			options = waited
			model, ok = ModelConfigOption(options)
			if !ok {
				return errors.New("acp: inspected session has no model option")
			}
		}
		result.Options = CloneSessionConfigOptions(options)
		result.Models = make(map[string][]SessionConfigOption, len(model.Values))
		for _, value := range model.Values {
			if _, exists := result.Models[value.Value]; exists {
				continue
			}
			if _, failed := result.ModelErrors[value.Value]; failed {
				continue
			}
			if model.ReadOnly && value.Value != model.CurrentValueID {
				continue
			}
			if err := ctx.Err(); err != nil {
				if errors.Is(err, context.Canceled) {
					return err
				}
				result.recordModelError(value.Value, err)
				continue
			}
			if !model.ReadOnly {
				if _, err := driver.applySessionModel(ctx, proc, value.Value, false); err != nil {
					result.recordModelError(value.Value, err)
					continue
				}
			}
			result.Models[value.Value] = CloneSessionConfigOptions(proc.CapsSnapshot().ConfigOptions)
		}
		if errors.Is(ctx.Err(), context.Canceled) {
			return ctx.Err()
		}
		return nil
	})
	if inspectErr != nil {
		return SessionModelInspection{}, errors.Join(inspectErr, cleanupErr)
	}
	if cleanupErr != nil {
		inspectionLogger().WarnContext(ctx, "acp: model inspection cleanup failed",
			"agent_name", strings.TrimSpace(req.AgentName),
			"error", diagnostics.RedactAndBound(cleanupErr.Error(), startErrorLogBytes))
	}
	return result, nil
}

// awaitModelCatalogUpdate waits for a config_option_update that changes the model
// option away from the initial advertised catalog. Timeout or caller deadline falls
// back to the latest snapshot; cancellation and process exit propagate as errors.
func awaitModelCatalogUpdate(
	ctx context.Context,
	process *AgentProcess,
	initial SessionConfigOption,
	budget time.Duration,
) ([]SessionConfigOption, error) {
	if budget <= 0 {
		budget = defaultModelCatalogBudget
	}
	deadline := time.Now().Add(budget)
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return process.CapsSnapshot().ConfigOptions, nil
		}
		// Capture the revision before reading the snapshot: an update that lands
		// between the two is then already newer than the revision we wait on, so the
		// wait returns instead of blocking for the whole budget.
		since, _ := process.configRevisionAndChange()
		options := process.CapsSnapshot().ConfigOptions
		if model, ok := ModelConfigOption(options); ok && !modelConfigOptionEqual(initial, model) {
			return options, nil
		}
		if err := waitForConfigRevision(ctx, process, since, remaining); err != nil {
			if errors.Is(err, errConfigSettleTimeout) || errors.Is(err, context.DeadlineExceeded) {
				return process.CapsSnapshot().ConfigOptions, nil
			}
			return nil, err
		}
	}
}

func modelConfigOptionEqual(left, right SessionConfigOption) bool {
	if left.ID != right.ID || left.Label != right.Label || left.Description != right.Description ||
		left.Category != right.Category || left.Kind != right.Kind || left.ReadOnly != right.ReadOnly ||
		left.CurrentValueID != right.CurrentValueID {
		return false
	}
	if (left.CurrentBool == nil) != (right.CurrentBool == nil) {
		return false
	}
	if left.CurrentBool != nil && *left.CurrentBool != *right.CurrentBool {
		return false
	}
	return slices.Equal(left.Values, right.Values)
}

func (r *SessionModelInspection) recordModelError(modelID string, err error) {
	if r.ModelErrors == nil {
		r.ModelErrors = make(map[string]error)
	}
	r.ModelErrors[modelID] = fmt.Errorf("acp: inspect model %q: %w", modelID, err)
}

// InspectSessionConfigOptions creates a short-lived ACP session and returns its advertised config options.
func InspectSessionConfigOptions(
	ctx context.Context,
	req SessionInspectionRequest,
) ([]SessionConfigOption, error) {
	var options []SessionConfigOption
	inspectErr, cleanupErr := inspectSession(ctx, req, func(_ *Driver, proc *AgentProcess) error {
		options = CloneSessionConfigOptions(proc.CapsSnapshot().ConfigOptions)
		return nil
	})
	return options, errors.Join(inspectErr, cleanupErr)
}

// inspectSession owns the disposable process and joins its bounded cleanup on every exit.
func inspectSession(
	ctx context.Context,
	req SessionInspectionRequest,
	inspect func(*Driver, *AgentProcess) error,
) (inspectErr, cleanupErr error) {
	if ctx == nil {
		return errors.New("acp: session inspection context is required"), nil
	}
	route := req.ProviderRoute
	owners := maps.Clone(req.ModelOwners)
	providerID := strings.TrimSpace(cmp.Or(req.ProviderName, req.TelemetryProvider))
	if route == nil && req.ProviderRouteSource != nil && providerID != "" {
		resolved, err := req.ProviderRouteSource.Route(ctx, providerID)
		if err != nil {
			return fmt.Errorf("acp: resolve provider proxy route for inspection: %w", err), nil
		}
		route = resolved
		if route != nil && len(owners) == 0 {
			owners = maps.Clone(req.ProviderRouteSource.ModelOwners())
		}
	}
	driverOpts := []Option{WithLogger(inspectionLogger())}
	if req.ModelCatalogBudget > 0 {
		driverOpts = append(driverOpts, WithModelCatalogBudget(req.ModelCatalogBudget))
	}
	driver := New(driverOpts...)
	startOpts := StartOpts{
		AgentName:  strings.TrimSpace(req.AgentName),
		Command:    strings.TrimSpace(req.Command),
		Cwd:        strings.TrimSpace(req.Cwd),
		Env:        slices.Clone(req.Env),
		Inspection: true,
	}
	startOpts.SetProviderRouting(route, owners, providerID)
	proc, err := driver.Start(withSpawnProvider(ctx, req.TelemetryProvider), startOpts)
	if err != nil {
		return fmt.Errorf("acp: inspect session config options: %w", err), nil
	}
	defer func() {
		// Stop uses defaultStopTimeout for cooperative shutdown before signal escalation.
		// Give that full lifecycle a separate, bounded budget instead of reporting the
		// normal escalation path as a failed inspection.
		stopCtx, cancel := context.WithTimeout(context.Background(), 2*defaultStopTimeout)
		defer cancel()
		if stopErr := driver.stop(stopCtx, proc, true); stopErr != nil {
			cleanupErr = fmt.Errorf("acp: stop inspected session: %w", stopErr)
		}
	}()

	return inspect(driver, proc), nil
}
