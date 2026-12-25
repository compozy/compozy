// Package main is the CompozyOS CLI entrypoint.
package main

import (
	"context"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/cli"
	"github.com/compozy/compozy/internal/computers/sshsetup"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	// The first signal cancels the command. The second signal ends a command that does not return.
	context.AfterFunc(ctx, stop)
	args := os.Args[1:]
	exitCode := run(cli.WithConfigWarnings(ctx, args, os.Stderr), args, os.Stdout, os.Stderr)
	stop()
	cleanup, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	if err := acp.ShutdownAdapterInstallations(cleanup); err != nil {
		slog.Error("Cannot stop adapter installation", "error", err)
	}
	cancel()
	os.Exit(exitCode)
}

func run(ctx context.Context, args []string, stdout io.Writer, stderr io.Writer) int {
	if used, err := sshsetup.RunAskpass(ctx, args, stdout); used {
		if err != nil {
			return 1
		}
		return 0
	}
	return cli.ExecuteContext(ctx, args, stdout, stderr)
}
