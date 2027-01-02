package core

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/doctor"
	observepkg "github.com/compozy/compozy/internal/observe"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

// Keep independent diagnostic outcomes while reusing one session inventory.
func (h *BaseHandlers) doctorPayload(
	ctx context.Context,
	opts doctor.RunOptions,
	operator bool,
) (contract.DoctorPayload, error) {
	start := h.nowUTC()
	registry := doctor.NewRegistry()
	if err := h.registerInstanceDoctorProbes(registry, operator); err != nil {
		return contract.DoctorPayload{}, err
	}
	if err := h.registerCredentialDoctorProbe(registry); err != nil {
		return contract.DoctorPayload{}, err
	}
	if err := h.registerCaseDoctorProbe(registry); err != nil {
		return contract.DoctorPayload{}, err
	}
	if err := h.registerCheckpointDoctorProbe(registry); err != nil {
		return contract.DoctorPayload{}, err
	}
	loadSessions := h.doctorSessionLoader()
	if err := h.registerStatusDoctorProbe(registry, loadSessions); err != nil {
		return contract.DoctorPayload{}, err
	}
	if err := h.registerProviderDoctorProbes(registry, loadSessions); err != nil {
		return contract.DoctorPayload{}, err
	}
	if err := h.registerExtensionDoctorProbe(registry); err != nil {
		return contract.DoctorPayload{}, err
	}
	if h.RuntimeMemory != nil {
		if err := registry.Register(&doctor.RuntimeMemoryProbe{Source: h.RuntimeMemory}); err != nil {
			return contract.DoctorPayload{}, err
		}
	}
	if h.HostLoad != nil {
		if err := registry.Register(&doctor.HostLoadProbe{Source: h.HostLoad}); err != nil {
			return contract.DoctorPayload{}, err
		}
	}
	if source, ok := h.Sessions.(doctor.SubprocessHealthSnapshotSource); ok {
		if err := registry.Register(&doctor.SubprocessHealthProbe{Source: source}); err != nil {
			return contract.DoctorPayload{}, err
		}
	}
	if err := h.registerSessionRecordDoctorProbes(registry); err != nil {
		return contract.DoctorPayload{}, err
	}
	if h.DeadEntities != nil && h.Workspaces != nil {
		for _, kind := range []store.DeadEntityKind{
			store.DeadEntityKindMCPSidecar,
			store.DeadEntityKindExtension,
		} {
			if err := registry.Register(&doctor.DeadEntityProbe{
				Source:     h.DeadEntities,
				Workspaces: h.Workspaces,
				Kind:       kind,
			}); err != nil {
				return contract.DoctorPayload{}, err
			}
		}
	}

	runner := doctor.NewRunner(registry)
	items, err := runner.Run(ctx, opts)
	if err != nil {
		return contract.DoctorPayload{}, err
	}
	generatedAt := h.nowUTC()
	return contract.DoctorPayload{
		SchemaVersion: contract.StatusSchemaVersion,
		GeneratedAt:   generatedAt,
		DurationMS:    max(generatedAt.Sub(start).Milliseconds(), 0),
		Status:        doctor.Status(items),
		Summary:       doctor.Summary(items),
		Items:         items,
	}, nil
}

func (h *BaseHandlers) registerStatusDoctorProbe(registry *doctor.Registry,
	loadSessions func(context.Context) ([]*session.Info, error)) error {
	return registry.Register(&doctor.ProbeFunc{
		ProbeID:       "runtime.status",
		ProbeCategory: contract.CategoryDaemon,
		ProbeItemCategories: []string{
			contract.CategoryConfig, contract.CategoryTask, contract.CategoryExtension, contract.CategoryMCP,
		},
		RunFunc: func(ctx context.Context, _ *doctor.ProbeEnv) ([]contract.DiagnosticItem, error) {
			status, err := h.statusPayloadWith(ctx, "",
				func(ctx context.Context) (contract.SessionAggregatePayload, error) {
					infos, err := loadSessions(ctx)
					return aggregateSessionInfos(infos), err
				},
				func(context.Context, *observepkg.Health) ([]contract.ProviderStatusPayload, error) { return nil, nil },
				true,
			)
			if err != nil {
				return nil, err
			}
			items := diagnosticItemsFromStatus(&status, false)
			if reader, ok := h.DrainController.(interface{ RestartPaused() bool }); ok && reader.RestartPaused() {
				items = append(items, diagnostics.NewItem(diagnostics.ItemSpec{
					ID:            "doctor.daemon.restart_paused",
					Code:          contract.CodeDaemonRestartPaused,
					Category:      contract.CategoryDaemon,
					Severity:      contract.SeverityWarn,
					DataFreshness: contract.FreshnessLive,
					Title:         "Automatic continuation paused",
					Message: "CompozyOS stopped repeatedly. " +
						"Open the restart report and select Continue for each interrupted turn.",
				}, diagnostics.WithSuggestedCommand("compozy daemon restarts")))
			}
			if reader, ok := h.DrainController.(interface {
				OpenRestartSummary(context.Context) (string, string, error)
			}); ok {
				id, state, readErr := reader.OpenRestartSummary(ctx)
				if readErr != nil {
					return nil, readErr
				}
				for i := range items {
					if items[i].ID == daemonDiagnosticID && id != "" {
						if items[i].Evidence == nil {
							items[i].Evidence = make(map[string]any)
						}
						items[i].Evidence["scheduled_restart"] = struct {
							ID    string `json:"id"`
							State string `json:"state"`
						}{ID: id, State: state}
					}
				}
			}
			return items, nil
		},
	})
}

func (h *BaseHandlers) registerProviderDoctorProbes(registry *doctor.Registry,
	loadSessions func(context.Context) ([]*session.Info, error)) error {
	if err := registry.Register(&doctor.ProbeFunc{
		ProbeID:       "runtime.providers",
		ProbeCategory: contract.CategoryProvider,
		RunFunc: func(ctx context.Context, _ *doctor.ProbeEnv) ([]contract.DiagnosticItem, error) {
			var health observepkg.Health
			if h.Observer != nil {
				var err error
				if health, err = h.Observer.Health(ctx); err != nil {
					return nil, fmt.Errorf("api: collect observer health: %w", err)
				}
			}
			providers, err := h.providerStatusPayloads(ctx, &health)
			if err != nil {
				return nil, err
			}
			items := providerDiagnosticItems(providers)
			if h.ProviderProxy != nil {
				v := h.ProviderProxy.Status()
				severity, message := contract.SeverityOK, v.State
				if v.Error != nil {
					severity = contract.SeverityWarn
					message += ". " + v.Error.Action
				}
				if v.State == "off" {
					message += ". Run compozy provider proxy connect."
				}
				items = append(items, diagnostics.NewItem(diagnostics.ItemSpec{
					ID: "runtime.provider_proxy", Code: contract.CodeProviderProxyStatus,
					Category: contract.CategoryProvider, Title: "Provider proxy", Message: message,
					Severity: severity, DataFreshness: contract.FreshnessLive,
				}))
			}
			return items, nil
		},
	}); err != nil {
		return err
	}
	if err := registry.Register(&doctor.ProbeFunc{
		ProbeID: "runtime.adapter_startups", ProbeCategory: contract.CategoryProvider,
		RunFunc: func(ctx context.Context, _ *doctor.ProbeEnv) ([]contract.DiagnosticItem, error) {
			return h.adapterStartupDiagnostics(ctx, loadSessions)
		},
	}); err != nil {
		return err
	}
	return nil
}

// Cache only the session inventory; probes retain their own diagnostic outcomes.
func (h *BaseHandlers) doctorSessionLoader() func(context.Context) ([]*session.Info, error) {
	var once sync.Once
	var infos []*session.Info
	var err error
	return func(ctx context.Context) ([]*session.Info, error) {
		once.Do(func() {
			if h.Sessions != nil {
				infos, err = h.Sessions.ListAll(ctx)
			}
		})
		return infos, err
	}
}

// adapterStartupWindow bounds the start failures that can still describe the installed adapters.
const adapterStartupWindow = 7 * 24 * time.Hour

// Startup reason codes remain meaningful even when the failure summary is truncated.
func (h *BaseHandlers) adapterStartupDiagnostics(ctx context.Context,
	loadSessions func(context.Context) ([]*session.Info, error)) ([]contract.DiagnosticItem, error) {
	if h.Sessions == nil {
		return nil, nil
	}
	infos, err := loadSessions(ctx)
	if err != nil {
		return nil, err
	}
	since := h.nowUTC().Add(-adapterStartupWindow)
	starts := latestAdapterStarts(infos)
	var items []contract.DiagnosticItem
	for _, info := range infos {
		if info == nil || info.State != session.StateStopped || info.UpdatedAt.Before(since) ||
			starts[compozyconfig.CanonicalProviderName(info.Provider)].After(info.UpdatedAt) {
			continue
		}
		if item, ok := acp.NPXStartupDiagnostic(info.Failure); ok {
			item.ID = "doctor.session." + info.ID + ".adapter"
			items = append(items, item)
		}
	}
	return items, nil
}

// latestAdapterStarts returns when each provider last created a session whose adapter answered.
func latestAdapterStarts(infos []*session.Info) map[string]time.Time {
	starts := make(map[string]time.Time)
	for _, info := range infos {
		if info == nil || strings.TrimSpace(info.ACPSessionID) == "" {
			continue
		}
		if _, failed := acp.NPXStartupDiagnostic(info.Failure); failed {
			continue
		}
		provider := compozyconfig.CanonicalProviderName(info.Provider)
		if info.CreatedAt.After(starts[provider]) {
			starts[provider] = info.CreatedAt
		}
	}
	return starts
}

func (h *BaseHandlers) registerSessionRecordDoctorProbes(registry *doctor.Registry) error {
	if source, ok := h.Sessions.(doctor.SessionMetadataHealthSource); ok {
		if err := registry.Register(&doctor.SessionMetadataProbe{Source: source}); err != nil {
			return err
		}
	}
	if source, ok := h.Sessions.(doctor.SessionRecoveryFailureSource); ok {
		return registry.Register(&doctor.SessionRecoveryProbe{Source: source})
	}
	return nil
}
