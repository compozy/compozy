//go:build mage

package main

import (
	"context"
	"fmt"
	"strings"
)

const (
	compozyCodegenPkg  = "github.com/compozy/compozy/cmd/compozy-codegen"
	openapiTSCodegenPk = "github.com/compozy/compozy/internal/codegen/openapits"
	openDesignExtPkg   = "github.com/compozy/compozy/extensions/open-design"
	terminalPTYPkg     = "github.com/compozy/compozy/internal/terminal/pty"
	sshSetupPkg        = "github.com/compozy/compozy/internal/computers/sshsetup"
)

type unitShardDeps struct {
	NeedsBun     bool
	NeedsBunDeps bool
	NeedsZsh     bool
	NeedsFish    bool
}

// TestUnitShardDeps prints GitHub Actions output lines describing the external
// toolchains and shells required by the packages assigned to the current Go
// unit-test shard. Unsharded runs fail closed and require every dependency.
func TestUnitShardDeps(ctx context.Context) error {
	invocations, err := goUnitTestInvocations(ctx)
	if err != nil {
		return err
	}
	deps := unitShardDepsForInvocations(invocations)
	fmt.Printf(
		"needs_bun=%t\nneeds_bun_deps=%t\nneeds_zsh=%t\nneeds_fish=%t\n",
		deps.NeedsBun,
		deps.NeedsBunDeps,
		deps.NeedsZsh,
		deps.NeedsFish,
	)
	return nil
}

func unitShardDepsForInvocations(invocations []goUnitTestInvocation) unitShardDeps {
	var deps unitShardDeps
	for _, invocation := range invocations {
		for _, pkg := range invocation.packages {
			switch strings.TrimSpace(pkg) {
			case goAllPackagesPattern:
				return unitShardDeps{
					NeedsBun:     true,
					NeedsBunDeps: true,
					NeedsZsh:     true,
					NeedsFish:    true,
				}
			case compozyCodegenPkg, openapiTSCodegenPk:
				deps.NeedsBun = true
				deps.NeedsBunDeps = true
			case openDesignExtPkg:
				deps.NeedsBun = true
			case terminalPTYPkg:
				deps.NeedsZsh = true
			case sshSetupPkg:
				deps.NeedsZsh = true
				deps.NeedsFish = true
			}
		}
	}
	return deps
}
