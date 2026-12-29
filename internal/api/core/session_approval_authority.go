package core

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/session"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/gin-gonic/gin"
)

const (
	toolApprovalMintDenied = "An agent session cannot mint a tool approval. " +
		"Call the tool from the session, and CompozyOS asks the operator."
	toolApprovalResolveDenied = "An agent session cannot approve a pending tool call. The operator approves it."
	toolApprovalGrantAsk      = "This session needs the operator to change a remembered tool decision. " +
		"Call compozy__tool_approvals_set or compozy__tool_approvals_revoke, and CompozyOS asks the operator."
)

// approvalCaller is the agent session behind an approval request. A person is not an agent.
type approvalCaller struct {
	agent   bool
	session agentidentity.SessionSnapshot
}

// resolveApprovalCaller finds the session that sends an approval request. The identity headers name it, or
// the shell marker when a command runs in the shell of a session. The marker is not an identity, so callers
// use the result only to refuse or narrow a request.
func (h *BaseHandlers) resolveApprovalCaller(c *gin.Context, action string) (approvalCaller, bool) {
	if session.ActingRemoteCaller(c.Request.Context()) != nil {
		return approvalCaller{agent: true}, true
	}
	if hasAgentCallerIdentityCredentials(agentCallerCredentialsFromRequest(c)) {
		caller, ok := h.requireAgentCaller(c, action)
		if !ok {
			return approvalCaller{agent: true}, false
		}
		return approvalCaller{agent: true, session: *caller.Session}, true
	}
	marker := strings.TrimSpace(c.GetHeader(agentidentity.HeaderShellSession))
	if marker == "" {
		return approvalCaller{}, true
	}
	if _, remote := remotehost.PrincipalFromContext(c.Request.Context()); remote {
		// The marker names a session of the other computer, which this daemon cannot look up.
		return approvalCaller{agent: true}, true
	}
	if h.Sessions == nil {
		h.respondError(c, StatusForAgentIdentityError(errAgentIdentityUnavailable), errAgentIdentityUnavailable)
		return approvalCaller{}, false
	}
	snapshot, err := agentidentity.ResolveShell(c.Request.Context(), h.agentSessionLookup, marker)
	if err != nil {
		h.respondError(c, StatusForAgentIdentityError(err), err)
		return approvalCaller{}, false
	}
	return approvalCaller{agent: true, session: snapshot}, true
}

// RequireSessionApprovalAuthority resolves the calling agent before applying session policy.
func (h *BaseHandlers) RequireSessionApprovalAuthority(c *gin.Context, target string) bool {
	caller, ok := h.resolveApprovalCaller(c, "session.approve")
	if !ok {
		return false
	}
	if remote := session.ActingRemoteCaller(c.Request.Context()); remote != nil {
		caller.session.ID = remote.SenderKey()
	} else if caller.session.ID == "" {
		return true
	}
	ctx := session.WithActingSession(c.Request.Context(), caller.session.ID)
	if err := session.AuthorizeSessionApproval(
		ctx,
		caller.session.ID,
		target,
		h.Sessions.Status,
		h.WorkspaceAccess,
	); err != nil {
		c.JSON(http.StatusForbidden, contract.ErrorPayload{
			Error: err.Error(), Code: "session_approve_outside_lineage",
		})
		return false
	}
	c.Request = c.Request.WithContext(ctx)
	return true
}

// requireToolApprovalGrantAuthority keeps remembered decisions under operator control. The native tools ask
// the operator below approve-all, so a request from the shell of such a session must use them.
func (h *BaseHandlers) requireToolApprovalGrantAuthority(c *gin.Context) bool {
	caller, ok := h.resolveApprovalCaller(c, "tool.approvals")
	if !ok || !caller.agent {
		return ok
	}
	if caller.session.ID != "" {
		if err := session.AuthorizeToolApprovalGrantMutation(
			c.Request.Context(),
			caller.session.ID,
			h.Sessions.Status,
		); err != nil {
			c.JSON(http.StatusForbidden, contract.ErrorPayload{
				Error: err.Error(), Code: "tool_approval_grants_denied",
			})
			return false
		}
	}
	if caller.session.EffectivePermissions != string(toolspkg.PermissionModeApproveAll) {
		respondApprovalSelfDenied(c, toolApprovalGrantAsk)
		return false
	}
	return true
}

// requireToolApprovalOperator keeps single-use approval tokens for the operator.
func (h *BaseHandlers) requireToolApprovalOperator(c *gin.Context, id toolspkg.ToolID) bool {
	caller, ok := h.resolveApprovalCaller(c, "tool.approve")
	if !ok || !caller.agent {
		return ok
	}
	refusal := toolspkg.NewToolError(
		toolspkg.ErrorCodeDenied, id, toolApprovalMintDenied,
		fmt.Errorf("%w: %s", toolspkg.ErrToolDenied, toolspkg.ReasonApprovalSelfDenied),
		toolspkg.ReasonApprovalSelfDenied, toolspkg.ReasonPolicyDenied,
	)
	refusal.PublicMessage = toolApprovalMintDenied
	h.respondToolError(c, refusal)
	return false
}

// requirePendingApprovalOperator keeps the approval of a pending tool call for the operator.
func (h *BaseHandlers) requirePendingApprovalOperator(c *gin.Context) bool {
	caller, ok := h.resolveApprovalCaller(c, "tool.approvals.resolve")
	if !ok || !caller.agent {
		return ok
	}
	respondApprovalSelfDenied(c, toolApprovalResolveDenied)
	return false
}

func respondApprovalSelfDenied(c *gin.Context, message string) {
	c.JSON(http.StatusForbidden, contract.ErrorPayload{
		Error: message, Code: string(toolspkg.ReasonApprovalSelfDenied),
	})
}
