package acp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/acpadapter"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/providerexec"
	"github.com/compozy/compozy/internal/subprocess"
	shellquote "github.com/kballard/go-shellquote"
)

// Sessions, model probes, and logins use different launchers of one process.
var processAdapters atomic.Pointer[acpadapter.Manager]

// UseManagedAdapters gives every local launcher of this process the adapter store.
// The returned function gives them back to npx, unless another store replaced it.
func UseManagedAdapters(manager *acpadapter.Manager) func() {
	processAdapters.Store(manager)
	return func() { processAdapters.CompareAndSwap(manager, nil) }
}

type managedAdapter struct {
	id      string
	args    []string
	wrapped bool
	// avoid is the version that just failed to initialize in this start.
	avoid string
	// waited is the part of the preparation budget that the managed install used.
	waited time.Duration
}

// selectAdapter replaces npx with Node and the entry point of an installed
// version. Without a usable version the spec stays as it is, and npx runs.
func (l *localLauncher) selectAdapter(
	ctx context.Context,
	spec LaunchSpec,
) (LaunchSpec, *acpadapter.Lease, error) {
	manager := l.adapters()
	if spec.adapter.id == "" || manager == nil {
		return spec, nil, nil
	}
	started := time.Now()
	env := spec.Env
	// A wrapper runs account setup before npm could add project executables to PATH.
	var prefix []string
	if spec.adapter.wrapped {
		var err error
		prefix, err = acpadapter.WrapperPrefix()
		if err != nil {
			spec.trace.loggerOr(l.logger).Debug("acp: keep the configured wrapper command", "error", err)
			return spec, nil, nil
		}
	} else {
		env = acpadapter.LaunchEnvironment(env, spec.Cwd)
	}
	// A registry that does not answer must not hold the start. The install continues
	// after this limit, and npx gets the rest of the same budget.
	waitCtx, cancel := context.WithTimeout(ctx, l.prepareBudget/5*4)
	defer cancel()
	lease, node, err := l.acquireAdapter(waitCtx, manager, spec, env)
	if err != nil {
		if ctx.Err() != nil || spec.adapter.avoid != "" {
			return spec, nil, err
		}
		spec.adapter.waited = time.Since(started)
		spec.trace.loggerOr(l.logger).Warn("acp: start the adapter with npx", "adapter", spec.adapter.id, "error", err)
		return spec, nil, nil
	}
	spec.trace.stage("adapter_prepare", startOutcomeSucceeded, started,
		"adapter", spec.adapter.id, "version", lease.Version)
	next := cloneLaunchSpec(spec)
	if spec.adapter.wrapped {
		next.Args = append(append(prefix, node, lease.Entry), spec.adapter.args...)
	} else {
		next.ResolvedExecutable, next.Env = node, env
		next.Args = append([]string{lease.Entry}, spec.adapter.args...)
	}
	return next, lease, nil
}

func (l *localLauncher) acquireAdapter(
	ctx context.Context,
	manager *acpadapter.Manager,
	spec LaunchSpec,
	env []string,
) (*acpadapter.Lease, string, error) {
	node, err := subprocess.ResolveExecutable("node", env, spec.Cwd)
	if err != nil {
		return nil, "", fmt.Errorf("acp: resolve node: %w", err)
	}
	lease, err := manager.Acquire(ctx, spec.adapter.id, acpadapter.Request{
		NodeVersion: acpadapter.NodeVersion(ctx, node, spec.Cwd, env), Avoid: spec.adapter.avoid,
	})
	return lease, node, err
}

func adapterLease(process *AgentProcess) *acpadapter.Lease {
	if process == nil {
		return nil
	}
	if handle, ok := process.handle.(*localProcessHandle); ok {
		return handle.lease
	}
	return nil
}

// replaceAdapter starts another installed version after a managed version failed
// to initialize. It returns the first failure when no other version starts.
func (d *Driver) replaceAdapter(
	ctx context.Context,
	opts StartOpts,
	failed *AgentProcess,
	cause error,
) (*AgentProcess, error) {
	lease := adapterLease(failed)
	if lease == nil || opts.launchIdentity == nil || ctx.Err() != nil || IsAuthRequiredError(cause) {
		return failed, cause
	}
	cause = d.cleanupFailedStart(failed, cause)
	select {
	case <-failed.Done():
	default:
		return nil, cause
	}
	identity := clonePreparedLaunchIdentity(opts.launchIdentity)
	identity.spec.adapter.avoid = lease.Version
	opts.launchIdentity = identity
	process, err := d.startInitializedProcess(ctx, opts)
	if err != nil {
		if !errors.Is(err, acpadapter.ErrUnavailable) {
			err = d.cleanupFailedStart(process, err)
			d.logger.Warn("acp: the replacement adapter failed too", "adapter", identity.spec.adapter.id, "error", err)
		}
		return survivingProcess(process, err), cause
	}
	// A busy host can also cause a timeout, so a timeout does not prove a defect.
	if replacement := adapterLease(process); replacement != nil && !errors.Is(cause, context.DeadlineExceeded) {
		if err := lease.Block(replacement.Version, cause); err != nil {
			d.logger.Warn("acp: block an adapter version", "adapter", identity.spec.adapter.id, "error", err)
		}
	}
	return process, nil
}

// VerifyAdapter starts one adapter version, completes initialize, and stops it.
// It sends no login, session, or prompt.
func VerifyAdapter(ctx context.Context, launch acpadapter.Launch) (err error) {
	dir, err := os.MkdirTemp("", "compozy-acp-verify-")
	if err != nil {
		return fmt.Errorf("acp: create the verification directory: %w", err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	env := launch.Env
	strategy := providerexec.StrategyFor(compozyconfig.ProviderConfig{Command: launch.Package})
	if native, resolveErr := providerexec.ResolveNativeCLI(strategy, env, dir); resolveErr == nil && native != "" {
		env = setEnvValue(env, strategy.NativeCLI.BridgeEnvKey, native)
	}
	opts, err := normalizeAuthStartOpts(SessionInspectionRequest{
		AgentName: "adapter-verification",
		Command:   shellquote.Join(append([]string{launch.Node, launch.Entry}, launch.Args...)...),
		Cwd:       dir,
		Env:       env,
	})
	if err != nil {
		return err
	}
	driver := New(WithLogger(inspectionLogger()))
	process, err := driver.launchAgentProcess(ctx, opts)
	if err != nil {
		return err
	}
	defer func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 2*defaultStopTimeout)
		defer cancel()
		err = errors.Join(err, driver.stop(stopCtx, process, true))
	}()
	if _, err := initializeAuthSession(ctx, process, opts.AgentName); err != nil {
		return attachStderr(err, process.Stderr())
	}
	return nil
}
