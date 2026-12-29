package udsapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	core "github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/ginutil"
	mcppkg "github.com/compozy/compozy/internal/mcp"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/gin-gonic/gin"
)

var errHostedMCPBackend = errors.New("hosted-mcp backend error")

// hostedMCPCanceledClass is the class that mcppkg.HostedProjectionFailureClass gives to a canceled read.
const hostedMCPCanceledClass = "canceled"

func registerHostedMCPRoutes(api gin.IRouter, handlers *Handlers) {
	hosted := api.Group("/internal/hosted-mcp")
	{
		hosted.POST("/bind", handlers.bindHostedMCP)
		hosted.GET("/projection", handlers.hostedMCPProjection)
		hosted.GET("/projection/stream", handlers.streamHostedMCPProjection)
		hosted.POST("/tools/call", handlers.callHostedMCP)
		hosted.POST("/release", handlers.releaseHostedMCP)
		hosted.POST("/served", handlers.reportHostedMCPServed)
	}
}

func (h *Handlers) bindHostedMCP(c *gin.Context) {
	if h == nil || h.HostedMCP == nil {
		core.RespondError(c, http.StatusServiceUnavailable, mcppkg.ErrHostedDisabled, false)
		return
	}
	var req mcppkg.HostedBindRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.RespondError(c, http.StatusBadRequest, err, false)
		return
	}
	peer, err := mcppkg.PeerInfoFromContext(c.Request.Context())
	if err != nil {
		h.respondHostedMCPPeerError(c, err)
		return
	}
	response, err := h.HostedMCP.Bind(c.Request.Context(), req, peer)
	if err != nil {
		respondHostedMCPError(c, err)
		return
	}
	c.JSON(http.StatusOK, response)
}

func (h *Handlers) hostedMCPProjection(c *gin.Context) {
	if h == nil || h.HostedMCP == nil {
		core.RespondError(c, http.StatusServiceUnavailable, mcppkg.ErrHostedDisabled, false)
		return
	}
	peer, err := mcppkg.PeerInfoFromContext(c.Request.Context())
	if err != nil {
		h.respondHostedMCPPeerError(c, err)
		return
	}
	var response mcppkg.HostedProjectionResponse
	if digest, refresh := c.GetQuery("installed_digest"); refresh {
		response, err = h.HostedMCP.RefreshProjectionReadOnly(c.Request.Context(), c.Query("bind_id"), peer, digest)
	} else if c.Query("stream_snapshot") == "true" {
		response, err = h.HostedMCP.StreamSnapshotReadOnly(c.Request.Context(), c.Query("bind_id"), peer)
	} else {
		response, err = h.HostedMCP.ProjectionReadOnly(c.Request.Context(), c.Query("bind_id"), peer)
	}
	if err == nil {
		err = h.HostedMCP.EncodeSnapshot(response, func(body []byte) {
			c.Data(http.StatusOK, "application/json; charset=utf-8", body)
		})
	}
	if err != nil {
		h.logHostedMCPProjectionFailure(c.Request.Context(), err)
		respondHostedMCPError(c, err)
	}
}

// streamHostedMCPProjection pushes projection snapshots when the daemon projection epoch advances
// or the bind is released or starts a run, with a slow fallback re-read for availability inputs that
// carry no epoch.
func (h *Handlers) streamHostedMCPProjection(c *gin.Context) {
	if h == nil || h.HostedMCP == nil {
		core.RespondError(c, http.StatusServiceUnavailable, mcppkg.ErrHostedDisabled, false)
		return
	}
	peer, err := mcppkg.PeerInfoFromContext(c.Request.Context())
	if err != nil {
		h.respondHostedMCPPeerError(c, err)
		return
	}
	bindID := strings.TrimSpace(c.Query("bind_id"))
	lastDigest := strings.TrimSpace(c.Query("last_digest"))
	notificationsOnly := c.Query("notifications_only") == "true"
	read := h.HostedMCP.StreamProjection
	if notificationsOnly {
		read = h.HostedMCP.StreamProjectionDigest
	}
	changes := h.HostedMCP.ProjectionChanges(bindID)
	response, err := read(c.Request.Context(), bindID, peer, lastDigest)
	if err != nil {
		h.logHostedMCPProjectionFailure(c.Request.Context(), err)
		respondHostedMCPError(c, err)
		return
	}
	defer h.HostedMCP.TrackProxyStream(bindID, peer)()
	writer, err := core.PrepareSSE(c)
	if err != nil {
		core.RespondError(c, http.StatusInternalServerError, err, false)
		return
	}
	coalesce := h.PollInterval
	if coalesce <= 0 {
		coalesce = defaultPollInterval
	}
	for {
		if response.Digest != "" && response.Digest != lastDigest {
			message := core.SSEMessage{ID: response.Digest, Name: "projection", Data: response}
			if notificationsOnly {
				message.Name = "projection_changed"
				message.Data = struct {
					Digest string `json:"digest"`
				}{response.Digest}
			}
			if writeErr := core.WriteSSE(writer, message); writeErr != nil {
				if h.Logger != nil {
					h.Logger.Warn("udsapi: failed to emit hosted MCP projection", "error", writeErr)
				}
				return
			}
			lastDigest = response.Digest
		}
		if !h.awaitHostedMCPProjectionChange(c, changes, coalesce) {
			return
		}
		changes = h.HostedMCP.ProjectionChanges(bindID)
		response, err = read(c.Request.Context(), bindID, peer, lastDigest)
		if err != nil {
			h.logHostedMCPProjectionFailure(c.Request.Context(), err)
			if c.Request.Context().Err() != nil {
				return
			}
			if writeErr := core.WriteSSE(writer, core.SSEMessage{
				Name: "error",
				Data: hostedMCPStreamErrorData(err),
			}); writeErr != nil && h.Logger != nil {
				h.Logger.Warn("udsapi: failed to emit hosted MCP error", "error", writeErr)
			}
			return
		}
	}
}

// logHostedMCPProjectionFailure keeps a request that its client ended out of the warnings.
func (h *Handlers) logHostedMCPProjectionFailure(ctx context.Context, err error) {
	if h.Logger == nil {
		return
	}
	class := mcppkg.HostedProjectionFailureClass(err)
	if class == hostedMCPCanceledClass || errors.Is(ctx.Err(), context.Canceled) {
		h.Logger.DebugContext(ctx, "udsapi: hosted MCP projection ended by the client", "cause_class", class)
		return
	}
	h.Logger.WarnContext(ctx, "udsapi: hosted MCP projection failed",
		"status", hostedMCPStatus(err), "cause_class", class)
}

// awaitHostedMCPProjectionChange blocks until a change signal or the fallback refresh fires. A
// change signal waits one coalesce interval more so a burst of epoch advances causes one rebuild. A
// run start does not wait, because the agent needs a current tool list.
// It reports false when the request or stream lifetime ended.
func (h *Handlers) awaitHostedMCPProjectionChange(
	c *gin.Context,
	changes mcppkg.HostedProjectionChanges,
	coalesce time.Duration,
) bool {
	ctx := c.Request.Context()
	done := h.StreamDoneChannel()
	fallback := time.NewTimer(changes.Refresh)
	defer fallback.Stop()
	signaled := false
	select {
	case <-ctx.Done():
		return false
	case <-done:
		return false
	case <-changes.Epoch:
		signaled = true
	case <-changes.Released:
		signaled = true
	case <-changes.RunStarted:
	case <-fallback.C:
	}
	if signaled {
		settle := time.NewTimer(coalesce)
		defer settle.Stop()
		select {
		case <-ctx.Done():
			return false
		case <-done:
			return false
		case <-settle.C:
		}
	}
	return true
}

type hostedMCPStreamErrorPayload struct {
	Error   string `json:"error"`
	Status  int    `json:"status"`
	Message string `json:"message"`
}

// hostedMCPStreamErrorData keeps stream failures stable without exposing backend error text.
func hostedMCPStreamErrorData(err error) hostedMCPStreamErrorPayload {
	status := hostedMCPStatus(err)
	return hostedMCPStreamErrorPayload{
		Error:   "hosted_mcp_projection_failed",
		Status:  status,
		Message: http.StatusText(status),
	}
}

func (h *Handlers) callHostedMCP(c *gin.Context) {
	if h == nil || h.HostedMCP == nil {
		core.RespondError(c, http.StatusServiceUnavailable, mcppkg.ErrHostedDisabled, false)
		return
	}
	var req mcppkg.HostedCallRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.RespondError(c, http.StatusBadRequest, err, false)
		return
	}
	peer, err := mcppkg.PeerInfoFromContext(c.Request.Context())
	if err != nil {
		h.respondHostedMCPPeerError(c, err)
		return
	}
	ctx := c.Request.Context()
	if req.ReportWaitProgress {
		if writer, ok := c.Writer.(interface{ Unwrap() http.ResponseWriter }); ok {
			ctx = withHostedWaitProgress(ctx, writer.Unwrap())
		}
	}
	response, err := h.HostedMCP.Call(ctx, req, peer)
	if err != nil {
		respondHostedMCPError(c, err)
		return
	}
	if !response.HasComponent() {
		c.JSON(http.StatusOK, response)
		return
	}
	body, err := json.Marshal(response)
	if err != nil {
		respondHostedMCPError(c, err)
		return
	}
	// A complete body can be read after the flush, without waiting on the handler.
	c.Header("Content-Length", strconv.Itoa(len(body)))
	c.Data(http.StatusOK, "application/json; charset=utf-8", body)
	response.AfterResponse(c.Writer.Flush)
}

func (h *Handlers) releaseHostedMCP(c *gin.Context) {
	if h == nil || h.HostedMCP == nil {
		core.RespondError(c, http.StatusServiceUnavailable, mcppkg.ErrHostedDisabled, false)
		return
	}
	var req mcppkg.HostedReleaseRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.RespondError(c, http.StatusBadRequest, err, false)
		return
	}
	peer, err := mcppkg.PeerInfoFromContext(c.Request.Context())
	if err != nil {
		h.respondHostedMCPPeerError(c, err)
		return
	}
	if err := h.HostedMCP.ReleaseBindForPeer(c.Request.Context(), req.BindID, peer); err != nil {
		respondHostedMCPError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handlers) respondHostedMCPPeerError(c *gin.Context, err error) {
	status := http.StatusForbidden
	code := "peer_credentials_unavailable"
	message := "hosted MCP peer identity could not be verified"
	if errors.Is(err, mcppkg.ErrWindowsPeerCredentialsUnsupported) {
		status = http.StatusServiceUnavailable
		code = "windows_peer_credentials_unsupported"
		message = mcppkg.ErrWindowsPeerCredentialsUnsupported.Error()
	}
	if h.Logger != nil {
		h.Logger.Warn("udsapi: hosted MCP peer inspection failed", "operation", c.Request.URL.Path,
			"reason", code, "message", message, "error", err)
	}
	c.JSON(status, contract.ErrorPayload{Error: message, Code: code})
}

func respondHostedMCPError(c *gin.Context, err error) {
	if isHostedMCPTerminalError(err) {
		status, _, _ := core.TerminalErrorStatus(err)
		c.JSON(hostedMCPReplyStatus(c, status, err), core.TerminalErrorResponseForError(err, status, false))
		return
	}
	if isHostedMCPToolError(err) {
		status := hostedMCPStatus(err)
		c.JSON(hostedMCPReplyStatus(c, status, err), core.ToolErrorResponseForError(err, status, false))
		return
	}
	status := hostedMCPStatus(err)
	if hostedMCPReplyStatus(c, status, err) != status {
		// The client left, so nobody reads the reply.
		core.RespondError(c, status, context.Canceled, false)
		return
	}
	core.RespondError(c, status, hostedMCPJSONError(err), false)
}

// hostedMCPReplyStatus keeps the class of a failure for the line of the request, because upstream text can contain
// credentials.
func hostedMCPReplyStatus(c *gin.Context, status int, err error) int {
	class := mcppkg.HostedProjectionFailureClass(err)
	cause := fmt.Errorf("%w: %s", errHostedMCPBackend, class)
	if class == hostedMCPCanceledClass {
		cause = fmt.Errorf("%w: %w", errHostedMCPBackend, context.Canceled)
	}
	if isHostedMCPToolError(err) {
		// The tool of an agent failed, not the daemon.
		ginutil.ExpectFailure(c)
	}
	return core.FailureStatus(c, status, cause)
}

func hostedMCPSafeError() error {
	return errHostedMCPBackend
}

// hostedMCPJSONError uses fixed public text so bind failures cannot disclose backend details.
func hostedMCPJSONError(err error) error {
	if isHostedMCPToolError(err) {
		return errors.New("hosted_mcp_tool_error: hosted tool request failed")
	}
	if hostedMCPStatus(err) >= http.StatusInternalServerError {
		return hostedMCPSafeError()
	}
	switch {
	case errors.Is(err, mcppkg.ErrHostedRunRequired):
		return errors.New(
			"hosted_mcp_run_required: terminal tools require an active prompt turn; retry from an active prompt turn",
		)
	case errors.Is(err, mcppkg.ErrHostedSessionRequired):
		return errors.New("hosted_mcp_session_required: session_id is required")
	case errors.Is(err, mcppkg.ErrHostedNonceRequired):
		return errors.New("hosted_mcp_nonce_required: bind_nonce is required")
	case errors.Is(err, mcppkg.ErrHostedBindRequired):
		return errors.New("hosted_mcp_bind_required: bind_id is required")
	case errors.Is(err, mcppkg.ErrHostedNonceInvalid):
		return errors.New("hosted_mcp_nonce_invalid: bind_nonce is invalid")
	case errors.Is(err, mcppkg.ErrHostedNonceExpired):
		return errors.New("hosted_mcp_nonce_expired: bind_nonce expired")
	case errors.Is(err, mcppkg.ErrHostedBindNotFound):
		return errors.New("hosted_mcp_bind_not_found: bind_id was not found or expired")
	case errors.Is(err, mcppkg.ErrHostedPeerInvalid):
		return errors.New("hosted_mcp_peer_invalid: peer validation failed")
	case errors.Is(err, mcppkg.ErrHostedBinaryInvalid):
		return errors.New("hosted_mcp_binary_invalid: peer executable validation failed")
	default:
		return errors.New("hosted_mcp_request_invalid: hosted MCP request is invalid")
	}
}

// hostedMCPStatus keeps caller-correctable binding refusals out of the server-error range.
func hostedMCPStatus(err error) int {
	switch {
	case err == nil:
		return http.StatusOK
	case isHostedMCPTerminalError(err):
		status, _, _ := core.TerminalErrorStatus(err)
		return status
	case isHostedMCPToolError(err):
		status := core.StatusForToolError(err)
		if status == http.StatusAccepted {
			return http.StatusForbidden
		}
		return status
	case errors.Is(err, mcppkg.ErrHostedDisabled), errors.Is(err, mcppkg.ErrHostedRegistryRequired):
		return http.StatusServiceUnavailable
	case errors.Is(err, mcppkg.ErrHostedSessionRequired),
		errors.Is(err, mcppkg.ErrHostedNonceRequired),
		errors.Is(err, mcppkg.ErrHostedBindRequired):
		return http.StatusBadRequest
	case errors.Is(err, mcppkg.ErrHostedRunRequired),
		errors.Is(err, mcppkg.ErrHostedNonceInvalid),
		errors.Is(err, mcppkg.ErrHostedNonceExpired),
		errors.Is(err, mcppkg.ErrHostedPeerInvalid),
		errors.Is(err, mcppkg.ErrHostedBinaryInvalid),
		errors.Is(err, mcppkg.ErrHostedBindNotFound):
		return http.StatusForbidden
	default:
		return http.StatusInternalServerError
	}
}

func isHostedMCPTerminalError(err error) bool {
	terminalErr, ok := errors.AsType[*terminalpkg.Error](err)
	return ok && terminalErr != nil
}

func isHostedMCPToolError(err error) bool {
	if _, ok := errors.AsType[*toolspkg.ToolError](err); ok {
		return true
	}
	if _, ok := errors.AsType[*toolspkg.ValidationError](err); ok {
		return true
	}
	return errors.Is(err, toolspkg.ErrToolInvalidInput) ||
		errors.Is(err, toolspkg.ErrToolNotFound) ||
		errors.Is(err, toolspkg.ErrToolDenied) ||
		errors.Is(err, toolspkg.ErrToolApprovalRequired) ||
		errors.Is(err, toolspkg.ErrToolConflict) ||
		errors.Is(err, toolspkg.ErrToolUnavailable) ||
		errors.Is(err, toolspkg.ErrToolResultTooLarge) ||
		errors.Is(err, toolspkg.ErrToolBackendFailed) ||
		errors.Is(err, toolspkg.ErrToolCanceled) ||
		errors.Is(err, toolspkg.ErrToolTimedOut)
}
