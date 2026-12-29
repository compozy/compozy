package extensionpkg

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"
)

// Start loads every enabled extension through the six-phase pipeline.
func (m *Manager) Start(ctx context.Context) error {
	if ctx == nil {
		return ErrContextRequired
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if m == nil {
		return ErrManagerRequired
	}

	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	return m.startLocked(ctx, nil, "", true)
}

// Unselected activation failures stay visible in snapshots while selected mutation errors propagate.
func (m *Manager) startLocked(ctx context.Context, targets []string, profileID string, enabled bool) error {
	if err := m.prepareStart(ctx); err != nil {
		return err
	}

	m.mu.Lock()
	lifecycleCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	m.lifecycleCtx = lifecycleCtx
	m.cancel = cancel
	m.started = true
	m.stopping = false
	m.devOperations = 0
	m.devOperationsDone = nil
	m.extensions = make(map[string]*managedExtension)
	m.devExtensions = make(map[InstanceKey]*managedExtension)
	m.scopedExtensions = make(map[InstanceKey]*managedExtension)
	m.devCoordinators = make(map[InstanceKey]*sync.Mutex)
	m.profileCoordinators = make(map[InstanceKey]*sync.Mutex)
	m.devLogs = make(map[InstanceKey]*ExtensionLogRing)
	m.mu.Unlock()

	infos, err := m.registry.List()
	if err != nil {
		cancel()
		m.mu.Lock()
		m.started = false
		m.lifecycleCtx = nil
		m.cancel = nil
		m.devOperations = 0
		m.devOperationsDone = nil
		m.extensions = make(map[string]*managedExtension)
		m.devExtensions = make(map[InstanceKey]*managedExtension)
		m.scopedExtensions = make(map[InstanceKey]*managedExtension)
		m.devCoordinators = make(map[InstanceKey]*sync.Mutex)
		m.profileCoordinators = make(map[InstanceKey]*sync.Mutex)
		m.devLogs = make(map[InstanceKey]*ExtensionLogRing)
		m.mu.Unlock()
		return fmt.Errorf("extension: list registry entries: %w", err)
	}

	var errs []error
	for infoIndex := range infos {
		if err := m.startInstalledPackage(ctx, &infos[infoIndex], profileID, enabled); err != nil {
			if len(targets) == 0 || slices.Contains(targets, infos[infoIndex].Name) {
				errs = append(errs, err)
			}
		}
	}

	links, err := m.registry.ListDevLinks()
	if err != nil {
		errs = append(errs, fmt.Errorf("extension: list development links: %w", err))
	} else {
		for i := range links {
			m.startDevLinkOnBoot(ctx, links[i])
		}
	}
	errs = append(errs, m.startProfileRuntimesOnBoot(ctx, targets, profileID))

	return errors.Join(ctx.Err(), errors.Join(errs...))
}

func (m *Manager) startProfileRuntimesOnBoot(ctx context.Context, targets []string, profileID string) error {
	return m.startProfileRuntimes(ctx, targets, profileID, func(InstanceKey) bool { return true })
}

func (m *Manager) startProfileRuntimes(
	ctx context.Context,
	targets []string,
	profileID string,
	included func(InstanceKey) bool,
) error {
	if m.startupProfileRuntimes == nil {
		return nil
	}
	keys, failures, result := m.startupProfileRuntimes(ctx)
	if result != nil && len(targets) > 0 {
		m.logger.WarnContext(
			ctx,
			"Could not discover extension profile runtimes",
			"error",
			safeExtensionFailure(result),
		)
		result = nil
	}
	for key, failure := range failures {
		if !included(key) {
			continue
		}
		failure = m.effectiveProfileDiscoveryFailure(ctx, key, failure)
		if failure == nil {
			continue
		}
		if profileRuntimeSelected(targets, profileID, key.Name, cmp.Or(key.ProfileID, profileID)) {
			result = errors.Join(
				result,
				fmt.Errorf("extension: discover profile runtime %q: %w", key.runtimeID(), failure),
			)
		} else {
			m.logger.WarnContext(ctx, "Could not discover extension profile runtime", "instance", key.runtimeID(),
				"error", safeExtensionFailure(failure))
		}
	}
	for _, key := range keys {
		if !included(key) {
			continue
		}
		enabled, err := m.registry.IsEnabledForProfileContext(ctx, key.Name, key.ProfileID)
		if err == nil && enabled {
			_, err = m.ensureProfileRuntime(ctx, key)
		}
		if err == nil {
			continue
		}
		if profileRuntimeSelected(targets, profileID, key.Name, key.ProfileID) {
			result = errors.Join(result, fmt.Errorf("extension: resume profile runtime %q: %w", key.runtimeID(), err))
		} else {
			m.logger.WarnContext(ctx, "Could not resume extension profile runtime", "instance", key.runtimeID(),
				"error", safeExtensionFailure(err))
		}
	}
	return result
}

func (m *Manager) effectiveProfileDiscoveryFailure(ctx context.Context, key InstanceKey, failure error) error {
	if !key.IsProfileScoped() {
		// Empty profile identifies a failure to enumerate the store, even
		// when the default runtime is disabled.
		return failure
	}
	enabled, err := m.registry.IsEnabledForProfileContext(ctx, key.Name, key.ProfileID)
	if errors.Is(err, ErrExtensionNotFound) || err == nil && !enabled {
		return nil
	}
	return errors.Join(failure, err)
}

func profileRuntimeSelected(targets []string, selectedProfile, extensionName, runtimeProfile string) bool {
	return len(targets) == 0 ||
		slices.Contains(targets, extensionName) && (selectedProfile == "" || selectedProfile == runtimeProfile)
}

func (m *Manager) prepareStart(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if m.registry == nil {
		return ErrRegistryRequired
	}

	m.mu.Lock()
	if m.started {
		m.mu.Unlock()
		return errors.New("extension: manager already started")
	}
	m.mu.Unlock()
	if err := m.retryPendingCleanups(ctx); err != nil {
		return fmt.Errorf("extension: drain pending cleanup before start: %w", err)
	}
	return nil
}

// Stop gracefully drains all active extension subprocesses.
func (m *Manager) Stop(ctx context.Context) error {
	if ctx == nil {
		return ErrContextRequired
	}
	if m == nil {
		return ErrManagerRequired
	}

	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	return m.stopLocked(ctx)
}

// Manager-wide drain and cleanup failures remain fatal even when per-package shutdown errors are scoped.
func (m *Manager) stopLocked(ctx context.Context, targets ...string) error {
	m.mu.Lock()
	if !m.started {
		m.mu.Unlock()
		return m.retryPendingCleanups(ctx)
	}
	m.stopping = true
	cancel := m.cancel
	devOperationsDone := m.devOperationsDone
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	// A drain that never settles must not strand extension subprocesses, so teardown continues.
	var drainErr error
	if err := m.waitForDevOperationsDuringShutdown(ctx, devOperationsDone); err != nil {
		drainErr = fmt.Errorf("extension: wait for admitted development operations: %w", err)
	}
	pendingCleanupErr := m.retryPendingCleanups(ctx)

	names, instanceKeys := m.stopTargets()

	errCh := make(chan error, len(names)+len(instanceKeys))
	var stopWG sync.WaitGroup
	for _, name := range names {
		ext, ok := m.lookupManaged(name)
		if !ok {
			continue
		}

		stopWG.Go(func() {
			if err := m.stopManagedForTargets(ctx, ext, targets); err != nil {
				errCh <- err
			}
		})
	}
	for _, key := range instanceKeys {
		ext, ok := m.lookupInstance(key)
		if !ok {
			continue
		}
		stopWG.Go(func() {
			if err := m.stopManagedForTargets(ctx, ext, targets); err != nil {
				errCh <- err
			}
		})
	}
	stopWG.Wait()
	close(errCh)

	m.wg.Wait()

	m.mu.Lock()
	m.started = false
	m.stopping = false
	m.cancel = nil
	m.lifecycleCtx = nil
	m.mu.Unlock()

	errs := []error{drainErr}
	for err := range errCh {
		errs = append(errs, err)
	}
	if pendingCleanupErr != nil {
		errs = append(errs, pendingCleanupErr)
	}
	return errors.Join(errs...)
}

// Unrelated shutdown failures remain logged; manager-wide cleanup failures still abort reload.
func (m *Manager) stopManagedForTargets(ctx context.Context, ext *managedExtension, targets []string) error {
	err := m.stopManagedExtension(ctx, ext)
	if err != nil {
		m.logger.Error("extension.lifecycle.shutdown.failed", "extension", ext.info.Name, "error", err)
	}
	if len(targets) == 0 || slices.Contains(targets, ext.info.Name) {
		return err
	}
	return nil
}

func (m *Manager) stopTargets() ([]string, []InstanceKey) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	names := slices.AppendSeq(make([]string, 0, len(m.extensions)), maps.Keys(m.extensions))
	slices.Sort(names)
	instanceKeys := make([]InstanceKey, 0, len(m.devExtensions)+len(m.scopedExtensions))
	for key := range m.devExtensions {
		instanceKeys = append(instanceKeys, key)
	}
	for key := range m.scopedExtensions {
		instanceKeys = append(instanceKeys, key)
	}
	slices.SortFunc(instanceKeys, compareInstanceKeys)
	return names, instanceKeys
}

func (m *Manager) stopManagedExtension(ctx context.Context, item *managedExtension) error {
	if item == nil {
		return nil
	}
	m.mu.Lock()
	item.active = false
	proc, calls := item.process, item.toolCalls
	m.mu.Unlock()
	instance := item.instanceKey()
	logger := m.logger.With(
		managerExtensionKey, instance.Name, "profile_id", instance.ProfileID, "workspace_id", instance.WorkspaceID,
	)
	var itemErr error
	if proc != nil {
		logger = logger.With("pid", proc.PID())
		logger.InfoContext(ctx, "extension.lifecycle.shutdown.started", "stage", "drain_calls")
		drainStarted := time.Now()
		m.drainProcess(ctx, proc, calls, item.info.Name)
		logger.InfoContext(ctx, "extension.lifecycle.shutdown.started", "stage", "stop_process",
			"drain_duration_ms", time.Since(drainStarted).Milliseconds())
		started := time.Now()
		if err := shutdownProcessWithTimeout(ctx, proc, m.defaultShutdownTimeout); err != nil {
			itemErr = fmt.Errorf("extension %q stop: %w", item.info.Name, err)
			logger.ErrorContext(ctx, "extension.lifecycle.shutdown.stage_failed", "stage", "stop_process",
				"duration_ms", time.Since(started).Milliseconds(), "terminated", processTerminal(proc), "error", err)
		}
	}

	started := time.Now()
	if err := m.unregisterResources(ctx, item); err != nil {
		itemErr = errors.Join(itemErr, err)
		logger.ErrorContext(ctx, "extension.lifecycle.shutdown.stage_failed", "stage", "unregister_resources",
			"duration_ms", time.Since(started).Milliseconds(), "error", err)
	}

	m.mu.Lock()
	item.process = nil
	item.active = false
	item.awaitingStability = false
	item.phase = ExtensionPhaseStop
	cleanups := item.redactionCleanups
	item.redactionCleanups = nil
	m.mu.Unlock()
	if processTerminal(proc) {
		runExtensionRedactionCleanups(cleanups)
	} else if proc != nil {
		m.retainPendingCleanup(pendingExtensionCleanup{
			key:               item.instanceKey(),
			process:           proc,
			redactionCleanups: cleanups,
		})
	}

	logger.Info("extension.lifecycle.shutdown")
	return itemErr
}

// Reload restarts the manager from the current registry state as one lifecycle operation.
func (m *Manager) Reload(ctx context.Context) error {
	return m.ReloadForExtensions(ctx, nil)
}

// ReloadForExtensions restarts only the instances of the named extensions. The other extensions keep their processes.
func (m *Manager) ReloadForExtensions(ctx context.Context, names []string) error {
	return m.reloadForExtensions(ctx, names, "", true)
}

// ReloadForExtensionProfile keeps input refusals from other profiles in runtime status.
func (m *Manager) ReloadForExtensionProfile(ctx context.Context, name, profileID string, enabled bool) error {
	return m.reloadForExtensions(ctx, []string{name}, profileID, enabled)
}

func (m *Manager) reloadForExtensions(ctx context.Context, names []string, profileID string, enabled bool) error {
	if ctx == nil {
		return ErrContextRequired
	}
	if m == nil {
		return ErrManagerRequired
	}

	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	// After the first stop the reload always completes, so a request that already ended must not start it.
	if err := ctx.Err(); err != nil {
		return err
	}
	reloadCtx, cancel := m.reloadContext(ctx, names)
	defer cancel()
	if len(names) > 0 && m.acceptsPackageReload() {
		var errs []error
		for _, name := range names {
			errs = append(errs, m.reloadPackageLocked(reloadCtx, GlobalInstanceKey(name).Name, profileID, enabled))
		}
		return errors.Join(errs...)
	}
	stopErr := m.stopLocked(reloadCtx, names...)
	startErr := m.startLocked(reloadCtx, names, profileID, enabled)
	return errors.Join(stopErr, startErr)
}
