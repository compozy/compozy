//go:build windows

package procutil

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// ConfigureCommandSession starts a command without inheriting or opening a console.
func ConfigureCommandSession(command *exec.Cmd) {
	if command == nil {
		return
	}
	if command.SysProcAttr == nil {
		command.SysProcAttr = &syscall.SysProcAttr{}
	}
	command.SysProcAttr.HideWindow = true
	command.SysProcAttr.CreationFlags |= windows.CREATE_NO_WINDOW
}

// SetWindowsCommandLine sets the raw command line and preserves process attributes.
func SetWindowsCommandLine(command *exec.Cmd, commandLine string) {
	if command.SysProcAttr == nil {
		command.SysProcAttr = &syscall.SysProcAttr{}
	}
	command.SysProcAttr.CmdLine = commandLine
}

// AddWindowsInheritedHandles lets the child inherit the supplied handles in addition to its standard streams.
// The caller owns the handles and must close them after the start attempt or a configuration error.
func AddWindowsInheritedHandles(command *exec.Cmd, handles ...syscall.Handle) error {
	for _, handle := range handles {
		if err := windows.SetHandleInformation(
			windows.Handle(handle),
			windows.HANDLE_FLAG_INHERIT,
			windows.HANDLE_FLAG_INHERIT,
		); err != nil {
			return err
		}
	}
	if command.SysProcAttr == nil {
		command.SysProcAttr = &syscall.SysProcAttr{}
	}
	attr := command.SysProcAttr
	attr.AdditionalInheritedHandles = append(attr.AdditionalInheritedHandles, handles...)
	return nil
}
