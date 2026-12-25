//go:build windows

package headless

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"

	"github.com/compozy/compozy/internal/procutil"
)

func configurePipe(cmd *exec.Cmd, in, out *os.File) error {
	// Chromium maps inherited Windows handles to CRT file descriptors.
	read, write := syscall.Handle(in.Fd()), syscall.Handle(out.Fd())
	if err := procutil.AddWindowsInheritedHandles(cmd, read, write); err != nil {
		return err
	}
	cmd.Args = append(cmd.Args, fmt.Sprintf("--remote-debugging-io-pipes=%d,%d", read, write))
	return nil
}
