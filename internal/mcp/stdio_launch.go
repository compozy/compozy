package mcp

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	"github.com/compozy/compozy/internal/procutil"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

// mcpStdioWaitDelay bounds Wait when a grandchild keeps the stderr pipe open.
const mcpStdioWaitDelay = 2 * time.Second

// mcpStdioSpec is the resolved, launch-ready identity of one stdio MCP server for one target.
type mcpStdioSpec struct {
	slot    string
	target  mcpauth.Target
	digest  string
	command string
	args    []string
	env     []string
	secrets []string
	// dir is the start folder. An empty value starts the server in its home, never in the daemon folder.
	dir        string
	homePolicy compozyconfig.MCPHomePolicy
}

type mcpStdioLaunch struct {
	command *exec.Cmd
	// cleanup stops the processes that the server left behind and removes its isolated home. Call it
	// after the session ended or the connection failed.
	cleanup func() error
}

func (e *CallExecutor) newMCPStdioLaunch(
	ctx context.Context, resolved *ResolvedServer,
) (mcpStdioLaunch, error) {
	spec, err := e.mcpStdioSpec(ctx, resolved)
	if err != nil {
		return mcpStdioLaunch{}, err
	}
	return newMCPStdioProcess(ctx, spec, mcpStdioLayout{}, nil)
}

func (e *CallExecutor) mcpStdioSpec(ctx context.Context, resolved *ResolvedServer) (mcpStdioSpec, error) {
	if err := e.prepareMCPDataDir(resolved.Server); err != nil {
		return mcpStdioSpec{}, err
	}
	return e.resolveMCPStdioSpec(ctx, resolved)
}

// resolveMCPStdioSpec resolves the launch identity without changing the filesystem.
func (e *CallExecutor) resolveMCPStdioSpec(ctx context.Context, resolved *ResolvedServer) (mcpStdioSpec, error) {
	server, target := resolved.Server, resolved.Target
	server.Args = trimStrings(server.Args)
	server, inputSecrets, err := server.RenderInputs(
		func(ref string) (string, error) { return e.resolveSecretRef(ctx, ref) },
	)
	if err != nil {
		return mcpStdioSpec{}, err
	}
	slot, err := target.Key()
	if err != nil {
		return mcpStdioSpec{}, fmt.Errorf("mcp: derive stdio target identity: %w", err)
	}
	env, secrets, err := e.mcpServerEnv(ctx, server)
	if err != nil {
		return mcpStdioSpec{}, err
	}
	dir, err := compozyconfig.ResolveMCPServerDir(server, resolved.ProjectDir)
	if err != nil {
		return mcpStdioSpec{}, stdioFolderError(server.Name, err)
	}
	spec := mcpStdioSpec{
		slot:    slot,
		target:  target.Normalize(),
		command: strings.TrimSpace(server.Command),
		args:    slices.Clone(server.Args),
		env:     env,
		secrets: append(secrets, inputSecrets...),
		dir:     dir, homePolicy: server.EffectiveHomePolicy(),
	}
	spec.digest = spec.identityDigest()
	return spec, nil
}

func (s mcpStdioSpec) identityDigest() string {
	hash := sha256.New()
	write := func(value string) {
		_, _ = fmt.Fprintf(hash, "%d:%s", len(value), value)
	}
	write(s.slot)
	write(s.command)
	write(s.dir)
	write(string(s.homePolicy))
	for _, arg := range s.args {
		write("arg=" + arg)
	}
	for _, value := range s.env {
		write("env=" + value)
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func stdioFolderError(server string, cause error) error {
	message := fmt.Sprintf("MCP server %q did not start: %s", server, cause)
	failure := toolspkg.NewToolError(
		toolspkg.ErrorCodeUnavailable, "", message,
		fmt.Errorf("%w: %w", toolspkg.ErrToolUnavailable, cause), toolspkg.ReasonMCPUnreachable,
	)
	failure.PublicMessage = message
	return failure
}

// newMCPStdioProcess prepares the child command and its home. It does not start the command.
func newMCPStdioProcess(
	ctx context.Context,
	spec mcpStdioSpec,
	layout mcpStdioLayout,
	stderr io.Writer,
) (mcpStdioLaunch, error) {
	home, err := layout.prepareHome(spec)
	if err != nil {
		return mcpStdioLaunch{}, err
	}
	command := mcpStdioCommandWithExactEnv(ctx, spec.command, withHomeEnv(spec.env, home.env), spec.args)
	command.Dir = cmp.Or(spec.dir, home.dir)
	command.WaitDelay = mcpStdioWaitDelay
	ownMCPStdioGroup(command)
	if stderr != nil {
		command.Stderr = stderr
	}
	cleanup := func() error {
		return errors.Join(stopMCPStdioGroup(command), home.cleanup())
	}
	return mcpStdioLaunch{command: command, cleanup: cleanup}, nil
}

func mcpStdioCommandWithExactEnv(ctx context.Context, command string, env []string, args []string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, command, args...)
	cmd.Env = append([]string(nil), env...)
	return cmd
}

func mcpServerEnv(env map[string]string) []string {
	return mcpServerEnvWith(env, os.LookupEnv)
}

// mcpServerEnvWith builds the child environment from lookup, so tests need no process environment.
func mcpServerEnvWith(env map[string]string, lookup func(string) (string, bool)) []string {
	merged := mcpStdioBaseEnv(lookup)
	maps.Copy(merged, procutil.ChildNetworkEnv(lookup, env))
	for key, value := range env {
		trimmedKey := strings.TrimSpace(key)
		if trimmedKey == "" {
			continue
		}
		merged[trimmedKey] = value
	}
	keys := slices.Sorted(maps.Keys(merged))
	values := make([]string, 0, len(keys))
	for _, key := range keys {
		if strings.TrimSpace(key) != "" {
			values = append(values, strings.TrimSpace(key)+"="+merged[key])
		}
	}
	return values
}

func mcpStdioBaseEnv(lookup func(string) (string, bool)) map[string]string {
	keys := []string{
		"PATH",
		"SystemRoot",
		"WINDIR",
		"COMSPEC",
		"PATHEXT",
	}
	base := make(map[string]string, len(keys))
	for _, key := range keys {
		if value, ok := lookup(key); ok {
			base[key] = value
		}
	}
	return base
}

// mcpServerEnv resolves the child environment and returns the resolved secret values for redaction.
func (e *CallExecutor) mcpServerEnv(
	ctx context.Context,
	server compozyconfig.MCPServer,
) ([]string, []string, error) {
	env := cloneStringMap(server.Env)
	var secrets []string
	if len(server.SecretEnv) > 0 {
		if env == nil {
			env = make(map[string]string, len(server.SecretEnv))
		}
		for key, ref := range server.SecretEnv {
			trimmedKey := strings.TrimSpace(key)
			if trimmedKey == "" {
				continue
			}
			value, err := e.resolveSecretRef(ctx, ref)
			if err != nil {
				return nil, nil, fmt.Errorf(
					"mcp: resolve secret_env %s for server %q: %w", trimmedKey, server.Name, err,
				)
			}
			env[trimmedKey] = value
			secrets = append(secrets, value)
		}
	}
	return mcpServerEnv(env), secrets, nil
}
