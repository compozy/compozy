package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/spf13/cobra"
)

type sessionSideLifecycleClient interface {
	PromoteSessionSide(context.Context, string, string) (contract.PromoteSessionSideResponse, error)
	DeleteSessionSide(context.Context, string, string) (contract.DeleteSideFamilyResponse, error)
}

func newSessionSideLifecycleCommand(deps commandDeps, verb string) *cobra.Command {
	var workspace string
	short := "Promote a side chat to an independent session"
	if verb == "delete" {
		short = "Permanently delete a side chat, its predecessors and their delegated subagents"
	}
	cmd := &cobra.Command{Use: verb + " <side-session-id>", Short: short, Args: exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			sides, ok := client.(sessionSideLifecycleClient)
			if !ok {
				return errors.New(commandLabel(cmd, "cli: side chat operations are unavailable"))
			}
			id := strings.TrimSpace(args[0])
			if verb == "promote" {
				response, err := sides.PromoteSessionSide(cmd.Context(), workspace, id)
				if err != nil {
					return err
				}
				return writeCommandOutput(cmd, outputBundle{jsonValue: response,
					human: func() (string, error) { return fmt.Sprintf(humanLabel("Promoted side chat %s."), id), nil },
					toon: func() (string, error) {
						return renderToonArray(
							"sessions",
							[]string{"id", "former_parent_session_id"},
							[][]string{{id, response.FormerParentSessionID}},
						), nil
					}})
			}
			result, err := sides.DeleteSessionSide(cmd.Context(), workspace, id)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, outputBundle{jsonValue: result,
				human: func() (string, error) {
					return fmt.Sprintf(humanLabel("Deleted side chat %s."), result.DeletedSessionID), nil
				},
				toon: func() (string, error) {
					return renderToonArray("deleted", []string{"id"}, [][]string{{result.DeletedSessionID}}), nil
				}})
		}}
	cmd.Flags().StringVar(&workspace, "workspace", "", "Workspace ID or name")
	return cmd
}

func (c *daemonClient) PromoteSessionSide(
	ctx context.Context,
	workspace, id string,
) (contract.PromoteSessionSideResponse, error) {
	var result contract.PromoteSessionSideResponse
	path, err := c.sessionPathInWorkspace(ctx, workspace, id, "/promote")
	if err != nil {
		return result, wrapCLIError("cli: resolve side promotion route", err)
	}
	if err := c.doJSON(ctx, http.MethodPost, path, nil, nil, &result); err != nil {
		return result, wrapCLIError("cli: promote side chat", err)
	}
	return result, nil
}

func (c *daemonClient) DeleteSessionSide(
	ctx context.Context,
	workspace, id string,
) (contract.DeleteSideFamilyResponse, error) {
	var result contract.DeleteSideFamilyResponse
	record, err := c.GetSessionForRouting(ctx, id)
	if err != nil {
		return result, wrapCLIError("cli: resolve side chat for deletion", err)
	}
	if record.Lineage == nil || record.Lineage.Kind != store.LineageKindSide ||
		strings.TrimSpace(record.Lineage.ParentSessionID) == "" {
		return result, &daemonAPIError{statusCode: http.StatusConflict, payload: contract.ErrorPayload{
			Code: "session_not_side", Error: "This side chat was already promoted or is not a side chat."}}
	}
	if workspace == "" {
		workspace = record.WorkspaceID
	}
	if workspace == "" {
		workspace = workspaceaccess.UserSelector
	}
	path, err := c.sessionPathInWorkspace(ctx, workspace, record.Lineage.ParentSessionID, "/sides")
	if err != nil {
		return result, wrapCLIError("cli: resolve side deletion route", err)
	}
	sides, err := c.listSessionSidesAt(ctx, path, true)
	if err != nil {
		return result, err
	}
	var revision string
	for i := range sides.Sides {
		if sides.Sides[i].ID == id {
			revision = sides.Sides[i].DeleteFamilyRevision
			break
		}
	}
	if strings.TrimSpace(revision) == "" {
		return result, &daemonAPIError{statusCode: http.StatusConflict, payload: contract.ErrorPayload{
			Code: "session_side_family_changed", Error: "Read the side chat list again before deletion."}}
	}
	query := url.Values{"expected_family_revision": {revision}}
	if err := c.doJSON(ctx, http.MethodDelete, path+"/"+url.PathEscape(id), query, nil, &result); err != nil {
		return result, wrapCLIError("cli: delete side chat", err)
	}
	return result, nil
}

func renderSessionExecutionError(err error) (string, bool) {
	if !usePortuguese() {
		return "", false
	}
	api, ok := errors.AsType[*daemonAPIError](err)
	if !ok || api.Error() != err.Error() {
		return "", false
	}
	switch api.payload.Code {
	case "session_not_side", "session_side_family_changed":
		if message, found := portugueseOutput()[api.payload.Error]; found {
			return humanLabel(humanErrorPrefix) + message, true
		}
	}
	return "", false
}

type sideDeleteAPIError struct {
	payload contract.DeleteSideFamilyPartialErrorPayload
}

func (e *sideDeleteAPIError) Error() string    { return e.payload.Message }
func (e *sideDeleteAPIError) cliExitCode() int { return 1 }

func parseSideDeleteAPIError(statusCode int, _ string, body []byte) (bool, error) {
	if statusCode != http.StatusInternalServerError {
		return false, nil
	}
	var payload contract.DeleteSideFamilyPartialErrorPayload
	if err := json.Unmarshal(body, &payload); err != nil || payload.Code != "session_delete_partial" {
		return false, nil
	}
	return true, &sideDeleteAPIError{payload: payload}
}
