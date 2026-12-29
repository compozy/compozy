package pty

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"time"
)

var (
	ErrInputVisible           = errors.New("terminal input is visible")
	ErrInteractiveUnavailable = errors.New("interactive terminal unavailable")
)

type Mode string

const (
	ModePTY  Mode = "pty"
	ModePipe Mode = "pipe"

	exitCauseExited  = "exited"
	exitCauseUnknown = "unknown"
)

type Signal string

const (
	SignalINT  Signal = "INT"
	SignalTERM Signal = "TERM"
	SignalKILL Signal = "KILL"
	SignalHUP  Signal = "HUP"
)

// StartError distinguishes failures after process creation from preflight errors.
type StartError struct {
	Started bool
	Err     error
}

var _ error = (*StartError)(nil)

func (e *StartError) Error() string { return e.Err.Error() }
func (e *StartError) Unwrap() error { return e.Err }

type ProcSpec struct {
	CredentialKeys   []string
	CredentialStdin  bool
	created          *bool
	Niceness         int
	Logger           *slog.Logger
	Argv             []string
	Cwd              string
	Env              map[string]string
	UnsetEnv         []string
	Cols             uint16
	Rows             uint16
	Mode             Mode
	MarkerNonce      string
	ShellIntegration bool
}

type Exit struct {
	BackgroundCleanupFailed    bool
	BackgroundProcessesStopped bool
	Cause                      string
	Code                       *int
	Signal                     *string
}

type RedactedWriteResult struct {
	BytesDelivered int
}

type PTY interface {
	Start(ctx context.Context, spec ProcSpec) (Proc, error)
}

type Proc interface {
	PID() int
	ProcessGroupID() int
	StartedAt() time.Time
	Reader() io.Reader
	Write(input []byte) (int, error)
	Resize(cols, rows uint16) error
	Wait(ctx context.Context) (Exit, error)
	Kill(signal Signal) error
	Close() error
}

type Platform struct{}

func New() *Platform {
	return &Platform{}
}

func (p *Platform) Start(ctx context.Context, spec ProcSpec) (proc Proc, err error) {
	var started bool
	spec.created = &started
	defer func() {
		if err != nil {
			err = &StartError{Started: started, Err: err}
		}
	}()
	if ctx == nil {
		return nil, errors.New("terminal pty: start context is required")
	}
	if spec.Mode == ModePipe {
		return startPipe(ctx, spec)
	}
	return startInteractive(ctx, spec)
}

var _ PTY = (*Platform)(nil)
