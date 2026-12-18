package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/apptoken"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

const (
	DefaultCheckpointLimit = 50
	rewindFencesMessage    = "Supply an idempotency key and all three nonnegative transcript fences."
	DefaultRewindFileLimit = 200
)

// RegisterSessionConversationRoutes keeps the same conversation mutations and previews on HTTP and UDS.
func RegisterSessionConversationRoutes(sessions gin.IRouter, handlers *BaseHandlers) {
	sessions.POST("/:session_id/compact", handlers.CompactSession)
	sessions.POST("/:session_id/clear", handlers.ClearSessionConversation)
	sessions.GET("/:session_id/checkpoints", handlers.ListSessionCheckpoints)
	sessions.POST("/:session_id/rewind/preview", handlers.PreviewSessionRewind)
	sessions.POST("/:session_id/rewind", handlers.RewindSessionConversation)
}

// SessionCheckpointReader reads a session and its checkpoint pages without repairing session state.
type SessionCheckpointReader interface {
	SessionOwnerReader
	ListCheckpoints(context.Context, string, session.ListCheckpointsOptions) (session.CheckpointsResult, error)
	PreviewRewind(context.Context, string, session.PreviewRewindOptions) (session.RewindPreview, error)
}

// CheckoutRewindRecoverer acknowledges only the recovery records that the operator inspected.
type CheckoutRewindRecoverer interface {
	RecoverCheckoutRewind(
		ctx context.Context, workspaceID, profile, checkoutRoot, recoveryToken string, acknowledge bool,
	) (session.CheckoutRecoveryResult, error)
}

type checkpointRoute struct {
	reader    SessionCheckpointReader
	sessionID string
	access    session.CheckpointAccess
}

// Resolve ownership without repairing an inactive session during preview.
func (h *BaseHandlers) checkpointRoute(c *gin.Context) (checkpointRoute, bool) {
	ctx := c.Request.Context()
	if principal, remote := remotehost.PrincipalFromContext(ctx); remote {
		if err := remotehost.CheckScope(principal, remoteproto.ScopeSessions); err != nil {
			RespondRemoteError(c, err)
			return checkpointRoute{}, false
		}
	}
	scope, ok := h.resolveWorkspaceScope(c)
	if !ok {
		return checkpointRoute{}, false
	}
	reader, ok := h.Sessions.(SessionCheckpointReader)
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("session checkpoints are unavailable"))
		return checkpointRoute{}, false
	}
	selection, err := h.resolveProfileReadSelectionForWorkspace(c, scope.SessionWorkspaceID())
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return checkpointRoute{}, false
	}
	profile := selection.Scope
	if profile.AllProfiles {
		h.respondProfileReadScopeError(c, singleProfileReadError("Session checkpoints require one profile."))
		return checkpointRoute{}, false
	}
	id := strings.TrimSpace(c.Param("session_id"))
	owner, err := reader.SessionOwner(ctx, id)
	if err != nil {
		h.respondCheckpointError(c, err)
		return checkpointRoute{}, false
	}
	if owner.SessionID != id || owner.WorkspaceID != scope.SessionWorkspaceID() || !profile.Matches(owner.ProfileID) {
		h.respondCheckpointError(c, session.ErrSessionNotFound)
		return checkpointRoute{}, false
	}
	return checkpointRoute{reader: reader, sessionID: id, access: CheckpointAccess(ctx, reader, owner)}, true
}

// CheckpointAccess restricts conflict identities and file data to the caller's scope.
func CheckpointAccess(
	ctx context.Context,
	reader SessionOwnerReader,
	owner store.SessionOwner,
) session.CheckpointAccess {
	return session.CheckpointAccess{
		DenyFileRead: checkpointFileReadDenied(ctx),
		CanReadSession: func(id string) bool {
			other, err := reader.SessionOwner(ctx, id)
			return err == nil && other.SessionID == id && other.WorkspaceID == owner.WorkspaceID &&
				other.ProfileID == owner.ProfileID
		},
	}
}

func checkpointFileReadDenied(ctx context.Context) bool {
	principal, remote := remotehost.PrincipalFromContext(ctx)
	return remote && remotehost.CheckScope(principal, remoteproto.ScopeFilesR) != nil
}

func invalidCheckpointRequest(c *gin.Context, message string) {
	c.JSON(http.StatusBadRequest, contract.ErrorPayload{Code: "invalid_request", Error: message})
}

func (h *BaseHandlers) respondCheckpointError(c *gin.Context, err error) {
	err = CheckpointError(c.Request.Context(), err)
	status := StatusForSessionError(err)
	if status == http.StatusInternalServerError {
		RespondError(c, status, err, true)
		return
	}
	h.respondError(c, status, err)
}

func (h *BaseHandlers) ListSessionCheckpoints(c *gin.Context) {
	route, ok := h.checkpointRoute(c)
	if !ok {
		return
	}
	limit, err := parseOptionalPositiveIntQuery(c, "limit", DefaultCheckpointLimit, 200)
	if err != nil || limit == 0 {
		invalidCheckpointRequest(c, "Use a checkpoint limit from 1 to 200.")
		return
	}
	result, err := route.reader.ListCheckpoints(c.Request.Context(), route.sessionID, session.ListCheckpointsOptions{
		Query: c.Query("q"), Cursor: c.Query("cursor"), Limit: limit, Access: route.access,
	})
	if err != nil {
		h.respondCheckpointError(c, err)
		return
	}
	c.JSON(http.StatusOK, SessionCheckpointsPayload(result, route.access))
}

func (h *BaseHandlers) PreviewSessionRewind(c *gin.Context) {
	route, ok := h.checkpointRoute(c)
	if !ok {
		return
	}
	req := contract.SessionRewindPreviewRequest{FilesLimit: DefaultRewindFileLimit}
	if err := decodeStrictJSONBody(c, &req); err != nil {
		invalidCheckpointRequest(c, "Invalid rewind preview request.")
		return
	}
	if strings.TrimSpace(req.MessageID) == "" {
		h.respondCheckpointError(c, &session.RewindError{Code: rewindTargetInvalid})
		return
	}
	if req.FilesLimit < 1 || req.FilesLimit > 500 {
		invalidCheckpointRequest(c, "Use a file limit from 1 to 500.")
		return
	}
	result, err := route.reader.PreviewRewind(c.Request.Context(), route.sessionID, session.PreviewRewindOptions{
		MessageID: strings.TrimSpace(req.MessageID), FilesLimit: req.FilesLimit,
		FilesCursor: req.FilesCursor, Access: route.access,
	})
	if err != nil {
		h.respondCheckpointError(c, err)
		return
	}
	c.JSON(http.StatusOK, SessionRewindPreviewPayload(result, route.access))
}

// CheckRewindFileWrite rejects remote restore requests before workspace resolution.
func CheckRewindFileWrite(ctx context.Context) error {
	if principal, remote := remotehost.PrincipalFromContext(ctx); remote {
		if err := remotehost.CheckScope(principal, remoteproto.ScopeFilesW); err != nil {
			return &session.RewindError{Code: rewindScopeRequired}
		}
	}
	return nil
}

// RewindOptions validates the shared HTTP, UDS, and native commit inputs.
func RewindOptions(
	req contract.SessionConversationRewindRequest,
) (session.ConversationRewindOptions, error) {
	if req.RestoreFiles && strings.TrimSpace(req.ExpectedRestorePlanDigest) == "" {
		return session.ConversationRewindOptions{}, &session.RewindError{Code: rewindDigestRequired}
	}
	if strings.TrimSpace(req.MessageID) == "" {
		return session.ConversationRewindOptions{}, &session.RewindError{Code: rewindTargetInvalid}
	}
	if req.ExpectedEpoch == nil || req.ExpectedGeneration == nil || req.ExpectedMaxSequence == nil ||
		*req.ExpectedEpoch < 0 || *req.ExpectedGeneration < 0 || *req.ExpectedMaxSequence < 0 ||
		strings.TrimSpace(req.IdempotencyKey) == "" {
		return session.ConversationRewindOptions{}, fmt.Errorf("%w: %s", session.ErrValidation, rewindFencesMessage)
	}
	return session.ConversationRewindOptions{
		MessageID: strings.TrimSpace(req.MessageID), IdempotencyKey: strings.TrimSpace(req.IdempotencyKey),
		ExpectedEpoch: *req.ExpectedEpoch, ExpectedGeneration: *req.ExpectedGeneration,
		ExpectedMaxSequence: *req.ExpectedMaxSequence, RestoreFiles: req.RestoreFiles,
		ExpectedRestorePlanDigest: req.ExpectedRestorePlanDigest, StopIfRunning: req.StopIfRunning,
		ExpectedTurnID: req.ExpectedTurnID,
	}, nil
}

func (h *BaseHandlers) RewindSessionConversation(c *gin.Context) {
	var req contract.SessionConversationRewindRequest
	if err := decodeStrictJSONBody(c, &req); err != nil {
		invalidCheckpointRequest(c, "Invalid conversation rewind request.")
		return
	}
	ctx := c.Request.Context()
	if req.RestoreFiles {
		if err := CheckRewindFileWrite(ctx); err != nil {
			h.respondCheckpointError(c, err)
			return
		}
	}
	route, ok := h.checkpointRoute(c)
	if !ok {
		return
	}
	opts, err := RewindOptions(req)
	if errors.Is(err, session.ErrValidation) {
		invalidCheckpointRequest(c, rewindFencesMessage)
		return
	}
	if err != nil {
		h.respondCheckpointError(c, err)
		return
	}
	opts.Access = route.access
	result, err := h.Sessions.RewindConversation(ctx, route.sessionID, opts)
	if err != nil {
		h.respondCheckpointError(c, err)
		return
	}
	payload, err := h.sessionPayloadWithOptionalHealth(ctx, result.Session.Info(), false)
	if err != nil {
		h.respondCheckpointError(c, err)
		return
	}
	c.JSON(http.StatusOK, contract.SessionConversationRewindResponse{
		Session: payload, Rewind: SessionRewindPayload(result, route.access),
	})
}

func (h *BaseHandlers) RecoverCheckoutRewind(c *gin.Context) {
	ctx := c.Request.Context()
	if !h.requireOperatorSurface(c, "Checkout recovery") {
		return
	}
	_, app := AppTokenFromContext(ctx)
	auth := strings.Fields(c.GetHeader("Authorization"))
	appBearer := len(auth) == 2 && strings.EqualFold(auth[0], "Bearer") && apptoken.HasPrefix(auth[1])
	if app || appBearer {
		c.JSON(
			http.StatusForbidden,
			contract.ErrorPayload{Code: "operator_only", Error: "Only the operator can acknowledge checkout recovery."},
		)
		return
	}
	if err := CheckRewindFileWrite(ctx); err != nil {
		h.respondCheckpointError(c, err)
		return
	}
	scope, ok := h.resolveWorkspaceScope(c)
	if !ok {
		return
	}
	profile, err := h.resolveProfileMutationSelectionForWorkspace(c, scope.SessionWorkspaceID())
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	var req contract.CheckoutRewindRecoverRequest
	if err := decodeStrictJSONBody(c, &req); err != nil || !ValidCheckoutRecovery(req) {
		invalidCheckpointRequest(c, "Supply an absolute checkout_root and the recovery_token. Set acknowledge to true.")
		return
	}
	recoverer, ok := h.Sessions.(CheckoutRewindRecoverer)
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("checkout recovery is unavailable"))
		return
	}
	result, err := recoverer.RecoverCheckoutRewind(
		ctx,
		scope.SessionWorkspaceID(),
		profile.Scope.ProfileID,
		req.CheckoutRoot,
		req.RecoveryToken,
		req.Acknowledge,
	)
	if err != nil {
		h.respondCheckpointError(c, err)
		return
	}
	c.JSON(http.StatusOK, CheckoutRecoveryPayload(req.CheckoutRoot, result))
}

// ValidCheckoutRecovery applies the same inspection requirements to transport and native calls.
func ValidCheckoutRecovery(req contract.CheckoutRewindRecoverRequest) bool {
	return req.Acknowledge && strings.TrimSpace(req.RecoveryToken) != "" &&
		validateAbsolutePathInternal("", "checkout_root", req.CheckoutRoot) == nil
}
