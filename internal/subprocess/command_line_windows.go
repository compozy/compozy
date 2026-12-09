//go:build windows

package subprocess

import (
	"os"
	"os/exec"
	"syscall"
)

// applyWindowsBatchShaping routes a .cmd/.bat launch through cmd.exe with a
// precisely quoted raw command line. The process group configuration installed
// by configureManagedCommand is preserved because only CmdLine is added to the
// existing SysProcAttr. It returns true when the command was shaped.
func applyWindowsBatchShaping(cmd *exec.Cmd, resolvedPath string, args []string) bool {
	if cmd == nil || !isWindowsBatchFile(resolvedPath) {
		return false
	}

	cmdExe, commandLine := windowsBatchLaunchCommand(resolvedPath, args, os.Getenv("SystemRoot"))

	// cmd.Path is passed to CreateProcess as lpApplicationName, so it must be
	// the real cmd.exe binary (a PE image), never the batch path.
	cmd.Path = cmdExe
	// Args is retained for os/exec bookkeeping; the actual lpCommandLine is
	// the raw string in SysProcAttr.CmdLine, which skips makeCmdLine escaping.
	cmd.Args = []string{cmdExe, "/d", "/s", "/c"}

	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CmdLine = commandLine
	return true
}
