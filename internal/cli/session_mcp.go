package cli

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/runtimemcp"
	"github.com/compozy/compozy/internal/session"
	"github.com/spf13/cobra"
)

func (c *daemonClient) GetSessionMCP(ctx context.Context, id string) (contract.SessionMCPResponse, error) {
	path, err := c.sessionScopedPath(ctx, id, "/mcp")
	if err != nil {
		return contract.SessionMCPResponse{}, err
	}
	var result contract.SessionMCPResponse
	err = c.doJSON(ctx, http.MethodGet, path, nil, nil, &result)
	return result, err
}

type sessionMCPClient interface {
	GetSessionMCP(context.Context, string) (contract.SessionMCPResponse, error)
}

func newSessionMCPCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use: "mcp <id>", Short: "Show MCP servers available to a session",
		Example: "  compozy session mcp sess_1234\n  compozy session mcp sess_1234 -o json",
		Args:    exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			reader, ok := client.(sessionMCPClient)
			if !ok {
				return cliErrorf("session MCP client unavailable")
			}
			result, err := reader.GetSessionMCP(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, sessionMCPBundle(result))
		},
	}
	cmd.AddCommand(newSessionMCPCheckCommand(deps))
	return cmd
}

func sessionMCPBundle(result contract.SessionMCPResponse) outputBundle {
	return outputBundle{jsonValue: result,
		json:  func(cmd *cobra.Command) error { return writeJSONWithoutWorkspaceResolution(cmd, result) },
		jsonl: func(cmd *cobra.Command) error { return writeJSONLineWithoutWorkspaceResolution(cmd, result) },
		toon: func() (string, error) {
			rows := make([][]string, 0, len(result.CompozyServers)+len(result.RuntimeServers.Servers))
			for _, server := range result.CompozyServers {
				rows = append(rows, []string{"compozy", server.Name, server.State, server.Reason})
			}
			for _, server := range result.RuntimeServers.Servers {
				rows = append(rows, []string{result.Runtime, server.Name, server.State, ""})
			}
			return renderToonArray(
				"mcp_servers",
				[]string{loopRuntimeKey, automationNameKey, appTokenStateFlag, loopReasonKey},
				rows,
			), nil
		},
		human: func() (string, error) {
			var out strings.Builder
			runtimeName := result.Runtime
			for _, descriptor := range runtimemcp.Descriptors() {
				if descriptor.Runtime == result.Runtime {
					runtimeName = descriptor.DisplayName
					break
				}
			}
			fmt.Fprintf(
				&out,
				humanLabel("SESSION %s · %s · %s\nCOMPOZYOS SERVERS\n"),
				result.SessionID,
				result.Runtime,
				humanQuantity(int64(result.Usable), "1 usable", "%s usable"),
			)
			for _, server := range result.CompozyServers {
				fmt.Fprintf(
					&out,
					"  %-24s %-28s %s\n",
					server.Name,
					sessionMCPStateLabel(server.State),
					humanQuantity(int64(server.CallableCount), "1 tool", "%s tools"),
				)
				if server.Reason != "" {
					fmt.Fprintf(&out, "    %s\n", sessionMCPReason(&server))
				}
			}
			fmt.Fprintf(&out, humanLabel("RUNTIME SERVERS (%s)\n"), runtimeName)
			for _, server := range result.RuntimeServers.Servers {
				label := sessionMCPStateLabel(server.State)
				switch server.State {
				case "loaded_by_runtime":
					label = fmt.Sprintf(humanLabel("Loaded by %s"), runtimeName)
				case "off_in_runtime":
					label = fmt.Sprintf(humanLabel("Off in %s"), runtimeName)
				case "waiting_in_runtime":
					label = fmt.Sprintf(humanLabel("Waiting for approval in %s"), runtimeName)
				}
				fmt.Fprintf(&out, "  %-24s %s\n", server.Name, label)
			}
			return out.String(), nil
		},
	}
}

// The provider can supply its own diagnostic. Only translate known daemon reasons.
func sessionMCPReason(server *session.MCPServerRow) string {
	if server.State == "needs_sign_in" && server.Reason == "Sign in to "+server.Name+" in CompozyOS" {
		return fmt.Sprintf(humanLabel("Sign in to %s in CompozyOS"), server.Name)
	}
	if server.FailureClass == "" {
		switch server.Reason {
		case "Turned off in CompozyOS", "Project server waiting for approval", "Limited by the parent session",
			"No callable tools available":
			return humanLabel(server.Reason)
		}
	}
	return server.Reason
}

func sessionMCPStateLabel(state string) string {
	switch state {
	case "ready":
		return humanLabel("Ready")
	case "applies_next_message":
		return humanLabel("Applies on your next message")
	case "needs_sign_in":
		return humanLabel("Needs sign-in")
	case "waiting_approval":
		return humanLabel("Waiting for approval")
	case string(bootstrapPhaseFailed):
		return humanLabel("Couldn't connect")
	case "not_available":
		return humanLabel("Not available in this session")
	case mcpOffState:
		return humanLabel("Off")
	case "loaded_by_runtime":
		return humanLabel("Loaded by runtime")
	case "off_in_compozy_sessions":
		return humanLabel("Off in CompozyOS sessions")
	case "off_in_runtime":
		return humanLabel("Off in the runtime")
	case "waiting_in_runtime":
		return humanLabel("Waiting for approval in the runtime")
	default:
		return state
	}
}
