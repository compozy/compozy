package acp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/acpadapter"
	"github.com/compozy/compozy/internal/subprocess"
)

var (
	_ Launcher = (*localLauncher)(nil)
	_ Handle   = (*localProcessHandle)(nil)
)

type localLauncher struct {
	logger      *slog.Logger
	stopTimeout time.Duration
	// stderrSink receives live subprocess stderr. It stays nil for normal
	// sessions; authentication flows set it to the operator's local writer so
	// live login progress never enters persisted diagnostics.
	stderrSink    io.Writer
	niceness      int
	installations *npxInstallations
	// prepareBudget limits the installs that a start waits for.
	prepareBudget time.Duration
	// adapters returns the store of this process, or nil when it has none.
	adapters func() *acpadapter.Manager
}

type localProcessHandle struct {
	process *subprocess.Process
	cwd     string
	// lease protects the files of a managed adapter while the process lives.
	lease *acpadapter.Lease
}

// NewLocalLauncher returns the local daemon-host subprocess launcher.
func NewLocalLauncher(logger *slog.Logger, stopTimeout time.Duration) Launcher {
	return newLocalLauncher(logger, stopTimeout, 0)
}

func newLocalLauncher(logger *slog.Logger, stopTimeout time.Duration, niceness int) *localLauncher {
	if logger == nil {
		logger = slog.Default()
	}
	if stopTimeout <= 0 {
		stopTimeout = defaultStopTimeout
	}
	return &localLauncher{
		logger:        logger,
		stopTimeout:   stopTimeout,
		niceness:      niceness,
		installations: processInstallations,
		prepareBudget: defaultNPXPrepareTimeout,
		adapters:      processAdapters.Load,
	}
}

func (l *localLauncher) Launch(
	ctx context.Context,
	spec LaunchSpec,
) (Handle, error) {
	if ctx == nil {
		return nil, errors.New("acp: launch context is required")
	}
	prepared, err := l.PrepareLaunch(ctx, spec)
	if err != nil {
		return nil, err
	}
	prepared, lease, err := l.selectAdapter(ctx, prepared)
	if err != nil {
		return nil, err
	}
	if lease == nil {
		if err := l.prepareNPX(ctx, prepared); err != nil {
			return nil, err
		}
	}

	managed, err := subprocess.Launch(ctx, subprocess.LaunchConfig{
		Command:          prepared.ResolvedExecutable,
		Executable:       prepared.ResolvedExecutable,
		Args:             append([]string(nil), prepared.Args...),
		Dir:              prepared.Cwd,
		Env:              slices.Clone(prepared.Env),
		Logger:           l.logger,
		StderrSink:       l.stderrSink,
		DisableTransport: true,
		ShutdownTimeout:  l.stopTimeout,
		Niceness:         l.niceness,
	})
	if err != nil {
		lease.Release()
		return nil, fmt.Errorf("acp: start subprocess %s: %w", launchCommandIdentity(prepared.Command), err)
	}
	if err := lease.Bind(managed.PID()); err != nil {
		l.logger.Warn("acp: record adapter lease", "pid", managed.PID(), "error", err)
	}

	return &localProcessHandle{
		process: managed,
		cwd:     prepared.Cwd,
		lease:   lease,
	}, nil
}

func (h *localProcessHandle) PID() int {
	if h == nil || h.process == nil {
		return 0
	}
	return h.process.PID()
}

func (h *localProcessHandle) Cwd() string {
	if h == nil {
		return ""
	}
	return h.cwd
}

func (h *localProcessHandle) Stdin() io.WriteCloser {
	if h == nil || h.process == nil {
		return nil
	}
	return h.process.Stdin()
}

func (h *localProcessHandle) Stdout() io.ReadCloser {
	if h == nil || h.process == nil {
		return nil
	}
	return h.process.Stdout()
}

func (h *localProcessHandle) Stderr() string {
	if h == nil || h.process == nil {
		return ""
	}
	return h.process.Stderr()
}

func (h *localProcessHandle) Done() <-chan struct{} {
	if h == nil || h.process == nil {
		done := make(chan struct{})
		close(done)
		return done
	}
	return h.process.Done()
}

func (h *localProcessHandle) Wait() error {
	if h == nil || h.process == nil {
		return nil
	}
	defer h.lease.Release()
	return h.process.Wait()
}

func (h *localProcessHandle) ExitStatus() (subprocess.ExitStatus, bool) {
	if h == nil || h.process == nil {
		return subprocess.ExitStatus{}, false
	}
	return h.process.ExitStatus()
}

func (h *localProcessHandle) Stop(ctx context.Context) error {
	if h == nil || h.process == nil {
		return nil
	}
	if err := h.process.Shutdown(ctx); err != nil {
		return err
	}
	h.lease.Release()
	return nil
}
