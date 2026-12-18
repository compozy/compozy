//go:build !windows

package headless

import (
	"os"
	"os/exec"
)

func configurePipe(cmd *exec.Cmd, in, out *os.File) error {
	// ExtraFiles starts at fd 3. Chromium reads fd 3 and writes fd 4.
	cmd.ExtraFiles = []*os.File{in, out}
	return nil
}
