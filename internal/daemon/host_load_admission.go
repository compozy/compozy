package daemon

import (
	"context"
	"fmt"

	"github.com/compozy/compozy/internal/admission"
	"github.com/compozy/compozy/internal/doctor"
)

// WithHostLoadSnapshotSource replaces host CPU and memory sampling with source.
// It is for tests only. The daemon then starts no LoadMonitor, so the admission
// gate does not wait for host CPU pressure before background work.
func WithHostLoadSnapshotSource(source doctor.HostLoadSnapshotSource) Option {
	return func(d *Daemon) {
		d.hostLoadSource = source
	}
}

// bootHostLoadMonitor starts host CPU pressure sampling and attaches it to the
// daemon admission gate so background work yields while the host is saturated.
func (d *Daemon) bootHostLoadMonitor(
	ctx context.Context,
	state *bootState,
	cleanup *bootCleanup,
) error {
	if d.hostLoadSource != nil {
		return nil
	}
	cfg := state.cfg.Daemon.Load
	monitor := admission.NewLoadMonitor(admission.LoadMonitorConfig{
		Threshold: cfg.AdmissionThreshold,
		MaxWait:   cfg.AdmissionMaxWait,
		Logger:    state.logger,
		Now:       d.now,
	})
	if err := monitor.Start(ctx); err != nil {
		return fmt.Errorf("daemon: start host load monitor: %w", err)
	}
	cleanup.add(monitor.Shutdown)
	d.admission.SetLoadMonitor(monitor)
	state.runtimeWorkers.hostLoad = monitor
	return nil
}

// hostLoadSnapshotSource keeps an absent monitor a nil interface for doctor wiring.
func (d *Daemon) hostLoadSnapshotSource(monitor *admission.LoadMonitor) doctor.HostLoadSnapshotSource {
	if d.hostLoadSource != nil {
		return d.hostLoadSource
	}
	if monitor == nil {
		return nil
	}
	return monitor
}
