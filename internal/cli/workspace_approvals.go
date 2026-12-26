package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

const (
	declarationPath         = "/api/settings/project-declarations"
	declarationOperatorOnly = "project_declaration_operator_only"
	declarationMissing      = "project_declaration_not_found"
	declarationAllow        = "allow"
)

type projectApprovalsClient interface {
	ListProjectDeclarations(context.Context, string, string) (contract.ProjectDeclarationsResponse, error)
	ChangeProjectApproval(
		context.Context,
		string,
		contract.ProjectDeclarationApprovalRequest,
		bool,
	) (contract.ProjectDeclarationResponse, error)
}

var _ projectApprovalsClient = (*daemonClient)(nil)

func (c *daemonClient) ListProjectDeclarations(
	ctx context.Context,
	workspace, profile string,
) (contract.ProjectDeclarationsResponse, error) {
	var result contract.ProjectDeclarationsResponse
	query := url.Values{cliWorkspaceIDKey: {workspace}, profileFlagName: {profile}}
	err := c.doJSON(ctx, http.MethodGet, declarationPath, query, nil, &result)
	return result, err
}

func (c *daemonClient) ChangeProjectApproval(
	ctx context.Context,
	id string,
	body contract.ProjectDeclarationApprovalRequest,
	revoke bool,
) (contract.ProjectDeclarationResponse, error) {
	var result contract.ProjectDeclarationResponse
	path := declarationPath + "/" + url.PathEscape(id) + "/approval"
	if revoke {
		query := url.Values{cliWorkspaceIDKey: {body.WorkspaceID}, profileFlagName: {body.Profile}}
		err := c.doJSON(ctx, http.MethodDelete, path, query, nil, &result)
		return result, err
	}
	err := c.doJSON(ctx, http.MethodPut, path, nil, body, &result)
	return result, err
}

func newWorkspaceApprovalsCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{Use: "approvals", Short: "Review project declarations"}
	cmd.AddCommand(
		newProjectApprovalCommand(deps, workspaceListKey, "List project declarations and approval states"),
		newProjectApprovalCommand(deps, declarationAllow, "Allow a project declaration"),
		newProjectApprovalCommand(deps, "revoke", "Revoke approval for a project declaration"),
	)
	return cmd
}

func newProjectApprovalCommand(deps commandDeps, verb, short string) *cobra.Command {
	var workspace, digest string
	cmd := &cobra.Command{Use: verb, Short: short, Args: cobra.NoArgs}
	if verb != workspaceListKey {
		cmd.Use += " <id>"
		cmd.Args = exactOneNonBlankArg()
	}
	cmd.Flags().StringVar(&workspace, workspaceSkillSource, "", "Project workspace (ID, name, or path)")
	if verb == declarationAllow {
		cmd.Flags().StringVar(&digest, "digest", "", "Approve only this definition digest")
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if verb != workspaceListKey && agentIdentityEnvironmentPresent(deps) {
			return &daemonAPIError{
				payload: contract.ErrorPayload{
					Code:  declarationOperatorOnly,
					Error: "Only the operator can change project approvals.",
				},
			}
		}
		client, err := clientFromDeps(deps)
		if err != nil {
			return err
		}
		approvals, ok := client.(projectApprovalsClient)
		if !ok {
			return cliErrorf("cli: project approvals are unavailable")
		}
		resolved, err := resolveCommandWorkspace(
			cmd.Context(),
			cmd,
			deps,
			client,
			workspaceResolutionRequest{FlagRef: workspace},
		)
		if err != nil {
			return err
		}
		if resolved.ID == "" {
			return cliErrorf("cli: --workspace is required")
		}
		profiles, _, err := profileResolutionClientFromDeps(deps)
		if err != nil {
			return err
		}
		lens, err := resolveCommandProfile(cmd.Context(), cmd, deps, profiles, client)
		if err != nil {
			return err
		}
		body := contract.ProjectDeclarationApprovalRequest{
			WorkspaceID: resolved.ID,
			Profile:     lens.Profile.Name,
			Digest:      digest,
		}
		return runProjectApproval(cmd, approvals, verb, args, body)
	}
	return cmd
}

func runProjectApproval(
	cmd *cobra.Command,
	client projectApprovalsClient,
	verb string,
	args []string,
	body contract.ProjectDeclarationApprovalRequest,
) error {
	if verb == workspaceListKey || verb == declarationAllow && body.Digest == "" {
		result, err := client.ListProjectDeclarations(cmd.Context(), body.WorkspaceID, body.Profile)
		if err != nil {
			return err
		}
		if verb == workspaceListKey {
			return writeProjectDeclarations(cmd, result, result.Declarations)
		}
		for _, item := range result.Declarations {
			if item.ID == args[0] {
				if _, err := fmt.Fprintf(
					cmd.ErrOrStderr(),
					"%q · %q · %s\n",
					item.Name,
					item.Source,
					declarationDetails(item),
				); err != nil {
					return err
				}
				body.Digest = item.Digest
				break
			}
		}
		if body.Digest == "" {
			return &daemonAPIError{
				payload: contract.ErrorPayload{Code: declarationMissing, Error: "Project declaration not found."},
			}
		}
	}
	result, err := client.ChangeProjectApproval(cmd.Context(), args[0], body, verb == "revoke")
	if err != nil {
		return err
	}
	return writeProjectDeclarations(cmd, result, []contract.ProjectDeclarationPayload{result.Declaration})
}

func declarationDetails(item contract.ProjectDeclarationPayload) string {
	fields := make([]string, len(item.Details))
	for i, detail := range item.Details {
		fields[i] = fmt.Sprintf("%s=%q", detail.Field, detail.Value)
	}
	return strings.Join(fields, ", ")
}

func writeProjectDeclarations(cmd *cobra.Command, result any, items []contract.ProjectDeclarationPayload) error {
	row := func(item contract.ProjectDeclarationPayload) []string {
		return []string{
			item.ID,
			item.Kind,
			item.Name,
			item.Source,
			item.State,
			strconv.FormatBool(item.Active),
			declarationDetails(item),
		}
	}
	human := func(item contract.ProjectDeclarationPayload) []string {
		fields := row(item)
		fields[1] = OutputHuman.domainLabel("declaration.", item.Kind)
		fields[4] = OutputHuman.domainLabel("declaration.", item.State)
		fields[5] = humanLabel("no")
		if item.Active {
			fields[5] = humanLabel("yes")
		}
		return fields
	}
	return writeCommandOutput(cmd, listBundle(
		result,
		items,
		"Project declarations",
		[]string{
			"ID",
			cliKindValue,
			cliNameValue,
			workspaceSourceValue,
			cliOutputStateValue,
			authoredContextActiveValue,
			"Details",
		},
		"declarations",
		[]string{"id", cliKindKey, cliNameKey, workspaceSourceKey, cliOutputStateKey, cliActiveKey, "details"},
		human,
		row,
	))
}

func renderProjectApprovalError(err error) (string, bool) {
	failure, ok := errors.AsType[*daemonAPIError](err)
	if !ok {
		return "", false
	}
	var message string
	switch failure.payload.Code {
	case declarationOperatorOnly:
		message = "Only the operator can change project approvals."
	case declarationMissing:
		message = "Project declaration not found."
	case "project_declaration_changed":
		message = "The declaration changed. Review it again."
	default:
		return "", false
	}
	return humanLabel(humanErrorPrefix) + humanLabel(message), true
}
