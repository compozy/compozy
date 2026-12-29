package core

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
)

type replyVerifier interface {
	VerifyReplyRequest(context.Context, remotehost.Principal, remotehost.CallerRequest) (string, error)
}

func RegisterRemoteReplyRoutes(routes gin.IRouter, h *BaseHandlers) {
	routes.POST("/poll", h.pollRemoteReplies)
	routes.POST("/find", h.findRemoteReply)
	routes.POST("/ack", h.ackRemoteReply)
}

func invalidReplyRequest(c *gin.Context) {
	RespondRemoteError(
		c,
		&remotehost.Failure{
			Status:  http.StatusBadRequest,
			Code:    "invalid_remote_request",
			Message: "The remote reply request is invalid.",
		},
	)
}

func (h *BaseHandlers) replyRequest(c *gin.Context, tool string, input any) (session.RemoteReplyTarget, string) {
	ctx := c.Request.Context()
	principal, remote := remotehost.PrincipalFromContext(ctx)
	if _, app := AppTokenFromContext(ctx); app || !remote {
		RespondRemoteError(c, remotehost.ErrCallerInvalid)
		return nil, ""
	}
	verifier, ok := h.Remote.(replyVerifier)
	sessions, available := h.Sessions.(interface {
		ReplyWatches() session.ReplyWatchService
	})
	if !ok || !available {
		RespondRemoteError(c, remotehost.ErrCallerUnavailable)
		return nil, ""
	}
	target, ok := sessions.ReplyWatches().(session.RemoteReplyTarget)
	if !ok {
		RespondRemoteError(c, remotehost.ErrCallerUnavailable)
		return nil, ""
	}
	var body struct {
		Request jsontext.Value `json:"request"`
		Proof   string         `json:"computer_proof,omitempty"`
	}
	if err := json.UnmarshalRead(c.Request.Body, &body, json.RejectUnknownMembers(true)); err != nil {
		invalidReplyRequest(c)
		return nil, ""
	}
	if err := json.Unmarshal(body.Request, input, json.RejectUnknownMembers(true)); err != nil {
		invalidReplyRequest(c)
		return nil, ""
	}
	owner, err := verifier.VerifyReplyRequest(
		ctx,
		principal,
		remotehost.CallerRequest{
			ToolID:              tool,
			Input:               body.Request,
			ComputerProof:       body.Proof,
			HasOuterDestination: c.Request.URL.RawQuery != "",
		},
	)
	if err != nil {
		RespondRemoteError(c, err)
		return nil, ""
	}
	return target, owner
}

func (h *BaseHandlers) pollRemoteReplies(c *gin.Context) {
	var in contract.RemoteReplyPollInput
	target, owner := h.replyRequest(c, remoteproto.ReplyPollToolID, &in)
	if target == nil {
		return
	}
	if len(in.Cursors) == 0 || len(in.Cursors) > 64 {
		invalidReplyRequest(c)
		return
	}
	for _, cursor := range in.Cursors {
		if cursor.WatchID == "" || cursor.LastRevision < 0 {
			invalidReplyRequest(c)
			return
		}
	}
	page, err := target.PollRemoteReplies(c.Request.Context(), owner, in.Cursors)
	remoteResult(c, http.StatusOK, page, err)
}

func (h *BaseHandlers) findRemoteReply(c *gin.Context) {
	var in contract.RemoteReplyFindInput
	target, owner := h.replyRequest(c, remoteproto.ReplyFindToolID, &in)
	if target == nil {
		return
	}
	if in.RequestID == "" {
		invalidReplyRequest(c)
		return
	}
	found, err := target.FindRemoteReply(c.Request.Context(), owner, in.RequestID)
	remoteResult(c, http.StatusOK, found, err)
}

func (h *BaseHandlers) ackRemoteReply(c *gin.Context) {
	var in contract.RemoteReplyAckInput
	target, owner := h.replyRequest(c, remoteproto.ReplyAckToolID, &in)
	if target == nil {
		return
	}
	if in.WatchID == "" || in.Revision < 0 {
		invalidReplyRequest(c)
		return
	}
	err := target.AckRemoteReply(c.Request.Context(), owner, in.WatchID, in.Revision)
	if errors.Is(err, session.ErrRemoteWatchNotFound) {
		err = &remotehost.Failure{
			Status:  http.StatusNotFound,
			Code:    remoteResourceNotFoundCode,
			Message: "The reply watch was not found.",
		}
	}
	remoteResult(c, http.StatusNoContent, nil, err)
}
