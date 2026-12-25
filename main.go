// Package main is the CompozyOS CLI entrypoint for release builds and for go install . in a source copy.
package main

import (
	"context"
	"io"
	"os"

	"github.com/compozy/compozy/internal/cli"
)

func main() {
	args := os.Args[1:]
	os.Exit(run(cli.WithConfigWarnings(context.Background(), args, os.Stderr), args, os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout io.Writer, stderr io.Writer) int {
	return cli.ExecuteContext(ctx, args, stdout, stderr)
}
