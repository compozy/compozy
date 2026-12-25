package extensionpkg

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

// reloadDrainTimeout bounds the wait for the calls that an extension still answers when a reload stops it.
const reloadDrainTimeout = 5 * time.Second

// idleProcess is a process handle that reports when no call waits for its answer.
type idleProcess interface {
	WaitIdle(context.Context) error
}

// reloadContext keeps a reload alive after the request that asked for it ends, because an extension that the reload
// stopped must start again. Each instance adds its own stop and start time to the limit.
func (m *Manager) reloadContext(ctx context.Context, names []string) (context.Context, context.CancelFunc) {
	perInstance := reloadDrainTimeout + m.defaultShutdownTimeout + m.initializeTimeout
	budget := time.Duration(m.reloadInstanceCount(ctx, names)) * perInstance
	return context.WithTimeout(context.WithoutCancel(ctx), budget)
}

// reloadInstanceCount counts the instances that a reload can stop and start. A registry read failure only makes the
// count smaller here: the reload reads the registry again and reports the failure.
func (m *Manager) reloadInstanceCount(ctx context.Context, names []string) int {
	count := 1
	m.mu.RLock()
	if len(names) == 0 {
		count += len(m.extensions) + len(m.devExtensions) + len(m.scopedExtensions)
	}
	for _, name := range names {
		count += len(m.packageInstancesLocked(name))
	}
	m.mu.RUnlock()
	if m.registry == nil {
		return count
	}
	if len(names) == 0 {
		infos, err := m.registry.List()
		if err != nil {
			return count
		}
		names = make([]string, 0, len(infos))
		for i := range infos {
			names = append(names, infos[i].Name)
		}
	}
	for _, name := range names {
		installations, err := m.registry.activeInstallations(ctx, name)
		if err != nil {
			continue
		}
		count += len(installations)
	}
	return count
}

func (m *Manager) acceptsPackageReload() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.started && !m.stopping
}

// packageGate keeps the on-demand starts of one package apart from its reload. Without it, a start that read the old
// package could publish its process after the reload.
type packageGate struct {
	reloading bool
	starts    int
	settled   chan struct{}
}

func (m *Manager) packageGateLocked(name string) *packageGate {
	if m.packageGates == nil {
		m.packageGates = make(map[string]*packageGate)
	}
	gate := m.packageGates[name]
	if gate == nil {
		gate = &packageGate{}
		m.packageGates[name] = gate
	}
	return gate
}

// enterPackage refuses the work of a package that restarts. The caller must call the returned function at the end.
func (m *Manager) enterPackage(name string) (func(), error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	gate := m.packageGateLocked(name)
	if gate.reloading {
		return nil, fmt.Errorf("extension: extension %q restarts now: %w", name, toolspkg.ErrToolUnavailable)
	}
	gate.starts++
	return func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		gate.starts--
		if gate.starts == 0 && gate.settled != nil {
			close(gate.settled)
			gate.settled = nil
		}
	}, nil
}

// closePackage refuses new on-demand starts and waits for the starts in progress.
func (m *Manager) closePackage(ctx context.Context, name string) error {
	m.mu.Lock()
	gate := m.packageGateLocked(name)
	gate.reloading = true
	if gate.starts > 0 && gate.settled == nil {
		gate.settled = make(chan struct{})
	}
	settled := gate.settled
	m.mu.Unlock()
	if settled == nil {
		return nil
	}
	select {
	case <-settled:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("extension: wait for the start in progress of extension %q: %w", name, ctx.Err())
	}
}

func (m *Manager) openPackage(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.packageGateLocked(name).reloading = false
}

// reloadPackageLocked stops and starts only the instances of one package. The caller holds lifecycleMu.
func (m *Manager) reloadPackageLocked(ctx context.Context, name, profileID string, enabled bool) error {
	defer m.openPackage(name)
	if err := m.closePackage(ctx, name); err != nil {
		return err
	}
	instances := m.drainPackage(ctx, name)
	stopErr := m.stopPackageInstances(ctx, name, instances)
	if err := m.retryPackageCleanups(ctx, name); err != nil {
		// A second copy of the package must not start while an old process is alive.
		err = fmt.Errorf("extension: drain pending cleanup before start: %w", err)
		for _, instance := range instances {
			m.setFailure(instance, ExtensionPhaseStop, err)
		}
		return errors.Join(stopErr, err)
	}
	m.forgetInstances(instances)
	installed, startErr := m.startPackage(ctx, name, profileID, enabled)
	m.openPackage(name)
	if installed {
		startErr = errors.Join(
			startErr,
			m.startProfileRuntimes(ctx, []string{name}, profileID, func(key InstanceKey) bool {
				return key.Name == name
			}),
		)
	}
	return errors.Join(stopErr, ctx.Err(), startErr)
}

// drainPackage takes the instances out of service and gives the calls in progress a short time to end.
func (m *Manager) drainPackage(ctx context.Context, name string) []*managedExtension {
	m.mu.Lock()
	instances := m.packageInstancesLocked(name)
	var processes []processHandle
	for _, instance := range instances {
		instance.supervisionStopped = true
		instance.active = false
		if instance.process != nil {
			processes = append(processes, instance.process)
		}
	}
	m.mu.Unlock()

	drainCtx, cancel := context.WithTimeout(ctx, reloadDrainTimeout)
	defer cancel()
	var draining sync.WaitGroup
	for _, process := range processes {
		idle, ok := process.(idleProcess)
		if !ok {
			continue
		}
		draining.Go(func() {
			if err := idle.WaitIdle(drainCtx); err != nil {
				m.logger.WarnContext(ctx, "Extension calls did not end before the reload stops the process",
					managerExtensionKey, name, "pid", process.PID(), "error", err)
			}
		})
	}
	draining.Wait()
	return instances
}

func (m *Manager) stopPackageInstances(ctx context.Context, name string, instances []*managedExtension) error {
	errs := make([]error, len(instances))
	var stopping sync.WaitGroup
	for index, instance := range instances {
		stopping.Go(func() {
			errs[index] = m.stopManagedForTargets(ctx, instance, []string{name})
		})
	}
	stopping.Wait()
	return errors.Join(errs...)
}

// forgetInstances removes stopped instances, so that the next start reads the package from the registry.
func (m *Manager) forgetInstances(instances []*managedExtension) {
	m.mu.Lock()
	defer m.mu.Unlock()
	maps.DeleteFunc(m.extensions, func(_ string, current *managedExtension) bool {
		return slices.Contains(instances, current)
	})
	for _, scoped := range []map[InstanceKey]*managedExtension{m.devExtensions, m.scopedExtensions} {
		maps.DeleteFunc(scoped, func(_ InstanceKey, current *managedExtension) bool {
			return slices.Contains(instances, current)
		})
	}
}

// startPackage starts the installations and the development links of one package. It reports whether the package is
// still installed.
func (m *Manager) startPackage(ctx context.Context, name, profileID string, enabled bool) (bool, error) {
	info, infoErr := m.registry.GetContext(ctx, name)
	var errs []error
	switch {
	case infoErr == nil:
		errs = append(errs, m.startInstalledPackage(ctx, info, profileID, enabled))
	case !errors.Is(infoErr, ErrExtensionNotFound):
		errs = append(errs, fmt.Errorf("extension: read registry entry %q: %w", name, infoErr))
	}

	links, err := m.registry.ListDevLinks()
	if err != nil {
		errs = append(errs, fmt.Errorf("extension: list development links: %w", err))
	}
	for i := range links {
		if links[i].ExtensionName == name {
			m.startPackageDevLink(ctx, links[i])
		}
	}
	return infoErr == nil, errors.Join(errs...)
}

// startPackageDevLink starts one development link again. A development operation can run at the same time as
// the reload, so the workspace coordinator decides which of them owns the instance.
func (m *Manager) startPackageDevLink(ctx context.Context, link DevLink) {
	key := InstanceKey{Name: link.ExtensionName, WorkspaceID: link.WorkspaceID}.Normalize()
	coordinator := m.coordinatorFor(key)
	coordinator.Lock()
	defer coordinator.Unlock()
	if _, running := m.lookupInstance(key); running {
		return
	}
	if _, err := m.registry.GetDevLink(key.Name, key.WorkspaceID); errors.Is(err, ErrExtensionNotDevLinked) {
		return
	}
	m.startDevLinkOnBoot(ctx, link)
}

// startInstalledInstance starts one attached installation while no other operation starts or stops the same instance.
func (m *Manager) startInstalledInstance(ctx context.Context, key InstanceKey) error {
	if !key.IsGlobal() {
		workspaceCoordinator := m.coordinatorFor(InstanceKey{Name: key.Name, WorkspaceID: key.WorkspaceID})
		workspaceCoordinator.Lock()
		defer workspaceCoordinator.Unlock()
	}
	if key.IsProfileScoped() {
		coordinator := m.coordinatorFor(key)
		coordinator.Lock()
		defer coordinator.Unlock()
	}
	return m.startScopedInstallation(ctx, key)
}

func (m *Manager) packageInstancesLocked(name string) []*managedExtension {
	var instances []*managedExtension
	if base := m.extensions[name]; base != nil {
		instances = append(instances, base)
	}
	for _, scoped := range []map[InstanceKey]*managedExtension{m.devExtensions, m.scopedExtensions} {
		for key, instance := range scoped {
			if key.Name == name {
				instances = append(instances, instance)
			}
		}
	}
	slices.SortFunc(instances, func(left, right *managedExtension) int {
		return compareInstanceKeys(left.instanceKey(), right.instanceKey())
	})
	return instances
}
