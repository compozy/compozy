package acp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acpadapter"
	contract "github.com/compozy/compozy/internal/diagnosticcontract"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/providerexec"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/subprocess"
)

const (
	defaultNPXPrepareTimeout = 5 * time.Minute
	npxResolutionStage       = "resolve"
)

// Model probes, authentication and sessions can use different launchers.
// The process owns one npm cache gate until the last installer has drained.
var processInstallations = newNPXInstallations()

type npxInstallations struct {
	slot     chan struct{}
	lifetime context.Context
	stop     context.CancelFunc
}

func newNPXInstallations() *npxInstallations {
	lifetime, stop := context.WithCancel(context.Background())
	return &npxInstallations{slot: make(chan struct{}, 1), lifetime: lifetime, stop: stop}
}

// ShutdownAdapterInstallations cancels outstanding npm work before process exit.
func ShutdownAdapterInstallations(ctx context.Context) error {
	return processInstallations.shutdown(ctx)
}

func (n *npxInstallations) shutdown(ctx context.Context) error {
	n.stop()
	// The owner releases this slot only after subprocess shutdown and output drain.
	select {
	case n.slot <- struct{}{}:
		<-n.slot
		return nil
	case <-ctx.Done():
		return fmt.Errorf("acp: wait for adapter installation: %w", ctx.Err())
	}
}

// Recognize resolved runner paths on Unix and Windows.
func isNPX(command string) bool {
	base := strings.ToLower(filepath.Base(command))
	return base == acpadapter.NPXExecutable || base == "npx.cmd" || base == "npx.exe"
}

// A no-op call resolves packages without starting the adapter or its ACP deadline.
func npxPrepareArgs(args []string) ([]string, string, bool) {
	var positional string
	var flags []string
	hasPackage, bridge := false, false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if slices.Contains([]string{"--no-install", "--no", "--yes=false"}, arg) {
			return nil, "", false
		}
		if arg == "--" {
			if !hasPackage && i+1 < len(args) {
				positional = args[i+1]
				flags = append(flags, "--package="+positional)
			}
			break
		}
		if !strings.HasPrefix(arg, "-") {
			if !hasPackage {
				positional = arg
				flags = append(flags, "--package="+arg)
			}
			break
		}
		if arg == "-c" || arg == "--call" || strings.HasPrefix(arg, "--call=") {
			if !hasPackage {
				return nil, "", false
			}
			break
		}
		name, value, width := npxPrepareFlag(args[i:])
		if width == 0 {
			return nil, "", false
		}
		if name == "-p" || name == "--package" {
			hasPackage = true
			bridge = bridge || providerexec.IsNativeBridgePackage(value)
		}
		flags = append(flags, args[i:i+width]...)
		i += width - 1
	}
	if len(flags) == 0 {
		return nil, "", false
	}
	return append(flags, "--call", "exit 0"), positional, bridge || providerexec.IsNativeBridgePackage(positional)
}

// A zero width means that preparation cannot safely separate this option from the command.
func npxPrepareFlag(args []string) (name, value string, width int) {
	name, value, inline := strings.Cut(args[0], "=")
	if inline {
		return name, value, 1
	}
	switch name {
	case "-y", "--yes", "--quiet", "-q", "--offline", "--prefer-offline", "--prefer-online":
		return name, "", 1
	case "-p", "--package", "--cache", "--registry", "--userconfig", "--prefix", "--script-shell",
		"--loglevel", "-w", "--workspace":
		if len(args) > 1 {
			return name, args[1], 2
		}
	}
	return "", "", 0
}

// A binary name can be supplied by a differently named local package.
func npxLocalBinary(name string, spec LaunchSpec) bool {
	if name == "" || strings.ContainsAny(name, "@/\\") {
		return false
	}
	for dir := spec.Cwd; dir != ""; dir = filepath.Dir(dir) {
		candidate := filepath.Join(dir, "node_modules", ".bin", name)
		if _, err := subprocess.ResolveExecutable(candidate, spec.Env, spec.Cwd); err == nil {
			return true
		}
		if filepath.Dir(dir) == dir {
			break
		}
	}
	_, err := subprocess.ResolveExecutable(name, spec.Env, spec.Cwd)
	return err == nil
}

// NPXStartupDiagnostic recovers preparation guidance from the persisted failure boundary.
func NPXStartupDiagnostic(failure *store.SessionFailure) (contract.DiagnosticItem, bool) {
	var empty contract.DiagnosticItem
	if failure == nil || (failure.Kind != store.FailureStartup && failure.Kind != store.FailureHandshake &&
		failure.Kind != store.FailureTimeout) {
		return empty, false
	}
	var stage string
	switch failure.ReasonCode {
	case store.FailureReasonNPXPrepare:
		stage = "prepare"
	case store.FailureReasonNPXInitialize:
		stage = "initialize"
	case store.FailureReasonNPXResolve:
		stage = npxResolutionStage
	default:
		return empty, false
	}
	item, ok := diagnostics.ItemFromError(npxDiagnostic(stage, nil))
	item.DataFreshness = contract.FreshnessStale
	return item, ok
}

// Persist origin independently of redacted, truncated failure text.
func npxFailureReason(err error) store.FailureReasonCode {
	item, ok := diagnostics.ItemFromError(err)
	if !ok {
		return ""
	}
	switch item.ID {
	case "provider.adapter.prepare":
		return store.FailureReasonNPXPrepare
	case "provider.adapter.initialize":
		return store.FailureReasonNPXInitialize
	case "provider.adapter.resolve":
		return store.FailureReasonNPXResolve
	default:
		return ""
	}
}

// Package installation must finish before the ACP handshake budget starts.
func (l *localLauncher) prepareNPX(ctx context.Context, spec LaunchSpec) error {
	if !isNPX(spec.ResolvedExecutable) {
		return nil
	}
	args, positional, bridge := npxPrepareArgs(spec.Args)
	if args == nil || npxLocalBinary(positional, spec) {
		return nil
	}
	budget := l.prepareBudget - spec.adapter.waited
	prepareCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	select {
	case l.installations.slot <- struct{}{}:
	case <-l.installations.lifetime.Done():
		return l.installations.lifetime.Err()
	case <-prepareCtx.Done():
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return npxDiagnostic("prepare", prepareCtx.Err())
	}
	if err := errors.Join(prepareCtx.Err(), l.installations.lifetime.Err()); err != nil {
		<-l.installations.slot
		return err
	}
	var err error
	if bridge {
		err = l.installBridge(ctx, spec, args, budget)
	} else {
		defer func() { <-l.installations.slot }()
		err = l.installNPX(prepareCtx, spec, args)
	}
	if ctx.Err() != nil || l.installations.lifetime.Err() != nil {
		return errors.Join(ctx.Err(), l.installations.lifetime.Err(), err)
	}
	if err != nil {
		return npxDiagnostic("prepare", err)
	}
	return nil
}

// A probe deadline must not interrupt npm while it replaces a bridge package.
// The installer retains the slot until it exits. Explicit cancellation still
// shuts the process tree down and joins it before returning.
func (l *localLauncher) installBridge(
	ctx context.Context, spec LaunchSpec, args []string, budget time.Duration,
) error {
	installCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), budget)
	done := make(chan error, 1)
	spec = cloneLaunchSpec(spec)
	go func() {
		defer func() { <-l.installations.slot }()
		defer cancel()
		done <- l.installNPX(installCtx, spec, args)
	}()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return ctx.Err()
		}
		cancel()
		return <-done
	}
}

func (l *localLauncher) installNPX(ctx context.Context, spec LaunchSpec, args []string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(l.installations.lifetime, cancel)
	defer stop()
	if err := l.installations.lifetime.Err(); err != nil {
		return err
	}
	started := time.Now()
	err := l.runNPXPreparation(ctx, spec, args)
	spec.trace.stage("adapter_prepare", stageOutcome(err, false), started)
	return err
}

// Managed shutdown owns the installer tree and joins its output drain.
func (l *localLauncher) runNPXPreparation(ctx context.Context, spec LaunchSpec, args []string) (resultErr error) {
	process, err := subprocess.Launch(ctx, subprocess.LaunchConfig{
		Command: spec.ResolvedExecutable, Executable: spec.ResolvedExecutable,
		Args: args, Dir: spec.Cwd, Env: spec.Env, Logger: l.logger,
		DisableTransport: true, ShutdownTimeout: l.stopTimeout, Niceness: l.niceness,
	})
	if err != nil {
		return err
	}
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		if _, copyErr := io.Copy(io.Discard, process.Stdout()); copyErr != nil {
			l.logger.Debug("acp: preparation output closed")
		}
	}()
	defer func() {
		resultErr = errors.Join(resultErr, process.Stdout().Close())
		<-drained
	}()
	select {
	case <-process.Done():
		return process.Wait()
	case <-ctx.Done():
		// The supervisor uses stopTimeout for its cooperative phase. Leave
		// time for process group termination and the final wait as well.
		stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), l.stopTimeout+defaultStopTimeout)
		defer cancel()
		return errors.Join(ctx.Err(), process.Shutdown(stopCtx))
	}
}

// Keep permanent package errors distinct from network and deadline failures.
func npxDiagnostic(stage string, cause error) error {
	if stage == "prepare" && cause != nil {
		for _, code := range []string{"E404", "ETARGET", "EINVALIDTAGNAME", "EINVALIDPACKAGENAME"} {
			if strings.Contains(cause.Error(), "code "+code) {
				stage = npxResolutionStage
				break
			}
		}
	}
	code := contract.CodeProviderTransientFailure
	message := "npx adapter package preparation failed. Check npm registry connectivity and permissions, " +
		"then retry the session; npm repairs abandoned install locks automatically. Do not clear the npm cache."
	if stage == "initialize" {
		message = "npx launched but ACP initialize timed out. Retry the session; if it persists, " +
			"run the configured adapter command locally to finish or diagnose npm installation, " +
			"then retry without restarting the daemon."
	}
	if stage == npxResolutionStage {
		code = contract.CodeProviderClassificationUnknown
		message = "npx could not resolve the configured package or version. Correct the provider command, " +
			"package name, version, or registry configuration before starting the session again."
	}
	item := diagnostics.NewItem(diagnostics.ItemSpec{
		ID: "provider.adapter." + stage, Code: code,
		Category: contract.CategoryProvider, Severity: contract.SeverityWarn,
		Title: "ACP adapter " + stage + " failed", Message: message,
		DataFreshness: contract.FreshnessLive,
	}, diagnostics.WithEvidence(map[string]any{stageLogKey: stage, "runner": acpadapter.NPXExecutable}))
	return diagnostics.NewStructuredError(item, fmt.Errorf("acp: npx %s: %w", stage, cause))
}
