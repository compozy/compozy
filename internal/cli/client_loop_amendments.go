package cli

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
)

type loopBulkNodeClient interface {
	BulkRequeueLoopNodes(
		ctx context.Context,
		workspaceID string,
		runID string,
		request contract.LoopBulkNodeReasonRequest,
		credentials agentidentity.Credentials,
	) (contract.LoopBulkNodeResponse, error)
	BulkCancelLoopNodes(
		ctx context.Context,
		workspaceID string,
		runID string,
		request contract.LoopBulkNodeReasonRequest,
		credentials agentidentity.Credentials,
	) (contract.LoopBulkNodeResponse, error)
	BulkAmendLoopNodes(
		ctx context.Context,
		workspaceID string,
		runID string,
		request contract.LoopBulkNodeAmendRequest,
		credentials agentidentity.Credentials,
	) (contract.LoopBulkNodeResponse, error)
}

var _ loopBulkNodeClient = (*daemonClient)(nil)

func (c *daemonClient) AmendLoopNode(
	ctx context.Context,
	workspaceID string,
	runID string,
	nodeID string,
	request contract.LoopNodeAmendRequest,
	credentials agentidentity.Credentials,
) (contract.LoopNodeAmendResponse, error) {
	var response contract.LoopNodeAmendResponse
	path := loopRunPath(workspaceID, runID) + "/nodes/" + url.PathEscape(strings.TrimSpace(nodeID)) + "/amend"
	if err := c.doAgentJSON(ctx, http.MethodPost, path, nil, request, credentials, &response); err != nil {
		return contract.LoopNodeAmendResponse{}, err
	}
	return response, nil
}

func (c *daemonClient) BulkRequeueLoopNodes(
	ctx context.Context,
	workspaceID string,
	runID string,
	request contract.LoopBulkNodeReasonRequest,
	credentials agentidentity.Credentials,
) (contract.LoopBulkNodeResponse, error) {
	return c.bulkLoopNodeMutation(ctx, workspaceID, runID, loopRequeueKey, request, credentials)
}

func (c *daemonClient) BulkCancelLoopNodes(
	ctx context.Context,
	workspaceID string,
	runID string,
	request contract.LoopBulkNodeReasonRequest,
	credentials agentidentity.Credentials,
) (contract.LoopBulkNodeResponse, error) {
	return c.bulkLoopNodeMutation(ctx, workspaceID, runID, loopCancelKey, request, credentials)
}

func (c *daemonClient) BulkAmendLoopNodes(
	ctx context.Context,
	workspaceID string,
	runID string,
	request contract.LoopBulkNodeAmendRequest,
	credentials agentidentity.Credentials,
) (contract.LoopBulkNodeResponse, error) {
	return c.bulkLoopNodeMutation(ctx, workspaceID, runID, loopAmendKey, request, credentials)
}

func (c *daemonClient) bulkLoopNodeMutation(
	ctx context.Context,
	workspaceID string,
	runID string,
	action string,
	request any,
	credentials agentidentity.Credentials,
) (contract.LoopBulkNodeResponse, error) {
	var response contract.LoopBulkNodeResponse
	path := loopRunPath(workspaceID, runID) + "/nodes/" + strings.TrimSpace(action)
	if err := c.doAgentJSON(ctx, http.MethodPost, path, nil, request, credentials, &response); err != nil {
		return contract.LoopBulkNodeResponse{}, err
	}
	return response, nil
}
