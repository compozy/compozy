package terminal

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"log/slog"
	"time"

	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/terminal/pty"
	"github.com/compozy/compozy/internal/toolruntime"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

// WorkspaceResolver resolves an operator-supplied workspace ID or path.
type WorkspaceResolver interface {
	Resolve(ctx context.Context, idOrPath string) (workspacepkg.ResolvedWorkspace, error)
}

// ExecutionRootResolver returns a trusted bound-session root, or an empty root for
// workspace-bound sessions. Errors deny launch before process creation.
type ExecutionRootResolver func(context.Context, string, Actor) (string, error)

// WithExecutionRootResolver applies session worktree bindings to agent launches.
// System-owned pipe consumers retain their independently resolved execution roots.
func WithExecutionRootResolver(resolver ExecutionRootResolver) Option {
	return func(service *Service) error {
		if resolver == nil {
			return errors.New("terminal: execution root resolver is required")
		}
		service.executionRoot = resolver
		return nil
	}
}

// ProfileWorkspaceResolver resolves a workspace using profile-owned aliases.
type ProfileWorkspaceResolver interface {
	ResolveForProfile(ctx context.Context, idOrPath string, profileName string) (workspacepkg.ResolvedWorkspace, error)
}

// ProfileNameResolver projects a stable profile ID to its display name.
type ProfileNameResolver interface {
	ProfileName(ctx context.Context, profileID string) (string, error)
}

// SettingsProvider returns the effective terminal policy for a workspace and profile.
type SettingsProvider func(context.Context, string, string) (Settings, error)

type processCheckpoint interface {
	Checkpoint(context.Context, toolruntime.ProcessCheckpoint) error
	Complete(context.Context, toolruntime.ProcessCompletion) error
}

type processRegister func(context.Context, toolruntime.RegisterConfig) (processCheckpoint, error)

// ExecAuthorizer obtains a caller-owned approval decision for an agent command.
type ExecAuthorizer interface {
	AuthorizeTerminalExec(context.Context, ExecRequest, CommandClassification) (string, error)
}

// Option configures one terminal Service dependency.
type Option func(*Service) error

// WithPTY replaces the platform process starter.
func WithPTY(starter pty.PTY) Option {
	return func(service *Service) error {
		if starter == nil {
			return errors.New("terminal: pty starter is required")
		}
		service.pty = starter
		return nil
	}
}

// WithAgentNiceness lowers the scheduling priority of agent-owned terminal groups.
// Human and system terminals retain the daemon's inherited priority.
func WithAgentNiceness(niceness int) Option {
	return func(service *Service) error {
		if niceness < 0 || niceness > 19 {
			return errors.New("terminal: agent niceness must be between 0 and 19")
		}
		service.agentNiceness = niceness
		return nil
	}
}

// WithWorkspaceResolver sets the workspace boundary resolver.
func WithWorkspaceResolver(resolver WorkspaceResolver) Option {
	return func(service *Service) error {
		if resolver == nil {
			return errors.New("terminal: workspace resolver is required")
		}
		service.workspaces = resolver
		return nil
	}
}

// WithProfileNameResolver sets the profile-name projection used in events.
func WithProfileNameResolver(resolver ProfileNameResolver) Option {
	return func(service *Service) error {
		if resolver == nil {
			return errors.New("terminal: profile name resolver is required")
		}
		service.profileNames = resolver
		return nil
	}
}

// WithSettingsProvider sets the effective terminal policy provider.
func WithSettingsProvider(provider SettingsProvider) Option {
	return func(service *Service) error {
		if provider == nil {
			return errors.New("terminal: settings provider is required")
		}
		service.settings = provider
		return nil
	}
}

// WithProfileGuard sets the profile availability guard.
func WithProfileGuard(guard ProfileGuard) Option {
	return func(service *Service) error {
		if guard == nil {
			return errors.New("terminal: profile guard is required")
		}
		service.profiles = guard
		return nil
	}
}

// WithExecAuthorizer sets the command approval authority.
func WithExecAuthorizer(authorizer ExecAuthorizer) Option {
	return func(service *Service) error {
		if authorizer == nil {
			return errors.New("terminal: exec authorizer is required")
		}
		service.execApprovals = authorizer
		return nil
	}
}

// WithProcessRegistry registers spawned terminal processes with toolruntime.
func WithProcessRegistry(registry *toolruntime.Registry) Option {
	return func(service *Service) error {
		if registry == nil {
			return errors.New("terminal: process registry is required")
		}
		service.registerProcess = func(
			ctx context.Context,
			config toolruntime.RegisterConfig,
		) (processCheckpoint, error) {
			return registry.Register(ctx, config)
		}
		return nil
	}
}

func withProcessRegister(register processRegister) Option {
	return func(service *Service) error {
		if register == nil {
			return errors.New("terminal: process register function is required")
		}
		service.registerProcess = register
		return nil
	}
}

// WithNotifier sets the terminal lifecycle notifier.
func WithNotifier(notifier *Notifier) Option {
	return func(service *Service) error {
		if notifier == nil {
			return errors.New("terminal: notifier is required")
		}
		service.events = notifier
		return nil
	}
}

// WithJournal sets the terminal audit journal.
func WithJournal(journal Journal) Option {
	return func(service *Service) error {
		if journal == nil {
			return errors.New("terminal: journal is required")
		}
		service.journal = journal
		return nil
	}
}

// WithLogger sets the structured logger.
func WithLogger(logger *slog.Logger) Option {
	return func(service *Service) error {
		if logger == nil {
			return errors.New("terminal: logger is required")
		}
		service.logger = logger
		return nil
	}
}

// WithClock sets the clock used for terminal lifecycle timestamps.
func WithClock(now func() time.Time) Option {
	return func(service *Service) error {
		if now == nil {
			return errors.New("terminal: clock is required")
		}
		service.now = now
		return nil
	}
}

// WithEntropy sets the cryptographic entropy reader used for identifiers.
func WithEntropy(entropy io.Reader) Option {
	return func(service *Service) error {
		if entropy == nil {
			return errors.New("terminal: entropy source is required")
		}
		service.entropy = entropy
		return nil
	}
}

// WithActivityProbeTimeout bounds a live process and input inspection.
func WithActivityProbeTimeout(timeout time.Duration) Option {
	return func(service *Service) error {
		if timeout <= 0 {
			return errors.New("terminal: activity probe timeout must be positive")
		}
		service.activityProbeTimeout = timeout
		return nil
	}
}

// WithCloseProbeTimeout bounds the final process check and graceful hangup.
func WithCloseProbeTimeout(timeout time.Duration) Option {
	return func(service *Service) error {
		if timeout <= 0 {
			return errors.New("terminal: close probe timeout must be positive")
		}
		service.closeProbeTimeout = timeout
		return nil
	}
}

func defaultServiceOptions(service *Service) {
	service.activityProbeTimeout = time.Second
	service.closeProbeTimeout = 2 * time.Second
	service.pty = pty.New()
	service.settings = func(context.Context, string, string) (Settings, error) {
		return DefaultSettings(), nil
	}
	service.events = NewNotifier(nil)
	service.logger = slog.Default()
	service.now = func() time.Time { return time.Now().UTC() }
	service.entropy = rand.Reader
	service.inputRequestTTL = inputRequestTTL
	service.accountShell = procutil.AccountLoginShell
	service.inspectProcess = procutil.InspectProcess
}

// AccountShellResolver returns the login shell recorded for the daemon user's account.
type AccountShellResolver func(context.Context) (string, error)

// WithAccountShellResolver replaces the account database lookup behind the default shell.
func WithAccountShellResolver(resolver AccountShellResolver) Option {
	return func(service *Service) error {
		if resolver == nil {
			return errors.New("terminal: account shell resolver is required")
		}
		service.accountShell = resolver
		return nil
	}
}

func WithSessionWriteGuard(guard func(context.Context, string) (context.Context, func(), error)) Option {
	return func(service *Service) error {
		service.sessionWriteGuard = guard
		return nil
	}
}

func (m *Service) guardSessionWrite(ctx context.Context, id string) (context.Context, func(), error) {
	if m == nil || m.sessionWriteGuard == nil || id == "" {
		return ctx, func() {}, nil
	}
	return m.sessionWriteGuard(ctx, id)
}
