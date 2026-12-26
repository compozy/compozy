package daemon

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/acpadapter"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	compozyconfig "github.com/compozy/compozy/internal/config"
)

// providerAdapterService connects the adapter store to the daemon surfaces.
type providerAdapterService struct {
	*acpadapter.Manager
	release func()
}

// bootProviderAdapters opens the adapter store. A daemon without it still starts
// every provider with npx, so a failure here does not stop the boot.
func (d *Daemon) bootProviderAdapters(state *bootState, cleanup *bootCleanup) {
	manager, err := acpadapter.New(acpadapter.Options{
		Root:       filepath.Join(d.homePaths.HomeDir, "tools", "acp"),
		Handshake:  acp.VerifyAdapter,
		AutoUpdate: state.cfg.ProviderAdapters.AutoUpdate,
		Logger:     state.logger,
		Wanted:     d.defaultProviderAdapter,
		Configured: d.providerAdapterConfigured,
	})
	if err != nil {
		state.logger.Warn("daemon: managed provider adapters are not available", "error", err)
		return
	}
	service := &providerAdapterService{Manager: manager, release: acp.UseManagedAdapters(manager)}
	cleanup.add(service.Shutdown)
	if err := manager.Start(); err != nil {
		state.logger.Warn("daemon: start provider adapter updates", "error", err)
	}
	state.providerAdapters = service
}

func (s *providerAdapterService) Shutdown(ctx context.Context) error {
	s.release()
	return s.Manager.Shutdown(ctx)
}

// defaultProviderAdapter names the adapter of the default provider, if CompozyOS manages it.
func (d *Daemon) defaultProviderAdapter() string {
	d.mu.Lock()
	cfg := d.config
	d.mu.Unlock()
	if cfg.Defaults.Provider == "" {
		return ""
	}
	provider, err := cfg.ResolveProvider(cfg.Defaults.Provider)
	if err != nil {
		return ""
	}
	return providerAdapterID(provider)
}

func (d *Daemon) providerAdapterConfigured(id string) bool {
	d.mu.Lock()
	cfg := d.config
	d.mu.Unlock()
	for _, name := range compozyconfig.ProviderInventoryNames(&cfg) {
		provider, err := cfg.ResolveProvider(name)
		if err == nil && provider.EffectiveEnabled() && providerAdapterID(provider) == id {
			return true
		}
	}
	return false
}

func providerAdapterID(provider compozyconfig.ProviderConfig) string {
	adapter, _, ok := acpadapter.Match(provider.Command)
	if !ok {
		return ""
	}
	return adapter.ID
}

// providerAdapterAPI keeps a missing store a nil interface.
func providerAdapterAPI(service *providerAdapterService) core.ProviderAdapterService {
	if service == nil {
		return nil
	}
	return service
}

func (s *providerAdapterService) ProviderAdapter(
	provider compozyconfig.ProviderConfig,
) *contract.ProviderAdapterPayload {
	status, ok := s.Status(providerAdapterID(provider))
	if !ok {
		return nil
	}
	payload := &contract.ProviderAdapterPayload{
		Package:          status.Package,
		State:            contract.ProviderAdapterState(status.State),
		InstalledVersion: status.Installed,
		PreviousVersion:  status.Previous,
		AvailableVersion: status.Available,
		BaselineVersion:  status.Baseline,
		AutoUpdate:       status.AutoUpdate,
		Held:             status.Held,
		CanUpdate:        status.CanUpdate,
		CanRollBack:      status.CanRollBack,
	}
	if !status.LastCheckAt.IsZero() {
		payload.LastCheckAt = new(status.LastCheckAt)
	}
	if status.LastError != nil {
		payload.LastError = &contract.ProviderAdapterErrorPayload{
			Version: status.LastError.Version, Message: status.LastError.Message, At: status.LastError.At,
		}
	}
	return payload
}

func (s *providerAdapterService) CheckProviderAdapter(
	ctx context.Context,
	provider compozyconfig.ProviderConfig,
) error {
	return providerAdapterError(s.Check(ctx, providerAdapterID(provider)))
}

func (s *providerAdapterService) UpdateProviderAdapter(provider compozyconfig.ProviderConfig) error {
	return providerAdapterError(s.Update(providerAdapterID(provider)))
}

func (s *providerAdapterService) RollbackProviderAdapter(provider compozyconfig.ProviderConfig) error {
	return providerAdapterError(s.Rollback(providerAdapterID(provider)))
}

func providerAdapterError(err error) error {
	switch {
	case errors.Is(err, acpadapter.ErrRegistry):
		return fmt.Errorf("%w: %w", core.ErrProviderAdapterRegistry, err)
	case errors.Is(err, acpadapter.ErrBusy), errors.Is(err, acpadapter.ErrNoPrevious):
		return fmt.Errorf("%w: %w", core.ErrProviderAdapterConflict, err)
	default:
		return err
	}
}
