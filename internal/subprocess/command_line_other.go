//go:build !windows

package subprocess

import (
	"context"
	"os/exec"
)

// applyWindowsBatchShaping is a no-op off Windows: .cmd/.bat shaping only
// applies to the Windows process launch boundary.
func applyWindowsBatchShaping(_ context.Context, _ *exec.Cmd) error { return nil }
