//go:build windows

package subprocess

import (
	"os"
	"os/exec"

	"github.com/compozy/compozy/internal/procutil"
)

// applyWindowsBatchShaping routes a .cmd or .bat launch through cmd.exe.
func applyWindowsBatchShaping(cmd *exec.Cmd, resolvedPath string, args []string) {
	if !isWindowsBatchFile(resolvedPath) {
		return
	}

	cmdExe, commandLine := windowsBatchLaunchCommand(resolvedPath, args, os.Getenv("SystemRoot"))

	// cmd.Path is passed to CreateProcess as lpApplicationName, so it must be
	// the real cmd.exe binary (a PE image), never the batch path.
	cmd.Path = cmdExe
	// Args is retained for os/exec bookkeeping; the actual lpCommandLine is
	// the raw string in SysProcAttr.CmdLine, which skips makeCmdLine escaping.
	cmd.Args = []string{cmdExe, "/d", "/s", "/c"}

	procutil.SetWindowsCommandLine(cmd, commandLine)
}
