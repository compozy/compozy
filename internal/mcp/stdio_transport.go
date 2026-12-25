package mcp

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"syscall"
	"time"

	"github.com/compozy/compozy/internal/procutil"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// mcpStdioGroupStopTimeout bounds the wait for the members of a killed process group.
const mcpStdioGroupStopTimeout = time.Second

// mcpStdioTransport starts a stdio server in its own process group. Wrappers such as npx, uvx and
// sh start the real server as a child, and the SDK signals only the process that it started.
type mcpStdioTransport struct {
	command *exec.Cmd
}

// ownMCPStdioGroup makes the end of the command context stop the complete group.
func ownMCPStdioGroup(command *exec.Cmd) {
	procutil.ConfigureCommandProcessGroup(command)
	command.Cancel = func() error {
		return procutil.SignalCommandProcessGroup(command, syscall.SIGKILL)
	}
}

// Connect implements mcpsdk.Transport.
func (t mcpStdioTransport) Connect(ctx context.Context) (mcpsdk.Connection, error) {
	connection, err := (&mcpsdk.CommandTransport{Command: t.command}).Connect(ctx)
	if err != nil {
		return nil, err
	}
	if err := procutil.RegisterCommandProcessGroup(t.command); err != nil {
		return nil, errors.Join(
			fmt.Errorf("mcp: register stdio server process group: %w", err),
			stopMCPStdioGroup(t.command),
			connection.Close(),
		)
	}
	return connection, nil
}

// stopMCPStdioGroup stops every process that the server left behind. The SDK already gave the
// server itself time to end. A command that never started has no group.
func stopMCPStdioGroup(command *exec.Cmd) error {
	if err := procutil.KillCommandProcessGroupAndWait(command, mcpStdioGroupStopTimeout); err != nil {
		return fmt.Errorf("mcp: stop stdio server process group: %w", err)
	}
	return nil
}
