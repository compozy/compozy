// Package main is the CompozyOS CLI entrypoint for release builds and for go install . in a source copy.
package main

import (
	"os"

	"github.com/compozy/compozy/internal/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:], os.Stdout, os.Stderr))
}
