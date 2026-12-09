//go:build !windows

package subprocess

import "os/exec"

// applyWindowsBatchShaping is a no-op off Windows: .cmd/.bat shaping only
// applies to the Windows process launch boundary.
func applyWindowsBatchShaping(_ *exec.Cmd, _ string, _ []string) bool {
	return false
}
