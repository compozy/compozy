package session

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/runtimemcp"
	shellquote "github.com/kballard/go-shellquote"
)

// RuntimeMCPInventory supplies native launch inputs for the session execution context.
type RuntimeMCPInventory interface {
	List(context.Context, runtimemcp.Request) (runtimemcp.Inventory, error)
}

const (
	runtimeMCPCopilot  = "copilot"
	runtimeMCPQwenCode = "qwen-code"
	runtimeMCPOff      = "off"
)

// WithRuntimeMCPInventory shares the daemon inventory cache with session admission.
func WithRuntimeMCPInventory(inventory RuntimeMCPInventory) Option {
	return func(m *Manager) { m.runtimeMCPInventory = inventory }
}

// WithRuntimeMCPReader supplies a standalone reader with the installation's digest key.
// Daemon managers use WithRuntimeMCPInventory to share their cached inventory instead.
func WithRuntimeMCPReader(reader runtimemcp.Reader) Option {
	return WithRuntimeMCPInventory(runtimeMCPReaderInventory{reader: reader})
}

type runtimeMCPReaderInventory struct{ reader runtimemcp.Reader }

func (i runtimeMCPReaderInventory) List(ctx context.Context, request runtimemcp.Request) (runtimemcp.Inventory, error) {
	inventory, _, err := i.reader.List(ctx, request)
	return inventory, err
}

func runtimeMCPDescriptor(agent compozyconfig.ResolvedAgent) (runtimemcp.Descriptor, bool) {
	runtimeID := cmp.Or(agent.RuntimeProvider, agent.Provider)
	if agent.Harness == compozyconfig.ProviderHarnessPiACP {
		runtimeID = "pi"
	}
	if runtimeID == "qwen" {
		runtimeID = runtimeMCPQwenCode
	}
	for _, descriptor := range runtimemcp.Descriptors() {
		if descriptor.Runtime == runtimeID {
			return descriptor, true
		}
	}
	return runtimemcp.Descriptor{}, false
}

func runtimeMCPNeedsDigest(descriptor runtimemcp.Descriptor, mode string) bool {
	return !descriptor.NativeHotReload || mode == runtimeMCPOff &&
		(descriptor.Runtime == runtimeMCPCopilot || descriptor.Runtime == runtimeMCPQwenCode)
}

func (m *Manager) readRuntimeMCP(ctx context.Context, request runtimemcp.Request) (runtimemcp.Snapshot, error) {
	descriptors := runtimemcp.Descriptors()
	index := slices.IndexFunc(descriptors, func(descriptor runtimemcp.Descriptor) bool {
		return descriptor.Runtime == request.Runtime
	})
	if index < 0 {
		// Session providers are extensible; only known runtimes have native inventory.
		// In particular, an empty session provider must not request every runtime.
		return runtimemcp.Snapshot{
			Runtime: request.Runtime, DisplayName: request.Runtime, ReadState: "ok",
			Servers: []runtimemcp.Server{},
		}, nil
	}
	descriptor := descriptors[index]
	if m.runtimeMCPInventory == nil {
		return runtimemcp.Snapshot{}, errors.New("session: runtime MCP inventory is not configured")
	}
	inventory, err := m.runtimeMCPInventory.List(ctx, request)
	if err != nil {
		return runtimemcp.Snapshot{}, err
	}
	for _, snapshot := range inventory.Runtimes {
		if snapshot.Runtime == request.Runtime {
			return snapshot, nil
		}
	}
	return runtimemcp.Snapshot{
		Runtime: request.Runtime, DisplayName: descriptor.DisplayName, ReadState: "ok",
		RuntimeMCP:       runtimemcp.RuntimeMode{CanDisable: descriptor.CanDisableRuntimeMCP},
		ActivationDigest: activationFingerprint("", request.Runtime, ""),
	}, nil
}

func (m *Manager) prepareRuntimeMCPStartup(
	ctx context.Context, spec *sessionStartSpec, runtime *sessionStartRuntime, opts acp.StartOpts,
) (acp.StartOpts, error) {
	runtime.activationMode = spec.workspace.Config.Providers[runtime.agent.Provider].EffectiveRuntimeMCP()
	runtime.activationDigest, runtime.activationRequest = "", nil
	descriptor, ok := runtimeMCPDescriptor(runtime.agent)
	if !ok {
		return opts, nil
	}
	env := slices.Clone(opts.Env)
	command, err := compozyconfig.ParseLaunchCommand(opts.Command)
	if err != nil {
		return opts, err
	}
	for _, assignment := range command.Environment {
		key, value, _ := strings.Cut(assignment, "=")
		env = setSessionStartEnvValue(env, key, value)
	}
	readContext, err := runtimemcp.ProviderContext(m.homePaths, runtime.agent.Provider,
		providerConfigFromResolvedAgent(runtime.agent), env, opts.Cwd, spec.worktreeRoot)
	if err != nil {
		return opts, fmt.Errorf("session: resolve runtime MCP context: %w", err)
	}
	if home := providerHomeIdentity(env); home != "" {
		readContext.Home = home
	}
	readContext.Env = runtimemcp.Environment(env)
	readContext.Profile, readContext.WorkspaceRoot = spec.profileID, spec.workspace.RootDir
	request := runtimemcp.Request{Context: readContext, Runtime: descriptor.Runtime}
	snapshot, err := m.readRuntimeMCP(ctx, request)
	if err != nil {
		return opts, fmt.Errorf("session: read runtime MCP inventory: %w", err)
	}
	runtime.activationRequest = &request
	if runtimeMCPNeedsDigest(descriptor, runtime.activationMode) {
		runtime.activationDigest = snapshot.ActivationDigest
	}
	if descriptor.Runtime == runtimeProviderClaude {
		opts.ManagedProviderMCP = !snapshot.RuntimeMCP.CanDisable
		if runtime.activationMode == runtimeMCPOff && !opts.ManagedProviderMCP {
			opts.IsolateProviderMCP = true
		}
		return opts, nil
	}
	if runtime.activationMode != runtimeMCPOff || !descriptor.CanDisableRuntimeMCP {
		return opts, nil
	}
	if snapshot.ReadState != "ok" {
		return opts, fmt.Errorf("session: cannot disable runtime MCP servers: %s", snapshot.ReadError)
	}
	args := []string{}
	if descriptor.Runtime == "copilot" {
		args = append(args, "--disable-builtin-mcps")
	}
	for _, server := range snapshot.Servers {
		args = append(args, "--disable-mcp-server", server.Name)
	}
	if len(args) > 0 {
		opts.Command += " " + shellquote.Join(args...)
	}
	return opts, nil
}

func (m *Manager) currentRuntimeMCPDigest(ctx context.Context, state activationState, mode string) string {
	return state.observedRuntimeMCPDigest(mode, func() (runtimemcp.Snapshot, error) {
		return m.readRuntimeMCP(ctx, *state.runtimeRequest)
	})
}

// observedRuntimeMCPDigest reads the inventory of the accepted request only when the runtime needs a digest.
// An inventory that cannot be read keeps the accepted digest.
func (a activationState) observedRuntimeMCPDigest(
	mode string, read func() (runtimemcp.Snapshot, error),
) string {
	if a.runtimeRequest == nil {
		return a.runtimeDigest
	}
	for _, descriptor := range runtimemcp.Descriptors() {
		if descriptor.Runtime != a.runtimeRequest.Runtime {
			continue
		}
		if !runtimeMCPNeedsDigest(descriptor, mode) {
			return ""
		}
		snapshot, err := read()
		if err == nil && snapshot.ReadState == "ok" {
			return snapshot.ActivationDigest
		}
	}
	return a.runtimeDigest
}
