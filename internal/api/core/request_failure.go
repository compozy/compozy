package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/api/ginutil"
	"github.com/compozy/compozy/internal/browser"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

// FailureStatus applies the rules of RespondError to a writer that has its own error payload. It keeps the cause of
// a server error for the line of the request, and it returns the status to write: 499 when the client already left.
func FailureStatus(c *gin.Context, status int, err error) int {
	recordServerError(c, status, err)
	if clientLeft(c) {
		return statusClientClosedRequest
	}
	return status
}

// recordServerError keeps a cause that the reply can hide from the client. A read that stopped because its client left
// is not a failure.
func recordServerError(c *gin.Context, status int, err error) {
	if err == nil || status < http.StatusInternalServerError || clientCanceled(c, err) {
		return
	}
	ginutil.RecordFailure(c, status, wrappedCause(err))
}

func clientCanceled(c *gin.Context, err error) bool {
	return errors.Is(err, context.Canceled) && clientLeft(c)
}

// addWorkspaceAttr names the workspace of a server error whose route does not always contain it.
func addWorkspaceAttr(c *gin.Context, status int, workspaceID string) {
	if status >= http.StatusInternalServerError && workspaceID != "" {
		ginutil.AddRequestAttrs(c, slog.String("workspace_id", ginutil.RequestLabel(workspaceID)))
	}
}

// wrappedCause adds the cause of the typed errors whose text is only the message for the client.
func wrappedCause(err error) error {
	var cause error
	if typed, ok := errors.AsType[*toolspkg.ToolError](err); ok && typed != nil {
		cause = typed.Err
	} else if typed, ok := errors.AsType[*browser.Error](err); ok && typed != nil {
		cause = typed.Err
	}
	if cause == nil || strings.Contains(err.Error(), cause.Error()) {
		return err
	}
	return fmt.Errorf("%w: %w", err, cause)
}

// clientLeft is false when the daemon itself ended the request, for example after it revoked the device.
func clientLeft(c *gin.Context) bool {
	if c.Request == nil {
		return false
	}
	ctx := c.Request.Context()
	return errors.Is(ctx.Err(), context.Canceled) && errors.Is(context.Cause(ctx), context.Canceled)
}
