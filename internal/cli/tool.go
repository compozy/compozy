package cli

import (
	"os"
	"runtime/debug"
	"strings"

	mcppkg "github.com/compozy/compozy/internal/mcp"
	"github.com/compozy/compozy/internal/toolmeta"
	"github.com/compozy/compozy/internal/version"
	"github.com/spf13/cobra"
)

const (
	toolMCPKey  = "mcp"
	toolToolKey = "tool"
)

func newToolCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   toolToolKey,
		Short: "Inspect and invoke registry tools",
	}
	cmd.AddCommand(newToolListCommand(deps))
	cmd.AddCommand(newToolSearchCommand(deps))
	cmd.AddCommand(newToolInfoCommand(deps))
	cmd.AddCommand(newToolApproveCommand(deps))
	cmd.AddCommand(newToolApprovalsCommand(deps))
	cmd.AddCommand(newToolInvokeCommand(deps))
	cmd.AddCommand(newToolArtifactCommand(deps))
	cmd.AddCommand(newToolMCPCommand(deps))
	return cmd
}

func newToolMCPCommand(deps commandDeps) *cobra.Command {
	var sessionID string
	var bindNonce string
	var toolListThreshold int
	var catalog bool
	cmd := &cobra.Command{
		Use:    toolMCPKey,
		Short:  "Serve session-bound CompozyOS tools over MCP stdio",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			sessionID = strings.TrimSpace(sessionID)
			if sessionID == "" {
				return mcppkg.ErrHostedSessionRequired
			}
			bindNonce = strings.TrimSpace(bindNonce)
			if bindNonce == "" {
				return mcppkg.ErrHostedNonceRequired
			}
			runtime, err := loadClientRuntimeContext(deps)
			if err != nil {
				return err
			}
			if err := deps.ensureHome(runtime.HomePaths); err != nil {
				return wrapCLIError("cli: ensure CompozyOS home", err)
			}
			client, err := newClientForTarget(deps, runtime.Target)
			if err != nil {
				return err
			}
			hostedClient, ok := client.(mcppkg.HostedProxyClient)
			if !ok {
				return cliErrorf("cli: daemon client does not support hosted MCP")
			}
			return mcppkg.RunHostedProxy(cmd.Context(), hostedClient, mcppkg.HostedProxyOptions{
				SessionID:         sessionID,
				Nonce:             bindNonce,
				Stdin:             os.Stdin,
				Stdout:            os.Stdout,
				Stderr:            os.Stderr,
				Version:           version.Current().Version,
				ToolListThreshold: toolListThreshold,
				Catalog:           catalog,
				// One bridge runs for each session, so its idle memory multiplies.
				TrimMemory: debug.FreeOSMemory,
			})
		},
	}
	cmd.Flags().StringVar(&sessionID, "session", "", "Session id to bind")
	cmd.Flags().StringVar(&bindNonce, "bind-nonce", "", "Hosted MCP bind nonce")
	flagName := strings.TrimPrefix(toolmeta.HostedToolListThresholdFlag, "--")
	cmd.Flags().IntVar(&toolListThreshold, flagName, 0, "MCP tools listed per server before deferral")
	catalogFlagName := strings.TrimPrefix(toolmeta.HostedCatalogFlag, "--")
	cmd.Flags().BoolVar(&catalog, catalogFlagName, false, "List core tools and route other calls by tool ID")
	return cmd
}
