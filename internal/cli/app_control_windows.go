//go:build windows

package cli

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/tailscale/go-winio"
	"golang.org/x/sys/windows"
)

var appControlPipePattern = regexp.MustCompile(`^\\\\\.\\pipe\\compozyos-[a-f0-9]{64}$`)

// appControlSocketPaths starts with the private folder of the desktop app, because the home can have
// access for other users. An app from before that folder writes its files directly in the home.
// Remove the second path in v0.10.0.
func appControlSocketPaths(socketPath string) []string {
	home, name := filepath.Split(socketPath)
	return []string{filepath.Join(home, "app", name), socketPath}
}

func dialAppControl(ctx context.Context, path string) (net.Conn, error) {
	return dialAppControlWithProcessInspector(ctx, path, procutil.InspectWindowsProcess)
}

func dialAppControlWithProcessInspector(
	ctx context.Context,
	path string,
	inspectProcess func(uint32) (string, string, error),
) (net.Conn, error) {
	contents, err := fileutil.ReadPrivateFile(path)
	if err != nil {
		return nil, wrapCLIError("app control: read pipe discovery", err)
	}
	address := strings.TrimSpace(string(contents))
	if !appControlPipePattern.MatchString(address) {
		return nil, cliErrorf("app control: invalid local pipe address")
	}
	connection, err := winio.DialPipeContext(ctx, address)
	if err != nil {
		return nil, wrapCLIError("app control: connect to pipe", err)
	}
	if err := validateAppControlPipeOwner(connection, inspectProcess); err != nil {
		return nil, errors.Join(err, connection.Close())
	}
	return connection, nil
}

func validateAppControlPipeOwner(connection net.Conn, inspectProcess func(uint32) (string, string, error)) error {
	file, ok := connection.(interface{ Fd() uintptr })
	if !ok {
		return cliErrorf("app control: pipe handle is unavailable")
	}
	var pid uint32
	if err := windows.GetNamedPipeServerProcessId(windows.Handle(file.Fd()), &pid); err != nil {
		return wrapCLIError("app control: inspect pipe server", err)
	}
	sid, _, err := inspectProcess(pid)
	if err != nil {
		return wrapCLIError("app control: inspect pipe owner", err)
	}
	operator, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return wrapCLIError("app control: inspect current user", err)
	}
	if sid != operator.User.Sid.String() {
		return cliErrorf("app control: pipe server belongs to another user")
	}
	return nil
}
