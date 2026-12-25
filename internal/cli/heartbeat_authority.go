package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/spf13/cobra"
)

type heartbeatAuthorityClient interface {
	HeartbeatAuthority(context.Context, string, AgentQuery) (contract.HeartbeatAuthorityPayload, error)
	MutateHeartbeatAuthority(context.Context, string, AgentQuery, string, bool) error
}

func (c *daemonClient) HeartbeatAuthority(
	ctx context.Context,
	name string,
	q AgentQuery,
) (contract.HeartbeatAuthorityPayload, error) {
	var result contract.HeartbeatAuthorityPayload
	err := c.doJSON(
		ctx,
		http.MethodGet,
		"/api/agents/"+url.PathEscape(name)+"/heartbeat/authority",
		agentValues(q),
		nil,
		&result,
	)
	return result, err
}

func (c *daemonClient) MutateHeartbeatAuthority(
	ctx context.Context,
	name string,
	q AgentQuery,
	hash string,
	revoke bool,
) error {
	method := http.MethodPost
	if revoke {
		method = http.MethodDelete
	}
	return c.doJSON(
		ctx,
		method,
		"/api/agents/"+url.PathEscape(name)+"/heartbeat/authority/approve",
		agentValues(q),
		contract.HeartbeatScriptApprovalRequest{SHA256: hash},
		nil,
	)
}

func confirmHeartbeatAuthority(
	cmd *cobra.Command,
	authority contract.HeartbeatAuthorityPayload,
	yes bool,
) (bool, error) {
	block, err := json.MarshalIndent(authority, "", "  ")
	if err != nil {
		return false, err
	}
	fmt.Fprintln(cmd.ErrOrStderr(), string(block))
	if yes {
		return true, nil
	}
	prompt := commandLabel(cmd, "Approve these check-in permissions? [y/N] ")
	if localizedCommand(cmd) && cmd.Name() == authorityRevokeAction {
		prompt = humanLabel("Revoke these check-in permissions? [y/N] ")
	}
	fmt.Fprint(cmd.ErrOrStderr(), prompt)
	answer, err := readPromptAnswer(cmd.Context(), cmd.InOrStdin(), cmd.ErrOrStderr())
	if err != nil {
		return false, err
	}
	return heartbeatApprovalAnswer(cmd, answer), nil
}
func newAgentHeartbeatAuthorityCommand(deps commandDeps) *cobra.Command {
	parent := &cobra.Command{Use: "authority", Short: "Review and approve check-in authority"}
	for _, action := range []string{configShowKey, loopApproveKey, authorityRevokeAction} {
		var yes bool
		var hash string
		cmd := &cobra.Command{
			Use:   action + " <agent>",
			Short: action + " check-in authority",
			Args:  exactOneNonBlankArg(),
			RunE: func(cmd *cobra.Command, args []string) error {
				if action != configShowKey && agentIdentityEnvironmentPresent(deps) {
					return heartbeatFailure(
						"heartbeat_authority_operator_only",
						"only the operator can approve or revoke check-in authority",
					)
				}
				client, err := clientFromDeps(deps)
				if err != nil {
					return err
				}
				authorityClient, ok := client.(heartbeatAuthorityClient)
				if !ok {
					return cliErrorf("check-in authority client unavailable")
				}
				query, err := agentQueryFromCommand(cmd, deps, client)
				if err != nil {
					return err
				}
				authority, err := authorityClient.HeartbeatAuthority(cmd.Context(), args[0], query)
				if err != nil {
					return err
				}
				if action == configShowKey {
					return writeCommandOutput(cmd, outputBundle{jsonValue: authority, human: func() (string, error) {
						data, err := json.MarshalIndent(authority, "", "  ")
						return string(data) + "\n", err
					}})
				}
				if hash != "" && hash != authority.Digest {
					return heartbeatFailure(
						"heartbeat_authority_changed",
						"check-in authority changed; review the current block",
					)
				}
				if action == loopApproveKey && yes && hash == "" {
					return cliErrorf("--yes requires --sha256 for authority approval")
				}
				confirmed, err := confirmHeartbeatAuthority(cmd, authority, yes)
				if err != nil {
					return err
				}
				if !confirmed {
					return nil
				}
				return authorityClient.MutateHeartbeatAuthority(
					cmd.Context(),
					args[0],
					query,
					authority.Digest,
					action == authorityRevokeAction,
				)
			},
		}
		cmd.Flags().BoolVar(&yes, "yes", false, "Confirm the operation")
		cmd.Flags().StringVar(&hash, "sha256", "", "Expected authority digest")
		addWorkspaceFlag(cmd)
		parent.AddCommand(cmd)
	}
	return parent
}

func reviewHeartbeatWriteAuthority(
	cmd *cobra.Command,
	deps commandDeps,
	body string,
	agent string, query AgentQuery,
	approve, yes bool,
) (string, error) {
	// The server validates configured caps; local parsing only prepares the review block.
	parsed, err := heartbeat.Parse(
		cmd.Context(),
		heartbeat.ParseRequest{
			Content:       []byte(body),
			Config:        compozyconfig.DefaultHeartbeatConfig(),
			CheckInLimits: &heartbeat.CheckInLimits{MaxToolCalls: 100, MaxWriteCalls: 50},
		},
	)
	if err != nil {
		return "", nil
	}
	client, err := clientFromDeps(deps)
	if err != nil {
		return "", err
	}
	authorityClient, ok := client.(heartbeatAuthorityClient)
	if !ok {
		return "", cliErrorf("check-in authority client unavailable")
	}
	current, err := authorityClient.HeartbeatAuthority(cmd.Context(), agent, query)
	if err != nil {
		return "", err
	}
	hash, err := heartbeat.AuthorityDigest(
		parsed.Frontmatter.CheckIns,
		heartbeat.AuthorityActions(parsed.Frontmatter.Actions), current.ReadOnlyTools,
	)
	if err != nil || hash == "" || !approve && yes {
		return "", err
	}
	if hash == current.Digest && current.Status == "approved" {
		return "", nil
	}
	if agentIdentityEnvironmentPresent(deps) {
		if approve {
			return "", heartbeatFailure(
				"heartbeat_authority_operator_only",
				"only the operator can approve check-in authority",
			)
		}
		return "", nil
	}
	confirmed, err := confirmHeartbeatAuthority(
		cmd,
		contract.HeartbeatAuthorityPayload{
			ReadOnlyTools: current.ReadOnlyTools,
			Digest:        hash,
			Status:        "unapproved",
			CheckIns:      parsed.Frontmatter.CheckIns,
			Actions:       parsed.Frontmatter.Actions,
		},
		yes && approve,
	)
	if err != nil || !confirmed {
		return "", err
	}
	return hash, nil
}

const (
	authorityRevokeAction = "revoke"
)
