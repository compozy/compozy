package cli

import (
	"context"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/acpadapter"
	"github.com/compozy/compozy/internal/computers/sshsetup"
)

const adapterShutdownTimeout = 15 * time.Second

// Main runs one command of the program and returns its exit code. Each build entry point calls it, so a
// release build and a source build have the same signals, SSH password helper and cleanup.
func Main(args []string, stdout, stderr io.Writer) int {
	if err := acpadapter.ExecAfterSetup(args); err != nil {
		slog.Error("Cannot start the managed adapter", "error", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	// The first signal cancels the command. The second signal ends a command that does not return.
	context.AfterFunc(ctx, stop)
	exitCode := runMain(WithConfigWarnings(ctx, args, stderr), args, stdout, stderr)
	stop()
	cleanup, cancel := context.WithTimeout(context.Background(), adapterShutdownTimeout)
	defer cancel()
	if err := acp.ShutdownAdapterInstallations(cleanup); err != nil {
		slog.Error("Cannot stop adapter installation", "error", err)
	}
	return exitCode
}

func runMain(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if used, err := sshsetup.RunAskpass(ctx, args, stdout); used {
		if err != nil {
			return 1
		}
		return 0
	}
	return ExecuteContext(ctx, args, stdout, stderr)
}
