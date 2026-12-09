//go:build windows

package subprocess

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/procutil"
)

func applyWindowsBatchShaping(ctx context.Context, cmd *exec.Cmd) error {
	if !isWindowsBatchFile(cmd.Path) {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	args := cmd.Args[1:]
	if strings.EqualFold(filepath.Ext(cmd.Path), ".cmd") {
		node, script, err := resolveWindowsNPMNodeShim(ctx, cmd.Path, cmd.Dir, cmd.Env)
		if err != nil {
			return err
		}
		if node != "" {
			cmd.Path = node
			cmd.Args = append([]string{node, script}, args...)
			return nil
		}
	}
	if err := validateWindowsBatchArgs(args); err != nil {
		return err
	}

	cmdExe, commandLine := windowsBatchLaunchCommand(cmd.Path, args, os.Getenv("SystemRoot"))

	// cmd.Path is passed to CreateProcess as lpApplicationName, so it must be
	// the real cmd.exe binary (a PE image), never the batch path.
	cmd.Path = cmdExe
	// Args is retained for os/exec bookkeeping; the actual lpCommandLine is
	// the raw string in SysProcAttr.CmdLine, which skips makeCmdLine escaping.
	cmd.Args = []string{cmdExe, "/d", "/s", "/c"}

	procutil.SetWindowsCommandLine(cmd, commandLine)
	return nil
}
